package abs

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/playback"
)

func (s *Server) absPodcastLibraryObject() map[string]any {
	now := time.Now().UnixMilli()
	return map[string]any{
		"id":           PodcastLibraryID,
		"name":         "播客归档",
		"displayOrder": 2,
		"icon":         "podcast",
		"mediaType":    "podcast",
		"provider":     "itunes",
		"folders": []map[string]any{
			{
				"id":        "folder-podcasts",
				"fullPath":  s.Cfg.EffectivePodcastDir(),
				"libraryId": PodcastLibraryID,
				"addedAt":   now,
			},
		},
		"settings": map[string]any{
			"coverAspectRatio": 1,
			"disableWatcher":   false,
		},
		"createdAt":  now,
		"lastUpdate": now,
	}
}

func (s *Server) handlePodcastLibraryItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 0 {
		page = 0
	}

	rawSort := q.Get("sort")
	sortParam := "recent"
	if strings.Contains(rawSort, "title") {
		sortParam = "title"
	} else if strings.Contains(rawSort, "added") {
		sortParam = "added"
	}
	desc := q.Get("desc") == "1"

	pods, err := s.DB.ListPodcasts(r.Context(), db.PodcastFilter{
		Query: q.Get("search"),
		Sort:  sortParam,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if desc && sortParam == "title" {
		for i, j := 0, len(pods)-1; i < j; i, j = i+1, j-1 {
			pods[i], pods[j] = pods[j], pods[i]
		}
	}

	total := len(pods)
	start := page * limit
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}

	results := make([]absPodcastLibraryItem, 0, end-start)
	for _, p := range pods[start:end] {
		results = append(results, s.buildABSPodcastLibraryItem(p, nil, false))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results":  results,
		"total":    total,
		"limit":    limit,
		"page":     page,
		"sortBy":   rawSort,
		"sortDesc": desc,
	})
}

func (s *Server) handlePodcastLibraryPersonalized(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())

	inProgEps, _ := s.DB.ListInProgressPodcastEpisodes(r.Context(), u.Username, 12)
	latestEps, _, _ := s.DB.ListLatestPodcastEpisodes(r.Context(), u.Username, db.PodcastLatestFilter{
		Filter:    "unplayed",
		Limit:     12,
		SkipCount: true,
	})
	recentPods, _ := s.DB.ListPodcasts(r.Context(), db.PodcastFilter{Sort: "added"})
	podCache := make(map[string]*db.Podcast, len(recentPods))
	for i := range recentPods {
		pCopy := recentPods[i]
		podCache[pCopy.ID] = &pCopy
	}
	if len(recentPods) > 12 {
		recentPods = recentPods[:12]
	}

	missingIDs := make([]string, 0)
	seenMissing := make(map[string]struct{})
	collectMissing := func(eps []db.PodcastEpisode) {
		for _, ep := range eps {
			if _, ok := podCache[ep.PodcastID]; ok {
				continue
			}
			if _, seen := seenMissing[ep.PodcastID]; seen {
				continue
			}
			seenMissing[ep.PodcastID] = struct{}{}
			missingIDs = append(missingIDs, ep.PodcastID)
		}
	}
	collectMissing(inProgEps)
	collectMissing(latestEps)
	if len(missingIDs) > 0 {
		if fetched, err := s.DB.GetPodcastsByIDs(r.Context(), missingIDs); err == nil {
			for id, pod := range fetched {
				pCopy := pod
				podCache[id] = &pCopy
			}
		}
	}

	getPodcast := func(podcastID string) *db.Podcast {
		return podCache[podcastID]
	}

	progEntities := make([]absPodcastLibraryItem, 0, len(inProgEps))
	for _, ep := range inProgEps {
		pod := getPodcast(ep.PodcastID)
		if pod == nil {
			continue
		}
		item := s.buildABSPodcastLibraryItem(*pod, nil, false)
		recent := s.buildABSPodcastEpisode(ep, 0)
		item.RecentEpisode = &recent
		progEntities = append(progEntities, item)
	}

	newestEntities := make([]absPodcastLibraryItem, 0, len(latestEps))
	for i, ep := range latestEps {
		pod := getPodcast(ep.PodcastID)
		if pod == nil {
			continue
		}
		item := s.buildABSPodcastLibraryItem(*pod, nil, false)
		recent := s.buildABSPodcastEpisode(ep, i)
		item.RecentEpisode = &recent
		newestEntities = append(newestEntities, item)
	}

	recentEntities := make([]absPodcastLibraryItem, 0, len(recentPods))
	for _, p := range recentPods {
		recentEntities = append(recentEntities, s.buildABSPodcastLibraryItem(p, nil, false))
	}

	shelves := []map[string]any{
		{
			"id":             "continue-listening",
			"label":          "继续收听",
			"labelStringKey": "LabelContinueListening",
			"type":           "episode",
			"entities":       progEntities,
		},
		{
			"id":             "newest-episodes",
			"label":          "最新单集",
			"labelStringKey": "LabelNewestEpisodes",
			"type":           "episode",
			"entities":       newestEntities,
		},
		{
			"id":             "recently-added",
			"label":          "最近订阅",
			"labelStringKey": "LabelRecentlyAdded",
			"type":           "podcast",
			"entities":       recentEntities,
		},
	}
	writeJSON(w, http.StatusOK, shelves)
}

func (s *Server) handleLibraryRecentEpisodes(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 0 {
		page = 0
	}

	if id != PodcastLibraryID {
		if id == DefaultLibraryID && !u.CanAccessAudiobooks() {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"episodes": []any{},
			"limit":    limit,
			"page":     page,
		})
		return
	}
	if !u.CanAccessPodcasts() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	eps, _, err := s.DB.ListLatestPodcastEpisodes(r.Context(), u.Username, db.PodcastLatestFilter{
		Filter:    "all",
		Offset:    page * limit,
		Limit:     limit,
		SkipCount: true,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	episodes := make([]absPodcastEpisode, 0, len(eps))
	for i, ep := range eps {
		episodes = append(episodes, s.buildABSPodcastEpisode(ep, page*limit+i))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"episodes": episodes,
		"limit":    limit,
		"page":     page,
	})
}

func (s *Server) handlePodcastLibrarySearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	pods, err := s.DB.ListPodcasts(r.Context(), db.PodcastFilter{Query: query})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(pods) > 30 {
		pods = pods[:30]
	}

	podResults := make([]map[string]any, 0, len(pods))
	for _, p := range pods {
		podResults = append(podResults, map[string]any{
			"libraryItem": s.buildABSPodcastLibraryItem(p, nil, false),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"podcast":  podResults,
		"episodes": []any{},
		"tags":     []any{},
		"genres":   []any{},
	})
}

func (s *Server) handlePlayPodcastEpisode(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if !u.CanAccessPodcasts() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	podID := chi.URLParam(r, "id")
	epID := chi.URLParam(r, "episodeId")

	pod, err := s.DB.GetPodcastByID(r.Context(), podID)
	if err != nil || pod == nil {
		http.NotFound(w, r)
		return
	}
	ep, err := s.DB.GetPodcastEpisodeByID(r.Context(), epID, u.Username)
	if err != nil || ep == nil || ep.PodcastID != podID {
		http.NotFound(w, r)
		return
	}

	pr := ep.Progress
	currentTime := 0.0
	if pr != nil {
		currentTime = pr.PositionSec
	}

	var playReq struct {
		DeviceInfo struct {
			DeviceID string `json:"deviceId"`
		} `json:"deviceInfo"`
	}
	_ = json.NewDecoder(r.Body).Decode(&playReq)

	sess := s.playbackManager().OpenPodcastSession(u.Username, podID, epID, playReq.DeviceInfo.DeviceID)
	sessID := sess.ID

	epObj := s.buildABSPodcastEpisode(*ep, 0)
	audioTracks := []absAudioTrack{}
	if epObj.AudioTrack != nil {
		audioTracks = append(audioTracks, *epObj.AudioTrack)
	}

	dur := float64(ep.Duration)
	if dur <= 0 && pr != nil && pr.DurationSec > 0 {
		dur = pr.DurationSec
	}

	writeJSON(w, http.StatusOK, absPlaySessionResponse{
		ID:            sessID,
		UserID:        u.ID,
		LibraryID:     PodcastLibraryID,
		LibraryItemID: podID,
		EpisodeID:     epID,
		MediaType:     "podcast",
		DisplayTitle:  ep.Title,
		DisplayAuthor: pod.Author,
		Duration:      dur,
		CurrentTime:   currentTime,
		PlayMethod:    0,
		AudioTracks:   audioTracks,
		Chapters:      []absChapter{},
		LibraryItem:   s.buildABSPodcastLibraryItem(*pod, []db.PodcastEpisode{*ep}, true),
	})
}

func (s *Server) handleGetPodcastProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if !u.CanAccessPodcasts() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	podID := chi.URLParam(r, "id")
	epID := chi.URLParam(r, "episodeId")

	ep, err := s.DB.GetPodcastEpisodeByID(r.Context(), epID, u.Username)
	if err != nil || ep == nil || ep.PodcastID != podID {
		http.NotFound(w, r)
		return
	}
	if ep.Progress == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, buildABSPodcastProgress(*ep.Progress))
}

func (s *Server) handlePatchPodcastProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if !u.CanAccessPodcasts() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	podID := chi.URLParam(r, "id")
	epID := chi.URLParam(r, "episodeId")

	ep, err := s.DB.GetPodcastEpisodeByID(r.Context(), epID, u.Username)
	if err != nil || ep == nil || ep.PodcastID != podID {
		http.NotFound(w, r)
		return
	}

	var req struct {
		CurrentTime       *float64 `json:"currentTime"`
		Duration          *float64 `json:"duration"`
		IsFinished        *bool    `json:"isFinished"`
		ClientUpdatedAtMs *int64   `json:"clientUpdatedAtMs"`
		UpdatedAt         *int64   `json:"updatedAt"`
		DeviceID          string   `json:"deviceId"`
		Force             bool     `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	posSec := -1.0
	if req.CurrentTime != nil {
		posSec = *req.CurrentTime
	}
	durSec := 0.0
	if req.Duration != nil {
		durSec = *req.Duration
	}
	res, err := s.playbackManager().RecordPodcastProgress(r.Context(), playback.PodcastProgressInput{
		Username:          u.Username,
		EpisodeID:         epID,
		PositionSec:       posSec,
		DurationSec:       durSec,
		IsFinished:        req.IsFinished,
		ClientUpdatedAtMs: playback.ResolveClientTimestampMs(req.ClientUpdatedAtMs, req.UpdatedAt),
		DeviceID:          strings.TrimSpace(req.DeviceID),
		Force:             req.Force,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, absProgressPatchResponse{
		absProgress: buildABSPodcastProgress(*res.Progress),
		Applied:     res.Applied,
		Stale:       res.Stale,
	})
}

func (s *Server) handleBatchUpdateProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var items []struct {
		LibraryItemID     string   `json:"libraryItemId"`
		EpisodeID         string   `json:"episodeId"`
		CurrentTime       *float64 `json:"currentTime"`
		Duration          *float64 `json:"duration"`
		IsFinished        *bool    `json:"isFinished"`
		ClientUpdatedAtMs *int64   `json:"clientUpdatedAtMs"`
		UpdatedAt         *int64   `json:"updatedAt"`
		DeviceID          string   `json:"deviceId"`
		Force             bool     `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&items); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	batch := make([]playback.BatchProgressItem, 0, len(items))
	for _, it := range items {
		if it.EpisodeID != "" {
			if !u.CanAccessPodcasts() {
				continue
			}
		} else {
			if !u.CanAccessAudiobooks() {
				continue
			}
		}
		batch = append(batch, playback.BatchProgressItem{
			LibraryItemID:     it.LibraryItemID,
			EpisodeID:         it.EpisodeID,
			CurrentTime:       it.CurrentTime,
			Duration:          it.Duration,
			IsFinished:        it.IsFinished,
			ClientUpdatedAtMs: it.ClientUpdatedAtMs,
			UpdatedAt:         it.UpdatedAt,
			DeviceID:          it.DeviceID,
			Force:             it.Force,
		})
	}
	s.playbackManager().RecordBatchProgress(r.Context(), u.Username, batch)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
