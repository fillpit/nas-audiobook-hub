package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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

	// Save & retrieve book progress
	now := time.Now().Unix()
	if err := st.SaveBookProgress(ctx, PlaybackProgress{
		Username:            "admin",
		BookID:              "book-santi",
		CurrentEpisodeID:    "ep-2",
		CurrentEpisodeIndex: 2,
		EpisodePositionSec:  45.5,
		TotalPositionSec:    145.5,
		ProgressRatio:       145.5 / 600.0,
		PlaybackSpeed:       1.5,
		LastPlayedAt:        now,
		UpdatedAt:           now,
		UpdatedAtMs:         now * 1000,
		ClientUpdatedAtMs:   now * 1000,
	}); err != nil {
		t.Fatalf("SaveBookProgress: %v", err)
	}
	gotPr, err := st.GetProgress(ctx, "admin", "book-santi")
	if err != nil || gotPr == nil || gotPr.CurrentEpisodeIndex != 2 || math.Abs(gotPr.TotalPositionSec-145.5) > 0.01 {
		t.Fatalf("GetProgress mismatch: %+v err=%v", gotPr, err)
	}

	// Verify pure position mapping helpers
	if epID, epPos := ResolvePositionFromTotalSec(eps, 350.0); epID != "ep-3" || math.Abs(epPos-50.0) > 0.01 {
		t.Fatalf("ResolvePositionFromTotalSec expected ep-3 @ 50s, got %s @ %v", epID, epPos)
	}
	if total := ComputeTotalSec(eps, "ep-2", 45.5); math.Abs(total-145.5) > 0.01 {
		t.Fatalf("ComputeTotalSec expected 145.5, got %v", total)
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
	if err := st.writer.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'ai_asr_api_key_enc'`).Scan(&rawEnc); err != nil {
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
	// 1. Save book and podcast progress rows and verify persistence & listing.
	tNew := int64(1700000010000)
	if err := st.SaveBookProgress(ctx, PlaybackProgress{
		Username:           "admin",
		BookID:             book.ID,
		CurrentEpisodeID:   "sync-ep-1",
		EpisodePositionSec: 180,
		TotalPositionSec:   180,
		ProgressRatio:      0.3,
		PlaybackSpeed:      1.0,
		LastPlayedAt:       tNew / 1000,
		UpdatedAt:          tNew / 1000,
		UpdatedAtMs:        tNew,
		ClientUpdatedAtMs:  tNew,
		DeviceID:           "web-1",
	}); err != nil {
		t.Fatalf("SaveBookProgress: %v", err)
	}
	if got, err := st.GetProgress(ctx, "admin", book.ID); err != nil || got == nil || got.DeviceID != "web-1" || got.UpdatedAtMs != tNew {
		t.Fatalf("GetProgress mismatch: %+v err=%v", got, err)
	}

	// ListBookProgressByUser returns book progress without 200-book limit.
	allBookProg, err := st.ListBookProgressByUser(ctx, "admin")
	if err != nil || len(allBookProg) != 1 || allBookProg[0].BookID != book.ID || allBookProg[0].TotalDuration != 500 {
		t.Fatalf("ListBookProgressByUser failed: %+v err=%v", allBookProg, err)
	}

	// 2. Podcast progress persistence.
	if err := st.SavePodcastProgress(ctx, PodcastProgress{
		Username:          "admin",
		PodcastID:         pod.ID,
		EpisodeID:         "pep-sync-1",
		PositionSec:       240,
		DurationSec:       600,
		ProgressRatio:     0.4,
		PlaybackSpeed:     1.0,
		LastPlayedAt:      tNew / 1000,
		UpdatedAt:         tNew / 1000,
		UpdatedAtMs:       tNew,
		ClientUpdatedAtMs: tNew,
		DeviceID:          "ios-1",
	}); err != nil {
		t.Fatalf("SavePodcastProgress: %v", err)
	}
	if got, err := st.GetPodcastProgress(ctx, "admin", "pep-sync-1"); err != nil || got == nil || math.Abs(got.PositionSec-240) > 0.01 {
		t.Fatalf("GetPodcastProgress mismatch: %+v err=%v", got, err)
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

	// SetEpisodesPlayed, MarkEpisodesPlayedUpTo, ResetPlayedEpisodes SQL persistence checks.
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

	if err := st.ResetPlayedEpisodes(ctx, "admin", book.ID); err != nil {
		t.Fatalf("ResetPlayedEpisodes: %v", err)
	}
	afterReset, err := st.ListPlayedEpisodeIDs(ctx, "admin", book.ID)
	if err != nil || len(afterReset) != 0 {
		t.Fatalf("expected empty played episodes after reset, got %v err=%v", afterReset, err)
	}

	// Even at 0s, book with finishCount > 0 appears in ListInProgressBooks.
	if err := st.SaveBookProgress(ctx, PlaybackProgress{
		Username:         "admin",
		BookID:           book.ID,
		CurrentEpisodeID: "ep-r1",
		PlaybackSpeed:    1.0,
		IsFinished:       false,
		FinishCount:      1,
		LastPlayedAt:     time.Now().Unix(),
		UpdatedAt:        time.Now().Unix(),
	}); err != nil {
		t.Fatalf("SaveBookProgress relisten: %v", err)
	}
	inProgRelisten, err := st.ListInProgressBooks(ctx, "admin", 10)
	if err != nil || len(inProgRelisten) != 1 || inProgRelisten[0].ID != book.ID {
		t.Fatalf("expected relistening book at 0s in ListInProgressBooks, got %+v err=%v", inProgRelisten, err)
	}
}

func TestConnectionPoolsPragmasAndReadOnly(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	if st.readDB == nil || st.readDB == st.writer {
		t.Fatalf("expected separate readDB pool for file-backed SQLite")
	}

	var journalMode string
	if err := st.writer.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("expected journal_mode=wal, got %q", journalMode)
	}

	var syncMode int
	if err := st.writer.QueryRowContext(ctx, `PRAGMA synchronous`).Scan(&syncMode); err != nil {
		t.Fatalf("query synchronous: %v", err)
	}
	if syncMode != 1 {
		t.Fatalf("expected synchronous=1 (NORMAL), got %d", syncMode)
	}

	var fk int
	if err := st.writer.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}

	var queryOnly int
	if err := st.readDB.QueryRowContext(ctx, `PRAGMA query_only`).Scan(&queryOnly); err != nil {
		t.Fatalf("query query_only on readDB: %v", err)
	}
	if queryOnly != 1 {
		t.Fatalf("expected readDB query_only=1, got %d", queryOnly)
	}

	if _, err := st.readDB.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('ro_test', '1')`); err == nil {
		t.Fatalf("expected write on readDB to fail with query_only=1")
	}
}

func TestCacheConsistencyAndSliceIsolation(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	rt1, err := st.GetRuntimeSettings(ctx)
	if err != nil {
		t.Fatalf("GetRuntimeSettings 1: %v", err)
	}
	origDir := ""
	if len(rt1.DownloadDirs) > 0 {
		origDir = rt1.DownloadDirs[0]
		rt1.DownloadDirs[0] = "/mutated/dir"
	}
	origSrc := ""
	if len(rt1.ScraperSources) > 0 {
		origSrc = rt1.ScraperSources[0]
		rt1.ScraperSources[0] = "mutated"
	}

	rt2, err := st.GetRuntimeSettings(ctx)
	if err != nil {
		t.Fatalf("GetRuntimeSettings 2: %v", err)
	}
	if origDir != "" && rt2.DownloadDirs[0] != origDir {
		t.Fatalf("slice mutation leaked into runtime settings cache: got %q want %q", rt2.DownloadDirs[0], origDir)
	}
	if origSrc != "" && rt2.ScraperSources[0] != origSrc {
		t.Fatalf("slice mutation leaked into scraper sources cache: got %q want %q", rt2.ScraperSources[0], origSrc)
	}

	rt2.DirSettleSec = 42
	if err := st.SaveRuntimeSettings(ctx, rt2); err != nil {
		t.Fatalf("SaveRuntimeSettings: %v", err)
	}
	rt3, err := st.GetRuntimeSettings(ctx)
	if err != nil || rt3.DirSettleSec != 42 {
		t.Fatalf("expected updated DirSettleSec=42 after save, got %+v err=%v", rt3, err)
	}

	aiCfg, err := st.GetAISettings(ctx)
	if err != nil {
		t.Fatalf("GetAISettings: %v", err)
	}
	aiCfg.Enabled = true
	aiCfg.LLMModel = "test-model-v2"
	if err := st.SaveAISettings(ctx, aiCfg); err != nil {
		t.Fatalf("SaveAISettings: %v", err)
	}
	aiCfg2, err := st.GetAISettings(ctx)
	if err != nil || !aiCfg2.Enabled || aiCfg2.LLMModel != "test-model-v2" {
		t.Fatalf("expected updated AI settings after save, got %+v err=%v", aiCfg2, err)
	}

	u1, err := st.GetUserByUsername(ctx, "admin")
	if err != nil || u1 == nil {
		t.Fatalf("GetUserByUsername: %v %v", u1, err)
	}
	u1.Username = "mutated"
	u2, err := st.GetUserByUsername(ctx, "admin")
	if err != nil || u2 == nil || u2.Username != "admin" {
		t.Fatalf("user cache mutation leaked: %+v err=%v", u2, err)
	}
	if err := st.UpdateUserPassword(ctx, "admin", "new-secret-456"); err != nil {
		t.Fatalf("UpdateUserPassword: %v", err)
	}
	u3, err := st.GetUserByUsername(ctx, "admin")
	if err != nil || u3 == nil {
		t.Fatalf("GetUserByUsername after password change: %v %v", u3, err)
	}
	pass, err := st.DecryptUserPassword(u3)
	if err != nil || pass != "new-secret-456" {
		t.Fatalf("expected new password after cache invalidation, got %q err=%v", pass, err)
	}
}

func TestPodcastBatchAndChangeDetectionAndFilters(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	// Two podcasts with active download states.
	for _, p := range []*Podcast{
		{ID: "pod-b1", FeedURL: "https://example.com/b1.xml", Title: "Pod B1"},
		{ID: "pod-b2", FeedURL: "https://example.com/b2.xml", Title: "Pod B2"},
	} {
		if err := st.UpsertPodcast(ctx, p); err != nil {
			t.Fatalf("UpsertPodcast %s: %v", p.ID, err)
		}
	}

	eps1 := []PodcastEpisode{
		{ID: "b1-e1", GUID: "g1", Title: "Ep 1", AudioURL: "https://example.com/1.mp3", PublishedAt: 1700000100, Duration: 600, DownloadStatus: "queued"},
		{ID: "b1-e2", GUID: "g2", Title: "Ep 2", AudioURL: "https://example.com/2.mp3", PublishedAt: 1700000200, Duration: 600, DownloadStatus: "downloading"},
		{ID: "b1-e3", GUID: "g3", Title: "Ep 3", AudioURL: "https://example.com/3.mp3", PublishedAt: 1700000300, Duration: 600, DownloadStatus: "failed"},
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, "pod-b1", eps1); err != nil {
		t.Fatalf("UpsertPodcastEpisodes b1: %v", err)
	}
	eps2 := []PodcastEpisode{
		{ID: "b2-e1", GUID: "g1", Title: "Ep 1", AudioURL: "https://example.com/b2-1.mp3", PublishedAt: 1700000400, Duration: 600, DownloadStatus: "downloaded"},
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, "pod-b2", eps2); err != nil {
		t.Fatalf("UpsertPodcastEpisodes b2: %v", err)
	}

	// Single-query GetPodcastByID counts.
	got1, err := st.GetPodcastByID(ctx, "pod-b1")
	if err != nil || got1 == nil || got1.QueuedCount != 1 || got1.DownloadingCount != 1 || got1.FailedCount != 1 {
		t.Fatalf("unexpected GetPodcastByID counts: %+v err=%v", got1, err)
	}

	// Batch GetPodcastsByIDs with duplicate & missing IDs.
	batch, err := st.GetPodcastsByIDs(ctx, []string{"pod-b1", "pod-b1", "pod-b2", "missing"})
	if err != nil || len(batch) != 2 {
		t.Fatalf("expected 2 podcasts from GetPodcastsByIDs, got %d err=%v", len(batch), err)
	}
	if batch["pod-b1"].QueuedCount != 1 || batch["pod-b1"].DownloadingCount != 1 || batch["pod-b1"].FailedCount != 1 {
		t.Fatalf("unexpected batch counts for pod-b1: %+v", batch["pod-b1"])
	}
	if batch["pod-b2"].QueuedCount != 0 || batch["pod-b2"].DownloadingCount != 0 || batch["pod-b2"].FailedCount != 0 {
		t.Fatalf("unexpected batch counts for pod-b2: %+v", batch["pod-b2"])
	}

	// RecalcPodcastStats atomic UPDATE.
	if err := st.RecalcPodcastStats(ctx, "pod-b1"); err != nil {
		t.Fatalf("RecalcPodcastStats: %v", err)
	}
	got1After, _ := st.GetPodcastByID(ctx, "pod-b1")
	if got1After.EpisodeCount != 3 || got1After.LastEpisodeAt != 1700000300 {
		t.Fatalf("unexpected RecalcPodcastStats result: %+v", got1After)
	}

	// Change detection: force an old updated_at, re-upsert identical episode -> updated_at unchanged; modify title -> updated_at changes.
	const oldTS int64 = 1600000000
	if _, err := st.writer.ExecContext(ctx, `UPDATE podcast_episodes SET updated_at = ? WHERE id = 'b1-e1'`, oldTS); err != nil {
		t.Fatalf("set old updated_at: %v", err)
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, "pod-b1", eps1[:1]); err != nil {
		t.Fatalf("re-upsert identical ep: %v", err)
	}
	var tsUnchanged int64
	if err := st.writer.QueryRowContext(ctx, `SELECT updated_at FROM podcast_episodes WHERE id = 'b1-e1'`).Scan(&tsUnchanged); err != nil {
		t.Fatalf("query updated_at unchanged: %v", err)
	}
	if tsUnchanged != oldTS {
		t.Fatalf("expected unchanged episode updated_at to remain %d, got %d", oldTS, tsUnchanged)
	}

	modified := eps1[0]
	modified.Title = "Ep 1 Updated"
	if _, err := st.UpsertPodcastEpisodes(ctx, "pod-b1", []PodcastEpisode{modified}); err != nil {
		t.Fatalf("re-upsert modified ep: %v", err)
	}
	var tsChanged int64
	if err := st.writer.QueryRowContext(ctx, `SELECT updated_at FROM podcast_episodes WHERE id = 'b1-e1'`).Scan(&tsChanged); err != nil {
		t.Fatalf("query updated_at changed: %v", err)
	}
	if tsChanged <= oldTS {
		t.Fatalf("expected modified episode updated_at > %d, got %d", oldTS, tsChanged)
	}

	// Progress filters & SkipCount on ListPodcastEpisodes and ListLatestPodcastEpisodes.
	nowSec := time.Now().Unix()
	if err := st.SavePodcastProgress(ctx, PodcastProgress{
		Username:      "admin",
		PodcastID:     "pod-b1",
		EpisodeID:     "b1-e1",
		PositionSec:   120,
		DurationSec:   600,
		ProgressRatio: 0.2,
		PlaybackSpeed: 1.0,
		LastPlayedAt:  nowSec,
		UpdatedAt:     nowSec,
	}); err != nil {
		t.Fatalf("SavePodcastProgress in_progress: %v", err)
	}
	if err := st.SavePodcastProgress(ctx, PodcastProgress{
		Username:      "admin",
		PodcastID:     "pod-b1",
		EpisodeID:     "b1-e2",
		PositionSec:   600,
		DurationSec:   600,
		ProgressRatio: 1.0,
		PlaybackSpeed: 1.0,
		IsFinished:    true,
		LastPlayedAt:  nowSec,
		UpdatedAt:     nowSec,
	}); err != nil {
		t.Fatalf("SavePodcastProgress finished: %v", err)
	}

	inProg, total, err := st.ListPodcastEpisodes(ctx, "pod-b1", "admin", PodcastEpisodeQuery{Status: "in_progress"})
	if err != nil || total != 1 || len(inProg) != 1 || inProg[0].ID != "b1-e1" {
		t.Fatalf("in_progress filter mismatch: total=%d len=%d err=%v", total, len(inProg), err)
	}
	fin, total, err := st.ListPodcastEpisodes(ctx, "pod-b1", "admin", PodcastEpisodeQuery{Status: "finished"})
	if err != nil || total != 1 || len(fin) != 1 || fin[0].ID != "b1-e2" {
		t.Fatalf("finished filter mismatch: total=%d len=%d err=%v", total, len(fin), err)
	}
	unp, total, err := st.ListPodcastEpisodes(ctx, "pod-b1", "admin", PodcastEpisodeQuery{Status: "unplayed"})
	if err != nil || total != 1 || len(unp) != 1 || unp[0].ID != "b1-e3" {
		t.Fatalf("unplayed filter mismatch: total=%d len=%d err=%v", total, len(unp), err)
	}
	skipped, total, err := st.ListPodcastEpisodes(ctx, "pod-b1", "admin", PodcastEpisodeQuery{Status: "all", SkipCount: true})
	if err != nil || total != 0 || len(skipped) != 3 {
		t.Fatalf("SkipCount mismatch: total=%d len=%d err=%v", total, len(skipped), err)
	}

	latest, total, err := st.ListLatestPodcastEpisodes(ctx, "admin", PodcastLatestFilter{Filter: "unplayed", Limit: 10})
	if err != nil || total != 3 || len(latest) != 3 {
		t.Fatalf("latest unplayed mismatch: total=%d len=%d err=%v", total, len(latest), err)
	}
	latestSkip, total, err := st.ListLatestPodcastEpisodes(ctx, "admin", PodcastLatestFilter{Filter: "all", Limit: 10, SkipCount: true})
	if err != nil || total != 0 || len(latestSkip) != 4 {
		t.Fatalf("latest SkipCount mismatch: total=%d len=%d err=%v", total, len(latestSkip), err)
	}

	// Book SkipCount & progress filters.
	for i := 1; i <= 3; i++ {
		b := Book{ID: fmt.Sprintf("bk-%d", i), Title: fmt.Sprintf("Book %d", i), RelDir: fmt.Sprintf("bk-%d", i)}
		e := []Episode{{ID: fmt.Sprintf("bk-%d-e1", i), Title: "Ep1", FileName: "1.mp3", RelPath: fmt.Sprintf("bk-%d/1.mp3", i), Duration: 500, Suffix: "mp3", ContentType: "audio/mpeg"}}
		if err := st.UpsertBookWithEpisodes(ctx, b, e); err != nil {
			t.Fatalf("UpsertBookWithEpisodes %d: %v", i, err)
		}
	}
	if err := st.SaveBookProgress(ctx, PlaybackProgress{
		Username:           "admin",
		BookID:             "bk-1",
		CurrentEpisodeID:   "bk-1-e1",
		EpisodePositionSec: 100,
		TotalPositionSec:   100,
		ProgressRatio:      0.2,
		PlaybackSpeed:      1.0,
		LastPlayedAt:       time.Now().Unix(),
		UpdatedAt:          time.Now().Unix(),
	}); err != nil {
		t.Fatalf("save bk-1 progress: %v", err)
	}
	if err := st.SaveBookProgress(ctx, PlaybackProgress{
		Username:         "admin",
		BookID:           "bk-2",
		TotalPositionSec: 500,
		ProgressRatio:    1.0,
		PlaybackSpeed:    1.0,
		IsFinished:       true,
		FinishCount:      1,
		LastPlayedAt:     time.Now().Unix(),
		UpdatedAt:        time.Now().Unix(),
	}); err != nil {
		t.Fatalf("mark bk-2 finished: %v", err)
	}
	bInProg, bTotal, err := st.ListBooks(ctx, BookFilter{Username: "admin", ProgressFilter: "in_progress"})
	if err != nil || bTotal != 1 || len(bInProg) != 1 || bInProg[0].ID != "bk-1" {
		t.Fatalf("book in_progress filter mismatch: total=%d len=%d err=%v", bTotal, len(bInProg), err)
	}
	bFin, bTotal, err := st.ListBooks(ctx, BookFilter{Username: "admin", ProgressFilter: "finished"})
	if err != nil || bTotal != 1 || len(bFin) != 1 || bFin[0].ID != "bk-2" {
		t.Fatalf("book finished filter mismatch: total=%d len=%d err=%v", bTotal, len(bFin), err)
	}
	bUnst, bTotal, err := st.ListBooks(ctx, BookFilter{Username: "admin", ProgressFilter: "unstarted"})
	if err != nil || bTotal != 1 || len(bUnst) != 1 || bUnst[0].ID != "bk-3" {
		t.Fatalf("book unstarted filter mismatch: total=%d len=%d err=%v", bTotal, len(bUnst), err)
	}
	bSkip, bTotal, err := st.ListBooks(ctx, BookFilter{Username: "admin", SkipCount: true})
	if err != nil || bTotal != 0 || len(bSkip) != 3 {
		t.Fatalf("book SkipCount mismatch: total=%d len=%d err=%v", bTotal, len(bSkip), err)
	}
}

func TestExplainQueryPlansUseIndexes(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	explain := func(query string, args ...any) string {
		rows, err := st.reader().QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatalf("EXPLAIN QUERY PLAN failed for %q: %v", query, err)
		}
		defer rows.Close()
		var details []string
		for rows.Next() {
			var id, parent, notUsed int
			var detail string
			if err := rows.Scan(&id, &parent, &notUsed, &detail); err != nil {
				t.Fatalf("scan explain: %v", err)
			}
			details = append(details, detail)
		}
		return strings.Join(details, " | ")
	}

	checks := []struct {
		name      string
		query     string
		args      []any
		wantIndex string
	}{
		{
			name:      "active podcast downloads",
			query:     `SELECT podcast_id, COUNT(*) FROM podcast_episodes WHERE podcast_id = ? AND download_status IN ('downloading', 'queued', 'failed') GROUP BY podcast_id`,
			args:      []any{"pod-1"},
			wantIndex: "idx_podcast_episodes_active_dl",
		},
		{
			name:      "in-progress books",
			query:     `SELECT * FROM playback_progress WHERE username = ? AND is_finished = 0 AND (total_position_sec > 0 OR finish_count > 0) ORDER BY last_played_at DESC LIMIT 20`,
			args:      []any{"admin"},
			wantIndex: "idx_progress_user_inprog",
		},
		{
			name:      "active books by created_at",
			query:     `SELECT id, title FROM books WHERE status = 'active' ORDER BY created_at DESC, title ASC LIMIT 50 OFFSET 0`,
			args:      nil,
			wantIndex: "idx_books_status_created",
		},
	}
	for _, tc := range checks {
		plan := explain(tc.query, tc.args...)
		if !strings.Contains(plan, tc.wantIndex) {
			t.Errorf("%s: expected plan to use %s, got: %s", tc.name, tc.wantIndex, plan)
		}
	}
}

func TestConcurrentReadWriteStress(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	book := Book{ID: "bk-stress", Title: "并发测试", RelDir: "bk-stress"}
	eps := make([]Episode, 0, 10)
	for i := 1; i <= 10; i++ {
		eps = append(eps, Episode{
			ID:          fmt.Sprintf("ep-s-%d", i),
			Title:       fmt.Sprintf("Ep %d", i),
			FileName:    fmt.Sprintf("%02d.mp3", i),
			RelPath:     fmt.Sprintf("bk-stress/%02d.mp3", i),
			Duration:    300,
			Suffix:      "mp3",
			ContentType: "audio/mpeg",
		})
	}
	if err := st.UpsertBookWithEpisodes(ctx, book, eps); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}
	pod := &Podcast{ID: "pod-stress", FeedURL: "https://example.com/stress.xml", Title: "Stress Pod"}
	if err := st.UpsertPodcast(ctx, pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	podEps := []PodcastEpisode{
		{ID: "pep-s-1", GUID: "sg-1", Title: "S1", AudioURL: "https://example.com/s1.mp3", PublishedAt: time.Now().Unix(), Duration: 600},
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, pod.ID, podEps); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 64)

	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				if _, _, err := st.ListBooks(ctx, BookFilter{Username: "admin", Limit: 20}); err != nil {
					errCh <- err
					return
				}
				if _, err := st.GetRuntimeSettings(ctx); err != nil {
					errCh <- err
					return
				}
				if _, err := st.GetUserByUsername(ctx, "admin"); err != nil {
					errCh <- err
					return
				}
				if _, _, err := st.ListPodcastEpisodes(ctx, pod.ID, "admin", PodcastEpisodeQuery{Limit: 20}); err != nil {
					errCh <- err
					return
				}
				if _, err := st.GetStats(ctx, "admin"); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}

	for g := 0; g < 3; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				pos := float64((i%200)+id)
				nowMs := time.Now().UnixMilli()
				if err := st.SaveBookProgress(ctx, PlaybackProgress{
					Username:           "admin",
					BookID:             book.ID,
					CurrentEpisodeID:   "ep-s-1",
					EpisodePositionSec: pos,
					TotalPositionSec:   pos,
					ProgressRatio:      pos / 3000.0,
					PlaybackSpeed:      1.0,
					LastPlayedAt:       nowMs / 1000,
					UpdatedAt:          nowMs / 1000,
					UpdatedAtMs:        nowMs,
					ClientUpdatedAtMs:  nowMs,
					DeviceID:           fmt.Sprintf("dev-%d", id),
				}); err != nil {
					errCh <- err
					return
				}
				if err := st.SavePodcastProgress(ctx, PodcastProgress{
					Username:          "admin",
					PodcastID:         pod.ID,
					EpisodeID:         "pep-s-1",
					PositionSec:       pos,
					DurationSec:       600,
					ProgressRatio:     pos / 600.0,
					PlaybackSpeed:     1.0,
					LastPlayedAt:      nowMs / 1000,
					UpdatedAt:         nowMs / 1000,
					UpdatedAtMs:       nowMs,
					ClientUpdatedAtMs: nowMs,
					DeviceID:          fmt.Sprintf("dev-%d", id),
				}); err != nil {
					errCh <- err
					return
				}
				if _, err := st.UpsertPodcastEpisodes(ctx, pod.ID, podEps); err != nil {
					errCh <- err
					return
				}
			}
		}(g)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent read/write error: %v", err)
	}
}

func TestPodcastEpisodeCompactSQLProjection(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	pod := &Podcast{ID: "pod-compact", FeedURL: "https://example.com/c.xml", Title: "Compact Pod"}
	if err := st.UpsertPodcast(ctx, pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, pod.ID, []PodcastEpisode{
		{
			ID:              "pep-c-1",
			GUID:            "cg-1",
			Title:           "Compact Ep 1",
			Summary:         "long summary payload",
			DescriptionHTML: "<p>huge html body</p>",
			AudioURL:        "https://example.com/c1.mp3",
			PublishedAt:     time.Now().Unix(),
			Duration:        600,
		},
	}); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	fullEps, _, err := st.ListPodcastEpisodes(ctx, pod.ID, "admin", PodcastEpisodeQuery{Compact: false})
	if err != nil || len(fullEps) != 1 || fullEps[0].Summary != "long summary payload" || fullEps[0].DescriptionHTML != "<p>huge html body</p>" {
		t.Fatalf("expected full summary/html, got %+v err=%v", fullEps, err)
	}

	compactEps, _, err := st.ListPodcastEpisodes(ctx, pod.ID, "admin", PodcastEpisodeQuery{Compact: true})
	if err != nil || len(compactEps) != 1 || compactEps[0].Title != "Compact Ep 1" || compactEps[0].Duration != 600 || compactEps[0].Summary != "" || compactEps[0].DescriptionHTML != "" {
		t.Fatalf("expected compact ListPodcastEpisodes empty summary/html, got %+v err=%v", compactEps, err)
	}

	compactLatest, _, err := st.ListLatestPodcastEpisodes(ctx, "admin", PodcastLatestFilter{Compact: true, Limit: 10})
	if err != nil || len(compactLatest) != 1 || compactLatest[0].Title != "Compact Ep 1" || compactLatest[0].Summary != "" || compactLatest[0].DescriptionHTML != "" {
		t.Fatalf("expected compact ListLatestPodcastEpisodes empty summary/html, got %+v err=%v", compactLatest, err)
	}
}

func TestUserCRUDAndLifecycle(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	// Invalid username (contains '|', too short)
	if _, err := st.CreateUser(ctx, CreateUserInput{Username: "a|b", Password: "secret"}); err != ErrInvalidUsername {
		t.Fatalf("expected ErrInvalidUsername for pipe char, got %v", err)
	}
	if _, err := st.CreateUser(ctx, CreateUserInput{Username: "x", Password: "secret"}); err != ErrInvalidUsername {
		t.Fatalf("expected ErrInvalidUsername for short name, got %v", err)
	}

	// Case-insensitive duplicate with default admin
	if _, err := st.CreateUser(ctx, CreateUserInput{Username: "ADMIN", Password: "secret"}); err != ErrUserExists {
		t.Fatalf("expected ErrUserExists for case-insensitive duplicate, got %v", err)
	}

	// Create normal user hidden from login
	pHidden := UserPolicy{AllowAudiobooks: true, AllowPodcasts: false, HideFromLogin: true}
	bob, err := st.CreateUser(ctx, CreateUserInput{
		Username:    "bob",
		DisplayName: "Bob",
		Password:    "bob123",
		IsAdmin:     false,
		Policy:      &pHidden,
	})
	if err != nil {
		t.Fatalf("CreateUser bob: %v", err)
	}

	// ListPublicLoginUsers excludes hidden & disabled users
	pub, err := st.ListPublicLoginUsers(ctx)
	if err != nil || len(pub) != 1 || pub[0].Username != "admin" {
		t.Fatalf("expected only admin in public users, got %+v err=%v", pub, err)
	}

	// Cannot delete/disable/demote the last active admin
	admin, err := st.GetUserByUsername(ctx, "admin")
	if err != nil || admin == nil {
		t.Fatalf("GetUserByUsername admin: %v", err)
	}
	f, tr := false, true
	if _, err := st.UpdateUser(ctx, admin.ID, UpdateUserPatch{IsAdmin: &f}); err != ErrLastActiveAdmin {
		t.Fatalf("expected ErrLastActiveAdmin on demote, got %v", err)
	}
	if _, err := st.UpdateUser(ctx, admin.ID, UpdateUserPatch{IsDisabled: &tr}); err != ErrLastActiveAdmin {
		t.Fatalf("expected ErrLastActiveAdmin on disable, got %v", err)
	}
	if err := st.DeleteUser(ctx, admin.ID); err != ErrLastActiveAdmin {
		t.Fatalf("expected ErrLastActiveAdmin on delete, got %v", err)
	}

	// Disable increments token version
	prevVer := bob.TokenVersion
	bobDis, err := st.UpdateUser(ctx, bob.ID, UpdateUserPatch{IsDisabled: &tr})
	if err != nil || !bobDis.IsDisabled || bobDis.TokenVersion <= prevVer {
		t.Fatalf("expected disabled bob with bumped tokenVersion, got %+v err=%v", bobDis, err)
	}

	// Reset password & revoke tokens both increment token version
	bobReset, err := st.ResetUserPassword(ctx, bob.ID, "newbob")
	if err != nil || bobReset.TokenVersion <= bobDis.TokenVersion {
		t.Fatalf("expected bumped tokenVersion on reset, got %+v err=%v", bobReset, err)
	}
	bobRev, err := st.RevokeUserTokens(ctx, bob.ID)
	if err != nil || bobRev.TokenVersion <= bobReset.TokenVersion {
		t.Fatalf("expected bumped tokenVersion on revoke, got %+v err=%v", bobRev, err)
	}

	// Seed progress & bookmark for bob and ensure DeleteUser cleans them up
	if err := st.UpsertBookWithEpisodes(ctx, Book{
		ID: "bk-del-u", Title: "Del Book", RelDir: "bk-del-u", Status: "active",
	}, []Episode{
		{ID: "ep-del-u", Title: "Ch 1", FileName: "01.mp3", RelPath: "bk-del-u/01.mp3", Duration: 100, Suffix: "mp3", ContentType: "audio/mpeg"},
	}); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}
	if err := st.SaveBookProgress(ctx, PlaybackProgress{
		Username: "bob", BookID: "bk-del-u", CurrentEpisodeID: "ep-del-u", EpisodePositionSec: 20, TotalPositionSec: 20,
	}); err != nil {
		t.Fatalf("SaveBookProgress: %v", err)
	}
	if _, err := st.CreateBookmark(ctx, Bookmark{
		Username: "bob", BookID: "bk-del-u", EpisodeID: "ep-del-u", PositionSec: 15, Title: "BM",
	}); err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	if _, err := st.SetEpisodesPlayed(ctx, "bob", "bk-del-u", []string{"ep-del-u"}, true); err != nil {
		t.Fatalf("SetEpisodesPlayed: %v", err)
	}

	if err := st.DeleteUser(ctx, bob.ID); err != nil {
		t.Fatalf("DeleteUser bob: %v", err)
	}
	if u, _ := st.GetUserByID(ctx, bob.ID); u != nil {
		t.Fatalf("expected bob deleted, got %+v", u)
	}
	if p, _ := st.GetProgress(ctx, "bob", "bk-del-u"); p != nil {
		t.Fatalf("expected bob progress deleted, got %+v", p)
	}
	if bms, _ := st.ListBookmarks(ctx, "bob", "bk-del-u"); len(bms) != 0 {
		t.Fatalf("expected bob bookmarks deleted, got %+v", bms)
	}
	if played, _ := st.ListPlayedEpisodeIDs(ctx, "bob", "bk-del-u"); len(played) != 0 {
		t.Fatalf("expected bob played episodes deleted, got %+v", played)
	}
}

func TestSearchPodcastEpisodes(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	pod := Podcast{
		ID:      "pod-search-1",
		FeedURL: "https://example.com/search.xml",
		Title:   "深度科技电台",
		Author:  "张明",
	}
	if err := st.UpsertPodcast(ctx, &pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	eps := []PodcastEpisode{
		{
			ID:          "pe-s-1",
			PodcastID:   pod.ID,
			GUID:        "g1",
			Title:       "量子计算入门",
			Summary:     "聊聊超导量子比特",
			AudioURL:    "https://example.com/1.mp3",
			PublishedAt: 200,
		},
		{
			ID:          "pe-s-2",
			PodcastID:   pod.ID,
			GUID:        "g2",
			Title:       "普通日常闲聊",
			Summary:     "没有什么特别关键词",
			AudioURL:    "https://example.com/2.mp3",
			PublishedAt: 100,
		},
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, pod.ID, eps); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}
	if err := st.SavePodcastEpisodeAISummaryResult(ctx, "pe-s-2", pod.ID, "gpt-test", "本集深入探讨火星殖民与星舰推进", nil, nil); err != nil {
		t.Fatalf("SavePodcastEpisodeAISummaryResult: %v", err)
	}

	// Empty query returns empty without error
	emptyItems, emptyTotal, err := st.SearchPodcastEpisodes(ctx, "admin", "   ", 10)
	if err != nil || len(emptyItems) != 0 || emptyTotal != 0 {
		t.Fatalf("expected empty result for blank query, got len=%d total=%d err=%v", len(emptyItems), emptyTotal, err)
	}

	// Match by episode title
	byTitle, total, err := st.SearchPodcastEpisodes(ctx, "admin", "量子", 10)
	if err != nil || total != 1 || len(byTitle) != 1 || byTitle[0].ID != "pe-s-1" {
		t.Fatalf("title search unexpected: total=%d len=%d err=%v", total, len(byTitle), err)
	}

	// Match by podcast title (hits both episodes)
	byPod, total, err := st.SearchPodcastEpisodes(ctx, "admin", "深度科技", 1)
	if err != nil || total != 2 || len(byPod) != 1 || byPod[0].ID != "pe-s-1" {
		t.Fatalf("podcast title search unexpected: total=%d len=%d err=%v", total, len(byPod), err)
	}

	// Match by completed AI overview
	byAI, total, err := st.SearchPodcastEpisodes(ctx, "admin", "火星殖民", 10)
	if err != nil || total != 1 || len(byAI) != 1 || byAI[0].ID != "pe-s-2" {
		t.Fatalf("AI overview search unexpected: total=%d len=%d err=%v", total, len(byAI), err)
	}
}

func TestListeningStatsAndHistory(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	if err := st.UpsertBookWithEpisodes(ctx, Book{
		ID: "bk-stat-1", Title: "沙丘", Author: "弗兰克", Narrator: "播讲者A",
		RelDir: "bk-stat-1", EpisodeCount: 1, TotalDuration: 600, Status: "active",
	}, []Episode{
		{ID: "ep-stat-1", Title: "第一章", FileName: "01.mp3", RelPath: "bk-stat-1/01.mp3", Duration: 600, Suffix: "mp3", ContentType: "audio/mpeg"},
	}); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}
	pod := Podcast{ID: "pod-stat-1", FeedURL: "https://example.com/stat.xml", Title: "技术播客", Author: "主播X"}
	if err := st.UpsertPodcast(ctx, &pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, pod.ID, []PodcastEpisode{
		{ID: "pe-stat-1", PodcastID: pod.ID, GUID: "gs1", Title: "第 1 期", AudioURL: "https://example.com/s1.mp3", PublishedAt: 100},
	}); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	now := time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)
	// Two book deltas within 10 minutes merge into one session (120 + 60 = 180s)
	if err := st.RecordListeningDelta(ctx, ListeningDeltaInput{
		Username: "admin", MediaType: "book", BookID: "bk-stat-1", EpisodeID: "ep-stat-1",
		ListenedSec: 120, Source: "web", AtUnix: now.Add(-5 * time.Minute).Unix(),
	}); err != nil {
		t.Fatalf("RecordListeningDelta 1: %v", err)
	}
	if err := st.RecordListeningDelta(ctx, ListeningDeltaInput{
		Username: "admin", MediaType: "book", BookID: "bk-stat-1", EpisodeID: "ep-stat-1",
		ListenedSec: 60, Completed: true, Source: "web", AtUnix: now.Unix(),
	}); err != nil {
		t.Fatalf("RecordListeningDelta 2: %v", err)
	}
	// Podcast delta yesterday
	if err := st.RecordListeningDelta(ctx, ListeningDeltaInput{
		Username: "admin", MediaType: "podcast", PodcastID: pod.ID, EpisodeID: "pe-stat-1",
		ListenedSec: 240, Source: "abs", AtUnix: now.AddDate(0, 0, -1).Unix(),
	}); err != nil {
		t.Fatalf("RecordListeningDelta 3: %v", err)
	}

	ov, err := st.GetListeningStats(ctx, ListeningStatsFilter{
		Username: "admin", RangeKey: "7d", TZOffsetMin: 0, AllowBooks: true, AllowPodcasts: true, Now: now,
	})
	if err != nil {
		t.Fatalf("GetListeningStats: %v", err)
	}
	if ov.Summary.TotalSec != 420 || ov.Summary.BookSec != 180 || ov.Summary.PodcastSec != 240 {
		t.Fatalf("unexpected totals: %+v", ov.Summary)
	}
	if ov.Summary.SessionCount != 2 || ov.Summary.ActiveDays != 2 || ov.Summary.CurrentStreakDays != 2 || ov.Summary.LongestStreakDays != 2 {
		t.Fatalf("unexpected session/streak stats: %+v", ov.Summary)
	}
	if len(ov.DailyTrend) != 7 || len(ov.HourlyDistribution) != 24 {
		t.Fatalf("unexpected trend/hourly len: %d / %d", len(ov.DailyTrend), len(ov.HourlyDistribution))
	}
	if len(ov.TopBooks) != 1 || ov.TopBooks[0].ListenedSec != 180 || len(ov.TopAuthors) != 1 || len(ov.TopNarrators) != 1 {
		t.Fatalf("unexpected top books/facets: %+v %+v %+v", ov.TopBooks, ov.TopAuthors, ov.TopNarrators)
	}
	if len(ov.TopPodcasts) != 1 || ov.TopPodcasts[0].ListenedSec != 240 {
		t.Fatalf("unexpected top podcasts: %+v", ov.TopPodcasts)
	}

	// Permission scoped stats (books only)
	bookOnly, err := st.GetListeningStats(ctx, ListeningStatsFilter{
		Username: "admin", RangeKey: "7d", TZOffsetMin: 0, AllowBooks: true, AllowPodcasts: false, Now: now,
	})
	if err != nil || bookOnly.Summary.PodcastSec != 0 || bookOnly.Summary.TotalSec != 180 || len(bookOnly.TopPodcasts) != 0 {
		t.Fatalf("unexpected book-only stats: %+v err=%v", bookOnly, err)
	}

	// History pagination
	hist, total, err := st.ListListeningHistory(ctx, "admin", "all", true, true, 0, 1)
	if err != nil || total != 2 || len(hist) != 1 || hist[0].MediaType != "book" || !hist[0].Completed {
		t.Fatalf("unexpected history page: total=%d items=%+v err=%v", total, hist, err)
	}
}

func TestPodcastQueueCRUDAndUserDelete(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	u, err := st.CreateUser(ctx, CreateUserInput{Username: "queuer", Password: "password123"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	pod := Podcast{ID: "pod-q-1", FeedURL: "https://example.com/q.xml", Title: "队列播客", Author: "主播Q"}
	if err := st.UpsertPodcast(ctx, &pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, pod.ID, []PodcastEpisode{
		{ID: "pe-q-1", PodcastID: pod.ID, GUID: "gq1", Title: "Q1", AudioURL: "https://example.com/q1.mp3", PublishedAt: 10},
		{ID: "pe-q-2", PodcastID: pod.ID, GUID: "gq2", Title: "Q2", AudioURL: "https://example.com/q2.mp3", PublishedAt: 20},
		{ID: "pe-q-3", PodcastID: pod.ID, GUID: "gq3", Title: "Q3", AudioURL: "https://example.com/q3.mp3", PublishedAt: 30},
	}); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	// Non-existent episode returns sql.ErrNoRows
	if _, err := st.EnqueuePodcastQueueItem(ctx, "queuer", "missing", "last"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected ErrNoRows for missing episode, got %v", err)
	}

	// Enqueue last, then next, then move existing to next (dedup)
	if _, err := st.EnqueuePodcastQueueItem(ctx, "queuer", "pe-q-1", "last"); err != nil {
		t.Fatalf("enqueue 1: %v", err)
	}
	if _, err := st.EnqueuePodcastQueueItem(ctx, "queuer", "pe-q-2", "last"); err != nil {
		t.Fatalf("enqueue 2: %v", err)
	}
	q, err := st.EnqueuePodcastQueueItem(ctx, "queuer", "pe-q-3", "next")
	if err != nil || len(q.Items) != 3 || q.Items[0].ID != "pe-q-3" || q.Items[1].ID != "pe-q-1" || q.Items[2].ID != "pe-q-2" {
		t.Fatalf("unexpected queue order: %+v err=%v", q, err)
	}
	q, err = st.EnqueuePodcastQueueItem(ctx, "queuer", "pe-q-2", "next")
	if err != nil || len(q.Items) != 3 || q.Items[0].ID != "pe-q-2" {
		t.Fatalf("expected dedup move to head: %+v err=%v", q, err)
	}

	// Remove one
	q, err = st.RemovePodcastQueueItem(ctx, "queuer", "pe-q-1")
	if err != nil || len(q.Items) != 2 || q.Items[0].ID != "pe-q-2" || q.Items[1].ID != "pe-q-3" {
		t.Fatalf("unexpected queue after remove: %+v err=%v", q, err)
	}

	// Delete user cleans up queue & listening events
	_ = st.RecordListeningDelta(ctx, ListeningDeltaInput{
		Username: "queuer", MediaType: "podcast", PodcastID: pod.ID, EpisodeID: "pe-q-2", ListenedSec: 60,
	})
	if err := st.DeleteUser(ctx, u.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	afterQ, err := st.GetPodcastQueue(ctx, "queuer")
	if err != nil || len(afterQ.Items) != 0 {
		t.Fatalf("expected empty queue after user delete: %+v err=%v", afterQ, err)
	}
	if _, total, err := st.ListListeningHistory(ctx, "queuer", "all", true, true, 0, 10); err != nil || total != 0 {
		t.Fatalf("expected listening events deleted: total=%d err=%v", total, err)
	}
}

func TestPodcastQueueConcurrentMutations(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	if _, err := st.CreateUser(ctx, CreateUserInput{Username: "conc-queuer", Password: "password123"}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	pod := Podcast{ID: "pod-conc-1", FeedURL: "https://example.com/conc.xml", Title: "并发播客", Author: "主播C"}
	if err := st.UpsertPodcast(ctx, &pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	const totalEps = 16
	eps := make([]PodcastEpisode, 0, totalEps)
	for i := 1; i <= totalEps; i++ {
		id := fmt.Sprintf("pe-conc-%02d", i)
		eps = append(eps, PodcastEpisode{
			ID: id, PodcastID: pod.ID, GUID: "g-" + id, Title: id,
			AudioURL: "https://example.com/" + id + ".mp3", PublishedAt: int64(i),
		})
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, pod.ID, eps); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	// Pre-seed two episodes that will be removed concurrently while others are enqueued.
	removeTargets := map[string]bool{"pe-conc-01": true, "pe-conc-02": true}
	if _, err := st.SavePodcastQueue(ctx, "conc-queuer", []string{"pe-conc-01", "pe-conc-02"}); err != nil {
		t.Fatalf("SavePodcastQueue seed: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, totalEps)
	for i := 1; i <= totalEps; i++ {
		id := fmt.Sprintf("pe-conc-%02d", i)
		wg.Add(1)
		go func(epID string) {
			defer wg.Done()
			var err error
			if removeTargets[epID] {
				_, err = st.RemovePodcastQueueItem(ctx, "conc-queuer", epID)
			} else {
				_, err = st.EnqueuePodcastQueueItem(ctx, "conc-queuer", epID, "last")
			}
			if err != nil {
				errCh <- err
			}
		}(id)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent queue mutation failed: %v", err)
	}

	q, err := st.GetPodcastQueue(ctx, "conc-queuer")
	if err != nil {
		t.Fatalf("GetPodcastQueue: %v", err)
	}
	got := make(map[string]bool, len(q.Items))
	for _, it := range q.Items {
		if got[it.ID] {
			t.Fatalf("duplicate episode in queue: %s", it.ID)
		}
		got[it.ID] = true
	}
	if len(q.Items) != totalEps-len(removeTargets) {
		t.Fatalf("lost update detected: want %d items, got %d (%v)", totalEps-len(removeTargets), len(q.Items), got)
	}
	for i := 1; i <= totalEps; i++ {
		id := fmt.Sprintf("pe-conc-%02d", i)
		if removeTargets[id] && got[id] {
			t.Fatalf("expected removed episode %s to be absent", id)
		}
		if !removeTargets[id] && !got[id] {
			t.Fatalf("expected enqueued episode %s to be present", id)
		}
	}
}

func TestOnRuntimeSettingsChangeHook(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	var notified config.RuntimeSettings
	calls := 0
	st.OnRuntimeSettingsChange(func(latest config.RuntimeSettings) {
		calls++
		// Verify calling GetRuntimeSettings inside callback does not deadlock.
		fetched, err := st.GetRuntimeSettings(ctx)
		if err != nil {
			t.Errorf("GetRuntimeSettings in hook: %v", err)
		}
		if len(fetched.ScraperSources) != len(latest.ScraperSources) {
			t.Errorf("hook received stale settings: got=%v fetched=%v", latest.ScraperSources, fetched.ScraperSources)
		}
		notified = latest
		// Mutating callback slice must not affect cached store settings.
		if len(latest.ScraperSources) > 0 {
			latest.ScraperSources[0] = "mutated"
		}
	})

	rt := config.DefaultRuntimeSettings()
	rt.AutoScrapeIntervalSec = 1 // should clamp to 5
	rt.ScraperSources = []string{"douban", "ximalaya"}
	if err := st.SaveRuntimeSettings(ctx, rt); err != nil {
		t.Fatalf("SaveRuntimeSettings: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected hook called once, got %d", calls)
	}
	if notified.AutoScrapeIntervalSec != 5 {
		t.Fatalf("expected clamped interval 5, got %d", notified.AutoScrapeIntervalSec)
	}
	cached, err := st.GetRuntimeSettings(ctx)
	if err != nil {
		t.Fatalf("GetRuntimeSettings: %v", err)
	}
	if len(cached.ScraperSources) != 2 || cached.ScraperSources[0] != "ximalaya" || cached.ScraperSources[1] != "douban" {
		t.Fatalf("expected isolated canonical scraper sources [ximalaya douban], got %v", cached.ScraperSources)
	}
}
