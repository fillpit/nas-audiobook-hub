package playback

import (
	"context"
	"errors"
	"strings"
	"time"

	"nas-audiobook-hub/internal/db"
)

var (
	ErrInvalidAction    = errors.New("不支持的操作类型")
	ErrMissingEpisodeID = errors.New("缺少目标章节 episodeId")
)

// Store is the narrow persistence seam required by Manager.
type Store interface {
	UpdateBookProgressTx(
		ctx context.Context,
		username, bookID string,
		fn func(tx db.BookProgressTx) (next db.PlaybackProgress, persist bool, clearPlayed bool, err error),
	) (db.PlaybackProgress, int, bool, error)
	UpdatePodcastProgressTx(
		ctx context.Context,
		username, episodeID string,
		fn func(tx db.PodcastProgressTx) (next db.PodcastProgress, persist bool, err error),
	) (db.PodcastProgress, bool, error)
	ListPlayedEpisodeIDs(ctx context.Context, username, bookID string) ([]string, error)
	SetEpisodesPlayed(ctx context.Context, username, bookID string, episodeIDs []string, played bool) ([]string, error)
	MarkEpisodesPlayedUpTo(ctx context.Context, username, bookID, targetEpisodeID string, includeTarget bool) ([]string, error)
	ResetPlayedEpisodes(ctx context.Context, username, bookID string) error
	RecordListeningDelta(ctx context.Context, in db.ListeningDeltaInput) error
}

// BookProgressInput carries a single audiobook progress update.
type BookProgressInput struct {
	Username           string
	BookID             string
	EpisodeID          string
	EpisodePositionSec *float64
	TotalPositionSec   *float64
	PlaybackSpeed      *float64
	IsFinished         *bool
	UndoFinish         bool
	ClientUpdatedAtMs  *int64
	DeviceID           string
	Force              bool
	Source             string
	TimeListenedSec    *float64
}

// BookProgressResult reports the resulting book progress and conflict status.
type BookProgressResult struct {
	Progress          db.PlaybackProgress
	BookTotalDuration int
	Applied           bool
	Stale             bool
}

// PodcastProgressInput carries a single podcast episode progress update.
type PodcastProgressInput struct {
	Username          string
	EpisodeID         string
	PositionSec       float64
	DurationSec       float64
	PlaybackSpeed     float64
	IsFinished        *bool
	ClientUpdatedAtMs *int64
	DeviceID          string
	Force             bool
	Source            string
	TimeListenedSec   *float64
}

// PodcastProgressResult reports the resulting podcast progress and conflict status.
type PodcastProgressResult struct {
	Progress *db.PodcastProgress
	Applied  bool
	Stale    bool
}

// RelistenInput carries parameters for starting a formal audiobook relisten round.
type RelistenInput struct {
	Username          string
	BookID            string
	DeviceID          string
	ClientUpdatedAtMs *int64
}

// PlayedEpisodesInput carries a batch mutation for book episode played status.
type PlayedEpisodesInput struct {
	Username      string
	BookID        string
	Action        string // "mark" | "unmark" | "mark_up_to" | "reset"
	EpisodeID     string
	EpisodeIDs    []string
	IncludeTarget bool
	DeviceID      string
}

// BatchProgressItem represents one entry of a batch progress sync request.
type BatchProgressItem struct {
	LibraryItemID     string
	EpisodeID         string
	CurrentTime       *float64
	Duration          *float64
	IsFinished        *bool
	ClientUpdatedAtMs *int64
	UpdatedAt         *int64
	DeviceID          string
	Force             bool
}

// Option configures a Manager instance.
type Option func(*Manager)

// WithClock overrides the clock used for timestamps and session TTL checks.
func WithClock(fn func() time.Time) Option {
	return func(m *Manager) {
		if fn != nil {
			m.now = fn
		}
	}
}

// WithSessionTTL overrides the sliding TTL applied to playback sessions.
func WithSessionTTL(ttl time.Duration) Option {
	return func(m *Manager) {
		if ttl > 0 {
			m.sessionTTL = ttl
		}
	}
}

// Manager consolidates playback progress state transitions, played episodes, relisten,
// sliding-TTL sessions, and real-time event fanout behind a single deep interface.
type Manager struct {
	store      Store
	now        func() time.Time
	sessionTTL time.Duration
	hub        *eventHub
	sessions   *sessionStore
}

// NewManager creates a Manager backed by store.
func NewManager(store Store, opts ...Option) *Manager {
	m := &Manager{
		store:      store,
		now:        time.Now,
		sessionTTL: DefaultSessionTTL,
		hub:        newEventHub(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	m.sessions = newSessionStore(m.sessionTTL, m.now)
	return m
}

// Subscribe registers a non-blocking progress event stream for username.
func (m *Manager) Subscribe(username string) (<-chan ProgressEvent, func()) {
	return m.hub.subscribe(username)
}

// RecordBookProgress applies transition rules atomically and publishes an event when applied.
func (m *Manager) RecordBookProgress(ctx context.Context, in BookProgressInput) (BookProgressResult, error) {
	var (
		stale         bool
		isFirstRecord bool
		prevPos       float64
		prevMs        int64
		wasFinished   bool
	)
	nowMs := m.now().UnixMilli()
	p, totalDur, applied, err := m.store.UpdateBookProgressTx(ctx, in.Username, in.BookID, func(tx db.BookProgressTx) (db.PlaybackProgress, bool, bool, error) {
		if tx.Existing == nil {
			isFirstRecord = true
		} else {
			prevPos = tx.Existing.TotalPositionSec
			prevMs = EffectiveTimestampMs(tx.Existing.ClientUpdatedAtMs, tx.Existing.UpdatedAtMs, tx.Existing.UpdatedAt)
			wasFinished = tx.Existing.IsFinished
		}
		next, app, isStale, tErr := ComputeBookProgressTransition(in, tx, nowMs)
		stale = isStale
		return next, app, false, tErr
	})
	if err != nil {
		return BookProgressResult{}, err
	}
	if applied {
		m.hub.publish(in.Username, bookEvent(p))
		deltaSec := ComputeListeningDeltaSec(
			prevPos, p.TotalPositionSec, float64(prevMs), float64(nowMs),
			p.PlaybackSpeed, isFirstRecord, in.Force, in.UndoFinish, in.TimeListenedSec,
		)
		newlyCompleted := p.IsFinished && !wasFinished
		if deltaSec > 0 || newlyCompleted {
			_ = m.store.RecordListeningDelta(ctx, db.ListeningDeltaInput{
				Username:    in.Username,
				MediaType:   "book",
				BookID:      in.BookID,
				EpisodeID:   p.CurrentEpisodeID,
				ListenedSec: deltaSec,
				Completed:   newlyCompleted,
				Source:      in.Source,
				DeviceID:    p.DeviceID,
				AtUnix:      nowMs / 1000,
			})
		}
	}
	return BookProgressResult{
		Progress:          p,
		BookTotalDuration: totalDur,
		Applied:           applied,
		Stale:             stale,
	}, nil
}

// RecordPodcastProgress applies transition rules atomically and publishes an event when applied.
func (m *Manager) RecordPodcastProgress(ctx context.Context, in PodcastProgressInput) (PodcastProgressResult, error) {
	var (
		stale         bool
		isFirstRecord bool
		prevPos       float64
		prevMs        int64
		wasFinished   bool
	)
	nowMs := m.now().UnixMilli()
	p, applied, err := m.store.UpdatePodcastProgressTx(ctx, in.Username, in.EpisodeID, func(tx db.PodcastProgressTx) (db.PodcastProgress, bool, error) {
		if tx.Existing == nil {
			isFirstRecord = true
		} else {
			prevPos = tx.Existing.PositionSec
			prevMs = EffectiveTimestampMs(tx.Existing.ClientUpdatedAtMs, tx.Existing.UpdatedAtMs, tx.Existing.UpdatedAt)
			wasFinished = tx.Existing.IsFinished
		}
		next, app, isStale := ComputePodcastProgressTransition(in, tx, nowMs)
		stale = isStale
		return next, app, nil
	})
	if err != nil {
		return PodcastProgressResult{}, err
	}
	if applied {
		m.hub.publish(in.Username, podcastEvent(p))
		deltaSec := ComputeListeningDeltaSec(
			prevPos, p.PositionSec, float64(prevMs), float64(nowMs),
			p.PlaybackSpeed, isFirstRecord, in.Force, false, in.TimeListenedSec,
		)
		newlyCompleted := p.IsFinished && !wasFinished
		if deltaSec > 0 || newlyCompleted {
			_ = m.store.RecordListeningDelta(ctx, db.ListeningDeltaInput{
				Username:    in.Username,
				MediaType:   "podcast",
				PodcastID:   p.PodcastID,
				EpisodeID:   p.EpisodeID,
				ListenedSec: deltaSec,
				Completed:   newlyCompleted,
				Source:      in.Source,
				DeviceID:    p.DeviceID,
				AtUnix:      nowMs / 1000,
			})
		}
	}
	return PodcastProgressResult{
		Progress: &p,
		Applied:  applied,
		Stale:    stale,
	}, nil
}

// RelistenBook resets book progress to episode 1 @ 0s, clears played episodes atomically, and publishes a relisten event.
func (m *Manager) RelistenBook(ctx context.Context, in RelistenInput) (db.PlaybackProgress, error) {
	nowMs := m.now().UnixMilli()
	p, _, _, err := m.store.UpdateBookProgressTx(ctx, in.Username, in.BookID, func(tx db.BookProgressTx) (db.PlaybackProgress, bool, bool, error) {
		next, tErr := ComputeBookRelistenTransition(in, tx, nowMs)
		if tErr != nil {
			return db.PlaybackProgress{}, false, false, tErr
		}
		return next, true, true, nil
	})
	if err != nil {
		return db.PlaybackProgress{}, err
	}
	m.hub.publish(in.Username, bookRelistenEvent(p))
	return p, nil
}

// UpdatePlayedEpisodes mutates played episode markers for a book and publishes a played-episodes event.
func (m *Manager) UpdatePlayedEpisodes(ctx context.Context, in PlayedEpisodesInput) ([]string, error) {
	var (
		ids []string
		err error
	)
	action := strings.TrimSpace(in.Action)
	switch action {
	case "mark", "unmark":
		targets := make([]string, 0, len(in.EpisodeIDs)+1)
		targets = append(targets, in.EpisodeIDs...)
		if epID := strings.TrimSpace(in.EpisodeID); epID != "" {
			targets = append(targets, epID)
		}
		ids, err = m.store.SetEpisodesPlayed(ctx, in.Username, in.BookID, targets, action == "mark")
	case "mark_up_to":
		epID := strings.TrimSpace(in.EpisodeID)
		if epID == "" {
			return nil, ErrMissingEpisodeID
		}
		ids, err = m.store.MarkEpisodesPlayedUpTo(ctx, in.Username, in.BookID, epID, in.IncludeTarget)
	case "reset":
		err = m.store.ResetPlayedEpisodes(ctx, in.Username, in.BookID)
		ids = []string{}
	default:
		return nil, ErrInvalidAction
	}
	if err != nil {
		return nil, err
	}
	m.hub.publish(in.Username, bookPlayedEpisodesEvent(in.BookID, ids, strings.TrimSpace(in.DeviceID), m.now().UnixMilli()))
	return ids, nil
}

// RecordBatchProgress applies a batch of mixed audiobook and podcast progress updates.
func (m *Manager) RecordBatchProgress(ctx context.Context, username string, items []BatchProgressItem) {
	for _, it := range items {
		clientMs := ResolveClientTimestampMs(it.ClientUpdatedAtMs, it.UpdatedAt)
		deviceID := strings.TrimSpace(it.DeviceID)
		if strings.TrimSpace(it.EpisodeID) != "" {
			posSec := -1.0
			if it.CurrentTime != nil {
				posSec = *it.CurrentTime
			}
			durSec := 0.0
			if it.Duration != nil {
				durSec = *it.Duration
			}
			_, _ = m.RecordPodcastProgress(ctx, PodcastProgressInput{
				Username:          username,
				EpisodeID:         it.EpisodeID,
				PositionSec:       posSec,
				DurationSec:       durSec,
				IsFinished:        it.IsFinished,
				ClientUpdatedAtMs: clientMs,
				DeviceID:          deviceID,
				Force:             it.Force,
			})
		} else if strings.TrimSpace(it.LibraryItemID) != "" {
			_, _ = m.RecordBookProgress(ctx, BookProgressInput{
				Username:          username,
				BookID:            it.LibraryItemID,
				TotalPositionSec:  it.CurrentTime,
				IsFinished:        it.IsFinished,
				ClientUpdatedAtMs: clientMs,
				DeviceID:          deviceID,
				Force:             it.Force,
			})
		}
	}
}
