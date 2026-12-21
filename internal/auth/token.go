package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nas-audiobook-hub/internal/db"
)

type ctxKey string

const ctxUserKey ctxKey = "auth_user"

// DefaultTokenTTL is the default lifetime for signed bearer tokens.
const DefaultTokenTTL = 30 * 24 * time.Hour

func signTokenAt(secretKey []byte, username string, now time.Time, ttl time.Duration) string {
	exp := now.Add(ttl).Unix()
	payload := username + "|" + strconv.FormatInt(exp, 10)
	mac := hmac.New(sha256.New, secretKey)
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + sig
}

func verifyTokenAt(secretKey []byte, tok string, now time.Time) (string, bool) {
	parts := strings.Split(strings.TrimSpace(tok), ".")
	if len(parts) != 2 {
		return "", false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", false
	}
	mac := hmac.New(sha256.New, secretKey)
	mac.Write(payloadBytes)
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return "", false
	}
	fields := strings.Split(string(payloadBytes), "|")
	if len(fields) != 2 {
		return "", false
	}
	exp, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || now.Unix() > exp {
		return "", false
	}
	return fields[0], true
}

// ExtractBearerOrQueryToken reads the token from Authorization header or ?token= query param.
func ExtractBearerOrQueryToken(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	}
	if tok := r.URL.Query().Get("token"); tok != "" {
		return strings.TrimSpace(tok)
	}
	return ""
}

func WithUser(ctx context.Context, u *db.User) context.Context {
	return context.WithValue(ctx, ctxUserKey, u)
}

func UserFromContext(ctx context.Context) *db.User {
	u, _ := ctx.Value(ctxUserKey).(*db.User)
	return u
}
