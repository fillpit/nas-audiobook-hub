package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"nas-audiobook-hub/internal/ai"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/library"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/podcast"
	"nas-audiobook-hub/internal/scraper"
	"nas-audiobook-hub/internal/syncbus"
)

type Server struct {
	Cfg     config.Config
	DB      *db.Store
	Lib     *library.Manager
	Scraper *scraper.Coordinator
	Media   *media.Manager
	Podcast *podcast.Manager
	AI      *ai.Manager
	SyncHub *syncbus.Hub

	mediaOnce       sync.Once
	fallbackMedia   *media.Manager
	podcastOnce     sync.Once
	fallbackPodcast *podcast.Manager
	aiOnce          sync.Once
	fallbackAI      *ai.Manager
}

func (s *Server) mediaManager() *media.Manager {
	if s.Media != nil {
		return s.Media
	}
	s.mediaOnce.Do(func() {
		s.fallbackMedia = media.NewManager(s.Cfg)
	})
	return s.fallbackMedia
}

func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()

	r.Post("/auth/login", s.handleLogin)

	r.Group(func(mr chi.Router) {
		mr.Use(s.AuthMiddleware)
		mr.Get("/books/{id}/cover", s.handleBookCover)
		mr.Get("/episodes/{id}/stream", s.handleEpisodeStream)
		mr.Get("/podcasts/{id}/cover", s.handlePodcastCover)
		mr.Get("/podcast-episodes/{id}/stream", s.handlePodcastEpisodeStream)
	})

	r.Group(func(pr chi.Router) {
		pr.Use(s.AuthMiddleware)

		pr.Get("/auth/me", s.handleMe)
		pr.Post("/auth/password", s.handleChangePassword)

		pr.Get("/events/progress", s.handleProgressEvents)
		pr.Get("/stats", s.handleStats)

		pr.Get("/books", s.handleListBooks)
		pr.Get("/books/in-progress", s.handleInProgressBooks)
		pr.Get("/books/facets", s.handleListFacets)
		pr.Post("/books/trash", s.handleTrashBooks)
		pr.Get("/books/{id}", s.handleGetBook)
		pr.Get("/books/{id}/episodes", s.handleListEpisodes)
		pr.Get("/books/{id}/progress", s.handleGetProgress)
		pr.Put("/books/{id}/progress", s.handleUpsertProgress)
		pr.Post("/books/{id}/relisten", s.handleRelistenBook)
		pr.Get("/books/{id}/played-episodes", s.handleGetPlayedEpisodes)
		pr.Put("/books/{id}/played-episodes", s.handleUpdatePlayedEpisodes)
		pr.Put("/books/{id}/playback-prefs", s.handleUpdatePlaybackPrefs)
		pr.Get("/books/{id}/bookmarks", s.handleListBookmarks)
		pr.Post("/books/{id}/bookmarks", s.handleCreateBookmark)
		pr.Delete("/bookmarks/{id}", s.handleDeleteBookmark)

		pr.Put("/books/{id}/metadata", s.handleUpdateBookMetadata)
		pr.Post("/books/{id}/cover", s.handleUploadBookCover)
		pr.Post("/books/{id}/apply-scrape", s.handleApplyBookScrape)
		pr.Put("/books/{id}/episodes/order", s.handleReorderEpisodes)

		pr.Get("/scraper/search", s.handleScraperSearch)
		pr.Get("/scraper/status", s.handleScraperStatus)
		pr.Post("/scraper/trigger-downloads", s.handleTriggerDownloads)
		pr.Get("/scraper/logs", s.handleScrapeLogs)

		pr.Get("/downloads/preview", s.handleDownloadsPreview)
		pr.Post("/downloads/resolve-scrape", s.handleResolveDownloadScrape)
		pr.Post("/downloads/resolve-manual", s.handleResolveDownloadManual)
		pr.Post("/downloads/ignore", s.handleIgnoreDownload)
		pr.Post("/downloads/retry-reviews", s.handleRetryDownloadReviews)
		pr.Post("/downloads/reset-processed", s.handleResetProcessedDownloads)
		pr.Post("/library/rescan", s.handleLibraryRescan)

		pr.Get("/trash", s.handleListTrash)
		pr.Post("/trash/restore", s.handleRestoreTrash)
		pr.Delete("/trash", s.handlePurgeTrash)

		pr.Get("/settings", s.handleGetSettings)
		pr.Put("/settings", s.handleSaveSettings)
		pr.Get("/fs/dirs", s.handleBrowseDirs)

		// Podcasts & archival
		pr.Get("/podcasts/capabilities", s.handlePodcastCapabilities)
		pr.Get("/podcasts/search", s.handlePodcastSearch)
		pr.Post("/podcasts/preview", s.handlePodcastPreview)
		pr.Post("/podcasts/import-opml", s.handleImportOPML)
		pr.Get("/podcasts/export-opml", s.handleExportOPML)
		pr.Get("/podcasts/download-status", s.handlePodcastDownloadStatus)
		pr.Post("/podcasts/refresh-all", s.handleRefreshAllPodcasts)
		pr.Get("/podcasts", s.handleListPodcasts)
		pr.Post("/podcasts", s.handleSubscribePodcast)
		pr.Get("/podcasts/{id}", s.handleGetPodcast)
		pr.Put("/podcasts/{id}", s.handleUpdatePodcast)
		pr.Delete("/podcasts/{id}", s.handleDeletePodcast)
		pr.Post("/podcasts/{id}/refresh", s.handleRefreshPodcast)
		pr.Post("/podcasts/{id}/download-all", s.handleDownloadAllPodcastEpisodes)
		pr.Get("/podcasts/{id}/episodes", s.handleListPodcastEpisodes)
		pr.Get("/podcast-episodes/latest", s.handleLatestPodcastEpisodes)
		pr.Get("/podcast-episodes/in-progress", s.handleInProgressPodcastEpisodes)
		pr.Get("/podcast-episodes/{id}", s.handleGetPodcastEpisode)
		pr.Post("/podcast-episodes/{id}/download", s.handleDownloadPodcastEpisode)
		pr.Delete("/podcast-episodes/{id}/file", s.handleDeletePodcastEpisodeFile)
		pr.Get("/podcast-episodes/{id}/progress", s.handleGetPodcastProgress)
		pr.Put("/podcast-episodes/{id}/progress", s.handleUpsertPodcastProgress)

		// Podcast AI transcription & chapter summary
		pr.Get("/ai/settings", s.handleGetAISettings)
		pr.Put("/ai/settings", s.handleSaveAISettings)
		pr.Post("/ai/settings/test", s.handleTestAISettings)
		pr.Get("/podcast-episodes/{id}/ai", s.handleGetPodcastEpisodeAI)
		pr.Post("/podcast-episodes/{id}/ai/transcribe", s.handleTranscribePodcastEpisode)
		pr.Post("/podcast-episodes/{id}/ai/translate", s.handleTranslatePodcastEpisode)
		pr.Post("/podcast-episodes/{id}/ai/summarize", s.handleSummarizePodcastEpisode)
		pr.Patch("/podcast-episodes/{id}/ai/speakers", s.handleUpdatePodcastEpisodeSpeakers)
		pr.Delete("/podcast-episodes/{id}/ai", s.handleDeletePodcastEpisodeAI)
	})

	return r
}

func (s *Server) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := auth.ExtractBearerOrQueryToken(r)
		username, ok := auth.VerifyToken(s.DB.Key, tok)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "未登录或登录已过期"})
			return
		}
		user, err := s.DB.GetUserByUsername(r.Context(), username)
		if err != nil || user == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "用户不存在"})
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), user)))
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	user, err := s.DB.GetUserByUsername(r.Context(), strings.TrimSpace(req.Username))
	if err != nil || user == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "用户名或密码错误"})
		return
	}
	plainPass, err := s.DB.DecryptUserPassword(user)
	if err != nil || plainPass != req.Password {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "用户名或密码错误"})
		return
	}
	tok := auth.SignToken(s.DB.Key, user.Username)
	writeJSON(w, http.StatusOK, map[string]any{
		"token": tok,
		"user":  user,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"user": auth.UserFromContext(r.Context())})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var req struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	if len(strings.TrimSpace(req.NewPassword)) < 4 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "新密码长度至少 4 位"})
		return
	}
	cur, err := s.DB.DecryptUserPassword(u)
	if err != nil || cur != req.OldPassword {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "原密码错误"})
		return
	}
	if err := s.DB.UpdateUserPassword(r.Context(), u.Username, req.NewPassword); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	st, err := s.DB.GetStats(r.Context(), u.Username)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleListBooks(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	items, total, err := s.DB.ListBooks(r.Context(), db.BookFilter{
		Query:          q.Get("q"),
		Author:         q.Get("author"),
		Narrator:       q.Get("narrator"),
		Series:         q.Get("series"),
		ScrapeStatus:   q.Get("scrapeStatus"),
		ProgressFilter: q.Get("progress"),
		Sort:           q.Get("sort"),
		Offset:         offset,
		Limit:          limit,
		Username:       u.Username,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	})
}

func (s *Server) handleInProgressBooks(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 12
	}
	items, err := s.DB.ListInProgressBooks(r.Context(), u.Username, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleListFacets(w http.ResponseWriter, r *http.Request) {
	field := r.URL.Query().Get("field")
	if field == "" {
		field = "author"
	}
	items, err := s.DB.ListFacets(r.Context(), field)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGetBook(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	book, err := s.DB.GetBookByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if book == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "书籍不存在"})
		return
	}
	if pr, err := s.DB.GetProgress(r.Context(), u.Username, id); err == nil && pr != nil {
		book.Progress = pr
	}
	bms, err := s.DB.ListBookmarks(r.Context(), u.Username, id)
	if err != nil {
		bms = []db.Bookmark{}
	}
	playedIDs, err := s.DB.ListPlayedEpisodeIDs(r.Context(), u.Username, id)
	if err != nil {
		playedIDs = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"book":             book,
		"bookmarks":        bms,
		"playedEpisodeIds": playedIDs,
	})
}

func (s *Server) handleListEpisodes(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	order := q.Get("order")
	if order == "" {
		order = "asc"
	}
	items, total, err := s.DB.ListEpisodes(r.Context(), id, db.EpisodeQuery{
		Offset: offset,
		Limit:  limit,
		Order:  order,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	})
}

func (s *Server) handleBookCover(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	book, err := s.DB.GetBookByID(r.Context(), id)
	if err != nil || book == nil {
		http.NotFound(w, r)
		return
	}
	mm := s.mediaManager()
	versioned := r.URL.Query().Get("cid") != "" || r.URL.Query().Get("v") != ""
	if book.CoverArtID != "" {
		if cp := mm.FindCoverFile(book.CoverArtID); cp != "" {
			mm.ServeCoverFile(w, r, cp, book.CoverArtID, size, versioned)
			return
		}
	}
	bookDir := filepath.Join(s.Cfg.BookDir, filepath.FromSlash(book.RelDir))
	for _, name := range []string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "folder.jpg", "folder.png"} {
		p := filepath.Join(bookDir, name)
		if st, stErr := os.Stat(p); stErr == nil && !st.IsDir() {
			mm.ServeCoverFile(w, r, p, book.ID, size, false)
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) handleEpisodeStream(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ep, err := s.DB.GetEpisodeByID(r.Context(), id)
	if err != nil || ep == nil {
		http.NotFound(w, r)
		return
	}
	absPath := filepath.Join(s.Cfg.BookDir, filepath.FromSlash(ep.RelPath))
	q := r.URL.Query()
	maxBitRate, _ := strconv.Atoi(q.Get("maxBitRate"))
	opts := media.ParseQualityParam(q.Get("quality"), maxBitRate, q.Get("format"), "mp3")
	s.mediaManager().ServeAudioFile(w, r, absPath, ep, opts)
}

func (s *Server) handleGetProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	pr, err := s.DB.GetProgress(r.Context(), u.Username, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	playedIDs, err := s.DB.ListPlayedEpisodeIDs(r.Context(), u.Username, id)
	if err != nil {
		playedIDs = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"progress":         pr,
		"playedEpisodeIds": playedIDs,
	})
}

func (s *Server) handleUpsertProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var req struct {
		EpisodeID          string   `json:"episodeId"`
		EpisodePositionSec *float64 `json:"episodePositionSec"`
		TotalPositionSec   *float64 `json:"totalPositionSec"`
		PlaybackSpeed      *float64 `json:"playbackSpeed"`
		IsFinished         *bool    `json:"isFinished"`
		UndoFinish         bool     `json:"undoFinish"`
		ClientUpdatedAtMs  *int64   `json:"clientUpdatedAtMs"`
		DeviceID           string   `json:"deviceId"`
		Force              bool     `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	res, err := s.DB.UpsertProgressWithResult(r.Context(), db.ProgressUpdateInput{
		Username:           u.Username,
		BookID:             id,
		EpisodeID:          req.EpisodeID,
		EpisodePositionSec: req.EpisodePositionSec,
		TotalPositionSec:   req.TotalPositionSec,
		PlaybackSpeed:      req.PlaybackSpeed,
		IsFinished:         req.IsFinished,
		UndoFinish:         req.UndoFinish,
		ClientUpdatedAtMs:  req.ClientUpdatedAtMs,
		DeviceID:           strings.TrimSpace(req.DeviceID),
		Force:              req.Force,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if res.Applied && s.SyncHub != nil {
		s.SyncHub.Publish(u.Username, syncbus.BookEvent(res.Progress))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"progress": res.Progress,
		"applied":  res.Applied,
		"stale":    res.Stale,
	})
}

func (s *Server) handleRelistenBook(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var req struct {
		ClientUpdatedAtMs *int64 `json:"clientUpdatedAtMs"`
		DeviceID          string `json:"deviceId"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	pr, err := s.DB.StartBookRelisten(r.Context(), u.Username, id, deviceID, req.ClientUpdatedAtMs)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if s.SyncHub != nil {
		evt := syncbus.BookEvent(pr)
		evt.PlayedEpisodesChanged = true
		evt.PlayedEpisodeIDs = []string{}
		s.SyncHub.Publish(u.Username, evt)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"progress":         pr,
		"playedEpisodeIds": []string{},
	})
}

func (s *Server) handleGetPlayedEpisodes(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	ids, err := s.DB.ListPlayedEpisodeIDs(r.Context(), u.Username, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"playedEpisodeIds": ids})
}

func (s *Server) handleUpdatePlayedEpisodes(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var req struct {
		Action        string   `json:"action"`
		EpisodeID     string   `json:"episodeId"`
		EpisodeIDs    []string `json:"episodeIds"`
		IncludeTarget bool     `json:"includeTarget"`
		DeviceID      string   `json:"deviceId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	var (
		ids []string
		err error
	)
	switch strings.TrimSpace(req.Action) {
	case "mark", "unmark":
		targets := make([]string, 0, len(req.EpisodeIDs)+1)
		targets = append(targets, req.EpisodeIDs...)
		if strings.TrimSpace(req.EpisodeID) != "" {
			targets = append(targets, req.EpisodeID)
		}
		ids, err = s.DB.SetEpisodesPlayed(r.Context(), u.Username, id, targets, req.Action == "mark")
	case "mark_up_to":
		if strings.TrimSpace(req.EpisodeID) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少目标章节 episodeId"})
			return
		}
		ids, err = s.DB.MarkEpisodesPlayedUpTo(r.Context(), u.Username, id, strings.TrimSpace(req.EpisodeID), req.IncludeTarget)
	case "reset":
		err = s.DB.ResetPlayedEpisodes(r.Context(), u.Username, id)
		ids = []string{}
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "不支持的操作类型"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if s.SyncHub != nil {
		s.SyncHub.Publish(u.Username, syncbus.BookPlayedEpisodesEvent(id, ids, strings.TrimSpace(req.DeviceID)))
	}
	writeJSON(w, http.StatusOK, map[string]any{"playedEpisodeIds": ids})
}

func (s *Server) handleProgressEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}
	u := auth.UserFromContext(r.Context())
	if s.SyncHub == nil {
		http.Error(w, "Sync hub unavailable", http.StatusServiceUnavailable)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, cancel := s.SyncHub.Subscribe(u.Username)
	defer cancel()

	_, _ = w.Write([]byte(": connected\n\n"))
	flusher.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			flusher.Flush()
		case evt := <-ch:
			data, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			_, _ = w.Write([]byte("event: progress\ndata: "))
			_, _ = w.Write(data)
			_, _ = w.Write([]byte("\n\n"))
			flusher.Flush()
		}
	}
}

func (s *Server) handleUpdatePlaybackPrefs(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		SkipIntroSec int `json:"skipIntroSec"`
		SkipOutroSec int `json:"skipOutroSec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	if err := s.DB.UpdateBookPlaybackPrefs(r.Context(), id, req.SkipIntroSec, req.SkipOutroSec); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if book, err := s.DB.GetBookByID(r.Context(), id); err == nil && book != nil {
		bookDir := filepath.Join(s.Cfg.BookDir, filepath.FromSlash(book.RelDir))
		_ = library.WriteBookMetadata(bookDir, *book)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListBookmarks(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	items, err := s.DB.ListBookmarks(r.Context(), u.Username, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleCreateBookmark(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var req struct {
		EpisodeID        string  `json:"episodeId"`
		PositionSec      float64 `json:"positionSec"`
		TotalPositionSec float64 `json:"totalPositionSec"`
		Title            string  `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	bm, err := s.DB.CreateBookmark(r.Context(), db.Bookmark{
		Username:         u.Username,
		BookID:           id,
		EpisodeID:        req.EpisodeID,
		PositionSec:      req.PositionSec,
		TotalPositionSec: req.TotalPositionSec,
		Title:            strings.TrimSpace(req.Title),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookmark": bm})
}

func (s *Server) handleDeleteBookmark(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	bmID := chi.URLParam(r, "id")
	if err := s.DB.DeleteBookmark(r.Context(), u.Username, bmID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleUpdateBookMetadata(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	book, err := s.DB.GetBookByID(r.Context(), id)
	if err != nil || book == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "书籍不存在"})
		return
	}
	var req struct {
		Title        string `json:"title"`
		Subtitle     string `json:"subtitle"`
		Author       string `json:"author"`
		Narrator     string `json:"narrator"`
		Series       string `json:"series"`
		SeriesSeq    string `json:"seriesSeq"`
		Year         int    `json:"year"`
		Genre        string `json:"genre"`
		Description  string `json:"description"`
		SkipIntroSec *int   `json:"skipIntroSec"`
		SkipOutroSec *int   `json:"skipOutroSec"`
		RenameDir    bool   `json:"renameDir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	if strings.TrimSpace(req.Title) != "" {
		book.Title = strings.TrimSpace(req.Title)
	}
	book.Subtitle = strings.TrimSpace(req.Subtitle)
	book.Author = strings.TrimSpace(req.Author)
	if book.Author == "" {
		book.Author = "未知作者"
	}
	book.Narrator = strings.TrimSpace(req.Narrator)
	book.Series = strings.TrimSpace(req.Series)
	book.SeriesSeq = strings.TrimSpace(req.SeriesSeq)
	book.Year = req.Year
	book.Genre = strings.TrimSpace(req.Genre)
	book.Description = strings.TrimSpace(req.Description)
	if req.SkipIntroSec != nil && *req.SkipIntroSec >= 0 {
		book.SkipIntroSec = *req.SkipIntroSec
	}
	if req.SkipOutroSec != nil && *req.SkipOutroSec >= 0 {
		book.SkipOutroSec = *req.SkipOutroSec
	}
	book.ScrapeStatus = "manual"
	if book.ScrapeSource == "" {
		book.ScrapeSource = "manual"
	}

	bookDir := filepath.Join(s.Cfg.BookDir, filepath.FromSlash(book.RelDir))
	if err := library.WriteBookMetadata(bookDir, *book); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if err := s.DB.UpdateBookMetadata(r.Context(), *book); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if req.RenameDir {
		relocated, relErr := s.Lib.RelocateBookDir(r.Context(), id)
		if relErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": relErr.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"book": relocated})
		return
	}
	updated, _ := s.DB.GetBookByID(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]any{"book": updated})
}

func (s *Server) handleUploadBookCover(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "封面文件不能超过 10MB"})
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		f, _, err = r.FormFile("cover")
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请上传封面图片字段 (file)"})
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 10<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	book, err := s.Lib.UpdateBookCover(r.Context(), id, data)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"book": book})
}

func (s *Server) handleApplyBookScrape(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		scraper.BookCandidate
		RenameDir bool `json:"renameDir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	book, err := s.Lib.ApplyBookScrape(r.Context(), id, req.BookCandidate, s.Scraper, req.RenameDir)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"book": book})
}

func (s *Server) handleReorderEpisodes(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		EpisodeIDs []string `json:"episodeIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	if err := s.DB.ReorderEpisodes(r.Context(), id, req.EpisodeIDs); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTrashBooks(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BookIDs []string `json:"bookIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	moved, err := s.Lib.MoveBooksToTrash(r.Context(), req.BookIDs)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"moved": moved})
}

func (s *Server) handleScraperSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	title := strings.TrimSpace(q.Get("title"))
	if title == "" {
		title = strings.TrimSpace(q.Get("q"))
	}
	if title == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"items":          []any{},
			"queriedSources": []string{},
		})
		return
	}
	if s.Scraper == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"items":          []any{},
			"queriedSources": []string{},
		})
		return
	}
	if s.DB != nil {
		if st, err := s.DB.GetRuntimeSettings(r.Context()); err == nil {
			s.Scraper.SetEnabledSources(st.ScraperSources)
		}
	}
	var sourceFilter []string
	if rawSources := strings.TrimSpace(q.Get("sources")); rawSources != "" {
		for _, part := range strings.Split(rawSources, ",") {
			if t := strings.TrimSpace(part); t != "" {
				sourceFilter = append(sourceFilter, t)
			}
		}
	}
	rep, err := s.Scraper.SearchWithReport(r.Context(), title, q.Get("author"), q.Get("narrator"), sourceFilter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleScraperStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Lib.GetDownloadProgress())
}

func (s *Server) handleTriggerDownloads(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("sync") == "1" {
		sum, err := s.Lib.ProcessDownloads(r.Context(), s.Scraper, true)
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"summary": sum, "progress": s.Lib.GetDownloadProgress()})
		return
	}
	cur := s.Lib.GetDownloadProgress()
	if cur.Running {
		writeJSON(w, http.StatusOK, map[string]any{"started": false, "progress": cur})
		return
	}
	baseCtx := s.Lib.BaseCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	go func() {
		_, _ = s.Lib.ProcessDownloads(baseCtx, s.Scraper, true)
	}()
	writeJSON(w, http.StatusOK, map[string]any{"started": true, "progress": s.Lib.GetDownloadProgress()})
}

func (s *Server) handleScrapeLogs(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	logs, err := s.DB.ListScrapeLogs(r.Context(), limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": logs})
}

func (s *Server) handleDownloadsPreview(w http.ResponseWriter, r *http.Request) {
	res, err := s.Lib.PreviewDownloadsDetailed(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleResolveDownloadScrape(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SrcDir    string                `json:"srcDir"`
		Candidate scraper.BookCandidate `json:"candidate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	book, err := s.Lib.ResolveDownloadWithCandidate(r.Context(), req.SrcDir, req.Candidate, s.Scraper)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"book": book})
}

func (s *Server) handleResolveDownloadManual(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SrcDir string `json:"srcDir"`
		library.ManualArchiveInput
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	book, err := s.Lib.ResolveDownloadManual(r.Context(), req.SrcDir, req.ManualArchiveInput)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"book": book})
}

func (s *Server) handleIgnoreDownload(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SrcDir  string `json:"srcDir"`
		Ignored bool   `json:"ignored"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	if err := s.Lib.SetDownloadIgnored(r.Context(), req.SrcDir, req.Ignored); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRetryDownloadReviews(w http.ResponseWriter, r *http.Request) {
	cleared, err := s.Lib.RetryPendingDownloadReviews(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": cleared})
}

func (s *Server) handleResetProcessedDownloads(w http.ResponseWriter, r *http.Request) {
	cnt, err := s.DB.ClearProcessedDownloads(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": cnt})
}

func (s *Server) handleLibraryRescan(w http.ResponseWriter, r *http.Request) {
	sum, err := s.Lib.ScanBookLibrary(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": sum})
}

func (s *Server) handleListTrash(w http.ResponseWriter, r *http.Request) {
	items, err := s.DB.ListTrashedBooks(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleRestoreTrash(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BookIDs []string `json:"bookIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	restored, err := s.Lib.RestoreBooksFromTrash(r.Context(), req.BookIDs)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"restored": restored})
}

func (s *Server) handlePurgeTrash(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("all") == "1" {
		purged, err := s.Lib.EmptyTrash(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"purged": purged})
		return
	}
	var req struct {
		BookIDs []string `json:"bookIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	purged, err := s.Lib.PurgeBooks(r.Context(), req.BookIDs)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"purged": purged})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.DB.GetRuntimeSettings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	requireWritable := st.TransferMode != config.TransferModeCopy
	statuses := library.CheckDownloadDirStatuses(st.DownloadDirs, requireWritable)
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":             st,
		"downloadDirStatuses":  statuses,
		"scraperSourceCatalog": scraper.AllSources(),
		"bookDir":              s.Cfg.BookDir,
		"podcastDir":           s.Cfg.EffectivePodcastDir(),
		"dataDir":              s.Cfg.DataDir,
		"port":                 s.Cfg.Port,
	})
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	cur, err := s.DB.GetRuntimeSettings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	var rawReq struct {
		AutoScrapeEnabled             bool      `json:"autoScrapeEnabled"`
		AutoScrapeIntervalSec         int       `json:"autoScrapeIntervalSec"`
		DirSettleSec                  int       `json:"dirSettleSec"`
		TrashRetentionDays            int       `json:"trashRetentionDays"`
		DownloadDirs                  []string  `json:"downloadDirs"`
		TransferMode                  string    `json:"transferMode"`
		AbsCompatEnabled              bool      `json:"absCompatEnabled"`
		PauseUnmatchedScrape          *bool     `json:"pauseUnmatchedScrape"`
		ScraperSources                *[]string `json:"scraperSources"`
		PodcastAutoRefreshEnabled     *bool     `json:"podcastAutoRefreshEnabled"`
		PodcastRefreshIntervalMin     *int      `json:"podcastRefreshIntervalMin"`
		PodcastAutoDownload           *bool     `json:"podcastAutoDownload"`
		PodcastMaxConcurrentDownloads *int      `json:"podcastMaxConcurrentDownloads"`
		PodcastProxyURL               *string   `json:"podcastProxyUrl"`
	}
	if err := json.NewDecoder(r.Body).Decode(&rawReq); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	pauseUnmatched := cur.PauseUnmatchedScrape
	if rawReq.PauseUnmatchedScrape != nil {
		pauseUnmatched = *rawReq.PauseUnmatchedScrape
	}
	scraperSources := cur.ScraperSources
	if rawReq.ScraperSources != nil {
		scraperSources = config.NormalizeScraperSources(*rawReq.ScraperSources)
	}
	podAutoRefresh := cur.PodcastAutoRefreshEnabled
	if rawReq.PodcastAutoRefreshEnabled != nil {
		podAutoRefresh = *rawReq.PodcastAutoRefreshEnabled
	}
	podRefreshMin := cur.PodcastRefreshIntervalMin
	if rawReq.PodcastRefreshIntervalMin != nil {
		podRefreshMin = *rawReq.PodcastRefreshIntervalMin
	}
	podAutoDl := cur.PodcastAutoDownload
	if rawReq.PodcastAutoDownload != nil {
		podAutoDl = *rawReq.PodcastAutoDownload
	}
	podConc := cur.PodcastMaxConcurrentDownloads
	if rawReq.PodcastMaxConcurrentDownloads != nil {
		podConc = *rawReq.PodcastMaxConcurrentDownloads
	}
	podProxy := cur.PodcastProxyURL
	if rawReq.PodcastProxyURL != nil {
		validatedProxy, pErr := config.ValidateProxyURL(*rawReq.PodcastProxyURL)
		if pErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": pErr.Error()})
			return
		}
		podProxy = validatedProxy
	}
	req := config.RuntimeSettings{
		AutoScrapeEnabled:             rawReq.AutoScrapeEnabled,
		AutoScrapeIntervalSec:         rawReq.AutoScrapeIntervalSec,
		DirSettleSec:                  rawReq.DirSettleSec,
		TrashRetentionDays:            rawReq.TrashRetentionDays,
		DownloadDirs:                  rawReq.DownloadDirs,
		TransferMode:                  rawReq.TransferMode,
		AbsCompatEnabled:              rawReq.AbsCompatEnabled,
		PauseUnmatchedScrape:          pauseUnmatched,
		ScraperSources:                scraperSources,
		PodcastAutoRefreshEnabled:     podAutoRefresh,
		PodcastRefreshIntervalMin:     podRefreshMin,
		PodcastAutoDownload:           podAutoDl,
		PodcastMaxConcurrentDownloads: podConc,
		PodcastProxyURL:               podProxy,
	}

	mode, ok := config.NormalizeTransferMode(req.TransferMode)
	if !ok {
		mode = cur.TransferMode
	}
	req.TransferMode = mode
	requireWritable := mode != config.TransferModeCopy

	if req.DownloadDirs == nil {
		req.DownloadDirs = cur.DownloadDirs
	}
	validatedDirs, vErr := library.ValidateDownloadDirs(req.DownloadDirs, cur.DownloadDirs, s.Cfg.BookDir, s.Cfg.DataDir, requireWritable)
	if vErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": vErr.Error()})
		return
	}
	req.DownloadDirs = validatedDirs

	if err := s.DB.SaveRuntimeSettings(r.Context(), req); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	saved, _ := s.DB.GetRuntimeSettings(r.Context())
	if s.Scraper != nil {
		s.Scraper.SetEnabledSources(saved.ScraperSources)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":            saved,
		"downloadDirStatuses": library.CheckDownloadDirStatuses(saved.DownloadDirs, requireWritable),
	})
}

func (s *Server) handleBrowseDirs(w http.ResponseWriter, r *http.Request) {
	st, _ := s.DB.GetRuntimeSettings(r.Context())
	requireWritable := st.TransferMode != config.TransferModeCopy
	res, err := library.BrowseDirectories(r.URL.Query().Get("path"), s.Cfg.BookDir, s.Cfg.DataDir, st.DownloadDirs, requireWritable)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
