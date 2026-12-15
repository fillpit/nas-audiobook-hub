package db

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"
)

// ResolvePositionFromTotalSec maps an audiobook-wide timestamp in seconds to (episodeID, episodePosSec).
func ResolvePositionFromTotalSec(episodes []Episode, totalSec float64) (string, float64) {
	if len(episodes) == 0 {
		return "", 0
	}
	if totalSec <= 0 {
		return episodes[0].ID, 0
	}
	for i, ep := range episodes {
		start := float64(ep.StartOffset)
		dur := float64(ep.Duration)
		if dur <= 0 {
			if i == len(episodes)-1 {
				return ep.ID, math.Max(0, totalSec-start)
			}
			continue
		}
		if totalSec < start+dur || i == len(episodes)-1 {
			pos := totalSec - start
			if pos < 0 {
				pos = 0
			}
			if pos > dur {
				pos = dur
			}
			return ep.ID, pos
		}
	}
	last := episodes[len(episodes)-1]
	return last.ID, float64(last.Duration)
}

// ComputeTotalSec maps (episodeID, episodePosSec) to an audiobook-wide timestamp in seconds.
func ComputeTotalSec(episodes []Episode, episodeID string, epPosSec float64) float64 {
	if epPosSec < 0 {
		epPosSec = 0
	}
	for _, ep := range episodes {
		if ep.ID == episodeID {
			if ep.Duration > 0 && epPosSec > float64(ep.Duration) {
				epPosSec = float64(ep.Duration)
			}
			return float64(ep.StartOffset) + epPosSec
		}
	}
	return epPosSec
}

const staleToleranceMs int64 = 2000
const maxClientClockSkewMs int64 = 60000

func effectiveProgressTimestampMs(clientMs, updatedAtMs, updatedAtSec int64) int64 {
	if clientMs > 0 {
		return clientMs
	}
	if updatedAtMs > 0 {
		return updatedAtMs
	}
	return updatedAtSec * 1000
}

func clampClientTimestampMs(clientMs *int64, nowMs int64) int64 {
	if clientMs == nil || *clientMs <= 0 {
		return nowMs
	}
	if *clientMs > nowMs+maxClientClockSkewMs {
		return nowMs + maxClientClockSkewMs
	}
	return *clientMs
}

func resolveEpisodeIndex(episodes []Episode, episodeID string) int {
	if episodeID == "" {
		return 0
	}
	for _, ep := range episodes {
		if ep.ID == episodeID {
			return ep.IndexNum
		}
	}
	return 0
}

func (s *Store) GetProgress(ctx context.Context, username, bookID string) (*PlaybackProgress, error) {
	var p PlaybackProgress
	var isFin int
	err := s.DB.QueryRowContext(ctx, `
		SELECT p.username, p.book_id, p.current_episode_id, COALESCE(e.index_num, 0),
			p.episode_position_sec, p.total_position_sec,
			p.progress_ratio, p.playback_speed, p.is_finished, p.last_played_at, p.updated_at,
			p.updated_at_ms, p.client_updated_at_ms, p.device_id
		FROM playback_progress p
		LEFT JOIN episodes e ON e.id = p.current_episode_id
		WHERE p.username = ? AND p.book_id = ?`, username, bookID,
	).Scan(
		&p.Username, &p.BookID, &p.CurrentEpisodeID, &p.CurrentEpisodeIndex,
		&p.EpisodePositionSec, &p.TotalPositionSec,
		&p.ProgressRatio, &p.PlaybackSpeed, &isFin, &p.LastPlayedAt, &p.UpdatedAt,
		&p.UpdatedAtMs, &p.ClientUpdatedAtMs, &p.DeviceID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.IsFinished = isFin == 1
	if p.UpdatedAtMs == 0 && p.UpdatedAt > 0 {
		p.UpdatedAtMs = p.UpdatedAt * 1000
	}
	return &p, nil
}

type ProgressUpdateInput struct {
	Username           string
	BookID             string
	EpisodeID          string
	EpisodePositionSec *float64
	TotalPositionSec   *float64
	PlaybackSpeed      *float64
	IsFinished         *bool
	ClientUpdatedAtMs  *int64
	DeviceID           string
	Force              bool
}

type ProgressWriteResult struct {
	Progress PlaybackProgress
	Applied  bool
	Stale    bool
}

// UpsertProgress normalizes episode/book positions and persists playback progress.
func (s *Store) UpsertProgress(ctx context.Context, in ProgressUpdateInput) (PlaybackProgress, error) {
	res, err := s.UpsertProgressWithResult(ctx, in)
	return res.Progress, err
}

// UpsertProgressWithResult normalizes episode/book positions, guards against stale overwrites, and persists progress.
func (s *Store) UpsertProgressWithResult(ctx context.Context, in ProgressUpdateInput) (ProgressWriteResult, error) {
	book, err := s.GetBookByID(ctx, in.BookID)
	if err != nil {
		return ProgressWriteResult{}, err
	}
	if book == nil {
		return ProgressWriteResult{}, sql.ErrNoRows
	}
	eps, _, err := s.ListEpisodes(ctx, in.BookID, EpisodeQuery{Order: "asc"})
	if err != nil {
		return ProgressWriteResult{}, err
	}
	existing, err := s.GetProgress(ctx, in.Username, in.BookID)
	if err != nil {
		return ProgressWriteResult{}, err
	}

	if existing != nil && !in.Force && in.ClientUpdatedAtMs != nil && *in.ClientUpdatedAtMs > 0 {
		existingMs := effectiveProgressTimestampMs(existing.ClientUpdatedAtMs, existing.UpdatedAtMs, existing.UpdatedAt)
		if existingMs > 0 && *in.ClientUpdatedAtMs+staleToleranceMs < existingMs {
			return ProgressWriteResult{
				Progress: *existing,
				Applied:  false,
				Stale:    true,
			}, nil
		}
	}

	p := PlaybackProgress{
		Username:      in.Username,
		BookID:        in.BookID,
		PlaybackSpeed: 1.0,
	}
	if existing != nil {
		p = *existing
	}

	if in.PlaybackSpeed != nil && *in.PlaybackSpeed >= 0.5 && *in.PlaybackSpeed <= 3.5 {
		p.PlaybackSpeed = *in.PlaybackSpeed
	}
	if p.PlaybackSpeed <= 0 {
		p.PlaybackSpeed = 1.0
	}

	if in.EpisodeID != "" && in.EpisodePositionSec != nil {
		p.CurrentEpisodeID = in.EpisodeID
		p.EpisodePositionSec = math.Max(0, *in.EpisodePositionSec)
		p.TotalPositionSec = ComputeTotalSec(eps, in.EpisodeID, p.EpisodePositionSec)
	} else if in.TotalPositionSec != nil {
		p.TotalPositionSec = math.Max(0, *in.TotalPositionSec)
		epID, epPos := ResolvePositionFromTotalSec(eps, p.TotalPositionSec)
		p.CurrentEpisodeID = epID
		p.EpisodePositionSec = epPos
	} else if in.EpisodeID != "" {
		p.CurrentEpisodeID = in.EpisodeID
		p.EpisodePositionSec = 0
		p.TotalPositionSec = ComputeTotalSec(eps, in.EpisodeID, 0)
	}

	if book.TotalDuration > 0 {
		if p.TotalPositionSec > float64(book.TotalDuration) {
			p.TotalPositionSec = float64(book.TotalDuration)
		}
		p.ProgressRatio = math.Min(1.0, math.Max(0.0, p.TotalPositionSec/float64(book.TotalDuration)))
	}

	if in.IsFinished != nil {
		p.IsFinished = *in.IsFinished
		if p.IsFinished {
			p.ProgressRatio = 1.0
			if book.TotalDuration > 0 && p.TotalPositionSec == 0 {
				p.TotalPositionSec = float64(book.TotalDuration)
			}
		} else if p.ProgressRatio >= 1.0 && in.TotalPositionSec == nil && in.EpisodePositionSec == nil {
			p.ProgressRatio = 0
			p.TotalPositionSec = 0
			p.EpisodePositionSec = 0
			if len(eps) > 0 {
				p.CurrentEpisodeID = eps[0].ID
			}
		}
	}

	p.CurrentEpisodeIndex = resolveEpisodeIndex(eps, p.CurrentEpisodeID)

	nowMs := time.Now().UnixMilli()
	now := nowMs / 1000
	p.LastPlayedAt = now
	p.UpdatedAt = now
	p.UpdatedAtMs = nowMs
	p.ClientUpdatedAtMs = clampClientTimestampMs(in.ClientUpdatedAtMs, nowMs)
	if in.DeviceID != "" {
		p.DeviceID = in.DeviceID
	}

	isFin := 0
	if p.IsFinished {
		isFin = 1
	}

	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO playback_progress (
			username, book_id, current_episode_id, episode_position_sec, total_position_sec,
			progress_ratio, playback_speed, is_finished, last_played_at, updated_at,
			updated_at_ms, client_updated_at_ms, device_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(username, book_id) DO UPDATE SET
			current_episode_id=excluded.current_episode_id,
			episode_position_sec=excluded.episode_position_sec,
			total_position_sec=excluded.total_position_sec,
			progress_ratio=excluded.progress_ratio,
			playback_speed=excluded.playback_speed,
			is_finished=excluded.is_finished,
			last_played_at=excluded.last_played_at,
			updated_at=excluded.updated_at,
			updated_at_ms=excluded.updated_at_ms,
			client_updated_at_ms=excluded.client_updated_at_ms,
			device_id=excluded.device_id`,
		p.Username, p.BookID, p.CurrentEpisodeID, p.EpisodePositionSec, p.TotalPositionSec,
		p.ProgressRatio, p.PlaybackSpeed, isFin, p.LastPlayedAt, p.UpdatedAt,
		p.UpdatedAtMs, p.ClientUpdatedAtMs, p.DeviceID,
	)
	if err != nil {
		return ProgressWriteResult{}, err
	}
	return ProgressWriteResult{Progress: p, Applied: true, Stale: false}, nil
}

type BookProgressItem struct {
	BookID        string
	TotalDuration int
	Progress      PlaybackProgress
}

func (s *Store) ListBookProgressByUser(ctx context.Context, username string) ([]BookProgressItem, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT p.book_id, b.total_duration,
			p.username, p.current_episode_id, COALESCE(e.index_num, 0),
			p.episode_position_sec, p.total_position_sec,
			p.progress_ratio, p.playback_speed, p.is_finished, p.last_played_at, p.updated_at,
			p.updated_at_ms, p.client_updated_at_ms, p.device_id
		FROM playback_progress p
		INNER JOIN books b ON b.id = p.book_id
		LEFT JOIN episodes e ON e.id = p.current_episode_id
		WHERE p.username = ? AND b.status = 'active'
		ORDER BY p.updated_at DESC`, username,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]BookProgressItem, 0)
	for rows.Next() {
		var item BookProgressItem
		var isFin int
		if err := rows.Scan(
			&item.BookID, &item.TotalDuration,
			&item.Progress.Username, &item.Progress.CurrentEpisodeID, &item.Progress.CurrentEpisodeIndex,
			&item.Progress.EpisodePositionSec,
			&item.Progress.TotalPositionSec, &item.Progress.ProgressRatio, &item.Progress.PlaybackSpeed,
			&isFin, &item.Progress.LastPlayedAt, &item.Progress.UpdatedAt,
			&item.Progress.UpdatedAtMs, &item.Progress.ClientUpdatedAtMs, &item.Progress.DeviceID,
		); err != nil {
			return nil, err
		}
		item.Progress.BookID = item.BookID
		item.Progress.IsFinished = isFin == 1
		if item.Progress.UpdatedAtMs == 0 && item.Progress.UpdatedAt > 0 {
			item.Progress.UpdatedAtMs = item.Progress.UpdatedAt * 1000
		}
		res = append(res, item)
	}
	return res, rows.Err()
}

func (s *Store) ListAllBookmarksByUser(ctx context.Context, username string) ([]Bookmark, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT bm.id, bm.username, bm.book_id, bm.episode_id, bm.position_sec, bm.total_position_sec, bm.title, bm.created_at
		FROM bookmarks bm
		INNER JOIN books b ON b.id = bm.book_id
		WHERE bm.username = ? AND b.status = 'active'
		ORDER BY bm.total_position_sec ASC, bm.created_at DESC`, username,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]Bookmark, 0)
	for rows.Next() {
		var bm Bookmark
		if err := rows.Scan(&bm.ID, &bm.Username, &bm.BookID, &bm.EpisodeID, &bm.PositionSec, &bm.TotalPositionSec, &bm.Title, &bm.CreatedAt); err != nil {
			return nil, err
		}
		res = append(res, bm)
	}
	return res, rows.Err()
}

func (s *Store) ListBookmarks(ctx context.Context, username, bookID string) ([]Bookmark, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, username, book_id, episode_id, position_sec, total_position_sec, title, created_at
		FROM bookmarks WHERE username = ? AND book_id = ? ORDER BY total_position_sec ASC, created_at DESC`,
		username, bookID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]Bookmark, 0)
	for rows.Next() {
		var bm Bookmark
		if err := rows.Scan(&bm.ID, &bm.Username, &bm.BookID, &bm.EpisodeID, &bm.PositionSec, &bm.TotalPositionSec, &bm.Title, &bm.CreatedAt); err != nil {
			return nil, err
		}
		res = append(res, bm)
	}
	return res, rows.Err()
}

func (s *Store) CreateBookmark(ctx context.Context, bm Bookmark) (Bookmark, error) {
	if bm.CreatedAt == 0 {
		bm.CreatedAt = time.Now().Unix()
	}
	eps, _, err := s.ListEpisodes(ctx, bm.BookID, EpisodeQuery{Order: "asc"})
	if err == nil && len(eps) > 0 {
		if bm.EpisodeID != "" && bm.TotalPositionSec <= 0 {
			bm.TotalPositionSec = ComputeTotalSec(eps, bm.EpisodeID, bm.PositionSec)
		} else if bm.EpisodeID == "" && bm.TotalPositionSec >= 0 {
			epID, epPos := ResolvePositionFromTotalSec(eps, bm.TotalPositionSec)
			bm.EpisodeID = epID
			bm.PositionSec = epPos
		}
	}
	if bm.ID == "" {
		bm.ID = StableID("bm", bm.Username+"|"+bm.BookID+"|"+bm.EpisodeID+"|"+time.Now().Format(time.RFC3339Nano))
	}
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO bookmarks (id, username, book_id, episode_id, position_sec, total_position_sec, title, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		bm.ID, bm.Username, bm.BookID, bm.EpisodeID, bm.PositionSec, bm.TotalPositionSec, bm.Title, bm.CreatedAt,
	)
	return bm, err
}

func (s *Store) DeleteBookmark(ctx context.Context, username, bookmarkID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM bookmarks WHERE id = ? AND username = ?`, bookmarkID, username)
	return err
}

func (s *Store) DeleteBookmarkByTime(ctx context.Context, username, bookID string, totalSec float64) error {
	_, err := s.DB.ExecContext(ctx,
		`DELETE FROM bookmarks WHERE username = ? AND book_id = ? AND ABS(total_position_sec - ?) < 1.0`,
		username, bookID, totalSec,
	)
	return err
}
