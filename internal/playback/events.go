package playback

import (
	"sync"

	"nas-audiobook-hub/internal/db"
)

// ProgressEvent represents a real-time playback progress update pushed to connected clients.
// JSON tags are kept 100% compatible with the existing SSE protocol.
type ProgressEvent struct {
	MediaType             string   `json:"mediaType"`
	BookID                string   `json:"bookId,omitempty"`
	PodcastID             string   `json:"podcastId,omitempty"`
	EpisodeID             string   `json:"episodeId,omitempty"`
	EpisodePositionSec    float64  `json:"episodePositionSec,omitempty"`
	TotalPositionSec      float64  `json:"totalPositionSec,omitempty"`
	PositionSec           float64  `json:"positionSec,omitempty"`
	DurationSec           float64  `json:"durationSec,omitempty"`
	ProgressRatio         float64  `json:"progressRatio"`
	IsFinished            bool     `json:"isFinished"`
	FinishCount           int      `json:"finishCount,omitempty"`
	PlayedEpisodesChanged bool     `json:"playedEpisodesChanged,omitempty"`
	PlayedEpisodeIDs      []string `json:"playedEpisodeIds,omitempty"`
	LastPlayedAt          int64    `json:"lastPlayedAt"`
	UpdatedAt             int64    `json:"updatedAt"`
	UpdatedAtMs           int64    `json:"updatedAtMs"`
	DeviceID              string   `json:"deviceId,omitempty"`
}

func bookEvent(p db.PlaybackProgress) ProgressEvent {
	return ProgressEvent{
		MediaType:          "book",
		BookID:             p.BookID,
		EpisodeID:          p.CurrentEpisodeID,
		EpisodePositionSec: p.EpisodePositionSec,
		TotalPositionSec:   p.TotalPositionSec,
		ProgressRatio:      p.ProgressRatio,
		IsFinished:         p.IsFinished,
		FinishCount:        p.FinishCount,
		LastPlayedAt:       p.LastPlayedAt,
		UpdatedAt:          p.UpdatedAt,
		UpdatedAtMs:        p.UpdatedAtMs,
		DeviceID:           p.DeviceID,
	}
}

func bookRelistenEvent(p db.PlaybackProgress) ProgressEvent {
	evt := bookEvent(p)
	evt.PlayedEpisodesChanged = true
	evt.PlayedEpisodeIDs = []string{}
	return evt
}

func bookPlayedEpisodesEvent(bookID string, playedIDs []string, deviceID string, nowMs int64) ProgressEvent {
	if playedIDs == nil {
		playedIDs = []string{}
	}
	return ProgressEvent{
		MediaType:             "book_chapters",
		BookID:                bookID,
		PlayedEpisodesChanged: true,
		PlayedEpisodeIDs:      playedIDs,
		UpdatedAt:             nowMs / 1000,
		UpdatedAtMs:           nowMs,
		DeviceID:              deviceID,
	}
}

func podcastEvent(p db.PodcastProgress) ProgressEvent {
	return ProgressEvent{
		MediaType:     "podcast",
		PodcastID:     p.PodcastID,
		EpisodeID:     p.EpisodeID,
		PositionSec:   p.PositionSec,
		DurationSec:   p.DurationSec,
		ProgressRatio: p.ProgressRatio,
		IsFinished:    p.IsFinished,
		LastPlayedAt:  p.LastPlayedAt,
		UpdatedAt:     p.UpdatedAt,
		UpdatedAtMs:   p.UpdatedAtMs,
		DeviceID:      p.DeviceID,
	}
}

type subscriber struct {
	ch chan ProgressEvent
}

// eventHub fans out progress update events per username without blocking writers.
type eventHub struct {
	mu   sync.RWMutex
	subs map[string]map[*subscriber]struct{}
}

func newEventHub() *eventHub {
	return &eventHub{
		subs: make(map[string]map[*subscriber]struct{}),
	}
}

func (h *eventHub) subscribe(username string) (<-chan ProgressEvent, func()) {
	sub := &subscriber{
		ch: make(chan ProgressEvent, 16),
	}
	h.mu.Lock()
	if h.subs[username] == nil {
		h.subs[username] = make(map[*subscriber]struct{})
	}
	h.subs[username][sub] = struct{}{}
	h.mu.Unlock()

	cancel := func() {
		h.mu.Lock()
		if group := h.subs[username]; group != nil {
			delete(group, sub)
			if len(group) == 0 {
				delete(h.subs, username)
			}
		}
		h.mu.Unlock()
	}
	return sub.ch, cancel
}

func (h *eventHub) publish(username string, evt ProgressEvent) {
	if h == nil || username == "" {
		return
	}
	h.mu.RLock()
	group := h.subs[username]
	if len(group) == 0 {
		h.mu.RUnlock()
		return
	}
	targets := make([]*subscriber, 0, len(group))
	for sub := range group {
		targets = append(targets, sub)
	}
	h.mu.RUnlock()

	for _, sub := range targets {
		select {
		case sub.ch <- evt:
		default:
			// Drop if a slow subscriber's buffer is full so writers never block.
		}
	}
}
