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
	if pr2.CurrentEpisodeID != "ep-3" || math.Abs(pr2.EpisodePositionSec-50.0) > 0.01 {
		t.Fatalf("expected ep-3 @ 50s, got %s @ %v", pr2.CurrentEpisodeID, pr2.EpisodePositionSec)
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
