package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"nas-audiobook-hub/internal/ai"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/library"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/playback"
	"nas-audiobook-hub/internal/scraper"
)

func newTestAPIServer(t *testing.T) (*Server, *db.Store, http.Handler) {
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

	srv := &Server{
		Cfg:      cfg,
		DB:       store,
		Auth:     auth.NewAuthenticator(store, store.SigningKey()),
		Playback: playback.NewManager(store),
	}
	return srv, store, srv.Routes()
}

func loginAPI(t *testing.T, handler http.Handler, username, password string) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	req := httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return rec.Code, ""
	}
	var payload struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	return rec.Code, payload.Token
}

func TestAuthLoginMeAndChangePassword(t *testing.T) {
	_, _, h := newTestAPIServer(t)

	// Invalid JSON -> 400
	badReq := httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewBufferString("{bad"))
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed login JSON, got %d", badRec.Code)
	}

	// Wrong password -> 401
	if code, _ := loginAPI(t, h, "admin", "wrong"); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d", code)
	}

	// Valid login -> 200 + token
	code, tok := loginAPI(t, h, "admin", "admin123")
	if code != http.StatusOK || tok == "" {
		t.Fatalf("expected login success, code=%d tok=%q", code, tok)
	}

	// Unauthenticated /auth/me -> 401
	meNoAuth := httptest.NewRecorder()
	h.ServeHTTP(meNoAuth, httptest.NewRequest(http.MethodGet, "/auth/me", nil))
	if meNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /auth/me, got %d", meNoAuth.Code)
	}

	// Bearer & query token both succeed
	rBearer := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	rBearer.Header.Set("Authorization", "Bearer "+tok)
	recBearer := httptest.NewRecorder()
	h.ServeHTTP(recBearer, rBearer)
	if recBearer.Code != http.StatusOK {
		t.Fatalf("expected 200 via Bearer, got %d", recBearer.Code)
	}
	recQuery := httptest.NewRecorder()
	h.ServeHTTP(recQuery, httptest.NewRequest(http.MethodGet, "/auth/me?token="+tok, nil))
	if recQuery.Code != http.StatusOK {
		t.Fatalf("expected 200 via ?token=, got %d", recQuery.Code)
	}

	// ChangePassword: too short -> 400, wrong old -> 401, valid -> 200
	doChange := func(oldP, newP string) int {
		b, _ := json.Marshal(map[string]string{"oldPassword": oldP, "newPassword": newP})
		req := httptest.NewRequest(http.MethodPost, "/auth/password", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := doChange("admin123", "12"); got != http.StatusBadRequest {
		t.Fatalf("expected 400 for short password, got %d", got)
	}
	if got := doChange("wrongold", "newpass9"); got != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong old password, got %d", got)
	}
	if got := doChange("admin123", "newpass9"); got != http.StatusOK {
		t.Fatalf("expected 200 for valid password change, got %d", got)
	}
	if code, _ := loginAPI(t, h, "admin", "newpass9"); code != http.StatusOK {
		t.Fatalf("expected login with new password, got %d", code)
	}
}

func TestUnwiredOptionalSubsystemsReturn503(t *testing.T) {
	_, _, h := newTestAPIServer(t)
	_, tok := loginAPI(t, h, "admin", "admin123")

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/podcasts/search?q=test"},
		{http.MethodPost, "/podcasts"},
		{http.MethodPost, "/ai/settings/test"},
		{http.MethodGet, "/books/b1/cover"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(`{}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s: expected 503 when unwired, got %d body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

func TestPodcastEpisodesETagInvalidatedByProgress(t *testing.T) {
	srv, store, h := newTestAPIServer(t)
	ctx := context.Background()
	_, tok := loginAPI(t, h, "admin", "admin123")

	pod := &db.Podcast{ID: "pod-etag", FeedURL: "https://example.com/e.xml", Title: "ETag Pod"}
	if err := store.UpsertPodcast(ctx, pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	if _, err := store.UpsertPodcastEpisodes(ctx, pod.ID, []db.PodcastEpisode{
		{ID: "pep-etag-1", GUID: "g1", Title: "Ep 1", AudioURL: "https://example.com/1.mp3", PublishedAt: time.Now().Unix(), Duration: 300},
	}); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	// First request returns 200 + ETag
	r1 := httptest.NewRequest(http.MethodGet, "/podcasts/pod-etag/episodes", nil)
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

	// Same ETag -> 304 empty body
	r304 := httptest.NewRequest(http.MethodGet, "/podcasts/pod-etag/episodes", nil)
	r304.Header.Set("Authorization", "Bearer "+tok)
	r304.Header.Set("If-None-Match", etag1)
	rec304 := httptest.NewRecorder()
	h.ServeHTTP(rec304, r304)
	if rec304.Code != http.StatusNotModified || rec304.Body.Len() != 0 {
		t.Fatalf("expected 304 empty body, got %d len=%d", rec304.Code, rec304.Body.Len())
	}

	// Updating podcast progress invalidates the ETag
	if _, err := srv.Playback.RecordPodcastProgress(ctx, playback.PodcastProgressInput{
		Username:    "admin",
		EpisodeID:   "pep-etag-1",
		PositionSec: 120,
		DurationSec: 300,
	}); err != nil {
		t.Fatalf("RecordPodcastProgress: %v", err)
	}
	r2 := httptest.NewRequest(http.MethodGet, "/podcasts/pod-etag/episodes", nil)
	r2.Header.Set("Authorization", "Bearer "+tok)
	r2.Header.Set("If-None-Match", etag1)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, r2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 after progress update, got %d", rec2.Code)
	}
	if etag2 := rec2.Header().Get("ETag"); etag2 == "" || etag2 == etag1 {
		t.Fatalf("expected new ETag after progress update, old=%q new=%q", etag1, etag2)
	}
}

func TestMultiUserCRUDPermissionsAndIsolation(t *testing.T) {
	_, store, h := newTestAPIServer(t)
	ctx := context.Background()

	// Seed a book and a podcast for permission checks and progress isolation.
	if err := store.UpsertBookWithEpisodes(ctx, db.Book{
		ID:     "bk-mu-1",
		Title:  "多用户测试书",
		Author: "作者A",
		RelDir: "bk-mu-1",
		Status: "active",
	}, []db.Episode{
		{ID: "ep-mu-1", Title: "第1集", FileName: "01.mp3", RelPath: "bk-mu-1/01.mp3", Duration: 600, Suffix: "mp3", ContentType: "audio/mpeg"},
	}); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}
	pod := &db.Podcast{ID: "pod-mu-1", FeedURL: "https://example.com/mu.xml", Title: "MU Pod"}
	if err := store.UpsertPodcast(ctx, pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	if _, err := store.UpsertPodcastEpisodes(ctx, pod.ID, []db.PodcastEpisode{
		{ID: "pep-mu-1", GUID: "mu-g1", Title: "MU Ep 1", AudioURL: "https://example.com/mu1.mp3", PublishedAt: time.Now().Unix(), Duration: 300},
	}); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	_, adminTok := loginAPI(t, h, "admin", "admin123")

	doReq := func(method, path, tok string, body any) *httptest.ResponseRecorder {
		var reader *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			reader = bytes.NewReader(b)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Admin creates a restricted regular user (audiobooks only, hidden from login picker)
	createRec := doReq(http.MethodPost, "/users", adminTok, map[string]any{
		"username":    "alice",
		"displayName": "Alice",
		"password":    "pass1234",
		"isAdmin":     false,
		"policy": map[string]any{
			"allowAudiobooks":    true,
			"allowPodcasts":      false,
			"allowManagePodcast": false,
			"allowAI":            false,
			"hideFromLogin":      true,
		},
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create alice expected 201, got %d body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp struct {
		User db.User `json:"user"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	aliceID := createResp.User.ID

	// Public login users list hides alice and includes admin
	pubRec := doReq(http.MethodGet, "/auth/public-users", "", nil)
	if pubRec.Code != http.StatusOK {
		t.Fatalf("public-users expected 200, got %d", pubRec.Code)
	}
	var pubResp struct {
		Enabled bool            `json:"enabled"`
		Users   []db.PublicUser `json:"users"`
	}
	_ = json.Unmarshal(pubRec.Body.Bytes(), &pubResp)
	if !pubResp.Enabled || len(pubResp.Users) != 1 || pubResp.Users[0].Username != "admin" {
		t.Fatalf("unexpected public users: %+v", pubResp)
	}

	// Disable publicLoginUsersEnabled -> enabled: false, users: []
	rt, _ := store.GetRuntimeSettings(ctx)
	rt.PublicLoginUsersEnabled = false
	_ = store.SaveRuntimeSettings(ctx, rt)
	pubOff := doReq(http.MethodGet, "/auth/public-users", "", nil)
	var pubOffResp struct {
		Enabled bool            `json:"enabled"`
		Users   []db.PublicUser `json:"users"`
	}
	_ = json.Unmarshal(pubOff.Body.Bytes(), &pubOffResp)
	if pubOffResp.Enabled || len(pubOffResp.Users) != 0 {
		t.Fatalf("expected disabled public login users, got %+v", pubOffResp)
	}

	// Login as alice
	code, aliceTok := loginAPI(t, h, "alice", "pass1234")
	if code != http.StatusOK || aliceTok == "" {
		t.Fatalf("alice login failed: code=%d", code)
	}

	// Alice can access audiobooks but NOT podcasts or admin endpoints
	if rec := doReq(http.MethodGet, "/books", aliceTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("alice /books expected 200, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/stats", aliceTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("alice /stats expected 200, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/podcasts", aliceTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("alice /podcasts expected 403, got %d", rec.Code)
	}
	for _, tc := range []struct{ m, p string }{
		{http.MethodGet, "/settings"},
		{http.MethodGet, "/fs/dirs"},
		{http.MethodGet, "/trash"},
		{http.MethodGet, "/users"},
		{http.MethodPost, "/books/trash"},
		{http.MethodPut, "/books/bk-mu-1/metadata"},
	} {
		if rec := doReq(tc.m, tc.p, aliceTok, map[string]any{}); rec.Code != http.StatusForbidden {
			t.Fatalf("alice %s %s expected 403, got %d", tc.m, tc.p, rec.Code)
		}
	}

	// Progress isolation between admin and alice on same book
	if rec := doReq(http.MethodPut, "/books/bk-mu-1/progress", adminTok, map[string]any{
		"episodeId": "ep-mu-1", "episodePositionSec": 100, "force": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("admin progress save failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPut, "/books/bk-mu-1/progress", aliceTok, map[string]any{
		"episodeId": "ep-mu-1", "episodePositionSec": 250, "force": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("alice progress save failed: %d %s", rec.Code, rec.Body.String())
	}
	adminProg, _ := store.GetProgress(ctx, "admin", "bk-mu-1")
	aliceProg, _ := store.GetProgress(ctx, "alice", "bk-mu-1")
	if adminProg == nil || aliceProg == nil || adminProg.TotalPositionSec != 100 || aliceProg.TotalPositionSec != 250 {
		t.Fatalf("expected isolated progress admin=100 alice=250, got admin=%+v alice=%+v", adminProg, aliceProg)
	}

	// Switch alice to podcasts-only read (no audiobooks, no manage, no AI)
	if rec := doReq(http.MethodPut, "/users/"+aliceID, adminTok, map[string]any{
		"policy": map[string]any{
			"allowAudiobooks":    false,
			"allowPodcasts":      true,
			"allowManagePodcast": false,
			"allowAI":            false,
			"hideFromLogin":      false,
		},
	}); rec.Code != http.StatusOK {
		t.Fatalf("update alice policy failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodGet, "/books", aliceTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("podcasts-only alice /books expected 403, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/stats", aliceTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("podcasts-only alice /stats expected 403, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/podcasts", aliceTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("podcasts-only alice /podcasts expected 200, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/podcasts", aliceTok, map[string]any{}); rec.Code != http.StatusForbidden {
		t.Fatalf("alice without managePodcast POST /podcasts expected 403, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/podcast-episodes/pep-mu-1/ai/transcribe", aliceTok, map[string]any{}); rec.Code != http.StatusForbidden {
		t.Fatalf("alice without allowAI POST transcribe expected 403, got %d", rec.Code)
	}
	// Reading existing AI endpoint requires only podcast access (AI manager nil -> 503 proves authz passed!)
	if rec := doReq(http.MethodGet, "/podcast-episodes/pep-mu-1/ai", aliceTok, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("alice GET episode ai expected 503 (passed authz), got %d", rec.Code)
	}

	// Self password change returns new token; old token is revoked
	chRec := doReq(http.MethodPost, "/auth/password", aliceTok, map[string]string{
		"oldPassword": "pass1234",
		"newPassword": "newpass5678",
	})
	if chRec.Code != http.StatusOK {
		t.Fatalf("alice change password expected 200, got %d body=%s", chRec.Code, chRec.Body.String())
	}
	var chResp struct {
		OK    bool   `json:"ok"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal(chRec.Body.Bytes(), &chResp)
	if !chResp.OK || chResp.Token == "" {
		t.Fatalf("expected new token on password change: %+v", chResp)
	}
	if rec := doReq(http.MethodGet, "/auth/me", aliceTok, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old token should be 401 after password change, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/auth/me", chResp.Token, nil); rec.Code != http.StatusOK {
		t.Fatalf("new token should be 200 after password change, got %d", rec.Code)
	}
	aliceTok = chResp.Token

	// Revoke tokens -> old token immediately returns 401
	if rec := doReq(http.MethodPost, "/users/"+aliceID+"/revoke-tokens", adminTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("revoke alice tokens expected 200, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/auth/me", aliceTok, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token expected 401, got %d", rec.Code)
	}

	// Admin cannot delete/disable self
	adminUser, _ := store.GetUserByUsername(ctx, "admin")
	if rec := doReq(http.MethodDelete, "/users/"+adminUser.ID, adminTok, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("admin self-delete expected 400, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPut, "/users/"+adminUser.ID, adminTok, map[string]any{"isDisabled": true}); rec.Code != http.StatusBadRequest {
		t.Fatalf("admin self-disable expected 400, got %d", rec.Code)
	}

	// Delete alice -> 200
	if rec := doReq(http.MethodDelete, "/users/"+aliceID, adminTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete alice expected 200, got %d", rec.Code)
	}
}

func TestAdminTranscodeCacheEndpoints(t *testing.T) {
	srv, store, h := newTestAPIServer(t)
	srv.Media = media.NewManager(srv.Cfg)
	ctx := context.Background()

	// Seed cache directory with two completed files and one .tmp. file
	cacheDir := srv.Cfg.TranscodeCacheDir()
	if err := os.WriteFile(filepath.Join(cacheDir, "a.m4a"), bytes.Repeat([]byte("a"), 128), 0o644); err != nil {
		t.Fatalf("write a.m4a: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "b.mp3"), bytes.Repeat([]byte("b"), 256), 0o644); err != nil {
		t.Fatalf("write b.mp3: %v", err)
	}
	tmpFile := filepath.Join(cacheDir, "c.m4a.tmp.123")
	if err := os.WriteFile(tmpFile, bytes.Repeat([]byte("t"), 64), 0o644); err != nil {
		t.Fatalf("write tmp: %v", err)
	}

	// Unauthenticated -> 401
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, httptest.NewRequest(http.MethodGet, "/cache/transcode", nil))
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", unauthRec.Code)
	}

	// Non-admin user -> 403
	_, err := store.CreateUser(ctx, db.CreateUserInput{
		Username: "listener",
		Password: "password123",
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	code, userTok := loginAPI(t, h, "listener", "password123")
	if code != http.StatusOK || userTok == "" {
		t.Fatalf("listener login failed: %d", code)
	}
	reqUser := httptest.NewRequest(http.MethodGet, "/cache/transcode", nil)
	reqUser.Header.Set("Authorization", "Bearer "+userTok)
	recUser := httptest.NewRecorder()
	h.ServeHTTP(recUser, reqUser)
	if recUser.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin GET /cache/transcode, got %d", recUser.Code)
	}

	// Admin login
	_, adminTok := loginAPI(t, h, "admin", "admin123")
	doAdmin := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+adminTok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// GET /settings includes transcodeCache
	settingsRec := doAdmin(http.MethodGet, "/settings")
	if settingsRec.Code != http.StatusOK {
		t.Fatalf("GET /settings expected 200, got %d", settingsRec.Code)
	}
	var settingsPayload struct {
		TranscodeCache *media.TranscodeCacheStats `json:"transcodeCache"`
	}
	if err := json.Unmarshal(settingsRec.Body.Bytes(), &settingsPayload); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if settingsPayload.TranscodeCache == nil || settingsPayload.TranscodeCache.FileCount != 2 || settingsPayload.TranscodeCache.TotalBytes != 384 {
		t.Fatalf("unexpected transcodeCache in /settings: %+v", settingsPayload.TranscodeCache)
	}

	// GET /cache/transcode
	statsRec := doAdmin(http.MethodGet, "/cache/transcode")
	if statsRec.Code != http.StatusOK {
		t.Fatalf("GET /cache/transcode expected 200, got %d", statsRec.Code)
	}
	var stats media.TranscodeCacheStats
	if err := json.Unmarshal(statsRec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.FileCount != 2 || stats.TotalBytes != 384 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// DELETE /cache/transcode
	delRec := doAdmin(http.MethodDelete, "/cache/transcode")
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /cache/transcode expected 200, got %d", delRec.Code)
	}
	var delPayload struct {
		Removed    int                       `json:"removed"`
		FreedBytes int64                     `json:"freedBytes"`
		Stats      media.TranscodeCacheStats `json:"stats"`
	}
	if err := json.Unmarshal(delRec.Body.Bytes(), &delPayload); err != nil {
		t.Fatalf("decode clear payload: %v", err)
	}
	if delPayload.Removed != 2 || delPayload.FreedBytes != 384 || delPayload.Stats.FileCount != 0 || delPayload.Stats.TotalBytes != 0 {
		t.Fatalf("unexpected clear payload: %+v", delPayload)
	}
	if _, err := os.Stat(tmpFile); err != nil {
		t.Fatalf("expected .tmp. file to remain untouched, err=%v", err)
	}
}

func TestGlobalSearchPermissionsAndResults(t *testing.T) {
	_, store, h := newTestAPIServer(t)
	ctx := context.Background()

	// Seed one audiobook, one podcast, and one podcast episode sharing keyword "星河"
	if err := store.UpsertBookWithEpisodes(ctx, db.Book{
		ID:            "bk-srch-1",
		Title:         "星河漫游指南",
		Author:        "星河作家",
		Narrator:      "星河演播",
		RelDir:        "bk-srch-1",
		EpisodeCount:  1,
		TotalDuration: 300,
		Status:        "active",
	}, []db.Episode{
		{ID: "ep-srch-1", Title: "第 1 集", FileName: "01.mp3", RelPath: "bk-srch-1/01.mp3", Duration: 300, Suffix: "mp3", ContentType: "audio/mpeg"},
	}); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}

	if err := store.UpsertPodcast(ctx, &db.Podcast{
		ID:      "pod-srch-1",
		FeedURL: "https://example.com/xinghe.xml",
		Title:   "星河观察室",
		Author:  "主播甲",
	}); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	if _, err := store.UpsertPodcastEpisodes(ctx, "pod-srch-1", []db.PodcastEpisode{
		{
			ID:          "pe-srch-1",
			PodcastID:   "pod-srch-1",
			GUID:        "g-srch-1",
			Title:       "穿越星河第1期",
			AudioURL:    "https://example.com/xh1.mp3",
			PublishedAt: 100,
		},
	}); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	// Create books-only and podcasts-only users
	booksOnlyPolicy := db.UserPolicy{AllowAudiobooks: true, AllowPodcasts: false}
	if _, err := store.CreateUser(ctx, db.CreateUserInput{Username: "booker", Password: "password123", Policy: &booksOnlyPolicy}); err != nil {
		t.Fatalf("CreateUser booker: %v", err)
	}
	podsOnlyPolicy := db.UserPolicy{AllowAudiobooks: false, AllowPodcasts: true}
	if _, err := store.CreateUser(ctx, db.CreateUserInput{Username: "podder", Password: "password123", Policy: &podsOnlyPolicy}); err != nil {
		t.Fatalf("CreateUser podder: %v", err)
	}

	_, adminTok := loginAPI(t, h, "admin", "admin123")
	_, bookerTok := loginAPI(t, h, "booker", "password123")
	_, podderTok := loginAPI(t, h, "podder", "password123")

	doSearch := func(tok, path string) globalSearchResponse {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d body=%s", path, rec.Code, rec.Body.String())
		}
		var out globalSearchResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode search response: %v", err)
		}
		return out
	}

	// Blank query returns empty slices
	empty := doSearch(adminTok, "/search?q=")
	if empty.Books == nil || empty.Podcasts == nil || empty.PodcastEpisodes == nil || empty.Authors == nil || empty.Narrators == nil {
		t.Fatalf("expected non-nil empty slices: %+v", empty)
	}
	if empty.BooksTotal != 0 || empty.PodcastsTotal != 0 || empty.PodcastEpisodesTotal != 0 {
		t.Fatalf("expected zero totals for blank query: %+v", empty)
	}

	// Admin sees everything
	all := doSearch(adminTok, "/search?q=%E6%98%9F%E6%B2%B3")
	if all.BooksTotal != 1 || all.PodcastsTotal != 1 || all.PodcastEpisodesTotal != 1 || len(all.Authors) != 1 || len(all.Narrators) != 1 {
		t.Fatalf("admin search unexpected: %+v", all)
	}

	// Books-only user sees only books/authors/narrators
	bk := doSearch(bookerTok, "/search?q=%E6%98%9F%E6%B2%B3")
	if bk.BooksTotal != 1 || len(bk.Authors) != 1 || len(bk.Narrators) != 1 || bk.PodcastsTotal != 0 || bk.PodcastEpisodesTotal != 0 {
		t.Fatalf("books-only search unexpected: %+v", bk)
	}

	// Podcasts-only user sees only podcasts/episodes
	pd := doSearch(podderTok, "/search?q=%E6%98%9F%E6%B2%B3")
	if pd.BooksTotal != 0 || len(pd.Authors) != 0 || len(pd.Narrators) != 0 || pd.PodcastsTotal != 1 || pd.PodcastEpisodesTotal != 1 {
		t.Fatalf("podcasts-only search unexpected: %+v", pd)
	}
}

func TestListeningStatsAndPodcastQueueAPIs(t *testing.T) {
	_, store, h := newTestAPIServer(t)
	ctx := context.Background()

	if err := store.UpsertBookWithEpisodes(ctx, db.Book{
		ID: "bk-lq-1", Title: "统计测试书", Author: "作者1", Narrator: "演播1",
		RelDir: "bk-lq-1", EpisodeCount: 1, TotalDuration: 600, Status: "active",
	}, []db.Episode{
		{ID: "ep-lq-1", Title: "第1集", FileName: "01.mp3", RelPath: "bk-lq-1/01.mp3", Duration: 600, Suffix: "mp3", ContentType: "audio/mpeg"},
	}); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}
	if err := store.UpsertPodcast(ctx, &db.Podcast{
		ID: "pod-lq-1", FeedURL: "https://example.com/lq.xml", Title: "待播播客", Author: "主播1",
	}); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	if _, err := store.UpsertPodcastEpisodes(ctx, "pod-lq-1", []db.PodcastEpisode{
		{ID: "pe-lq-1", PodcastID: "pod-lq-1", GUID: "glq1", Title: "EP1", AudioURL: "https://example.com/lq1.mp3", PublishedAt: 100},
		{ID: "pe-lq-2", PodcastID: "pod-lq-1", GUID: "glq2", Title: "EP2", AudioURL: "https://example.com/lq2.mp3", PublishedAt: 200},
	}); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	_ = store.RecordListeningDelta(ctx, db.ListeningDeltaInput{
		Username: "admin", MediaType: "book", BookID: "bk-lq-1", EpisodeID: "ep-lq-1", ListenedSec: 180, Source: "web",
	})
	_ = store.RecordListeningDelta(ctx, db.ListeningDeltaInput{
		Username: "admin", MediaType: "podcast", PodcastID: "pod-lq-1", EpisodeID: "pe-lq-1", ListenedSec: 120, Source: "abs",
	})

	booksOnlyPol := db.UserPolicy{AllowAudiobooks: true, AllowPodcasts: false}
	if _, err := store.CreateUser(ctx, db.CreateUserInput{Username: "nobod", Password: "password123", Policy: &booksOnlyPol}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	_, adminTok := loginAPI(t, h, "admin", "admin123")
	_, noPodTok := loginAPI(t, h, "nobod", "password123")

	doReq := func(tok, method, path string, body any) *httptest.ResponseRecorder {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, rdr)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Listening stats & history
	statsRec := doReq(adminTok, http.MethodGet, "/listening/stats?range=30d&tzOffsetMin=480", nil)
	if statsRec.Code != http.StatusOK {
		t.Fatalf("GET /listening/stats failed: %d %s", statsRec.Code, statsRec.Body.String())
	}
	var ov db.ListeningStatsOverview
	if err := json.Unmarshal(statsRec.Body.Bytes(), &ov); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if ov.Summary.TotalSec != 300 || ov.Summary.BookSec != 180 || ov.Summary.PodcastSec != 120 {
		t.Fatalf("unexpected stats overview: %+v", ov.Summary)
	}

	histRec := doReq(adminTok, http.MethodGet, "/listening/history?mediaType=all&offset=0&limit=1", nil)
	if histRec.Code != http.StatusOK {
		t.Fatalf("GET /listening/history failed: %d", histRec.Code)
	}
	var hp struct {
		Items []db.ListeningHistoryItem `json:"items"`
		Total int                       `json:"total"`
	}
	_ = json.Unmarshal(histRec.Body.Bytes(), &hp)
	if hp.Total != 2 || len(hp.Items) != 1 {
		t.Fatalf("unexpected history page: %+v", hp)
	}

	// Podcast queue forbidden when allowPodcasts=false
	if rec := doReq(noPodTok, http.MethodGet, "/podcast-queue", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for no-podcast user on /podcast-queue, got %d", rec.Code)
	}

	// Missing episode returns 404
	if rec := doReq(adminTok, http.MethodPost, "/podcast-queue/items", map[string]string{"episodeId": "nope"}); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing episode, got %d", rec.Code)
	}

	// Enqueue, reorder, remove, clear
	if rec := doReq(adminTok, http.MethodPost, "/podcast-queue/items", map[string]string{"episodeId": "pe-lq-1", "position": "last"}); rec.Code != http.StatusOK {
		t.Fatalf("enqueue 1 failed: %d", rec.Code)
	}
	rec2 := doReq(adminTok, http.MethodPost, "/podcast-queue/items", map[string]string{"episodeId": "pe-lq-2", "position": "next"})
	if rec2.Code != http.StatusOK {
		t.Fatalf("enqueue 2 failed: %d", rec2.Code)
	}
	var qResp db.PodcastQueue
	_ = json.Unmarshal(rec2.Body.Bytes(), &qResp)
	if len(qResp.Items) != 2 || qResp.Items[0].ID != "pe-lq-2" {
		t.Fatalf("unexpected queue order: %+v", qResp)
	}
	if rec := doReq(adminTok, http.MethodPut, "/podcast-queue", map[string]any{"episodeIds": []string{"pe-lq-1", "pe-lq-2"}}); rec.Code != http.StatusOK {
		t.Fatalf("PUT /podcast-queue failed: %d", rec.Code)
	}
	delRec := doReq(adminTok, http.MethodDelete, "/podcast-queue/items/pe-lq-1", nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE item failed: %d", delRec.Code)
	}
	_ = json.Unmarshal(delRec.Body.Bytes(), &qResp)
	if len(qResp.Items) != 1 || qResp.Items[0].ID != "pe-lq-2" {
		t.Fatalf("unexpected queue after remove: %+v", qResp)
	}
	clrRec := doReq(adminTok, http.MethodDelete, "/podcast-queue", nil)
	if clrRec.Code != http.StatusOK {
		t.Fatalf("DELETE queue failed: %d", clrRec.Code)
	}
	_ = json.Unmarshal(clrRec.Body.Bytes(), &qResp)
	if len(qResp.Items) != 0 {
		t.Fatalf("expected empty queue after clear: %+v", qResp)
	}
}

func TestBookMetadataAndPlaybackPrefsHandlers(t *testing.T) {
	srv, store, h := newTestAPIServer(t)
	srv.Media = media.NewManager(srv.Cfg)
	srv.Lib = &library.Manager{Cfg: srv.Cfg, Store: store, Media: srv.Media}
	ctx := context.Background()

	_, adminTok := loginAPI(t, h, "admin", "admin123")
	relDir := "演播甲/测试书"
	bookDir := filepath.Join(srv.Cfg.BookDir, filepath.FromSlash(relDir))
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(bookDir, "01.mp3"), []byte("a"), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	if err := store.UpsertBookWithEpisodes(ctx, db.Book{
		ID: "bk-api-meta", Title: "测试书", Author: "作者甲", Narrator: "演播甲",
		RelDir: relDir, Status: "active", EpisodeCount: 1, TotalDuration: 120,
	}, []db.Episode{
		{ID: "ep-api-meta", BookID: "bk-api-meta", IndexNum: 1, Title: "01", FileName: "01.mp3", RelPath: relDir + "/01.mp3", Duration: 120},
	}); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. 404 for missing book
	if rec := doReq(http.MethodPut, "/books/missing/metadata", map[string]any{"title": "X"}); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing metadata book, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPut, "/books/missing/playback-prefs", map[string]any{"skipIntroSec": 10}); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing playback-prefs book, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. 200 update metadata + verify metadata.json
	rec := doReq(http.MethodPut, "/books/bk-api-meta/metadata", map[string]any{
		"title":        "新标题",
		"author":       "新作者",
		"narrator":     "演播甲",
		"skipIntroSec": 12,
		"skipOutroSec": 18,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT metadata expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	meta, err := library.ReadBookMetadata(bookDir)
	if err != nil || meta.Title != "新标题" || meta.StoryHub == nil || meta.StoryHub.SkipIntroSec != 12 {
		t.Fatalf("expected synced metadata.json, got meta=%+v err=%v", meta, err)
	}

	// 3. 200 update playback-prefs
	if rec := doReq(http.MethodPut, "/books/bk-api-meta/playback-prefs", map[string]any{
		"skipIntroSec": -3,
		"skipOutroSec": 25,
	}); rec.Code != http.StatusOK {
		t.Fatalf("PUT playback-prefs expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	meta2, err := library.ReadBookMetadata(bookDir)
	if err != nil || meta2.StoryHub == nil || meta2.StoryHub.SkipIntroSec != 0 || meta2.StoryHub.SkipOutroSec != 25 {
		t.Fatalf("expected synced prefs in metadata.json, got meta=%+v err=%v", meta2, err)
	}

	// 4. 400 when renameDir fails due to missing folder on disk
	if err := os.RemoveAll(bookDir); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	if rec := doReq(http.MethodPut, "/books/bk-api-meta/metadata", map[string]any{
		"title":     "缺失目录",
		"author":    "新作者",
		"narrator":  "演播乙",
		"renameDir": true,
	}); rec.Code != http.StatusInternalServerError && rec.Code != http.StatusBadRequest {
		t.Fatalf("expected error status when book dir missing, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestSettingsAndAISettingsHandlers(t *testing.T) {
	srv, store, h := newTestAPIServer(t)
	sc := scraper.NewCoordinator()
	store.OnRuntimeSettingsChange(func(st config.RuntimeSettings) {
		sc.SetEnabledSources(st.ScraperSources)
	})
	srv.Scraper = sc
	aiMgr := ai.NewManager(srv.Cfg, store, context.Background(), ai.WithWorkers(0))
	t.Cleanup(aiMgr.Close)
	srv.AI = aiMgr

	_, adminTok := loginAPI(t, h, "admin", "admin123")
	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. PUT /settings rejects invalid proxy URL
	if rec := doReq(http.MethodPut, "/settings", map[string]any{
		"podcastProxyUrl": "ftp://invalid:21",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid proxy URL, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. Partial PUT /settings preserves omitted fields and propagates scraper sources via store hook
	rec := doReq(http.MethodPut, "/settings", map[string]any{
		"scraperSources": []string{"douban", "ximalaya"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /settings expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	var rtResp struct {
		Settings config.RuntimeSettings `json:"settings"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rtResp)
	if !rtResp.Settings.AutoScrapeEnabled {
		t.Fatalf("expected omitted autoScrapeEnabled preserved as true, got %+v", rtResp.Settings)
	}
	if len(rtResp.Settings.ScraperSources) != 2 || rtResp.Settings.ScraperSources[0] != "ximalaya" {
		t.Fatalf("unexpected normalized scraperSources: %+v", rtResp.Settings.ScraperSources)
	}
	gotSources := sc.EnabledSources()
	if len(gotSources) != 2 || gotSources[0] != "ximalaya" || gotSources[1] != "douban" {
		t.Fatalf("expected scraper coordinator updated via hook, got %v", gotSources)
	}

	// 3. PUT /ai/settings validates URL, masks saved keys, clears key, and falls back defaults
	if rec := doReq(http.MethodPut, "/ai/settings", map[string]any{
		"asrBaseUrl": "ftp://bad",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid ASR base URL, got %d %s", rec.Code, rec.Body.String())
	}

	saveAI := doReq(http.MethodPut, "/ai/settings", map[string]any{
		"asrProvider": "openai",
		"asrApiKey":   "sk-test1234567890",
		"asrModel":    "",
		"llmBaseUrl":  "",
	})
	if saveAI.Code != http.StatusOK {
		t.Fatalf("PUT /ai/settings expected 200, got %d %s", saveAI.Code, saveAI.Body.String())
	}
	var aiResp struct {
		Settings config.AISettingsView `json:"settings"`
	}
	_ = json.Unmarshal(saveAI.Body.Bytes(), &aiResp)
	if !aiResp.Settings.HasASRAPIKey || aiResp.Settings.ASRAPIKeyMask != "sk-t…7890" {
		t.Fatalf("unexpected masked ASR key: %+v", aiResp.Settings)
	}
	if aiResp.Settings.ASRModel != config.DefaultOpenAIASRModel || aiResp.Settings.LLMBaseURL != config.DefaultOpenAIBaseURL {
		t.Fatalf("expected provider defaults on blank fields: %+v", aiResp.Settings)
	}

	clearAI := doReq(http.MethodPut, "/ai/settings", map[string]any{
		"clearAsrApiKey": true,
	})
	if clearAI.Code != http.StatusOK {
		t.Fatalf("PUT /ai/settings clear key expected 200, got %d", clearAI.Code)
	}
	_ = json.Unmarshal(clearAI.Body.Bytes(), &aiResp)
	if aiResp.Settings.HasASRAPIKey {
		t.Fatalf("expected ASR key cleared: %+v", aiResp.Settings)
	}

	// 4. POST /ai/settings/test shares ApplyAISettingsPatch validation
	testAI := doReq(http.MethodPost, "/ai/settings/test", map[string]any{
		"target":     "llm",
		"llmBaseUrl": "ftp://invalid",
	})
	if testAI.Code != http.StatusOK {
		t.Fatalf("POST /ai/settings/test expected 200 JSON result, got %d", testAI.Code)
	}
	var testRes ai.TestResult
	_ = json.Unmarshal(testAI.Body.Bytes(), &testRes)
	if testRes.OK || testRes.Message == "" {
		t.Fatalf("expected validation failure from TestConnection using shared patch, got %+v", testRes)
	}
}
