package podcast

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type SearchResult struct {
	TrackID           int64  `json:"trackId"`
	Title             string `json:"title"`
	Author            string `json:"author"`
	FeedURL           string `json:"feedUrl"`
	ImageURL          string `json:"imageUrl"`
	Genre             string `json:"genre"`
	EpisodeCount      int    `json:"episodeCount"`
	Country           string `json:"country"`
	CollectionViewURL string `json:"collectionViewUrl"`
	Source            string `json:"source,omitempty"`
	SourceLabel       string `json:"sourceLabel,omitempty"`
	ResolvedFrom      string `json:"resolvedFrom,omitempty"`
	AlreadyAdded      bool   `json:"alreadyAdded,omitempty"`
	ExistingID        string `json:"existingId,omitempty"`
}

type itunesSearchResp struct {
	ResultCount int `json:"resultCount"`
	Results     []struct {
		TrackID           int64  `json:"trackId"`
		CollectionID      int64  `json:"collectionId"`
		CollectionName    string `json:"collectionName"`
		TrackName         string `json:"trackName"`
		ArtistName        string `json:"artistName"`
		FeedURL           string `json:"feedUrl"`
		ArtworkUrl600     string `json:"artworkUrl600"`
		ArtworkUrl100     string `json:"artworkUrl100"`
		PrimaryGenreName  string `json:"primaryGenreName"`
		TrackCount        int    `json:"trackCount"`
		Country           string `json:"country"`
		CollectionViewURL string `json:"collectionViewUrl"`
	} `json:"results"`
}

// SearchApplePodcasts searches the iTunes Search API for podcasts matching query.
func SearchApplePodcasts(ctx context.Context, client *http.Client, query, country string, limit int) ([]SearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []SearchResult{}, nil
	}
	if country == "" {
		country = "cn"
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	u := fmt.Sprintf(
		"%s/search?media=podcast&entity=podcast&term=%s&country=%s&limit=%d",
		itunesAPIBase,
		url.QueryEscape(q),
		url.QueryEscape(strings.ToLower(strings.TrimSpace(country))),
		limit,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("搜索 Apple Podcasts 失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Apple Podcasts 接口返回 HTTP %d", resp.StatusCode)
	}

	var parsed itunesSearchResp
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("解析 Apple Podcasts 响应失败: %w", err)
	}

	results := make([]SearchResult, 0, len(parsed.Results))
	seen := make(map[string]bool, len(parsed.Results))
	for _, it := range parsed.Results {
		feedURL := strings.TrimSpace(it.FeedURL)
		if feedURL == "" {
			continue
		}
		key := strings.ToLower(feedURL)
		if seen[key] {
			continue
		}
		seen[key] = true

		title := strings.TrimSpace(it.CollectionName)
		if title == "" {
			title = strings.TrimSpace(it.TrackName)
		}
		img := strings.TrimSpace(it.ArtworkUrl600)
		if img == "" {
			img = strings.TrimSpace(it.ArtworkUrl100)
		}
		id := it.TrackID
		if id == 0 {
			id = it.CollectionID
		}
		results = append(results, SearchResult{
			TrackID:           id,
			Title:             title,
			Author:            strings.TrimSpace(it.ArtistName),
			FeedURL:           feedURL,
			ImageURL:          img,
			Genre:             strings.TrimSpace(it.PrimaryGenreName),
			EpisodeCount:      it.TrackCount,
			Country:           strings.TrimSpace(it.Country),
			CollectionViewURL: strings.TrimSpace(it.CollectionViewURL),
			Source:            PlatformApple,
			SourceLabel:       PlatformLabel(PlatformApple),
		})
	}
	return results, nil
}

// SearchPodcastsMultiCountry searches Apple Podcasts and supplements CN queries with US results when few matches are found.
func SearchPodcastsMultiCountry(ctx context.Context, client *http.Client, query, country string, limit int) ([]SearchResult, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	cc := strings.ToLower(strings.TrimSpace(country))
	if cc == "" {
		cc = "cn"
	}
	primary, err := SearchApplePodcasts(ctx, client, query, cc, limit)
	if err != nil {
		return nil, err
	}
	if cc != "cn" || len(primary) >= 5 {
		return primary, nil
	}

	extra, extraErr := SearchApplePodcasts(ctx, client, query, "us", limit)
	if extraErr != nil || len(extra) == 0 {
		return primary, nil
	}
	seen := make(map[string]bool, len(primary))
	for _, it := range primary {
		seen[strings.ToLower(strings.TrimSpace(it.FeedURL))] = true
	}
	merged := append([]SearchResult{}, primary...)
	for _, it := range extra {
		k := strings.ToLower(strings.TrimSpace(it.FeedURL))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		merged = append(merged, it)
		if len(merged) >= limit {
			break
		}
	}
	return merged, nil
}
