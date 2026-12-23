package abs

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/playback"
)

func newTestABSServer(t *testing.T) (*Server, *db.Store, http.Handler) {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Config{
		DownloadDir:  filepath.Join(tmp, "dl"),
		DownloadDirs: []string{filepath.Join(tmp, "dl")},
		TransferMode: config.TransferModeMove,
		BookDir:      filepath.Join(tmp, "books"),
		PodcastDir:   filepath.Join(tmp, "podcasts"),
		DataDir:      filepath.Join(tmp, "data"),
		AdminUser:    "admin",
		AdminPass:    "admin123",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	key, err := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	store, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := NewServer(cfg, store, media.NewManager(cfg))
	r := chi.NewRouter()
	srv.MountRoutes(r)
	return srv, store, r
}

func loginABS(t *testing.T, h http.Handler, username, password string) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return rec.Code, ""
	}
	var payload struct {
		User struct {
			Token string `json:"token"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	return rec.Code, payload.User.Token
}

func TestABSAuthLoginAndAuthorize(t *testing.T) {
	_, _, h := newTestABSServer(t)

	if code, _ := loginABS(t, h, "admin", "badpass"); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad login, got %d", code)
	}
	code, tok := loginABS(t, h, "admin", "admin123")
	if code != http.StatusOK || tok == "" {
		t.Fatalf("expected login success, code=%d tok=%q", code, tok)
	}

	// Unauthenticated /api/me -> 401
	meNoAuth := httptest.NewRecorder()
	h.ServeHTTP(meNoAuth, httptest.NewRequest(http.MethodGet, "/api/me", nil))
	if meNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /api/me, got %d", meNoAuth.Code)
	}

	// /api/authorize returns user payload with same token
	authReq := httptest.NewRequest(http.MethodPost, "/api/authorize", nil)
	authReq.Header.Set("Authorization", "Bearer "+tok)
	authRec := httptest.NewRecorder()
	h.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/authorize, got %d", authRec.Code)
	}
}

func TestABSBookItemETagInvalidatedByProgress(t *testing.T) {
	srv, store, h := newTestABSServer(t)
	ctx := context.Background()
	_, tok := loginABS(t, h, "admin", "admin123")

	now := time.Now().Unix() - 20
	book := db.Book{
		ID: "bk-etag", Title: "ETag 书籍", Author: "作者", RelDir: "bk-etag",
		Status: "active", CreatedAt: now, UpdatedAt: now,
	}
	eps := []db.Episode{
		{ID: "ep-etag-1", Title: "第1章", FileName: "01.mp3", RelPath: "bk-etag/01.mp3", Duration: 300, Suffix: "mp3", ContentType: "audio/mpeg"},
		{ID: "ep-etag-2", Title: "第2章", FileName: "02.mp3", RelPath: "bk-etag/02.mp3", Duration: 300, Suffix: "mp3", ContentType: "audio/mpeg"},
	}
	if err := store.UpsertBookWithEpisodes(ctx, book, eps); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}

	// 1. Initial GET returns 200 + ETag
	r1 := httptest.NewRequest(http.MethodGet, "/api/items/bk-etag?compact=1", nil)
	r1.Header.Set("Authorization", "Bearer "+tok)
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, r1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec1.Code)
	}
	etag1 := rec1.Header().Get("ETag")
	if etag1 == "" {
		t.Fatal("expected non-empty ETag")
	}

	// 2. Unchanged item & progress -> 304 Not Modified
	r304 := httptest.NewRequest(http.MethodGet, "/api/items/bk-etag?compact=1", nil)
	r304.Header.Set("Authorization", "Bearer "+tok)
	r304.Header.Set("If-None-Match", etag1)
	rec304 := httptest.NewRecorder()
	h.ServeHTTP(rec304, r304)
	if rec304.Code != http.StatusNotModified || rec304.Body.Len() != 0 {
		t.Fatalf("expected 304 empty body, got %d len=%d", rec304.Code, rec304.Body.Len())
	}

	// 3. Advance playback progress -> old ETag MUST be invalidated and return fresh userMediaProgress
	pos := 180.0
	if _, err := srv.Playback.RecordBookProgress(ctx, playback.BookProgressInput{
		Username:         "admin",
		BookID:           book.ID,
		TotalPositionSec: &pos,
	}); err != nil {
		t.Fatalf("RecordBookProgress: %v", err)
	}
	r2 := httptest.NewRequest(http.MethodGet, "/api/items/bk-etag?compact=1", nil)
	r2.Header.Set("Authorization", "Bearer "+tok)
	r2.Header.Set("If-None-Match", etag1)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, r2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 after progress update (stale ETag regression), got %d", rec2.Code)
	}
	if etag2 := rec2.Header().Get("ETag"); etag2 == "" || etag2 == etag1 {
		t.Fatalf("expected new ETag after progress update, old=%q new=%q", etag1, etag2)
	}
	var item map[string]any
	if err := json.Unmarshal(rec2.Body.Bytes(), &item); err != nil {
		t.Fatalf("decode item: %v", err)
	}
	prog, ok := item["userMediaProgress"].(map[string]any)
	if !ok || prog["currentTime"] != 180.0 {
		t.Fatalf("expected userMediaProgress.currentTime=180, got %+v", item["userMediaProgress"])
	}
	if _, hasEpID := prog["episodeId"]; !hasEpID || prog["episodeId"] != nil {
		t.Fatalf("expected explicit null episodeId for book progress, got %+v", prog["episodeId"])
	}
}

func TestABSPlayAndItemTracksChaptersParity(t *testing.T) {
	_, store, h := newTestABSServer(t)
	ctx := context.Background()
	_, tok := loginABS(t, h, "admin", "admin123")

	book := db.Book{ID: "bk-par", Title: "Parity Book", Author: "Author", RelDir: "bk-par", Status: "active"}
	eps := []db.Episode{
		{ID: "ep-p1", Title: "Ch 1", FileName: "01.mp3", RelPath: "bk-par/01.mp3", Duration: 100, Suffix: "mp3", ContentType: "audio/mpeg"},
		{ID: "ep-p2", Title: "Ch 2", FileName: "02.mp3", RelPath: "bk-par/02.mp3", Duration: 200, Suffix: "mp3", ContentType: "audio/mpeg"},
	}
	if err := store.UpsertBookWithEpisodes(ctx, book, eps); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}

	// GET /api/items/{id}?compact=1 omits audioFiles and includes matching tracks & chapters
	reqItem := httptest.NewRequest(http.MethodGet, "/api/items/bk-par?compact=1", nil)
	reqItem.Header.Set("Authorization", "Bearer "+tok)
	recItem := httptest.NewRecorder()
	h.ServeHTTP(recItem, reqItem)
	if recItem.Code != http.StatusOK {
		t.Fatalf("compact GET status=%d", recItem.Code)
	}
	var itemObj map[string]any
	_ = json.Unmarshal(recItem.Body.Bytes(), &itemObj)
	mediaObj := itemObj["media"].(map[string]any)
	if _, hasAF := mediaObj["audioFiles"]; hasAF {
		t.Fatal("compact=1 must omit media.audioFiles")
	}
	itemTracks := mediaObj["tracks"].([]any)
	itemChapters := mediaObj["chapters"].([]any)

	// POST /api/items/{id}/play includes track metadata and identical chapter episodeIds
	reqPlay := httptest.NewRequest(http.MethodPost, "/api/items/bk-par/play", bytes.NewBufferString(`{"deviceInfo":{"deviceId":"ios-1"}}`))
	reqPlay.Header.Set("Authorization", "Bearer "+tok)
	recPlay := httptest.NewRecorder()
	h.ServeHTTP(recPlay, reqPlay)
	if recPlay.Code != http.StatusOK {
		t.Fatalf("play status=%d", recPlay.Code)
	}
	var playObj map[string]any
	_ = json.Unmarshal(recPlay.Body.Bytes(), &playObj)
	playTracks := playObj["audioTracks"].([]any)
	playChapters := playObj["chapters"].([]any)

	if len(itemTracks) != len(playTracks) || len(itemChapters) != len(playChapters) || len(playChapters) != 2 {
		t.Fatalf("tracks/chapters count mismatch: item=(%d,%d) play=(%d,%d)",
			len(itemTracks), len(itemChapters), len(playTracks), len(playChapters))
	}
	if playTracks[0].(map[string]any)["metadata"] == nil {
		t.Fatal("expected play audioTrack metadata present")
	}
	if itemChapters[1].(map[string]any)["episodeId"] != "ep-p2" || playChapters[1].(map[string]any)["episodeId"] != "ep-p2" {
		t.Fatalf("chapter episodeId mismatch: item=%v play=%v", itemChapters[1], playChapters[1])
	}
}

func TestABSMultiUserPolicyAndDisabledUser(t *testing.T) {
	_, store, h := newTestABSServer(t)
	ctx := context.Background()

	if err := store.UpsertBookWithEpisodes(ctx, db.Book{
		ID: "bk-abs-mu", Title: "ABS MU Book", RelDir: "bk-abs-mu", Status: "active",
	}, []db.Episode{
		{ID: "ep-abs-mu", Title: "Ch 1", FileName: "01.mp3", RelPath: "bk-abs-mu/01.mp3", Duration: 100, Suffix: "mp3", ContentType: "audio/mpeg"},
	}); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}
	pod := &db.Podcast{ID: "pod-abs-mu", FeedURL: "https://example.com/abs-mu.xml", Title: "ABS MU Pod"}
	if err := store.UpsertPodcast(ctx, pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}

	// Create books-only user
	booksOnlyPolicy := db.UserPolicy{AllowAudiobooks: true, AllowPodcasts: false}
	if _, err := store.CreateUser(ctx, db.CreateUserInput{
		Username: "reader",
		Password: "secret",
		IsAdmin:  false,
		Policy:   &booksOnlyPolicy,
	}); err != nil {
		t.Fatalf("CreateUser reader: %v", err)
	}

	code, tok := loginABS(t, h, "reader", "secret")
	if code != http.StatusOK || tok == "" {
		t.Fatalf("reader login failed: %d", code)
	}

	// GET /api/libraries returns only audiobook library
	reqLibs := httptest.NewRequest(http.MethodGet, "/api/libraries", nil)
	reqLibs.Header.Set("Authorization", "Bearer "+tok)
	recLibs := httptest.NewRecorder()
	h.ServeHTTP(recLibs, reqLibs)
	if recLibs.Code != http.StatusOK {
		t.Fatalf("libraries status=%d", recLibs.Code)
	}
	var libsResp struct {
		Libraries []struct {
			ID string `json:"id"`
		} `json:"libraries"`
	}
	_ = json.Unmarshal(recLibs.Body.Bytes(), &libsResp)
	if len(libsResp.Libraries) != 1 || libsResp.Libraries[0].ID != DefaultLibraryID {
		t.Fatalf("expected only audiobook library, got %+v", libsResp.Libraries)
	}

	// Accessing podcast library & item returns 403
	for _, path := range []string{
		"/api/libraries/" + PodcastLibraryID,
		"/api/libraries/" + PodcastLibraryID + "/items",
		"/api/items/pod-abs-mu",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s expected 403, got %d", path, rec.Code)
		}
	}

	// Disable reader -> login returns 403, existing token returns 401
	reader, _ := store.GetUserByUsername(ctx, "reader")
	dis := true
	if _, err := store.UpdateUser(ctx, reader.ID, db.UpdateUserPatch{IsDisabled: &dis}); err != nil {
		t.Fatalf("disable reader: %v", err)
	}
	if code, _ := loginABS(t, h, "reader", "secret"); code != http.StatusForbidden {
		t.Fatalf("disabled login expected 403, got %d", code)
	}
	reqMe := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqMe.Header.Set("Authorization", "Bearer "+tok)
	recMe := httptest.NewRecorder()
	h.ServeHTTP(recMe, reqMe)
	if recMe.Code != http.StatusUnauthorized {
		t.Fatalf("disabled /api/me expected 401, got %d", recMe.Code)
	}
}
