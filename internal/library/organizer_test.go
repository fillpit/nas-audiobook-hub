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
	"nas-audiobook-hub/internal/scraper"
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
	rt.PauseUnmatchedScrape = false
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

func enablePauseUnmatched(t *testing.T, store *db.Store) {
	t.Helper()
	rt, err := store.GetRuntimeSettings(context.Background())
	if err != nil {
		t.Fatalf("GetRuntimeSettings: %v", err)
	}
	rt.PauseUnmatchedScrape = true
	if err := store.SaveRuntimeSettings(context.Background(), rt); err != nil {
		t.Fatalf("SaveRuntimeSettings: %v", err)
	}
}

func TestPauseUnmatchedAndManualResolve(t *testing.T) {
	ctx := context.Background()
	mgr, store, cfg := setupTestManager(t, config.TransferModeMove, 0)
	enablePauseUnmatched(t, store)

	bookSrc := filepath.Join(cfg.DownloadDir, "奇怪目录名_123")
	if err := os.MkdirAll(bookSrc, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	ep1 := filepath.Join(bookSrc, "第1集.mp3")
	if err := os.WriteFile(ep1, []byte("ID3payload"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	// 1. First run pauses unmatched folder instead of moving it
	sum1, err := mgr.ProcessDownloads(ctx, nil, false)
	if err != nil || sum1.Processed != 1 || sum1.Paused != 1 {
		t.Fatalf("expected 1 paused, got %+v err=%v", sum1, err)
	}
	if _, err := os.Stat(ep1); err != nil {
		t.Fatalf("paused source file must stay in place: %v", err)
	}
	if _, total, _ := store.ListBooks(ctx, db.BookFilter{}); total != 0 {
		t.Fatalf("expected 0 books archived while paused, got %d", total)
	}

	prev, err := mgr.PreviewDownloadsDetailed(ctx)
	if err != nil || len(prev.ReviewItems) != 1 || len(prev.Items) != 0 {
		t.Fatalf("unexpected preview after pause: %+v err=%v", prev, err)
	}

	logs, _ := store.ListScrapeLogs(ctx, 10)
	if len(logs) == 0 || logs[0].Status != "needs_review" {
		t.Fatalf("expected needs_review log, got %+v", logs)
	}

	// 2. Second run must not re-process unchanged paused folder
	sum2, err := mgr.ProcessDownloads(ctx, nil, false)
	if err != nil || sum2.Processed != 0 || sum2.Paused != 0 {
		t.Fatalf("expected 0 processed on unchanged review item, got %+v err=%v", sum2, err)
	}

	// 3. Modifying source directory invalidates review fingerprint and re-runs
	ep2 := filepath.Join(bookSrc, "第2集.mp3")
	if err := os.WriteFile(ep2, []byte("ID3payload2"), 0o644); err != nil {
		t.Fatalf("write ep2: %v", err)
	}
	sum3, err := mgr.ProcessDownloads(ctx, nil, false)
	if err != nil || sum3.Processed != 1 || sum3.Paused != 1 {
		t.Fatalf("expected re-evaluation after file change, got %+v err=%v", sum3, err)
	}

	// 4. Resolve manually -> archived cleanly and review cleared
	archived, err := mgr.ResolveDownloadManual(ctx, bookSrc, ManualArchiveInput{
		Title:    "正经书名",
		Author:   "某作者",
		Narrator: "某主播",
	})
	if err != nil {
		t.Fatalf("ResolveDownloadManual: %v", err)
	}
	if archived.Title != "正经书名" || archived.RelDir != "某作者/正经书名" {
		t.Fatalf("unexpected archived book: %+v", archived)
	}
	if _, err := os.Stat(bookSrc); !os.IsNotExist(err) {
		t.Fatalf("expected source dir removed after manual archive in move mode")
	}
	prevAfter, _ := mgr.PreviewDownloadsDetailed(ctx)
	if len(prevAfter.ReviewItems) != 0 || len(prevAfter.Items) != 0 {
		t.Fatalf("expected empty preview after resolve, got %+v", prevAfter)
	}

	// 5. Resolve via candidate
	bookSrc2 := filepath.Join(cfg.DownloadDir, "候选匹配目录")
	_ = os.MkdirAll(bookSrc2, 0o755)
	_ = os.WriteFile(filepath.Join(bookSrc2, "01.mp3"), []byte("ID3"), 0o644)
	_, _ = mgr.ProcessDownloads(ctx, nil, false)
	archived2, err := mgr.ResolveDownloadWithCandidate(ctx, bookSrc2, scraper.BookCandidate{
		Source:     "douban",
		Title:      "三体",
		Author:     "刘慈欣",
		Narrator:   "王明军",
		Confidence: 95,
	}, nil)
	if err != nil {
		t.Fatalf("ResolveDownloadWithCandidate: %v", err)
	}
	if archived2.ScrapeStatus != "matched" || archived2.RelDir != "刘慈欣/三体" {
		t.Fatalf("unexpected candidate archive: %+v", archived2)
	}
}

func TestIgnoreAndRetryDownloadReviews(t *testing.T) {
	ctx := context.Background()
	mgr, store, cfg := setupTestManager(t, config.TransferModeMove, 0)
	enablePauseUnmatched(t, store)

	dirA := filepath.Join(cfg.DownloadDir, "待确认A")
	dirB := filepath.Join(cfg.DownloadDir, "待忽略B")
	_ = os.MkdirAll(dirA, 0o755)
	_ = os.MkdirAll(dirB, 0o755)
	_ = os.WriteFile(filepath.Join(dirA, "01.mp3"), []byte("a"), 0o644)
	_ = os.WriteFile(filepath.Join(dirB, "01.mp3"), []byte("b"), 0o644)

	_, _ = mgr.ProcessDownloads(ctx, nil, false)
	if err := mgr.SetDownloadIgnored(ctx, dirB, true); err != nil {
		t.Fatalf("SetDownloadIgnored(true): %v", err)
	}

	prev, _ := mgr.PreviewDownloadsDetailed(ctx)
	if len(prev.ReviewItems) != 1 || len(prev.IgnoredItems) != 1 {
		t.Fatalf("expected 1 review + 1 ignored, got %+v", prev)
	}

	cleared, err := mgr.RetryPendingDownloadReviews(ctx)
	if err != nil || cleared != 1 {
		t.Fatalf("RetryPendingDownloadReviews: cleared=%d err=%v", cleared, err)
	}
	prev2, _ := mgr.PreviewDownloadsDetailed(ctx)
	if len(prev2.Items) != 1 || len(prev2.IgnoredItems) != 1 || len(prev2.ReviewItems) != 0 {
		t.Fatalf("expected pending cleared and ignored kept, got %+v", prev2)
	}

	if err := mgr.SetDownloadIgnored(ctx, dirB, false); err != nil {
		t.Fatalf("SetDownloadIgnored(false): %v", err)
	}
	prev3, _ := mgr.PreviewDownloadsDetailed(ctx)
	if len(prev3.Items) != 2 || len(prev3.IgnoredItems) != 0 {
		t.Fatalf("expected unignored item back in pending list, got %+v", prev3)
	}
}

func TestSeasonSubdirParentInference(t *testing.T) {
	ctx := context.Background()
	mgr, store, cfg := setupTestManager(t, config.TransferModeMove, 0)
	enablePauseUnmatched(t, store)

	nested := filepath.Join(cfg.DownloadDir, "诡秘之主（大斌演播）", "第三季")
	isolated := filepath.Join(cfg.DownloadDir, "第三季")
	_ = os.MkdirAll(nested, 0o755)
	_ = os.MkdirAll(isolated, 0o755)
	_ = os.WriteFile(filepath.Join(nested, "01.mp3"), []byte("1"), 0o644)
	_ = os.WriteFile(filepath.Join(isolated, "01.mp3"), []byte("2"), 0o644)

	prev, err := mgr.PreviewDownloadsDetailed(ctx)
	if err != nil || len(prev.Items) != 2 {
		t.Fatalf("expected 2 items, got %+v err=%v", prev, err)
	}
	bySrc := map[string]DownloadBookPreview{}
	for _, it := range prev.Items {
		bySrc[it.SrcDir] = it
	}
	if bySrc[nested].GuessTitle != "诡秘之主 第三季" || bySrc[nested].GuessNarrator != "大斌" {
		t.Fatalf("unexpected nested season guess: %+v", bySrc[nested])
	}

	_, _ = mgr.ProcessDownloads(ctx, nil, false)
	prev2, _ := mgr.PreviewDownloadsDetailed(ctx)
	if len(prev2.ReviewItems) != 2 {
		t.Fatalf("expected both in reviewItems, got %+v", prev2)
	}
	for _, r := range prev2.ReviewItems {
		if r.SrcDir == isolated && r.Reason != "目录名为通用分季/分部名称，缺少主书名，请人工确认" {
			t.Fatalf("expected generic season reason for isolated dir, got %q", r.Reason)
		}
	}
}

func TestRelocateBookDirOnEditAndScrape(t *testing.T) {
	ctx := context.Background()
	mgr, store, cfg := setupTestManager(t, config.TransferModeMove, 0)

	// Archive a book with dirty folder name
	bookSrc := filepath.Join(cfg.DownloadDir, "明朝那些事儿.dirty.name")
	_ = os.MkdirAll(bookSrc, 0o755)
	_ = os.WriteFile(filepath.Join(bookSrc, "第1集.mp3"), []byte("ID3-data"), 0o644)
	if _, err := mgr.ProcessDownloads(ctx, nil, true); err != nil {
		t.Fatalf("ProcessDownloads: %v", err)
	}

	books, _, _ := store.ListBooks(ctx, db.BookFilter{})
	if len(books) != 1 {
		t.Fatalf("expected 1 book, got %d", len(books))
	}
	orig := books[0]
	epsOrig, _, _ := store.ListEpisodes(ctx, orig.ID, db.EpisodeQuery{Order: "asc"})
	pos := 12.5
	if _, err := store.UpsertProgress(ctx, db.ProgressUpdateInput{
		Username:           "admin",
		BookID:             orig.ID,
		EpisodeID:          epsOrig[0].ID,
		EpisodePositionSec: &pos,
	}); err != nil {
		t.Fatalf("UpsertProgress: %v", err)
	}

	// Apply scrape with renameDir=true
	relocated, err := mgr.ApplyBookScrape(ctx, orig.ID, scraper.BookCandidate{
		Source:     "douban",
		Title:      "明朝那些事儿",
		Author:     "当年明月",
		Narrator:   "王更新",
		Confidence: 98,
	}, nil, true)
	if err != nil {
		t.Fatalf("ApplyBookScrape(renameDir=true): %v", err)
	}
	if relocated.ID != orig.ID {
		t.Fatalf("book ID must stay unchanged: got %s want %s", relocated.ID, orig.ID)
	}
	if relocated.RelDir != "当年明月/明朝那些事儿" {
		t.Fatalf("unexpected relocated relDir: %s", relocated.RelDir)
	}
	if _, err := os.Stat(filepath.Join(cfg.BookDir, "当年明月", "明朝那些事儿", epsOrig[0].FileName)); err != nil {
		t.Fatalf("expected moved episode file at new path: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.BookDir, filepath.FromSlash(orig.RelDir))); !os.IsNotExist(err) {
		t.Fatalf("expected old book dir removed")
	}

	epsNew, _, _ := store.ListEpisodes(ctx, orig.ID, db.EpisodeQuery{Order: "asc"})
	if epsNew[0].ID != epsOrig[0].ID || epsNew[0].RelPath != "当年明月/明朝那些事儿/"+epsOrig[0].FileName {
		t.Fatalf("unexpected relocated episode: %+v", epsNew[0])
	}
	if pr, _ := store.GetProgress(ctx, "admin", orig.ID); pr == nil || pr.EpisodePositionSec != 12.5 {
		t.Fatalf("expected playback progress preserved, got %+v", pr)
	}

	// Edge case: nested destination inside source (e.g. BOOK_DIR/未知作者 -> BOOK_DIR/未知作者/某书)
	nestedDir := filepath.Join(cfg.BookDir, "未知作者")
	_ = os.MkdirAll(nestedDir, 0o755)
	_ = os.WriteFile(filepath.Join(nestedDir, "01 - 第一集.mp3"), []byte("ID3-nested"), 0o644)
	if _, err := mgr.ScanBookLibrary(ctx); err != nil {
		t.Fatalf("ScanBookLibrary: %v", err)
	}
	nestedBook, err := store.GetBookByRelDir(ctx, "未知作者")
	if err != nil || nestedBook == nil {
		t.Fatalf("expected nested book at relDir=未知作者, err=%v", err)
	}
	nestedBook.Title = "某新书"
	nestedBook.Author = "未知作者"
	_ = store.UpdateBookMetadata(ctx, *nestedBook)
	movedNested, err := mgr.RelocateBookDir(ctx, nestedBook.ID)
	if err != nil {
		t.Fatalf("RelocateBookDir nested: %v", err)
	}
	if movedNested.RelDir != "未知作者/某新书" {
		t.Fatalf("unexpected nested relocated relDir: %s", movedNested.RelDir)
	}
	if _, err := os.Stat(filepath.Join(cfg.BookDir, "未知作者", "某新书", "01 - 第一集.mp3")); err != nil {
		t.Fatalf("expected nested relocated episode on disk: %v", err)
	}
}
