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

func (s *Store) GetProgress(ctx context.Context, username, bookID string) (*PlaybackProgress, error) {
	var p PlaybackProgress
	var isFin int
	err := s.DB.QueryRowContext(ctx, `
		SELECT username, book_id, current_episode_id, episode_position_sec, total_position_sec,
			progress_ratio, playback_speed, is_finished, last_played_at, updated_at
		FROM playback_progress WHERE username = ? AND book_id = ?`, username, bookID,
	).Scan(
		&p.Username, &p.BookID, &p.CurrentEpisodeID, &p.EpisodePositionSec, &p.TotalPositionSec,
		&p.ProgressRatio, &p.PlaybackSpeed, &isFin, &p.LastPlayedAt, &p.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.IsFinished = isFin == 1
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
}

// UpsertProgress normalizes episode/book positions and persists playback progress.
func (s *Store) UpsertProgress(ctx context.Context, in ProgressUpdateInput) (PlaybackProgress, error) {
	book, err := s.GetBookByID(ctx, in.BookID)
	if err != nil {
		return PlaybackProgress{}, err
	}
	if book == nil {
		return PlaybackProgress{}, sql.ErrNoRows
	}
	eps, _, err := s.ListEpisodes(ctx, in.BookID, EpisodeQuery{Order: "asc"})
	if err != nil {
		return PlaybackProgress{}, err
	}
	existing, err := s.GetProgress(ctx, in.Username, in.BookID)
	if err != nil {
		return PlaybackProgress{}, err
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

	now := time.Now().Unix()
	p.LastPlayedAt = now
	p.UpdatedAt = now

	isFin := 0
	if p.IsFinished {
		isFin = 1
	}

	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO playback_progress (
			username, book_id, current_episode_id, episode_position_sec, total_position_sec,
			progress_ratio, playback_speed, is_finished, last_played_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(username, book_id) DO UPDATE SET
			current_episode_id=excluded.current_episode_id,
			episode_position_sec=excluded.episode_position_sec,
			total_position_sec=excluded.total_position_sec,
			progress_ratio=excluded.progress_ratio,
			playback_speed=excluded.playback_speed,
			is_finished=excluded.is_finished,
			last_played_at=excluded.last_played_at,
			updated_at=excluded.updated_at`,
		p.Username, p.BookID, p.CurrentEpisodeID, p.EpisodePositionSec, p.TotalPositionSec,
		p.ProgressRatio, p.PlaybackSpeed, isFin, p.LastPlayedAt, p.UpdatedAt,
	)
	return p, err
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
