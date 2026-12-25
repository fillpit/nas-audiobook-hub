package playback

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ErrSessionNotFound is returned when syncing an unknown, expired, or non-owned playback session.
var ErrSessionNotFound = errors.New("playback session not found")

// Session tracks an active stateful playback session (e.g. Audiobookshelf play/sync/close).
type Session struct {
	ID           string
	Username     string
	MediaType    string // "book" | "podcast"
	BookID       string
	PodcastID    string
	EpisodeID    string
	DeviceID     string
	CreatedAt    time.Time
	LastActiveAt time.Time
}

// SessionProgressInput captures progress payloads sent during session sync or close.
type SessionProgressInput struct {
	CurrentTime       *float64
	Duration          *float64
	TimeListenedSec   *float64
	ClientUpdatedAtMs *int64
	UpdatedAt         *int64
	DeviceID          string
	Source            string
	Force             bool
}

type sessionStore struct {
	mu       sync.Mutex
	ttl      time.Duration
	now      func() time.Time
	sessions map[string]Session
}

func newSessionStore(ttl time.Duration, nowFn func() time.Time) *sessionStore {
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &sessionStore{
		ttl:      ttl,
		now:      nowFn,
		sessions: make(map[string]Session),
	}
}

func (ss *sessionStore) pruneExpiredLocked(now time.Time) {
	for id, s := range ss.sessions {
		if now.Sub(s.LastActiveAt) > ss.ttl {
			delete(ss.sessions, id)
		}
	}
}

func (ss *sessionStore) open(s Session) Session {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	now := ss.now()
	ss.pruneExpiredLocked(now)
	s.ID = "sess-" + uuid.NewString()
	s.DeviceID = strings.TrimSpace(s.DeviceID)
	s.CreatedAt = now
	s.LastActiveAt = now
	ss.sessions[s.ID] = s
	return s
}

func (ss *sessionStore) touchAndGet(username, sessionID string) (Session, bool) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	now := ss.now()
	ss.pruneExpiredLocked(now)
	s, ok := ss.sessions[sessionID]
	if !ok || s.Username != username {
		return Session{}, false
	}
	s.LastActiveAt = now
	ss.sessions[sessionID] = s
	return s, true
}

func (ss *sessionStore) deleteOwned(username, sessionID string) (Session, bool) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	now := ss.now()
	ss.pruneExpiredLocked(now)
	s, ok := ss.sessions[sessionID]
	if !ok || s.Username != username {
		return Session{}, false
	}
	delete(ss.sessions, sessionID)
	return s, true
}

// OpenBookSession starts a sliding-TTL playback session for an audiobook.
func (m *Manager) OpenBookSession(username, bookID, deviceID string) Session {
	return m.sessions.open(Session{
		Username:  username,
		MediaType: "book",
		BookID:    bookID,
		DeviceID:  deviceID,
	})
}

// OpenPodcastSession starts a sliding-TTL playback session for a podcast episode.
func (m *Manager) OpenPodcastSession(username, podcastID, episodeID, deviceID string) Session {
	return m.sessions.open(Session{
		Username:  username,
		MediaType: "podcast",
		PodcastID: podcastID,
		EpisodeID: episodeID,
		DeviceID:  deviceID,
	})
}

// SyncSession refreshes the session TTL and applies any progress update included in the payload.
func (m *Manager) SyncSession(ctx context.Context, username, sessionID string, in SessionProgressInput) error {
	sess, ok := m.sessions.touchAndGet(username, sessionID)
	if !ok {
		return ErrSessionNotFound
	}
	return m.applySessionProgress(ctx, username, sess, in)
}

// CloseSession idempotently closes an owned session and applies its final progress update.
// Unknown, expired, or non-owned sessions are ignored without modifying state.
func (m *Manager) CloseSession(ctx context.Context, username, sessionID string, in SessionProgressInput) error {
	sess, ok := m.sessions.deleteOwned(username, sessionID)
	if !ok {
		return nil
	}
	return m.applySessionProgress(ctx, username, sess, in)
}

func (m *Manager) applySessionProgress(ctx context.Context, username string, sess Session, in SessionProgressInput) error {
	clientMs := ResolveClientTimestampMs(in.ClientUpdatedAtMs, in.UpdatedAt)
	deviceID := strings.TrimSpace(in.DeviceID)
	if deviceID == "" {
		deviceID = sess.DeviceID
	}
	if sess.MediaType == "podcast" {
		posSec := -1.0
		if in.CurrentTime != nil {
			posSec = *in.CurrentTime
		}
		durSec := 0.0
		if in.Duration != nil {
			durSec = *in.Duration
		}
		if posSec < 0 && durSec <= 0 {
			return nil
		}
		_, err := m.RecordPodcastProgress(ctx, PodcastProgressInput{
			Username:          username,
			EpisodeID:         sess.EpisodeID,
			PositionSec:       posSec,
			DurationSec:       durSec,
			ClientUpdatedAtMs: clientMs,
			DeviceID:          deviceID,
			Source:            in.Source,
			TimeListenedSec:   in.TimeListenedSec,
			Force:             in.Force,
		})
		return err
	}
	if in.CurrentTime == nil {
		return nil
	}
	_, err := m.RecordBookProgress(ctx, BookProgressInput{
		Username:          username,
		BookID:            sess.BookID,
		TotalPositionSec:  in.CurrentTime,
		ClientUpdatedAtMs: clientMs,
		DeviceID:          deviceID,
		Source:            in.Source,
		TimeListenedSec:   in.TimeListenedSec,
		Force:             in.Force,
	})
	return err
}
