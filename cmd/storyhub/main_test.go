package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/library"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/podcast"
	"nas-audiobook-hub/internal/scraper"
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
	if resolveBody.Book.RelDir != "主播B/临时书名" {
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
	if editBody.Book.RelDir != "主播B/正式书名" {
		t.Fatalf("expected relocated relDir 主播B/正式书名, got %s", editBody.Book.RelDir)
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

func TestPodcastEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:         "4534",
		DownloadDir:  filepath.Join(tmp, "downloads"),
		DownloadDirs: []string{filepath.Join(tmp, "downloads")},
		TransferMode: config.TransferModeMove,
		BookDir:      filepath.Join(tmp, "audiobooks"),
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
	defer store.Close()

	audioBytes := bytes.Repeat([]byte("PODCASTMP3"), 200)
	var feedSrvURL string
	feedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>集成测试播客</title>
    <itunes:author>主播测试</itunes:author>
    <item>
      <guid>ep-e2e-1</guid>
      <title>第 1 期</title>
      <pubDate>Tue, 03 Dec 2024 12:00:00 +0800</pubDate>
      <itunes:duration>120</itunes:duration>
      <enclosure url="%s/audio.mp3" length="%d" type="audio/mpeg" />
    </item>
  </channel>
</rss>`, feedSrvURL, len(audioBytes))
		case "/audio.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			http.ServeContent(w, r, "audio.mp3", time.Unix(1700000000, 0), bytes.NewReader(audioBytes))
		default:
			http.NotFound(w, r)
		}
	}))
	defer feedSrv.Close()
	feedSrvURL = feedSrv.URL

	bgCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mm := media.NewManager(cfg)
	libMgr := &library.Manager{Cfg: cfg, Store: store, Media: mm}
	podMgr := podcast.NewManager(cfg, store, mm, bgCtx)

	router := NewRouterWithPodcast(cfg, store, libMgr, nil, mm, podMgr)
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
		var rBody io.Reader
		if body != "" {
			rBody = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, ts.URL+"/api/v1"+path, rBody)
		req.Header.Set("Authorization", "Bearer "+loginData.Token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res, raw
	}

	// 1. Subscribe
	res, raw := doJSON(http.MethodPost, "/podcasts", fmt.Sprintf(`{"feedUrl":"%s/feed.xml","autoDownload":true,"initialDownloadCount":1}`, feedSrv.URL))
	if res.StatusCode != 200 {
		t.Fatalf("subscribe failed: %d %s", res.StatusCode, string(raw))
	}
	var subBody struct {
		Podcast db.Podcast `json:"podcast"`
	}
	_ = json.Unmarshal(raw, &subBody)
	podID := subBody.Podcast.ID

	// 2. Wait for episode download
	var epID string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, epsRaw := doJSON(http.MethodGet, "/podcasts/"+podID+"/episodes", "")
		var epsBody struct {
			Items []db.PodcastEpisode `json:"items"`
		}
		_ = json.Unmarshal(epsRaw, &epsBody)
		if len(epsBody.Items) == 1 && epsBody.Items[0].DownloadStatus == "downloaded" {
			epID = epsBody.Items[0].ID
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if epID == "" {
		t.Fatalf("podcast episode did not finish downloading")
	}

	// 3. Verify HTTP Range stream
	sReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/podcast-episodes/"+epID+"/stream", nil)
	sReq.Header.Set("Authorization", "Bearer "+loginData.Token)
	sReq.Header.Set("Range", "bytes=0-9")
	sRes, err := http.DefaultClient.Do(sReq)
	if err != nil || sRes.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 podcast stream, got err=%v status=%v", err, sRes)
	}
	sRes.Body.Close()

	// 4. Upsert episode progress & verify in-progress / latest
	res, _ = doJSON(http.MethodPut, "/podcast-episodes/"+epID+"/progress", `{"positionSec":45,"durationSec":120,"playbackSpeed":1.25}`)
	if res.StatusCode != 200 {
		t.Fatalf("upsert progress failed: %d", res.StatusCode)
	}
	_, inProgRaw := doJSON(http.MethodGet, "/podcast-episodes/in-progress", "")
	if !strings.Contains(string(inProgRaw), epID) {
		t.Fatalf("expected %s in in-progress response: %s", epID, string(inProgRaw))
	}
	_, latestRaw := doJSON(http.MethodGet, "/podcast-episodes/latest", "")
	if !strings.Contains(string(latestRaw), epID) {
		t.Fatalf("expected %s in latest response: %s", epID, string(latestRaw))
	}

	// 5. Export OPML
	opmlRes, opmlRaw := doJSON(http.MethodGet, "/podcasts/export-opml", "")
	if opmlRes.StatusCode != 200 || !strings.Contains(string(opmlRaw), feedSrv.URL+"/feed.xml") {
		t.Fatalf("export opml failed: %d %s", opmlRes.StatusCode, string(opmlRaw))
	}
}

func TestABSPodcastCompatEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:         "4534",
		DownloadDir:  filepath.Join(tmp, "downloads"),
		DownloadDirs: []string{filepath.Join(tmp, "downloads")},
		TransferMode: config.TransferModeMove,
		BookDir:      filepath.Join(tmp, "audiobooks"),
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
	defer store.Close()

	downloadedAudio := bytes.Repeat([]byte("PODLOCAL01"), 200)
	remoteAudio := bytes.Repeat([]byte("PODREMOTE2"), 150)
	var feedSrvURL string
	feedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>深夜电台兼容测试</title>
    <itunes:author>夜听主播</itunes:author>
    <itunes:category text="科技" />
    <description>测试 ABS 播客兼容协议</description>
    <item>
      <guid>abs-ep-1</guid>
      <title>第 1 期 已下载单集</title>
      <pubDate>Wed, 04 Dec 2024 12:00:00 +0800</pubDate>
      <itunes:duration>180</itunes:duration>
      <enclosure url="%s/ep1.mp3" length="%d" type="audio/mpeg" />
    </item>
    <item>
      <guid>abs-ep-2</guid>
      <title>第 2 期 远程直听单集</title>
      <pubDate>Tue, 03 Dec 2024 12:00:00 +0800</pubDate>
      <itunes:duration>240</itunes:duration>
      <enclosure url="%s/ep2.mp3" length="%d" type="audio/mpeg" />
    </item>
  </channel>
</rss>`, feedSrvURL, len(downloadedAudio), feedSrvURL, len(remoteAudio))
		case "/ep1.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			http.ServeContent(w, r, "ep1.mp3", time.Unix(1700000000, 0), bytes.NewReader(downloadedAudio))
		case "/ep2.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			http.ServeContent(w, r, "ep2.mp3", time.Unix(1700000000, 0), bytes.NewReader(remoteAudio))
		default:
			http.NotFound(w, r)
		}
	}))
	defer feedSrv.Close()
	feedSrvURL = feedSrv.URL

	bgCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mm := media.NewManager(cfg)
	libMgr := &library.Manager{Cfg: cfg, Store: store, Media: mm}
	podMgr := podcast.NewManager(cfg, store, mm, bgCtx)

	router := NewRouterWithPodcast(cfg, store, libMgr, nil, mm, podMgr)
	ts := httptest.NewServer(router)
	defer ts.Close()

	// Subscribe via /api/v1 with initialDownloadCount=1 so ep1 downloads and ep2 stays remote
	v1LoginRes, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json",
		bytes.NewBufferString(`{"username":"admin","password":"admin123"}`))
	if err != nil || v1LoginRes.StatusCode != 200 {
		t.Fatalf("v1 login failed: %v", err)
	}
	var v1Login struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(v1LoginRes.Body).Decode(&v1Login)
	v1LoginRes.Body.Close()

	doReq := func(token, method, path, body string) (*http.Response, []byte) {
		var rBody io.Reader
		if body != "" {
			rBody = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rBody)
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res, raw
	}

	res, raw := doReq(v1Login.Token, http.MethodPost, "/api/v1/podcasts",
		fmt.Sprintf(`{"feedUrl":"%s/feed.xml","autoDownload":true,"initialDownloadCount":1}`, feedSrv.URL))
	if res.StatusCode != 200 {
		t.Fatalf("subscribe failed: %d %s", res.StatusCode, string(raw))
	}
	var subBody struct {
		Podcast db.Podcast `json:"podcast"`
	}
	_ = json.Unmarshal(raw, &subBody)
	podID := subBody.Podcast.ID

	// Wait for ep1 to finish downloading
	var downloadedEpID, remoteEpID string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, epsRaw := doReq(v1Login.Token, http.MethodGet, "/api/v1/podcasts/"+podID+"/episodes", "")
		var epsBody struct {
			Items []db.PodcastEpisode `json:"items"`
		}
		_ = json.Unmarshal(epsRaw, &epsBody)
		if len(epsBody.Items) == 2 && epsBody.Items[0].DownloadStatus == "downloaded" {
			downloadedEpID = epsBody.Items[0].ID
			remoteEpID = epsBody.Items[1].ID
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if downloadedEpID == "" || remoteEpID == "" {
		t.Fatalf("episodes did not settle in time")
	}

	// 1. ABS login & GET /api/libraries
	absLoginRes, err := http.Post(ts.URL+"/login", "application/json",
		bytes.NewBufferString(`{"username":"admin","password":"admin123"}`))
	if err != nil || absLoginRes.StatusCode != 200 {
		t.Fatalf("ABS login failed: %v", err)
	}
	var absLoginBody struct {
		User struct {
			Token string `json:"token"`
		} `json:"user"`
	}
	_ = json.NewDecoder(absLoginRes.Body).Decode(&absLoginBody)
	absLoginRes.Body.Close()
	absTok := absLoginBody.User.Token
	if absTok == "" {
		t.Fatal("empty ABS token")
	}

	res, raw = doReq(absTok, http.MethodGet, "/api/libraries", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET /api/libraries failed: %d", res.StatusCode)
	}
	var libsBody struct {
		Libraries []struct {
			ID        string `json:"id"`
			MediaType string `json:"mediaType"`
		} `json:"libraries"`
	}
	_ = json.Unmarshal(raw, &libsBody)
	if len(libsBody.Libraries) != 2 {
		t.Fatalf("expected 2 libraries, got %d: %s", len(libsBody.Libraries), string(raw))
	}
	var hasBookLib, hasPodLib bool
	for _, l := range libsBody.Libraries {
		if l.ID == "lib-audiobooks" && l.MediaType == "book" {
			hasBookLib = true
		}
		if l.ID == "lib-podcasts" && l.MediaType == "podcast" {
			hasPodLib = true
		}
	}
	if !hasBookLib || !hasPodLib {
		t.Fatalf("missing expected libraries: %+v", libsBody.Libraries)
	}

	// 2. Library metadata, items, recent-episodes, personalized, search
	res, raw = doReq(absTok, http.MethodGet, "/api/libraries/lib-podcasts?include=filterdata", "")
	if res.StatusCode != 200 || !strings.Contains(string(raw), "科技") {
		t.Fatalf("GET lib-podcasts filterdata failed: %d %s", res.StatusCode, string(raw))
	}
	res, raw = doReq(absTok, http.MethodGet, "/api/libraries/lib-podcasts/items", "")
	if res.StatusCode != 200 || !strings.Contains(string(raw), podID) {
		t.Fatalf("GET lib-podcasts items failed: %d %s", res.StatusCode, string(raw))
	}
	res, raw = doReq(absTok, http.MethodGet, "/api/libraries/lib-podcasts/recent-episodes", "")
	if res.StatusCode != 200 || !strings.Contains(string(raw), downloadedEpID) || !strings.Contains(string(raw), remoteEpID) {
		t.Fatalf("GET lib-podcasts recent-episodes failed: %d %s", res.StatusCode, string(raw))
	}
	res, raw = doReq(absTok, http.MethodGet, "/api/libraries/lib-podcasts/personalized", "")
	if res.StatusCode != 200 || !strings.Contains(string(raw), "newest-episodes") {
		t.Fatalf("GET lib-podcasts personalized failed: %d %s", res.StatusCode, string(raw))
	}
	res, raw = doReq(absTok, http.MethodGet, "/api/libraries/lib-podcasts/search?q=%E6%B7%B1%E5%A4%9C", "")
	if res.StatusCode != 200 || !strings.Contains(string(raw), podID) {
		t.Fatalf("GET lib-podcasts search failed: %d %s", res.StatusCode, string(raw))
	}

	// 3. GET /api/items/{podID} returns expanded 2 episodes
	res, raw = doReq(absTok, http.MethodGet, "/api/items/"+podID, "")
	if res.StatusCode != 200 {
		t.Fatalf("GET /api/items/{podID} failed: %d %s", res.StatusCode, string(raw))
	}
	var itemBody struct {
		MediaType string `json:"mediaType"`
		Media     struct {
			Episodes []map[string]any `json:"episodes"`
		} `json:"media"`
	}
	_ = json.Unmarshal(raw, &itemBody)
	if itemBody.MediaType != "podcast" || len(itemBody.Media.Episodes) != 2 {
		t.Fatalf("expected podcast with 2 episodes, got mediaType=%s episodes=%d", itemBody.MediaType, len(itemBody.Media.Episodes))
	}

	// 4. Local downloaded file Range 206 & remote proxy stream
	dlReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/items/"+podID+"/file/"+downloadedEpID, nil)
	dlReq.Header.Set("Authorization", "Bearer "+absTok)
	dlReq.Header.Set("Range", "bytes=0-9")
	dlRes, err := http.DefaultClient.Do(dlReq)
	if err != nil || dlRes.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 for downloaded podcast episode, got err=%v status=%v", err, dlRes)
	}
	dlBytes, _ := io.ReadAll(dlRes.Body)
	dlRes.Body.Close()
	if string(dlBytes) != "PODLOCAL01" {
		t.Fatalf("unexpected downloaded slice: %q", string(dlBytes))
	}

	remRes, remBytes := doReq(absTok, http.MethodGet, "/api/items/"+podID+"/file/"+remoteEpID, "")
	if remRes.StatusCode != 200 || !bytes.Equal(remBytes, remoteAudio) {
		t.Fatalf("remote proxy stream mismatch: status=%d len=%d", remRes.StatusCode, len(remBytes))
	}

	// 5. Play session -> sync -> close
	res, raw = doReq(absTok, http.MethodPost, "/api/items/"+podID+"/play/"+downloadedEpID, `{}`)
	if res.StatusCode != 200 {
		t.Fatalf("POST play episode failed: %d %s", res.StatusCode, string(raw))
	}
	var playBody struct {
		ID        string `json:"id"`
		EpisodeID string `json:"episodeId"`
		MediaType string `json:"mediaType"`
	}
	_ = json.Unmarshal(raw, &playBody)
	if playBody.ID == "" || playBody.EpisodeID != downloadedEpID || playBody.MediaType != "podcast" {
		t.Fatalf("unexpected play session response: %+v", playBody)
	}

	res, _ = doReq(absTok, http.MethodPost, "/api/sessions/"+playBody.ID+"/sync", `{"currentTime":55.5,"duration":180}`)
	if res.StatusCode != 200 {
		t.Fatalf("sync session failed: %d", res.StatusCode)
	}
	res, _ = doReq(absTok, http.MethodPost, "/api/sessions/"+playBody.ID+"/close", `{"currentTime":66.5,"duration":180}`)
	if res.StatusCode != 200 {
		t.Fatalf("close session failed: %d", res.StatusCode)
	}

	// 6. Progress GET, PATCH, batch update
	res, raw = doReq(absTok, http.MethodGet, "/api/me/progress/"+podID+"/"+downloadedEpID, "")
	if res.StatusCode != 200 {
		t.Fatalf("GET podcast progress failed: %d %s", res.StatusCode, string(raw))
	}
	var progBody struct {
		CurrentTime float64 `json:"currentTime"`
		EpisodeID   string  `json:"episodeId"`
		IsFinished  bool    `json:"isFinished"`
	}
	_ = json.Unmarshal(raw, &progBody)
	if progBody.CurrentTime < 66.0 || progBody.EpisodeID != downloadedEpID {
		t.Fatalf("unexpected podcast progress: %+v", progBody)
	}

	res, raw = doReq(absTok, http.MethodPatch, "/api/me/progress/"+podID+"/"+remoteEpID, `{"currentTime":120,"duration":240,"isFinished":true}`)
	if res.StatusCode != 200 {
		t.Fatalf("PATCH podcast progress failed: %d %s", res.StatusCode, string(raw))
	}
	_ = json.Unmarshal(raw, &progBody)
	if !progBody.IsFinished || progBody.CurrentTime != 120 {
		t.Fatalf("unexpected patched progress: %+v", progBody)
	}

	batchPayload := fmt.Sprintf(`[{"libraryItemId":"%s","episodeId":"%s","currentTime":75,"duration":180}]`, podID, downloadedEpID)
	res, _ = doReq(absTok, http.MethodPatch, "/api/me/progress/batch/update", batchPayload)
	if res.StatusCode != 200 {
		t.Fatalf("batch update failed: %d", res.StatusCode)
	}

	// 7. /api/me & /api/me/items-in-progress
	res, raw = doReq(absTok, http.MethodGet, "/api/me", "")
	if res.StatusCode != 200 || !strings.Contains(string(raw), downloadedEpID) || !strings.Contains(string(raw), remoteEpID) {
		t.Fatalf("GET /api/me missing podcast progress: %d %s", res.StatusCode, string(raw))
	}
	res, raw = doReq(absTok, http.MethodGet, "/api/me/items-in-progress", "")
	if res.StatusCode != 200 || !strings.Contains(string(raw), "recentEpisode") || !strings.Contains(string(raw), downloadedEpID) {
		t.Fatalf("GET /api/me/items-in-progress missing podcast episode: %d %s", res.StatusCode, string(raw))
	}

	// 7b. Personalized newest-episodes shelf should exclude finished episodes (remoteEpID) and keep unplayed ones (downloadedEpID)
	res, raw = doReq(absTok, http.MethodGet, "/api/libraries/lib-podcasts/personalized", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET lib-podcasts personalized after finishing failed: %d %s", res.StatusCode, string(raw))
	}
	var shelves []struct {
		ID       string `json:"id"`
		Entities []struct {
			RecentEpisode *struct {
				ID string `json:"id"`
			} `json:"recentEpisode"`
		} `json:"entities"`
	}
	if err := json.Unmarshal(raw, &shelves); err != nil {
		t.Fatalf("unmarshal personalized shelves failed: %v", err)
	}
	var newestEpIDs []string
	for _, sh := range shelves {
		if sh.ID == "newest-episodes" {
			for _, ent := range sh.Entities {
				if ent.RecentEpisode != nil {
					newestEpIDs = append(newestEpIDs, ent.RecentEpisode.ID)
				}
			}
		}
	}
	if !slices.Contains(newestEpIDs, downloadedEpID) {
		t.Fatalf("expected unplayed episode %s in newest-episodes shelf, got %v", downloadedEpID, newestEpIDs)
	}
	if slices.Contains(newestEpIDs, remoteEpID) {
		t.Fatalf("expected finished episode %s excluded from newest-episodes shelf, got %v", remoteEpID, newestEpIDs)
	}

	// 8. Cross-protocol consistency with /api/v1/podcast-episodes/{epID}
	res, raw = doReq(v1Login.Token, http.MethodGet, "/api/v1/podcast-episodes/"+downloadedEpID, "")
	if res.StatusCode != 200 {
		t.Fatalf("GET /api/v1/podcast-episodes failed: %d", res.StatusCode)
	}
	var v1EpBody struct {
		Episode db.PodcastEpisode `json:"episode"`
	}
	_ = json.Unmarshal(raw, &v1EpBody)
	if v1EpBody.Episode.Progress == nil || v1EpBody.Episode.Progress.PositionSec != 75 {
		t.Fatalf("cross-protocol progress mismatch: %+v", v1EpBody.Episode.Progress)
	}
}

func TestPodcastAIHTTPEndpoints(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:         "4534",
		DownloadDir:  filepath.Join(tmp, "downloads"),
		DownloadDirs: []string{filepath.Join(tmp, "downloads")},
		TransferMode: config.TransferModeMove,
		BookDir:      filepath.Join(tmp, "audiobooks"),
		PodcastDir:   filepath.Join(tmp, "podcasts"),
		DataDir:      filepath.Join(tmp, "db"),
		AdminUser:    "admin",
		AdminPass:    "admin123",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	key, err := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	store, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Seed a podcast episode with local silent WAV so transcribe succeeds even with ffmpeg installed.
	podRelDir := "AIHttpPod"
	podDir := filepath.Join(cfg.EffectivePodcastDir(), podRelDir)
	_ = os.MkdirAll(podDir, 0o777)
	wavPath := filepath.Join(podDir, "ep.wav")
	dataSize := uint32(16000)
	wavHeader := make([]byte, 44+dataSize)
	copy(wavHeader[0:4], "RIFF")
	binary.LittleEndian.PutUint32(wavHeader[4:8], 36+dataSize)
	copy(wavHeader[8:12], "WAVE")
	copy(wavHeader[12:16], "fmt ")
	binary.LittleEndian.PutUint32(wavHeader[16:20], 16)
	binary.LittleEndian.PutUint16(wavHeader[20:22], 1)
	binary.LittleEndian.PutUint16(wavHeader[22:24], 1)
	binary.LittleEndian.PutUint32(wavHeader[24:28], 16000)
	binary.LittleEndian.PutUint32(wavHeader[28:32], 32000)
	binary.LittleEndian.PutUint16(wavHeader[32:34], 2)
	binary.LittleEndian.PutUint16(wavHeader[34:36], 16)
	copy(wavHeader[36:40], "data")
	binary.LittleEndian.PutUint32(wavHeader[40:44], dataSize)
	if err := os.WriteFile(wavPath, wavHeader, 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	pod := &db.Podcast{ID: "pod-http-ai", FeedURL: "https://example.com/ai-feed.xml", Title: "HTTP AI Pod", RelDir: podRelDir}
	if err := store.UpsertPodcast(ctx, pod); err != nil {
		t.Fatal(err)
	}
	_, err = store.UpsertPodcastEpisodes(ctx, pod.ID, []db.PodcastEpisode{{
		ID:             "pep-http-ai-1",
		GUID:           "g-http-ai-1",
		Title:          "AI HTTP Ep 1",
		DownloadStatus: "downloaded",
		RelPath:        podRelDir + "/ep.wav",
		ContentType:    "audio/wav",
		Duration:       120,
	}})
	if err != nil {
		t.Fatal(err)
	}

	mockAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"models":[]}`))
		case "/v1/listen":
			_, _ = w.Write([]byte(`{
				"metadata": {"duration": 60},
				"results": {
					"utterances": [
						{"start": 0, "end": 30, "speaker": 0, "transcript": "第一段对话内容"},
						{"start": 30, "end": 60, "speaker": 1, "transcript": "第二段对话内容"}
					],
					"channels": [{"detected_language": "zh"}]
				}
			}`))
		case "/v1/chat/completions":
			var reqBody map[string]any
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			content := `{"overview":"摘要测试","keyPoints":["要点1"],"chapters":[{"title":"开篇","startSec":0,"endSec":60,"summary":"开篇介绍"}]}`
			if msgs, ok := reqBody["messages"].([]any); ok && len(msgs) > 1 {
				if m, ok := msgs[1].(map[string]any); ok {
					if mc, ok := m["content"].(string); ok && strings.Contains(mc, `"items"`) {
						content = `{"translations":[{"id":1,"text":"译文一"},{"id":2,"text":"译文二"}]}`
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]string{"content": content}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockAI.Close()

	libMgr := &library.Manager{Cfg: cfg, Store: store}
	ts := httptest.NewServer(NewRouter(cfg, store, libMgr, scraper.NewCoordinator(), nil))
	defer ts.Close()

	loginRes, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json",
		bytes.NewBufferString(`{"username":"admin","password":"admin123"}`))
	if err != nil || loginRes.StatusCode != 200 {
		t.Fatalf("login failed: %v", err)
	}
	var loginBody struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(loginRes.Body).Decode(&loginBody)
	loginRes.Body.Close()

	doReq := func(method, path, body string) (*http.Response, []byte) {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+loginBody.Token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		res, rErr := http.DefaultClient.Do(req)
		if rErr != nil {
			t.Fatalf("%s %s error: %v", method, path, rErr)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, b
	}

	// 1. Save AI settings and verify masking + preserving empty keys
	savePayload := fmt.Sprintf(`{
		"enabled": true,
		"useProxy": false,
		"asrProvider": "deepgram",
		"asrBaseUrl": %q,
		"asrApiKey": "dg-super-secret-9999",
		"llmBaseUrl": %q,
		"llmApiKey": "sk-super-secret-8888"
	}`, mockAI.URL, mockAI.URL+"/v1")
	res, raw := doReq(http.MethodPut, "/api/v1/ai/settings", savePayload)
	if res.StatusCode != 200 {
		t.Fatalf("PUT /ai/settings failed: %d %s", res.StatusCode, string(raw))
	}
	if strings.Contains(string(raw), "dg-super-secret-9999") || strings.Contains(string(raw), "sk-super-secret-8888") {
		t.Fatalf("plaintext API key leaked in response: %s", string(raw))
	}
	if !strings.Contains(string(raw), `"hasAsrApiKey":true`) || !strings.Contains(string(raw), `"hasLlmApiKey":true`) {
		t.Fatalf("expected hasAsrApiKey/hasLlmApiKey true: %s", string(raw))
	}

	// Empty key update should preserve existing key
	res, raw = doReq(http.MethodPut, "/api/v1/ai/settings", `{"llmModel":"deepseek-chat"}`)
	if res.StatusCode != 200 || !strings.Contains(string(raw), `"hasAsrApiKey":true`) || !strings.Contains(string(raw), `"deepseek-chat"`) {
		t.Fatalf("expected keys preserved on partial update: %d %s", res.StatusCode, string(raw))
	}

	// 2. Test ASR connection
	res, raw = doReq(http.MethodPost, "/api/v1/ai/settings/test", `{"target":"asr"}`)
	if res.StatusCode != 200 || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("POST /ai/settings/test failed: %d %s", res.StatusCode, string(raw))
	}

	// 3. Trigger transcribe + autoSummarize and poll GET /podcast-episodes/{id}/ai
	res, raw = doReq(http.MethodPost, "/api/v1/podcast-episodes/pep-http-ai-1/ai/transcribe", `{"autoSummarize":true}`)
	if res.StatusCode != 200 || !strings.Contains(string(raw), `"started":true`) {
		t.Fatalf("POST transcribe failed: %d %s", res.StatusCode, string(raw))
	}

	deadline := time.Now().Add(15 * time.Second)
	completed := false
	for time.Now().Before(deadline) {
		res, raw = doReq(http.MethodGet, "/api/v1/podcast-episodes/pep-http-ai-1/ai", "")
		if res.StatusCode == 200 && strings.Contains(string(raw), `"transcriptStatus":"completed"`) && strings.Contains(string(raw), `"summaryStatus":"completed"`) {
			completed = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !completed {
		t.Fatalf("timed out waiting for HTTP AI completion, last=%s", string(raw))
	}

	// 4. Trigger bilingual translation and poll until completed
	res, raw = doReq(http.MethodPost, "/api/v1/podcast-episodes/pep-http-ai-1/ai/translate", `{"targetLang":"zh-CN"}`)
	if res.StatusCode != 200 || !strings.Contains(string(raw), `"started":true`) {
		t.Fatalf("POST translate failed: %d %s", res.StatusCode, string(raw))
	}
	trDeadline := time.Now().Add(15 * time.Second)
	trCompleted := false
	for time.Now().Before(trDeadline) {
		res, raw = doReq(http.MethodGet, "/api/v1/podcast-episodes/pep-http-ai-1/ai", "")
		if res.StatusCode == 200 && strings.Contains(string(raw), `"translationStatus":"completed"`) && strings.Contains(string(raw), `"translatedText":"译文一"`) {
			trCompleted = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !trCompleted {
		t.Fatalf("timed out waiting for HTTP AI translation completion, last=%s", string(raw))
	}

	// 5. Patch speaker names
	res, raw = doReq(http.MethodPatch, "/api/v1/podcast-episodes/pep-http-ai-1/ai/speakers", `{"speakerNames":{"Speaker 1":"主播"}}`)
	if res.StatusCode != 200 || !strings.Contains(string(raw), `"主播"`) {
		t.Fatalf("PATCH speakers failed: %d %s", res.StatusCode, string(raw))
	}

	// 6. Delete AI record
	res, _ = doReq(http.MethodDelete, "/api/v1/podcast-episodes/pep-http-ai-1/ai", "")
	if res.StatusCode != 200 {
		t.Fatalf("DELETE AI failed: %d", res.StatusCode)
	}
}

func TestUploadBookCoverReplacesOldAndCacheHeaders(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:         "4534",
		DownloadDir:  filepath.Join(tmp, "downloads"),
		DownloadDirs: []string{filepath.Join(tmp, "downloads")},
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

	mm := media.NewManager(cfg)
	libMgr := &library.Manager{Cfg: cfg, Store: store, Media: mm}

	relDir := "演播者/测试封面书籍"
	bookDir := filepath.Join(cfg.BookDir, filepath.FromSlash(relDir))
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir bookDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(bookDir, "01.mp3"), bytes.Repeat([]byte("MP3FRAME"), 64), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	oldCoverPath := filepath.Join(bookDir, "cover.jpg")
	if err := os.WriteFile(oldCoverPath, []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}, 0o644); err != nil {
		t.Fatalf("write old cover.jpg: %v", err)
	}

	bookID := db.StableID("book", relDir)
	err = store.UpsertBookWithEpisodes(context.Background(), db.Book{
		ID:     bookID,
		Title:  "测试封面书籍",
		Author: "测试作者",
		RelDir: relDir,
		Status: "active",
	}, []db.Episode{{
		ID:       db.StableID("ep", relDir+"/01.mp3"),
		Title:    "第1集",
		FileName: "01.mp3",
		RelPath:  relDir + "/01.mp3",
		Duration: 60,
		Size:     512,
		Suffix:   "mp3",
	}})
	if err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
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

	// Build a valid PNG cover
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 220, G: 150, B: 40, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "cover.png")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(pngBuf.Bytes()); err != nil {
		t.Fatalf("write png part: %v", err)
	}
	_ = mw.Close()

	upReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/books/"+bookID+"/cover", &body)
	upReq.Header.Set("Authorization", "Bearer "+loginData.Token)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRes, err := http.DefaultClient.Do(upReq)
	if err != nil {
		t.Fatalf("upload cover request: %v", err)
	}
	defer upRes.Body.Close()
	if upRes.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(upRes.Body)
		t.Fatalf("upload cover status=%d body=%s", upRes.StatusCode, string(raw))
	}
	var upPayload struct {
		Book db.Book `json:"book"`
	}
	if err := json.NewDecoder(upRes.Body).Decode(&upPayload); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	if upPayload.Book.CoverArtID == "" {
		t.Fatal("expected non-empty coverArtId after upload")
	}

	// Old cover.jpg must be removed and new cover.png must exist
	if _, err := os.Stat(oldCoverPath); !os.IsNotExist(err) {
		t.Fatalf("expected old cover.jpg to be removed, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(bookDir, "cover.png")); err != nil {
		t.Fatalf("expected new cover.png to exist: %v", err)
	}

	// Versioned cover request should be immutable
	verRes, err := http.Get(fmt.Sprintf("%s/api/v1/books/%s/cover?size=128&token=%s&cid=%s",
		ts.URL, bookID, loginData.Token, upPayload.Book.CoverArtID))
	if err != nil {
		t.Fatalf("get versioned cover: %v", err)
	}
	verRes.Body.Close()
	if verRes.StatusCode != http.StatusOK {
		t.Fatalf("versioned cover status=%d", verRes.StatusCode)
	}
	if cc := verRes.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("expected immutable Cache-Control for versioned cover, got %q", cc)
	}

	// Unversioned cover request should not be immutable
	unverRes, err := http.Get(fmt.Sprintf("%s/api/v1/books/%s/cover?size=128&token=%s",
		ts.URL, bookID, loginData.Token))
	if err != nil {
		t.Fatalf("get unversioned cover: %v", err)
	}
	unverRes.Body.Close()
	if unverRes.StatusCode != http.StatusOK {
		t.Fatalf("unversioned cover status=%d", unverRes.StatusCode)
	}
	if cc := unverRes.Header.Get("Cache-Control"); cc != "private, no-cache" {
		t.Fatalf("expected 'private, no-cache' for unversioned cover, got %q", cc)
	}
}

func TestCrossDeviceProgressSyncAndSSE(t *testing.T) {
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

	book := db.Book{ID: "book-sse-1", Title: "跨端同步测试", RelDir: "cross-sync"}
	eps := []db.Episode{
		{ID: "ep-sse-1", Title: "第1集", FileName: "01.mp3", RelPath: "cross-sync/01.mp3", Duration: 500, Suffix: "mp3", ContentType: "audio/mpeg"},
	}
	if err := store.UpsertBookWithEpisodes(context.Background(), book, eps); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}

	mm := media.NewManager(cfg)
	libMgr := &library.Manager{Cfg: cfg, Store: store, Media: mm}
	router := NewRouterWithAll(cfg, store, libMgr, nil, mm, nil, nil)
	ts := httptest.NewServer(router)
	defer ts.Close()

	// Login to get token
	loginRes, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json",
		bytes.NewBufferString(`{"username":"admin","password":"admin123"}`))
	if err != nil || loginRes.StatusCode != 200 {
		t.Fatalf("login failed: %v", err)
	}
	var loginPayload struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(loginRes.Body).Decode(&loginPayload)
	loginRes.Body.Close()

	// 1. Connect Web SSE /api/v1/events/progress?token=...
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/v1/events/progress?token="+loginPayload.Token, nil)
	sseRes, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE connect failed: %v", err)
	}
	defer sseRes.Body.Close()
	if sseRes.StatusCode != http.StatusOK {
		t.Fatalf("SSE status=%d", sseRes.StatusCode)
	}
	if ct := sseRes.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	reader := bufio.NewReader(sseRes.Body)
	// Read initial ": connected" comment line
	line, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(line, ": connected") {
		t.Fatalf("expected : connected line, got %q err=%v", line, err)
	}
	_, _ = reader.ReadString('\n') // blank line

	// 2. iOS (ABS) starts playback session & syncs 220s with newer timestamp
	playBody := `{"deviceInfo":{"deviceId":"ios-test-1"}}`
	playReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/items/"+book.ID+"/play", bytes.NewBufferString(playBody))
	playReq.Header.Set("Authorization", "Bearer "+loginPayload.Token)
	playRes, err := http.DefaultClient.Do(playReq)
	if err != nil || playRes.StatusCode != http.StatusOK {
		t.Fatalf("ABS play failed: %v", err)
	}
	var playData struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(playRes.Body).Decode(&playData)
	playRes.Body.Close()

	tNew := time.Now().UnixMilli()
	syncBody := fmt.Sprintf(`{"currentTime":220,"duration":500,"clientUpdatedAtMs":%d}`, tNew)
	syncReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/sessions/"+playData.ID+"/sync", bytes.NewBufferString(syncBody))
	syncReq.Header.Set("Authorization", "Bearer "+loginPayload.Token)
	syncRes, err := http.DefaultClient.Do(syncReq)
	if err != nil || syncRes.StatusCode != http.StatusOK {
		t.Fatalf("ABS sync failed: %v", err)
	}
	syncRes.Body.Close()

	// 3. Verify Web SSE receives the ABS progress event
	var eventData string
	for {
		l, rErr := reader.ReadString('\n')
		if rErr != nil {
			t.Fatalf("read SSE event failed: %v", rErr)
		}
		if strings.HasPrefix(l, "data: ") {
			eventData = strings.TrimSpace(strings.TrimPrefix(l, "data: "))
			break
		}
	}
	var sseEvt struct {
		MediaType        string  `json:"mediaType"`
		BookID           string  `json:"bookId"`
		TotalPositionSec float64 `json:"totalPositionSec"`
		DeviceID         string  `json:"deviceId"`
	}
	if err := json.Unmarshal([]byte(eventData), &sseEvt); err != nil {
		t.Fatalf("unmarshal SSE event: %v (raw=%s)", err, eventData)
	}
	if sseEvt.MediaType != "book" || sseEvt.BookID != book.ID || sseEvt.TotalPositionSec != 220 || sseEvt.DeviceID != "ios-test-1" {
		t.Fatalf("unexpected SSE event: %+v", sseEvt)
	}

	// 4. Web sends stale update (10s older) -> rejected with stale=true, keeping 220s
	tOld := tNew - 10000
	staleBody := fmt.Sprintf(`{"episodeId":"ep-sse-1","episodePositionSec":45,"clientUpdatedAtMs":%d,"deviceId":"web-test-1"}`, tOld)
	staleReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/books/"+book.ID+"/progress", bytes.NewBufferString(staleBody))
	staleReq.Header.Set("Authorization", "Bearer "+loginPayload.Token)
	staleRes, err := http.DefaultClient.Do(staleReq)
	if err != nil || staleRes.StatusCode != http.StatusOK {
		t.Fatalf("Web stale PUT failed: %v", err)
	}
	var staleResp struct {
		Applied  bool                `json:"applied"`
		Stale    bool                `json:"stale"`
		Progress db.PlaybackProgress `json:"progress"`
	}
	_ = json.NewDecoder(staleRes.Body).Decode(&staleResp)
	staleRes.Body.Close()
	if staleResp.Applied || !staleResp.Stale || staleResp.Progress.TotalPositionSec != 220 {
		t.Fatalf("expected stale response keeping 220s, got %+v", staleResp)
	}

	// 5. Web sends forced update -> accepted
	forceBody := fmt.Sprintf(`{"episodeId":"ep-sse-1","episodePositionSec":45,"clientUpdatedAtMs":%d,"deviceId":"web-test-1","force":true}`, tOld)
	forceReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/books/"+book.ID+"/progress", bytes.NewBufferString(forceBody))
	forceReq.Header.Set("Authorization", "Bearer "+loginPayload.Token)
	forceRes, err := http.DefaultClient.Do(forceReq)
	if err != nil || forceRes.StatusCode != http.StatusOK {
		t.Fatalf("Web force PUT failed: %v", err)
	}
	var forceResp struct {
		Applied  bool                `json:"applied"`
		Stale    bool                `json:"stale"`
		Progress db.PlaybackProgress `json:"progress"`
	}
	_ = json.NewDecoder(forceRes.Body).Decode(&forceResp)
	forceRes.Body.Close()
	if !forceResp.Applied || forceResp.Stale || forceResp.Progress.TotalPositionSec != 45 {
		t.Fatalf("expected forced write at 45s, got %+v", forceResp)
	}
}
