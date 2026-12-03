package scraper

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type FandengClient struct {
	http    *http.Client
	baseURL string
}

func NewFandengClient() *FandengClient {
	return &FandengClient{
		http:    &http.Client{Timeout: 6 * time.Second},
		baseURL: "https://gw1-ipv6.dushu365.com",
	}
}

func (c *FandengClient) ID() string   { return "fandeng" }
func (c *FandengClient) Name() string { return "樊登读书" }

type fandengReq struct {
	KeyWord      string `json:"keyWord"`
	ResourceType int    `json:"resourceType"`
	PageNo       int    `json:"pageNo"`
	PageSize     int    `json:"pageSize"`
}

type fandengResp struct {
	Status string `json:"status"`
	Msg    string `json:"msg"`
	Data   struct {
		Book struct {
			Books []struct {
				ID          json.Number `json:"id"`
				Title       string      `json:"title"`
				Author      string      `json:"author"`
				SpeakName   string      `json:"speakName"`
				Intro       string      `json:"intro"`
				Summary     string      `json:"summary"`
				Content     string      `json:"content"`
				CoverImage  string      `json:"coverImage"`
				PublishTime int64       `json:"publishTime"`
			} `json:"books"`
		} `json:"book"`
	} `json:"data"`
}

func (c *FandengClient) Search(ctx context.Context, q SearchQuery) ([]BookCandidate, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 6
	}
	payload, err := json.Marshal(fandengReq{
		KeyWord:      q.Title,
		ResourceType: 1,
		PageNo:       1,
		PageSize:     limit,
	})
	if err != nil {
		return nil, err
	}

	base := strings.TrimRight(c.baseURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/search-orchestration-system/search/v103/search", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	req.Header.Set("User-Agent", defaultBrowserUA)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fandeng status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var parsed fandengResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if parsed.Status != "" && parsed.Status != "0000" && len(parsed.Data.Book.Books) == 0 {
		return nil, fmt.Errorf("fandeng api error %s: %s", parsed.Status, parsed.Msg)
	}

	books := parsed.Data.Book.Books
	out := make([]BookCandidate, 0, minInt(limit, len(books)))
	for _, b := range books {
		if len(out) >= limit {
			break
		}
		title := stripHTML(b.Title)
		if title == "" {
			continue
		}
		year := 0
		if b.PublishTime > 0 {
			year = time.UnixMilli(b.PublishTime).Year()
		}
		desc := firstNonEmpty(stripHTML(b.Intro), stripHTML(b.Summary), stripHTML(b.Content))
		out = append(out, BookCandidate{
			Source:      c.ID(),
			SourceID:    strings.TrimSpace(b.ID.String()),
			Title:       title,
			Author:      stripHTML(b.Author),
			Narrator:    stripHTML(b.SpeakName),
			Year:        year,
			Genre:       "讲书",
			Description: desc,
			CoverURL:    normalizeCoverURL(b.CoverImage),
		})
	}
	return out, nil
}
