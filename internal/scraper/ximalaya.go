package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type XimalayaClient struct {
	http    *http.Client
	baseURL string
}

func NewXimalayaClient() *XimalayaClient {
	return &XimalayaClient{
		http:    &http.Client{Timeout: 8 * time.Second},
		baseURL: "https://www.ximalaya.com",
	}
}

type ximalayaSearchResp struct {
	Ret  int `json:"ret"`
	Data struct {
		Album struct {
			Docs []struct {
				AlbumID      int64  `json:"albumId"`
				Title        string `json:"title"`
				Intro        string `json:"intro"`
				CoverPath    string `json:"coverPath"`
				Nickname     string `json:"nickname"`
				CategoryName string `json:"categoryTitle"`
			} `json:"docs"`
		} `json:"album"`
	} `json:"data"`
}

func (c *XimalayaClient) Search(ctx context.Context, query string, limit int) ([]BookCandidate, error) {
	if limit <= 0 {
		limit = 6
	}
	base := strings.TrimRight(c.baseURL, "/")
	u := fmt.Sprintf("%s/revision/search/main?core=album&kw=%s&page=1&rows=%d&spellchecker=true",
		base, url.QueryEscape(query), limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://www.ximalaya.com/")
	req.Header.Set("Accept", "application/json, text/plain, */*")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ximalaya status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var parsed ximalayaSearchResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if parsed.Ret != 200 && parsed.Ret != 0 && len(parsed.Data.Album.Docs) == 0 {
		return nil, nil
	}

	out := make([]BookCandidate, 0, len(parsed.Data.Album.Docs))
	for _, doc := range parsed.Data.Album.Docs {
		title := stripHTML(doc.Title)
		if title == "" {
			continue
		}
		cover := strings.TrimSpace(doc.CoverPath)
		if strings.HasPrefix(cover, "//") {
			cover = "https:" + cover
		}
		out = append(out, BookCandidate{
			Source:      "ximalaya",
			SourceID:    fmt.Sprintf("%d", doc.AlbumID),
			Title:       title,
			Narrator:    strings.TrimSpace(doc.Nickname),
			Genre:       strings.TrimSpace(doc.CategoryName),
			Description: stripHTML(doc.Intro),
			CoverURL:    cover,
		})
	}
	return out, nil
}
