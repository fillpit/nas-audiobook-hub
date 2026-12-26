package abs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/httpx"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/playback"
	"nas-audiobook-hub/internal/podcast"
)

const (
	DefaultLibraryID = "lib-audiobooks"
	PodcastLibraryID = "lib-podcasts"
)

type Server struct {
	Cfg      config.Config
	DB       *db.Store
	Auth     *auth.Authenticator
	Media    *media.Manager
	Podcast  *podcast.Manager
	Playback *playback.Manager
}

var writeJSON = httpx.WriteJSON

func (s *Server) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Auth == nil {
			http.Error(w, "Auth unavailable", http.StatusServiceUnavailable)
			return
		}
		mw := s.Auth.Middleware(func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		})
		mw(next).ServeHTTP(w, r)
	})
}

func (s *Server) playbackManager() *playback.Manager {
	return s.Playback
}

func NewServer(cfg config.Config, store *db.Store, mm *media.Manager) *Server {
	return NewServerWithPodcast(cfg, store, mm, nil)
}

func NewServerWithPodcast(cfg config.Config, store *db.Store, mm *media.Manager, pm *podcast.Manager) *Server {
	return &Server{
		Cfg:      cfg,
		DB:       store,
		Auth:     auth.NewAuthenticator(store, store.SigningKey()),
		Media:    mm,
		Podcast:  pm,
		Playback: playback.NewManager(store),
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
	if s.Auth == nil {
		http.Error(w, "Auth unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	user, tok, err := s.Auth.Authenticate(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, auth.ErrUserDisabled) {
			http.Error(w, "User is disabled", http.StatusForbidden)
			return
		}
		http.Error(w, "Invalid username or password", http.StatusUnauthorized)
		return
	}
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
	defaultLibID := ""
	if u.CanAccessAudiobooks() {
		defaultLibID = DefaultLibraryID
	} else if u.CanAccessPodcasts() {
		defaultLibID = PodcastLibraryID
	}
	return map[string]any{
		"user":                 s.buildABSUser(ctx, u, tok),
		"userDefaultLibraryId": defaultLibID,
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
	allowBooks := u.CanAccessAudiobooks()
	allowPodcasts := u.CanAccessPodcasts()

	mediaProgress := make([]absProgress, 0)
	if allowBooks {
		if bookProgs, err := s.DB.ListBookProgressByUser(ctx, u.Username); err == nil {
			for _, item := range bookProgs {
				b := db.Book{ID: item.BookID, TotalDuration: item.TotalDuration}
				mediaProgress = append(mediaProgress, buildABSProgress(b, item.Progress))
			}
		}
	}
	bookmarks := make([]absBookmark, 0)
	if allowBooks {
		if bms, err := s.DB.ListAllBookmarksByUser(ctx, u.Username); err == nil {
			for _, bm := range bms {
				bookmarks = append(bookmarks, buildABSBookmark(bm))
			}
		}
	}
	if allowPodcasts {
		if podProgs, err := s.DB.ListPodcastProgressByUser(ctx, u.Username); err == nil {
			for _, pp := range podProgs {
				mediaProgress = append(mediaProgress, buildABSPodcastProgress(pp))
			}
		}
	}

	libsAccessible := make([]string, 0, 2)
	if allowBooks {
		libsAccessible = append(libsAccessible, DefaultLibraryID)
	}
	if allowPodcasts {
		libsAccessible = append(libsAccessible, PodcastLibraryID)
	}

	userType := "user"
	if u.IsAdmin {
		userType = "admin"
	}
	return map[string]any{
		"id":                  u.ID,
		"username":            u.Username,
		"type":                userType,
		"token":               tok,
		"isActive":            !u.IsDisabled,
		"isLocked":            u.IsDisabled,
		"createdAt":           u.CreatedAt * 1000,
		"mediaProgress":       mediaProgress,
		"bookmarks":           bookmarks,
		"librariesAccessible": libsAccessible,
		"permissions": map[string]any{
			"download":              true,
			"update":                u.IsAdmin,
			"delete":                u.IsAdmin,
			"upload":                u.IsAdmin,
			"accessAllLibraries":    allowBooks && allowPodcasts,
			"accessAllTags":         true,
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
	u := auth.UserFromContext(r.Context())
	libs := make([]map[string]any, 0, 2)
	if u.CanAccessAudiobooks() {
		libs = append(libs, s.absLibraryObject())
	}
	if u.CanAccessPodcasts() {
		libs = append(libs, s.absPodcastLibraryObject())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"libraries": libs,
	})
}

func (s *Server) handleGetLibrary(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if id == PodcastLibraryID {
		if !u.CanAccessPodcasts() {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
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
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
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
	u := auth.UserFromContext(r.Context())
	if chi.URLParam(r, "id") == PodcastLibraryID {
		if !u.CanAccessPodcasts() {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		s.handlePodcastLibraryItems(w, r)
		return
	}
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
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

	results := make([]absBookLibraryItem, 0, len(books))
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
	u := auth.UserFromContext(r.Context())
	if chi.URLParam(r, "id") == PodcastLibraryID {
		if !u.CanAccessPodcasts() {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		s.handlePodcastLibraryPersonalized(w, r)
		return
	}
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	inProg, _ := s.DB.ListInProgressBooks(r.Context(), u.Username, 12)
	recent, _, _ := s.DB.ListBooks(r.Context(), db.BookFilter{Limit: 12, Sort: "recent", Username: u.Username, SkipCount: true})

	progEntities := make([]absBookLibraryItem, 0, len(inProg))
	for _, b := range inProg {
		progEntities = append(progEntities, s.buildABSLibraryItem(b, nil, false))
	}
	recentEntities := make([]absBookLibraryItem, 0, len(recent))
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
	u := auth.UserFromContext(r.Context())
	if chi.URLParam(r, "id") == PodcastLibraryID {
		if !u.CanAccessPodcasts() {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		s.handlePodcastLibrarySearch(w, r)
		return
	}
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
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
	u := auth.UserFromContext(r.Context())
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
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
	u := auth.UserFromContext(r.Context())
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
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
		if !u.CanAccessAudiobooks() {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		compact := r.URL.Query().Get("compact") == "1"
		pr, _ := s.DB.GetProgress(r.Context(), u.Username, id)
		etag := buildBookItemETag(*book, pr, compact)
		if httpx.CheckNotModified(w, r, etag) {
			return
		}
		if pr != nil {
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
	if !u.CanAccessPodcasts() {
		http.Error(w, "Forbidden", http.StatusForbidden)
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
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if book, err := s.DB.GetBookByID(r.Context(), id); err == nil && book != nil {
		if !u.CanAccessAudiobooks() {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		s.Media.ServeCover(w, r, media.CoverRequest{
			Kind:       media.CoverKindBook,
			EntityID:   book.ID,
			CoverArtID: book.CoverArtID,
			RelDir:     book.RelDir,
		})
		return
	}
	pod, err := s.DB.GetPodcastByID(r.Context(), id)
	if err != nil || pod == nil {
		http.NotFound(w, r)
		return
	}
	if !u.CanAccessPodcasts() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	s.Media.ServeCover(w, r, media.CoverRequest{
		Kind:       media.CoverKindPodcast,
		EntityID:   pod.ID,
		CoverArtID: pod.CoverArtID,
		RelDir:     pod.RelDir,
	})
}

func (s *Server) handleItemFile(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	itemID := chi.URLParam(r, "id")
	ino := chi.URLParam(r, "ino")
	if ep, err := s.DB.GetEpisodeByID(r.Context(), ino); err == nil && ep != nil && ep.BookID == itemID {
		if !u.CanAccessAudiobooks() {
			http.Error(w, "Forbidden", http.StatusForbidden)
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
		})
		return
	}
	if pep, pErr := s.DB.GetPodcastEpisodeByID(r.Context(), ino, ""); pErr == nil && pep != nil && pep.PodcastID == itemID {
		if !u.CanAccessPodcasts() {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		req := media.AudioRequest{}
		if pep.DownloadStatus == "downloaded" && pep.RelPath != "" {
			req.Local = media.AudioDescriptor{
				AbsPath:     filepath.Join(s.Cfg.EffectivePodcastDir(), filepath.FromSlash(pep.RelPath)),
				Duration:    pep.Duration,
				BitRate:     pep.BitRate,
				Suffix:      pep.Suffix,
				ContentType: pep.ContentType,
			}
		}
		if s.Podcast != nil && pep.AudioURL != "" {
			req.RemoteFallback = func(w http.ResponseWriter, r *http.Request) {
				s.Podcast.ProxyRemoteAudio(w, r, pep)
			}
		}
		s.Media.ServeAudio(w, r, req)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) handlePlayItem(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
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

	sess := s.playbackManager().OpenBookSession(u.Username, id, playReq.DeviceInfo.DeviceID)
	sessID := sess.ID

	audioTracks, chapters := buildBookTracksAndChapters(id, eps, true)

	writeJSON(w, http.StatusOK, absPlaySessionResponse{
		ID:            sessID,
		UserID:        u.ID,
		LibraryID:     DefaultLibraryID,
		LibraryItemID: id,
		MediaType:     "book",
		DisplayTitle:  book.Title,
		DisplayAuthor: book.Author,
		Duration:      float64(book.TotalDuration),
		CurrentTime:   currentTime,
		PlayMethod:    0,
		AudioTracks:   audioTracks,
		Chapters:      chapters,
		LibraryItem:   s.buildABSLibraryItem(*book, nil, false),
	})
}

func decodeSessionProgressInput(r *http.Request) playback.SessionProgressInput {
	if r.Body == nil {
		return playback.SessionProgressInput{}
	}
	var req struct {
		CurrentTime       *float64 `json:"currentTime"`
		Duration          *float64 `json:"duration"`
		TimeListening     *float64 `json:"timeListening"`
		ClientUpdatedAtMs *int64   `json:"clientUpdatedAtMs"`
		UpdatedAt         *int64   `json:"updatedAt"`
		DeviceID          string   `json:"deviceId"`
		Force             bool     `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return playback.SessionProgressInput{}
	}
	return playback.SessionProgressInput{
		CurrentTime:       req.CurrentTime,
		Duration:          req.Duration,
		TimeListenedSec:   req.TimeListening,
		ClientUpdatedAtMs: req.ClientUpdatedAtMs,
		UpdatedAt:         req.UpdatedAt,
		DeviceID:          req.DeviceID,
		Source:            "abs",
		Force:             req.Force,
	}
}

func (s *Server) handleSyncSession(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	sessID := chi.URLParam(r, "id")
	in := decodeSessionProgressInput(r)
	if err := s.playbackManager().SyncSession(r.Context(), u.Username, sessID, in); err != nil {
		if errors.Is(err, playback.ErrSessionNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleCloseSession(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	sessID := chi.URLParam(r, "id")
	in := decodeSessionProgressInput(r)
	_ = s.playbackManager().CloseSession(r.Context(), u.Username, sessID, in)
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleMeItemsInProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	items := make([]any, 0)
	if u.CanAccessAudiobooks() {
		books, _ := s.DB.ListInProgressBooks(r.Context(), u.Username, 25)
		for _, b := range books {
			items = append(items, s.buildABSLibraryItem(b, nil, false))
		}
	}
	if u.CanAccessPodcasts() {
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
				recent := s.buildABSPodcastEpisode(ep, 0)
				item.RecentEpisode = &recent
				items = append(items, item)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"libraryItems": items})
}

func (s *Server) handleGetProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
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
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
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
	res, err := s.playbackManager().RecordBookProgress(r.Context(), playback.BookProgressInput{
		Username:          u.Username,
		BookID:            id,
		TotalPositionSec:  req.CurrentTime,
		IsFinished:        req.IsFinished,
		UndoFinish:        req.UndoFinish,
		ClientUpdatedAtMs: playback.ResolveClientTimestampMs(req.ClientUpdatedAtMs, req.UpdatedAt),
		DeviceID:          strings.TrimSpace(req.DeviceID),
		Force:             req.Force,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, absProgressPatchResponse{
		absProgress: buildABSProgress(db.Book{ID: id, TotalDuration: res.BookTotalDuration}, res.Progress),
		Applied:     res.Applied,
		Stale:       res.Stale,
	})
}

func (s *Server) handleCreateBookmark(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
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
	if !u.CanAccessAudiobooks() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	id := chi.URLParam(r, "id")
	tSec, _ := strconv.ParseFloat(chi.URLParam(r, "time"), 64)
	if err := s.DB.DeleteBookmarkByTime(r.Context(), u.Username, id, tSec); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func buildBookItemETag(b db.Book, pr *db.PlaybackProgress, compact bool) string {
	var progStamp string
	if pr != nil {
		progStamp = fmt.Sprintf("%d|%d|%.3f|%t|%d", pr.UpdatedAtMs, pr.UpdatedAt, pr.TotalPositionSec, pr.IsFinished, pr.FinishCount)
	}
	raw := fmt.Sprintf("%s|%d|%d|%d|%d|%s|%s|%s|%s|%s|%t|%s",
		b.ID, b.UpdatedAt, b.EpisodeCount, b.TotalDuration, b.TotalSize,
		b.Title, b.Author, b.Narrator, b.Description, b.CoverArtID, compact, progStamp,
	)
	sum := sha256.Sum256([]byte(raw))
	return `W/"book-` + hex.EncodeToString(sum[:8]) + `"`
}
