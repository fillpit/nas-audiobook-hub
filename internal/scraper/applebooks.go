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

type AppleBooksClient struct {
	http    *http.Client
	baseURL string
}

func NewAppleBooksClient() *AppleBooksClient {
	return &AppleBooksClient{
		http:    &http.Client{Timeout: 6 * time.Second},
		baseURL: "https://itunes.apple.com",
	}
}

func (c *AppleBooksClient) ID() string   { return "applebooks" }
func (c *AppleBooksClient) Name() string { return "Apple Books" }

type itunesBookResp struct {
	ResultCount int `json:"resultCount"`
	Results     []struct {
		TrackID        int64    `json:"trackId"`
		CollectionID   int64    `json:"collectionId"`
		TrackName      string   `json:"trackName"`
		CollectionName string   `json:"collectionName"`
		ArtistName     string   `json:"artistName"`
		ArtworkURL100  string   `json:"artworkUrl100"`
		ReleaseDate    string   `json:"releaseDate"`
		PrimaryGenre   string   `json:"primaryGenreName"`
		Genres         []string `json:"genres"`
		Description    string   `json:"description"`
	} `json:"results"`
}

func (c *AppleBooksClient) Search(ctx context.Context, q SearchQuery) ([]BookCandidate, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 5
	}
	query := q.Title
	if q.Author != "" {
		query = q.Author + " " + q.Title
	}
	var all []BookCandidate
	for _, mediaType := range []string{"audiobook", "ebook"} {
		items, err := c.searchMedia(ctx, query, mediaType, limit)
		if err != nil {
			continue
		}
		all = append(all, items...)
		if len(all) >= limit {
			break
		}
	}
	return all, nil
}

func (c *AppleBooksClient) searchMedia(ctx context.Context, query, mediaType string, limit int) ([]BookCandidate, error) {
	base := strings.TrimRight(c.baseURL, "/")
	u := fmt.Sprintf("%s/search?term=%s&media=%s&country=CN&limit=%d",
		base, url.QueryEscape(query), url.QueryEscape(mediaType), limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "StoryHub/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("applebooks status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var parsed itunesBookResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}

	out := make([]BookCandidate, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		title := strings.TrimSpace(r.TrackName)
		if title == "" {
			title = strings.TrimSpace(r.CollectionName)
		}
		if title == "" {
			continue
		}
		id := r.TrackID
		if id == 0 {
			id = r.CollectionID
		}
		cover := strings.ReplaceAll(r.ArtworkURL100, "100x100bb", "600x600bb")
		year := 0
		if len(r.ReleaseDate) >= 4 {
			if t, err := time.Parse("2006", r.ReleaseDate[:4]); err == nil {
				year = t.Year()
			}
		}
		genre := strings.TrimSpace(r.PrimaryGenre)
		if genre == "" && len(r.Genres) > 0 {
			genre = strings.TrimSpace(r.Genres[0])
		}
		out = append(out, BookCandidate{
			Source:      "applebooks",
			SourceID:    fmt.Sprintf("%d", id),
			Title:       title,
			Author:      strings.TrimSpace(r.ArtistName),
			Year:        year,
			Genre:       genre,
			Description: stripHTML(r.Description),
			CoverURL:    cover,
		})
	}
	return out, nil
}
