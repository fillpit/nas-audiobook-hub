package playback

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
	"nas-audiobook-hub/internal/db"
)

type fakeBook struct {
	totalDuration int
	episodes      []db.Episode
}

type fakeStore struct {
	mu          sync.Mutex
	books       map[string]fakeBook
	bookProg    map[string]db.PlaybackProgress
	played      map[string]map[string]bool
	podDur      map[string]struct {
		podcastID string
		duration  int
	}
	podProg map[string]db.PodcastProgress
	deltas  []db.ListeningDeltaInput
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		books:    make(map[string]fakeBook),
		bookProg: make(map[string]db.PlaybackProgress),
		played:   make(map[string]map[string]bool),
		podDur: make(map[string]struct {
			podcastID string
			duration  int
		}),
		podProg: make(map[string]db.PodcastProgress),
	}
}

func (f *fakeStore) addBook(bookID string, eps []db.Episode) {
	f.mu.Lock()
	defer f.mu.Unlock()
	offset := 0
	stored := make([]db.Episode, len(eps))
	for i, ep := range eps {
		ep.BookID = bookID
		ep.IndexNum = i + 1
		ep.StartOffset = offset
		offset += ep.Duration
		stored[i] = ep
	}
	f.books[bookID] = fakeBook{totalDuration: offset, episodes: stored}
}

func (f *fakeStore) addPodcastEpisode(podID, epID string, duration int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.podDur[epID] = struct {
		podcastID string
		duration  int
	}{podcastID: podID, duration: duration}
}

func userBookKey(username, bookID string) string { return username + "\x00" + bookID }
func userEpKey(username, epID string) string     { return username + "\x00" + epID }

func (f *fakeStore) UpdateBookProgressTx(
	_ context.Context,
	username, bookID string,
	fn func(tx db.BookProgressTx) (db.PlaybackProgress, bool, bool, error),
) (db.PlaybackProgress, int, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	bk, ok := f.books[bookID]
	if !ok {
		return db.PlaybackProgress{}, 0, false, sql.ErrNoRows
	}
	var existing *db.PlaybackProgress
	if p, has := f.bookProg[userBookKey(username, bookID)]; has {
		cp := p
		existing = &cp
	}
	ptx := db.BookProgressTx{
		BookTotalDuration: bk.totalDuration,
		Existing:          existing,
		LoadEpisode: func(episodeID string) (db.Episode, bool, error) {
			for _, ep := range bk.episodes {
				if ep.ID == episodeID {
					return ep, true, nil
				}
			}
			return db.Episode{}, false, nil
		},
		LoadSpans: func() ([]db.Episode, error) {
			out := make([]db.Episode, len(bk.episodes))
			copy(out, bk.episodes)
			return out, nil
		},
		FirstEpisode: func() (db.Episode, bool, error) {
			if len(bk.episodes) == 0 {
				return db.Episode{}, false, nil
			}
			return bk.episodes[0], true, nil
		},
		LastEpisode: func() (db.Episode, bool, error) {
			if len(bk.episodes) == 0 {
				return db.Episode{}, false, nil
			}
			return bk.episodes[len(bk.episodes)-1], true, nil
		},
	}
	next, persist, clearPlayed, err := fn(ptx)
	if err != nil {
		return db.PlaybackProgress{}, 0, false, err
	}
	if !persist {
		return next, bk.totalDuration, false, nil
	}
	f.bookProg[userBookKey(username, bookID)] = next
	if clearPlayed {
		delete(f.played, userBookKey(username, bookID))
	}
	return next, bk.totalDuration, true, nil
}

func (f *fakeStore) UpdatePodcastProgressTx(
	_ context.Context,
	username, episodeID string,
	fn func(tx db.PodcastProgressTx) (db.PodcastProgress, bool, error),
) (db.PodcastProgress, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	meta, ok := f.podDur[episodeID]
	if !ok {
		return db.PodcastProgress{}, false, sql.ErrNoRows
	}
	var existing *db.PodcastProgress
	if p, has := f.podProg[userEpKey(username, episodeID)]; has {
		cp := p
		existing = &cp
	}
	next, persist, err := fn(db.PodcastProgressTx{
		PodcastID:       meta.podcastID,
		EpisodeDuration: meta.duration,
		Existing:        existing,
	})
	if err != nil {
		return db.PodcastProgress{}, false, err
	}
	if !persist {
		return next, false, nil
	}
	f.podProg[userEpKey(username, episodeID)] = next
	return next, true, nil
}

func (f *fakeStore) orderedPlayedLocked(username, bookID string) []string {
	set := f.played[userBookKey(username, bookID)]
	bk := f.books[bookID]
	ids := make([]string, 0, len(set))
	for _, ep := range bk.episodes {
		if set[ep.ID] {
			ids = append(ids, ep.ID)
		}
	}
	return ids
}

func (f *fakeStore) ListPlayedEpisodeIDs(_ context.Context, username, bookID string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.orderedPlayedLocked(username, bookID), nil
}

func (f *fakeStore) RecordListeningDelta(_ context.Context, in db.ListeningDeltaInput) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deltas = append(f.deltas, in)
	return nil
}

func (f *fakeStore) SetEpisodesPlayed(_ context.Context, username, bookID string, episodeIDs []string, played bool) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	bk := f.books[bookID]
	valid := make(map[string]bool, len(bk.episodes))
	for _, ep := range bk.episodes {
		valid[ep.ID] = true
	}
	key := userBookKey(username, bookID)
	if f.played[key] == nil {
		f.played[key] = make(map[string]bool)
	}
	for _, id := range episodeIDs {
		if !valid[id] {
			continue
		}
		if played {
			f.played[key][id] = true
		} else {
			delete(f.played[key], id)
		}
	}
	return f.orderedPlayedLocked(username, bookID), nil
}

func (f *fakeStore) MarkEpisodesPlayedUpTo(_ context.Context, username, bookID, targetEpisodeID string, includeTarget bool) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	bk := f.books[bookID]
	targetIdx := 0
	for _, ep := range bk.episodes {
		if ep.ID == targetEpisodeID {
			targetIdx = ep.IndexNum
			break
		}
	}
	if targetIdx == 0 {
		return nil, sql.ErrNoRows
	}
	key := userBookKey(username, bookID)
	if f.played[key] == nil {
		f.played[key] = make(map[string]bool)
	}
	for _, ep := range bk.episodes {
		if ep.IndexNum < targetIdx || (includeTarget && ep.IndexNum == targetIdx) {
			f.played[key][ep.ID] = true
		}
	}
	return f.orderedPlayedLocked(username, bookID), nil
}

func (f *fakeStore) ResetPlayedEpisodes(_ context.Context, username, bookID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.played, userBookKey(username, bookID))
	return nil
}

func floatPtr(v float64) *float64 { return &v }
func int64Ptr(v int64) *int64     { return &v }
func boolPtr(v bool) *bool        { return &v }

func TestBookProgressRulesAndConflictWindow(t *testing.T) {
	ctx := context.Background()
	now := time.UnixMilli(1700000010000)
	fs := newFakeStore()
	fs.addBook("book-1", []db.Episode{
		{ID: "ep-1", Duration: 100},
		{ID: "ep-2", Duration: 200},
		{ID: "ep-3", Duration: 300},
	})
	mgr := NewManager(fs, WithClock(func() time.Time { return now }))

	// Episode position -> total position & episode index
	res, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:           "alice",
		BookID:             "book-1",
		EpisodeID:          "ep-2",
		EpisodePositionSec: floatPtr(45.5),
		PlaybackSpeed:      floatPtr(1.5),
		ClientUpdatedAtMs:  int64Ptr(1700000010000),
		DeviceID:           "web-1",
	})
	if err != nil || !res.Applied || res.Stale {
		t.Fatalf("unexpected initial write: res=%+v err=%v", res, err)
	}
	if res.Progress.CurrentEpisodeIndex != 2 || math.Abs(res.Progress.TotalPositionSec-145.5) > 0.01 || res.BookTotalDuration != 600 {
		t.Fatalf("unexpected normalized progress: %+v dur=%d", res.Progress, res.BookTotalDuration)
	}

	// Future client timestamp is clamped to now + MaxClientClockSkewMs.
	future := now.UnixMilli() + MaxClientClockSkewMs + 99999
	resFuture, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:          "alice",
		BookID:            "book-1",
		TotalPositionSec:  floatPtr(350),
		PlaybackSpeed:     floatPtr(9.9), // out of range -> ignored
		ClientUpdatedAtMs: int64Ptr(future),
		DeviceID:          "ios-1",
	})
	if err != nil || !resFuture.Applied {
		t.Fatalf("future write failed: res=%+v err=%v", resFuture, err)
	}
	if resFuture.Progress.ClientUpdatedAtMs != now.UnixMilli()+MaxClientClockSkewMs {
		t.Fatalf("expected clamped future ts, got %d", resFuture.Progress.ClientUpdatedAtMs)
	}
	if resFuture.Progress.PlaybackSpeed != 1.5 {
		t.Fatalf("expected out-of-range speed ignored, got %v", resFuture.Progress.PlaybackSpeed)
	}
	if resFuture.Progress.CurrentEpisodeID != "ep-3" || resFuture.Progress.CurrentEpisodeIndex != 3 || math.Abs(resFuture.Progress.EpisodePositionSec-50) > 0.01 {
		t.Fatalf("expected ep-3 @ 50s, got %+v", resFuture.Progress)
	}

	// Boundary test around StaleToleranceMs (2000ms)
	existingMs := resFuture.Progress.ClientUpdatedAtMs
	resWithin, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:          "alice",
		BookID:            "book-1",
		TotalPositionSec:  floatPtr(120),
		ClientUpdatedAtMs: int64Ptr(existingMs - 1999),
		DeviceID:          "ios-2",
	})
	if err != nil || !resWithin.Applied || resWithin.Stale {
		t.Fatalf("expected -1999ms write accepted, got res=%+v err=%v", resWithin, err)
	}

	existingMs = resWithin.Progress.ClientUpdatedAtMs
	resStale, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:          "alice",
		BookID:            "book-1",
		TotalPositionSec:  floatPtr(10),
		ClientUpdatedAtMs: int64Ptr(existingMs - 2001),
		DeviceID:          "web-old",
	})
	if err != nil || resStale.Applied || !resStale.Stale {
		t.Fatalf("expected -2001ms write rejected as stale, got res=%+v err=%v", resStale, err)
	}
	if math.Abs(resStale.Progress.TotalPositionSec-120) > 0.01 {
		t.Fatalf("expected stale response to keep existing 120s, got %v", resStale.Progress.TotalPositionSec)
	}

	// Force overrides stale check
	resForce, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:          "alice",
		BookID:            "book-1",
		TotalPositionSec:  floatPtr(10),
		ClientUpdatedAtMs: int64Ptr(existingMs - 2001),
		DeviceID:          "web-force",
		Force:             true,
	})
	if err != nil || !resForce.Applied || resForce.Stale || math.Abs(resForce.Progress.TotalPositionSec-10) > 0.01 {
		t.Fatalf("expected forced write accepted at 10s, got res=%+v err=%v", resForce, err)
	}
}

func TestBookFinishRelistenAndPlayedEpisodes(t *testing.T) {
	ctx := context.Background()
	now := time.UnixMilli(1700000020000)
	fs := newFakeStore()
	fs.addBook("book-r", []db.Episode{
		{ID: "r1", Duration: 100},
		{ID: "r2", Duration: 100},
		{ID: "r3", Duration: 100},
		{ID: "r4", Duration: 100},
	})
	mgr := NewManager(fs, WithClock(func() time.Time { return now }))

	ch, cancel := mgr.Subscribe("alice")
	defer cancel()

	// Finish once -> finishCount=1
	r1, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:      "alice",
		BookID:        "book-r",
		PlaybackSpeed: floatPtr(1.25),
		IsFinished:    boolPtr(true),
		Force:         true,
	})
	if err != nil || !r1.Progress.IsFinished || r1.Progress.FinishCount != 1 {
		t.Fatalf("expected finishCount=1, got %+v err=%v", r1, err)
	}
	<-ch

	// Repeat finish does not double-increment finishCount
	rRepeat, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:   "alice",
		BookID:     "book-r",
		IsFinished: boolPtr(true),
		Force:      true,
	})
	if err != nil || rRepeat.Progress.FinishCount != 1 {
		t.Fatalf("expected finishCount to stay 1, got %+v err=%v", rRepeat, err)
	}
	<-ch

	// Playing a non-end position clears sticky isFinished while keeping finishCount=1
	rJump, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:           "alice",
		BookID:             "book-r",
		EpisodeID:          "r3",
		EpisodePositionSec: floatPtr(25),
		Force:              true,
	})
	if err != nil || rJump.Progress.IsFinished || rJump.Progress.FinishCount != 1 {
		t.Fatalf("expected auto-clear isFinished preserving finishCount=1, got %+v err=%v", rJump, err)
	}
	<-ch

	// Finish again -> finishCount=2, then UndoFinish -> finishCount=1
	r2, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:   "alice",
		BookID:     "book-r",
		IsFinished: boolPtr(true),
		Force:      true,
	})
	if err != nil || r2.Progress.FinishCount != 2 {
		t.Fatalf("expected finishCount=2, got %+v err=%v", r2, err)
	}
	<-ch

	rUndo, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:   "alice",
		BookID:     "book-r",
		IsFinished: boolPtr(false),
		UndoFinish: true,
		Force:      true,
	})
	if err != nil || rUndo.Progress.IsFinished || rUndo.Progress.FinishCount != 1 || rUndo.Progress.TotalPositionSec != 225 {
		t.Fatalf("expected undo finish to preserve non-end pos 225s & decrement finishCount=1, got %+v err=%v", rUndo, err)
	}
	<-ch

	// Played episodes mutations
	ids, err := mgr.UpdatePlayedEpisodes(ctx, PlayedEpisodesInput{
		Username:   "alice",
		BookID:     "book-r",
		Action:     "mark",
		EpisodeID:  "r1",
		EpisodeIDs: []string{"r3"},
		DeviceID:   "web-1",
	})
	if err != nil || !slices.Equal(ids, []string{"r1", "r3"}) {
		t.Fatalf("unexpected mark result: ids=%v err=%v", ids, err)
	}
	evt := <-ch
	if evt.MediaType != "book_chapters" || !evt.PlayedEpisodesChanged || !slices.Equal(evt.PlayedEpisodeIDs, []string{"r1", "r3"}) {
		t.Fatalf("unexpected played-episodes event: %+v", evt)
	}

	if _, err := mgr.UpdatePlayedEpisodes(ctx, PlayedEpisodesInput{Username: "alice", BookID: "book-r", Action: "mark_up_to"}); !errors.Is(err, ErrMissingEpisodeID) {
		t.Fatalf("expected ErrMissingEpisodeID, got %v", err)
	}
	if _, err := mgr.UpdatePlayedEpisodes(ctx, PlayedEpisodesInput{Username: "alice", BookID: "book-r", Action: "bogus"}); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction, got %v", err)
	}

	// Relisten clears played episodes, resets to r1 @ 0, preserves finishCount and speed
	relPr, err := mgr.RelistenBook(ctx, RelistenInput{Username: "alice", BookID: "book-r", DeviceID: "web-1"})
	if err != nil {
		t.Fatalf("RelistenBook: %v", err)
	}
	if relPr.CurrentEpisodeID != "r1" || relPr.TotalPositionSec != 0 || relPr.IsFinished || relPr.FinishCount != 1 || relPr.PlaybackSpeed != 1.25 {
		t.Fatalf("unexpected relisten progress: %+v", relPr)
	}
	relEvt := <-ch
	if !relEvt.PlayedEpisodesChanged || len(relEvt.PlayedEpisodeIDs) != 0 || relEvt.MediaType != "book" {
		t.Fatalf("unexpected relisten event: %+v", relEvt)
	}
}

func TestPodcastProgressRules(t *testing.T) {
	ctx := context.Background()
	now := time.UnixMilli(1700000030000)
	fs := newFakeStore()
	fs.addPodcastEpisode("pod-1", "pep-1", 600)
	mgr := NewManager(fs, WithClock(func() time.Time { return now }))

	// Duration falls back to episode duration; near-end (<=10s left) auto-finishes.
	res, err := mgr.RecordPodcastProgress(ctx, PodcastProgressInput{
		Username:          "alice",
		EpisodeID:         "pep-1",
		PositionSec:       592,
		ClientUpdatedAtMs: int64Ptr(1700000030000),
		DeviceID:          "ios-1",
	})
	if err != nil || !res.Applied || res.Progress.DurationSec != 600 || !res.Progress.IsFinished || res.Progress.ProgressRatio != 1.0 {
		t.Fatalf("expected podcast near-end auto-finish, got res=%+v err=%v", res, err)
	}

	// Stale rejected
	resStale, err := mgr.RecordPodcastProgress(ctx, PodcastProgressInput{
		Username:          "alice",
		EpisodeID:         "pep-1",
		PositionSec:       30,
		ClientUpdatedAtMs: int64Ptr(1700000025000),
		DeviceID:          "web-1",
	})
	if err != nil || resStale.Applied || !resStale.Stale || resStale.Progress.PositionSec != 592 {
		t.Fatalf("expected stale podcast write rejected, got res=%+v err=%v", resStale, err)
	}

	// Unmark finished at position 0 resets ratio and position
	resUnmark, err := mgr.RecordPodcastProgress(ctx, PodcastProgressInput{
		Username:    "alice",
		EpisodeID:   "pep-1",
		PositionSec: 0,
		IsFinished:  boolPtr(false),
		Force:       true,
	})
	if err != nil || !resUnmark.Applied || resUnmark.Progress.IsFinished || resUnmark.Progress.PositionSec != 0 || resUnmark.Progress.ProgressRatio != 0 {
		t.Fatalf("expected podcast unmark reset, got res=%+v err=%v", resUnmark, err)
	}
}

func TestSessionSlidingTTLAndCrossUserCloseIsolation(t *testing.T) {
	ctx := context.Background()
	cur := time.Unix(1700000000, 0)
	fs := newFakeStore()
	fs.addBook("book-s", []db.Episode{{ID: "es-1", Duration: 500}})
	mgr := NewManager(fs, WithClock(func() time.Time { return cur }), WithSessionTTL(24*time.Hour))

	sess := mgr.OpenBookSession("alice", "book-s", "ios-alice")

	// Cross-user close must NOT delete Alice's session or record progress.
	if err := mgr.CloseSession(ctx, "bob", sess.ID, SessionProgressInput{CurrentTime: floatPtr(42)}); err != nil {
		t.Fatalf("cross-user CloseSession returned error: %v", err)
	}
	if _, exists := fs.bookProg[userBookKey("bob", "book-s")]; exists {
		t.Fatalf("cross-user CloseSession leaked progress write for bob")
	}
	if _, exists := fs.bookProg[userBookKey("alice", "book-s")]; exists {
		t.Fatalf("cross-user CloseSession leaked progress write for alice")
	}

	// Advance 23h -> SyncSession succeeds and slides expiration forward.
	cur = cur.Add(23 * time.Hour)
	if err := mgr.SyncSession(ctx, "alice", sess.ID, SessionProgressInput{CurrentTime: floatPtr(120)}); err != nil {
		t.Fatalf("expected SyncSession valid at 23h, got %v", err)
	}
	if got := fs.bookProg[userBookKey("alice", "book-s")]; got.TotalPositionSec != 120 || got.DeviceID != "ios-alice" {
		t.Fatalf("unexpected synced progress: %+v", got)
	}

	// Advance another 23h (46h since open, 23h since sync) -> still alive.
	cur = cur.Add(23 * time.Hour)
	if err := mgr.SyncSession(ctx, "alice", sess.ID, SessionProgressInput{CurrentTime: floatPtr(200)}); err != nil {
		t.Fatalf("expected sliding TTL to keep session alive, got %v", err)
	}

	// Close by owner records final progress and removes session; second close is idempotent.
	if err := mgr.CloseSession(ctx, "alice", sess.ID, SessionProgressInput{CurrentTime: floatPtr(250)}); err != nil {
		t.Fatalf("owner CloseSession failed: %v", err)
	}
	if got := fs.bookProg[userBookKey("alice", "book-s")]; got.TotalPositionSec != 250 {
		t.Fatalf("expected final close progress 250s, got %+v", got)
	}
	if err := mgr.CloseSession(ctx, "alice", sess.ID, SessionProgressInput{CurrentTime: floatPtr(300)}); err != nil {
		t.Fatalf("repeated CloseSession must be idempotent, got %v", err)
	}
	if err := mgr.SyncSession(ctx, "alice", sess.ID, SessionProgressInput{CurrentTime: floatPtr(300)}); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound after close, got %v", err)
	}

	// Expiration test: 24h+1s idle expires lazily.
	sess2 := mgr.OpenBookSession("alice", "book-s", "ios-2")
	cur = cur.Add(24*time.Hour + time.Second)
	if err := mgr.SyncSession(ctx, "alice", sess2.ID, SessionProgressInput{CurrentTime: floatPtr(10)}); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound after TTL expiry, got %v", err)
	}
}

func TestEventFanoutStaleSuppressionAndNonBlocking(t *testing.T) {
	ctx := context.Background()
	now := time.UnixMilli(1700000050000)
	fs := newFakeStore()
	fs.addBook("book-e", []db.Episode{{ID: "ee-1", Duration: 500}})
	mgr := NewManager(fs, WithClock(func() time.Time { return now }))

	ch, cancel := mgr.Subscribe("alice")

	// Fill subscriber buffer (capacity 16) plus extra writes -> must never block.
	for i := 1; i <= 25; i++ {
		_, err := mgr.RecordBookProgress(ctx, BookProgressInput{
			Username:          "alice",
			BookID:            "book-e",
			TotalPositionSec:  floatPtr(float64(i * 10)),
			ClientUpdatedAtMs: int64Ptr(1700000050000 + int64(i*1000)),
		})
		if err != nil {
			t.Fatalf("write %d failed: %v", i, err)
		}
	}

	// Drain buffer.
	drained := 0
	for {
		select {
		case <-ch:
			drained++
		default:
			goto doneDrain
		}
	}
doneDrain:
	if drained != 16 {
		t.Fatalf("expected 16 buffered events, drained %d", drained)
	}

	// Stale write must NOT emit any event.
	res, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:          "alice",
		BookID:            "book-e",
		TotalPositionSec:  floatPtr(5),
		ClientUpdatedAtMs: int64Ptr(1700000000000),
	})
	if err != nil || res.Applied || !res.Stale {
		t.Fatalf("expected stale write, got %+v err=%v", res, err)
	}
	select {
	case evt := <-ch:
		t.Fatalf("stale write must not publish event, got %+v", evt)
	default:
	}

	// Unsubscribed channel receives no further events.
	cancel()
	_, err = mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:          "alice",
		BookID:            "book-e",
		TotalPositionSec:  floatPtr(300),
		ClientUpdatedAtMs: int64Ptr(1700000090000),
	})
	if err != nil {
		t.Fatalf("post-cancel write failed: %v", err)
	}
	select {
	case evt := <-ch:
		t.Fatalf("expected no event after cancel, got %+v", evt)
	default:
	}
}

func TestSQLiteIntegration(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	cfg := config.Config{
		DownloadDir:  filepath.Join(tmp, "dl"),
		DownloadDirs: []string{filepath.Join(tmp, "dl")},
		TransferMode: config.TransferModeMove,
		BookDir:      filepath.Join(tmp, "books"),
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
	st, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer st.Close()

	book := db.Book{ID: "bk-int", Title: "集成测试", RelDir: "bk-int"}
	eps := []db.Episode{
		{ID: "e-int-1", Title: "第1集", FileName: "01.mp3", RelPath: "bk-int/01.mp3", Duration: 100, Suffix: "mp3", ContentType: "audio/mpeg"},
		{ID: "e-int-2", Title: "第2集", FileName: "02.mp3", RelPath: "bk-int/02.mp3", Duration: 100, Suffix: "mp3", ContentType: "audio/mpeg"},
	}
	if err := st.UpsertBookWithEpisodes(ctx, book, eps); err != nil {
		t.Fatalf("UpsertBookWithEpisodes: %v", err)
	}
	pod := &db.Podcast{ID: "pod-int", FeedURL: "https://example.com/int.xml", Title: "Int Pod"}
	if err := st.UpsertPodcast(ctx, pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}
	if _, err := st.UpsertPodcastEpisodes(ctx, pod.ID, []db.PodcastEpisode{
		{ID: "pep-int-1", GUID: "g-1", Title: "P1", AudioURL: "https://example.com/p1.mp3", PublishedAt: time.Now().Unix(), Duration: 300},
	}); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	mgr := NewManager(st)
	tNew := int64(1700000010000)
	tOld := int64(1700000005000)

	// Finish -> relisten keeps book in ListInProgressBooks with finishCount=1
	if _, err := mgr.RecordBookProgress(ctx, BookProgressInput{
		Username:          "admin",
		BookID:            book.ID,
		IsFinished:        boolPtr(true),
		ClientUpdatedAtMs: &tNew,
	}); err != nil {
		t.Fatalf("finish book: %v", err)
	}
	if _, err := mgr.UpdatePlayedEpisodes(ctx, PlayedEpisodesInput{
		Username:  "admin",
		BookID:    book.ID,
		Action:    "mark",
		EpisodeID: "e-int-1",
	}); err != nil {
		t.Fatalf("mark played: %v", err)
	}
	rel, err := mgr.RelistenBook(ctx, RelistenInput{Username: "admin", BookID: book.ID, DeviceID: "web-1"})
	if err != nil || rel.CurrentEpisodeID != "e-int-1" || rel.FinishCount != 1 || rel.IsFinished {
		t.Fatalf("RelistenBook mismatch: %+v err=%v", rel, err)
	}
	played, err := st.ListPlayedEpisodeIDs(ctx, "admin", book.ID)
	if err != nil || len(played) != 0 {
		t.Fatalf("expected played episodes cleared atomically, got %v err=%v", played, err)
	}
	inProg, err := st.ListInProgressBooks(ctx, "admin", 10)
	if err != nil || len(inProg) != 1 || inProg[0].ID != book.ID {
		t.Fatalf("expected book in ListInProgressBooks after relisten, got %+v err=%v", inProg, err)
	}

	// Podcast stale rejection on SQLite
	if res, err := mgr.RecordPodcastProgress(ctx, PodcastProgressInput{
		Username:          "admin",
		EpisodeID:         "pep-int-1",
		PositionSec:       150,
		DurationSec:       300,
		ClientUpdatedAtMs: &tNew,
	}); err != nil || !res.Applied {
		t.Fatalf("podcast initial write: %+v err=%v", res, err)
	}
	if res, err := mgr.RecordPodcastProgress(ctx, PodcastProgressInput{
		Username:          "admin",
		EpisodeID:         "pep-int-1",
		PositionSec:       10,
		DurationSec:       300,
		ClientUpdatedAtMs: &tOld,
	}); err != nil || res.Applied || !res.Stale {
		t.Fatalf("expected stale podcast write rejected on SQLite, got %+v err=%v", res, err)
	}

	// Concurrent writes against WAL SQLite
	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				if _, err := mgr.RecordBookProgress(ctx, BookProgressInput{
					Username:           "admin",
					BookID:             book.ID,
					EpisodeID:          "e-int-1",
					EpisodePositionSec: floatPtr(float64((i % 90) + id)),
					DeviceID:           fmt.Sprintf("dev-%d", id),
				}); err != nil {
					errCh <- err
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent playback write error: %v", err)
	}
}

func TestComputeListeningDeltaSecAndRecording(t *testing.T) {
	explicit := 45.2
	if d := ComputeListeningDeltaSec(10, 500, 0, 10000, 1, false, false, false, &explicit); d != 45 {
		t.Fatalf("expected explicit 45, got %d", d)
	}
	if d := ComputeListeningDeltaSec(0, 30, 0, 1000, 1, true, false, false, nil); d != 30 {
		t.Fatalf("expected first record 30, got %d", d)
	}
	if d := ComputeListeningDeltaSec(10, 70, 1000, 31000, 2.0, false, false, false, nil); d != 30 {
		t.Fatalf("expected speed-normalized 30, got %d", d)
	}
	if d := ComputeListeningDeltaSec(10, 500, 1000, 11000, 1.0, false, false, false, nil); d != 0 {
		t.Fatalf("expected seek filtered to 0, got %d", d)
	}
	if d := ComputeListeningDeltaSec(0, 100, 0, 60000, 1.0, false, false, true, nil); d != 0 {
		t.Fatalf("expected undoFinish 0, got %d", d)
	}

	store := newFakeStore()
	store.addPodcastEpisode("p1", "ep1", 300)
	cur := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	mgr := NewManager(store, WithClock(func() time.Time { return cur }))

	if _, err := mgr.RecordPodcastProgress(context.Background(), PodcastProgressInput{
		Username: "alice", EpisodeID: "ep1", PositionSec: 20, DurationSec: 300, PlaybackSpeed: 1,
	}); err != nil {
		t.Fatalf("first progress: %v", err)
	}
	cur = cur.Add(30 * time.Second)
	fin := true
	if _, err := mgr.RecordPodcastProgress(context.Background(), PodcastProgressInput{
		Username: "alice", EpisodeID: "ep1", PositionSec: 50, DurationSec: 300, PlaybackSpeed: 1, IsFinished: &fin, Source: "abs",
	}); err != nil {
		t.Fatalf("second progress: %v", err)
	}
	if len(store.deltas) != 2 || store.deltas[0].ListenedSec != 20 || store.deltas[1].ListenedSec != 30 || !store.deltas[1].Completed || store.deltas[1].Source != "abs" {
		t.Fatalf("unexpected recorded deltas: %+v", store.deltas)
	}
}
