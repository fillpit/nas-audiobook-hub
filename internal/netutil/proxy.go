package netutil

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

// IsLocalOrLANHost reports whether host refers to a loopback, private, link-local,
// CGNAT, local-domain, or single-label hostname that should bypass outbound HTTP proxies.
func IsLocalOrLANHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" {
		return false
	}
	if h == "localhost" ||
		strings.HasSuffix(h, ".localhost") ||
		strings.HasSuffix(h, ".local") ||
		strings.HasSuffix(h, ".lan") ||
		strings.HasSuffix(h, ".home.arpa") ||
		strings.HasSuffix(h, ".internal") {
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		addr = addr.Unmap()
		return addr.IsLoopback() ||
			addr.IsPrivate() ||
			addr.IsLinkLocalUnicast() ||
			addr.IsLinkLocalMulticast() ||
			addr.IsUnspecified() ||
			cgnatPrefix.Contains(addr)
	}
	return !strings.Contains(h, ".") && !strings.Contains(h, ":")
}

// BuildProxyFunc returns a proxy selector that honors proxyURL (or environment variables
// when empty) while bypassing the proxy for loopback/LAN/single-label hosts.
func BuildProxyFunc(proxyURL string) func(*http.Request) (*url.URL, error) {
	baseProxy := http.ProxyFromEnvironment
	if trimmed := strings.TrimSpace(proxyURL); trimmed != "" {
		if parsed, err := url.Parse(trimmed); err == nil {
			baseProxy = http.ProxyURL(parsed)
		}
	}
	return func(req *http.Request) (*url.URL, error) {
		if req != nil && req.URL != nil && IsLocalOrLANHost(req.URL.Hostname()) {
			return nil, nil
		}
		return baseProxy(req)
	}
}

// ValidateHTTPURL validates that raw is an http or https URL with a non-empty host.
func ValidateHTTPURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("无效的 URL: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("仅支持 http 或 https 链接")
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("链接缺少域名或主机")
	}
	return u.String(), nil
}
