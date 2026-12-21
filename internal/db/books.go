package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const bookColumns = `b.id, b.title, b.subtitle, b.author, b.narrator, b.series, b.series_seq,
	b.year, b.genre, b.description, b.language, b.rel_dir, b.original_rel_dir,
	b.episode_count, b.total_duration, b.total_size, b.cover_art_id,
	b.scrape_status, b.scrape_source, b.scrape_confidence,
	b.skip_intro_sec, b.skip_outro_sec, b.status, b.trashed_at, b.created_at, b.updated_at`

func scanBook(scanner interface{ Scan(dest ...any) error }) (Book, error) {
	var b Book
	err := scanner.Scan(
		&b.ID, &b.Title, &b.Subtitle, &b.Author, &b.Narrator, &b.Series, &b.SeriesSeq,
		&b.Year, &b.Genre, &b.Description, &b.Language, &b.RelDir, &b.OriginalRelDir,
		&b.EpisodeCount, &b.TotalDuration, &b.TotalSize, &b.CoverArtID,
		&b.ScrapeStatus, &b.ScrapeSource, &b.ScrapeConfidence,
		&b.SkipIntroSec, &b.SkipOutroSec, &b.Status, &b.TrashedAt, &b.CreatedAt, &b.UpdatedAt,
	)
	return b, err
}

const episodeColumns = `id, book_id, index_num, title, file_name, rel_path, duration, start_offset,
	bit_rate, sample_rate, channels, size, suffix, content_type, created_at, updated_at`

func scanEpisode(scanner interface{ Scan(dest ...any) error }) (Episode, error) {
	var e Episode
	err := scanner.Scan(
		&e.ID, &e.BookID, &e.IndexNum, &e.Title, &e.FileName, &e.RelPath,
		&e.Duration, &e.StartOffset, &e.BitRate, &e.SampleRate, &e.Channels,
		&e.Size, &e.Suffix, &e.ContentType, &e.CreatedAt, &e.UpdatedAt,
	)
	return e, err
}

// UpsertBookWithEpisodes inserts or updates a book and replaces its episode list atomically while preserving progress and skip preferences.
func (s *Store) UpsertBookWithEpisodes(ctx context.Context, book Book, episodes []Episode) error {
	now := time.Now().Unix()
	if book.ID == "" {
		book.ID = StableID("book", book.RelDir)
	}
	if book.Language == "" {
		book.Language = "zh-CN"
	}
	if book.Status == "" {
		book.Status = "active"
	}
	if book.CreatedAt == 0 {
		book.CreatedAt = now
	}
	book.UpdatedAt = now

	totalDur := 0
	var totalSize int64
	for i := range episodes {
		episodes[i].BookID = book.ID
		episodes[i].IndexNum = i + 1
		episodes[i].StartOffset = totalDur
		if episodes[i].ID == "" {
			episodes[i].ID = StableID("ep", episodes[i].RelPath)
		}
		if episodes[i].CreatedAt == 0 {
			episodes[i].CreatedAt = now
		}
		episodes[i].UpdatedAt = now
		if episodes[i].Duration > 0 {
			totalDur += episodes[i].Duration
		}
		totalSize += episodes[i].Size
	}
	book.EpisodeCount = len(episodes)
	book.TotalDuration = totalDur
	book.TotalSize = totalSize

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO books (
			id, title, subtitle, author, narrator, series, series_seq,
			year, genre, description, language, rel_dir, original_rel_dir,
			episode_count, total_duration, total_size, cover_art_id,
			scrape_status, scrape_source, scrape_confidence,
			skip_intro_sec, skip_outro_sec, status, trashed_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			title=excluded.title,
			subtitle=excluded.subtitle,
			author=excluded.author,
			narrator=excluded.narrator,
			series=excluded.series,
			series_seq=excluded.series_seq,
			year=excluded.year,
			genre=excluded.genre,
			description=excluded.description,
			language=excluded.language,
			rel_dir=excluded.rel_dir,
			episode_count=excluded.episode_count,
			total_duration=excluded.total_duration,
			total_size=excluded.total_size,
			cover_art_id=CASE WHEN excluded.cover_art_id != '' THEN excluded.cover_art_id ELSE books.cover_art_id END,
			scrape_status=excluded.scrape_status,
			scrape_source=excluded.scrape_source,
			scrape_confidence=excluded.scrape_confidence,
			skip_intro_sec=CASE WHEN excluded.skip_intro_sec > 0 THEN excluded.skip_intro_sec ELSE books.skip_intro_sec END,
			skip_outro_sec=CASE WHEN excluded.skip_outro_sec > 0 THEN excluded.skip_outro_sec ELSE books.skip_outro_sec END,
			status=excluded.status,
			trashed_at=excluded.trashed_at,
			updated_at=excluded.updated_at
	`,
		book.ID, book.Title, book.Subtitle, book.Author, book.Narrator, book.Series, book.SeriesSeq,
		book.Year, book.Genre, book.Description, book.Language, book.RelDir, book.OriginalRelDir,
		book.EpisodeCount, book.TotalDuration, book.TotalSize, book.CoverArtID,
		book.ScrapeStatus, book.ScrapeSource, book.ScrapeConfidence,
		book.SkipIntroSec, book.SkipOutroSec, book.Status, book.TrashedAt, book.CreatedAt, book.UpdatedAt,
	)
	if err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM episodes WHERE book_id = ?`, book.ID); err != nil {
		return err
	}

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO episodes (
			id, book_id, index_num, title, file_name, rel_path, duration, start_offset,
			bit_rate, sample_rate, channels, size, suffix, content_type, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, ep := range episodes {
		if _, err := stmt.ExecContext(ctx,
			ep.ID, ep.BookID, ep.IndexNum, ep.Title, ep.FileName, ep.RelPath,
			ep.Duration, ep.StartOffset, ep.BitRate, ep.SampleRate, ep.Channels,
			ep.Size, ep.Suffix, ep.ContentType, ep.CreatedAt, ep.UpdatedAt,
		); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) GetBookByID(ctx context.Context, id string) (*Book, error) {
	row := s.reader().QueryRowContext(ctx, `SELECT `+bookColumns+` FROM books b WHERE b.id = ?`, id)
	b, err := scanBook(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Store) GetBookByRelDir(ctx context.Context, relDir string) (*Book, error) {
	row := s.reader().QueryRowContext(ctx, `SELECT `+bookColumns+` FROM books b WHERE b.rel_dir = ?`, relDir)
	b, err := scanBook(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Store) ListBooks(ctx context.Context, f BookFilter) ([]Book, int, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	var where []string
	var args []any
	where = append(where, `b.status = 'active'`)

	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where = append(where, `(b.title LIKE ? OR b.author LIKE ? OR b.narrator LIKE ? OR b.series LIKE ?)`)
		args = append(args, like, like, like, like)
	}
	if f.Author != "" {
		where = append(where, `b.author = ?`)
		args = append(args, f.Author)
	}
	if f.Narrator != "" {
		where = append(where, `b.narrator = ?`)
		args = append(args, f.Narrator)
	}
	if f.Series != "" {
		where = append(where, `b.series = ?`)
		args = append(args, f.Series)
	}
	if f.ScrapeStatus != "" {
		where = append(where, `b.scrape_status = ?`)
		args = append(args, f.ScrapeStatus)
	}

	joinProgress := false
	innerJoinProgress := false
	switch f.ProgressFilter {
	case "in_progress":
		joinProgress = true
		innerJoinProgress = true
		where = append(where, `p.is_finished = 0 AND (p.total_position_sec > 0 OR p.finish_count > 0)`)
	case "finished":
		joinProgress = true
		innerJoinProgress = true
		where = append(where, `p.is_finished = 1`)
	case "unstarted":
		joinProgress = true
		where = append(where, `(p.book_id IS NULL OR (p.is_finished = 0 AND p.total_position_sec <= 0 AND p.finish_count = 0))`)
	}

	whereSQL := ` WHERE ` + strings.Join(where, " AND ")

	joinKeyword := "LEFT JOIN"
	if innerJoinProgress {
		joinKeyword = "INNER JOIN"
	}

	fromClause := `FROM books b`
	listArgs := args
	if f.Username != "" {
		fromClause += ` ` + joinKeyword + ` playback_progress p ON p.book_id = b.id AND p.username = ?`
		listArgs = append([]any{f.Username}, args...)
	} else if joinProgress {
		fromClause += ` ` + joinKeyword + ` playback_progress p ON p.book_id = b.id`
	}

	var total int
	if !f.SkipCount {
		countFrom := `FROM books b`
		countArgs := args
		if joinProgress {
			countFrom = fromClause
			countArgs = listArgs
		}
		countSQL := `SELECT COUNT(*) ` + countFrom + whereSQL
		if err := s.reader().QueryRowContext(ctx, countSQL, countArgs...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}

	orderBy := `b.created_at DESC, b.title ASC`
	switch f.Sort {
	case "title":
		orderBy = `b.title ASC, b.created_at DESC`
	case "duration":
		orderBy = `b.total_duration DESC, b.title ASC`
	case "episodes":
		orderBy = `b.episode_count DESC, b.title ASC`
	case "played":
		if f.Username != "" {
			orderBy = `COALESCE(p.last_played_at, 0) DESC, b.created_at DESC`
		}
	}

	var querySQL string
	if f.Username != "" {
		querySQL = fmt.Sprintf(`SELECT %s,
			COALESCE(p.current_episode_id, ''), COALESCE(p.episode_position_sec, 0),
			COALESCE(p.total_position_sec, 0), COALESCE(p.progress_ratio, 0),
			COALESCE(p.playback_speed, 1.0), COALESCE(p.is_finished, 0), COALESCE(p.finish_count, 0),
			COALESCE(p.last_played_at, 0), COALESCE(p.updated_at, 0),
			COALESCE(p.updated_at_ms, 0), COALESCE(p.device_id, '')
			%s %s ORDER BY %s LIMIT ? OFFSET ?`,
			bookColumns, fromClause, whereSQL, orderBy)
	} else {
		querySQL = fmt.Sprintf(`SELECT %s %s %s ORDER BY %s LIMIT ? OFFSET ?`,
			bookColumns, fromClause, whereSQL, orderBy)
	}

	qArgs := append(append([]any{}, listArgs...), f.Limit, f.Offset)
	rows, err := s.reader().QueryContext(ctx, querySQL, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	books := make([]Book, 0)
	for rows.Next() {
		if f.Username != "" {
			var b Book
			var pr PlaybackProgress
			var isFin int
			err := rows.Scan(
				&b.ID, &b.Title, &b.Subtitle, &b.Author, &b.Narrator, &b.Series, &b.SeriesSeq,
				&b.Year, &b.Genre, &b.Description, &b.Language, &b.RelDir, &b.OriginalRelDir,
				&b.EpisodeCount, &b.TotalDuration, &b.TotalSize, &b.CoverArtID,
				&b.ScrapeStatus, &b.ScrapeSource, &b.ScrapeConfidence,
				&b.SkipIntroSec, &b.SkipOutroSec, &b.Status, &b.TrashedAt, &b.CreatedAt, &b.UpdatedAt,
				&pr.CurrentEpisodeID, &pr.EpisodePositionSec, &pr.TotalPositionSec, &pr.ProgressRatio,
				&pr.PlaybackSpeed, &isFin, &pr.FinishCount, &pr.LastPlayedAt, &pr.UpdatedAt,
				&pr.UpdatedAtMs, &pr.DeviceID,
			)
			if err != nil {
				return nil, 0, err
			}
			if pr.LastPlayedAt > 0 || pr.TotalPositionSec > 0 || isFin == 1 || pr.FinishCount > 0 {
				pr.Username = f.Username
				pr.BookID = b.ID
				pr.IsFinished = isFin == 1
				if pr.UpdatedAtMs == 0 && pr.UpdatedAt > 0 {
					pr.UpdatedAtMs = pr.UpdatedAt * 1000
				}
				b.Progress = &pr
			}
			books = append(books, b)
		} else {
			b, err := scanBook(rows)
			if err != nil {
				return nil, 0, err
			}
			books = append(books, b)
		}
	}
	return books, total, rows.Err()
}

func (s *Store) ListInProgressBooks(ctx context.Context, username string, limit int) ([]Book, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.reader().QueryContext(ctx, fmt.Sprintf(`
		SELECT %s,
			p.current_episode_id, p.episode_position_sec, p.total_position_sec,
			p.progress_ratio, p.playback_speed, p.is_finished, p.finish_count, p.last_played_at, p.updated_at,
			p.updated_at_ms, p.device_id
		FROM books b
		INNER JOIN playback_progress p ON p.book_id = b.id AND p.username = ?
		WHERE b.status = 'active' AND p.is_finished = 0 AND (p.total_position_sec > 0 OR p.finish_count > 0)
		ORDER BY p.last_played_at DESC
		LIMIT ?`, bookColumns), username, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	books := make([]Book, 0)
	for rows.Next() {
		var b Book
		var pr PlaybackProgress
		var isFin int
		err := rows.Scan(
			&b.ID, &b.Title, &b.Subtitle, &b.Author, &b.Narrator, &b.Series, &b.SeriesSeq,
			&b.Year, &b.Genre, &b.Description, &b.Language, &b.RelDir, &b.OriginalRelDir,
			&b.EpisodeCount, &b.TotalDuration, &b.TotalSize, &b.CoverArtID,
			&b.ScrapeStatus, &b.ScrapeSource, &b.ScrapeConfidence,
			&b.SkipIntroSec, &b.SkipOutroSec, &b.Status, &b.TrashedAt, &b.CreatedAt, &b.UpdatedAt,
			&pr.CurrentEpisodeID, &pr.EpisodePositionSec, &pr.TotalPositionSec, &pr.ProgressRatio,
			&pr.PlaybackSpeed, &isFin, &pr.FinishCount, &pr.LastPlayedAt, &pr.UpdatedAt,
			&pr.UpdatedAtMs, &pr.DeviceID,
		)
		if err != nil {
			return nil, err
		}
		pr.Username = username
		pr.BookID = b.ID
		pr.IsFinished = isFin == 1
		if pr.UpdatedAtMs == 0 && pr.UpdatedAt > 0 {
			pr.UpdatedAtMs = pr.UpdatedAt * 1000
		}
		b.Progress = &pr
		books = append(books, b)
	}
	return books, rows.Err()
}

func (s *Store) ListFacets(ctx context.Context, field string) ([]FacetItem, error) {
	var col string
	switch field {
	case "author":
		col = "author"
	case "narrator":
		col = "narrator"
	case "series":
		col = "series"
	default:
		return nil, fmt.Errorf("unsupported facet field: %s", field)
	}
	rows, err := s.reader().QueryContext(ctx, fmt.Sprintf(`
		SELECT %s, COUNT(*), COALESCE(SUM(episode_count), 0), MIN(id)
		FROM books
		WHERE status = 'active' AND TRIM(%s) != ''
		GROUP BY %s
		ORDER BY COUNT(*) DESC, %s ASC`, col, col, col, col))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]FacetItem, 0)
	for rows.Next() {
		var item FacetItem
		if err := rows.Scan(&item.Name, &item.BookCount, &item.EpisodeCount, &item.CoverBookID); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) ListEpisodes(ctx context.Context, bookID string, q EpisodeQuery) ([]Episode, int, error) {
	var total int
	if q.Limit > 0 {
		if err := s.reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM episodes WHERE book_id = ?`, bookID).Scan(&total); err != nil {
			return nil, 0, err
		}
	}

	dir := "ASC"
	if strings.EqualFold(q.Order, "desc") {
		dir = "DESC"
	}

	query := fmt.Sprintf(`SELECT %s FROM episodes WHERE book_id = ? ORDER BY index_num %s`, episodeColumns, dir)
	args := []any{bookID}
	if q.Limit > 0 {
		if q.Offset < 0 {
			q.Offset = 0
		}
		query += ` LIMIT ? OFFSET ?`
		args = append(args, q.Limit, q.Offset)
	}

	rows, err := s.reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	eps := make([]Episode, 0)
	for rows.Next() {
		ep, err := scanEpisode(rows)
		if err != nil {
			return nil, 0, err
		}
		eps = append(eps, ep)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if q.Limit <= 0 {
		total = len(eps)
	}
	return eps, total, nil
}

func (s *Store) GetEpisodeByID(ctx context.Context, id string) (*Episode, error) {
	row := s.reader().QueryRowContext(ctx, `SELECT `+episodeColumns+` FROM episodes WHERE id = ?`, id)
	ep, err := scanEpisode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ep, nil
}

func (s *Store) GetEpisodeByBookAndIndex(ctx context.Context, bookID string, indexNum int) (*Episode, error) {
	row := s.reader().QueryRowContext(ctx, `SELECT `+episodeColumns+` FROM episodes WHERE book_id = ? AND index_num = ?`, bookID, indexNum)
	ep, err := scanEpisode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ep, nil
}

func (s *Store) UpdateBookMetadata(ctx context.Context, b Book) error {
	now := time.Now().Unix()
	_, err := s.writer.ExecContext(ctx, `
		UPDATE books SET
			title = ?, subtitle = ?, author = ?, narrator = ?, series = ?, series_seq = ?,
			year = ?, genre = ?, description = ?, language = ?,
			cover_art_id = CASE WHEN ? != '' THEN ? ELSE cover_art_id END,
			scrape_status = ?, scrape_source = ?, scrape_confidence = ?,
			skip_intro_sec = ?, skip_outro_sec = ?, updated_at = ?
		WHERE id = ?`,
		b.Title, b.Subtitle, b.Author, b.Narrator, b.Series, b.SeriesSeq,
		b.Year, b.Genre, b.Description, b.Language,
		b.CoverArtID, b.CoverArtID,
		b.ScrapeStatus, b.ScrapeSource, b.ScrapeConfidence,
		b.SkipIntroSec, b.SkipOutroSec, now, b.ID,
	)
	return err
}

func (s *Store) UpdateBookPlaybackPrefs(ctx context.Context, bookID string, skipIntroSec, skipOutroSec int) error {
	if skipIntroSec < 0 {
		skipIntroSec = 0
	}
	if skipOutroSec < 0 {
		skipOutroSec = 0
	}
	_, err := s.writer.ExecContext(ctx,
		`UPDATE books SET skip_intro_sec = ?, skip_outro_sec = ?, updated_at = ? WHERE id = ?`,
		skipIntroSec, skipOutroSec, time.Now().Unix(), bookID,
	)
	return err
}

// ReorderEpisodes updates index_num and start_offset based on the given ordered episode IDs.
func (s *Store) ReorderEpisodes(ctx context.Context, bookID string, orderedIDs []string) error {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	type epDur struct {
		id       string
		duration int
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, duration FROM episodes WHERE book_id = ? ORDER BY index_num ASC`, bookID)
	if err != nil {
		return err
	}
	var eps []epDur
	for rows.Next() {
		var e epDur
		if scanErr := rows.Scan(&e.id, &e.duration); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		eps = append(eps, e)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	if len(eps) == 0 {
		return nil
	}
	byID := make(map[string]epDur, len(eps))
	for _, ep := range eps {
		byID[ep.id] = ep
	}

	seen := make(map[string]bool, len(eps))
	ordered := make([]epDur, 0, len(eps))
	for _, id := range orderedIDs {
		if ep, ok := byID[id]; ok && !seen[id] {
			seen[id] = true
			ordered = append(ordered, ep)
		}
	}
	for _, ep := range eps {
		if !seen[ep.id] {
			ordered = append(ordered, ep)
		}
	}

	stmt, err := tx.PrepareContext(ctx, `UPDATE episodes SET index_num = ?, start_offset = ?, updated_at = ? WHERE id = ? AND book_id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	offset := 0
	now := time.Now().Unix()
	for i, ep := range ordered {
		if _, err := stmt.ExecContext(ctx, i+1, offset, now, ep.id, bookID); err != nil {
			return err
		}
		if ep.duration > 0 {
			offset += ep.duration
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE books SET updated_at = CASE WHEN updated_at >= ? THEN updated_at + 1 ELSE ? END WHERE id = ?`, now, now, bookID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SetBookTrashed(ctx context.Context, bookID, trashRelDir, originalRelDir string) error {
	now := time.Now().Unix()
	_, err := s.writer.ExecContext(ctx,
		`UPDATE books SET status = 'trashed', rel_dir = ?, original_rel_dir = ?, trashed_at = ?, updated_at = ? WHERE id = ?`,
		trashRelDir, originalRelDir, now, now, bookID,
	)
	return err
}

func (s *Store) RestoreBook(ctx context.Context, bookID, restoredRelDir string, epRelPaths map[string]string) error {
	now := time.Now().Unix()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`UPDATE books SET status = 'active', rel_dir = ?, trashed_at = 0, updated_at = ? WHERE id = ?`,
		restoredRelDir, now, bookID,
	); err != nil {
		return err
	}
	if len(epRelPaths) > 0 {
		stmt, err := tx.PrepareContext(ctx, `UPDATE episodes SET rel_path = ?, updated_at = ? WHERE id = ?`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for epID, relPath := range epRelPaths {
			if _, err := stmt.ExecContext(ctx, relPath, now, epID); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteBookHard(ctx context.Context, bookID string) error {
	_, err := s.writer.ExecContext(ctx, `DELETE FROM books WHERE id = ?`, bookID)
	return err
}

func (s *Store) ListTrashedBooks(ctx context.Context) ([]Book, error) {
	rows, err := s.reader().QueryContext(ctx, `SELECT `+bookColumns+` FROM books b WHERE b.status = 'trashed' ORDER BY b.trashed_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	books := make([]Book, 0)
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return nil, err
		}
		books = append(books, b)
	}
	return books, rows.Err()
}

func (s *Store) ListExpiredTrashedBooks(ctx context.Context, cutoffUnix int64) ([]Book, error) {
	rows, err := s.reader().QueryContext(ctx, `SELECT `+bookColumns+` FROM books b WHERE b.status = 'trashed' AND b.trashed_at > 0 AND b.trashed_at < ?`, cutoffUnix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	books := make([]Book, 0)
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return nil, err
		}
		books = append(books, b)
	}
	return books, rows.Err()
}

func (s *Store) ListActiveBookRelDirs(ctx context.Context) (map[string]string, error) {
	rows, err := s.reader().QueryContext(ctx, `SELECT id, rel_dir FROM books WHERE status = 'active'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]string)
	for rows.Next() {
		var id, relDir string
		if err := rows.Scan(&id, &relDir); err != nil {
			return nil, err
		}
		res[relDir] = id
	}
	return res, rows.Err()
}

func (s *Store) GetStats(ctx context.Context, username string) (LibraryStats, error) {
	var st LibraryStats
	err := s.reader().QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN status = 'active' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'active' THEN episode_count ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'active' THEN total_duration ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'active' THEN total_size ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'active' AND scrape_status = 'matched' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'active' AND scrape_status = 'unmatched' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'trashed' THEN 1 ELSE 0 END), 0)
		FROM books`).Scan(
		&st.BookCount, &st.EpisodeCount, &st.TotalDuration, &st.TotalSize,
		&st.MatchedCount, &st.UnmatchedCount, &st.TrashedCount,
	)
	if err != nil {
		return st, err
	}
	if username != "" {
		_ = s.reader().QueryRowContext(ctx, `
			SELECT COUNT(*) FROM playback_progress p
			INNER JOIN books b ON b.id = p.book_id
			WHERE p.username = ? AND b.status = 'active' AND p.is_finished = 0 AND p.total_position_sec > 0`, username,
		).Scan(&st.InProgressCount)
	}
	return st, nil
}

func (s *Store) AddScrapeLog(ctx context.Context, entry ScrapeLog) error {
	if entry.CreatedAt == 0 {
		entry.CreatedAt = time.Now().Unix()
	}
	_, err := s.writer.ExecContext(ctx, `
		INSERT INTO scrape_logs (dir_name, status, source, confidence, title, author, narrator, episode_count, src_path, dst_path, message, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.DirName, entry.Status, entry.Source, entry.Confidence, entry.Title, entry.Author,
		entry.Narrator, entry.EpisodeCount, entry.SrcPath, entry.DstPath, entry.Message, entry.CreatedAt,
	)
	return err
}

func (s *Store) ListScrapeLogs(ctx context.Context, limit int) ([]ScrapeLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.reader().QueryContext(ctx, `
		SELECT id, dir_name, status, source, confidence, title, author, narrator, episode_count, src_path, dst_path, message, created_at
		FROM scrape_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	logs := make([]ScrapeLog, 0)
	for rows.Next() {
		var l ScrapeLog
		if err := rows.Scan(
			&l.ID, &l.DirName, &l.Status, &l.Source, &l.Confidence, &l.Title, &l.Author,
			&l.Narrator, &l.EpisodeCount, &l.SrcPath, &l.DstPath, &l.Message, &l.CreatedAt,
		); err != nil {
			return nil, err
		}
		logs = append(logs, l)
	}
	return logs, rows.Err()
}

func (s *Store) UpsertProcessedDownload(ctx context.Context, pd ProcessedDownload) error {
	if pd.ProcessedAt == 0 {
		pd.ProcessedAt = time.Now().Unix()
	}
	_, err := s.writer.ExecContext(ctx, `
		INSERT INTO processed_downloads (src_dir, file_count, total_size, latest_mtime_ns, transfer_mode, book_id, dst_rel_dir, processed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(src_dir) DO UPDATE SET
			file_count=excluded.file_count,
			total_size=excluded.total_size,
			latest_mtime_ns=excluded.latest_mtime_ns,
			transfer_mode=excluded.transfer_mode,
			book_id=excluded.book_id,
			dst_rel_dir=excluded.dst_rel_dir,
			processed_at=excluded.processed_at`,
		pd.SrcDir, pd.FileCount, pd.TotalSize, pd.LatestMtimeNs, pd.TransferMode, pd.BookID, pd.DstRelDir, pd.ProcessedAt,
	)
	return err
}

func (s *Store) IsDownloadProcessed(ctx context.Context, srcDir string, fileCount int, totalSize int64, latestMtimeNs int64) (bool, error) {
	var fc int
	var ts, mtime int64
	err := s.reader().QueryRowContext(ctx,
		`SELECT file_count, total_size, latest_mtime_ns FROM processed_downloads WHERE src_dir = ?`, srcDir,
	).Scan(&fc, &ts, &mtime)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return fc == fileCount && ts == totalSize && mtime == latestMtimeNs, nil
}

func (s *Store) ClearProcessedDownloads(ctx context.Context) (int64, error) {
	res, err := s.writer.ExecContext(ctx, `DELETE FROM processed_downloads`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) UpsertDownloadReview(ctx context.Context, r DownloadReview) error {
	now := time.Now().Unix()
	if r.Status == "" {
		r.Status = "pending"
	}
	if r.CreatedAt == 0 {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	isSingle := 0
	if r.IsSingleFile {
		isSingle = 1
	}
	_, err := s.writer.ExecContext(ctx, `
		INSERT INTO download_reviews (
			src_dir, dir_name, download_root, file_count, total_size, latest_mtime_ns,
			status, reason, guess_title, guess_author, guess_narrator, is_single_file,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(src_dir) DO UPDATE SET
			dir_name=excluded.dir_name,
			download_root=excluded.download_root,
			file_count=excluded.file_count,
			total_size=excluded.total_size,
			latest_mtime_ns=excluded.latest_mtime_ns,
			status=excluded.status,
			reason=excluded.reason,
			guess_title=excluded.guess_title,
			guess_author=excluded.guess_author,
			guess_narrator=excluded.guess_narrator,
			is_single_file=excluded.is_single_file,
			updated_at=excluded.updated_at`,
		r.SrcDir, r.DirName, r.DownloadRoot, r.FileCount, r.TotalSize, r.LatestMtimeNs,
		r.Status, r.Reason, r.GuessTitle, r.GuessAuthor, r.GuessNarrator, isSingle,
		r.CreatedAt, r.UpdatedAt,
	)
	return err
}

func (s *Store) GetDownloadReview(ctx context.Context, srcDir string) (*DownloadReview, error) {
	row := s.reader().QueryRowContext(ctx, `
		SELECT src_dir, dir_name, download_root, file_count, total_size, latest_mtime_ns,
			status, reason, guess_title, guess_author, guess_narrator, is_single_file,
			created_at, updated_at
		FROM download_reviews WHERE src_dir = ?`, srcDir)
	var r DownloadReview
	var isSingle int
	err := row.Scan(
		&r.SrcDir, &r.DirName, &r.DownloadRoot, &r.FileCount, &r.TotalSize, &r.LatestMtimeNs,
		&r.Status, &r.Reason, &r.GuessTitle, &r.GuessAuthor, &r.GuessNarrator, &isSingle,
		&r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.IsSingleFile = isSingle == 1
	return &r, nil
}

func (s *Store) ListDownloadReviews(ctx context.Context, status string) ([]DownloadReview, error) {
	query := `
		SELECT src_dir, dir_name, download_root, file_count, total_size, latest_mtime_ns,
			status, reason, guess_title, guess_author, guess_narrator, is_single_file,
			created_at, updated_at
		FROM download_reviews`
	var args []any
	if strings.TrimSpace(status) != "" {
		query += ` WHERE status = ?`
		args = append(args, strings.TrimSpace(status))
	}
	query += ` ORDER BY updated_at DESC`

	rows, err := s.reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]DownloadReview, 0)
	for rows.Next() {
		var r DownloadReview
		var isSingle int
		if err := rows.Scan(
			&r.SrcDir, &r.DirName, &r.DownloadRoot, &r.FileCount, &r.TotalSize, &r.LatestMtimeNs,
			&r.Status, &r.Reason, &r.GuessTitle, &r.GuessAuthor, &r.GuessNarrator, &isSingle,
			&r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		r.IsSingleFile = isSingle == 1
		items = append(items, r)
	}
	return items, rows.Err()
}

func (s *Store) DeleteDownloadReview(ctx context.Context, srcDir string) error {
	_, err := s.writer.ExecContext(ctx, `DELETE FROM download_reviews WHERE src_dir = ?`, srcDir)
	return err
}

func (s *Store) ClearPendingDownloadReviews(ctx context.Context) (int64, error) {
	res, err := s.writer.ExecContext(ctx, `DELETE FROM download_reviews WHERE status = 'pending'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RelocateBookPaths atomically updates a book's rel_dir/original_rel_dir and its episodes' rel_path without changing IDs.
func (s *Store) RelocateBookPaths(ctx context.Context, bookID, newRelDir string, epRelPaths map[string]string) error {
	now := time.Now().Unix()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`UPDATE books SET rel_dir = ?, original_rel_dir = ?, updated_at = ? WHERE id = ?`,
		newRelDir, newRelDir, now, bookID,
	); err != nil {
		return err
	}
	if len(epRelPaths) > 0 {
		stmt, err := tx.PrepareContext(ctx, `UPDATE episodes SET rel_path = ?, updated_at = ? WHERE id = ? AND book_id = ?`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for epID, relPath := range epRelPaths {
			if _, err := stmt.ExecContext(ctx, relPath, now, epID, bookID); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE processed_downloads SET dst_rel_dir = ? WHERE book_id = ?`,
		newRelDir, bookID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveTrashedBookSnapshot inserts a trashed book record and its episodes in a single transaction without touching any active book.
func (s *Store) SaveTrashedBookSnapshot(ctx context.Context, book Book, episodes []Episode) error {
	now := time.Now().Unix()
	if book.ID == "" {
		book.ID = StableID("trash", book.RelDir)
	}
	if book.Language == "" {
		book.Language = "zh-CN"
	}
	book.Status = "trashed"
	if book.TrashedAt == 0 {
		book.TrashedAt = now
	}
	if book.CreatedAt == 0 {
		book.CreatedAt = now
	}
	book.UpdatedAt = now

	totalDur := 0
	var totalSize int64
	for i := range episodes {
		episodes[i].BookID = book.ID
		episodes[i].IndexNum = i + 1
		episodes[i].StartOffset = totalDur
		episodes[i].ID = StableID("ep", episodes[i].RelPath)
		if episodes[i].CreatedAt == 0 {
			episodes[i].CreatedAt = now
		}
		episodes[i].UpdatedAt = now
		if episodes[i].Duration > 0 {
			totalDur += episodes[i].Duration
		}
		totalSize += episodes[i].Size
	}
	book.EpisodeCount = len(episodes)
	book.TotalDuration = totalDur
	book.TotalSize = totalSize

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO books (
			id, title, subtitle, author, narrator, series, series_seq,
			year, genre, description, language, rel_dir, original_rel_dir,
			episode_count, total_duration, total_size, cover_art_id,
			scrape_status, scrape_source, scrape_confidence,
			skip_intro_sec, skip_outro_sec, status, trashed_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		book.ID, book.Title, book.Subtitle, book.Author, book.Narrator, book.Series, book.SeriesSeq,
		book.Year, book.Genre, book.Description, book.Language, book.RelDir, book.OriginalRelDir,
		book.EpisodeCount, book.TotalDuration, book.TotalSize, book.CoverArtID,
		book.ScrapeStatus, book.ScrapeSource, book.ScrapeConfidence,
		book.SkipIntroSec, book.SkipOutroSec, book.Status, book.TrashedAt, book.CreatedAt, book.UpdatedAt,
	); err != nil {
		return err
	}

	if len(episodes) > 0 {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO episodes (
				id, book_id, index_num, title, file_name, rel_path, duration, start_offset,
				bit_rate, sample_rate, channels, size, suffix, content_type, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`)
		if err != nil {
			return err
		}
		defer stmt.Close()

		for _, ep := range episodes {
			if _, err := stmt.ExecContext(ctx,
				ep.ID, ep.BookID, ep.IndexNum, ep.Title, ep.FileName, ep.RelPath,
				ep.Duration, ep.StartOffset, ep.BitRate, ep.SampleRate, ep.Channels,
				ep.Size, ep.Suffix, ep.ContentType, ep.CreatedAt, ep.UpdatedAt,
			); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}
