package httpx

import (
	"encoding/json"
	"net/http"
	"strings"
)

// WriteJSON writes a UTF-8 JSON response with the given HTTP status code.
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// WriteError writes a JSON error payload of the form {"error": msg}.
func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]any{"error": msg})
}

// ETagMatches evaluates an HTTP If-None-Match header against etag,
// supporting weak ETag prefixes (W/), comma-separated lists, and wildcards (*).
func ETagMatches(ifNoneMatchHeader, etag string) bool {
	if ifNoneMatchHeader == "" || etag == "" {
		return false
	}
	normalize := func(s string) string {
		trimmed := strings.TrimSpace(s)
		return strings.TrimPrefix(trimmed, "W/")
	}
	target := normalize(etag)
	for _, part := range strings.Split(ifNoneMatchHeader, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" || normalize(candidate) == target {
			return true
		}
	}
	return false
}

// CheckNotModified sets ETag and private no-cache headers and writes 304 Not Modified
// when If-None-Match matches etag. Returns true when a 304 response was written.
func CheckNotModified(w http.ResponseWriter, r *http.Request, etag string) bool {
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if ETagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	return false
}
