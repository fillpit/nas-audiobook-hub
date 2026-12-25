package api

import (
	"net/http"
	"strconv"
	"strings"

	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/db"
)

type globalSearchResponse struct {
	Query                string              `json:"query"`
	Books                []db.Book           `json:"books"`
	BooksTotal           int                 `json:"booksTotal"`
	Podcasts             []db.Podcast        `json:"podcasts"`
	PodcastsTotal        int                 `json:"podcastsTotal"`
	PodcastEpisodes      []db.PodcastEpisode `json:"podcastEpisodes"`
	PodcastEpisodesTotal int                 `json:"podcastEpisodesTotal"`
	Authors              []db.FacetItem      `json:"authors"`
	Narrators            []db.FacetItem      `json:"narrators"`
}

func clampLimit(raw string, def, max int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

func filterFacetsByQuery(items []db.FacetItem, lowerQ string, limit int) []db.FacetItem {
	out := make([]db.FacetItem, 0)
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.Name), lowerQ) {
			out = append(out, it)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func (s *Server) handleGlobalSearch(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if u == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "未授权"})
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	booksLimit := clampLimit(r.URL.Query().Get("booksLimit"), 12, 50)
	podcastsLimit := clampLimit(r.URL.Query().Get("podcastsLimit"), 12, 50)
	episodesLimit := clampLimit(r.URL.Query().Get("episodesLimit"), 20, 50)

	resp := globalSearchResponse{
		Query:           q,
		Books:           []db.Book{},
		Podcasts:        []db.Podcast{},
		PodcastEpisodes: []db.PodcastEpisode{},
		Authors:         []db.FacetItem{},
		Narrators:       []db.FacetItem{},
	}

	if q == "" {
		writeJSON(w, http.StatusOK, resp)
		return
	}

	ctx := r.Context()
	lowerQ := strings.ToLower(q)

	if u.CanAccessAudiobooks() {
		books, total, err := s.DB.ListBooks(ctx, db.BookFilter{
			Query:    q,
			Limit:    booksLimit,
			Username: u.Username,
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if books != nil {
			resp.Books = books
		}
		resp.BooksTotal = total

		if authors, err := s.DB.ListFacets(ctx, "author"); err == nil {
			resp.Authors = filterFacetsByQuery(authors, lowerQ, 8)
		}
		if narrators, err := s.DB.ListFacets(ctx, "narrator"); err == nil {
			resp.Narrators = filterFacetsByQuery(narrators, lowerQ, 8)
		}
	}

	if u.CanAccessPodcasts() {
		pods, err := s.DB.ListPodcasts(ctx, db.PodcastFilter{Query: q})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		resp.PodcastsTotal = len(pods)
		if len(pods) > podcastsLimit {
			pods = pods[:podcastsLimit]
		}
		if pods != nil {
			resp.Podcasts = pods
		}

		eps, epTotal, err := s.DB.SearchPodcastEpisodes(ctx, u.Username, q, episodesLimit)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if eps != nil {
			resp.PodcastEpisodes = eps
		}
		resp.PodcastEpisodesTotal = epTotal
	}

	writeJSON(w, http.StatusOK, resp)
}
