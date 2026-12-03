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

type DedaoClient struct {
	http    *http.Client
	baseURL string
}

func NewDedaoClient() *DedaoClient {
	return &DedaoClient{
		http:    &http.Client{Timeout: 6 * time.Second},
		baseURL: "https://www.dedao.cn",
	}
}

func (c *DedaoClient) ID() string   { return "dedao" }
func (c *DedaoClient) Name() string { return "得到" }

type dedaoTophitsReq struct {
	Content  string `json:"content"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
}

type dedaoLayerItem struct {
	ID            json.Number `json:"id"`
	Title         string      `json:"Title"`
	SubTitle      string      `json:"subTitle"`
	SecondTitle   string      `json:"secondTitle"`
	DescribeTitle string      `json:"describeTitle"`
	Content       string      `json:"content"`
	Author        string      `json:"author"`
	Image         string      `json:"image"`
}

type dedaoTophitsResp struct {
	C struct {
		Status struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		} `json:"status"`
		Data struct {
			ModuleList []struct {
				HeadModule struct {
					Module string `json:"module"`
				} `json:"headModule"`
				LayerDataList []dedaoLayerItem `json:"layerDataList"`
			} `json:"moduleList"`
		} `json:"data"`
	} `json:"c"`
}

func (c *DedaoClient) Search(ctx context.Context, q SearchQuery) ([]BookCandidate, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 6
	}
	payload, err := json.Marshal(dedaoTophitsReq{
		Content:  q.Title,
		Page:     1,
		PageSize: limit,
	})
	if err != nil {
		return nil, err
	}

	base := strings.TrimRight(c.baseURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/search/pc/tophits", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Origin", "https://www.dedao.cn")
	req.Header.Set("Referer", "https://www.dedao.cn/")
	req.Header.Set("User-Agent", defaultBrowserUA)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dedao status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var parsed dedaoTophitsResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if parsed.C.Status.Code != 0 && parsed.C.Status.Code != 200 {
		return nil, fmt.Errorf("dedao api code %d: %s", parsed.C.Status.Code, parsed.C.Status.Msg)
	}

	byModule := make(map[string][]dedaoLayerItem)
	for _, m := range parsed.C.Data.ModuleList {
		mod := strings.TrimSpace(m.HeadModule.Module)
		if mod == "storytell" || mod == "class" || mod == "ebook" {
			byModule[mod] = append(byModule[mod], m.LayerDataList...)
		}
	}

	out := make([]BookCandidate, 0, limit)
	seen := make(map[string]bool)
	for _, mod := range []string{"storytell", "class", "ebook"} {
		for _, item := range byModule[mod] {
			if len(out) >= limit {
				return out, nil
			}
			title := stripHTML(item.Title)
			if title == "" {
				continue
			}
			sid := strings.TrimSpace(item.ID.String())
			key := mod + ":" + sid + ":" + title
			if sid != "" && seen[sid] {
				continue
			}
			if seen[key] {
				continue
			}
			if sid != "" {
				seen[sid] = true
			}
			seen[key] = true

			cand := BookCandidate{
				Source:   c.ID(),
				SourceID: sid,
				Title:    title,
				Subtitle: stripHTML(item.SubTitle),
				CoverURL: normalizeCoverURL(item.Image),
			}
			author := stripHTML(item.Author)
			switch mod {
			case "storytell":
				cand.Narrator = author
				cand.Genre = "得到听书"
				cand.Description = firstNonEmpty(stripHTML(item.DescribeTitle), stripHTML(item.Content))
			case "class":
				cand.Author = author
				cand.Narrator = author
				cand.Genre = "得到课程"
				cand.Description = firstNonEmpty(stripHTML(item.SecondTitle), stripHTML(item.Content))
			case "ebook":
				cand.Author = firstNonEmpty(author, stripHTML(item.DescribeTitle))
				cand.Genre = "得到电子书"
				cand.Description = stripHTML(item.Content)
			}
			out = append(out, cand)
		}
	}
	return out, nil
}
