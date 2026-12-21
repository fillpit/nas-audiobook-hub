package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteJSONAndError(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusCreated, map[string]any{"ok": true})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("unexpected content-type: %q", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["ok"] != true {
		t.Fatalf("unexpected body: %q err=%v", rec.Body.String(), err)
	}

	erec := httptest.NewRecorder()
	WriteError(erec, http.StatusBadRequest, "bad input")
	if erec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", erec.Code)
	}
	var ebody map[string]string
	if err := json.Unmarshal(erec.Body.Bytes(), &ebody); err != nil || ebody["error"] != "bad input" {
		t.Fatalf("unexpected error body: %q err=%v", erec.Body.String(), err)
	}
}

func TestETagMatches(t *testing.T) {
	cases := []struct {
		name   string
		header string
		etag   string
		want   bool
	}{
		{"empty header", "", `"abc"`, false},
		{"empty etag", `"abc"`, "", false},
		{"exact strong", `"abc"`, `"abc"`, true},
		{"weak vs strong", `W/"abc"`, `"abc"`, true},
		{"strong vs weak", `"abc"`, `W/"abc"`, true},
		{"weak list match", `W/"111", "abc", W/"222"`, `W/"abc"`, true},
		{"wildcard", `*`, `W/"abc"`, true},
		{"mismatch", `"xyz"`, `"abc"`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ETagMatches(tc.header, tc.etag); got != tc.want {
				t.Fatalf("ETagMatches(%q, %q) = %v, want %v", tc.header, tc.etag, got, tc.want)
			}
		})
	}
}

func TestCheckNotModified(t *testing.T) {
	etag := `W/"item-123"`

	rec200 := httptest.NewRecorder()
	req200 := httptest.NewRequest(http.MethodGet, "/item", nil)
	if CheckNotModified(rec200, req200, etag) {
		t.Fatal("expected false without If-None-Match")
	}
	if rec200.Header().Get("ETag") != etag || rec200.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("unexpected headers: %v", rec200.Header())
	}

	rec304 := httptest.NewRecorder()
	req304 := httptest.NewRequest(http.MethodGet, "/item", nil)
	req304.Header.Set("If-None-Match", `"item-123"`)
	if !CheckNotModified(rec304, req304, etag) {
		t.Fatal("expected true on matching ETag")
	}
	if rec304.Code != http.StatusNotModified || rec304.Body.Len() != 0 {
		t.Fatalf("expected 304 empty body, got %d len=%d", rec304.Code, rec304.Body.Len())
	}
}
