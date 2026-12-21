package netutil

import (
	"net/http"
	"testing"
	"time"
)

func TestIsLocalOrLANHostAndBuildProxyFunc(t *testing.T) {
	proxyFn := BuildProxyFunc("http://127.0.0.1:7890")

	directURLs := []string{
		"http://localhost:17493/v1/models",
		"http://127.0.0.1:17493/v1/audio/transcriptions",
		"http://[::1]:11434/v1/chat/completions",
		"http://192.168.1.50:17493/v1/models",
		"http://10.0.0.5:8000/v1/models",
		"http://172.16.0.2:8000/v1/models",
		"http://100.64.1.2:17493/v1/models",
		"http://macbook.local:17493/v1/models",
		"http://host.docker.internal:17493/v1/models",
		"http://voicebox:17493/v1/models",
	}
	for _, raw := range directURLs {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("NewRequest(%s): %v", raw, err)
		}
		p, err := proxyFn(req)
		if err != nil {
			t.Fatalf("proxyFn(%s) error: %v", raw, err)
		}
		if p != nil {
			t.Fatalf("expected direct connection (nil proxy) for %s, got %s", raw, p.String())
		}
	}

	proxiedURLs := []string{
		"https://api.openai.com/v1/models",
		"https://api.deepgram.com/v1/listen",
		"https://8.8.8.8/",
	}
	for _, raw := range proxiedURLs {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("NewRequest(%s): %v", raw, err)
		}
		p, err := proxyFn(req)
		if err != nil {
			t.Fatalf("proxyFn(%s) error: %v", raw, err)
		}
		if p == nil || p.String() != "http://127.0.0.1:7890" {
			t.Fatalf("expected configured proxy for %s, got %v", raw, p)
		}
	}
}

func TestValidateHTTPURL(t *testing.T) {
	if got, err := ValidateHTTPURL("  https://example.com/feed.xml  "); err != nil || got != "https://example.com/feed.xml" {
		t.Fatalf("expected normalized valid URL, got %q err=%v", got, err)
	}
	for _, bad := range []string{"", "ftp://example.com/a", "http:///missing-host", "not-a-url"} {
		if _, err := ValidateHTTPURL(bad); err == nil {
			t.Fatalf("expected error for invalid URL %q", bad)
		}
	}
}

func TestTransportPoolReuseAndClose(t *testing.T) {
	pool := NewTransportPool()
	tr1 := pool.Get("http://127.0.0.1:7890", 30*time.Second)
	tr2 := pool.Get("  http://127.0.0.1:7890 ", 30*time.Second)
	tr3 := pool.Get("http://127.0.0.1:7890", 5*time.Minute)

	if tr1 != tr2 {
		t.Fatal("expected identical key to reuse pooled *http.Transport")
	}
	if tr1 == tr3 {
		t.Fatal("expected different response header timeout to produce distinct *http.Transport")
	}

	wrapped := false
	client := pool.Client("", 30*time.Second, 10*time.Second, func(rt http.RoundTripper) http.RoundTripper {
		wrapped = true
		return rt
	})
	if !wrapped || client.Timeout != 10*time.Second {
		t.Fatalf("expected wrapped client with timeout 10s, wrapped=%v timeout=%v", wrapped, client.Timeout)
	}

	// Idempotent close
	pool.CloseIdleConnections()
	pool.CloseIdleConnections()
}
