package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/library"
	"nas-audiobook-hub/internal/media"
)

func TestDualProtocolEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:         "4534",
		DownloadDir:  filepath.Join(tmp, "downloads"),
		DownloadDirs: []string{filepath.Join(tmp, "downloads")},
		TransferMode: config.TransferModeMove,
		BookDir:      filepath.Join(tmp, "audiobooks"),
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
	defer store.Close()

	rt, _ := store.GetRuntimeSettings(context.Background())
	rt.DirSettleSec = 0
	rt.PauseUnmatchedScrape = false
	_ = store.SaveRuntimeSettings(context.Background(), rt)

	mm := media.NewManager(cfg)
	libMgr := &library.Manager{Cfg: cfg, Store: store, Media: mm}

	// Prepare a sample downloaded audiobook
	srcDir := filepath.Join(cfg.DownloadDir, "明朝那些事儿（王更新播讲）")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	ep1Data := bytes.Repeat([]byte("MP3FRAME"), 128)
	if err := os.WriteFile(filepath.Join(srcDir, "第1集 朱元璋出身.mp3"), ep1Data, 0o644); err != nil {
		t.Fatalf("write ep1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "第2集 郭子兴.mp3"), ep1Data, 0o644); err != nil {
		t.Fatalf("write ep2: %v", err)
	}

	router := NewRouter(cfg, store, libMgr, nil, mm)
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Health & Ping
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("healthz failed: %v", err)
	}
	resp.Body.Close()

	resp, err = http.Get(ts.URL + "/ping")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("ping failed: %v", err)
	}
	resp.Body.Close()

	// 2. Login via /api/v1/auth/login
	loginRes, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json",
		bytes.NewBufferString(`{"username":"admin","password":"admin123"}`))
	if err != nil || loginRes.StatusCode != 200 {
		t.Fatalf("v1 login failed: %v", err)
	}
	var loginData struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(loginRes.Body).Decode(&loginData)
	loginRes.Body.Close()
	if loginData.Token == "" {
		t.Fatal("empty token from v1 login")
	}

	// 3. Trigger download organize synchronously
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/scraper/trigger-downloads?sync=1", nil)
	req.Header.Set("Authorization", "Bearer "+loginData.Token)
	trigRes, err := http.DefaultClient.Do(req)
	if err != nil || trigRes.StatusCode != 200 {
		t.Fatalf("trigger-downloads failed: %v", err)
	}
	trigRes.Body.Close()

	// 4. List books via /api/v1/books
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/books", nil)
	req.Header.Set("Authorization", "Bearer "+loginData.Token)
	booksRes, err := http.DefaultClient.Do(req)
	if err != nil || booksRes.StatusCode != 200 {
		t.Fatalf("list books failed: %v", err)
	}
	var booksBody struct {
		Items []db.Book `json:"items"`
		Total int       `json:"total"`
	}
	_ = json.NewDecoder(booksRes.Body).Decode(&booksBody)
	booksRes.Body.Close()
	if booksBody.Total != 1 || len(booksBody.Items) != 1 {
		t.Fatalf("expected 1 book, got total=%d", booksBody.Total)
	}
	bookID := booksBody.Items[0].ID

	// 5. Fetch episodes & verify HTTP Range stream
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/books/"+bookID+"/episodes", nil)
	req.Header.Set("Authorization", "Bearer "+loginData.Token)
	epsRes, _ := http.DefaultClient.Do(req)
	var epsBody struct {
		Items []db.Episode `json:"items"`
	}
	_ = json.NewDecoder(epsRes.Body).Decode(&epsBody)
	epsRes.Body.Close()
	if len(epsBody.Items) != 2 {
		t.Fatalf("expected 2 episodes, got %d", len(epsBody.Items))
	}

	streamReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/episodes/"+epsBody.Items[0].ID+"/stream", nil)
	streamReq.Header.Set("Authorization", "Bearer "+loginData.Token)
	streamReq.Header.Set("Range", "bytes=0-15")
	streamRes, err := http.DefaultClient.Do(streamReq)
	if err != nil || streamRes.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 Range response, got err=%v status=%d", err, streamRes.StatusCode)
	}
	streamRes.Body.Close()

	// 6. Report progress via /api/v1 and verify via ABS /api/me/progress/{id}
	progReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/books/"+bookID+"/progress",
		bytes.NewBufferString(`{"episodeId":"`+epsBody.Items[1].ID+`","episodePositionSec":42.5,"playbackSpeed":1.5}`))
	progReq.Header.Set("Authorization", "Bearer "+loginData.Token)
	progRes, err := http.DefaultClient.Do(progReq)
	if err != nil || progRes.StatusCode != 200 {
		t.Fatalf("update progress failed: %v", err)
	}
	progRes.Body.Close()

	// ABS login & verify libraries + progress
	absLoginRes, err := http.Post(ts.URL+"/login", "application/json",
		bytes.NewBufferString(`{"username":"admin","password":"admin123"}`))
	if err != nil || absLoginRes.StatusCode != 200 {
		t.Fatalf("ABS login failed: %v", err)
	}
	var absLoginBody struct {
		User struct {
			Token string `json:"token"`
		} `json:"user"`
		UserDefaultLibraryID string `json:"userDefaultLibraryId"`
	}
	_ = json.NewDecoder(absLoginRes.Body).Decode(&absLoginBody)
	absLoginRes.Body.Close()
	if absLoginBody.User.Token == "" || absLoginBody.UserDefaultLibraryID == "" {
		t.Fatalf("unexpected ABS login payload: %+v", absLoginBody)
	}

	absLibReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/libraries", nil)
	absLibReq.Header.Set("Authorization", "Bearer "+absLoginBody.User.Token)
	absLibRes, err := http.DefaultClient.Do(absLibReq)
	if err != nil || absLibRes.StatusCode != 200 {
		t.Fatalf("ABS libraries failed: %v", err)
	}
	absLibRes.Body.Close()

	absProgReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/me/progress/"+bookID, nil)
	absProgReq.Header.Set("Authorization", "Bearer "+absLoginBody.User.Token)
	absProgRes, err := http.DefaultClient.Do(absProgReq)
	if err != nil || absProgRes.StatusCode != 200 {
		t.Fatalf("ABS progress failed: %v", err)
	}
	var absProgBody struct {
		CurrentTime float64 `json:"currentTime"`
	}
	_ = json.NewDecoder(absProgRes.Body).Decode(&absProgBody)
	absProgRes.Body.Close()
	if absProgBody.CurrentTime < 42.0 {
		t.Fatalf("expected ABS currentTime >= 42.0, got %v", absProgBody.CurrentTime)
	}
}

func TestReviewFlowAndBookRelocateHTTP(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:         "4534",
		DownloadDir:  filepath.Join(tmp, "downloads"),
		DownloadDirs: []string{filepath.Join(tmp, "downloads")},
		TransferMode: config.TransferModeMove,
		BookDir:      filepath.Join(tmp, "audiobooks"),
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
	defer store.Close()

	rt, _ := store.GetRuntimeSettings(context.Background())
	rt.DirSettleSec = 0
	_ = store.SaveRuntimeSettings(context.Background(), rt)

	mm := media.NewManager(cfg)
	libMgr := &library.Manager{Cfg: cfg, Store: store, Media: mm}

	srcDir := filepath.Join(cfg.DownloadDir, "第三季")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	epData := bytes.Repeat([]byte("MP3FRAME"), 64)
	if err := os.WriteFile(filepath.Join(srcDir, "第1集.mp3"), epData, 0o644); err != nil {
		t.Fatalf("write ep: %v", err)
	}

	router := NewRouter(cfg, store, libMgr, nil, mm)
	ts := httptest.NewServer(router)
	defer ts.Close()

	loginRes, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json",
		bytes.NewBufferString(`{"username":"admin","password":"admin123"}`))
	if err != nil || loginRes.StatusCode != 200 {
		t.Fatalf("login failed: %v", err)
	}
	var loginData struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(loginRes.Body).Decode(&loginData)
	loginRes.Body.Close()

	doJSON := func(method, path, body string) (*http.Response, []byte) {
		req, _ := http.NewRequest(method, ts.URL+"/api/v1"+path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+loginData.Token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(res.Body)
		res.Body.Close()
		return res, buf.Bytes()
	}

	// 1. Trigger organize -> generic season folder paused in reviewItems
	res, raw := doJSON(http.MethodPost, "/scraper/trigger-downloads?sync=1", "")
	if res.StatusCode != 200 {
		t.Fatalf("trigger failed: %d %s", res.StatusCode, string(raw))
	}
	res, raw = doJSON(http.MethodGet, "/downloads/preview", "")
	if res.StatusCode != 200 {
		t.Fatalf("preview failed: %d", res.StatusCode)
	}
	var prev library.DownloadPreviewResult
	if err := json.Unmarshal(raw, &prev); err != nil {
		t.Fatalf("unmarshal preview: %v", err)
	}
	if len(prev.ReviewItems) != 1 || prev.ReviewItems[0].SrcDir != srcDir {
		t.Fatalf("expected 1 review item for %s, got %+v", srcDir, prev.ReviewItems)
	}

	// 2. Manual resolve via HTTP
	payload, _ := json.Marshal(map[string]any{
		"srcDir":   srcDir,
		"title":    "临时书名",
		"author":   "原著A",
		"narrator": "主播B",
	})
	res, raw = doJSON(http.MethodPost, "/downloads/resolve-manual", string(payload))
	if res.StatusCode != 200 {
		t.Fatalf("resolve-manual failed: %d %s", res.StatusCode, string(raw))
	}
	var resolveBody struct {
		Book db.Book `json:"book"`
	}
	_ = json.Unmarshal(raw, &resolveBody)
	bookID := resolveBody.Book.ID
	if resolveBody.Book.RelDir != "原著A/临时书名" {
		t.Fatalf("unexpected initial relDir: %s", resolveBody.Book.RelDir)
	}

	// 3. Edit metadata with renameDir=true
	editPayload, _ := json.Marshal(map[string]any{
		"title":     "正式书名",
		"author":    "正式作者",
		"narrator":  "主播B",
		"renameDir": true,
	})
	res, raw = doJSON(http.MethodPut, "/books/"+bookID+"/metadata", string(editPayload))
	if res.StatusCode != 200 {
		t.Fatalf("edit metadata failed: %d %s", res.StatusCode, string(raw))
	}
	var editBody struct {
		Book db.Book `json:"book"`
	}
	_ = json.Unmarshal(raw, &editBody)
	if editBody.Book.RelDir != "正式作者/正式书名" {
		t.Fatalf("expected relocated relDir 正式作者/正式书名, got %s", editBody.Book.RelDir)
	}

	// 4. Verify episode stream still works after directory relocation
	_, epsRaw := doJSON(http.MethodGet, "/books/"+bookID+"/episodes", "")
	var epsBody struct {
		Items []db.Episode `json:"items"`
	}
	_ = json.Unmarshal(epsRaw, &epsBody)
	if len(epsBody.Items) != 1 {
		t.Fatalf("expected 1 episode, got %d", len(epsBody.Items))
	}
	streamReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/episodes/"+epsBody.Items[0].ID+"/stream", nil)
	streamReq.Header.Set("Authorization", "Bearer "+loginData.Token)
	streamReq.Header.Set("Range", "bytes=0-15")
	streamRes, err := http.DefaultClient.Do(streamReq)
	if err != nil || streamRes.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 stream after relocate, got err=%v status=%v", err, streamRes)
	}
	streamRes.Body.Close()
}
