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

type MaoerClient struct {
	http    *http.Client
	baseURL string
}

func NewMaoerClient() *MaoerClient {
	return &MaoerClient{
		http:    &http.Client{Timeout: 6 * time.Second},
		baseURL: "https://www.missevan.com",
	}
}

func (c *MaoerClient) ID() string   { return "maoer" }
func (c *MaoerClient) Name() string { return "猫耳 FM" }

type maoerSearchResp struct {
	Success bool `json:"success"`
	Info    struct {
		Datas []struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			Cover       string `json:"cover"`
			Abstract    string `json:"abstract"`
			Author      string `json:"author"`
			TypeName    string `json:"type_name"`
			CatalogName string `json:"catalog_name"`
		} `json:"Datas"`
	} `json:"info"`
}

func (c *MaoerClient) Search(ctx context.Context, q SearchQuery) ([]BookCandidate, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 6
	}
	base := strings.TrimRight(c.baseURL, "/")
	u := fmt.Sprintf("%s/dramaapi/search?s=%s&page=1", base, url.QueryEscape(q.Title))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	req.Header.Set("Referer", "https://www.missevan.com/")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("maoer status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var parsed maoerSearchResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if !parsed.Success && len(parsed.Info.Datas) == 0 {
		return nil, fmt.Errorf("maoer search returned success=false")
	}

	out := make([]BookCandidate, 0, minInt(limit, len(parsed.Info.Datas)))
	for _, d := range parsed.Info.Datas {
		if len(out) >= limit {
			break
		}
		title := stripHTML(d.Name)
		if title == "" {
			continue
		}
		genre := firstNonEmpty(strings.TrimSpace(d.TypeName), strings.TrimSpace(d.CatalogName), "广播剧")
		out = append(out, BookCandidate{
			Source:      c.ID(),
			SourceID:    fmt.Sprintf("%d", d.ID),
			Title:       title,
			Author:      stripHTML(d.Author),
			Genre:       genre,
			Description: stripHTML(d.Abstract),
			CoverURL:    normalizeCoverURL(d.Cover),
		})
	}
	return out, nil
}
