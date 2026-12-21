package podcast

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"nas-audiobook-hub/internal/netutil"
)

const (
	PlatformRSS           = "rss"
	PlatformApple         = "apple_podcasts"
	PlatformXiaoyuzhou    = "xiaoyuzhou"
	PlatformSpotify       = "spotify"
	PlatformOvercast      = "overcast"
	PlatformPocketCasts   = "pocket_casts"
	PlatformCastro        = "castro"
	PlatformSubstack      = "substack"
	PlatformPodbean       = "podbean"
	PlatformCastbox       = "castbox"
	PlatformTransistor    = "transistor"
	PlatformBuzzsprout    = "buzzsprout"
	PlatformSnipd         = "snipd"
	PlatformYouTube       = "youtube"
	PlatformWeb           = "web"
	maxHTMLProbeBytes     = 4 * 1024 * 1024
	browserUserAgentValue = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36"
)

var (
	itunesAPIBase     = "https://itunes.apple.com"
	spotifyOEmbedBase = "https://open.spotify.com"
)

var platformLabels = map[string]string{
	PlatformRSS:         "RSS / Atom",
	PlatformApple:       "Apple Podcasts",
	PlatformXiaoyuzhou:  "小宇宙",
	PlatformSpotify:     "Spotify",
	PlatformOvercast:    "Overcast",
	PlatformPocketCasts: "Pocket Casts",
	PlatformCastro:      "Castro",
	PlatformSubstack:    "Substack",
	PlatformPodbean:     "Podbean",
	PlatformCastbox:     "Castbox",
	PlatformTransistor:  "Transistor",
	PlatformBuzzsprout:  "Buzzsprout",
	PlatformSnipd:       "Snipd",
	PlatformYouTube:     "YouTube",
	PlatformWeb:         "播客网页",
}

var shortURLHosts = map[string]bool{
	"xyzfm.link":   true,
	"apple.co":     true,
	"spotify.link": true,
	"spoti.fi":     true,
	"bit.ly":       true,
	"t.co":         true,
	"tinyurl.com":  true,
	"pod.link":     true,
	"pod.fo":       true,
}

// PlatformLabel returns the human-readable label for a platform ID.
func PlatformLabel(platform string) string {
	if lbl, ok := platformLabels[platform]; ok {
		return lbl
	}
	return "播客网页"
}

type PlatformCapability struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Available   bool   `json:"available"`
	Hint        string `json:"hint,omitempty"`
	SupportsURL bool   `json:"supportsUrl"`
}

type Capabilities struct {
	SearchProviders []string             `json:"searchProviders"`
	Platforms       []PlatformCapability `json:"platforms"`
	YouTubeEnabled  bool                 `json:"youtubeEnabled"`
}

// GetCapabilities reports supported search providers and platform URL resolution capabilities.
func GetCapabilities() Capabilities {
	ytEnabled := HasYtDlp()
	ytHint := "基于 yt-dlp 解析音轨"
	if !ytEnabled {
		ytHint = "需在服务端安装 yt-dlp"
	}
	return Capabilities{
		SearchProviders: []string{PlatformApple},
		YouTubeEnabled:  ytEnabled,
		Platforms: []PlatformCapability{
			{ID: PlatformXiaoyuzhou, Name: "小宇宙", Available: true, SupportsURL: true},
			{ID: PlatformApple, Name: "Apple Podcasts", Available: true, SupportsURL: true},
			{ID: PlatformSpotify, Name: "Spotify", Available: true, SupportsURL: true},
			{ID: PlatformOvercast, Name: "Overcast", Available: true, SupportsURL: true},
			{ID: PlatformPocketCasts, Name: "Pocket Casts", Available: true, SupportsURL: true},
			{ID: PlatformCastro, Name: "Castro", Available: true, SupportsURL: true},
			{ID: PlatformSubstack, Name: "Substack", Available: true, SupportsURL: true},
			{ID: PlatformPodbean, Name: "Podbean", Available: true, SupportsURL: true},
			{ID: PlatformCastbox, Name: "Castbox", Available: true, SupportsURL: true},
			{ID: PlatformTransistor, Name: "Transistor", Available: true, SupportsURL: true},
			{ID: PlatformBuzzsprout, Name: "Buzzsprout", Available: true, SupportsURL: true},
			{ID: PlatformSnipd, Name: "Snipd", Available: true, SupportsURL: true},
			{ID: PlatformYouTube, Name: "YouTube", Available: ytEnabled, Hint: ytHint, SupportsURL: true},
			{ID: PlatformRSS, Name: "RSS / Atom", Available: true, SupportsURL: true},
		},
	}
}

type ResolvedSource struct {
	Platform      string
	PlatformLabel string
	FeedURL       string
	OriginalURL   string
	ParsedFeed    *ParsedFeed
	ExtraResults  []SearchResult
}

var (
	reExtractURL         = regexp.MustCompile(`https?://[^\s<>"'\]）】》，。；！？、]+`)
	reApplePodcastFull   = regexp.MustCompile(`podcasts\.apple\.com/(?:([a-zA-Z]{2})/)?podcast/(?:[^/]+/)?id(\d+)`)
	reSubstackFeed       = regexp.MustCompile(`https?://api\.substack\.com/feed/podcast/\d+\.rss(?:\?[^"'\s<]*)?`)
	reSubstackPaywall    = regexp.MustCompile(`"audience"\s*:\s*"only_paid"`)
	reTitleTag           = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reMetaTag            = regexp.MustCompile(`(?is)<meta\b([^>]+)>`)
	reLinkTag            = regexp.MustCompile(`(?is)<link\b([^>]+)>`)
	reMediaTag           = regexp.MustCompile(`(?is)<(?:audio|source)\b([^>]+)>`)
	reTagAttr            = regexp.MustCompile(`([a-zA-Z0-9_:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	reJSONLDScript       = regexp.MustCompile(`(?is)<script[^>]*type\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script>`)
	reDataAudioAttr      = regexp.MustCompile(`(?is)\bdata-(?:audio-url|enclosure-url|stream-url|src)\s*=\s*(?:"([^"]+)"|'([^']+)')`)
	reInlineAudioURLPat  = []*regexp.Regexp{
		regexp.MustCompile(`(?i)"podcast_url"\s*:\s*"(https?:\\?/\\?/[^"]+)"`),
		regexp.MustCompile(`(?i)"audio_url"\s*:\s*"(https?:\\?/\\?/[^"]+)"`),
		regexp.MustCompile(`(?i)"media_url"\s*:\s*"(https?:\\?/\\?/[^"]+\.(?:mp3|m4a|aac|ogg|opus)[^"]*)"`),
	}
	reXiaoyuzhouPodPath  = regexp.MustCompile(`/podcast/([a-fA-F0-9]{16,32})`)
	reXiaoyuzhouEpPath   = regexp.MustCompile(`/episode/([a-fA-F0-9]{16,32})`)
	reYouTubeSpecialPath = regexp.MustCompile(`^/(?:live|shorts|embed)/([A-Za-z0-9_-]{6,20})`)
	reNonWordNorm        = regexp.MustCompile(`[\s\p{P}\p{S}]+`)
)

// ExtractURLFromText extracts the first HTTP(S) URL from pasted share text or a plain URL.
func ExtractURLFromText(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	m := reExtractURL.FindString(trimmed)
	if m == "" {
		return "", false
	}
	cleaned := strings.TrimRight(m, `.,;!?。，；！？）】》"'>`)
	u, err := url.Parse(cleaned)
	if err != nil || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") || strings.TrimSpace(u.Host) == "" {
		return "", false
	}
	return u.String(), true
}

// ExpandShortURL resolves shortener links via HTTP redirect; on error it returns rawURL unchanged.
func ExpandShortURL(ctx context.Context, client *http.Client, rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return rawURL
	}
	host := strings.ToLower(u.Hostname())
	if !shortURLHosts[host] {
		return rawURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", browserUserAgentValue)
		if resp, rErr := client.Do(req); rErr == nil {
			finalURL := ""
			if resp.Request != nil && resp.Request.URL != nil {
				finalURL = resp.Request.URL.String()
			}
			_ = resp.Body.Close()
			if finalURL != "" && resp.StatusCode < 400 {
				return finalURL
			}
		}
	}

	reqGet, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return rawURL
	}
	reqGet.Header.Set("User-Agent", browserUserAgentValue)
	resp, err := client.Do(reqGet)
	if err != nil {
		return rawURL
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.Request != nil && resp.Request.URL != nil {
		return resp.Request.URL.String()
	}
	return rawURL
}

// CanonicalizeURL normalizes supported platform URLs and strips common tracking query parameters.
func CanonicalizeURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return trimmed
	}
	host := strings.ToLower(u.Hostname())
	uPath := u.Path

	if strings.Contains(host, "xiaoyuzhoufm.com") {
		if m := reXiaoyuzhouEpPath.FindStringSubmatch(uPath); len(m) >= 2 {
			return "https://www.xiaoyuzhoufm.com/episode/" + m[1]
		}
		if m := reXiaoyuzhouPodPath.FindStringSubmatch(uPath); len(m) >= 2 {
			return "https://www.xiaoyuzhoufm.com/podcast/" + m[1]
		}
	}

	if host == "podcasts.apple.com" {
		q := u.Query()
		out := url.URL{
			Scheme: "https",
			Host:   host,
			Path:   strings.TrimRight(uPath, "/"),
		}
		if epID := strings.TrimSpace(q.Get("i")); epID != "" {
			nq := url.Values{}
			nq.Set("i", epID)
			out.RawQuery = nq.Encode()
		}
		return out.String()
	}

	if host == "youtu.be" || host == "www.youtu.be" {
		vid := strings.Trim(uPath, "/")
		if idx := strings.Index(vid, "/"); idx >= 0 {
			vid = vid[:idx]
		}
		if vid != "" {
			return "https://www.youtube.com/watch?v=" + url.QueryEscape(vid)
		}
	}
	if host == "youtube.com" || host == "www.youtube.com" || host == "m.youtube.com" || host == "music.youtube.com" {
		q := u.Query()
		if v := strings.TrimSpace(q.Get("v")); v != "" {
			return "https://www.youtube.com/watch?v=" + url.QueryEscape(v)
		}
		if m := reYouTubeSpecialPath.FindStringSubmatch(uPath); len(m) >= 2 {
			return "https://www.youtube.com/watch?v=" + url.QueryEscape(m[1])
		}
		if strings.HasPrefix(uPath, "/playlist") {
			if listID := strings.TrimSpace(q.Get("list")); listID != "" {
				nq := url.Values{}
				nq.Set("list", listID)
				return "https://www.youtube.com/playlist?" + nq.Encode()
			}
		}
		cleanQ := stripTrackingParams(q)
		return (&url.URL{
			Scheme:   "https",
			Host:     "www.youtube.com",
			Path:     strings.TrimRight(uPath, "/"),
			RawQuery: cleanQ.Encode(),
		}).String()
	}

	if host == "open.spotify.com" {
		return (&url.URL{
			Scheme: "https",
			Host:   host,
			Path:   strings.TrimRight(uPath, "/"),
		}).String()
	}

	if u.RawQuery != "" {
		cleanQ := stripTrackingParams(u.Query())
		u.RawQuery = cleanQ.Encode()
	}
	u.Fragment = ""
	return u.String()
}

func stripTrackingParams(q url.Values) url.Values {
	clean := url.Values{}
	for k, vals := range q {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "utm_") || lk == "si" || lk == "fbclid" || lk == "gclid" || lk == "igsh" {
			continue
		}
		for _, v := range vals {
			clean.Add(k, v)
		}
	}
	return clean
}

// DetectPlatform identifies the podcast platform from a normalized HTTP(S) URL.
func DetectPlatform(canonicalURL string) string {
	u, err := url.Parse(strings.TrimSpace(canonicalURL))
	if err != nil {
		return PlatformWeb
	}
	host := strings.ToLower(u.Hostname())
	p := strings.ToLower(u.Path)

	switch {
	case strings.Contains(host, "xiaoyuzhoufm.com"):
		return PlatformXiaoyuzhou
	case host == "podcasts.apple.com":
		return PlatformApple
	case host == "youtube.com" || host == "www.youtube.com" || host == "m.youtube.com" || host == "music.youtube.com" || host == "youtu.be" || host == "www.youtu.be":
		return PlatformYouTube
	case host == "open.spotify.com":
		return PlatformSpotify
	case strings.Contains(p, ".xml") || strings.Contains(p, ".rss") || strings.Contains(p, "/feed") || strings.Contains(p, "/rss") || strings.HasPrefix(host, "feeds.") || strings.HasPrefix(host, "rss."):
		return PlatformRSS
	case host == "overcast.fm" || strings.HasSuffix(host, ".overcast.fm"):
		return PlatformOvercast
	case host == "pca.st" || host == "pocketcasts.com" || host == "www.pocketcasts.com" || host == "play.pocketcasts.com":
		return PlatformPocketCasts
	case host == "castro.fm" || strings.HasSuffix(host, ".castro.fm"):
		return PlatformCastro
	case host == "substack.com" || strings.HasSuffix(host, ".substack.com"):
		return PlatformSubstack
	case host == "podbean.com" || strings.HasSuffix(host, ".podbean.com"):
		return PlatformPodbean
	case host == "castbox.fm" || strings.HasSuffix(host, ".castbox.fm"):
		return PlatformCastbox
	case host == "transistor.fm" || strings.HasSuffix(host, ".transistor.fm"):
		return PlatformTransistor
	case host == "buzzsprout.com" || strings.HasSuffix(host, ".buzzsprout.com"):
		return PlatformBuzzsprout
	case host == "snipd.com" || strings.HasSuffix(host, ".snipd.com"):
		return PlatformSnipd
	default:
		return PlatformWeb
	}
}

// ResolveSource resolves a pasted link or share text across RSS, Apple Podcasts, Xiaoyuzhou, Spotify, YouTube, and Web podcast platforms.
func ResolveSource(ctx context.Context, client *http.Client, proxyURL, rawInput string) (*ResolvedSource, error) {
	extracted, ok := ExtractURLFromText(rawInput)
	if !ok {
		extracted = strings.TrimSpace(rawInput)
	}
	cleanURL, err := netutil.ValidateHTTPURL(extracted)
	if err != nil {
		return nil, err
	}

	expanded := ExpandShortURL(ctx, client, cleanURL)
	if validExpanded, vErr := netutil.ValidateHTTPURL(expanded); vErr == nil {
		expanded = validExpanded
	}
	canonical := CanonicalizeURL(expanded)
	platform := DetectPlatform(canonical)

	switch platform {
	case PlatformRSS:
		return &ResolvedSource{
			Platform:      PlatformRSS,
			PlatformLabel: PlatformLabel(PlatformRSS),
			FeedURL:       canonical,
			OriginalURL:   cleanURL,
		}, nil

	case PlatformApple:
		feedURL, err := resolveApplePodcastFeedURL(ctx, client, canonical)
		if err != nil {
			return nil, err
		}
		return &ResolvedSource{
			Platform:      PlatformApple,
			PlatformLabel: PlatformLabel(PlatformApple),
			FeedURL:       feedURL,
			OriginalURL:   cleanURL,
		}, nil

	case PlatformXiaoyuzhou:
		resolvedURL, parsed, err := FetchXiaoyuzhouFeed(ctx, client, canonical)
		if err != nil {
			return nil, err
		}
		return &ResolvedSource{
			Platform:      PlatformXiaoyuzhou,
			PlatformLabel: PlatformLabel(PlatformXiaoyuzhou),
			FeedURL:       resolvedURL,
			OriginalURL:   cleanURL,
			ParsedFeed:    parsed,
		}, nil

	case PlatformYouTube:
		resolvedURL, parsed, err := FetchYouTubeFeed(ctx, proxyURL, canonical)
		if err != nil {
			return nil, err
		}
		return &ResolvedSource{
			Platform:      PlatformYouTube,
			PlatformLabel: PlatformLabel(PlatformYouTube),
			FeedURL:       resolvedURL,
			OriginalURL:   cleanURL,
			ParsedFeed:    parsed,
		}, nil

	case PlatformSpotify:
		return resolveSpotifySource(ctx, client, canonical, cleanURL)

	default:
		return resolveWebPodcastSource(ctx, client, canonical, cleanURL, platform)
	}
}

// ResolveApplePodcastFeedURL converts an Apple Podcasts link into its underlying RSS feedUrl via lookup API.
// Non-Apple URLs are returned unchanged.
func ResolveApplePodcastFeedURL(ctx context.Context, client *http.Client, rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if !reApplePodcastFull.MatchString(trimmed) {
		return trimmed, nil
	}
	return resolveApplePodcastFeedURL(ctx, client, trimmed)
}

func resolveApplePodcastFeedURL(ctx context.Context, client *http.Client, rawURL string) (string, error) {
	m := reApplePodcastFull.FindStringSubmatch(strings.TrimSpace(rawURL))
	if len(m) < 3 {
		return "", fmt.Errorf("无法从 Apple Podcasts 链接中识别节目 ID")
	}
	country := strings.ToLower(strings.TrimSpace(m[1]))
	showID := m[2]

	attempts := make([]string, 0, 3)
	if country != "" {
		attempts = append(attempts, fmt.Sprintf("%s/lookup?id=%s&entity=podcast&country=%s", itunesAPIBase, showID, url.QueryEscape(country)))
	}
	attempts = append(attempts, fmt.Sprintf("%s/lookup?id=%s&entity=podcast", itunesAPIBase, showID))
	if country != "us" {
		attempts = append(attempts, fmt.Sprintf("%s/lookup?id=%s&entity=podcast&country=us", itunesAPIBase, showID))
	}

	var lastErr error
	for _, lookupURL := range attempts {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, lookupURL, nil)
		if err != nil {
			return "", err
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("解析 Apple Podcasts 链接失败: %w", err)
			continue
		}
		var parsed itunesSearchResp
		decodeErr := error(nil)
		if resp.StatusCode == http.StatusOK {
			decodeErr = json.NewDecoder(resp.Body).Decode(&parsed)
		} else {
			lastErr = fmt.Errorf("Apple Podcasts lookup 返回 HTTP %d", resp.StatusCode)
		}
		_ = resp.Body.Close()
		if decodeErr != nil {
			lastErr = fmt.Errorf("解析 Apple Podcasts lookup 响应失败: %w", decodeErr)
			continue
		}
		for _, it := range parsed.Results {
			if u := strings.TrimSpace(it.FeedURL); u != "" {
				return u, nil
			}
		}
	}

	if lastErr != nil {
		return "", lastErr
	}
	return "", fmt.Errorf("未在该 Apple Podcasts 链接中找到公开 RSS 地址")
}

func resolveSpotifySource(ctx context.Context, client *http.Client, canonicalURL, originalURL string) (*ResolvedSource, error) {
	u, _ := url.Parse(canonicalURL)
	p := ""
	if u != nil {
		p = strings.ToLower(u.Path)
	}
	if !strings.Contains(p, "/show/") && !strings.Contains(p, "/episode/") {
		return nil, fmt.Errorf("仅支持 Spotify 节目 (/show/) 或单集 (/episode/) 链接")
	}

	var oembedTitle string
	oembedURL := fmt.Sprintf("%s/oembed?url=%s", spotifyOEmbedBase, url.QueryEscape(canonicalURL))
	if body, _, _, err := fetchURLText(ctx, client, oembedURL, browserUserAgentValue); err == nil {
		var oe struct {
			Title string `json:"title"`
		}
		if json.Unmarshal([]byte(body), &oe) == nil {
			oembedTitle = strings.TrimSpace(oe.Title)
		}
	}

	var showName string
	if pageHTML, _, _, err := fetchURLText(ctx, client, canonicalURL, browserUserAgentValue); err == nil {
		showName = extractSpotifyShowName(pageHTML, oembedTitle, strings.Contains(p, "/show/"))
	}
	if showName == "" {
		showName = oembedTitle
	}
	if showName == "" {
		return nil, fmt.Errorf("未能从 Spotify 页面提取节目标题，请确认链接有效或配置网络代理")
	}

	candidates, err := lookupRSSByTitle(ctx, client, showName)
	if err != nil || len(candidates) == 0 {
		return nil, fmt.Errorf("未在公开播客目录中找到 Spotify 节目「%s」对应的 RSS（可能是平台独占节目）", showName)
	}

	best := candidates[0]
	for i := range candidates {
		candidates[i].Source = PlatformSpotify
		candidates[i].SourceLabel = PlatformLabel(PlatformSpotify)
		candidates[i].ResolvedFrom = canonicalURL
	}
	var extras []SearchResult
	if len(candidates) > 1 {
		limit := len(candidates)
		if limit > 4 {
			limit = 4
		}
		extras = candidates[1:limit]
	}

	return &ResolvedSource{
		Platform:      PlatformSpotify,
		PlatformLabel: PlatformLabel(PlatformSpotify),
		FeedURL:       best.FeedURL,
		OriginalURL:   originalURL,
		ExtraResults:  extras,
	}, nil
}

func extractSpotifyShowName(pageHTML, oembedTitle string, isShowURL bool) string {
	metaTags := extractMetaTagMap(pageHTML)
	pageTitle := ""
	if m := reTitleTag.FindStringSubmatch(pageHTML); len(m) >= 2 {
		pageTitle = strings.TrimSpace(html.UnescapeString(reAnyTag.ReplaceAllString(m[1], " ")))
	}

	if isShowURL {
		if creator := strings.TrimSpace(metaTags["og:title"]); creator != "" {
			return creator
		}
		if pageTitle != "" {
			left := strings.SplitN(pageTitle, " | ", 2)[0]
			left = strings.TrimSpace(left)
			if left != "" {
				return left
			}
		}
		return oembedTitle
	}

	if pageTitle != "" {
		left := strings.SplitN(pageTitle, " | ", 2)[0]
		left = strings.TrimSpace(left)
		if oembedTitle != "" && strings.HasPrefix(left, oembedTitle) {
			rest := strings.TrimSpace(left[len(oembedTitle):])
			rest = strings.TrimLeft(rest, " -–—|:")
			if rest != "" {
				return strings.TrimSpace(rest)
			}
		}
		for _, sep := range []string{" - ", " — ", " – "} {
			if idx := strings.LastIndex(left, sep); idx > 0 {
				candidate := strings.TrimSpace(left[idx+len(sep):])
				if candidate != "" {
					return candidate
				}
			}
		}
	}

	if ogDesc := metaTags["og:description"]; ogDesc != "" {
		if idx := strings.Index(ogDesc, " · "); idx > 0 {
			prefix := strings.TrimSpace(ogDesc[:idx])
			prefix = strings.TrimPrefix(prefix, "Listen to this episode from ")
			prefix = strings.TrimSpace(prefix)
			if prefix != "" && !strings.EqualFold(prefix, oembedTitle) {
				return prefix
			}
		}
	}
	return oembedTitle
}

func resolveWebPodcastSource(ctx context.Context, client *http.Client, canonicalURL, originalURL, platform string) (*ResolvedSource, error) {
	body, contentType, finalURL, err := fetchURLText(ctx, client, canonicalURL, browserUserAgentValue)
	if err != nil {
		return nil, fmt.Errorf("访问 %s 页面失败: %w", PlatformLabel(platform), err)
	}
	if finalURL == "" {
		finalURL = canonicalURL
	}

	trimmed := strings.TrimSpace(body)
	lowerCT := strings.ToLower(contentType)
	if strings.HasPrefix(trimmed, "<?xml") || strings.HasPrefix(trimmed, "<rss") || strings.HasPrefix(trimmed, "<feed") ||
		strings.Contains(lowerCT, "rss+xml") || strings.Contains(lowerCT, "atom+xml") || strings.Contains(lowerCT, "application/xml") || strings.Contains(lowerCT, "text/xml") {
		return &ResolvedSource{
			Platform:      PlatformRSS,
			PlatformLabel: PlatformLabel(PlatformRSS),
			FeedURL:       finalURL,
			OriginalURL:   originalURL,
		}, nil
	}

	// Layer 1: HTML <link rel="alternate" type="application/rss+xml|atom+xml">
	if rssURL := discoverRSSLinkInHTML(body, finalURL); rssURL != "" {
		return &ResolvedSource{
			Platform:      platform,
			PlatformLabel: PlatformLabel(platform),
			FeedURL:       rssURL,
			OriginalURL:   originalURL,
		}, nil
	}

	// Layer 2: Platform-specific embedded feed hints (Substack API RSS / Apple Podcasts link)
	if platform == PlatformSubstack {
		if m := reSubstackFeed.FindString(body); m != "" {
			return &ResolvedSource{
				Platform:      platform,
				PlatformLabel: PlatformLabel(platform),
				FeedURL:       strings.TrimSpace(m),
				OriginalURL:   originalURL,
			}, nil
		}
	}
	if m := reApplePodcastFull.FindString(body); m != "" {
		appleURL := "https://" + m
		if rssURL, aErr := resolveApplePodcastFeedURL(ctx, client, appleURL); aErr == nil && rssURL != "" {
			return &ResolvedSource{
				Platform:      platform,
				PlatformLabel: PlatformLabel(platform),
				FeedURL:       rssURL,
				OriginalURL:   originalURL,
			}, nil
		}
	}

	// Extract metadata and fallback audio URL via JSON-LD / HTML5 <audio> / OG
	parsedFallback, showTitleHint := parseWebPodcastHTML(body, finalURL, platform)

	// Substack paywall detection
	if platform == PlatformSubstack && reSubstackPaywall.MatchString(body) && (parsedFallback == nil || len(parsedFallback.Episodes) == 0) {
		return nil, fmt.Errorf("该 Substack 单集为付费订阅内容，未公开音频或公共 RSS；请从 Substack 获取您的个人私密 RSS 链接后订阅")
	}

	// Layer 3: Reverse lookup public RSS by show title (especially useful for Overcast/Pocket Casts/Castro/Castbox/Snipd)
	if showTitleHint != "" {
		if candidates, lErr := lookupRSSByTitleStrict(ctx, client, showTitleHint); lErr == nil && len(candidates) > 0 {
			for i := range candidates {
				candidates[i].Source = platform
				candidates[i].SourceLabel = PlatformLabel(platform)
				candidates[i].ResolvedFrom = finalURL
			}
			var extras []SearchResult
			if len(candidates) > 1 {
				limit := len(candidates)
				if limit > 4 {
					limit = 4
				}
				extras = candidates[1:limit]
			}
			return &ResolvedSource{
				Platform:      platform,
				PlatformLabel: PlatformLabel(platform),
				FeedURL:       candidates[0].FeedURL,
				OriginalURL:   originalURL,
				ExtraResults:  extras,
			}, nil
		}
	}

	// Layer 4: Direct episode audio fallback extracted from JSON-LD / <audio> / OG
	if parsedFallback != nil && len(parsedFallback.Episodes) > 0 {
		return &ResolvedSource{
			Platform:      platform,
			PlatformLabel: PlatformLabel(platform),
			FeedURL:       finalURL,
			OriginalURL:   originalURL,
			ParsedFeed:    parsedFallback,
		}, nil
	}

	return nil, fmt.Errorf("未在该 %s 页面中发现公开 RSS 地址或可直接抓取的音频资源", PlatformLabel(platform))
}

func fetchURLText(ctx context.Context, client *http.Client, targetURL, userAgent string) (body, contentType, finalURL string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", "", "", err
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,application/json;q=0.8,*/*;q=0.7")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxHTMLProbeBytes))
	if err != nil {
		return "", "", "", err
	}
	resolved := targetURL
	if resp.Request != nil && resp.Request.URL != nil {
		resolved = resp.Request.URL.String()
	}
	return string(raw), resp.Header.Get("Content-Type"), resolved, nil
}

func parseTagAttrs(attrStr string) map[string]string {
	out := make(map[string]string)
	for _, m := range reTagAttr.FindAllStringSubmatch(attrStr, -1) {
		key := strings.ToLower(strings.TrimSpace(m[1]))
		val := m[2]
		if val == "" && m[3] != "" {
			val = m[3]
		} else if val == "" && m[4] != "" {
			val = m[4]
		}
		if key != "" {
			out[key] = html.UnescapeString(strings.TrimSpace(val))
		}
	}
	return out
}

func resolveRelURL(baseStr, refStr string) string {
	refStr = strings.TrimSpace(refStr)
	if refStr == "" {
		return ""
	}
	base, err := url.Parse(baseStr)
	if err != nil {
		return refStr
	}
	ref, err := url.Parse(refStr)
	if err != nil {
		return refStr
	}
	return base.ResolveReference(ref).String()
}

func discoverRSSLinkInHTML(pageHTML, pageURL string) string {
	for _, m := range reLinkTag.FindAllStringSubmatch(pageHTML, -1) {
		attrs := parseTagAttrs(m[1])
		rel := strings.ToLower(attrs["rel"])
		typ := strings.ToLower(attrs["type"])
		href := strings.TrimSpace(attrs["href"])
		if href == "" {
			continue
		}
		if strings.Contains(rel, "alternate") && (strings.Contains(typ, "rss+xml") || strings.Contains(typ, "atom+xml")) {
			return resolveRelURL(pageURL, href)
		}
	}
	return ""
}

func extractMetaTagMap(pageHTML string) map[string]string {
	tags := make(map[string]string)
	for _, m := range reMetaTag.FindAllStringSubmatch(pageHTML, -1) {
		attrs := parseTagAttrs(m[1])
		key := strings.ToLower(strings.TrimSpace(attrs["property"]))
		if key == "" {
			key = strings.ToLower(strings.TrimSpace(attrs["name"]))
		}
		val := strings.TrimSpace(attrs["content"])
		if key != "" && val != "" {
			if _, exists := tags[key]; !exists {
				tags[key] = val
			}
		}
	}
	return tags
}

func iterJSONLDObjects(pageHTML string) []map[string]any {
	var out []map[string]any
	for _, m := range reJSONLDScript.FindAllStringSubmatch(pageHTML, -1) {
		raw := strings.TrimSpace(m[1])
		if raw == "" {
			continue
		}
		var parsed any
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			continue
		}
		stack := []any{parsed}
		for len(stack) > 0 {
			n := len(stack) - 1
			item := stack[n]
			stack = stack[:n]
			switch v := item.(type) {
			case []any:
				for i := len(v) - 1; i >= 0; i-- {
					stack = append(stack, v[i])
				}
			case map[string]any:
				out = append(out, v)
				if graph, ok := v["@graph"].([]any); ok {
					for i := len(graph) - 1; i >= 0; i-- {
						stack = append(stack, graph[i])
					}
				}
			}
		}
	}
	return out
}

func jsonLDHasType(obj map[string]any, targets ...string) bool {
	want := make(map[string]bool, len(targets))
	for _, t := range targets {
		want[strings.ToLower(t)] = true
	}
	switch v := obj["@type"].(type) {
	case string:
		return want[strings.ToLower(strings.TrimSpace(v))]
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && want[strings.ToLower(strings.TrimSpace(s))] {
				return true
			}
		}
	}
	return false
}

func extractJSONLDString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case map[string]any:
		for _, k := range []string{"contentUrl", "url", "@id", "name"} {
			if s, ok := x[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	case []any:
		for _, item := range x {
			if s := extractJSONLDString(item); s != "" {
				return s
			}
		}
	}
	return ""
}

func parseISO8601Duration(v any) int {
	switch x := v.(type) {
	case float64:
		if x > 0 {
			return int(x + 0.5)
		}
		return 0
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0
		}
		if strings.HasPrefix(strings.ToUpper(s), "P") {
			reISO := regexp.MustCompile(`(?i)^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+(?:\.\d+)?)S)?)?$`)
			if m := reISO.FindStringSubmatch(s); len(m) == 5 && (m[1] != "" || m[2] != "" || m[3] != "" || m[4] != "") {
				d, _ := strconv.Atoi(m[1])
				h, _ := strconv.Atoi(m[2])
				mn, _ := strconv.Atoi(m[3])
				sec, _ := strconv.ParseFloat(m[4], 64)
				return d*86400 + h*3600 + mn*60 + int(sec+0.5)
			}
		}
		return ParseDuration(s)
	default:
		return 0
	}
}

func stripURLFragment(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return strings.TrimSpace(raw)
	}
	u.Fragment = ""
	return u.String()
}

func parseWebPodcastHTML(pageHTML, pageURL, platform string) (parsed *ParsedFeed, showTitleHint string) {
	metaTags := extractMetaTagMap(pageHTML)

	var epTitle, showTitle, author, desc, pubRaw, coverURL, audioURL, audioMime string
	var durationSec int

	for _, obj := range iterJSONLDObjects(pageHTML) {
		if jsonLDHasType(obj, "PodcastSeries", "RadioSeries") {
			if showTitle == "" {
				showTitle, _ = obj["name"].(string)
				showTitle = strings.TrimSpace(showTitle)
			}
			if author == "" {
				author = extractJSONLDString(obj["author"])
			}
			if coverURL == "" {
				coverURL = extractJSONLDString(obj["image"])
			}
			continue
		}
		if !jsonLDHasType(obj, "PodcastEpisode", "AudioObject", "Episode") {
			continue
		}
		if epTitle == "" {
			if s, ok := obj["name"].(string); ok && strings.TrimSpace(s) != "" {
				epTitle = strings.TrimSpace(s)
			} else if s, ok := obj["headline"].(string); ok && strings.TrimSpace(s) != "" {
				epTitle = strings.TrimSpace(s)
			}
		}
		if showTitle == "" {
			if series, ok := obj["partOfSeries"].(map[string]any); ok {
				if s, ok := series["name"].(string); ok {
					showTitle = strings.TrimSpace(s)
				}
				if coverURL == "" {
					coverURL = extractJSONLDString(series["image"])
				}
			}
		}
		if desc == "" {
			if s, ok := obj["description"].(string); ok {
				desc = strings.TrimSpace(s)
			}
		}
		if pubRaw == "" {
			if s, ok := obj["datePublished"].(string); ok {
				pubRaw = strings.TrimSpace(s)
			}
		}
		if durationSec == 0 && obj["duration"] != nil {
			durationSec = parseISO8601Duration(obj["duration"])
		}
		if coverURL == "" {
			coverURL = extractJSONLDString(obj["image"])
		}
		if audioURL == "" {
			for _, key := range []string{"associatedMedia", "audio", "enclosure"} {
				if candidate := extractJSONLDString(obj[key]); candidate != "" {
					audioURL = candidate
					if mObj, ok := obj[key].(map[string]any); ok {
						if ef, ok := mObj["encodingFormat"].(string); ok {
							audioMime = strings.TrimSpace(ef)
						}
					}
					break
				}
			}
			if audioURL == "" {
				if cu, ok := obj["contentUrl"].(string); ok && strings.TrimSpace(cu) != "" {
					audioURL = strings.TrimSpace(cu)
				}
			}
		}
	}

	// HTML5 <audio> / <source>
	if audioURL == "" {
		for _, m := range reMediaTag.FindAllStringSubmatch(pageHTML, -1) {
			attrs := parseTagAttrs(m[1])
			src := strings.TrimSpace(attrs["src"])
			if src == "" {
				continue
			}
			typ := strings.ToLower(strings.TrimSpace(attrs["type"]))
			isAudioTag := strings.HasPrefix(strings.ToLower(m[0]), "<audio")
			if isAudioTag || strings.HasPrefix(typ, "audio/") || hasAudioFileExt(src) {
				audioURL = resolveRelURL(pageURL, src)
				if typ != "" {
					audioMime = typ
				}
				break
			}
		}
	}

	// data-audio-url / data-enclosure-url / data-stream-url
	if audioURL == "" {
		for _, m := range reDataAudioAttr.FindAllStringSubmatch(pageHTML, -1) {
			src := strings.TrimSpace(m[1])
			if src == "" {
				src = strings.TrimSpace(m[2])
			}
			if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "/") {
				audioURL = resolveRelURL(pageURL, src)
				break
			}
		}
	}

	// OpenGraph / Twitter audio tags
	if audioURL == "" {
		for _, k := range []string{"og:audio:secure_url", "og:audio", "twitter:player:stream"} {
			if v := strings.TrimSpace(metaTags[k]); v != "" {
				audioURL = resolveRelURL(pageURL, v)
				break
			}
		}
	}

	// Inline JSON audio URLs (e.g. Substack podcast_url)
	if audioURL == "" {
		for _, pat := range reInlineAudioURLPat {
			if m := pat.FindStringSubmatch(pageHTML); len(m) >= 2 {
				audioURL = strings.ReplaceAll(strings.TrimSpace(m[1]), `\/`, `/`)
				break
			}
		}
	}

	// Metadata fallbacks
	if epTitle == "" {
		epTitle = firstNonEmpty(metaTags["og:title"], metaTags["twitter:title"])
	}
	if epTitle == "" {
		if m := reTitleTag.FindStringSubmatch(pageHTML); len(m) >= 2 {
			epTitle = strings.TrimSpace(html.UnescapeString(reAnyTag.ReplaceAllString(m[1], " ")))
		}
	}
	if platform == PlatformOvercast && showTitle == "" && strings.Contains(epTitle, " — ") {
		parts := strings.Split(epTitle, " — ")
		if len(parts) >= 2 {
			last := strings.TrimSpace(parts[len(parts)-1])
			first := strings.TrimSpace(strings.Join(parts[:len(parts)-1], " — "))
			if first != "" && last != "" {
				epTitle = first
				showTitle = last
			}
		}
	}

	if showTitle == "" {
		siteName := strings.TrimSpace(metaTags["og:site_name"])
		if siteName != "" && !isGenericPlatformSiteName(siteName) {
			showTitle = siteName
		}
	}
	if showTitle == "" && epTitle != "" {
		showTitle = cleanShowTitleCandidate(epTitle, platform)
	}

	if desc == "" {
		desc = firstNonEmpty(metaTags["og:description"], metaTags["description"])
	}
	if coverURL == "" {
		coverURL = firstNonEmpty(metaTags["og:image"], metaTags["twitter:image"])
	}
	if coverURL != "" {
		coverURL = resolveRelURL(pageURL, coverURL)
	}

	showTitleHint = strings.TrimSpace(showTitle)
	if audioURL == "" {
		return nil, showTitleHint
	}

	cleanAudio := stripURLFragment(resolveRelURL(pageURL, audioURL))
	if epTitle == "" {
		epTitle = showTitleHint
	}
	if epTitle == "" {
		epTitle = "播客单集"
	}
	feedTitle := showTitleHint
	if feedTitle == "" {
		feedTitle = epTitle
	}
	summary := StripHTMLToText(desc)
	if summary == "" {
		summary = strings.TrimSpace(desc)
	}

	return &ParsedFeed{
		Title:       feedTitle,
		Author:      author,
		Description: summary,
		Link:        pageURL,
		ImageURL:    coverURL,
		Episodes: []ParsedEpisode{
			{
				GUID:            pageURL,
				Title:           epTitle,
				Summary:         summary,
				DescriptionHTML: desc,
				Link:            pageURL,
				AudioURL:        cleanAudio,
				ImageURL:        coverURL,
				PublishedAt:     ParsePubDate(pubRaw),
				Duration:        durationSec,
				EnclosureType:   audioMime,
			},
		},
	}, showTitleHint
}

func hasAudioFileExt(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".mp3", ".m4a", ".m4b", ".aac", ".ogg", ".opus", ".wav", ".flac", ".weba":
		return true
	default:
		return false
	}
}

func isGenericPlatformSiteName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	switch low {
	case "overcast", "pocket casts", "castro", "castbox", "snipd", "substack", "podbean", "transistor", "buzzsprout", "spotify":
		return true
	default:
		return false
	}
}

func cleanShowTitleCandidate(raw, platform string) string {
	s := strings.TrimSpace(raw)
	for _, suffix := range []string{
		" | Podcast on Spotify",
		" - Podcast on Spotify",
		" | Overcast",
		" - Overcast",
		" | Pocket Casts",
		" - Pocket Casts",
		" | Castro",
		" | Castbox",
		" | Snipd",
		" | Substack",
	} {
		if idx := strings.Index(strings.ToLower(s), strings.ToLower(suffix)); idx > 0 {
			s = strings.TrimSpace(s[:idx])
		}
	}
	if isGenericPlatformSiteName(s) || strings.EqualFold(s, PlatformLabel(platform)) {
		return ""
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func lookupRSSByTitle(ctx context.Context, client *http.Client, title string) ([]SearchResult, error) {
	return lookupRSSByTitleInternal(ctx, client, title, false)
}

func lookupRSSByTitleStrict(ctx context.Context, client *http.Client, title string) ([]SearchResult, error) {
	return lookupRSSByTitleInternal(ctx, client, title, true)
}

func lookupRSSByTitleInternal(ctx context.Context, client *http.Client, title string, strict bool) ([]SearchResult, error) {
	q := strings.TrimSpace(title)
	if q == "" {
		return nil, nil
	}
	merged := make([]SearchResult, 0, 10)
	seen := make(map[string]bool)
	for _, cc := range []string{"us", "cn"} {
		res, err := SearchApplePodcasts(ctx, client, q, cc, 8)
		if err != nil {
			continue
		}
		for _, item := range res {
			k := strings.ToLower(strings.TrimSpace(item.FeedURL))
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			merged = append(merged, item)
		}
	}
	if len(merged) == 0 {
		return nil, nil
	}

	sort.SliceStable(merged, func(i, j int) bool {
		return titleMatchScore(q, merged[i].Title) > titleMatchScore(q, merged[j].Title)
	})

	if strict && titleMatchScore(q, merged[0].Title) < 60 {
		return nil, nil
	}
	return merged, nil
}

func titleMatchScore(want, candidate string) int {
	nw := normalizeCompareTitle(want)
	nc := normalizeCompareTitle(candidate)
	if nw == "" || nc == "" {
		return 0
	}
	if nw == nc {
		return 100
	}
	if strings.Contains(nc, nw) || strings.Contains(nw, nc) {
		return 80
	}
	wRunes := []rune(nw)
	cRunes := []rune(nc)
	if len(wRunes) == 0 || len(cRunes) == 0 {
		return 0
	}
	wSet := make(map[rune]bool, len(wRunes))
	for _, r := range wRunes {
		wSet[r] = true
	}
	common := 0
	for _, r := range cRunes {
		if wSet[r] {
			common++
		}
	}
	denom := len(wRunes)
	if len(cRunes) > denom {
		denom = len(cRunes)
	}
	return (common * 70) / denom
}

func normalizeCompareTitle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = reNonWordNorm.ReplaceAllString(s, "")
	return s
}
