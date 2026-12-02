package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/media"
)

func setupTestManager(t *testing.T, transferMode string, settleSec int) (*Manager, *db.Store, config.Config) {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Config{
		Port:         "4534",
		DownloadDir:  filepath.Join(tmp, "downloads"),
		DownloadDirs: []string{filepath.Join(tmp, "downloads")},
		TransferMode: transferMode,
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
	t.Cleanup(func() { _ = store.Close() })

	rt, _ := store.GetRuntimeSettings(context.Background())
	rt.DirSettleSec = settleSec
	rt.TransferMode = transferMode
	if err := store.SaveRuntimeSettings(context.Background(), rt); err != nil {
		t.Fatalf("SaveRuntimeSettings: %v", err)
	}

	mgr := &Manager{
		Cfg:   cfg,
		Store: store,
		Media: media.NewManager(cfg),
	}
	return mgr, store, cfg
}

func TestSettleDebounceAndOrganizeMoveAndTrash(t *testing.T) {
	ctx := context.Background()
	mgr, store, cfg := setupTestManager(t, config.TransferModeMove, 60)

	bookSrc := filepath.Join(cfg.DownloadDir, "【喜马拉雅】三体（王明军演播）")
	if err := os.MkdirAll(bookSrc, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f10 := filepath.Join(bookSrc, "第10集 幽灵倒计时.mp3")
	f2 := filepath.Join(bookSrc, "第2集 农场主假说.mp3")
	f1 := filepath.Join(bookSrc, "第1集 科学边界.mp3")
	for _, f := range []string{f10, f2, f1} {
		if err := os.WriteFile(f, []byte("ID3dummy-audio-frame"), 0o644); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}
	// Valid PNG cover in download folder
	fakePNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0, 0, 0, 0x0D, 'I', 'H', 'D', 'R'}
	_ = os.WriteFile(filepath.Join(bookSrc, "cover.png"), fakePNG, 0o644)

	// 1. Files are fresh -> settle debounce must skip
	sum1, err := mgr.ProcessDownloads(ctx, nil, true)
	if err != nil {
		t.Fatalf("ProcessDownloads (settling): %v", err)
	}
	if sum1.Processed != 0 || sum1.Skipped != 1 {
		t.Fatalf("expected 0 processed & 1 skipped during settle, got %+v", sum1)
	}

	// 2. Age file mtimes beyond settle window -> organize should proceed
	oldTime := time.Now().Add(-5 * time.Minute)
	for _, f := range []string{f10, f2, f1, filepath.Join(bookSrc, "cover.png")} {
		_ = os.Chtimes(f, oldTime, oldTime)
	}

	sum2, err := mgr.ProcessDownloads(ctx, nil, true)
	if err != nil {
		t.Fatalf("ProcessDownloads (settled): %v", err)
	}
	if sum2.Processed != 1 {
		t.Fatalf("expected 1 processed book, got %+v", sum2)
	}

	// Verify source directory was cleaned up in move mode
	if _, err := os.Stat(bookSrc); !os.IsNotExist(err) {
		t.Fatalf("expected source dir removed in move mode")
	}

	books, total, err := store.ListBooks(ctx, db.BookFilter{})
	if err != nil || total != 1 {
		t.Fatalf("expected 1 book in db, got total=%d err=%v", total, err)
	}
	b := books[0]
	if b.Title != "三体" || b.Narrator != "王明军" {
		t.Fatalf("unexpected parsed metadata: title=%q narrator=%q", b.Title, b.Narrator)
	}

	eps, epTotal, err := store.ListEpisodes(ctx, b.ID, db.EpisodeQuery{Order: "asc"})
	if err != nil || epTotal != 3 {
		t.Fatalf("expected 3 episodes, got %d err=%v", epTotal, err)
	}
	if eps[0].FileName != "01 - 第1集 科学边界.mp3" ||
		eps[1].FileName != "02 - 第2集 农场主假说.mp3" ||
		eps[2].FileName != "03 - 第10集 幽灵倒计时.mp3" {
		t.Fatalf("unexpected sorted filenames: %s | %s | %s", eps[0].FileName, eps[1].FileName, eps[2].FileName)
	}

	// Verify metadata.json exists on disk
	meta, err := ReadBookMetadata(filepath.Join(cfg.BookDir, filepath.FromSlash(b.RelDir)))
	if err != nil || meta.Title != "三体" {
		t.Fatalf("ReadBookMetadata failed: %v %+v", err, meta)
	}

	// 3. Trash and restore
	moved, err := mgr.MoveBooksToTrash(ctx, []string{b.ID})
	if err != nil || moved != 1 {
		t.Fatalf("MoveBooksToTrash: moved=%d err=%v", moved, err)
	}
	if _, err := os.Stat(filepath.Join(cfg.TrashDir(), b.ID, "metadata.json")); err != nil {
		t.Fatalf("expected trashed metadata.json: %v", err)
	}

	restored, err := mgr.RestoreBooksFromTrash(ctx, []string{b.ID})
	if err != nil || restored != 1 {
		t.Fatalf("RestoreBooksFromTrash: restored=%d err=%v", restored, err)
	}
	restoredBook, _ := store.GetBookByID(ctx, b.ID)
	if restoredBook == nil || restoredBook.Status != "active" {
		t.Fatalf("expected restored active book, got %+v", restoredBook)
	}
	if _, err := os.Stat(filepath.Join(cfg.BookDir, filepath.FromSlash(restoredBook.RelDir), "01 - 第1集 科学边界.mp3")); err != nil {
		t.Fatalf("expected restored episode file on disk: %v", err)
	}
}

func TestCopyModePreservesSourceAndDeduplicates(t *testing.T) {
	ctx := context.Background()
	mgr, _, cfg := setupTestManager(t, config.TransferModeCopy, 0)

	bookSrc := filepath.Join(cfg.DownloadDir, "鬼吹灯-周建龙")
	if err := os.MkdirAll(bookSrc, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	srcFile := filepath.Join(bookSrc, "第1集.m4a")
	if err := os.WriteFile(srcFile, []byte("m4a-payload"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	sum1, err := mgr.ProcessDownloads(ctx, nil, true)
	if err != nil || sum1.Processed != 1 {
		t.Fatalf("first copy organize failed: %+v err=%v", sum1, err)
	}
	if _, err := os.Stat(srcFile); err != nil {
		t.Fatalf("copy mode must preserve source file: %v", err)
	}

	// Second run must skip due to processed_downloads fingerprint
	sum2, err := mgr.ProcessDownloads(ctx, nil, true)
	if err != nil || sum2.Processed != 0 || sum2.Skipped != 1 {
		t.Fatalf("expected copy dedup skip, got %+v err=%v", sum2, err)
	}
}
