package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"nas-audiobook-hub/internal/ai"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/httpx"
	"nas-audiobook-hub/internal/library"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/playback"
	"nas-audiobook-hub/internal/podcast"
	"nas-audiobook-hub/internal/scraper"
)

type Server struct {
	Cfg      config.Config
	DB       Store
	Auth     *auth.Authenticator
	Lib      *library.Manager
	Scraper  *scraper.Coordinator
	Media    *media.Manager
	Podcast  *podcast.Manager
	AI       *ai.Manager
	Playback *playback.Manager
}

var writeJSON = httpx.WriteJSON

func (s *Server) requireAuth(w http.ResponseWriter) bool {
	if s.Auth == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "认证模块未配置")
		return false
	}
	return true
}

func (s *Server) requireMedia(w http.ResponseWriter) bool {
	if s.Media == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "媒体模块未配置")
		return false
	}
	return true
}

func (s *Server) requirePlayback(w http.ResponseWriter) bool {
	if s.Playback == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "播放同步模块未配置")
		return false
	}
	return true
}

func (s *Server) requirePodcast(w http.ResponseWriter) bool {
	if s.Podcast == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "播客模块未配置")
		return false
	}
	return true
}

func (s *Server) requireAI(w http.ResponseWriter) bool {
	if s.AI == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "AI 模块未配置")
		return false
	}
	return true
}

func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()

	r.Get("/auth/public-users", s.handlePublicUsers)
	r.Post("/auth/login", s.handleLogin)

	r.Group(func(pr chi.Router) {
		pr.Use(s.AuthMiddleware)

		// Authenticated self endpoints (all active users)
		pr.Get("/auth/me", s.handleMe)
		pr.Put("/auth/profile", s.handleUpdateProfile)
		pr.Post("/auth/password", s.handleChangePassword)
		pr.Get("/events/progress", s.handleProgressEvents)
		pr.Get("/search", s.handleGlobalSearch)
		pr.Get("/listening/stats", s.handleListeningStats)
		pr.Get("/listening/history", s.handleListeningHistory)

		// Audiobook read & personal progress endpoints
		pr.Group(func(ar chi.Router) {
			ar.Use(requireAudiobookMiddleware)

			ar.Get("/stats", s.handleStats)
			ar.Get("/books", s.handleListBooks)
			ar.Get("/books/in-progress", s.handleInProgressBooks)
			ar.Get("/books/facets", s.handleListFacets)
			ar.Get("/books/{id}", s.handleGetBook)
			ar.Get("/books/{id}/episodes", s.handleListEpisodes)
			ar.Get("/books/{id}/cover", s.handleBookCover)
			ar.Get("/episodes/{id}/stream", s.handleEpisodeStream)
			ar.Get("/books/{id}/progress", s.handleGetProgress)
			ar.Put("/books/{id}/progress", s.handleUpsertProgress)
			ar.Post("/books/{id}/relisten", s.handleRelistenBook)
			ar.Get("/books/{id}/played-episodes", s.handleGetPlayedEpisodes)
			ar.Put("/books/{id}/played-episodes", s.handleUpdatePlayedEpisodes)
			ar.Get("/books/{id}/bookmarks", s.handleListBookmarks)
			ar.Post("/books/{id}/bookmarks", s.handleCreateBookmark)
			ar.Delete("/bookmarks/{id}", s.handleDeleteBookmark)
		})

		// Podcast read & personal progress endpoints
		pr.Group(func(pdr chi.Router) {
			pdr.Use(requirePodcastMiddleware)

			pdr.Get("/podcasts/capabilities", s.handlePodcastCapabilities)
			pdr.Get("/podcasts/download-status", s.handlePodcastDownloadStatus)
			pdr.Get("/podcasts/export-opml", s.handleExportOPML)
			pdr.Get("/podcasts", s.handleListPodcasts)
			pdr.Get("/podcasts/{id}", s.handleGetPodcast)
			pdr.Get("/podcasts/{id}/episodes", s.handleListPodcastEpisodes)
			pdr.Get("/podcasts/{id}/cover", s.handlePodcastCover)
			pdr.Get("/podcast-episodes/latest", s.handleLatestPodcastEpisodes)
			pdr.Get("/podcast-episodes/in-progress", s.handleInProgressPodcastEpisodes)
			pdr.Get("/podcast-episodes/{id}", s.handleGetPodcastEpisode)
			pdr.Get("/podcast-episodes/{id}/stream", s.handlePodcastEpisodeStream)
			pdr.Get("/podcast-episodes/{id}/progress", s.handleGetPodcastProgress)
			pdr.Put("/podcast-episodes/{id}/progress", s.handleUpsertPodcastProgress)
			pdr.Get("/podcast-episodes/{id}/ai", s.handleGetPodcastEpisodeAI)
			pdr.Get("/podcast-queue", s.handleGetPodcastQueue)
			pdr.Put("/podcast-queue", s.handleSavePodcastQueue)
			pdr.Post("/podcast-queue/items", s.handleEnqueuePodcastQueueItem)
			pdr.Delete("/podcast-queue/items/{episodeId}", s.handleRemovePodcastQueueItem)
			pdr.Delete("/podcast-queue", s.handleClearPodcastQueue)
		})

		// Podcast management endpoints (admin or allowPodcasts + allowManagePodcast)
		pr.Group(func(pmr chi.Router) {
			pmr.Use(requirePodcastManageMiddleware)

			pmr.Get("/podcasts/search", s.handlePodcastSearch)
			pmr.Post("/podcasts/preview", s.handlePodcastPreview)
			pmr.Post("/podcasts/import-opml", s.handleImportOPML)
			pmr.Post("/podcasts/refresh-all", s.handleRefreshAllPodcasts)
			pmr.Post("/podcasts", s.handleSubscribePodcast)
			pmr.Put("/podcasts/{id}", s.handleUpdatePodcast)
			pmr.Delete("/podcasts/{id}", s.handleDeletePodcast)
			pmr.Post("/podcasts/{id}/refresh", s.handleRefreshPodcast)
			pmr.Post("/podcasts/{id}/download-all", s.handleDownloadAllPodcastEpisodes)
			pmr.Post("/podcast-episodes/{id}/download", s.handleDownloadPodcastEpisode)
			pmr.Delete("/podcast-episodes/{id}/file", s.handleDeletePodcastEpisodeFile)
		})

		// Podcast AI execution endpoints (admin or allowPodcasts + allowAI)
		pr.Group(func(air chi.Router) {
			air.Use(requireAIMiddleware)

			air.Post("/podcast-episodes/{id}/ai/transcribe", s.handleTranscribePodcastEpisode)
			air.Post("/podcast-episodes/{id}/ai/translate", s.handleTranslatePodcastEpisode)
			air.Post("/podcast-episodes/{id}/ai/summarize", s.handleSummarizePodcastEpisode)
			air.Patch("/podcast-episodes/{id}/ai/speakers", s.handleUpdatePodcastEpisodeSpeakers)
			air.Delete("/podcast-episodes/{id}/ai", s.handleDeletePodcastEpisodeAI)
		})

		// Admin-only endpoints
		pr.Group(func(adr chi.Router) {
			adr.Use(requireAdminMiddleware)

			adr.Post("/books/trash", s.handleTrashBooks)
			adr.Put("/books/{id}/playback-prefs", s.handleUpdatePlaybackPrefs)
			adr.Put("/books/{id}/metadata", s.handleUpdateBookMetadata)
			adr.Post("/books/{id}/cover", s.handleUploadBookCover)
			adr.Post("/books/{id}/apply-scrape", s.handleApplyBookScrape)
			adr.Put("/books/{id}/episodes/order", s.handleReorderEpisodes)

			adr.Get("/scraper/search", s.handleScraperSearch)
			adr.Get("/scraper/status", s.handleScraperStatus)
			adr.Post("/scraper/trigger-downloads", s.handleTriggerDownloads)
			adr.Get("/scraper/logs", s.handleScrapeLogs)

			adr.Get("/downloads/preview", s.handleDownloadsPreview)
			adr.Post("/downloads/resolve-scrape", s.handleResolveDownloadScrape)
			adr.Post("/downloads/resolve-manual", s.handleResolveDownloadManual)
			adr.Post("/downloads/ignore", s.handleIgnoreDownload)
			adr.Post("/downloads/retry-reviews", s.handleRetryDownloadReviews)
			adr.Post("/downloads/reset-processed", s.handleResetProcessedDownloads)
			adr.Post("/library/rescan", s.handleLibraryRescan)

			adr.Get("/trash", s.handleListTrash)
			adr.Post("/trash/restore", s.handleRestoreTrash)
			adr.Delete("/trash", s.handlePurgeTrash)

			adr.Get("/settings", s.handleGetSettings)
			adr.Put("/settings", s.handleSaveSettings)
			adr.Get("/cache/transcode", s.handleGetTranscodeCacheStats)
			adr.Delete("/cache/transcode", s.handleClearTranscodeCache)
			adr.Get("/fs/dirs", s.handleBrowseDirs)

			adr.Get("/ai/settings", s.handleGetAISettings)
			adr.Put("/ai/settings", s.handleSaveAISettings)
			adr.Post("/ai/settings/test", s.handleTestAISettings)

			adr.Get("/users", s.handleListUsers)
			adr.Post("/users", s.handleCreateUser)
			adr.Get("/users/{id}", s.handleGetUser)
			adr.Put("/users/{id}", s.handleUpdateUser)
			adr.Post("/users/{id}/password", s.handleResetUserPassword)
			adr.Post("/users/{id}/revoke-tokens", s.handleRevokeUserTokens)
			adr.Delete("/users/{id}", s.handleDeleteUser)
		})
	})

	return r
}

func (s *Server) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.requireAuth(w) {
			return
		}
		mw := s.Auth.Middleware(func(w http.ResponseWriter, _ *http.Request, err error) {
			httpx.WriteError(w, http.StatusUnauthorized, err.Error())
		})
		mw(next).ServeHTTP(w, r)
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuth(w) {
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	user, tok, err := s.Auth.Authenticate(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, auth.ErrUserDisabled) {
			httpx.WriteError(w, http.StatusForbidden, err.Error())
			return
		}
		httpx.WriteError(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": tok,
		"user":  user,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"user": auth.UserFromContext(r.Context())})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuth(w) {
		return
	}
	u := auth.UserFromContext(r.Context())
	var req struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.Auth.ChangePassword(r.Context(), u, req.OldPassword, req.NewPassword); err != nil {
		switch {
		case errors.Is(err, auth.ErrPasswordTooShort):
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, auth.ErrWrongOldPassword), errors.Is(err, auth.ErrUserNotFound):
			httpx.WriteError(w, http.StatusUnauthorized, err.Error())
		default:
			httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	resp := map[string]any{"ok": true}
	if updated, err := s.DB.GetUserByUsername(r.Context(), u.Username); err == nil && updated != nil {
		resp["token"] = s.Auth.SignTokenForUser(updated)
	}
	writeJSON(w, http.StatusOK, resp)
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
	if !s.requireMedia(w) {
		return
	}
	id := chi.URLParam(r, "id")
	book, err := s.DB.GetBookByID(r.Context(), id)
	if err != nil || book == nil {
		http.NotFound(w, r)
		return
	}
	s.Media.ServeCover(w, r, media.CoverRequest{
		Kind:       media.CoverKindBook,
		EntityID:   book.ID,
		CoverArtID: book.CoverArtID,
		RelDir:     book.RelDir,
	})
}

func (s *Server) handleEpisodeStream(w http.ResponseWriter, r *http.Request) {
	if !s.requireMedia(w) {
		return
	}
	id := chi.URLParam(r, "id")
	ep, err := s.DB.GetEpisodeByID(r.Context(), id)
	if err != nil || ep == nil {
		http.NotFound(w, r)
		return
	}
	s.Media.ServeAudio(w, r, media.AudioRequest{
		Local: media.AudioDescriptor{
			AbsPath:     filepath.Join(s.Cfg.BookDir, filepath.FromSlash(ep.RelPath)),
			Duration:    ep.Duration,
			BitRate:     ep.BitRate,
			Suffix:      ep.Suffix,
			ContentType: ep.ContentType,
		},
		Options: media.ParseStreamOptions(r, "mp3"),
	})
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
	if !s.requirePlayback(w) {
		return
	}
	res, err := s.Playback.RecordBookProgress(r.Context(), playback.BookProgressInput{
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
	if !s.requirePlayback(w) {
		return
	}
	pr, err := s.Playback.RelistenBook(r.Context(), playback.RelistenInput{
		Username:          u.Username,
		BookID:            id,
		DeviceID:          strings.TrimSpace(req.DeviceID),
		ClientUpdatedAtMs: req.ClientUpdatedAtMs,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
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
	if !s.requirePlayback(w) {
		return
	}
	ids, err := s.Playback.UpdatePlayedEpisodes(r.Context(), playback.PlayedEpisodesInput{
		Username:      u.Username,
		BookID:        id,
		Action:        req.Action,
		EpisodeID:     req.EpisodeID,
		EpisodeIDs:    req.EpisodeIDs,
		IncludeTarget: req.IncludeTarget,
		DeviceID:      req.DeviceID,
	})
	if err != nil {
		if errors.Is(err, playback.ErrMissingEpisodeID) || errors.Is(err, playback.ErrInvalidAction) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"playedEpisodeIds": ids})
}

func (s *Server) handleProgressEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}
	if !s.requirePlayback(w) {
		return
	}
	u := auth.UserFromContext(r.Context())

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, cancel := s.Playback.Subscribe(u.Username)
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
	payload := map[string]any{
		"settings":             st,
		"downloadDirStatuses":  statuses,
		"scraperSourceCatalog": scraper.AllSources(),
		"bookDir":              s.Cfg.BookDir,
		"podcastDir":           s.Cfg.EffectivePodcastDir(),
		"dataDir":              s.Cfg.DataDir,
		"port":                 s.Cfg.Port,
	}
	if s.Media != nil {
		payload["transcodeCache"] = s.Media.GetTranscodeCacheStats()
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleGetTranscodeCacheStats(w http.ResponseWriter, _ *http.Request) {
	if !s.requireMedia(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.Media.GetTranscodeCacheStats())
}

func (s *Server) handleClearTranscodeCache(w http.ResponseWriter, _ *http.Request) {
	if !s.requireMedia(w) {
		return
	}
	removed, freedBytes, err := s.Media.ClearTranscodeCache()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"removed":    removed,
		"freedBytes": freedBytes,
		"stats":      s.Media.GetTranscodeCacheStats(),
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
		PublicLoginUsersEnabled       *bool     `json:"publicLoginUsersEnabled"`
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
	publicLoginUsers := cur.PublicLoginUsersEnabled
	if rawReq.PublicLoginUsersEnabled != nil {
		publicLoginUsers = *rawReq.PublicLoginUsersEnabled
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
		PublicLoginUsersEnabled:       publicLoginUsers,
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
