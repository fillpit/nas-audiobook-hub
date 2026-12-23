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

func effectiveTokenVersion(version int) int {
	if version <= 0 {
		return 1
	}
	return version
}

func signTokenVersionAt(secretKey []byte, username string, version int, now time.Time, ttl time.Duration) string {
	exp := now.Add(ttl).Unix()
	payload := username + "|" + strconv.FormatInt(exp, 10) + "|v" + strconv.Itoa(effectiveTokenVersion(version))
	mac := hmac.New(sha256.New, secretKey)
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + sig
}

func signTokenAt(secretKey []byte, username string, now time.Time, ttl time.Duration) string {
	return signTokenVersionAt(secretKey, username, 1, now, ttl)
}

func verifyTokenVersionAt(secretKey []byte, tok string, now time.Time) (string, int, bool) {
	parts := strings.Split(strings.TrimSpace(tok), ".")
	if len(parts) != 2 {
		return "", 0, false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", 0, false
	}
	mac := hmac.New(sha256.New, secretKey)
	mac.Write(payloadBytes)
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return "", 0, false
	}
	fields := strings.Split(string(payloadBytes), "|")
	if len(fields) != 2 && len(fields) != 3 {
		return "", 0, false
	}
	exp, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || now.Unix() > exp {
		return "", 0, false
	}
	ver := 1
	if len(fields) == 3 {
		if !strings.HasPrefix(fields[2], "v") {
			return "", 0, false
		}
		parsedVer, err := strconv.Atoi(strings.TrimPrefix(fields[2], "v"))
		if err != nil || parsedVer <= 0 {
			return "", 0, false
		}
		ver = parsedVer
	}
	return fields[0], ver, true
}

func verifyTokenAt(secretKey []byte, tok string, now time.Time) (string, bool) {
	username, _, ok := verifyTokenVersionAt(secretKey, tok, now)
	return username, ok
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
