package abs

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/syncbus"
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

	results := make([]map[string]any, 0, end-start)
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

	getPodcast := func(podcastID string) *db.Podcast {
		if p, ok := podCache[podcastID]; ok {
			return p
		}
		p, _ := s.DB.GetPodcastByID(r.Context(), podcastID)
		podCache[podcastID] = p
		return p
	}

	progEntities := make([]map[string]any, 0, len(inProgEps))
	for _, ep := range inProgEps {
		pod := getPodcast(ep.PodcastID)
		if pod == nil {
			continue
		}
		item := s.buildABSPodcastLibraryItem(*pod, nil, false)
		item["recentEpisode"] = s.buildABSPodcastEpisode(ep, 0)
		progEntities = append(progEntities, item)
	}

	newestEntities := make([]map[string]any, 0, len(latestEps))
	for i, ep := range latestEps {
		pod := getPodcast(ep.PodcastID)
		if pod == nil {
			continue
		}
		item := s.buildABSPodcastLibraryItem(*pod, nil, false)
		item["recentEpisode"] = s.buildABSPodcastEpisode(ep, i)
		newestEntities = append(newestEntities, item)
	}

	recentEntities := make([]map[string]any, 0, len(recentPods))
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
		writeJSON(w, http.StatusOK, map[string]any{
			"episodes": []any{},
			"limit":    limit,
			"page":     page,
		})
		return
	}

	u := auth.UserFromContext(r.Context())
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

	episodes := make([]map[string]any, 0, len(eps))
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

	sessID := "sess-" + uuid.NewString()
	s.sessMu.Lock()
	s.sessions[sessID] = playSession{
		ID:        sessID,
		Username:  u.Username,
		MediaType: "podcast",
		PodcastID: podID,
		EpisodeID: epID,
		DeviceID:  strings.TrimSpace(playReq.DeviceInfo.DeviceID),
		Created:   time.Now().Unix(),
	}
	s.sessMu.Unlock()

	epObj := s.buildABSPodcastEpisode(*ep, 0)
	audioTracks := []map[string]any{}
	if track, ok := epObj["audioTrack"].(map[string]any); ok {
		audioTracks = append(audioTracks, track)
	}

	dur := float64(ep.Duration)
	if dur <= 0 && pr != nil && pr.DurationSec > 0 {
		dur = pr.DurationSec
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":            sessID,
		"userId":        u.ID,
		"libraryId":     PodcastLibraryID,
		"libraryItemId": podID,
		"episodeId":     epID,
		"mediaType":     "podcast",
		"displayTitle":  ep.Title,
		"displayAuthor": pod.Author,
		"duration":      dur,
		"currentTime":   currentTime,
		"playMethod":    0,
		"audioTracks":   audioTracks,
		"chapters":      []any{},
		"libraryItem":   s.buildABSPodcastLibraryItem(*pod, []db.PodcastEpisode{*ep}, true),
	})
}

func (s *Server) handleGetPodcastProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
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
	clientMs := req.ClientUpdatedAtMs
	if clientMs == nil && req.UpdatedAt != nil && *req.UpdatedAt > 0 {
		clientMs = req.UpdatedAt
	}

	res, err := s.DB.UpsertPodcastProgressWithResult(r.Context(), db.PodcastProgressUpdateInput{
		Username:          u.Username,
		EpisodeID:         epID,
		PositionSec:       posSec,
		DurationSec:       durSec,
		IsFinished:        req.IsFinished,
		ClientUpdatedAtMs: clientMs,
		DeviceID:          strings.TrimSpace(req.DeviceID),
		Force:             req.Force,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if res.Applied && res.Progress != nil && s.SyncHub != nil {
		s.SyncHub.Publish(u.Username, syncbus.PodcastEvent(*res.Progress))
	}
	payload := buildABSPodcastProgress(*res.Progress)
	payload["applied"] = res.Applied
	payload["stale"] = res.Stale
	writeJSON(w, http.StatusOK, payload)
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

	for _, it := range items {
		clientMs := it.ClientUpdatedAtMs
		if clientMs == nil && it.UpdatedAt != nil && *it.UpdatedAt > 0 {
			clientMs = it.UpdatedAt
		}
		deviceID := strings.TrimSpace(it.DeviceID)
		if strings.TrimSpace(it.EpisodeID) != "" {
			posSec := -1.0
			if it.CurrentTime != nil {
				posSec = *it.CurrentTime
			}
			durSec := 0.0
			if it.Duration != nil {
				durSec = *it.Duration
			}
			if res, err := s.DB.UpsertPodcastProgressWithResult(r.Context(), db.PodcastProgressUpdateInput{
				Username:          u.Username,
				EpisodeID:         it.EpisodeID,
				PositionSec:       posSec,
				DurationSec:       durSec,
				IsFinished:        it.IsFinished,
				ClientUpdatedAtMs: clientMs,
				DeviceID:          deviceID,
				Force:             it.Force,
			}); err == nil && res.Applied && res.Progress != nil && s.SyncHub != nil {
				s.SyncHub.Publish(u.Username, syncbus.PodcastEvent(*res.Progress))
			}
		} else if strings.TrimSpace(it.LibraryItemID) != "" {
			if res, err := s.DB.UpsertProgressWithResult(r.Context(), db.ProgressUpdateInput{
				Username:          u.Username,
				BookID:            it.LibraryItemID,
				TotalPositionSec:  it.CurrentTime,
				IsFinished:        it.IsFinished,
				ClientUpdatedAtMs: clientMs,
				DeviceID:          deviceID,
				Force:             it.Force,
			}); err == nil && res.Applied && s.SyncHub != nil {
				s.SyncHub.Publish(u.Username, syncbus.BookEvent(res.Progress))
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) buildABSPodcastLibraryItem(p db.Podcast, eps []db.PodcastEpisode, expanded bool) map[string]any {
	genres := []string{}
	for _, part := range strings.Split(p.Category, ",") {
		g := strings.TrimSpace(part)
		if g != "" {
			genres = append(genres, g)
		}
	}

	metadata := map[string]any{
		"title":       p.Title,
		"author":      nilIfEmpty(p.Author),
		"description": nilIfEmpty(p.Description),
		"releaseDate": nil,
		"genres":      genres,
		"feedUrl":     nilIfEmpty(p.FeedURL),
		"imageUrl":    nilIfEmpty(p.ImageURL),
		"itunesPageUrl": nil,
		"itunesId":      nil,
		"itunesArtistId": nil,
		"explicit":    p.Explicit,
		"language":    nilIfEmpty(p.Language),
		"type":        "episodic",
	}

	mediaObj := map[string]any{
		"id":                   "media-" + p.ID,
		"libraryItemId":        p.ID,
		"metadata":             metadata,
		"numEpisodes":          p.EpisodeCount,
		"size":                 p.TotalSize,
		"autoDownloadEpisodes": p.AutoDownload,
		"tags":                 []string{},
	}
	if p.CoverArtID != "" {
		mediaObj["coverPath"] = "/api/items/" + p.ID + "/cover"
	}

	if expanded {
		epList := make([]map[string]any, 0, len(eps))
		for i, ep := range eps {
			epList = append(epList, s.buildABSPodcastEpisode(ep, i))
		}
		mediaObj["episodes"] = epList
	}

	relPath := p.RelDir
	fullPath := ""
	if relPath != "" {
		fullPath = filepath.Join(s.Cfg.EffectivePodcastDir(), filepath.FromSlash(relPath))
	}

	return map[string]any{
		"id":        p.ID,
		"ino":       p.ID,
		"libraryId": PodcastLibraryID,
		"folderId":  "folder-podcasts",
		"path":      fullPath,
		"relPath":   relPath,
		"isFile":    false,
		"mediaType": "podcast",
		"media":     mediaObj,
		"numFiles":  p.DownloadedCount,
		"size":      p.TotalSize,
		"addedAt":   p.CreatedAt * 1000,
		"updatedAt": p.UpdatedAt * 1000,
	}
}

func (s *Server) buildABSPodcastEpisode(ep db.PodcastEpisode, idx int) map[string]any {
	season := ""
	if ep.Season > 0 {
		season = strconv.Itoa(ep.Season)
	}
	episodeNum := ""
	if ep.EpisodeNum > 0 {
		episodeNum = strconv.Itoa(ep.EpisodeNum)
	}
	episodeType := ep.EpisodeType
	if episodeType == "" {
		episodeType = "full"
	}
	desc := ep.DescriptionHTML
	if strings.TrimSpace(desc) == "" {
		desc = ep.Summary
	}
	pubDate := ""
	if ep.PublishedAt > 0 {
		pubDate = time.Unix(ep.PublishedAt, 0).UTC().Format(time.RFC1123Z)
	}
	size := ep.Size
	if size <= 0 {
		size = ep.EnclosureLength
	}

	epObj := map[string]any{
		"libraryItemId": ep.PodcastID,
		"podcastId":     "media-" + ep.PodcastID,
		"id":            ep.ID,
		"index":         idx,
		"season":        season,
		"episode":       episodeNum,
		"episodeType":   episodeType,
		"title":         ep.Title,
		"subtitle":      ep.Subtitle,
		"description":   desc,
		"enclosure": map[string]any{
			"url":    ep.AudioURL,
			"type":   ep.EnclosureType,
			"length": strconv.FormatInt(ep.EnclosureLength, 10),
		},
		"guid":        ep.GUID,
		"pubDate":     pubDate,
		"chapters":    []any{},
		"publishedAt": ep.PublishedAt * 1000,
		"addedAt":     ep.CreatedAt * 1000,
		"updatedAt":   ep.UpdatedAt * 1000,
		"size":        size,
		"duration":    float64(ep.Duration),
	}

	if (ep.DownloadStatus == "downloaded" && ep.RelPath != "") || ep.AudioURL != "" {
		mimeType := ep.ContentType
		if mimeType == "" {
			mimeType = ep.EnclosureType
		}
		if mimeType == "" {
			mimeType = "audio/mpeg"
		}
		ext := ".mp3"
		if ep.Suffix != "" {
			ext = "." + strings.TrimPrefix(ep.Suffix, ".")
		}
		filename := ep.FileName
		if filename == "" {
			filename = ep.ID + ext
		}
		contentURL := "/api/items/" + ep.PodcastID + "/file/" + ep.ID

		fileMeta := map[string]any{
			"filename": filename,
			"ext":      ext,
			"size":     size,
		}
		if ep.RelPath != "" {
			fileMeta["path"] = filepath.Join(s.Cfg.EffectivePodcastDir(), filepath.FromSlash(ep.RelPath))
			fileMeta["relPath"] = ep.RelPath
		}

		epObj["audioFile"] = map[string]any{
			"index":      idx,
			"ino":        ep.ID,
			"duration":   float64(ep.Duration),
			"mimeType":   mimeType,
			"bitRate":    ep.BitRate * 1000,
			"channels":   ep.Channels,
			"sampleRate": ep.SampleRate,
			"metadata":   fileMeta,
		}
		epObj["audioTrack"] = map[string]any{
			"index":       0,
			"startOffset": 0.0,
			"duration":    float64(ep.Duration),
			"title":       ep.Title,
			"contentUrl":  contentURL,
			"mimeType":    mimeType,
			"metadata": map[string]any{
				"filename": filename,
				"ext":      ext,
				"size":     size,
			},
		}
	}

	return epObj
}

func buildABSPodcastProgress(p db.PodcastProgress) map[string]any {
	lastUpdateMs := p.UpdatedAtMs
	if lastUpdateMs <= 0 {
		lastUpdateMs = p.UpdatedAt * 1000
	}
	return map[string]any{
		"id":                        p.PodcastID + "-" + p.EpisodeID,
		"libraryItemId":             p.PodcastID,
		"episodeId":                 p.EpisodeID,
		"mediaItemId":               "media-" + p.PodcastID,
		"mediaItemType":             "podcast",
		"duration":                  p.DurationSec,
		"progress":                  p.ProgressRatio,
		"currentTime":               p.PositionSec,
		"isFinished":                p.IsFinished,
		"hideFromContinueListening": false,
		"lastUpdate":                lastUpdateMs,
		"startedAt":                 p.LastPlayedAt * 1000,
	}
}
