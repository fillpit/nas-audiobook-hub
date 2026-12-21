package netutil

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const maxCachedTransports = 32

// TransportKey uniquely identifies a pooled *http.Transport configuration.
type TransportKey struct {
	ProxyURL          string
	RespHeaderTimeout time.Duration
}

// TransportPool caches and reuses *http.Transport instances keyed by proxy URL
// and response header timeout to preserve TCP/TLS connection reuse across requests.
type TransportPool struct {
	mu         sync.Mutex
	transports map[TransportKey]*http.Transport
}

// NewTransportPool creates an empty TransportPool.
func NewTransportPool() *TransportPool {
	return &TransportPool{
		transports: make(map[TransportKey]*http.Transport),
	}
}

// Get returns a cached *http.Transport for (proxyURL, respHeaderTimeout), creating one if needed.
func (p *TransportPool) Get(proxyURL string, respHeaderTimeout time.Duration) *http.Transport {
	key := TransportKey{
		ProxyURL:          strings.TrimSpace(proxyURL),
		RespHeaderTimeout: respHeaderTimeout,
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.transports == nil {
		p.transports = make(map[TransportKey]*http.Transport)
	}
	if tr, ok := p.transports[key]; ok {
		return tr
	}
	if len(p.transports) >= maxCachedTransports {
		for k, old := range p.transports {
			old.CloseIdleConnections()
			delete(p.transports, k)
		}
	}

	tr := &http.Transport{
		Proxy: BuildProxyFunc(key.ProxyURL),
		DialContext: (&net.Dialer{
			Timeout:   20 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   20 * time.Second,
		ResponseHeaderTimeout: key.RespHeaderTimeout,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   8,
	}
	p.transports[key] = tr
	return tr
}

// Client constructs an *http.Client backed by a pooled *http.Transport.
// If wrap is non-nil, it wraps the underlying transport (for example to inject a User-Agent).
func (p *TransportPool) Client(
	proxyURL string,
	respHeaderTimeout time.Duration,
	totalTimeout time.Duration,
	wrap func(http.RoundTripper) http.RoundTripper,
) *http.Client {
	var rt http.RoundTripper = p.Get(proxyURL, respHeaderTimeout)
	if wrap != nil {
		rt = wrap(rt)
	}
	return &http.Client{
		Timeout:   totalTimeout,
		Transport: rt,
	}
}

// CloseIdleConnections closes idle connections on all cached transports.
func (p *TransportPool) CloseIdleConnections() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, tr := range p.transports {
		tr.CloseIdleConnections()
	}
}
