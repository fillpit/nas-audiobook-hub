package abs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/podcast"
	"nas-audiobook-hub/internal/syncbus"
)

const (
	DefaultLibraryID = "lib-audiobooks"
	PodcastLibraryID = "lib-podcasts"
)

type playSession struct {
	ID        string
	Username  string
	MediaType string // "book" | "podcast"
	BookID    string
	PodcastID string
	EpisodeID string
	DeviceID  string
	Created   int64
}

type Server struct {
	Cfg     config.Config
	DB      *db.Store
	Media   *media.Manager
	Podcast *podcast.Manager
	SyncHub *syncbus.Hub

	sessMu   sync.RWMutex
	sessions map[string]playSession
}

func NewServer(cfg config.Config, store *db.Store, mm *media.Manager) *Server {
	return NewServerWithPodcast(cfg, store, mm, nil)
}

func NewServerWithPodcast(cfg config.Config, store *db.Store, mm *media.Manager, pm *podcast.Manager) *Server {
	return &Server{
		Cfg:      cfg,
		DB:       store,
		Media:    mm,
		Podcast:  pm,
		sessions: make(map[string]playSession),
	}
}

func (s *Server) MountRoutes(r chi.Router) {
	r.Group(func(g chi.Router) {
		g.Use(s.CompatMiddleware)

		g.Get("/ping", s.handlePing)
		g.Get("/status", s.handleStatus)
		g.Post("/login", s.handleLogin)

		g.Group(func(ag chi.Router) {
			ag.Use(s.AuthMiddleware)

			ag.Post("/api/authorize", s.handleAuthorize)

			ag.Get("/api/libraries", s.handleLibraries)
			ag.Get("/api/libraries/{id}", s.handleGetLibrary)
			ag.Get("/api/libraries/{id}/items", s.handleLibraryItems)
			ag.Get("/api/libraries/{id}/personalized", s.handleLibraryPersonalized)
			ag.Get("/api/libraries/{id}/search", s.handleLibrarySearch)
			ag.Get("/api/libraries/{id}/authors", s.handleLibraryAuthors)
			ag.Get("/api/libraries/{id}/series", s.handleLibrarySeries)
			ag.Get("/api/libraries/{id}/recent-episodes", s.handleLibraryRecentEpisodes)

			ag.Get("/api/items/{id}", s.handleGetItem)
			ag.Get("/api/items/{id}/cover", s.handleItemCover)
			ag.Get("/api/items/{id}/file/{ino}", s.handleItemFile)
			ag.Get("/api/items/{id}/file/{ino}/download", s.handleItemFile)
			ag.Post("/api/items/{id}/play", s.handlePlayItem)
			ag.Post("/api/items/{id}/play/{episodeId}", s.handlePlayPodcastEpisode)

			ag.Post("/api/sessions/{id}/sync", s.handleSyncSession)
			ag.Post("/api/sessions/{id}/close", s.handleCloseSession)

			ag.Get("/api/me", s.handleMe)
			ag.Get("/api/me/items-in-progress", s.handleMeItemsInProgress)
			ag.Get("/api/me/progress/{id}", s.handleGetProgress)
			ag.Patch("/api/me/progress/{id}", s.handlePatchProgress)
			ag.Get("/api/me/progress/{id}/{episodeId}", s.handleGetPodcastProgress)
			ag.Patch("/api/me/progress/{id}/{episodeId}", s.handlePatchPodcastProgress)
			ag.Patch("/api/me/progress/batch/update", s.handleBatchUpdateProgress)
			ag.Post("/api/me/item/{id}/bookmark", s.handleCreateBookmark)
			ag.Delete("/api/me/item/{id}/bookmark/{time}", s.handleDeleteBookmark)
		})
	})
}

func (s *Server) CompatMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if st, err := s.DB.GetRuntimeSettings(r.Context()); err == nil && !st.AbsCompatEnabled {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "Audiobookshelf 兼容模式已关闭"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := auth.ExtractBearerOrQueryToken(r)
		username, ok := auth.VerifyToken(s.DB.Key, tok)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		user, err := s.DB.GetUserByUsername(r.Context(), username)
		if err != nil || user == nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), user)))
	})
}

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"app":           "audiobookshelf",
		"serverVersion": "2.17.0",
		"isInit":        true,
		"language":      "zh-cn",
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	user, err := s.DB.GetUserByUsername(r.Context(), strings.TrimSpace(req.Username))
	if err != nil || user == nil {
		http.Error(w, "Invalid username or password", http.StatusUnauthorized)
		return
	}
	plainPass, err := s.DB.DecryptUserPassword(user)
	if err != nil || plainPass != req.Password {
		http.Error(w, "Invalid username or password", http.StatusUnauthorized)
		return
	}
	tok := auth.SignToken(s.DB.Key, user.Username)
	writeJSON(w, http.StatusOK, s.buildLoginPayload(r.Context(), user, tok))
}

func (s *Server) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	tok := auth.ExtractBearerOrQueryToken(r)
	writeJSON(w, http.StatusOK, s.buildLoginPayload(r.Context(), u, tok))
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	tok := auth.ExtractBearerOrQueryToken(r)
	writeJSON(w, http.StatusOK, s.buildABSUser(r.Context(), u, tok))
}

func (s *Server) buildLoginPayload(ctx context.Context, u *db.User, tok string) map[string]any {
	return map[string]any{
		"user":                 s.buildABSUser(ctx, u, tok),
		"userDefaultLibraryId": DefaultLibraryID,
		"serverSettings": map[string]any{
			"id":                    "storyhub-server",
			"version":               "2.17.0",
			"bookshelfView":         1,
			"sortingIgnorePrefix":   false,
			"chromecastEnabled":     false,
			"enableEReader":         false,
			"dateFormat":            "yyyy-MM-dd",
			"timeFormat":            "HH:mm",
			"language":              "zh-cn",
			"storeCoverWithItem":    true,
			"storeMetadataWithItem": true,
		},
	}
}

func (s *Server) buildABSUser(ctx context.Context, u *db.User, tok string) map[string]any {
	mediaProgress := make([]map[string]any, 0)
	if bookProgs, err := s.DB.ListBookProgressByUser(ctx, u.Username); err == nil {
		for _, item := range bookProgs {
			b := db.Book{ID: item.BookID, TotalDuration: item.TotalDuration}
			mediaProgress = append(mediaProgress, buildABSProgress(b, item.Progress))
		}
	}
	bookmarks := make([]map[string]any, 0)
	if bms, err := s.DB.ListAllBookmarksByUser(ctx, u.Username); err == nil {
		for _, bm := range bms {
			bookmarks = append(bookmarks, buildABSBookmark(bm))
		}
	}
	if podProgs, err := s.DB.ListPodcastProgressByUser(ctx, u.Username); err == nil {
		for _, pp := range podProgs {
			mediaProgress = append(mediaProgress, buildABSPodcastProgress(pp))
		}
	}
	userType := "user"
	if u.IsAdmin {
		userType = "admin"
	}
	return map[string]any{
		"id":            u.ID,
		"username":      u.Username,
		"type":          userType,
		"token":         tok,
		"isActive":      true,
		"isLocked":      false,
		"createdAt":     u.CreatedAt * 1000,
		"mediaProgress": mediaProgress,
		"bookmarks":     bookmarks,
		"permissions": map[string]any{
			"download": true,
			"update":   u.IsAdmin,
			"delete":   u.IsAdmin,
			"upload":   u.IsAdmin,
			"accessAllLibraries": true,
			"accessAllTags":      true,
			"accessExplicitContent": true,
		},
	}
}

func (s *Server) absLibraryObject() map[string]any {
	now := time.Now().UnixMilli()
	return map[string]any{
		"id":           DefaultLibraryID,
		"name":         "有声书库",
		"displayOrder": 1,
		"icon":         "audiobookshelf",
		"mediaType":    "book",
		"provider":     "storyhub",
		"folders": []map[string]any{
			{
				"id":        "folder-audiobooks",
				"fullPath":  s.Cfg.BookDir,
				"libraryId": DefaultLibraryID,
				"addedAt":   now,
			},
		},
		"settings": map[string]any{
			"coverAspectRatio": 1,
			"disableWatcher":   false,
		},
		"createdAt":     now,
		"lastUpdate":    now,
	}
}

func (s *Server) handleLibraries(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"libraries": []map[string]any{
			s.absLibraryObject(),
			s.absPodcastLibraryObject(),
		},
	})
}

func (s *Server) handleGetLibrary(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == PodcastLibraryID {
		libObj := s.absPodcastLibraryObject()
		if strings.Contains(r.URL.Query().Get("include"), "filterdata") {
			pods, _ := s.DB.ListPodcasts(r.Context(), db.PodcastFilter{})
			genreSet := make(map[string]struct{})
			genres := make([]string, 0)
			for _, p := range pods {
				for _, part := range strings.Split(p.Category, ",") {
					g := strings.TrimSpace(part)
					if g == "" {
						continue
					}
					if _, exists := genreSet[g]; !exists {
						genreSet[g] = struct{}{}
						genres = append(genres, g)
					}
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"library": libObj,
				"filterdata": map[string]any{
					"authors":   []any{},
					"narrators": []string{},
					"genres":    genres,
					"tags":      []string{},
					"series":    []any{},
				},
			})
			return
		}
		writeJSON(w, http.StatusOK, libObj)
		return
	}
	if id != DefaultLibraryID {
		http.NotFound(w, r)
		return
	}

	libObj := s.absLibraryObject()
	if strings.Contains(r.URL.Query().Get("include"), "filterdata") {
		authors, _ := s.DB.ListFacets(r.Context(), "author")
		narrators, _ := s.DB.ListFacets(r.Context(), "narrator")
		series, _ := s.DB.ListFacets(r.Context(), "series")

		absAuthors := make([]map[string]any, 0, len(authors))
		for _, a := range authors {
			absAuthors = append(absAuthors, map[string]any{
				"id":   db.StableID("author", a.Name),
				"name": a.Name,
			})
		}
		absNarrators := make([]string, 0, len(narrators))
		for _, n := range narrators {
			absNarrators = append(absNarrators, n.Name)
		}
		absSeries := make([]map[string]any, 0, len(series))
		for _, sr := range series {
			absSeries = append(absSeries, map[string]any{
				"id":   db.StableID("series", sr.Name),
				"name": sr.Name,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"library": libObj,
			"filterdata": map[string]any{
				"authors":   absAuthors,
				"narrators": absNarrators,
				"genres":    []string{},
				"tags":      []string{},
				"series":    absSeries,
			},
		})
		return
	}
	writeJSON(w, http.StatusOK, libObj)
}

func (s *Server) handleLibraryItems(w http.ResponseWriter, r *http.Request) {
	if chi.URLParam(r, "id") == PodcastLibraryID {
		s.handlePodcastLibraryItems(w, r)
		return
	}
	u := auth.UserFromContext(r.Context())
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 0 {
		page = 0
	}
	sortParam := "recent"
	if strings.Contains(q.Get("sort"), "title") {
		sortParam = "title"
	}

	books, total, err := s.DB.ListBooks(r.Context(), db.BookFilter{
		Query:    q.Get("search"),
		Sort:     sortParam,
		Offset:   page * limit,
		Limit:    limit,
		Username: u.Username,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	results := make([]map[string]any, 0, len(books))
	for _, b := range books {
		results = append(results, s.buildABSLibraryItem(b, nil, false))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results":  results,
		"total":    total,
		"limit":    limit,
		"page":     page,
		"sortBy":   q.Get("sort"),
		"sortDesc": q.Get("desc") == "1",
	})
}

func (s *Server) handleLibraryPersonalized(w http.ResponseWriter, r *http.Request) {
	if chi.URLParam(r, "id") == PodcastLibraryID {
		s.handlePodcastLibraryPersonalized(w, r)
		return
	}
	u := auth.UserFromContext(r.Context())
	inProg, _ := s.DB.ListInProgressBooks(r.Context(), u.Username, 12)
	recent, _, _ := s.DB.ListBooks(r.Context(), db.BookFilter{Limit: 12, Sort: "recent", Username: u.Username, SkipCount: true})

	progEntities := make([]map[string]any, 0, len(inProg))
	for _, b := range inProg {
		progEntities = append(progEntities, s.buildABSLibraryItem(b, nil, false))
	}
	recentEntities := make([]map[string]any, 0, len(recent))
	for _, b := range recent {
		recentEntities = append(recentEntities, s.buildABSLibraryItem(b, nil, false))
	}

	shelves := []map[string]any{
		{
			"id":       "continue-listening",
			"label":    "继续收听",
			"labelStringKey": "LabelContinueListening",
			"type":     "book",
			"entities": progEntities,
		},
		{
			"id":       "recently-added",
			"label":    "最近入库",
			"labelStringKey": "LabelRecentlyAdded",
			"type":     "book",
			"entities": recentEntities,
		},
	}
	writeJSON(w, http.StatusOK, shelves)
}

func (s *Server) handleLibrarySearch(w http.ResponseWriter, r *http.Request) {
	if chi.URLParam(r, "id") == PodcastLibraryID {
		s.handlePodcastLibrarySearch(w, r)
		return
	}
	u := auth.UserFromContext(r.Context())
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	books, _, _ := s.DB.ListBooks(r.Context(), db.BookFilter{
		Query:     query,
		Limit:     30,
		Username:  u.Username,
		SkipCount: true,
	})
	bookResults := make([]map[string]any, 0, len(books))
	for _, b := range books {
		bookResults = append(bookResults, map[string]any{
			"libraryItem": s.buildABSLibraryItem(b, nil, false),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"book":      bookResults,
		"narrators": []any{},
		"authors":   []any{},
		"series":    []any{},
		"tags":      []any{},
	})
}

func (s *Server) handleLibraryAuthors(w http.ResponseWriter, r *http.Request) {
	facets, _ := s.DB.ListFacets(r.Context(), "author")
	authors := make([]map[string]any, 0, len(facets))
	for _, f := range facets {
		authors = append(authors, map[string]any{
			"id":       db.StableID("author", f.Name),
			"name":     f.Name,
			"numBooks": f.BookCount,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"authors": authors})
}

func (s *Server) handleLibrarySeries(w http.ResponseWriter, r *http.Request) {
	facets, _ := s.DB.ListFacets(r.Context(), "series")
	series := make([]map[string]any, 0, len(facets))
	for _, f := range facets {
		series = append(series, map[string]any{
			"id":    db.StableID("series", f.Name),
			"name":  f.Name,
			"books": []any{},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": series,
		"total":   len(series),
		"limit":   50,
		"page":    0,
	})
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	book, err := s.DB.GetBookByID(r.Context(), id)
	if err == nil && book != nil {
		compact := r.URL.Query().Get("compact") == "1"
		etag := buildBookItemETag(*book, compact)
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "private, no-cache")
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if pr, _ := s.DB.GetProgress(r.Context(), u.Username, id); pr != nil {
			book.Progress = pr
		}
		eps, _, _ := s.DB.ListEpisodes(r.Context(), id, db.EpisodeQuery{Order: "asc"})
		writeJSON(w, http.StatusOK, s.buildABSLibraryItemWithOptions(*book, eps, true, compact))
		return
	}
	pod, err := s.DB.GetPodcastByID(r.Context(), id)
	if err != nil || pod == nil {
		http.NotFound(w, r)
		return
	}
	eps, _, _ := s.DB.ListPodcastEpisodes(r.Context(), id, u.Username, db.PodcastEpisodeQuery{
		Order:     "desc",
		Limit:     5000,
		SkipCount: true,
	})
	writeJSON(w, http.StatusOK, s.buildABSPodcastLibraryItem(*pod, eps, true))
}

func (s *Server) handleItemCover(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	size, _ := strconv.Atoi(r.URL.Query().Get("width"))
	if size <= 0 {
		size, _ = strconv.Atoi(r.URL.Query().Get("size"))
	}
	book, err := s.DB.GetBookByID(r.Context(), id)
	if err == nil && book != nil {
		if book.CoverArtID != "" {
			if cp := s.Media.FindCoverFile(book.CoverArtID); cp != "" {
				s.Media.ServeCoverFile(w, r, cp, book.CoverArtID, size, true)
				return
			}
		}
		bookDir := filepath.Join(s.Cfg.BookDir, filepath.FromSlash(book.RelDir))
		for _, name := range []string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "folder.jpg", "folder.png"} {
			p := filepath.Join(bookDir, name)
			if st, stErr := os.Stat(p); stErr == nil && !st.IsDir() {
				s.Media.ServeCoverFile(w, r, p, book.ID, size, false)
				return
			}
		}
		http.NotFound(w, r)
		return
	}
	pod, err := s.DB.GetPodcastByID(r.Context(), id)
	if err != nil || pod == nil {
		http.NotFound(w, r)
		return
	}
	if pod.CoverArtID != "" {
		if cp := s.Media.FindCoverFile(pod.CoverArtID); cp != "" {
			s.Media.ServeCoverFile(w, r, cp, pod.CoverArtID, size, true)
			return
		}
	}
	if pod.RelDir != "" {
		podDir := filepath.Join(s.Cfg.EffectivePodcastDir(), filepath.FromSlash(pod.RelDir))
		for _, name := range []string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "cover.gif"} {
			p := filepath.Join(podDir, name)
			if st, stErr := os.Stat(p); stErr == nil && !st.IsDir() {
				s.Media.ServeCoverFile(w, r, p, pod.ID, size, false)
				return
			}
		}
	}
	http.NotFound(w, r)
}

func (s *Server) handleItemFile(w http.ResponseWriter, r *http.Request) {
	itemID := chi.URLParam(r, "id")
	ino := chi.URLParam(r, "ino")
	ep, err := s.DB.GetEpisodeByID(r.Context(), ino)
	if err == nil && ep != nil && ep.BookID == itemID {
		absPath := filepath.Join(s.Cfg.BookDir, filepath.FromSlash(ep.RelPath))
		s.Media.ServeAudioFile(w, r, absPath, ep, media.StreamOptions{})
		return
	}
	if pep, pErr := s.DB.GetPodcastEpisodeByID(r.Context(), ino, ""); pErr == nil && pep != nil && pep.PodcastID == itemID {
		if pep.DownloadStatus == "downloaded" && pep.RelPath != "" {
			absPath := filepath.Join(s.Cfg.EffectivePodcastDir(), filepath.FromSlash(pep.RelPath))
			if st, stErr := os.Stat(absPath); stErr == nil && !st.IsDir() && st.Size() > 0 {
				adapted := &db.Episode{
					ID:          pep.ID,
					Title:       pep.Title,
					FileName:    pep.FileName,
					RelPath:     pep.RelPath,
					Duration:    pep.Duration,
					BitRate:     pep.BitRate,
					SampleRate:  pep.SampleRate,
					Channels:    pep.Channels,
					Size:        pep.Size,
					Suffix:      pep.Suffix,
					ContentType: pep.ContentType,
				}
				s.Media.ServeAudioFile(w, r, absPath, adapted, media.StreamOptions{})
				return
			}
		}
		if s.Podcast != nil && pep.AudioURL != "" {
			s.Podcast.ProxyRemoteAudio(w, r, pep)
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) handlePlayItem(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	book, err := s.DB.GetBookByID(r.Context(), id)
	if err != nil || book == nil {
		http.NotFound(w, r)
		return
	}
	eps, _, _ := s.DB.ListEpisodes(r.Context(), id, db.EpisodeQuery{Order: "asc"})
	pr, _ := s.DB.GetProgress(r.Context(), u.Username, id)
	book.Progress = pr
	currentTime := 0.0
	if pr != nil && !pr.IsFinished {
		currentTime = pr.TotalPositionSec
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
		MediaType: "book",
		BookID:    id,
		DeviceID:  strings.TrimSpace(playReq.DeviceInfo.DeviceID),
		Created:   time.Now().Unix(),
	}
	s.sessMu.Unlock()

	audioTracks := make([]map[string]any, 0, len(eps))
	chapters := make([]map[string]any, 0, len(eps))
	for i, ep := range eps {
		audioTracks = append(audioTracks, map[string]any{
			"index":       i,
			"startOffset": float64(ep.StartOffset),
			"duration":    float64(ep.Duration),
			"title":       ep.Title,
			"contentUrl":  "/api/items/" + id + "/file/" + ep.ID,
			"mimeType":    ep.ContentType,
			"metadata": map[string]any{
				"filename": ep.FileName,
				"ext":      "." + ep.Suffix,
				"size":     ep.Size,
			},
		})
		chapters = append(chapters, map[string]any{
			"id":        i,
			"episodeId": ep.ID,
			"start":     float64(ep.StartOffset),
			"end":       float64(ep.StartOffset + ep.Duration),
			"title":     ep.Title,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":            sessID,
		"userId":        u.ID,
		"libraryId":     DefaultLibraryID,
		"libraryItemId": id,
		"mediaType":     "book",
		"displayTitle":  book.Title,
		"displayAuthor": book.Author,
		"duration":      float64(book.TotalDuration),
		"currentTime":   currentTime,
		"playMethod":    0,
		"audioTracks":   audioTracks,
		"chapters":      chapters,
		"libraryItem":   s.buildABSLibraryItem(*book, nil, false),
	})
}

func (s *Server) applySessionProgressPayload(ctx context.Context, username string, sess playSession, r *http.Request) {
	var req struct {
		CurrentTime       *float64 `json:"currentTime"`
		Duration          *float64 `json:"duration"`
		ClientUpdatedAtMs *int64   `json:"clientUpdatedAtMs"`
		UpdatedAt         *int64   `json:"updatedAt"`
		DeviceID          string   `json:"deviceId"`
		Force             bool     `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return
	}
	clientMs := req.ClientUpdatedAtMs
	if clientMs == nil && req.UpdatedAt != nil && *req.UpdatedAt > 0 {
		clientMs = req.UpdatedAt
	}
	deviceID := strings.TrimSpace(req.DeviceID)
	if deviceID == "" {
		deviceID = sess.DeviceID
	}
	if sess.MediaType == "podcast" {
		posSec := -1.0
		if req.CurrentTime != nil {
			posSec = *req.CurrentTime
		}
		durSec := 0.0
		if req.Duration != nil {
			durSec = *req.Duration
		}
		if posSec >= 0 || durSec > 0 {
			if res, err := s.DB.UpsertPodcastProgressWithResult(ctx, db.PodcastProgressUpdateInput{
				Username:          username,
				EpisodeID:         sess.EpisodeID,
				PositionSec:       posSec,
				DurationSec:       durSec,
				ClientUpdatedAtMs: clientMs,
				DeviceID:          deviceID,
				Force:             req.Force,
			}); err == nil && res.Applied && res.Progress != nil && s.SyncHub != nil {
				s.SyncHub.Publish(username, syncbus.PodcastEvent(*res.Progress))
			}
		}
	} else if req.CurrentTime != nil {
		if res, err := s.DB.UpsertProgressWithResult(ctx, db.ProgressUpdateInput{
			Username:          username,
			BookID:            sess.BookID,
			TotalPositionSec:  req.CurrentTime,
			ClientUpdatedAtMs: clientMs,
			DeviceID:          deviceID,
			Force:             req.Force,
		}); err == nil && res.Applied && s.SyncHub != nil {
			s.SyncHub.Publish(username, syncbus.BookEvent(res.Progress))
		}
	}
}

func (s *Server) handleSyncSession(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	sessID := chi.URLParam(r, "id")
	s.sessMu.RLock()
	sess, ok := s.sessions[sessID]
	s.sessMu.RUnlock()
	if !ok || sess.Username != u.Username {
		http.NotFound(w, r)
		return
	}
	s.applySessionProgressPayload(r.Context(), u.Username, sess, r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleCloseSession(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	sessID := chi.URLParam(r, "id")
	s.sessMu.Lock()
	sess, ok := s.sessions[sessID]
	if ok && sess.Username == u.Username {
		delete(s.sessions, sessID)
	}
	s.sessMu.Unlock()
	if ok {
		s.applySessionProgressPayload(r.Context(), u.Username, sess, r)
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleMeItemsInProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	books, _ := s.DB.ListInProgressBooks(r.Context(), u.Username, 25)
	items := make([]map[string]any, 0, len(books))
	for _, b := range books {
		items = append(items, s.buildABSLibraryItem(b, nil, false))
	}
	if podEps, err := s.DB.ListInProgressPodcastEpisodes(r.Context(), u.Username, 25); err == nil && len(podEps) > 0 {
		podIDs := make([]string, 0, len(podEps))
		for _, ep := range podEps {
			podIDs = append(podIDs, ep.PodcastID)
		}
		podMap, _ := s.DB.GetPodcastsByIDs(r.Context(), podIDs)
		for _, ep := range podEps {
			pod, ok := podMap[ep.PodcastID]
			if !ok {
				continue
			}
			item := s.buildABSPodcastLibraryItem(pod, nil, false)
			item["recentEpisode"] = s.buildABSPodcastEpisode(ep, 0)
			items = append(items, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"libraryItems": items})
}

func (s *Server) handleGetProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	book, err := s.DB.GetBookByID(r.Context(), id)
	if err != nil || book == nil {
		http.NotFound(w, r)
		return
	}
	pr, err := s.DB.GetProgress(r.Context(), u.Username, id)
	if err != nil || pr == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, buildABSProgress(*book, *pr))
}

func (s *Server) handlePatchProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var req struct {
		CurrentTime       *float64 `json:"currentTime"`
		IsFinished        *bool    `json:"isFinished"`
		UndoFinish        bool     `json:"undoFinish"`
		ClientUpdatedAtMs *int64   `json:"clientUpdatedAtMs"`
		UpdatedAt         *int64   `json:"updatedAt"`
		DeviceID          string   `json:"deviceId"`
		Force             bool     `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	clientMs := req.ClientUpdatedAtMs
	if clientMs == nil && req.UpdatedAt != nil && *req.UpdatedAt > 0 {
		clientMs = req.UpdatedAt
	}
	res, err := s.DB.UpsertProgressWithResult(r.Context(), db.ProgressUpdateInput{
		Username:          u.Username,
		BookID:            id,
		TotalPositionSec:  req.CurrentTime,
		IsFinished:        req.IsFinished,
		UndoFinish:        req.UndoFinish,
		ClientUpdatedAtMs: clientMs,
		DeviceID:          strings.TrimSpace(req.DeviceID),
		Force:             req.Force,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if res.Applied && s.SyncHub != nil {
		s.SyncHub.Publish(u.Username, syncbus.BookEvent(res.Progress))
	}
	payload := buildABSProgress(db.Book{ID: id, TotalDuration: res.BookTotalDuration}, res.Progress)
	payload["applied"] = res.Applied
	payload["stale"] = res.Stale
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleCreateBookmark(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var req struct {
		Time  float64 `json:"time"`
		Title string  `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	bm, err := s.DB.CreateBookmark(r.Context(), db.Bookmark{
		Username:         u.Username,
		BookID:           id,
		TotalPositionSec: req.Time,
		Title:            strings.TrimSpace(req.Title),
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, buildABSBookmark(bm))
}

func (s *Server) handleDeleteBookmark(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	tSec, _ := strconv.ParseFloat(chi.URLParam(r, "time"), 64)
	if err := s.DB.DeleteBookmarkByTime(r.Context(), u.Username, id, tSec); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Server) buildABSLibraryItem(b db.Book, eps []db.Episode, expanded bool) map[string]any {
	return s.buildABSLibraryItemWithOptions(b, eps, expanded, false)
}

func (s *Server) buildABSLibraryItemWithOptions(b db.Book, eps []db.Episode, expanded bool, compact bool) map[string]any {
	authors := []map[string]any{}
	if strings.TrimSpace(b.Author) != "" {
		authors = append(authors, map[string]any{
			"id":   db.StableID("author", b.Author),
			"name": b.Author,
		})
	}
	narrators := []string{}
	if strings.TrimSpace(b.Narrator) != "" {
		narrators = append(narrators, b.Narrator)
	}
	genres := []string{}
	if strings.TrimSpace(b.Genre) != "" {
		genres = append(genres, b.Genre)
	}
	series := []map[string]any{}
	if strings.TrimSpace(b.Series) != "" {
		series = append(series, map[string]any{
			"id":       db.StableID("series", b.Series),
			"name":     b.Series,
			"sequence": b.SeriesSeq,
		})
	}
	pubYear := ""
	if b.Year > 0 {
		pubYear = strconv.Itoa(b.Year)
	}

	metadata := map[string]any{
		"title":          b.Title,
		"subtitle":       nilIfEmpty(b.Subtitle),
		"authors":        authors,
		"narrators":      narrators,
		"series":         series,
		"genres":         genres,
		"publishedYear":  nilIfEmpty(pubYear),
		"description":    nilIfEmpty(b.Description),
		"language":       b.Language,
		"authorName":     b.Author,
		"narratorName":   b.Narrator,
		"seriesName":     b.Series,
	}

	mediaObj := map[string]any{
		"id":            "media-" + b.ID,
		"libraryItemId": b.ID,
		"metadata":      metadata,
		"duration":      float64(b.TotalDuration),
		"size":          b.TotalSize,
		"numTracks":     b.EpisodeCount,
		"numAudioFiles": b.EpisodeCount,
		"numChapters":   b.EpisodeCount,
	}
	if b.CoverArtID != "" {
		mediaObj["coverPath"] = "/api/items/" + b.ID + "/cover"
	}

	if expanded && len(eps) > 0 {
		var audioFiles []map[string]any
		if !compact {
			audioFiles = make([]map[string]any, 0, len(eps))
		}
		tracks := make([]map[string]any, 0, len(eps))
		chapters := make([]map[string]any, 0, len(eps))
		for i, ep := range eps {
			if !compact {
				audioFiles = append(audioFiles, map[string]any{
					"index":      ep.IndexNum,
					"ino":        ep.ID,
					"duration":   float64(ep.Duration),
					"mimeType":   ep.ContentType,
					"bitRate":    ep.BitRate * 1000,
					"channels":   ep.Channels,
					"sampleRate": ep.SampleRate,
					"metadata": map[string]any{
						"filename": ep.FileName,
						"ext":      "." + ep.Suffix,
						"path":     filepath.Join(s.Cfg.BookDir, filepath.FromSlash(ep.RelPath)),
						"relPath":  ep.FileName,
						"size":     ep.Size,
					},
				})
			}
			tracks = append(tracks, map[string]any{
				"index":       i,
				"startOffset": float64(ep.StartOffset),
				"duration":    float64(ep.Duration),
				"title":       ep.Title,
				"contentUrl":  "/api/items/" + b.ID + "/file/" + ep.ID,
				"mimeType":    ep.ContentType,
			})
			chapters = append(chapters, map[string]any{
				"id":        i,
				"episodeId": ep.ID,
				"start":     float64(ep.StartOffset),
				"end":       float64(ep.StartOffset + ep.Duration),
				"title":     ep.Title,
			})
		}
		if !compact {
			mediaObj["audioFiles"] = audioFiles
		}
		mediaObj["tracks"] = tracks
		mediaObj["chapters"] = chapters
	}

	item := map[string]any{
		"id":         b.ID,
		"ino":        b.ID,
		"libraryId":  DefaultLibraryID,
		"folderId":   "folder-audiobooks",
		"path":       filepath.Join(s.Cfg.BookDir, filepath.FromSlash(b.RelDir)),
		"relPath":    b.RelDir,
		"isFile":     false,
		"mediaType":  "book",
		"media":      mediaObj,
		"numFiles":   b.EpisodeCount,
		"size":       b.TotalSize,
		"addedAt":    b.CreatedAt * 1000,
		"updatedAt":  b.UpdatedAt * 1000,
	}
	if b.Progress != nil {
		item["userMediaProgress"] = buildABSProgress(b, *b.Progress)
	}
	return item
}

func buildABSProgress(b db.Book, p db.PlaybackProgress) map[string]any {
	lastUpdateMs := p.UpdatedAtMs
	if lastUpdateMs <= 0 {
		lastUpdateMs = p.UpdatedAt * 1000
	}
	return map[string]any{
		"id":                        "prog-" + b.ID,
		"libraryItemId":             b.ID,
		"episodeId":                 nil,
		"mediaItemId":               "media-" + b.ID,
		"mediaItemType":             "book",
		"duration":                  float64(b.TotalDuration),
		"progress":                  p.ProgressRatio,
		"currentTime":               p.TotalPositionSec,
		"isFinished":                p.IsFinished,
		"finishCount":               p.FinishCount,
		"hideFromContinueListening": false,
		"lastUpdate":                lastUpdateMs,
		"startedAt":                 p.LastPlayedAt * 1000,
	}
}

func buildABSBookmark(bm db.Bookmark) map[string]any {
	return map[string]any{
		"libraryItemId": bm.BookID,
		"title":         bm.Title,
		"time":          bm.TotalPositionSec,
		"createdAt":     bm.CreatedAt * 1000,
	}
}

func nilIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func buildBookItemETag(b db.Book, compact bool) string {
	raw := fmt.Sprintf("%s|%d|%d|%d|%d|%s|%s|%s|%s|%s|%t",
		b.ID, b.UpdatedAt, b.EpisodeCount, b.TotalDuration, b.TotalSize,
		b.Title, b.Author, b.Narrator, b.Description, b.CoverArtID, compact,
	)
	sum := sha256.Sum256([]byte(raw))
	return `W/"book-` + hex.EncodeToString(sum[:8]) + `"`
}

func etagMatches(ifNoneMatchHeader, etag string) bool {
	if ifNoneMatchHeader == "" || etag == "" {
		return false
	}
	normalize := func(s string) string {
		trimmed := strings.TrimSpace(s)
		trimmed = strings.TrimPrefix(trimmed, "W/")
		return trimmed
	}
	target := normalize(etag)
	for _, part := range strings.Split(ifNoneMatchHeader, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" {
			return true
		}
		if normalize(candidate) == target {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
