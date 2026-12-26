package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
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
	if archived.Title != "正经书名" || archived.RelDir != "某主播/正经书名" {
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
	if archived2.ScrapeStatus != "matched" || archived2.RelDir != "王明军/三体" {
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
	if err := store.SaveBookProgress(ctx, db.PlaybackProgress{
		Username:           "admin",
		BookID:             orig.ID,
		CurrentEpisodeID:   epsOrig[0].ID,
		EpisodePositionSec: 12.5,
		TotalPositionSec:   12.5,
		PlaybackSpeed:      1.0,
	}); err != nil {
		t.Fatalf("SaveBookProgress: %v", err)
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
	if relocated.RelDir != "王更新/明朝那些事儿" {
		t.Fatalf("unexpected relocated relDir: %s", relocated.RelDir)
	}
	if _, err := os.Stat(filepath.Join(cfg.BookDir, "王更新", "明朝那些事儿", epsOrig[0].FileName)); err != nil {
		t.Fatalf("expected moved episode file at new path: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.BookDir, filepath.FromSlash(orig.RelDir))); !os.IsNotExist(err) {
		t.Fatalf("expected old book dir removed")
	}

	epsNew, _, _ := store.ListEpisodes(ctx, orig.ID, db.EpisodeQuery{Order: "asc"})
	if epsNew[0].ID != epsOrig[0].ID || epsNew[0].RelPath != "王更新/明朝那些事儿/"+epsOrig[0].FileName {
		t.Fatalf("unexpected relocated episode: %+v", epsNew[0])
	}
	if pr, _ := store.GetProgress(ctx, "admin", orig.ID); pr == nil || pr.EpisodePositionSec != 12.5 {
		t.Fatalf("expected playback progress preserved, got %+v", pr)
	}

	// Edge case: nested destination inside source (e.g. BOOK_DIR/未知演播者 -> BOOK_DIR/未知演播者/某新书)
	nestedDir := filepath.Join(cfg.BookDir, "未知演播者")
	_ = os.MkdirAll(nestedDir, 0o755)
	_ = os.WriteFile(filepath.Join(nestedDir, "01 - 第一集.mp3"), []byte("ID3-nested"), 0o644)
	if _, err := mgr.ScanBookLibrary(ctx); err != nil {
		t.Fatalf("ScanBookLibrary: %v", err)
	}
	nestedBook, err := store.GetBookByRelDir(ctx, "未知演播者")
	if err != nil || nestedBook == nil {
		t.Fatalf("expected nested book at relDir=未知演播者, err=%v", err)
	}
	nestedBook.Title = "某新书"
	nestedBook.Author = "未知作者"
	nestedBook.Narrator = ""
	_ = store.UpdateBookMetadata(ctx, *nestedBook)
	movedNested, err := mgr.RelocateBookDir(ctx, nestedBook.ID)
	if err != nil {
		t.Fatalf("RelocateBookDir nested: %v", err)
	}
	if movedNested.RelDir != "未知演播者/某新书" {
		t.Fatalf("unexpected nested relocated relDir: %s", movedNested.RelDir)
	}
	if _, err := os.Stat(filepath.Join(cfg.BookDir, "未知演播者", "某新书", "01 - 第一集.mp3")); err != nil {
		t.Fatalf("expected nested relocated episode on disk: %v", err)
	}
}

func TestBookDirGroupingFallback(t *testing.T) {
	ctx := context.Background()
	mgr, _, cfg := setupTestManager(t, config.TransferModeMove, 0)

	// 1. Narrator present -> Narrator/Title (even if Author is also provided)
	src1 := filepath.Join(cfg.DownloadDir, "dl1")
	_ = os.MkdirAll(src1, 0o755)
	_ = os.WriteFile(filepath.Join(src1, "01.mp3"), []byte("1"), 0o644)
	b1, err := mgr.ResolveDownloadManual(ctx, src1, ManualArchiveInput{
		Title:    "雪中悍刀行",
		Author:   "烽火戏诸侯",
		Narrator: "大斌",
	})
	if err != nil {
		t.Fatalf("ResolveDownloadManual 1: %v", err)
	}
	if b1.RelDir != "大斌/雪中悍刀行" {
		t.Fatalf("expected 大斌/雪中悍刀行, got %s", b1.RelDir)
	}

	// 2. Same book title, different narrator -> isolated folder, no overwrite
	src2 := filepath.Join(cfg.DownloadDir, "dl2")
	_ = os.MkdirAll(src2, 0o755)
	_ = os.WriteFile(filepath.Join(src2, "01.mp3"), []byte("2"), 0o644)
	b2, err := mgr.ResolveDownloadManual(ctx, src2, ManualArchiveInput{
		Title:    "雪中悍刀行",
		Author:   "烽火戏诸侯",
		Narrator: "桑梓",
	})
	if err != nil {
		t.Fatalf("ResolveDownloadManual 2: %v", err)
	}
	if b2.RelDir != "桑梓/雪中悍刀行" {
		t.Fatalf("expected 桑梓/雪中悍刀行, got %s", b2.RelDir)
	}
	if _, err := os.Stat(filepath.Join(cfg.BookDir, "大斌", "雪中悍刀行", "01 - 01.mp3")); err != nil {
		t.Fatalf("expected first narrator dir intact: %v", err)
	}

	// 3. Narrator empty, Author present -> Author/Title
	src3 := filepath.Join(cfg.DownloadDir, "dl3")
	_ = os.MkdirAll(src3, 0o755)
	_ = os.WriteFile(filepath.Join(src3, "01.mp3"), []byte("3"), 0o644)
	b3, err := mgr.ResolveDownloadManual(ctx, src3, ManualArchiveInput{
		Title:  "活着",
		Author: "余华",
	})
	if err != nil {
		t.Fatalf("ResolveDownloadManual 3: %v", err)
	}
	if b3.RelDir != "余华/活着" {
		t.Fatalf("expected 余华/活着, got %s", b3.RelDir)
	}

	// 4. Both Narrator and Author empty -> 未知演播者/Title
	src4 := filepath.Join(cfg.DownloadDir, "dl4")
	_ = os.MkdirAll(src4, 0o755)
	_ = os.WriteFile(filepath.Join(src4, "01.mp3"), []byte("4"), 0o644)
	b4, err := mgr.ResolveDownloadManual(ctx, src4, ManualArchiveInput{
		Title: "神秘录音",
	})
	if err != nil {
		t.Fatalf("ResolveDownloadManual 4: %v", err)
	}
	if b4.RelDir != "未知演播者/神秘录音" {
		t.Fatalf("expected 未知演播者/神秘录音, got %s", b4.RelDir)
	}
}

func TestArchiveOverwriteReplacesDirAndMovesOldToTrashAndPreservesProgress(t *testing.T) {
	ctx := context.Background()
	mgr, store, cfg := setupTestManager(t, config.TransferModeMove, 0)

	// 1. Archive initial version (2 episodes)
	srcOld := filepath.Join(cfg.DownloadDir, "三体_v1")
	_ = os.MkdirAll(srcOld, 0o755)
	_ = os.WriteFile(filepath.Join(srcOld, "第1集 旧版1.mp3"), []byte("old-1"), 0o644)
	_ = os.WriteFile(filepath.Join(srcOld, "第2集 旧版2.mp3"), []byte("old-2"), 0o644)

	oldBook, err := mgr.ResolveDownloadManual(ctx, srcOld, ManualArchiveInput{
		Title:    "三体",
		Author:   "刘慈欣",
		Narrator: "王明军",
	})
	if err != nil {
		t.Fatalf("initial archive: %v", err)
	}
	if oldBook.RelDir != "王明军/三体" {
		t.Fatalf("unexpected relDir: %s", oldBook.RelDir)
	}
	epsOld, _, _ := store.ListEpisodes(ctx, oldBook.ID, db.EpisodeQuery{Order: "asc"})
	if err := store.SaveBookProgress(ctx, db.PlaybackProgress{
		Username:           "admin",
		BookID:             oldBook.ID,
		CurrentEpisodeID:   epsOld[0].ID,
		EpisodePositionSec: 33.5,
		TotalPositionSec:   33.5,
		PlaybackSpeed:      1.0,
	}); err != nil {
		t.Fatalf("SaveBookProgress: %v", err)
	}

	// 2. Archive new version with same narrator & title (1 m4a episode)
	srcNew := filepath.Join(cfg.DownloadDir, "三体_v2")
	_ = os.MkdirAll(srcNew, 0o755)
	_ = os.WriteFile(filepath.Join(srcNew, "第1集 高清新版.m4a"), []byte("new-m4a-payload"), 0o644)

	newBook, err := mgr.ResolveDownloadManual(ctx, srcNew, ManualArchiveInput{
		Title:    "三体",
		Author:   "刘慈欣",
		Narrator: "王明军",
	})
	if err != nil {
		t.Fatalf("overwrite archive: %v", err)
	}
	if newBook.ID != oldBook.ID {
		t.Fatalf("expected book ID preserved on overwrite: got %s want %s", newBook.ID, oldBook.ID)
	}
	if newBook.RelDir != "王明军/三体" {
		t.Fatalf("expected exact target path without (2), got %s", newBook.RelDir)
	}
	if _, err := os.Stat(filepath.Join(cfg.BookDir, "王明军", "三体 (2)")); !os.IsNotExist(err) {
		t.Fatalf("must not create (2) sibling directory")
	}

	// Old files must not remain in active directory
	targetAbs := filepath.Join(cfg.BookDir, "王明军", "三体")
	if _, err := os.Stat(filepath.Join(targetAbs, "01 - 第1集 旧版1.mp3")); !os.IsNotExist(err) {
		t.Fatalf("expected old episode removed from active dir")
	}
	if _, err := os.Stat(filepath.Join(targetAbs, "01 - 第1集 高清新版.m4a")); err != nil {
		t.Fatalf("expected new episode at target dir: %v", err)
	}

	// Playback progress preserved on active book
	if pr, _ := store.GetProgress(ctx, "admin", newBook.ID); pr == nil || pr.EpisodePositionSec != 33.5 {
		t.Fatalf("expected playback progress preserved, got %+v", pr)
	}

	// Old version moved to trash and visible in trashed books list
	trashed, err := store.ListTrashedBooks(ctx)
	if err != nil || len(trashed) != 1 {
		t.Fatalf("expected 1 trashed snapshot, got len=%d err=%v", len(trashed), err)
	}
	if trashed[0].OriginalRelDir != "王明军/三体" || trashed[0].EpisodeCount != 2 {
		t.Fatalf("unexpected trashed snapshot metadata: %+v", trashed[0])
	}
	trashAbs := filepath.Join(cfg.BookDir, filepath.FromSlash(trashed[0].RelDir))
	if _, err := os.Stat(filepath.Join(trashAbs, "01 - 第1集 旧版1.mp3")); err != nil {
		t.Fatalf("expected old audio backed up in trash: %v", err)
	}

	// EmptyTrash cleans up trashed snapshot and disk backup
	purged, err := mgr.EmptyTrash(ctx)
	if err != nil || purged != 1 {
		t.Fatalf("EmptyTrash: purged=%d err=%v", purged, err)
	}
	if _, err := os.Stat(trashAbs); !os.IsNotExist(err) {
		t.Fatalf("expected trash backup removed after EmptyTrash")
	}
}

func TestArchiveOverwriteUntrackedFileOrDir(t *testing.T) {
	ctx := context.Background()
	mgr, _, cfg := setupTestManager(t, config.TransferModeMove, 0)

	// 1. Target is an untracked non-empty directory
	untrackedDir := filepath.Join(cfg.BookDir, "主播甲", "占位目录书")
	_ = os.MkdirAll(untrackedDir, 0o755)
	_ = os.WriteFile(filepath.Join(untrackedDir, "legacy.txt"), []byte("old-junk"), 0o644)

	src1 := filepath.Join(cfg.DownloadDir, "dl_untracked_dir")
	_ = os.MkdirAll(src1, 0o755)
	_ = os.WriteFile(filepath.Join(src1, "01.mp3"), []byte("audio-1"), 0o644)

	b1, err := mgr.ResolveDownloadManual(ctx, src1, ManualArchiveInput{
		Title:    "占位目录书",
		Narrator: "主播甲",
	})
	if err != nil {
		t.Fatalf("overwrite untracked dir: %v", err)
	}
	if b1.RelDir != "主播甲/占位目录书" {
		t.Fatalf("unexpected relDir: %s", b1.RelDir)
	}
	if _, err := os.Stat(filepath.Join(untrackedDir, "legacy.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected untracked legacy file replaced")
	}
	if _, err := os.Stat(filepath.Join(untrackedDir, "01 - 01.mp3")); err != nil {
		t.Fatalf("expected new audio in target dir: %v", err)
	}

	// Untracked backup moved to .trash/replaced-untracked-* and EmptyTrash cleans it up
	trashEntries, _ := os.ReadDir(cfg.TrashDir())
	if len(trashEntries) != 1 {
		t.Fatalf("expected 1 replaced-untracked entry in .trash, got %d", len(trashEntries))
	}
	if _, err := mgr.EmptyTrash(ctx); err != nil {
		t.Fatalf("EmptyTrash untracked: %v", err)
	}
	trashAfter, _ := os.ReadDir(cfg.TrashDir())
	if len(trashAfter) != 0 {
		t.Fatalf("expected .trash empty after EmptyTrash, got %d", len(trashAfter))
	}

	// 2. Target is an untracked regular file
	untrackedFile := filepath.Join(cfg.BookDir, "主播乙", "同名文件书")
	_ = os.MkdirAll(filepath.Dir(untrackedFile), 0o755)
	_ = os.WriteFile(untrackedFile, []byte("stray-file"), 0o644)

	src2 := filepath.Join(cfg.DownloadDir, "dl_untracked_file")
	_ = os.MkdirAll(src2, 0o755)
	_ = os.WriteFile(filepath.Join(src2, "01.mp3"), []byte("audio-2"), 0o644)

	b2, err := mgr.ResolveDownloadManual(ctx, src2, ManualArchiveInput{
		Title:    "同名文件书",
		Narrator: "主播乙",
	})
	if err != nil {
		t.Fatalf("overwrite untracked file: %v", err)
	}
	if b2.RelDir != "主播乙/同名文件书" {
		t.Fatalf("unexpected relDir: %s", b2.RelDir)
	}
	if _, err := os.Stat(filepath.Join(untrackedFile, "01 - 01.mp3")); err != nil {
		t.Fatalf("expected directory created over stray file: %v", err)
	}
	_, _ = mgr.EmptyTrash(ctx)

	// 3. Target is an empty directory -> replaced cleanly without creating trash entry
	emptyDir := filepath.Join(cfg.BookDir, "主播丙", "空壳目录")
	_ = os.MkdirAll(emptyDir, 0o755)
	src3 := filepath.Join(cfg.DownloadDir, "dl_empty_dir")
	_ = os.MkdirAll(src3, 0o755)
	_ = os.WriteFile(filepath.Join(src3, "01.mp3"), []byte("audio-3"), 0o644)

	b3, err := mgr.ResolveDownloadManual(ctx, src3, ManualArchiveInput{
		Title:    "空壳目录",
		Narrator: "主播丙",
	})
	if err != nil {
		t.Fatalf("overwrite empty dir: %v", err)
	}
	if b3.RelDir != "主播丙/空壳目录" {
		t.Fatalf("unexpected relDir: %s", b3.RelDir)
	}
	trashEmptyCheck, _ := os.ReadDir(cfg.TrashDir())
	if len(trashEmptyCheck) != 0 {
		t.Fatalf("expected empty target dir not to pollute .trash, got %d entries", len(trashEmptyCheck))
	}
}

func TestRelocateBookDirOverwriteExistingBookToTrash(t *testing.T) {
	ctx := context.Background()
	mgr, store, cfg := setupTestManager(t, config.TransferModeMove, 0)

	// Archive Book A at 目标主播/目标书名
	srcA := filepath.Join(cfg.DownloadDir, "bookA")
	_ = os.MkdirAll(srcA, 0o755)
	_ = os.WriteFile(filepath.Join(srcA, "01.mp3"), []byte("old-book-A"), 0o644)
	bookA, err := mgr.ResolveDownloadManual(ctx, srcA, ManualArchiveInput{
		Title:    "目标书名",
		Narrator: "目标主播",
	})
	if err != nil {
		t.Fatalf("archive A: %v", err)
	}

	// Archive Book B at 临时主播/临时书名
	srcB := filepath.Join(cfg.DownloadDir, "bookB")
	_ = os.MkdirAll(srcB, 0o755)
	_ = os.WriteFile(filepath.Join(srcB, "01.mp3"), []byte("new-book-B"), 0o644)
	bookB, err := mgr.ResolveDownloadManual(ctx, srcB, ManualArchiveInput{
		Title:    "临时书名",
		Narrator: "临时主播",
	})
	if err != nil {
		t.Fatalf("archive B: %v", err)
	}

	// Relocate Book B onto 目标主播/目标书名 -> overwrites Book A and moves Book A to trash
	relocatedB, err := mgr.ApplyBookScrape(ctx, bookB.ID, scraper.BookCandidate{
		Source:     "douban",
		Title:      "目标书名",
		Narrator:   "目标主播",
		Confidence: 99,
	}, nil, true)
	if err != nil {
		t.Fatalf("ApplyBookScrape overwrite relocate: %v", err)
	}
	if relocatedB.RelDir != "目标主播/目标书名" || relocatedB.ID != bookB.ID {
		t.Fatalf("unexpected relocated bookB: %+v", relocatedB)
	}

	data, err := os.ReadFile(filepath.Join(cfg.BookDir, "目标主播", "目标书名", "01 - 01.mp3"))
	if err != nil || string(data) != "new-book-B" {
		t.Fatalf("expected Book B payload at target path, got %q err=%v", string(data), err)
	}

	trashedA, err := store.GetBookByID(ctx, bookA.ID)
	if err != nil || trashedA == nil || trashedA.Status != "trashed" {
		t.Fatalf("expected Book A trashed, got %+v err=%v", trashedA, err)
	}
	if trashedA.OriginalRelDir != "目标主播/目标书名" {
		t.Fatalf("unexpected Book A OriginalRelDir: %s", trashedA.OriginalRelDir)
	}

	// Restore Book A -> collision-safe sibling (2)
	restored, err := mgr.RestoreBooksFromTrash(ctx, []string{bookA.ID})
	if err != nil || restored != 1 {
		t.Fatalf("RestoreBooksFromTrash: restored=%d err=%v", restored, err)
	}
	restoredA, _ := store.GetBookByID(ctx, bookA.ID)
	if restoredA == nil || restoredA.Status != "active" || restoredA.RelDir == "目标主播/目标书名" {
		t.Fatalf("expected Book A restored to non-colliding sibling, got %+v", restoredA)
	}
}

func TestScannerInfersNarratorOnlyWithoutMetadata(t *testing.T) {
	ctx := context.Background()
	mgr, store, cfg := setupTestManager(t, config.TransferModeMove, 0)

	// 1. Folder without metadata.json -> parent dir inferred as Narrator
	noMetaDir := filepath.Join(cfg.BookDir, "桑梓", "手工导入书")
	_ = os.MkdirAll(noMetaDir, 0o755)
	_ = os.WriteFile(filepath.Join(noMetaDir, "01 - 第一集.mp3"), []byte("a"), 0o644)

	// 2. Legacy folder with metadata.json (authors only, no narrators) -> must NOT overwrite narrator with author parent dir
	legacyDir := filepath.Join(cfg.BookDir, "余华", "活着")
	_ = os.MkdirAll(legacyDir, 0o755)
	_ = os.WriteFile(filepath.Join(legacyDir, "01 - 第一集.mp3"), []byte("b"), 0o644)
	if err := writeBookMetadata(legacyDir, db.Book{
		Title:  "活着",
		Author: "余华",
	}); err != nil {
		t.Fatalf("writeBookMetadata: %v", err)
	}

	sum, err := mgr.ScanBookLibrary(ctx)
	if err != nil || sum.Added != 2 {
		t.Fatalf("ScanBookLibrary: sum=%+v err=%v", sum, err)
	}

	b1, _ := store.GetBookByRelDir(ctx, "桑梓/手工导入书")
	if b1 == nil || b1.Narrator != "桑梓" {
		t.Fatalf("expected narrator inferred as 桑梓 when metadata.json absent, got %+v", b1)
	}
	b2, _ := store.GetBookByRelDir(ctx, "余华/活着")
	if b2 == nil || b2.Author != "余华" || b2.Narrator != "" {
		t.Fatalf("expected metadata.json respected without parent narrator pollution, got %+v", b2)
	}
}

func TestUpdateBookMetadataAndPlaybackPrefs(t *testing.T) {
	ctx := context.Background()
	mgr, store, cfg := setupTestManager(t, config.TransferModeMove, 0)

	// 1. Missing book returns ErrBookNotFound
	if _, err := mgr.UpdateBookMetadata(ctx, "missing", BookMetadataUpdate{Title: "X"}); !errors.Is(err, ErrBookNotFound) {
		t.Fatalf("expected ErrBookNotFound from UpdateBookMetadata, got %v", err)
	}
	if _, err := mgr.UpdateBookPlaybackPrefs(ctx, "missing", 10, 5); !errors.Is(err, ErrBookNotFound) {
		t.Fatalf("expected ErrBookNotFound from UpdateBookPlaybackPrefs, got %v", err)
	}

	// Seed active book with real folder
	relDir := "演播A/旧书名"
	bookDir := filepath.Join(cfg.BookDir, filepath.FromSlash(relDir))
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(bookDir, "01.mp3"), []byte("audio"), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	if err := store.UpsertBookWithEpisodes(ctx, db.Book{
		ID: "bk-meta-1", Title: "旧书名", Author: "原作者", Narrator: "演播A",
		RelDir: relDir, Status: "active", EpisodeCount: 1, TotalDuration: 60,
	}, []db.Episode{
		{ID: "ep-meta-1", BookID: "bk-meta-1", IndexNum: 1, Title: "01", FileName: "01.mp3", RelPath: relDir + "/01.mp3", Duration: 60},
	}); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}

	// 2. Empty author defaults to 未知作者, manual status/source applied, renameDir relocates folder
	intro, outro := 15, 20
	updated, err := mgr.UpdateBookMetadata(ctx, "bk-meta-1", BookMetadataUpdate{
		Title:        "新书名",
		Author:       "   ",
		Narrator:     "演播B",
		SkipIntroSec: &intro,
		SkipOutroSec: &outro,
		RenameDir:    true,
	})
	if err != nil {
		t.Fatalf("UpdateBookMetadata: %v", err)
	}
	if updated.Title != "新书名" || updated.Author != "未知作者" || updated.Narrator != "演播B" ||
		updated.ScrapeStatus != "manual" || updated.ScrapeSource != "manual" ||
		updated.SkipIntroSec != 15 || updated.SkipOutroSec != 20 {
		t.Fatalf("unexpected updated book: %+v", updated)
	}
	if updated.RelDir != "演播B/新书名" {
		t.Fatalf("expected relocated relDir 演播B/新书名, got %s", updated.RelDir)
	}
	newDir := filepath.Join(cfg.BookDir, filepath.FromSlash(updated.RelDir))
	meta, err := ReadBookMetadata(newDir)
	if err != nil || meta.Title != "新书名" || meta.StoryHub == nil || meta.StoryHub.SkipIntroSec != 15 || meta.StoryHub.SkipOutroSec != 20 {
		t.Fatalf("unexpected metadata.json after UpdateBookMetadata: meta=%+v err=%v", meta, err)
	}

	// 3. Playback prefs clamps negative values to 0 and updates metadata.json
	prefsBook, err := mgr.UpdateBookPlaybackPrefs(ctx, "bk-meta-1", -5, 33)
	if err != nil {
		t.Fatalf("UpdateBookPlaybackPrefs: %v", err)
	}
	if prefsBook.SkipIntroSec != 0 || prefsBook.SkipOutroSec != 33 {
		t.Fatalf("unexpected prefs: intro=%d outro=%d", prefsBook.SkipIntroSec, prefsBook.SkipOutroSec)
	}
	meta2, err := ReadBookMetadata(newDir)
	if err != nil || meta2.StoryHub == nil || meta2.StoryHub.SkipIntroSec != 0 || meta2.StoryHub.SkipOutroSec != 33 {
		t.Fatalf("unexpected metadata.json after prefs update: meta=%+v err=%v", meta2, err)
	}

	// 4. Playback prefs succeeds best-effort when disk folder is unavailable (read-only/missing BOOK_DIR)
	if err := os.RemoveAll(newDir); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	prefsBook2, err := mgr.UpdateBookPlaybackPrefs(ctx, "bk-meta-1", 8, 12)
	if err != nil {
		t.Fatalf("expected best-effort DB update even when metadata.json fails, got %v", err)
	}
	if prefsBook2.SkipIntroSec != 8 || prefsBook2.SkipOutroSec != 12 {
		t.Fatalf("unexpected prefsBook2: %+v", prefsBook2)
	}
}

func TestConcurrentBookMutationsUnderLock(t *testing.T) {
	ctx := context.Background()
	mgr, store, cfg := setupTestManager(t, config.TransferModeMove, 0)

	relDir := "并发主播/并发书"
	bookDir := filepath.Join(cfg.BookDir, filepath.FromSlash(relDir))
	if err := os.MkdirAll(bookDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(bookDir, "01.mp3"), []byte("audio"), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	if err := store.UpsertBookWithEpisodes(ctx, db.Book{
		ID: "bk-conc-1", Title: "并发书", Author: "作者C", Narrator: "并发主播",
		RelDir: relDir, Status: "active", EpisodeCount: 1, TotalDuration: 60,
	}, []db.Episode{
		{ID: "ep-conc-1", BookID: "bk-conc-1", IndexNum: 1, Title: "01", FileName: "01.mp3", RelPath: relDir + "/01.mp3", Duration: 60},
	}); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}

	// Minimal valid PNG bytes
	pngBytes := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde,
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 40)
	for i := 0; i < 8; i++ {
		idx := i
		wg.Add(4)
		go func() {
			defer wg.Done()
			intro := idx * 2
			_, err := mgr.UpdateBookMetadata(ctx, "bk-conc-1", BookMetadataUpdate{
				Title:        fmt.Sprintf("并发书-%d", idx%2),
				Author:       "作者C",
				Narrator:     fmt.Sprintf("主播-%d", idx%2),
				SkipIntroSec: &intro,
				RenameDir:    true,
			})
			if err != nil {
				errCh <- fmt.Errorf("UpdateBookMetadata: %w", err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := mgr.UpdateBookPlaybackPrefs(ctx, "bk-conc-1", idx, idx+1); err != nil {
				errCh <- fmt.Errorf("UpdateBookPlaybackPrefs: %w", err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := mgr.UpdateBookCover(ctx, "bk-conc-1", pngBytes); err != nil {
				errCh <- fmt.Errorf("UpdateBookCover: %w", err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := mgr.RelocateBookDir(ctx, "bk-conc-1"); err != nil {
				errCh <- fmt.Errorf("RelocateBookDir: %w", err)
			}
		}()
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent book mutation failed: %v", err)
	}

	finalBook, err := store.GetBookByID(ctx, "bk-conc-1")
	if err != nil || finalBook == nil {
		t.Fatalf("final GetBookByID failed: %+v err=%v", finalBook, err)
	}
	finalDir := filepath.Join(cfg.BookDir, filepath.FromSlash(finalBook.RelDir))
	if _, err := os.Stat(filepath.Join(finalDir, "01.mp3")); err != nil {
		t.Fatalf("expected audio file at final relocated dir %s: %v", finalDir, err)
	}
	if _, err := ReadBookMetadata(finalDir); err != nil {
		t.Fatalf("expected valid metadata.json at %s: %v", finalDir, err)
	}
}
