package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type DoubanClient struct {
	http    *http.Client
	baseURL string
}

func NewDoubanClient() *DoubanClient {
	return &DoubanClient{
		http:    &http.Client{Timeout: 8 * time.Second},
		baseURL: "https://book.douban.com",
	}
}

type doubanSuggestItem struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	AuthorName string `json:"author_name"`
	Pic        string `json:"pic"`
	Year       string `json:"year"`
	SubTitle   string `json:"sub_title"`
	Type       string `json:"type"`
}

func (c *DoubanClient) Search(ctx context.Context, query string, limit int) ([]BookCandidate, error) {
	if limit <= 0 {
		limit = 5
	}
	base := strings.TrimRight(c.baseURL, "/")
	u := fmt.Sprintf("%s/j/subject_suggest?q=%s", base, url.QueryEscape(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://book.douban.com/")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("douban status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var items []doubanSuggestItem
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, err
	}

	out := make([]BookCandidate, 0, minInt(limit, len(items)))
	for _, it := range items {
		if len(out) >= limit {
			break
		}
		if it.Type != "" && it.Type != "b" && it.Type != "book" {
			continue
		}
		title := strings.TrimSpace(it.Title)
		if title == "" {
			continue
		}
		year, _ := strconv.Atoi(strings.TrimSpace(it.Year))
		out = append(out, BookCandidate{
			Source:   "douban",
			SourceID: strings.TrimSpace(it.ID),
			Title:    title,
			Subtitle: strings.TrimSpace(it.SubTitle),
			Author:   strings.TrimSpace(it.AuthorName),
			Year:     year,
			CoverURL: strings.TrimSpace(it.Pic),
		})
	}
	return out, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
