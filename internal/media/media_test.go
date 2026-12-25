package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nas-audiobook-hub/internal/config"
)

func newTestConfig(t *testing.T) config.Config {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Config{
		DownloadDir:         filepath.Join(tmp, "downloads"),
		BookDir:             filepath.Join(tmp, "audiobooks"),
		PodcastDir:          filepath.Join(tmp, "podcasts"),
		DataDir:             filepath.Join(tmp, "data"),
		TranscodeCacheMaxMB: 1,
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	return cfg
}

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / max(1, w)),
				G: uint8((y * 255) / max(1, h)),
				B: 180,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestSaveCoverResizeAndRangeServe(t *testing.T) {
	cfg := newTestConfig(t)
	mgr := NewManager(cfg)

	pngData := makeTestPNG(t, 1200, 600)
	coverID, ext, err := mgr.SaveBookCover("book-1", pngData)
	if err != nil {
		t.Fatalf("SaveBookCover: %v", err)
	}
	if ext != ".png" || coverID == "" {
		t.Fatalf("unexpected SaveBookCover result: id=%q ext=%q", coverID, ext)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/books/book-1/cover?size=100&cid="+coverID, nil)
	rec := httptest.NewRecorder()
	mgr.ServeCover(rec, req, CoverRequest{
		Kind:       CoverKindBook,
		EntityID:   "book-1",
		CoverArtID: coverID,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("expected immutable Cache-Control, got %q", cc)
	}
	decoded, err := jpeg.Decode(rec.Result().Body)
	if err != nil {
		t.Fatalf("expected JPEG thumbnail: %v", err)
	}
	if decoded.Bounds().Dx() != 128 || decoded.Bounds().Dy() != 64 {
		t.Fatalf("expected 128x64, got %dx%d", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}

	// Range audio stream on plain file
	audioPath := filepath.Join(cfg.BookDir, "sample.mp3")
	payload := bytes.Repeat([]byte("ABCDEFGH"), 1024)
	if err := os.WriteFile(audioPath, payload, 0o644); err != nil {
		t.Fatalf("write sample audio: %v", err)
	}
	areq := httptest.NewRequest(http.MethodGet, "/api/v1/episodes/ep-1/stream", nil)
	areq.Header.Set("Range", "bytes=0-15")
	arec := httptest.NewRecorder()
	mgr.ServeAudio(arec, areq, AudioRequest{
		Local: AudioDescriptor{
			AbsPath:     audioPath,
			Suffix:      "mp3",
			ContentType: "audio/mpeg",
		},
	})
	if arec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d", arec.Code)
	}
	if arec.Body.String() != "ABCDEFGHABCDEFGH" {
		t.Fatalf("unexpected range body: %q", arec.Body.String())
	}
	if got := arec.Header().Get("X-StoryHub-Transcoded"); got != "0" {
		t.Fatalf("expected X-StoryHub-Transcoded=0, got %q", got)
	}
}

func TestServeCoverFallbackAndCachePolicy(t *testing.T) {
	cfg := newTestConfig(t)
	mgr := NewManager(cfg)

	pngData := makeTestPNG(t, 64, 64)
	coverID, _, err := mgr.SaveBookCover("item-1", pngData)
	if err != nil {
		t.Fatalf("SaveBookCover: %v", err)
	}

	// Unversioned coverArtId request must NOT be immutable.
	for _, query := range []string{"", "?width=128"} {
		req := httptest.NewRequest(http.MethodGet, "/api/items/item-1/cover"+query, nil)
		rec := httptest.NewRecorder()
		mgr.ServeCover(rec, req, CoverRequest{Kind: CoverKindBook, EntityID: "item-1", CoverArtID: coverID})
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-cache" {
			t.Fatalf("query=%q: expected 200 private, no-cache, got %d %q", query, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}

	// Versioned parameters (cid, v, ts, updatedAt) all enable immutable caching.
	for _, query := range []string{"?cid=x", "?v=1", "?ts=123", "?updatedAt=456"} {
		req := httptest.NewRequest(http.MethodGet, "/api/items/item-1/cover"+query, nil)
		rec := httptest.NewRecorder()
		mgr.ServeCover(rec, req, CoverRequest{Kind: CoverKindPodcast, EntityID: "item-1", CoverArtID: coverID})
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("query=%q: expected 200 immutable, got %d %q", query, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}

	// Book directory fallback to folder.png
	bookDir := filepath.Join(cfg.BookDir, "narrator", "book")
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir bookDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(bookDir, "folder.png"), pngData, 0o644); err != nil {
		t.Fatalf("write folder.png: %v", err)
	}
	breq := httptest.NewRequest(http.MethodGet, "/api/v1/books/b1/cover?cid=stale", nil)
	brec := httptest.NewRecorder()
	mgr.ServeCover(brec, breq, CoverRequest{Kind: CoverKindBook, EntityID: "b1", RelDir: "narrator/book"})
	if brec.Code != http.StatusOK || brec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("book fallback expected 200 private, no-cache, got %d %q", brec.Code, brec.Header().Get("Cache-Control"))
	}

	// Podcast directory fallback to cover.gif
	podDir := filepath.Join(cfg.PodcastDir, "my-pod")
	if err := os.MkdirAll(podDir, 0o755); err != nil {
		t.Fatalf("mkdir podDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(podDir, "cover.gif"), []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), 0o644); err != nil {
		t.Fatalf("write cover.gif: %v", err)
	}
	preq := httptest.NewRequest(http.MethodGet, "/api/v1/podcasts/p1/cover", nil)
	prec := httptest.NewRecorder()
	mgr.ServeCover(prec, preq, CoverRequest{Kind: CoverKindPodcast, EntityID: "p1", RelDir: "my-pod"})
	if prec.Code != http.StatusOK || prec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("podcast fallback expected 200 private, no-cache, got %d %q", prec.Code, prec.Header().Get("Cache-Control"))
	}

	// Missing cover returns 404
	mreq := httptest.NewRequest(http.MethodGet, "/api/v1/books/missing/cover", nil)
	mrec := httptest.NewRecorder()
	mgr.ServeCover(mrec, mreq, CoverRequest{Kind: CoverKindBook, EntityID: "missing", RelDir: "does-not-exist"})
	if mrec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing cover, got %d", mrec.Code)
	}
}

func TestParseQualityParamAndShouldTranscode(t *testing.T) {
	opts64 := ParseQualityParam("64k", 0, "", "mp3")
	if opts64.MaxBitRate != 64 || opts64.Format != "mp3" {
		t.Fatalf("unexpected 64k opts: %+v", opts64)
	}
	optsLow := ParseQualityParam("", 8, "opus", "mp3")
	if optsLow.MaxBitRate != 32 || optsLow.Format != "opus" {
		t.Fatalf("expected clamped min 32kbps, got %+v", optsLow)
	}
	optsHigh := ParseQualityParam("500k", 0, "", "m4a")
	if optsHigh.MaxBitRate != 320 || optsHigh.Format != "m4a" {
		t.Fatalf("expected clamped max 320kbps, got %+v", optsHigh)
	}

	// Lossless always transcodes when maxBitRate or format requests lossy
	if !shouldTranscode(AudioDescriptor{Suffix: "flac", BitRate: 900}, 10_000_000, opts64) {
		t.Fatal("expected flac to transcode at 64k")
	}
	// Same container & bitrate within +16 tolerance skips transcode
	if shouldTranscode(AudioDescriptor{Suffix: "mp3", BitRate: 75}, 500_000, opts64) {
		t.Fatal("expected 75kbps mp3 not to transcode at 64k (+16 tolerance)")
	}
	// Missing BitRate estimates from fileSize/duration: 1MB / 60s ~= 139kbps > 80
	if !shouldTranscode(AudioDescriptor{Suffix: "mp3", Duration: 60}, 1_048_576, opts64) {
		t.Fatal("expected high estimated bitrate mp3 to transcode")
	}
	// Cross-container without maxBitRate transcodes
	if !shouldTranscode(AudioDescriptor{Suffix: "m4a", BitRate: 64}, 500_000, StreamOptions{Format: "mp3"}) {
		t.Fatal("expected cross-container m4a->mp3 to transcode")
	}
	// Equivalent container m4b/m4a skips transcode when bitrate fits
	if shouldTranscode(AudioDescriptor{Suffix: "m4b", BitRate: 64}, 500_000, StreamOptions{Format: "m4a", MaxBitRate: 64}) {
		t.Fatal("expected m4b treated as same container as m4a")
	}
}

func TestServeAudioLocalRemoteFallbackAndTranscodeSingleflight(t *testing.T) {
	cfg := newTestConfig(t)
	var calls atomic.Int32
	var shouldFail atomic.Bool

	mgr := NewManager(cfg, WithSyncEviction(), WithTranscoder(func(_ context.Context, _ string, dstPath string, target TranscodeTarget, bitRateKbps int) error {
		calls.Add(1)
		time.Sleep(30 * time.Millisecond)
		if shouldFail.Load() {
			return errors.New("boom")
		}
		return os.WriteFile(dstPath, []byte("TRANSCODED:"+target.Format), 0o644)
	}))

	// 1. Missing local file invokes RemoteFallback
	fallbackCalled := false
	req1 := httptest.NewRequest(http.MethodGet, "/stream", nil)
	rec1 := httptest.NewRecorder()
	mgr.ServeAudio(rec1, req1, AudioRequest{
		Local: AudioDescriptor{AbsPath: filepath.Join(cfg.PodcastDir, "missing.mp3")},
		RemoteFallback: func(w http.ResponseWriter, _ *http.Request) {
			fallbackCalled = true
			w.WriteHeader(http.StatusTemporaryRedirect)
		},
	})
	if !fallbackCalled || rec1.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected RemoteFallback invoked, called=%v code=%d", fallbackCalled, rec1.Code)
	}

	// 2. Missing local file without fallback returns 404
	rec404 := httptest.NewRecorder()
	mgr.ServeAudio(rec404, httptest.NewRequest(http.MethodGet, "/stream", nil), AudioRequest{})
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec404.Code)
	}

	// 3. Concurrent requests trigger singleflight transcode once and cache hit on next call
	srcPath := filepath.Join(cfg.BookDir, "lossless.flac")
	if err := os.WriteFile(srcPath, []byte("RAW-FLAC-BYTES"), 0o644); err != nil {
		t.Fatalf("write flac: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			mgr.ServeAudio(rec, httptest.NewRequest(http.MethodGet, "/stream?quality=64k", nil), AudioRequest{
				Local: AudioDescriptor{AbsPath: srcPath, Suffix: "flac", ContentType: "audio/flac"},
				Options: ParseQualityParam("64k", 0, "", "mp3"),
			})
			if rec.Code != http.StatusOK || rec.Header().Get("X-StoryHub-Transcoded") != "1" || rec.Header().Get("X-StoryHub-BitRate") != "64" {
				t.Errorf("unexpected transcoded response: code=%d headers=%v", rec.Code, rec.Header())
			}
		}()
	}
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected singleflight transcode call=1, got %d", got)
	}

	// 4. Transcoder failure gracefully falls back to original file
	shouldFail.Store(true)
	recFail := httptest.NewRecorder()
	mgr.ServeAudio(recFail, httptest.NewRequest(http.MethodGet, "/stream?quality=128k", nil), AudioRequest{
		Local:   AudioDescriptor{AbsPath: srcPath, Suffix: "flac", ContentType: "audio/flac"},
		Options: ParseQualityParam("128k", 0, "", "mp3"),
	})
	if recFail.Code != http.StatusOK || recFail.Header().Get("X-StoryHub-Transcoded") != "0" || recFail.Body.String() != "RAW-FLAC-BYTES" {
		t.Fatalf("expected fallback to original file, code=%d tx=%q body=%q",
			recFail.Code, recFail.Header().Get("X-StoryHub-Transcoded"), recFail.Body.String())
	}
}

func TestEvictTranscodeCacheAndCleanStaleTempFiles(t *testing.T) {
	cfg := newTestConfig(t)
	txDir := cfg.TranscodeCacheDir()
	if err := os.MkdirAll(txDir, 0o755); err != nil {
		t.Fatalf("mkdir txDir: %v", err)
	}

	// Seed an old orphan .tmp. file and a fresh .tmp. file before NewManager runs.
	oldTmp := filepath.Join(txDir, "abc.tmp.111.mp3")
	freshTmp := filepath.Join(txDir, "def.tmp.222.mp3")
	_ = os.WriteFile(oldTmp, []byte("old"), 0o644)
	_ = os.WriteFile(freshTmp, []byte("fresh"), 0o644)
	oldTime := time.Now().Add(-20 * time.Minute)
	_ = os.Chtimes(oldTmp, oldTime, oldTime)

	mgr := NewManager(cfg, WithMaxCacheBytes(100), WithSyncEviction())
	if _, err := os.Stat(oldTmp); !os.IsNotExist(err) {
		t.Fatalf("expected stale orphan tmp removed synchronously, err=%v", err)
	}
	if _, err := os.Stat(freshTmp); err != nil {
		t.Fatalf("expected fresh tmp kept, err=%v", err)
	}

	// Seed 3 cached files (50 bytes each = 150 > max 100); LRU should evict oldest down to <= 80 bytes.
	f1 := filepath.Join(txDir, "oldest.mp3")
	f2 := filepath.Join(txDir, "middle.mp3")
	f3 := filepath.Join(txDir, "newest.mp3")
	_ = os.WriteFile(f1, bytes.Repeat([]byte("1"), 50), 0o644)
	_ = os.WriteFile(f2, bytes.Repeat([]byte("2"), 50), 0o644)
	_ = os.WriteFile(f3, bytes.Repeat([]byte("3"), 50), 0o644)
	now := time.Now()
	_ = os.Chtimes(f1, now.Add(-3*time.Hour), now.Add(-3*time.Hour))
	_ = os.Chtimes(f2, now.Add(-2*time.Hour), now.Add(-2*time.Hour))
	_ = os.Chtimes(f3, now.Add(-1*time.Hour), now.Add(-1*time.Hour))

	mgr.evictTranscodeCache()
	if _, err := os.Stat(f1); !os.IsNotExist(err) {
		t.Fatal("expected oldest.mp3 evicted")
	}
	if _, err := os.Stat(f2); !os.IsNotExist(err) {
		t.Fatal("expected middle.mp3 evicted to reach 80% target (<=80 bytes)")
	}
	if _, err := os.Stat(f3); err != nil {
		t.Fatal("expected newest.mp3 retained")
	}
	if _, err := os.Stat(freshTmp); err != nil {
		t.Fatal("expected .tmp. file ignored by LRU eviction")
	}
}

func TestTranscodeCacheStatsAndClear(t *testing.T) {
	cfg := newTestConfig(t)
	txDir := cfg.TranscodeCacheDir()
	if err := os.MkdirAll(txDir, 0o755); err != nil {
		t.Fatalf("mkdir txDir: %v", err)
	}
	mgr := NewManager(cfg, WithMaxCacheBytes(1024))

	f1 := filepath.Join(txDir, "one.mp3")
	f2 := filepath.Join(txDir, "two.m4a")
	tmpFile := filepath.Join(txDir, "three.tmp.999.m4a")
	if err := os.WriteFile(f1, bytes.Repeat([]byte("1"), 100), 0o644); err != nil {
		t.Fatalf("write f1: %v", err)
	}
	if err := os.WriteFile(f2, bytes.Repeat([]byte("2"), 200), 0o644); err != nil {
		t.Fatalf("write f2: %v", err)
	}
	if err := os.WriteFile(tmpFile, bytes.Repeat([]byte("t"), 50), 0o644); err != nil {
		t.Fatalf("write tmp: %v", err)
	}

	stats := mgr.GetTranscodeCacheStats()
	if stats.FileCount != 2 || stats.TotalBytes != 300 || stats.MaxBytes != 1024 || stats.CacheDir != txDir {
		t.Fatalf("unexpected cache stats: %+v", stats)
	}

	removed, freed, err := mgr.ClearTranscodeCache()
	if err != nil {
		t.Fatalf("ClearTranscodeCache: %v", err)
	}
	if removed != 2 || freed != 300 {
		t.Fatalf("unexpected clear result: removed=%d freed=%d", removed, freed)
	}
	if _, err := os.Stat(tmpFile); err != nil {
		t.Fatalf("expected .tmp. file preserved, err=%v", err)
	}

	after := mgr.GetTranscodeCacheStats()
	if after.FileCount != 0 || after.TotalBytes != 0 {
		t.Fatalf("expected empty stats after clear, got %+v", after)
	}
}
