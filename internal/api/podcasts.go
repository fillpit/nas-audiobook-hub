package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/podcast"
	"nas-audiobook-hub/internal/syncbus"
)

func (s *Server) podcastManager() *podcast.Manager {
	if s.Podcast != nil {
		return s.Podcast
	}
	s.podcastOnce.Do(func() {
		s.fallbackPodcast = podcast.NewManager(s.Cfg, s.DB, s.mediaManager(), nil)
	})
	return s.fallbackPodcast
}

func (s *Server) handlePodcastCapabilities(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, podcast.GetCapabilities())
}

func (s *Server) handlePodcastSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		return
	}
	country := strings.TrimSpace(r.URL.Query().Get("country"))
	if country == "" {
		country = "cn"
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.podcastManager().Search(r.Context(), q, country, limit)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handlePodcastPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	preview, err := s.podcastManager().PreviewFeed(r.Context(), req.URL)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preview": preview})
}

func (s *Server) handleListPodcasts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := s.DB.ListPodcasts(r.Context(), db.PodcastFilter{
		Query: q.Get("q"),
		Sort:  q.Get("sort"),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

const defaultInitialUnplayedCount = 5

func (s *Server) handleSubscribePodcast(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var req podcast.SubscribeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	if u != nil {
		req.Username = u.Username
	}
	if req.InitialUnplayedCount == nil {
		defaultKeep := defaultInitialUnplayedCount
		req.InitialUnplayedCount = &defaultKeep
	}
	pod, already, err := s.podcastManager().Subscribe(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"podcast":       pod,
		"alreadyExists": already,
	})
}

func (s *Server) handleGetPodcast(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	pod, err := s.DB.GetPodcastByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if pod == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "播客不存在"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"podcast": pod})
}

func (s *Server) handleUpdatePodcast(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	cur, err := s.DB.GetPodcastByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if cur == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "播客不存在"})
		return
	}
	var req struct {
		AutoDownload      *bool `json:"autoDownload"`
		AutoDownloadLimit *int  `json:"autoDownloadLimit"`
		RetentionCount    *int  `json:"retentionCount"`
		SkipIntroSec      *int  `json:"skipIntroSec"`
		SkipOutroSec      *int  `json:"skipOutroSec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	autoDl := cur.AutoDownload
	if req.AutoDownload != nil {
		autoDl = *req.AutoDownload
	}
	limit := cur.AutoDownloadLimit
	if req.AutoDownloadLimit != nil {
		limit = *req.AutoDownloadLimit
	}
	ret := cur.RetentionCount
	if req.RetentionCount != nil {
		ret = *req.RetentionCount
	}
	intro := cur.SkipIntroSec
	if req.SkipIntroSec != nil {
		intro = *req.SkipIntroSec
	}
	outro := cur.SkipOutroSec
	if req.SkipOutroSec != nil {
		outro = *req.SkipOutroSec
	}
	if err := s.DB.UpdatePodcastSettings(r.Context(), id, autoDl, limit, ret, intro, outro); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	updated, _ := s.DB.GetPodcastByID(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]any{"podcast": updated})
}

func (s *Server) handleDeletePodcast(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	deleteFiles := r.URL.Query().Get("deleteFiles") == "true" || r.URL.Query().Get("deleteFiles") == "1"
	if err := s.podcastManager().Unsubscribe(r.Context(), id, deleteFiles); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRefreshPodcast(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	res, err := s.podcastManager().RefreshPodcast(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "result": res})
		return
	}
	pod, _ := s.DB.GetPodcastByID(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]any{"result": res, "podcast": pod})
}

func (s *Server) handleRefreshAllPodcasts(w http.ResponseWriter, r *http.Request) {
	res, err := s.podcastManager().RefreshAll(r.Context())
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "result": res})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": res})
}

func (s *Server) handleDownloadAllPodcastEpisodes(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	queued, err := s.podcastManager().EnqueueAllUndownloaded(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"queued": queued})
}

func buildPodcastEpisodesETag(
	pod *db.Podcast,
	progCnt int,
	maxProgMs, maxProgSec int64,
	offset, limit int,
	order, query, status string,
	compact bool,
) string {
	raw := fmt.Sprintf("%s|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%s|%s|%s|%t",
		pod.ID, pod.UpdatedAt, pod.EpisodeCount, pod.DownloadedCount, pod.LastEpisodeAt, pod.TotalSize,
		progCnt, maxProgMs, maxProgSec,
		offset, limit, order, query, status, compact,
	)
	sum := sha256.Sum256([]byte(raw))
	return `W/"pod-eps-` + hex.EncodeToString(sum[:8]) + `"`
}

func etagMatchesAPI(ifNoneMatchHeader, etag string) bool {
	if ifNoneMatchHeader == "" || etag == "" {
		return false
	}
	normalize := func(s string) string {
		trimmed := strings.TrimSpace(s)
		return strings.TrimPrefix(trimmed, "W/")
	}
	target := normalize(etag)
	for _, part := range strings.Split(ifNoneMatchHeader, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" || normalize(candidate) == target {
			return true
		}
	}
	return false
}

func (s *Server) handleListPodcastEpisodes(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	order := q.Get("order")
	if order == "" {
		order = "desc"
	}
	queryStr := q.Get("q")
	statusStr := q.Get("status")
	compact := q.Get("compact") == "1"

	if pod, _ := s.DB.GetPodcastByID(r.Context(), id); pod != nil {
		progCnt, maxProgMs, maxProgSec, _ := s.DB.GetPodcastProgressStamp(r.Context(), u.Username, id)
		etag := buildPodcastEpisodesETag(pod, progCnt, maxProgMs, maxProgSec, offset, limit, order, queryStr, statusStr, compact)
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "private, no-cache")
		if etagMatchesAPI(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}

	items, total, err := s.DB.ListPodcastEpisodes(r.Context(), id, u.Username, db.PodcastEpisodeQuery{
		Query:  queryStr,
		Status: statusStr,
		Order:  order,
		Offset: offset,
		Limit:  limit,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if compact {
		for i := range items {
			items[i].DescriptionHTML = ""
			items[i].Summary = ""
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	})
}

func (s *Server) handleLatestPodcastEpisodes(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	compact := q.Get("compact") == "1"
	items, total, err := s.DB.ListLatestPodcastEpisodes(r.Context(), u.Username, db.PodcastLatestFilter{
		Filter: q.Get("filter"),
		Offset: offset,
		Limit:  limit,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if compact {
		for i := range items {
			items[i].DescriptionHTML = ""
			items[i].Summary = ""
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	})
}

func (s *Server) handleInProgressPodcastEpisodes(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 12
	}
	items, err := s.DB.ListInProgressPodcastEpisodes(r.Context(), u.Username, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGetPodcastEpisode(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	ep, err := s.DB.GetPodcastEpisodeByID(r.Context(), id, u.Username)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if ep == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "单集不存在"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"episode": ep})
}

func (s *Server) handleDownloadPodcastEpisode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.podcastManager().EnqueueEpisode(r.Context(), id); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeletePodcastEpisodeFile(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.podcastManager().DeleteEpisodeFile(r.Context(), id); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetPodcastProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	pr, err := s.DB.GetPodcastProgress(r.Context(), u.Username, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"progress": pr})
}

func (s *Server) handleUpsertPodcastProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var req struct {
		PositionSec       float64 `json:"positionSec"`
		DurationSec       float64 `json:"durationSec"`
		PlaybackSpeed     float64 `json:"playbackSpeed"`
		IsFinished        *bool   `json:"isFinished"`
		ClientUpdatedAtMs *int64  `json:"clientUpdatedAtMs"`
		DeviceID          string  `json:"deviceId"`
		Force             bool    `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	res, err := s.DB.UpsertPodcastProgressWithResult(r.Context(), db.PodcastProgressUpdateInput{
		Username:          u.Username,
		EpisodeID:         id,
		PositionSec:       req.PositionSec,
		DurationSec:       req.DurationSec,
		PlaybackSpeed:     req.PlaybackSpeed,
		IsFinished:        req.IsFinished,
		ClientUpdatedAtMs: req.ClientUpdatedAtMs,
		DeviceID:          strings.TrimSpace(req.DeviceID),
		Force:             req.Force,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if res.Applied && res.Progress != nil && s.SyncHub != nil {
		s.SyncHub.Publish(u.Username, syncbus.PodcastEvent(*res.Progress))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"progress": res.Progress,
		"applied":  res.Applied,
		"stale":    res.Stale,
	})
}

func (s *Server) handlePodcastCover(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	pod, err := s.DB.GetPodcastByID(r.Context(), id)
	if err != nil || pod == nil {
		http.NotFound(w, r)
		return
	}
	mm := s.mediaManager()
	versioned := r.URL.Query().Get("cid") != "" || r.URL.Query().Get("v") != ""
	if pod.CoverArtID != "" {
		if cp := mm.FindCoverFile(pod.CoverArtID); cp != "" {
			mm.ServeCoverFile(w, r, cp, pod.CoverArtID, size, versioned)
			return
		}
	}
	if pod.RelDir != "" {
		podDir := filepath.Join(s.Cfg.EffectivePodcastDir(), filepath.FromSlash(pod.RelDir))
		for _, name := range []string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "cover.gif"} {
			p := filepath.Join(podDir, name)
			if st, stErr := os.Stat(p); stErr == nil && !st.IsDir() {
				mm.ServeCoverFile(w, r, p, pod.ID, size, false)
				return
			}
		}
	}
	http.NotFound(w, r)
}

func (s *Server) handlePodcastEpisodeStream(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ep, err := s.DB.GetPodcastEpisodeByID(r.Context(), id, "")
	if err != nil || ep == nil {
		http.NotFound(w, r)
		return
	}
	if ep.DownloadStatus == "downloaded" && ep.RelPath != "" {
		absPath := filepath.Join(s.Cfg.EffectivePodcastDir(), filepath.FromSlash(ep.RelPath))
		if st, stErr := os.Stat(absPath); stErr == nil && !st.IsDir() && st.Size() > 0 {
			q := r.URL.Query()
			maxBitRate, _ := strconv.Atoi(q.Get("maxBitRate"))
			opts := media.ParseQualityParam(q.Get("quality"), maxBitRate, q.Get("format"), "mp3")
			adapted := &db.Episode{
				ID:          ep.ID,
				Title:       ep.Title,
				FileName:    ep.FileName,
				RelPath:     ep.RelPath,
				Duration:    ep.Duration,
				BitRate:     ep.BitRate,
				SampleRate:  ep.SampleRate,
				Channels:    ep.Channels,
				Size:        ep.Size,
				Suffix:      ep.Suffix,
				ContentType: ep.ContentType,
			}
			s.mediaManager().ServeAudioFile(w, r, absPath, adapted, opts)
			return
		}
	}
	s.podcastManager().ProxyRemoteAudio(w, r, ep)
}

func (s *Server) handlePodcastDownloadStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.podcastManager().GetDownloadStatus(r.Context()))
}

func (s *Server) handleImportOPML(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	username := ""
	if u != nil {
		username = u.Username
	}
	var reader io.Reader
	autoDownload := true
	initialCount := 5
	initialUnplayed := defaultInitialUnplayedCount

	if st, err := s.DB.GetRuntimeSettings(r.Context()); err == nil {
		autoDownload = st.PodcastAutoDownload
	}

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "解析上传表单失败"})
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 OPML 文件"})
			return
		}
		defer file.Close()
		reader = file
		if v := r.FormValue("autoDownload"); v != "" {
			autoDownload = v == "true" || v == "1"
		}
		if v := r.FormValue("initialDownloadCount"); v != "" {
			if n, convErr := strconv.Atoi(v); convErr == nil {
				initialCount = n
			}
		}
		if v := r.FormValue("initialUnplayedCount"); v != "" {
			if n, convErr := strconv.Atoi(v); convErr == nil {
				initialUnplayed = n
			}
		}
	} else {
		var req struct {
			OPML                 string `json:"opml"`
			AutoDownload         *bool  `json:"autoDownload"`
			InitialDownloadCount *int   `json:"initialDownloadCount"`
			InitialUnplayedCount *int   `json:"initialUnplayedCount"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
			return
		}
		if strings.TrimSpace(req.OPML) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "OPML 内容不能为空"})
			return
		}
		reader = strings.NewReader(req.OPML)
		if req.AutoDownload != nil {
			autoDownload = *req.AutoDownload
		}
		if req.InitialDownloadCount != nil {
			initialCount = *req.InitialDownloadCount
		}
		if req.InitialUnplayedCount != nil {
			initialUnplayed = *req.InitialUnplayedCount
		}
	}

	res, err := s.podcastManager().ImportOPML(r.Context(), reader, autoDownload, initialCount, username, &initialUnplayed)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleExportOPML(w http.ResponseWriter, r *http.Request) {
	pods, err := s.DB.ListPodcasts(r.Context(), db.PodcastFilter{Sort: "title"})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	data, err := podcast.BuildOPML(pods)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="storyhub-podcasts.opml"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
