package db

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Config{
		Port:         "4534",
		DownloadDir:  filepath.Join(tmp, "downloads"),
		DownloadDirs: []string{filepath.Join(tmp, "downloads")},
		TransferMode: config.TransferModeMove,
		BookDir:      filepath.Join(tmp, "audiobooks"),
		DataDir:      filepath.Join(tmp, "db"),
		AdminUser:    "admin",
		AdminPass:    "secret123",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	key, err := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	st, err := Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestStoreDefaultsAndBookProgress(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	u, err := st.GetUserByUsername(ctx, "admin")
	if err != nil || u == nil {
		t.Fatalf("expected default admin user, got err=%v u=%v", err, u)
	}
	pass, err := st.DecryptUserPassword(u)
	if err != nil || pass != "secret123" {
		t.Fatalf("DecryptUserPassword mismatch: pass=%q err=%v", pass, err)
	}

	rt, err := st.GetRuntimeSettings(ctx)
	if err != nil {
		t.Fatalf("GetRuntimeSettings: %v", err)
	}
	if !rt.AutoScrapeEnabled || !rt.AbsCompatEnabled || rt.DirSettleSec != 15 {
		t.Fatalf("unexpected default settings: %+v", rt)
	}
	if len(rt.ScraperSources) != len(config.DefaultScraperSources()) {
		t.Fatalf("expected %d default scraper sources, got %v", len(config.DefaultScraperSources()), rt.ScraperSources)
	}

	// Save custom subset and empty list of scraper sources
	rt.ScraperSources = []string{"dedao", "unknown_src", "ximalaya", "dedao"}
	if err := st.SaveRuntimeSettings(ctx, rt); err != nil {
		t.Fatalf("SaveRuntimeSettings subset: %v", err)
	}
	rt2, err := st.GetRuntimeSettings(ctx)
	if err != nil {
		t.Fatalf("GetRuntimeSettings after subset: %v", err)
	}
	if len(rt2.ScraperSources) != 2 || rt2.ScraperSources[0] != "ximalaya" || rt2.ScraperSources[1] != "dedao" {
		t.Fatalf("expected normalized [ximalaya dedao], got %v", rt2.ScraperSources)
	}
	rt2.ScraperSources = []string{}
	if err := st.SaveRuntimeSettings(ctx, rt2); err != nil {
		t.Fatalf("SaveRuntimeSettings empty: %v", err)
	}
	rt3, err := st.GetRuntimeSettings(ctx)
	if err != nil {
		t.Fatalf("GetRuntimeSettings after empty: %v", err)
	}
	if len(rt3.ScraperSources) != 0 {
		t.Fatalf("expected empty scraper sources persisted, got %v", rt3.ScraperSources)
	}

	book := Book{
		ID:           "book-santi",
		Title:        "三体",
		Author:       "刘慈欣",
		Narrator:     "王明军",
		Series:       "地球往事",
		RelDir:       "刘慈欣/地球往事/三体",
		ScrapeStatus: "matched",
		ScrapeSource: "ximalaya",
		SkipIntroSec: 12,
		SkipOutroSec: 8,
	}
	eps := []Episode{
		{ID: "ep-1", Title: "第1集", FileName: "01 - 第1集.mp3", RelPath: "刘慈欣/地球往事/三体/01 - 第1集.mp3", Duration: 100, Size: 1000, Suffix: "mp3", ContentType: "audio/mpeg"},
		{ID: "ep-2", Title: "第2集", FileName: "02 - 第2集.mp3", RelPath: "刘慈欣/地球往事/三体/02 - 第2集.mp3", Duration: 200, Size: 2000, Suffix: "mp3", ContentType: "audio/mpeg"},
		{ID: "ep-3", Title: "第3集", FileName: "03 - 第3集.mp3", RelPath: "刘慈欣/地球往事/三体/03 - 第3集.mp3", Duration: 300, Size: 3000, Suffix: "mp3", ContentType: "audio/mpeg"},
	}

	if err := st.UpsertBookWithEpisodes(ctx, book, eps); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}

	gotBook, err := st.GetBookByID(ctx, "book-santi")
	if err != nil || gotBook == nil {
		t.Fatalf("GetBookByID: %v %v", gotBook, err)
	}
	if gotBook.TotalDuration != 600 || gotBook.EpisodeCount != 3 || gotBook.TotalSize != 6000 {
		t.Fatalf("unexpected book totals: %+v", gotBook)
	}

	gotEps, total, err := st.ListEpisodes(ctx, "book-santi", EpisodeQuery{Offset: 1, Limit: 2, Order: "asc"})
	if err != nil || total != 3 || len(gotEps) != 2 {
		t.Fatalf("ListEpisodes failed: total=%d len=%d err=%v", total, len(gotEps), err)
	}
	if gotEps[0].StartOffset != 100 || gotEps[1].StartOffset != 300 {
		t.Fatalf("unexpected episode offsets: %+v", gotEps)
	}

	// Report by episode position -> converts to total position
	epPos := 45.5
	speed := 1.5
	pr, err := st.UpsertProgress(ctx, ProgressUpdateInput{
		Username:           "admin",
		BookID:             "book-santi",
		EpisodeID:          "ep-2",
		EpisodePositionSec: &epPos,
		PlaybackSpeed:      &speed,
	})
	if err != nil {
		t.Fatalf("UpsertProgress by episode: %v", err)
	}
	if pr.CurrentEpisodeIndex != 2 {
		t.Fatalf("expected CurrentEpisodeIndex 2, got %d", pr.CurrentEpisodeIndex)
	}
	if math.Abs(pr.TotalPositionSec-145.5) > 0.01 {
		t.Fatalf("expected total 145.5, got %v", pr.TotalPositionSec)
	}

	// Report by total position (e.g. ABS client) -> converts to episode 3 + 50s
	totPos := 350.0
	pr2, err := st.UpsertProgress(ctx, ProgressUpdateInput{
		Username:         "admin",
		BookID:           "book-santi",
		TotalPositionSec: &totPos,
	})
	if err != nil {
		t.Fatalf("UpsertProgress by total: %v", err)
	}
	if pr2.CurrentEpisodeID != "ep-3" || pr2.CurrentEpisodeIndex != 3 || math.Abs(pr2.EpisodePositionSec-50.0) > 0.01 {
		t.Fatalf("expected ep-3 (index 3) @ 50s, got %s (index %d) @ %v", pr2.CurrentEpisodeID, pr2.CurrentEpisodeIndex, pr2.EpisodePositionSec)
	}
	gotPr, err := st.GetProgress(ctx, "admin", "book-santi")
	if err != nil || gotPr == nil || gotPr.CurrentEpisodeIndex != 3 {
		t.Fatalf("GetProgress expected CurrentEpisodeIndex 3, got %+v err=%v", gotPr, err)
	}

	// Bookmarks CRUD
	bm, err := st.CreateBookmark(ctx, Bookmark{
		Username:    "admin",
		BookID:      "book-santi",
		EpisodeID:   "ep-2",
		PositionSec: 30,
		Title:       "关键伏笔",
	})
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	if math.Abs(bm.TotalPositionSec-130) > 0.01 {
		t.Fatalf("expected bookmark total 130, got %v", bm.TotalPositionSec)
	}
	bms, err := st.ListBookmarks(ctx, "admin", "book-santi")
	if err != nil || len(bms) != 1 {
		t.Fatalf("ListBookmarks: len=%d err=%v", len(bms), err)
	}
	if err := st.DeleteBookmark(ctx, "admin", bm.ID); err != nil {
		t.Fatalf("DeleteBookmark: %v", err)
	}
	bms, _ = st.ListBookmarks(ctx, "admin", "book-santi")
	if len(bms) != 0 {
		t.Fatalf("expected 0 bookmarks after delete, got %d", len(bms))
	}
}

func TestAISettingsAndPodcastEpisodeAI(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	aiCfg, err := st.GetAISettings(ctx)
	if err != nil {
		t.Fatalf("GetAISettings default: %v", err)
	}
	if aiCfg.Enabled || aiCfg.ASRProvider != config.ASRProviderDeepgram {
		t.Fatalf("unexpected default AI settings: %+v", aiCfg)
	}

	aiCfg.Enabled = true
	aiCfg.ASRAPIKey = "dg-secret-123456"
	aiCfg.LLMAPIKey = "sk-llm-abcdef"
	aiCfg.ASRProvider = config.ASRProviderOpenAI
	aiCfg.ASRModel = "gpt-4o-transcribe-diarize"
	if err := st.SaveAISettings(ctx, aiCfg); err != nil {
		t.Fatalf("SaveAISettings: %v", err)
	}

	// Verify DB stores encrypted values, not plaintext keys.
	var rawEnc string
	if err := st.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'ai_asr_api_key_enc'`).Scan(&rawEnc); err != nil {
		t.Fatalf("query encrypted key: %v", err)
	}
	if rawEnc == "" || rawEnc == "dg-secret-123456" {
		t.Fatalf("expected encrypted key in DB, got %q", rawEnc)
	}

	loaded, err := st.GetAISettings(ctx)
	if err != nil {
		t.Fatalf("GetAISettings loaded: %v", err)
	}
	if !loaded.Enabled || loaded.ASRAPIKey != "dg-secret-123456" || loaded.LLMAPIKey != "sk-llm-abcdef" || loaded.ASRProvider != config.ASRProviderOpenAI {
		t.Fatalf("loaded AI settings mismatch: %+v", loaded)
	}

	// Insert podcast + episode to test AI persistence and LEFT JOIN status.
	pod := &Podcast{
		ID:      "pod-ai-1",
		FeedURL: "https://example.com/feed.xml",
		Title:   "AI Test Pod",
	}
	if err := st.UpsertPodcast(ctx, pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	_, err = st.UpsertPodcastEpisodes(ctx, pod.ID, []PodcastEpisode{{
		ID:          "pep-ai-1",
		GUID:        "guid-1",
		Title:       "Ep 1",
		AudioURL:    "https://example.com/ep1.mp3",
		PublishedAt: 1700000000,
		Duration:    300,
	}})
	if err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	if err := st.UpsertPodcastEpisodeAITranscriptState(ctx, "pep-ai-1", pod.ID, "processing", "transcribing", ""); err != nil {
		t.Fatalf("UpsertPodcastEpisodeAITranscriptState: %v", err)
	}
	if err := st.ResetStalePodcastAIJobs(ctx); err != nil {
		t.Fatalf("ResetStalePodcastAIJobs: %v", err)
	}
	rec, err := st.GetPodcastEpisodeAI(ctx, "pep-ai-1")
	if err != nil || rec == nil || rec.TranscriptStatus != "failed" {
		t.Fatalf("expected stale job reset to failed, got rec=%+v err=%v", rec, err)
	}

	segs := []TranscriptSegment{
		{ID: 1, StartSec: 0, EndSec: 5, Speaker: "Speaker 1", Text: "Hello world"},
		{ID: 2, StartSec: 5, EndSec: 12, Speaker: "Speaker 2", Text: "Welcome"},
	}
	if err := st.SavePodcastEpisodeAITranscriptResult(ctx, "pep-ai-1", pod.ID, "deepgram", "nova-3", "en", 12, true, 2, segs, "[00:00] Speaker 1: Hello world"); err != nil {
		t.Fatalf("SavePodcastEpisodeAITranscriptResult: %v", err)
	}
	if err := st.UpdatePodcastEpisodeAISpeakerNames(ctx, "pep-ai-1", map[string]string{"Speaker 1": "Host"}); err != nil {
		t.Fatalf("UpdatePodcastEpisodeAISpeakerNames: %v", err)
	}
	// Re-save transcript result and confirm speakerNames is preserved.
	if err := st.SavePodcastEpisodeAITranscriptResult(ctx, "pep-ai-1", pod.ID, "deepgram", "nova-3", "en", 12, true, 2, segs, "[00:00] Speaker 1: Hello world"); err != nil {
		t.Fatalf("re-save transcript: %v", err)
	}
	if err := st.SavePodcastEpisodeAISummaryResult(ctx, "pep-ai-1", pod.ID, "gpt-4o-mini", "Short overview", []string{"Point A"}, []AIChapter{{Title: "Intro", StartSec: 0, EndSec: 12, Summary: "Opening"}}); err != nil {
		t.Fatalf("SavePodcastEpisodeAISummaryResult: %v", err)
	}
	if err := st.UpdatePodcastEpisodeAITranslationState(ctx, "pep-ai-1", pod.ID, "processing", "zh-CN", ""); err != nil {
		t.Fatalf("UpdatePodcastEpisodeAITranslationState: %v", err)
	}
	if err := st.ResetStalePodcastAIJobs(ctx); err != nil {
		t.Fatalf("ResetStalePodcastAIJobs after translation: %v", err)
	}
	recTrFail, _ := st.GetPodcastEpisodeAI(ctx, "pep-ai-1")
	if recTrFail == nil || recTrFail.TranslationStatus != "failed" {
		t.Fatalf("expected stale translation reset to failed, got %+v", recTrFail)
	}
	if err := st.SavePodcastEpisodeAITranslationResult(ctx, "pep-ai-1", pod.ID, "gpt-4o-mini", "zh-CN", map[string]string{
		"1": "你好世界",
		"2": "欢迎收听",
	}); err != nil {
		t.Fatalf("SavePodcastEpisodeAITranslationResult: %v", err)
	}

	rec2, err := st.GetPodcastEpisodeAI(ctx, "pep-ai-1")
	if err != nil || rec2 == nil {
		t.Fatalf("GetPodcastEpisodeAI: %v %v", rec2, err)
	}
	if rec2.SpeakerNames["Speaker 1"] != "Host" || len(rec2.Segments) != 2 || len(rec2.Chapters) != 1 || rec2.SummaryStatus != "completed" || rec2.TranslationStatus != "completed" || rec2.Segments[0].TranslatedText != "你好世界" {
		t.Fatalf("unexpected AI record: %+v", rec2)
	}

	epWithAI, err := st.GetPodcastEpisodeByID(ctx, "pep-ai-1", "admin")
	if err != nil || epWithAI == nil {
		t.Fatalf("GetPodcastEpisodeByID: %v", err)
	}
	if epWithAI.AITranscriptStatus != "completed" || epWithAI.AISummaryStatus != "completed" || epWithAI.AITranslationStatus != "completed" {
		t.Fatalf("expected joined AI statuses completed, got transcript=%q summary=%q translation=%q", epWithAI.AITranscriptStatus, epWithAI.AISummaryStatus, epWithAI.AITranslationStatus)
	}

	// Re-saving transcript should reset translation state cleanly
	if err := st.SavePodcastEpisodeAITranscriptResult(ctx, "pep-ai-1", pod.ID, "deepgram", "nova-3", "en", 12, true, 2, segs, "[00:00] Speaker 1: Hello world"); err != nil {
		t.Fatalf("re-save transcript after translation: %v", err)
	}
	recReset, _ := st.GetPodcastEpisodeAI(ctx, "pep-ai-1")
	if recReset == nil || recReset.TranslationStatus != "none" || recReset.Segments[0].TranslatedText != "" {
		t.Fatalf("expected translation reset on re-transcribe, got %+v", recReset)
	}

	// Verify idempotent column migration helper on an existing DB
	if err := st.ensurePodcastEpisodeAIColumns(ctx); err != nil {
		t.Fatalf("ensurePodcastEpisodeAIColumns idempotency failed: %v", err)
	}

	if err := st.DeletePodcastEpisodeAI(ctx, "pep-ai-1"); err != nil {
		t.Fatalf("DeletePodcastEpisodeAI: %v", err)
	}
	rec3, _ := st.GetPodcastEpisodeAI(ctx, "pep-ai-1")
	if rec3 != nil {
		t.Fatalf("expected nil after delete, got %+v", rec3)
	}
}

func TestProgressStaleOverwriteProtection(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	book := Book{
		ID:     "book-sync",
		Title:  "同步测试书籍",
		RelDir: "sync-book",
	}
	eps := []Episode{
		{ID: "sync-ep-1", Title: "第1集", FileName: "01.mp3", RelPath: "sync-book/01.mp3", Duration: 500, Suffix: "mp3", ContentType: "audio/mpeg"},
	}
	if err := st.UpsertBookWithEpisodes(ctx, book, eps); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}

	pod := &Podcast{
		ID:      "pod-sync-1",
		FeedURL: "https://example.com/sync-pod.xml",
		Title:   "Sync Pod",
	}
	if err := st.UpsertPodcast(ctx, pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, pod.ID, []PodcastEpisode{{
		ID: "pep-sync-1", GUID: "sync-guid-1", Title: "Ep 1", AudioURL: "https://example.com/1.mp3", Duration: 600,
	}}); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	// 1. Book progress: newer write succeeds, stale write (>2s older) is rejected, force write succeeds.
	tNew := int64(1700000010000)
	tOld := int64(1700000005000) // 5s older than tNew
	posNew := 180.0
	posOld := 60.0

	res1, err := st.UpsertProgressWithResult(ctx, ProgressUpdateInput{
		Username:           "admin",
		BookID:             book.ID,
		EpisodeID:          "sync-ep-1",
		EpisodePositionSec: &posNew,
		ClientUpdatedAtMs:  &tNew,
		DeviceID:           "web-1",
	})
	if err != nil || !res1.Applied || res1.Stale {
		t.Fatalf("expected initial book write applied, got res=%+v err=%v", res1, err)
	}

	resStale, err := st.UpsertProgressWithResult(ctx, ProgressUpdateInput{
		Username:           "admin",
		BookID:             book.ID,
		EpisodeID:          "sync-ep-1",
		EpisodePositionSec: &posOld,
		ClientUpdatedAtMs:  &tOld,
		DeviceID:           "ios-1",
	})
	if err != nil || resStale.Applied || !resStale.Stale {
		t.Fatalf("expected stale book write rejected, got res=%+v err=%v", resStale, err)
	}
	if math.Abs(resStale.Progress.TotalPositionSec-180.0) > 0.01 || resStale.Progress.DeviceID != "web-1" {
		t.Fatalf("expected existing progress returned intact, got %+v", resStale.Progress)
	}

	resForce, err := st.UpsertProgressWithResult(ctx, ProgressUpdateInput{
		Username:           "admin",
		BookID:             book.ID,
		EpisodeID:          "sync-ep-1",
		EpisodePositionSec: &posOld,
		ClientUpdatedAtMs:  &tOld,
		DeviceID:           "ios-1",
		Force:              true,
	})
	if err != nil || !resForce.Applied || resForce.Stale || math.Abs(resForce.Progress.TotalPositionSec-60.0) > 0.01 {
		t.Fatalf("expected forced write applied at 60s, got res=%+v err=%v", resForce, err)
	}

	// Compatibility: write without ClientUpdatedAtMs still applies and populates UpdatedAtMs.
	posCompat := 90.0
	resCompat, err := st.UpsertProgressWithResult(ctx, ProgressUpdateInput{
		Username:         "admin",
		BookID:           book.ID,
		TotalPositionSec: &posCompat,
	})
	if err != nil || !resCompat.Applied || resCompat.Progress.UpdatedAtMs == 0 {
		t.Fatalf("expected compat write applied with UpdatedAtMs, got res=%+v err=%v", resCompat, err)
	}

	// ListBookProgressByUser returns book progress without 200-book limit.
	allBookProg, err := st.ListBookProgressByUser(ctx, "admin")
	if err != nil || len(allBookProg) != 1 || allBookProg[0].BookID != book.ID {
		t.Fatalf("ListBookProgressByUser failed: len=%d err=%v", len(allBookProg), err)
	}

	// 2. Podcast progress stale check + force override.
	resPod1, err := st.UpsertPodcastProgressWithResult(ctx, PodcastProgressUpdateInput{
		Username:          "admin",
		EpisodeID:         "pep-sync-1",
		PositionSec:       240,
		DurationSec:       600,
		ClientUpdatedAtMs: &tNew,
		DeviceID:          "ios-1",
	})
	if err != nil || !resPod1.Applied || resPod1.Stale {
		t.Fatalf("expected initial podcast write applied, got res=%+v err=%v", resPod1, err)
	}

	resPodStale, err := st.UpsertPodcastProgressWithResult(ctx, PodcastProgressUpdateInput{
		Username:          "admin",
		EpisodeID:         "pep-sync-1",
		PositionSec:       30,
		DurationSec:       600,
		ClientUpdatedAtMs: &tOld,
		DeviceID:          "web-1",
	})
	if err != nil || resPodStale.Applied || !resPodStale.Stale || math.Abs(resPodStale.Progress.PositionSec-240) > 0.01 {
		t.Fatalf("expected stale podcast write rejected, got res=%+v err=%v", resPodStale, err)
	}

	resPodForce, err := st.UpsertPodcastProgressWithResult(ctx, PodcastProgressUpdateInput{
		Username:          "admin",
		EpisodeID:         "pep-sync-1",
		PositionSec:       30,
		DurationSec:       600,
		ClientUpdatedAtMs: &tOld,
		DeviceID:          "web-1",
		Force:             true,
	})
	if err != nil || !resPodForce.Applied || math.Abs(resPodForce.Progress.PositionSec-30) > 0.01 {
		t.Fatalf("expected forced podcast write applied, got res=%+v err=%v", resPodForce, err)
	}

	// Idempotent column migration check.
	if err := st.ensureProgressSyncColumns(ctx); err != nil {
		t.Fatalf("ensureProgressSyncColumns idempotency failed: %v", err)
	}
}

func TestBookRelistenAndPlayedEpisodes(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	book := Book{
		ID:     "book-relisten",
		Title:  "二刷测试书",
		Author: "测试作者",
		RelDir: "test/book-relisten",
	}
	eps := []Episode{
		{ID: "ep-r1", Title: "第1集", FileName: "01.mp3", RelPath: "test/book-relisten/01.mp3", Duration: 100, Size: 1000, Suffix: "mp3", ContentType: "audio/mpeg"},
		{ID: "ep-r2", Title: "第2集", FileName: "02.mp3", RelPath: "test/book-relisten/02.mp3", Duration: 100, Size: 1000, Suffix: "mp3", ContentType: "audio/mpeg"},
		{ID: "ep-r3", Title: "第3集", FileName: "03.mp3", RelPath: "test/book-relisten/03.mp3", Duration: 100, Size: 1000, Suffix: "mp3", ContentType: "audio/mpeg"},
		{ID: "ep-r4", Title: "第4集", FileName: "04.mp3", RelPath: "test/book-relisten/04.mp3", Duration: 100, Size: 1000, Suffix: "mp3", ContentType: "audio/mpeg"},
	}
	if err := st.UpsertBookWithEpisodes(ctx, book, eps); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}

	// 1. Finishing book increments finishCount (0 -> 1), repeated finish does not double-increment.
	tTrue := true
	tFalse := false
	p1, err := st.UpsertProgress(ctx, ProgressUpdateInput{
		Username:   "admin",
		BookID:     book.ID,
		IsFinished: &tTrue,
		Force:      true,
	})
	if err != nil {
		t.Fatalf("finish 1: %v", err)
	}
	if !p1.IsFinished || p1.FinishCount != 1 {
		t.Fatalf("expected finished with finishCount=1, got %+v", p1)
	}

	p1Repeat, err := st.UpsertProgress(ctx, ProgressUpdateInput{
		Username:   "admin",
		BookID:     book.ID,
		IsFinished: &tTrue,
		Force:      true,
	})
	if err != nil {
		t.Fatalf("repeat finish: %v", err)
	}
	if p1Repeat.FinishCount != 1 {
		t.Fatalf("expected repeated finish to stay at finishCount=1, got %d", p1Repeat.FinishCount)
	}

	// 2. Played episodes tracking: jumping directly to ep-3 must NOT auto-mark ep-1/ep-2.
	ep3Pos := 25.0
	pJump, err := st.UpsertProgress(ctx, ProgressUpdateInput{
		Username:           "admin",
		BookID:             book.ID,
		EpisodeID:          "ep-r3",
		EpisodePositionSec: &ep3Pos,
		Force:              true,
	})
	if err != nil {
		t.Fatalf("jump to ep-3: %v", err)
	}
	if pJump.IsFinished || pJump.FinishCount != 1 {
		t.Fatalf("expected playing non-end position to auto-clear isFinished while preserving finishCount=1, got %+v", pJump)
	}

	playedAfterJump, err := st.ListPlayedEpisodeIDs(ctx, "admin", book.ID)
	if err != nil {
		t.Fatalf("ListPlayedEpisodeIDs after jump: %v", err)
	}
	if len(playedAfterJump) != 0 {
		t.Fatalf("expected no auto-marked episodes on jump, got %v", playedAfterJump)
	}

	// Book should re-appear in ListInProgressBooks during relisten.
	inProg, err := st.ListInProgressBooks(ctx, "admin", 10)
	if err != nil || len(inProg) != 1 || inProg[0].ID != book.ID || inProg[0].Progress == nil || inProg[0].Progress.FinishCount != 1 {
		t.Fatalf("expected book back in in-progress with finishCount=1, got %+v err=%v", inProg, err)
	}

	// 3. Mark ep-1 and ep-3 played manually, then test MarkEpisodesPlayedUpTo.
	ids, err := st.SetEpisodesPlayed(ctx, "admin", book.ID, []string{"ep-r3", "ep-r1", "non-existent"}, true)
	if err != nil {
		t.Fatalf("SetEpisodesPlayed mark: %v", err)
	}
	if len(ids) != 2 || ids[0] != "ep-r1" || ids[1] != "ep-r3" {
		t.Fatalf("expected [ep-r1 ep-r3], got %v", ids)
	}

	idsUpTo, err := st.MarkEpisodesPlayedUpTo(ctx, "admin", book.ID, "ep-r4", false)
	if err != nil {
		t.Fatalf("MarkEpisodesPlayedUpTo: %v", err)
	}
	if len(idsUpTo) != 3 || idsUpTo[0] != "ep-r1" || idsUpTo[1] != "ep-r2" || idsUpTo[2] != "ep-r3" {
		t.Fatalf("expected [ep-r1 ep-r2 ep-r3], got %v", idsUpTo)
	}

	// Completing second listen increments finishCount -> 2.
	p2, err := st.UpsertProgress(ctx, ProgressUpdateInput{
		Username:   "admin",
		BookID:     book.ID,
		IsFinished: &tTrue,
		Force:      true,
	})
	if err != nil || !p2.IsFinished || p2.FinishCount != 2 {
		t.Fatalf("expected finishCount=2, got %+v err=%v", p2, err)
	}

	// UndoFinish decrements finishCount (2 -> 1 -> 0).
	pUndo, err := st.UpsertProgress(ctx, ProgressUpdateInput{
		Username:   "admin",
		BookID:     book.ID,
		IsFinished: &tFalse,
		UndoFinish: true,
		Force:      true,
	})
	if err != nil || pUndo.IsFinished || pUndo.FinishCount != 1 {
		t.Fatalf("expected UndoFinish to yield finishCount=1, isFinished=false, got %+v err=%v", pUndo, err)
	}

	// Formal StartBookRelisten resets position to ep-r1 @ 0s, clears episode_played, preserves finishCount=1.
	relistenPr, err := st.StartBookRelisten(ctx, "admin", book.ID, "web-1", nil)
	if err != nil {
		t.Fatalf("StartBookRelisten: %v", err)
	}
	if relistenPr.CurrentEpisodeID != "ep-r1" || relistenPr.TotalPositionSec != 0 || relistenPr.IsFinished || relistenPr.FinishCount != 1 {
		t.Fatalf("unexpected relisten progress: %+v", relistenPr)
	}
	playedAfterRelisten, err := st.ListPlayedEpisodeIDs(ctx, "admin", book.ID)
	if err != nil || len(playedAfterRelisten) != 0 {
		t.Fatalf("expected episode_played cleared on relisten, got %v err=%v", playedAfterRelisten, err)
	}

	// Even at 0s, formal relisten with finishCount > 0 appears in ListInProgressBooks.
	inProgRelisten, err := st.ListInProgressBooks(ctx, "admin", 10)
	if err != nil || len(inProgRelisten) != 1 || inProgRelisten[0].ID != book.ID {
		t.Fatalf("expected relistening book at 0s in ListInProgressBooks, got %+v err=%v", inProgRelisten, err)
	}
}
