package scraper

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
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
		http:    &http.Client{Timeout: 6 * time.Second},
		baseURL: "https://www.ximalaya.com",
	}
}

func (c *XimalayaClient) ID() string   { return "ximalaya" }
func (c *XimalayaClient) Name() string { return "喜马拉雅" }

type ximalayaSearchResp struct {
	Ret  int    `json:"ret"`
	Msg  string `json:"msg"`
	Data struct {
		Reason string `json:"reason"`
		Result struct {
			Response struct {
				Docs []struct {
					ID            int64  `json:"id"`
					Title         string `json:"title"`
					Intro         string `json:"intro"`
					CoverPath     string `json:"cover_path"`
					Nickname      string `json:"nickname"`
					CategoryTitle string `json:"category_title"`
					CreatedAt     int64  `json:"created_at"`
				} `json:"docs"`
			} `json:"response"`
		} `json:"result"`
	} `json:"data"`
}

func (c *XimalayaClient) fetchSign(ctx context.Context) string {
	base := strings.TrimRight(c.baseURL, "/")
	serverTS := fmt.Sprintf("%d", time.Now().UnixMilli())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/revision/time", nil)
	if err == nil {
		req.Header.Set("User-Agent", defaultBrowserUA)
		req.Header.Set("Referer", "https://www.ximalaya.com/")
		req.Header.Set("Cache-Control", "no-cache")
		if resp, doErr := c.http.Do(req); doErr == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				if raw, rErr := io.ReadAll(io.LimitReader(resp.Body, 128)); rErr == nil {
					if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
						serverTS = trimmed
					}
				}
			}
		}
	}

	sum := md5.Sum([]byte("himalaya-" + serverTS))
	hashHex := hex.EncodeToString(sum[:])
	r1 := rand.Intn(100)
	r2 := rand.Intn(100)
	nowMs := time.Now().UnixMilli()
	return fmt.Sprintf("%s(%d)%s(%d)%d", hashHex, r1, serverTS, r2, nowMs)
}

func (c *XimalayaClient) Search(ctx context.Context, q SearchQuery) ([]BookCandidate, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 6
	}
	base := strings.TrimRight(c.baseURL, "/")
	sign := c.fetchSign(ctx)
	u := fmt.Sprintf("%s/revision/search?core=album&spellchecker=true&rows=%d&condition=relation&device=web&kw=%s&page=1",
		base, limit, url.QueryEscape(q.Title))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	req.Header.Set("Referer", "https://www.ximalaya.com/")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("xm-sign", sign)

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
	docs := parsed.Data.Result.Response.Docs
	if len(docs) == 0 && parsed.Data.Reason != "" {
		return nil, fmt.Errorf("ximalaya risk control: %s", parsed.Data.Reason)
	}

	out := make([]BookCandidate, 0, len(docs))
	for _, doc := range docs {
		title := stripHTML(doc.Title)
		if title == "" {
			continue
		}
		year := 0
		if doc.CreatedAt > 0 {
			year = time.UnixMilli(doc.CreatedAt).Year()
		}
		out = append(out, BookCandidate{
			Source:      c.ID(),
			SourceID:    fmt.Sprintf("%d", doc.ID),
			Title:       title,
			Narrator:    strings.TrimSpace(doc.Nickname),
			Year:        year,
			Genre:       strings.TrimSpace(doc.CategoryTitle),
			Description: stripHTML(doc.Intro),
			CoverURL:    normalizeCoverURL(doc.CoverPath),
		})
	}
	return out, nil
}
