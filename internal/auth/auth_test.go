package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"nas-audiobook-hub/internal/db"
)

type fakeUserStore struct {
	users map[string]*db.User
	pass  map[string]string
}

func newFakeUserStore() *fakeUserStore {
	return &fakeUserStore{
		users: map[string]*db.User{
			"alice": {ID: "u-1", Username: "alice", IsAdmin: true, TokenVersion: 1},
		},
		pass: map[string]string{
			"alice": "secret123",
		},
	}
}

func (f *fakeUserStore) GetUserByUsername(_ context.Context, username string) (*db.User, error) {
	u, ok := f.users[username]
	if !ok {
		return nil, nil
	}
	cp := *u
	return &cp, nil
}

func (f *fakeUserStore) DecryptUserPassword(u *db.User) (string, error) {
	p, ok := f.pass[u.Username]
	if !ok {
		return "", errors.New("missing password")
	}
	return p, nil
}

func (f *fakeUserStore) UpdateUserPassword(_ context.Context, username, newPassword string) error {
	f.pass[username] = newPassword
	if u, ok := f.users[username]; ok {
		u.TokenVersion++
	}
	return nil
}

func TestSignVerifyExpirationAndTamper(t *testing.T) {
	cur := time.Unix(1700000000, 0)
	key := []byte("0123456789abcdef0123456789abcdef")
	a := NewAuthenticator(newFakeUserStore(), key, WithClock(func() time.Time { return cur }))

	// Mutating caller's key slice must not affect Authenticator (defensive clone).
	key[0] = 'X'

	tok := a.SignToken("alice")
	if u, ok := a.VerifyToken(tok); !ok || u != "alice" {
		t.Fatalf("expected valid token for alice, got u=%q ok=%v", u, ok)
	}
	if _, ok := a.VerifyToken(tok + "tampered"); ok {
		t.Fatal("expected tampered token rejected")
	}
	if _, ok := a.VerifyToken("malformed"); ok {
		t.Fatal("expected malformed token rejected")
	}

	// Just before 30d expiry -> valid
	cur = cur.Add(DefaultTokenTTL)
	if _, ok := a.VerifyToken(tok); !ok {
		t.Fatal("expected token valid at exact expiry boundary")
	}
	// 1s after expiry -> rejected
	cur = cur.Add(time.Second)
	if _, ok := a.VerifyToken(tok); ok {
		t.Fatal("expected expired token rejected")
	}
}

func TestAuthenticateChangePasswordAndMiddleware(t *testing.T) {
	ctx := context.Background()
	fs := newFakeUserStore()
	a := NewAuthenticator(fs, []byte("test-signing-key"))

	// Authenticate
	user, tok, err := a.Authenticate(ctx, " alice ", "secret123")
	if err != nil || user == nil || user.Username != "alice" || tok == "" {
		t.Fatalf("expected login success, got user=%+v tok=%q err=%v", user, tok, err)
	}
	if _, _, err := a.Authenticate(ctx, "alice", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	if _, _, err := a.Authenticate(ctx, "ghost", "secret123"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials for missing user, got %v", err)
	}

	// Legacy 2-segment token (username|exp) must remain compatible for version 1 users.
	legacyTok := func(username string, exp int64) string {
		payload := username + "|" + strconv.FormatInt(exp, 10)
		mac := hmac.New(sha256.New, []byte("test-signing-key"))
		mac.Write([]byte(payload))
		sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
		return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + sig
	}(user.Username, time.Now().Add(time.Hour).Unix())
	if u, ver, ok := a.VerifyTokenWithVersion(legacyTok); !ok || u != "alice" || ver != 1 {
		t.Fatalf("expected legacy 2-segment token valid with v1, got u=%q ver=%d ok=%v", u, ver, ok)
	}

	// ChangePassword validation (increments token version -> old tokens must be rejected)
	if err := a.ChangePassword(ctx, user, "secret123", "  1 "); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("expected ErrPasswordTooShort, got %v", err)
	}
	if err := a.ChangePassword(ctx, user, "badold", "newpass99"); !errors.Is(err, ErrWrongOldPassword) {
		t.Fatalf("expected ErrWrongOldPassword, got %v", err)
	}
	if err := a.ChangePassword(ctx, user, "secret123", "newpass99"); err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}
	oldTok := tok
	user, tok, err = a.Authenticate(ctx, "alice", "newpass99")
	if err != nil {
		t.Fatalf("expected login with new password, got %v", err)
	}

	// Middleware with Bearer header, ?token= query, stale token, disabled user, invalid token, and deleted user
	var gotErr error
	mw := a.Middleware(func(w http.ResponseWriter, _ *http.Request, err error) {
		gotErr = err
		http.Error(w, err.Error(), http.StatusUnauthorized)
	})
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := UserFromContext(r.Context()); u == nil || u.Username != "alice" {
			t.Fatalf("expected alice in context, got %+v", u)
		}
		w.WriteHeader(http.StatusOK)
	}))

	// Old token issued before password change -> 401
	rOld := httptest.NewRequest(http.MethodGet, "/protected", nil)
	rOld.Header.Set("Authorization", "Bearer "+oldTok)
	recOld := httptest.NewRecorder()
	handler.ServeHTTP(recOld, rOld)
	if recOld.Code != http.StatusUnauthorized || !errors.Is(gotErr, ErrInvalidToken) {
		t.Fatalf("expected 401 ErrInvalidToken for stale token, got %d err=%v", recOld.Code, gotErr)
	}

	// Bearer header
	r1 := httptest.NewRequest(http.MethodGet, "/protected", nil)
	r1.Header.Set("Authorization", "Bearer "+tok)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, r1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 via Bearer, got %d", rec1.Code)
	}

	// Query token
	r2 := httptest.NewRequest(http.MethodGet, "/protected?token="+tok, nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, r2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 via ?token=, got %d", rec2.Code)
	}

	// Disabled user -> login & request both fail with ErrUserDisabled
	fs.users["alice"].IsDisabled = true
	if _, _, err := a.Authenticate(ctx, "alice", "newpass99"); !errors.Is(err, ErrUserDisabled) {
		t.Fatalf("expected ErrUserDisabled on login, got %v", err)
	}
	rDis := httptest.NewRequest(http.MethodGet, "/protected", nil)
	rDis.Header.Set("Authorization", "Bearer "+tok)
	recDis := httptest.NewRecorder()
	handler.ServeHTTP(recDis, rDis)
	if recDis.Code != http.StatusUnauthorized || !errors.Is(gotErr, ErrUserDisabled) {
		t.Fatalf("expected 401 ErrUserDisabled on middleware, got %d err=%v", recDis.Code, gotErr)
	}
	fs.users["alice"].IsDisabled = false

	// Missing token
	r3 := httptest.NewRequest(http.MethodGet, "/protected", nil)
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, r3)
	if rec3.Code != http.StatusUnauthorized || !errors.Is(gotErr, ErrInvalidToken) {
		t.Fatalf("expected 401 ErrInvalidToken, got %d err=%v", rec3.Code, gotErr)
	}

	// Deleted user with valid token
	delete(fs.users, "alice")
	r4 := httptest.NewRequest(http.MethodGet, "/protected?token="+tok, nil)
	rec4 := httptest.NewRecorder()
	handler.ServeHTTP(rec4, r4)
	if rec4.Code != http.StatusUnauthorized || !errors.Is(gotErr, ErrUserNotFound) {
		t.Fatalf("expected 401 ErrUserNotFound, got %d err=%v", rec4.Code, gotErr)
	}
}
