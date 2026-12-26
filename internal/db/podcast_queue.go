package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const MaxPodcastQueueItems = 500

// PodcastQueue represents a user's persisted "Up Next" podcast queue with hydrated episode metadata.
type PodcastQueue struct {
	Username  string           `json:"username"`
	Items     []PodcastEpisode `json:"items"`
	UpdatedAt int64            `json:"updatedAt"`
}

func normalizeQueueIDs(ids []string) []string {
	if len(ids) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= MaxPodcastQueueItems {
			break
		}
	}
	return out
}

func loadRawPodcastQueueIDsWithQueryer(ctx context.Context, q queryer, username string) ([]string, int64, error) {
	var rawJSON string
	var updatedAt int64
	err := q.QueryRowContext(ctx,
		`SELECT episode_ids_json, updated_at FROM podcast_queues WHERE username = ?`,
		username,
	).Scan(&rawJSON, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return []string{}, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var ids []string
	if err := json.Unmarshal([]byte(rawJSON), &ids); err != nil {
		return []string{}, updatedAt, nil
	}
	return normalizeQueueIDs(ids), updatedAt, nil
}

func hydratePodcastQueue(ctx context.Context, q queryer, username string, ids []string, updatedAt int64) (*PodcastQueue, error) {
	res := &PodcastQueue{
		Username:  username,
		Items:     []PodcastEpisode{},
		UpdatedAt: updatedAt,
	}
	if len(ids) == 0 {
		return res, nil
	}

	ph := strings.Repeat("?,", len(ids)-1) + "?"
	args := make([]any, 0, 1+len(ids))
	args = append(args, username)
	for _, id := range ids {
		args = append(args, id)
	}

	rows, err := q.QueryContext(ctx, `
		SELECT `+episodeSelectCols(true)+`,
			p.title, p.author, p.cover_art_id,
			pp.username, pp.podcast_id, pp.episode_id, pp.position_sec, pp.duration_sec,
			pp.progress_ratio, pp.playback_speed, pp.is_finished, pp.last_played_at, pp.updated_at,
			pp.updated_at_ms, pp.device_id,
			ai.transcript_status, ai.summary_status, ai.translation_status
		FROM podcast_episodes pe
		JOIN podcasts p ON p.id = pe.podcast_id
		LEFT JOIN podcast_progress pp ON pp.episode_id = pe.id AND pp.username = ?
		LEFT JOIN podcast_episode_ai ai ON ai.episode_id = pe.id
		WHERE pe.id IN (`+ph+`)`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byID := make(map[string]PodcastEpisode, len(ids))
	for rows.Next() {
		ep, err := scanPodcastEpisodeWithMeta(rows, true)
		if err != nil {
			return nil, err
		}
		byID[ep.ID] = ep
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	ordered := make([]PodcastEpisode, 0, len(byID))
	for _, id := range ids {
		if ep, ok := byID[id]; ok {
			ordered = append(ordered, ep)
		}
	}
	res.Items = ordered
	return res, nil
}

func upsertPodcastQueueTx(ctx context.Context, tx *sql.Tx, username string, episodeIDs []string, now int64) ([]string, error) {
	cleaned := normalizeQueueIDs(episodeIDs)
	data, err := json.Marshal(cleaned)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO podcast_queues (username, episode_ids_json, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(username) DO UPDATE SET
			episode_ids_json = excluded.episode_ids_json,
			updated_at = excluded.updated_at`,
		username, string(data), now,
	); err != nil {
		return nil, err
	}
	return cleaned, nil
}

// GetPodcastQueue loads the user's persisted podcast queue and hydrates episodes in saved order.
func (s *Store) GetPodcastQueue(ctx context.Context, username string) (*PodcastQueue, error) {
	r := s.reader()
	ids, updatedAt, err := loadRawPodcastQueueIDsWithQueryer(ctx, r, username)
	if err != nil {
		return nil, err
	}
	return hydratePodcastQueue(ctx, r, username, ids, updatedAt)
}

// SavePodcastQueue deduplicates, truncates, persists episodeIDs, and returns the hydrated queue atomically.
func (s *Store) SavePodcastQueue(ctx context.Context, username string, episodeIDs []string) (*PodcastQueue, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().Unix()
	cleaned, err := upsertPodcastQueueTx(ctx, tx, username, episodeIDs, now)
	if err != nil {
		return nil, err
	}
	q, err := hydratePodcastQueue(ctx, tx, username, cleaned, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return q, nil
}

// EnqueuePodcastQueueItem validates episodeID exists and inserts it at the head ("next") or tail ("last") atomically.
func (s *Store) EnqueuePodcastQueueItem(ctx context.Context, username, episodeID, position string) (*PodcastQueue, error) {
	id := strings.TrimSpace(episodeID)
	if id == "" {
		return nil, sql.ErrNoRows
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM podcast_episodes WHERE id = ?`, id).Scan(&exists); err != nil {
		return nil, err
	}

	curIDs, _, err := loadRawPodcastQueueIDsWithQueryer(ctx, tx, username)
	if err != nil {
		return nil, err
	}
	filtered := make([]string, 0, len(curIDs)+1)
	for _, existing := range curIDs {
		if existing != id {
			filtered = append(filtered, existing)
		}
	}
	if strings.EqualFold(strings.TrimSpace(position), "next") {
		filtered = append([]string{id}, filtered...)
	} else {
		filtered = append(filtered, id)
	}

	now := time.Now().Unix()
	cleaned, err := upsertPodcastQueueTx(ctx, tx, username, filtered, now)
	if err != nil {
		return nil, err
	}
	q, err := hydratePodcastQueue(ctx, tx, username, cleaned, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return q, nil
}

// RemovePodcastQueueItem removes episodeID from the user's queue and returns the updated queue atomically.
func (s *Store) RemovePodcastQueueItem(ctx context.Context, username, episodeID string) (*PodcastQueue, error) {
	id := strings.TrimSpace(episodeID)
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	curIDs, _, err := loadRawPodcastQueueIDsWithQueryer(ctx, tx, username)
	if err != nil {
		return nil, err
	}
	next := make([]string, 0, len(curIDs))
	for _, existing := range curIDs {
		if existing != id {
			next = append(next, existing)
		}
	}

	now := time.Now().Unix()
	cleaned, err := upsertPodcastQueueTx(ctx, tx, username, next, now)
	if err != nil {
		return nil, err
	}
	q, err := hydratePodcastQueue(ctx, tx, username, cleaned, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return q, nil
}

// ClearPodcastQueue empties the user's podcast queue.
func (s *Store) ClearPodcastQueue(ctx context.Context, username string) (*PodcastQueue, error) {
	return s.SavePodcastQueue(ctx, username, []string{})
}
