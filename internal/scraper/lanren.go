package scraper

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type LanrenClient struct {
	http    *http.Client
	baseURL string
}

func NewLanrenClient() *LanrenClient {
	return &LanrenClient{
		http:    &http.Client{Timeout: 6 * time.Second},
		baseURL: "https://www.lrts.me",
	}
}

func (c *LanrenClient) ID() string   { return "lanren" }
func (c *LanrenClient) Name() string { return "懒人听书" }

var (
	reLanrenItem     = regexp.MustCompile(`<li class="book-item"[^>]*>([\s\S]*?)</li>`)
	reLanrenID       = regexp.MustCompile(`<a[^>]*href="/book/(\d+)"`)
	reLanrenCover    = regexp.MustCompile(`<img[^>]*src="([^"]+)"`)
	reLanrenTitle    = regexp.MustCompile(`<a class="book-item-name"[^>]*>([\s\S]*?)</a>`)
	reLanrenAuthor   = regexp.MustCompile(`原著[：:]?\s*</span>\s*<a[^>]*>([\s\S]*?)</a>`)
	reLanrenNarrator = regexp.MustCompile(`主播[：:]?\s*</span>\s*<a[^>]*>([\s\S]*?)</a>`)
	reLanrenDesc     = regexp.MustCompile(`<p class="book-item-desc weaken">([\s\S]*?)</p>`)
)

func firstSubmatch(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func (c *LanrenClient) Search(ctx context.Context, q SearchQuery) ([]BookCandidate, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 6
	}
	base := strings.TrimRight(c.baseURL, "/")
	u := fmt.Sprintf("%s/search/book/%s", base, url.PathEscape(q.Title))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	req.Header.Set("Referer", "https://www.lrts.me/")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lanren status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	blocks := reLanrenItem.FindAllStringSubmatch(string(body), limit)
	out := make([]BookCandidate, 0, len(blocks))
	for _, blk := range blocks {
		if len(blk) < 2 {
			continue
		}
		itemHTML := blk[1]
		title := stripHTML(firstSubmatch(reLanrenTitle, itemHTML))
		if title == "" {
			continue
		}
		out = append(out, BookCandidate{
			Source:      c.ID(),
			SourceID:    strings.TrimSpace(firstSubmatch(reLanrenID, itemHTML)),
			Title:       title,
			Author:      stripHTML(firstSubmatch(reLanrenAuthor, itemHTML)),
			Narrator:    stripHTML(firstSubmatch(reLanrenNarrator, itemHTML)),
			Genre:       "有声书",
			Description: stripHTML(firstSubmatch(reLanrenDesc, itemHTML)),
			CoverURL:    normalizeCoverURL(firstSubmatch(reLanrenCover, itemHTML)),
		})
	}
	return out, nil
}
