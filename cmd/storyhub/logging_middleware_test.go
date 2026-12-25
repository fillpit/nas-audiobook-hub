package main

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRequestLoggingSanitizesQuery(t *testing.T) {
	origOut := log.Writer()
	defer log.SetOutput(origOut)
	var buf bytes.Buffer
	log.SetOutput(&buf)

	mw := requestLoggingMiddleware(nil, 0, 0)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/books?q=dune&token=supersecret", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	out := buf.String()
	if strings.Contains(out, "supersecret") {
		t.Fatalf("expected token to be sanitized in log: %s", out)
	}
	if !strings.Contains(out, "token=***") || !strings.Contains(out, "q=dune") {
		t.Fatalf("expected sanitized query in log: %s", out)
	}
	if !strings.Contains(out, "status=200") || !strings.Contains(out, "bytes=2") {
		t.Fatalf("expected status and bytes in log: %s", out)
	}
}

func TestRequestLoggingWatchdogSlowAndStuck(t *testing.T) {
	origOut := log.Writer()
	defer log.SetOutput(origOut)
	var buf bytes.Buffer
	log.SetOutput(&buf)

	lastStuckDumpUnix.Store(0)

	mw := requestLoggingMiddleware(nil, 20*time.Millisecond, 40*time.Millisecond)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(80 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/books?token=secret", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	out := buf.String()
	if !strings.Contains(out, "[HTTP][SLOW]") {
		t.Fatalf("expected [HTTP][SLOW] in log: %s", out)
	}
	if !strings.Contains(out, "[HTTP][STUCK]") {
		t.Fatalf("expected [HTTP][STUCK] in log: %s", out)
	}
	if !strings.Contains(out, "GOROUTINE DUMP BEGIN") {
		t.Fatalf("expected goroutine dump on stuck request: %s", out)
	}
	if strings.Contains(out, "secret") {
		t.Fatalf("expected secret sanitized in watchdog logs: %s", out)
	}
}

func TestRequestLoggingSkipsWatchdogForStreamingAndSSE(t *testing.T) {
	origOut := log.Writer()
	defer log.SetOutput(origOut)
	var buf bytes.Buffer
	log.SetOutput(&buf)

	mw := requestLoggingMiddleware(nil, 15*time.Millisecond, 30*time.Millisecond)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		if r.URL.Path == "/api/v1/events/progress" {
			f, ok := w.(http.Flusher)
			if !ok {
				t.Errorf("expected http.Flusher to be preserved for SSE")
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("data: ok\n\n"))
			f.Flush()
			return
		}
		w.WriteHeader(http.StatusOK)
	}))

	paths := []string{
		"/api/v1/events/progress?token=abc",
		"/api/v1/episodes/ep-1/stream?token=abc",
		"/api/v1/podcast-episodes/pe-1/stream?token=abc",
		"/api/items/book-1/file/0?token=abc",
	}
	for _, p := range paths {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("path %s expected 200, got %d", p, rec.Code)
		}
	}

	out := buf.String()
	if strings.Contains(out, "[HTTP][SLOW]") || strings.Contains(out, "[HTTP][STUCK]") {
		t.Fatalf("streaming/SSE paths must not trigger slow/stuck watchdogs: %s", out)
	}
	if strings.Contains(out, "=abc") {
		t.Fatalf("expected token masked for streaming/SSE paths: %s", out)
	}
}
