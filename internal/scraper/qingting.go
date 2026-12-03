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

type QingtingClient struct {
	http    *http.Client
	baseURL string
}

func NewQingtingClient() *QingtingClient {
	return &QingtingClient{
		http:    &http.Client{Timeout: 6 * time.Second},
		baseURL: "https://webbff.qtfm.cn",
	}
}

func (c *QingtingClient) ID() string   { return "qingting" }
func (c *QingtingClient) Name() string { return "蜻蜓 FM" }

type qingtingResp struct {
	Data struct {
		SearchResultsPage struct {
			SearchData []struct {
				ID          json.Number `json:"id"`
				IDStr       string      `json:"id_str"`
				Title       string      `json:"title"`
				Podcaster   string      `json:"podcaster"`
				Cover       string      `json:"cover"`
				Description string      `json:"description"`
			} `json:"searchData"`
		} `json:"searchResultsPage"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

func escapeGraphQLString(s string) string {
	r := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"\n", `\n`,
		"\r", `\r`,
		"\t", `\t`,
	)
	return r.Replace(s)
}

func (c *QingtingClient) Search(ctx context.Context, q SearchQuery) ([]BookCandidate, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 6
	}
	gql := fmt.Sprintf(`{ searchResultsPage(keyword:"%s", page:1, include:"channel_ondemand") { searchData, numFound } }`,
		escapeGraphQLString(q.Title))
	payload, err := json.Marshal(map[string]string{"query": gql})
	if err != nil {
		return nil, err
	}

	base := strings.TrimRight(c.baseURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/www", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", defaultBrowserUA)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qingting status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var parsed qingtingResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Errors) > 0 && len(parsed.Data.SearchResultsPage.SearchData) == 0 {
		return nil, fmt.Errorf("qingting graphql error: %s", parsed.Errors[0].Message)
	}

	rows := parsed.Data.SearchResultsPage.SearchData
	out := make([]BookCandidate, 0, minInt(limit, len(rows)))
	for _, it := range rows {
		if len(out) >= limit {
			break
		}
		title := stripHTML(it.Title)
		if title == "" {
			continue
		}
		sid := strings.TrimSpace(it.IDStr)
		if sid == "" {
			sid = strings.TrimSpace(it.ID.String())
		}
		out = append(out, BookCandidate{
			Source:      c.ID(),
			SourceID:    sid,
			Title:       title,
			Narrator:    strings.TrimSpace(it.Podcaster),
			Genre:       "有声书",
			Description: stripHTML(it.Description),
			CoverURL:    normalizeCoverURL(it.Cover),
		})
	}
	return out, nil
}
