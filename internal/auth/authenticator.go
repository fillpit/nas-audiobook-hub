package auth

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"nas-audiobook-hub/internal/db"
)

var (
	ErrInvalidToken       = errors.New("未登录或登录已过期")
	ErrUserNotFound       = errors.New("用户不存在")
	ErrUserDisabled       = errors.New("账号已被禁用")
	ErrInvalidCredentials = errors.New("用户名或密码错误")
	ErrPasswordTooShort   = errors.New("新密码长度至少 4 位")
	ErrWrongOldPassword   = errors.New("原密码错误")
)

const minPasswordLen = 4

// UserStore is the narrow persistence seam required by Authenticator.
type UserStore interface {
	GetUserByUsername(ctx context.Context, username string) (*db.User, error)
	DecryptUserPassword(u *db.User) (string, error)
	UpdateUserPassword(ctx context.Context, username, newPassword string) error
}

type activityTracker interface {
	TouchUserLogin(ctx context.Context, id string, ts int64) error
	TouchUserActivity(ctx context.Context, username string, ts int64) error
}

// Option customizes Authenticator construction.
type Option func(*Authenticator)

// WithClock overrides the clock used for signing and validating token expirations.
func WithClock(fn func() time.Time) Option {
	return func(a *Authenticator) {
		if fn != nil {
			a.now = fn
		}
	}
}

// WithTokenTTL overrides the signed token lifetime.
func WithTokenTTL(ttl time.Duration) Option {
	return func(a *Authenticator) {
		if ttl > 0 {
			a.tokenTTL = ttl
		}
	}
}

// Authenticator encapsulates token signing, credential verification, password updates,
// and HTTP authentication middleware without exposing the signing key to handlers.
type Authenticator struct {
	users     UserStore
	secretKey []byte
	now       func() time.Time
	tokenTTL  time.Duration
}

// NewAuthenticator creates an Authenticator holding a defensive copy of secretKey.
func NewAuthenticator(users UserStore, secretKey []byte, opts ...Option) *Authenticator {
	a := &Authenticator{
		users:     users,
		secretKey: bytes.Clone(secretKey),
		now:       time.Now,
		tokenTTL:  DefaultTokenTTL,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	return a
}

// SignToken creates an HMAC-SHA256 signed token for username (version 1).
func (a *Authenticator) SignToken(username string) string {
	return signTokenVersionAt(a.secretKey, username, 1, a.now(), a.tokenTTL)
}

// SignTokenForUser creates an HMAC-SHA256 signed token bound to the user's current token version.
func (a *Authenticator) SignTokenForUser(u *db.User) string {
	if u == nil {
		return ""
	}
	return signTokenVersionAt(a.secretKey, u.Username, effectiveTokenVersion(u.TokenVersion), a.now(), a.tokenTTL)
}

// VerifyToken validates a signed token and returns the encoded username.
func (a *Authenticator) VerifyToken(tok string) (string, bool) {
	return verifyTokenAt(a.secretKey, tok, a.now())
}

// VerifyTokenWithVersion validates a signed token and returns the encoded username and token version.
func (a *Authenticator) VerifyTokenWithVersion(tok string) (string, int, bool) {
	return verifyTokenVersionAt(a.secretKey, tok, a.now())
}

// Authenticate verifies username/password credentials and returns the user and signed token.
func (a *Authenticator) Authenticate(ctx context.Context, username, password string) (*db.User, string, error) {
	user, err := a.users.GetUserByUsername(ctx, strings.TrimSpace(username))
	if err != nil || user == nil {
		return nil, "", ErrInvalidCredentials
	}
	plainPass, err := a.users.DecryptUserPassword(user)
	if err != nil || subtle.ConstantTimeCompare([]byte(plainPass), []byte(password)) != 1 {
		return nil, "", ErrInvalidCredentials
	}
	if user.IsDisabled {
		return nil, "", ErrUserDisabled
	}
	nowUnix := a.now().Unix()
	if tracker, ok := a.users.(activityTracker); ok {
		if err := tracker.TouchUserLogin(ctx, user.ID, nowUnix); err == nil {
			user.LastLoginAt = nowUnix
			user.LastActiveAt = nowUnix
		}
	}
	return user, a.SignTokenForUser(user), nil
}

// VerifyRequest extracts the bearer/query token, verifies it, and loads the corresponding user.
func (a *Authenticator) VerifyRequest(r *http.Request) (*db.User, error) {
	tok := ExtractBearerOrQueryToken(r)
	username, ver, ok := a.VerifyTokenWithVersion(tok)
	if !ok {
		return nil, ErrInvalidToken
	}
	user, err := a.users.GetUserByUsername(r.Context(), username)
	if err != nil || user == nil {
		return nil, ErrUserNotFound
	}
	if user.IsDisabled {
		return nil, ErrUserDisabled
	}
	if ver != effectiveTokenVersion(user.TokenVersion) {
		return nil, ErrInvalidToken
	}
	if tracker, ok := a.users.(activityTracker); ok {
		_ = tracker.TouchUserActivity(r.Context(), user.Username, a.now().Unix())
	}
	return user, nil
}

// Middleware authenticates incoming requests and attaches the resolved user to the request context.
func (a *Authenticator) Middleware(onError func(w http.ResponseWriter, r *http.Request, err error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, err := a.VerifyRequest(r)
			if err != nil {
				if onError != nil {
					onError(w, r, err)
				} else {
					http.Error(w, "Unauthorized", http.StatusUnauthorized)
				}
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), user)))
		})
	}
}

// ChangePassword validates the old password and new password policy before persisting the change.
func (a *Authenticator) ChangePassword(ctx context.Context, user *db.User, oldPassword, newPassword string) error {
	if user == nil {
		return ErrUserNotFound
	}
	if len(strings.TrimSpace(newPassword)) < minPasswordLen {
		return ErrPasswordTooShort
	}
	cur, err := a.users.DecryptUserPassword(user)
	if err != nil || subtle.ConstantTimeCompare([]byte(cur), []byte(oldPassword)) != 1 {
		return ErrWrongOldPassword
	}
	return a.users.UpdateUserPassword(ctx, user.Username, newPassword)
}
