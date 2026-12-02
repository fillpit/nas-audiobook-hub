package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
)

func newTestConfig(t *testing.T) config.Config {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Config{
		DownloadDir:         filepath.Join(tmp, "downloads"),
		BookDir:             filepath.Join(tmp, "audiobooks"),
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
	origPath := mgr.FindCoverFile(coverID)
	if origPath == "" {
		t.Fatalf("FindCoverFile returned empty for %s", coverID)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/books/book-1/cover?size=100", nil)
	rec := httptest.NewRecorder()
	mgr.ServeCoverFile(rec, req, origPath, coverID, 100, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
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
	ep := &db.Episode{ID: "ep-1", Suffix: "mp3", ContentType: "audio/mpeg", Size: int64(len(payload))}
	areq := httptest.NewRequest(http.MethodGet, "/api/v1/episodes/ep-1/stream", nil)
	areq.Header.Set("Range", "bytes=0-15")
	arec := httptest.NewRecorder()
	mgr.ServeAudioFile(arec, areq, audioPath, ep, StreamOptions{})
	if arec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d", arec.Code)
	}
	if arec.Body.String() != "ABCDEFGHABCDEFGH" {
		t.Fatalf("unexpected range body: %q", arec.Body.String())
	}
}
