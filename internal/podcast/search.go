package podcast

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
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

var reApplePodcastID = regexp.MustCompile(`podcasts\.apple\.com/(?:[a-z]{2}/)?podcast/(?:[^/]+/)?id(\d+)`)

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
		"https://itunes.apple.com/search?media=podcast&entity=podcast&term=%s&country=%s&limit=%d",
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
	for _, it := range parsed.Results {
		feedURL := strings.TrimSpace(it.FeedURL)
		if feedURL == "" {
			continue
		}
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
		})
	}
	return results, nil
}

// ResolveApplePodcastFeedURL converts an Apple Podcasts web link into its underlying RSS feedUrl via lookup API.
// Non-Apple URLs are returned unchanged.
func ResolveApplePodcastFeedURL(ctx context.Context, client *http.Client, rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	m := reApplePodcastID.FindStringSubmatch(trimmed)
	if len(m) < 2 {
		return trimmed, nil
	}
	lookupURL := fmt.Sprintf("https://itunes.apple.com/lookup?id=%s&entity=podcast", m[1])
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, lookupURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("解析 Apple Podcasts 链接失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Apple Podcasts lookup 返回 HTTP %d", resp.StatusCode)
	}
	var parsed itunesSearchResp
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", fmt.Errorf("解析 Apple Podcasts lookup 响应失败: %w", err)
	}
	for _, it := range parsed.Results {
		if u := strings.TrimSpace(it.FeedURL); u != "" {
			return u, nil
		}
	}
	return "", fmt.Errorf("未在该 Apple Podcasts 链接中找到公开 RSS 地址")
}
