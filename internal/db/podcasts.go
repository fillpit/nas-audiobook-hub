package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const podcastColumns = `id, feed_url, title, author, description, link, language, category, explicit,
	image_url, cover_art_id, rel_dir, auto_download, auto_download_limit, retention_count,
	skip_intro_sec, skip_outro_sec, etag, last_modified, last_fetched_at, last_episode_at,
	last_error, episode_count, downloaded_count, total_size, created_at, updated_at`

const podcastColumnsAliased = `p.id, p.feed_url, p.title, p.author, p.description, p.link, p.language, p.category, p.explicit,
	p.image_url, p.cover_art_id, p.rel_dir, p.auto_download, p.auto_download_limit, p.retention_count,
	p.skip_intro_sec, p.skip_outro_sec, p.etag, p.last_modified, p.last_fetched_at, p.last_episode_at,
	p.last_error, p.episode_count, p.downloaded_count, p.total_size, p.created_at, p.updated_at`

func scanPodcast(scanner interface{ Scan(dest ...any) error }) (Podcast, error) {
	var p Podcast
	var explicitInt, autoDlInt int
	err := scanner.Scan(
		&p.ID, &p.FeedURL, &p.Title, &p.Author, &p.Description, &p.Link, &p.Language, &p.Category, &explicitInt,
		&p.ImageURL, &p.CoverArtID, &p.RelDir, &autoDlInt, &p.AutoDownloadLimit, &p.RetentionCount,
		&p.SkipIntroSec, &p.SkipOutroSec, &p.ETag, &p.LastModified, &p.LastFetchedAt, &p.LastEpisodeAt,
		&p.LastError, &p.EpisodeCount, &p.DownloadedCount, &p.TotalSize, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return p, err
	}
	p.Explicit = explicitInt == 1
	p.AutoDownload = autoDlInt == 1
	return p, nil
}

const podcastEpisodeSelectColsCompact = `
	pe.id, pe.podcast_id, pe.guid, pe.title, pe.subtitle, '', '', pe.link,
	pe.audio_url, pe.image_url, pe.published_at, pe.duration, pe.season, pe.episode_num, pe.episode_type,
	pe.explicit, pe.enclosure_type, pe.enclosure_length, pe.download_status, pe.download_error, pe.downloaded_at,
	pe.file_name, pe.rel_path, pe.size, pe.bit_rate, pe.sample_rate, pe.channels, pe.suffix, pe.content_type,
	pe.created_at, pe.updated_at`

func episodeSelectCols(compact bool) string {
	if compact {
		return podcastEpisodeSelectColsCompact
	}
	return podcastEpisodeSelectCols
}

const podcastEpisodeSelectCols = `
	pe.id, pe.podcast_id, pe.guid, pe.title, pe.subtitle, pe.summary, pe.description_html, pe.link,
	pe.audio_url, pe.image_url, pe.published_at, pe.duration, pe.season, pe.episode_num, pe.episode_type,
	pe.explicit, pe.enclosure_type, pe.enclosure_length, pe.download_status, pe.download_error, pe.downloaded_at,
	pe.file_name, pe.rel_path, pe.size, pe.bit_rate, pe.sample_rate, pe.channels, pe.suffix, pe.content_type,
	pe.created_at, pe.updated_at`

func scanPodcastEpisodeWithMeta(scanner interface{ Scan(dest ...any) error }, withProgress bool) (PodcastEpisode, error) {
	var ep PodcastEpisode
	var explicitInt int
	if !withProgress {
		err := scanner.Scan(
			&ep.ID, &ep.PodcastID, &ep.GUID, &ep.Title, &ep.Subtitle, &ep.Summary, &ep.DescriptionHTML, &ep.Link,
			&ep.AudioURL, &ep.ImageURL, &ep.PublishedAt, &ep.Duration, &ep.Season, &ep.EpisodeNum, &ep.EpisodeType,
			&explicitInt, &ep.EnclosureType, &ep.EnclosureLength, &ep.DownloadStatus, &ep.DownloadError, &ep.DownloadedAt,
			&ep.FileName, &ep.RelPath, &ep.Size, &ep.BitRate, &ep.SampleRate, &ep.Channels, &ep.Suffix, &ep.ContentType,
			&ep.CreatedAt, &ep.UpdatedAt,
		)
		ep.Explicit = explicitInt == 1
		return ep, err
	}

	var (
		podTitle    sql.NullString
		podAuthor   sql.NullString
		podCoverID  sql.NullString
		prUser      sql.NullString
		prPodID     sql.NullString
		prEpID      sql.NullString
		prPos       sql.NullFloat64
		prDur       sql.NullFloat64
		prRatio     sql.NullFloat64
		prSpeed     sql.NullFloat64
		prFin       sql.NullInt64
		prPlayedAt  sql.NullInt64
		prUpdAt     sql.NullInt64
		prUpdAtMs   sql.NullInt64
		prDeviceID  sql.NullString
		aiTrStatus  sql.NullString
		aiSmStatus  sql.NullString
		aiTrlStatus sql.NullString
	)
	err := scanner.Scan(
		&ep.ID, &ep.PodcastID, &ep.GUID, &ep.Title, &ep.Subtitle, &ep.Summary, &ep.DescriptionHTML, &ep.Link,
		&ep.AudioURL, &ep.ImageURL, &ep.PublishedAt, &ep.Duration, &ep.Season, &ep.EpisodeNum, &ep.EpisodeType,
		&explicitInt, &ep.EnclosureType, &ep.EnclosureLength, &ep.DownloadStatus, &ep.DownloadError, &ep.DownloadedAt,
		&ep.FileName, &ep.RelPath, &ep.Size, &ep.BitRate, &ep.SampleRate, &ep.Channels, &ep.Suffix, &ep.ContentType,
		&ep.CreatedAt, &ep.UpdatedAt,
		&podTitle, &podAuthor, &podCoverID,
		&prUser, &prPodID, &prEpID, &prPos, &prDur, &prRatio, &prSpeed, &prFin, &prPlayedAt, &prUpdAt,
		&prUpdAtMs, &prDeviceID,
		&aiTrStatus, &aiSmStatus, &aiTrlStatus,
	)
	if err != nil {
		return ep, err
	}
	ep.Explicit = explicitInt == 1
	ep.PodcastTitle = podTitle.String
	ep.PodcastAuthor = podAuthor.String
	ep.PodcastCoverID = podCoverID.String
	ep.AITranscriptStatus = aiTrStatus.String
	ep.AISummaryStatus = aiSmStatus.String
	ep.AITranslationStatus = aiTrlStatus.String
	if prEpID.Valid && prEpID.String != "" {
		updMs := prUpdAtMs.Int64
		if updMs == 0 && prUpdAt.Int64 > 0 {
			updMs = prUpdAt.Int64 * 1000
		}
		ep.Progress = &PodcastProgress{
			Username:      prUser.String,
			PodcastID:     prPodID.String,
			EpisodeID:     prEpID.String,
			PositionSec:   prPos.Float64,
			DurationSec:   prDur.Float64,
			ProgressRatio: prRatio.Float64,
			PlaybackSpeed: prSpeed.Float64,
			IsFinished:    prFin.Int64 == 1,
			LastPlayedAt:  prPlayedAt.Int64,
			UpdatedAt:     prUpdAt.Int64,
			UpdatedAtMs:   updMs,
			DeviceID:      prDeviceID.String,
		}
	}
	return ep, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpsertPodcast inserts or updates a podcast subscription metadata record.
func (s *Store) UpsertPodcast(ctx context.Context, p *Podcast) error {
	now := time.Now().Unix()
	if p.ID == "" {
		p.ID = StableID("pod", p.FeedURL)
	}
	if p.CreatedAt == 0 {
		p.CreatedAt = now
	}
	p.UpdatedAt = now

	_, err := s.writer.ExecContext(ctx, `
		INSERT INTO podcasts (
			id, feed_url, title, author, description, link, language, category, explicit,
			image_url, cover_art_id, rel_dir, auto_download, auto_download_limit, retention_count,
			skip_intro_sec, skip_outro_sec, etag, last_modified, last_fetched_at, last_episode_at,
			last_error, episode_count, downloaded_count, total_size, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			title=excluded.title,
			author=excluded.author,
			description=excluded.description,
			link=excluded.link,
			language=excluded.language,
			category=excluded.category,
			explicit=excluded.explicit,
			image_url=CASE WHEN excluded.image_url != '' THEN excluded.image_url ELSE podcasts.image_url END,
			cover_art_id=CASE WHEN excluded.cover_art_id != '' THEN excluded.cover_art_id ELSE podcasts.cover_art_id END,
			rel_dir=CASE WHEN podcasts.rel_dir != '' THEN podcasts.rel_dir ELSE excluded.rel_dir END,
			etag=excluded.etag,
			last_modified=excluded.last_modified,
			last_fetched_at=excluded.last_fetched_at,
			last_error=excluded.last_error,
			updated_at=excluded.updated_at`,
		p.ID, p.FeedURL, p.Title, p.Author, p.Description, p.Link, p.Language, p.Category, boolToInt(p.Explicit),
		p.ImageURL, p.CoverArtID, p.RelDir, boolToInt(p.AutoDownload), p.AutoDownloadLimit, p.RetentionCount,
		p.SkipIntroSec, p.SkipOutroSec, p.ETag, p.LastModified, p.LastFetchedAt, p.LastEpisodeAt,
		p.LastError, p.EpisodeCount, p.DownloadedCount, p.TotalSize, p.CreatedAt, p.UpdatedAt,
	)
	return err
}

func (s *Store) GetPodcastByID(ctx context.Context, id string) (*Podcast, error) {
	var p Podcast
	var explicitInt, autoDlInt int
	err := s.reader().QueryRowContext(ctx, `
		SELECT `+podcastColumnsAliased+`,
			COALESCE(dc.downloading_cnt, 0),
			COALESCE(dc.queued_cnt, 0),
			COALESCE(dc.failed_cnt, 0)
		FROM podcasts p
		LEFT JOIN (
			SELECT podcast_id,
				SUM(CASE WHEN download_status = 'downloading' THEN 1 ELSE 0 END) AS downloading_cnt,
				SUM(CASE WHEN download_status = 'queued' THEN 1 ELSE 0 END) AS queued_cnt,
				SUM(CASE WHEN download_status = 'failed' THEN 1 ELSE 0 END) AS failed_cnt
			FROM podcast_episodes
			WHERE podcast_id = ? AND download_status IN ('downloading', 'queued', 'failed')
			GROUP BY podcast_id
		) dc ON dc.podcast_id = p.id
		WHERE p.id = ?`, id, id,
	).Scan(
		&p.ID, &p.FeedURL, &p.Title, &p.Author, &p.Description, &p.Link, &p.Language, &p.Category, &explicitInt,
		&p.ImageURL, &p.CoverArtID, &p.RelDir, &autoDlInt, &p.AutoDownloadLimit, &p.RetentionCount,
		&p.SkipIntroSec, &p.SkipOutroSec, &p.ETag, &p.LastModified, &p.LastFetchedAt, &p.LastEpisodeAt,
		&p.LastError, &p.EpisodeCount, &p.DownloadedCount, &p.TotalSize, &p.CreatedAt, &p.UpdatedAt,
		&p.DownloadingCount, &p.QueuedCount, &p.FailedCount,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.Explicit = explicitInt == 1
	p.AutoDownload = autoDlInt == 1
	return &p, nil
}

// GetPodcastsByIDs fetches multiple podcasts and their active download counts in bulk.
func (s *Store) GetPodcastsByIDs(ctx context.Context, ids []string) (map[string]Podcast, error) {
	result := make(map[string]Podcast)
	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return result, nil
	}

	placeholders := make([]string, len(unique))
	args := make([]any, len(unique))
	for i, id := range unique {
		placeholders[i] = "?"
		args[i] = id
	}
	inClause := strings.Join(placeholders, ",")

	rows, err := s.reader().QueryContext(ctx,
		`SELECT `+podcastColumns+` FROM podcasts WHERE id IN (`+inClause+`)`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	matchedIDs := make([]string, 0, len(unique))
	for rows.Next() {
		p, scanErr := scanPodcast(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result[p.ID] = p
		matchedIDs = append(matchedIDs, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(matchedIDs) == 0 {
		return result, nil
	}

	cPlaceholders := make([]string, len(matchedIDs))
	cArgs := make([]any, len(matchedIDs))
	for i, id := range matchedIDs {
		cPlaceholders[i] = "?"
		cArgs[i] = id
	}
	cRows, err := s.reader().QueryContext(ctx, `
		SELECT podcast_id,
			COALESCE(SUM(CASE WHEN download_status = 'downloading' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN download_status = 'queued' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN download_status = 'failed' THEN 1 ELSE 0 END), 0)
		FROM podcast_episodes
		WHERE podcast_id IN (`+strings.Join(cPlaceholders, ",")+`)
			AND download_status IN ('downloading', 'queued', 'failed')
		GROUP BY podcast_id`,
		cArgs...,
	)
	if err != nil {
		return nil, err
	}
	defer cRows.Close()

	for cRows.Next() {
		var podID string
		var dl, q, fl int
		if err := cRows.Scan(&podID, &dl, &q, &fl); err != nil {
			return nil, err
		}
		if p, ok := result[podID]; ok {
			p.DownloadingCount = dl
			p.QueuedCount = q
			p.FailedCount = fl
			result[podID] = p
		}
	}
	if err := cRows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Store) GetPodcastByFeedURL(ctx context.Context, feedURL string) (*Podcast, error) {
	row := s.reader().QueryRowContext(ctx, `SELECT `+podcastColumns+` FROM podcasts WHERE feed_url = ?`, strings.TrimSpace(feedURL))
	p, err := scanPodcast(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) ListPodcasts(ctx context.Context, f PodcastFilter) ([]Podcast, error) {
	var where []string
	var args []any

	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where = append(where, `(title LIKE ? OR author LIKE ? OR category LIKE ? OR description LIKE ?)`)
		args = append(args, like, like, like, like)
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	orderBy := "last_episode_at DESC, created_at DESC"
	switch f.Sort {
	case "title":
		orderBy = "title COLLATE NOCASE ASC"
	case "added":
		orderBy = "created_at DESC"
	}

	rows, err := s.reader().QueryContext(ctx,
		`SELECT `+podcastColumns+` FROM podcasts`+whereSQL+` ORDER BY `+orderBy,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]Podcast, 0)
	for rows.Next() {
		p, err := scanPodcast(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.populatePodcastDownloadCounts(ctx, res); err != nil {
		return nil, err
	}
	return res, nil
}

func (s *Store) populatePodcastDownloadCounts(ctx context.Context, pods []Podcast) error {
	if len(pods) == 0 {
		return nil
	}
	rows, err := s.reader().QueryContext(ctx, `
		SELECT podcast_id,
			COALESCE(SUM(CASE WHEN download_status = 'downloading' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN download_status = 'queued' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN download_status = 'failed' THEN 1 ELSE 0 END), 0)
		FROM podcast_episodes
		WHERE download_status IN ('downloading', 'queued', 'failed')
		GROUP BY podcast_id`,
	)
	if err != nil {
		return err
	}
	defer rows.Close()

	type dlCounts struct {
		downloading int
		queued      int
		failed      int
	}
	byPod := make(map[string]dlCounts)
	for rows.Next() {
		var podID string
		var c dlCounts
		if err := rows.Scan(&podID, &c.downloading, &c.queued, &c.failed); err != nil {
			return err
		}
		byPod[podID] = c
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range pods {
		if c, ok := byPod[pods[i].ID]; ok {
			pods[i].DownloadingCount = c.downloading
			pods[i].QueuedCount = c.queued
			pods[i].FailedCount = c.failed
		}
	}
	return nil
}

func (s *Store) UpdatePodcastSettings(ctx context.Context, id string, autoDownload bool, autoDownloadLimit, retentionCount, skipIntroSec, skipOutroSec int) error {
	if autoDownloadLimit < 0 {
		autoDownloadLimit = 0
	}
	if retentionCount < 0 {
		retentionCount = 0
	}
	if skipIntroSec < 0 {
		skipIntroSec = 0
	}
	if skipOutroSec < 0 {
		skipOutroSec = 0
	}
	_, err := s.writer.ExecContext(ctx, `
		UPDATE podcasts
		SET auto_download = ?, auto_download_limit = ?, retention_count = ?,
			skip_intro_sec = ?, skip_outro_sec = ?, updated_at = ?
		WHERE id = ?`,
		boolToInt(autoDownload), autoDownloadLimit, retentionCount,
		skipIntroSec, skipOutroSec, time.Now().Unix(), id,
	)
	return err
}

func (s *Store) UpdatePodcastCoverArt(ctx context.Context, id, coverArtID string) error {
	_, err := s.writer.ExecContext(ctx,
		`UPDATE podcasts SET cover_art_id = ?, updated_at = ? WHERE id = ?`,
		coverArtID, time.Now().Unix(), id,
	)
	return err
}

func (s *Store) UpdatePodcastFetchState(ctx context.Context, id, etag, lastModified, lastError string, fetchedAt int64) error {
	_, err := s.writer.ExecContext(ctx, `
		UPDATE podcasts
		SET etag = ?, last_modified = ?, last_error = ?, last_fetched_at = ?, updated_at = ?
		WHERE id = ?`,
		etag, lastModified, lastError, fetchedAt, time.Now().Unix(), id,
	)
	return err
}

func (s *Store) RecalcPodcastStats(ctx context.Context, podcastID string) error {
	_, err := s.writer.ExecContext(ctx, `
		UPDATE podcasts
		SET (episode_count, downloaded_count, total_size, last_episode_at) = (
			SELECT
				COUNT(*),
				COALESCE(SUM(CASE WHEN download_status = 'downloaded' THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN download_status = 'downloaded' THEN size ELSE 0 END), 0),
				COALESCE(MAX(published_at), 0)
			FROM podcast_episodes
			WHERE podcast_id = ?
		), updated_at = ?
		WHERE id = ?`,
		podcastID, time.Now().Unix(), podcastID,
	)
	return err
}

func (s *Store) DeletePodcast(ctx context.Context, id string) error {
	_, err := s.writer.ExecContext(ctx, `DELETE FROM podcasts WHERE id = ?`, id)
	return err
}

// UpsertPodcastEpisodes inserts new episodes and updates metadata of existing episodes
// WITHOUT overwriting local file fields, deleting historical episodes, or rewriting unchanged rows.
func (s *Store) UpsertPodcastEpisodes(ctx context.Context, podcastID string, eps []PodcastEpisode) ([]string, error) {
	now := time.Now().Unix()

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	existingMap := make(map[string]string)
	rows, err := tx.QueryContext(ctx, `SELECT guid, id FROM podcast_episodes WHERE podcast_id = ?`, podcastID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var guid, id string
		if scanErr := rows.Scan(&guid, &id); scanErr != nil {
			_ = rows.Close()
			return nil, scanErr
		}
		existingMap[guid] = id
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	var insertStmt, updateStmt *sql.Stmt
	defer func() {
		if insertStmt != nil {
			_ = insertStmt.Close()
		}
		if updateStmt != nil {
			_ = updateStmt.Close()
		}
	}()

	var newIDs []string
	seenGUID := make(map[string]bool, len(eps))
	for _, ep := range eps {
		guid := strings.TrimSpace(ep.GUID)
		if guid == "" || seenGUID[guid] {
			continue
		}
		seenGUID[guid] = true

		epID := existingMap[guid]
		isNew := epID == ""
		if isNew {
			if insertStmt == nil {
				insertStmt, err = tx.PrepareContext(ctx, `
					INSERT INTO podcast_episodes (
						id, podcast_id, guid, title, subtitle, summary, description_html, link,
						audio_url, image_url, published_at, duration, season, episode_num, episode_type,
						explicit, enclosure_type, enclosure_length, download_status, download_error, downloaded_at,
						file_name, rel_path, size, bit_rate, sample_rate, channels, suffix, content_type,
						created_at, updated_at
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
				if err != nil {
					return nil, err
				}
			}
			epID = ep.ID
			if epID == "" {
				epID = StableID("pep", podcastID+"|"+guid)
			}
			dlStatus := ep.DownloadStatus
			if dlStatus == "" {
				dlStatus = "none"
			}
			createdAt := ep.CreatedAt
			if createdAt == 0 {
				createdAt = now
			}
			_, err = insertStmt.ExecContext(ctx,
				epID, podcastID, guid, ep.Title, ep.Subtitle, ep.Summary, ep.DescriptionHTML, ep.Link,
				ep.AudioURL, ep.ImageURL, ep.PublishedAt, ep.Duration, ep.Season, ep.EpisodeNum, ep.EpisodeType,
				boolToInt(ep.Explicit), ep.EnclosureType, ep.EnclosureLength, dlStatus, ep.DownloadError, ep.DownloadedAt,
				ep.FileName, ep.RelPath, ep.Size, ep.BitRate, ep.SampleRate, ep.Channels, ep.Suffix, ep.ContentType,
				createdAt, now,
			)
			if err != nil {
				return nil, err
			}
			newIDs = append(newIDs, epID)
		} else {
			if updateStmt == nil {
				updateStmt, err = tx.PrepareContext(ctx, `
					UPDATE podcast_episodes
					SET title = ?,
						subtitle = ?,
						summary = ?,
						description_html = ?,
						link = ?,
						audio_url = CASE WHEN ? != '' THEN ? ELSE audio_url END,
						image_url = CASE WHEN ? != '' THEN ? ELSE image_url END,
						published_at = CASE WHEN ? > 0 THEN ? ELSE published_at END,
						duration = CASE WHEN download_status != 'downloaded' AND duration = 0 AND ? > 0 THEN ? ELSE duration END,
						season = ?,
						episode_num = ?,
						episode_type = ?,
						explicit = ?,
						enclosure_type = CASE WHEN ? != '' THEN ? ELSE enclosure_type END,
						enclosure_length = CASE WHEN ? > 0 THEN ? ELSE enclosure_length END,
						updated_at = ?
					WHERE id = ? AND (
						title != ? OR
						subtitle != ? OR
						summary != ? OR
						description_html != ? OR
						link != ? OR
						(? != '' AND audio_url != ?) OR
						(? != '' AND image_url != ?) OR
						(? > 0 AND published_at != ?) OR
						(download_status != 'downloaded' AND duration = 0 AND ? > 0) OR
						season != ? OR
						episode_num != ? OR
						episode_type != ? OR
						explicit != ? OR
						(? != '' AND enclosure_type != ?) OR
						(? > 0 AND enclosure_length != ?)
					)`)
				if err != nil {
					return nil, err
				}
			}
			explicitInt := boolToInt(ep.Explicit)
			_, err = updateStmt.ExecContext(ctx,
				ep.Title, ep.Subtitle, ep.Summary, ep.DescriptionHTML, ep.Link,
				ep.AudioURL, ep.AudioURL,
				ep.ImageURL, ep.ImageURL,
				ep.PublishedAt, ep.PublishedAt,
				ep.Duration, ep.Duration,
				ep.Season, ep.EpisodeNum, ep.EpisodeType,
				explicitInt,
				ep.EnclosureType, ep.EnclosureType,
				ep.EnclosureLength, ep.EnclosureLength,
				now, epID,
				ep.Title, ep.Subtitle, ep.Summary, ep.DescriptionHTML, ep.Link,
				ep.AudioURL, ep.AudioURL,
				ep.ImageURL, ep.ImageURL,
				ep.PublishedAt, ep.PublishedAt,
				ep.Duration,
				ep.Season, ep.EpisodeNum, ep.EpisodeType,
				explicitInt,
				ep.EnclosureType, ep.EnclosureType,
				ep.EnclosureLength, ep.EnclosureLength,
			)
			if err != nil {
				return nil, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return newIDs, nil
}

func (s *Store) GetPodcastEpisodeByID(ctx context.Context, id, username string) (*PodcastEpisode, error) {
	query := `SELECT ` + podcastEpisodeSelectCols + `,
		p.title, p.author, p.cover_art_id,
		pp.username, pp.podcast_id, pp.episode_id, pp.position_sec, pp.duration_sec,
		pp.progress_ratio, pp.playback_speed, pp.is_finished, pp.last_played_at, pp.updated_at,
		pp.updated_at_ms, pp.device_id,
		ai.transcript_status, ai.summary_status, ai.translation_status
		FROM podcast_episodes pe
		JOIN podcasts p ON p.id = pe.podcast_id
		LEFT JOIN podcast_progress pp ON pp.episode_id = pe.id AND pp.username = ?
		LEFT JOIN podcast_episode_ai ai ON ai.episode_id = pe.id
		WHERE pe.id = ?`
	row := s.reader().QueryRowContext(ctx, query, username, id)
	ep, err := scanPodcastEpisodeWithMeta(row, true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ep, nil
}

func (s *Store) GetPodcastProgressStamp(ctx context.Context, username, podcastID string) (count int, maxUpdatedAtMs int64, maxUpdatedAt int64, err error) {
	err = s.reader().QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(MAX(updated_at_ms), 0), COALESCE(MAX(updated_at), 0)
		FROM podcast_progress
		WHERE username = ? AND podcast_id = ?`,
		username, podcastID,
	).Scan(&count, &maxUpdatedAtMs, &maxUpdatedAt)
	return count, maxUpdatedAtMs, maxUpdatedAt, err
}

func (s *Store) ListPodcastEpisodes(ctx context.Context, podcastID, username string, q PodcastEpisodeQuery) ([]PodcastEpisode, int, error) {
	where := []string{"pe.podcast_id = ?"}
	filterArgs := []any{podcastID}

	if kw := strings.TrimSpace(q.Query); kw != "" {
		like := "%" + kw + "%"
		where = append(where, `(pe.title LIKE ? OR pe.summary LIKE ?)`)
		filterArgs = append(filterArgs, like, like)
	}

	joinProgressForCount := false
	innerJoinProgress := false
	switch q.Status {
	case "downloaded":
		where = append(where, `pe.download_status = 'downloaded'`)
	case "failed":
		where = append(where, `pe.download_status = 'failed'`)
	case "unplayed":
		joinProgressForCount = true
		where = append(where, `(pp.episode_id IS NULL OR (pp.is_finished = 0 AND pp.position_sec <= 0))`)
	case "in_progress":
		joinProgressForCount = true
		innerJoinProgress = true
		where = append(where, `(pp.is_finished = 0 AND pp.position_sec > 0)`)
	case "finished":
		joinProgressForCount = true
		innerJoinProgress = true
		where = append(where, `pp.is_finished = 1`)
	}

	whereSQL := " WHERE " + strings.Join(where, " AND ")

	var total int
	if !q.SkipCount {
		var countSQL string
		var countArgs []any
		if joinProgressForCount {
			joinKw := "LEFT JOIN"
			if innerJoinProgress {
				joinKw = "INNER JOIN"
			}
			countSQL = `SELECT COUNT(*) FROM podcast_episodes pe
				` + joinKw + ` podcast_progress pp ON pp.episode_id = pe.id AND pp.username = ?` + whereSQL
			countArgs = append([]any{username}, filterArgs...)
		} else {
			countSQL = `SELECT COUNT(*) FROM podcast_episodes pe` + whereSQL
			countArgs = filterArgs
		}
		if err := s.reader().QueryRowContext(ctx, countSQL, countArgs...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}

	orderDir := "DESC"
	if strings.EqualFold(q.Order, "asc") {
		orderDir = "ASC"
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 5000 {
		limit = 5000
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}

	listJoinKw := "LEFT JOIN"
	if innerJoinProgress {
		listJoinKw = "INNER JOIN"
	}
	listSQL := `SELECT ` + episodeSelectCols(q.Compact) + `,
		p.title, p.author, p.cover_art_id,
		pp.username, pp.podcast_id, pp.episode_id, pp.position_sec, pp.duration_sec,
		pp.progress_ratio, pp.playback_speed, pp.is_finished, pp.last_played_at, pp.updated_at,
		pp.updated_at_ms, pp.device_id,
		ai.transcript_status, ai.summary_status, ai.translation_status
		FROM podcast_episodes pe
		JOIN podcasts p ON p.id = pe.podcast_id
		` + listJoinKw + ` podcast_progress pp ON pp.episode_id = pe.id AND pp.username = ?
		LEFT JOIN podcast_episode_ai ai ON ai.episode_id = pe.id` +
		whereSQL +
		fmt.Sprintf(` ORDER BY pe.published_at %s, pe.created_at %s LIMIT ? OFFSET ?`, orderDir, orderDir)

	listArgs := make([]any, 0, len(filterArgs)+3)
	listArgs = append(listArgs, username)
	listArgs = append(listArgs, filterArgs...)
	listArgs = append(listArgs, limit, offset)
	rows, err := s.reader().QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	res := make([]PodcastEpisode, 0)
	for rows.Next() {
		ep, err := scanPodcastEpisodeWithMeta(rows, true)
		if err != nil {
			return nil, 0, err
		}
		res = append(res, ep)
	}
	return res, total, rows.Err()
}

func (s *Store) ListLatestPodcastEpisodes(ctx context.Context, username string, f PodcastLatestFilter) ([]PodcastEpisode, int, error) {
	where := []string{"1=1"}
	joinProgressForCount := false

	switch f.Filter {
	case "downloaded":
		where = append(where, `pe.download_status = 'downloaded'`)
	case "unplayed":
		joinProgressForCount = true
		where = append(where, `(pp.episode_id IS NULL OR pp.is_finished = 0)`)
	}

	whereSQL := " WHERE " + strings.Join(where, " AND ")
	var total int
	if !f.SkipCount {
		var countSQL string
		var countArgs []any
		if joinProgressForCount {
			countSQL = `SELECT COUNT(*) FROM podcast_episodes pe
				LEFT JOIN podcast_progress pp ON pp.episode_id = pe.id AND pp.username = ?` + whereSQL
			countArgs = []any{username}
		} else {
			countSQL = `SELECT COUNT(*) FROM podcast_episodes pe` + whereSQL
		}
		if err := s.reader().QueryRowContext(ctx, countSQL, countArgs...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	listSQL := `SELECT ` + episodeSelectCols(f.Compact) + `,
		p.title, p.author, p.cover_art_id,
		pp.username, pp.podcast_id, pp.episode_id, pp.position_sec, pp.duration_sec,
		pp.progress_ratio, pp.playback_speed, pp.is_finished, pp.last_played_at, pp.updated_at,
		pp.updated_at_ms, pp.device_id,
		ai.transcript_status, ai.summary_status, ai.translation_status
		FROM podcast_episodes pe
		JOIN podcasts p ON p.id = pe.podcast_id
		LEFT JOIN podcast_progress pp ON pp.episode_id = pe.id AND pp.username = ?
		LEFT JOIN podcast_episode_ai ai ON ai.episode_id = pe.id` +
		whereSQL +
		` ORDER BY pe.published_at DESC, pe.created_at DESC LIMIT ? OFFSET ?`

	rows, err := s.reader().QueryContext(ctx, listSQL, username, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	res := make([]PodcastEpisode, 0)
	for rows.Next() {
		ep, err := scanPodcastEpisodeWithMeta(rows, true)
		if err != nil {
			return nil, 0, err
		}
		res = append(res, ep)
	}
	return res, total, rows.Err()
}

// SearchPodcastEpisodes searches podcast episodes by title, summary, podcast metadata, or completed AI overview.
func (s *Store) SearchPodcastEpisodes(ctx context.Context, username, query string, limit int) ([]PodcastEpisode, int, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []PodcastEpisode{}, 0, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	like := "%" + q + "%"
	whereSQL := ` WHERE (
		pe.title LIKE ?
		OR pe.summary LIKE ?
		OR p.title LIKE ?
		OR p.author LIKE ?
		OR (ai.summary_status = 'completed' AND ai.overview LIKE ?)
	)`
	filterArgs := []any{like, like, like, like, like}

	var total int
	countSQL := `SELECT COUNT(*)
		FROM podcast_episodes pe
		JOIN podcasts p ON p.id = pe.podcast_id
		LEFT JOIN podcast_episode_ai ai ON ai.episode_id = pe.id` + whereSQL
	if err := s.reader().QueryRowContext(ctx, countSQL, filterArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}

	listSQL := `SELECT ` + episodeSelectCols(true) + `,
		p.title, p.author, p.cover_art_id,
		pp.username, pp.podcast_id, pp.episode_id, pp.position_sec, pp.duration_sec,
		pp.progress_ratio, pp.playback_speed, pp.is_finished, pp.last_played_at, pp.updated_at,
		pp.updated_at_ms, pp.device_id,
		ai.transcript_status, ai.summary_status, ai.translation_status
		FROM podcast_episodes pe
		JOIN podcasts p ON p.id = pe.podcast_id
		LEFT JOIN podcast_progress pp ON pp.episode_id = pe.id AND pp.username = ?
		LEFT JOIN podcast_episode_ai ai ON ai.episode_id = pe.id` +
		whereSQL +
		` ORDER BY pe.published_at DESC, pe.created_at DESC LIMIT ?`

	listArgs := make([]any, 0, 1+len(filterArgs)+1)
	listArgs = append(listArgs, username)
	listArgs = append(listArgs, filterArgs...)
	listArgs = append(listArgs, limit)

	rows, err := s.reader().QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	res := make([]PodcastEpisode, 0)
	for rows.Next() {
		ep, err := scanPodcastEpisodeWithMeta(rows, true)
		if err != nil {
			return nil, 0, err
		}
		res = append(res, ep)
	}
	return res, total, rows.Err()
}

func (s *Store) ListInProgressPodcastEpisodes(ctx context.Context, username string, limit int) ([]PodcastEpisode, error) {
	if limit <= 0 {
		limit = 12
	}
	query := `SELECT ` + podcastEpisodeSelectCols + `,
		p.title, p.author, p.cover_art_id,
		pp.username, pp.podcast_id, pp.episode_id, pp.position_sec, pp.duration_sec,
		pp.progress_ratio, pp.playback_speed, pp.is_finished, pp.last_played_at, pp.updated_at,
		pp.updated_at_ms, pp.device_id,
		ai.transcript_status, ai.summary_status, ai.translation_status
		FROM podcast_progress pp
		JOIN podcast_episodes pe ON pe.id = pp.episode_id
		JOIN podcasts p ON p.id = pe.podcast_id
		LEFT JOIN podcast_episode_ai ai ON ai.episode_id = pe.id
		WHERE pp.username = ? AND pp.is_finished = 0 AND pp.position_sec > 0
		ORDER BY pp.last_played_at DESC
		LIMIT ?`
	rows, err := s.reader().QueryContext(ctx, query, username, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]PodcastEpisode, 0)
	for rows.Next() {
		ep, err := scanPodcastEpisodeWithMeta(rows, true)
		if err != nil {
			return nil, err
		}
		res = append(res, ep)
	}
	return res, rows.Err()
}

func (s *Store) UpdatePodcastEpisodeDownloadState(ctx context.Context, epID, status, errMsg string) error {
	_, err := s.writer.ExecContext(ctx, `
		UPDATE podcast_episodes
		SET download_status = ?, download_error = ?, updated_at = ?
		WHERE id = ?`,
		status, errMsg, time.Now().Unix(), epID,
	)
	return err
}

func (s *Store) MarkPodcastEpisodeDownloaded(ctx context.Context, epID, fileName, relPath string, size int64, duration, bitRate, sampleRate, channels int, suffix, contentType string, downloadedAt int64) error {
	now := time.Now().Unix()
	if downloadedAt == 0 {
		downloadedAt = now
	}
	_, err := s.writer.ExecContext(ctx, `
		UPDATE podcast_episodes
		SET download_status = 'downloaded',
			download_error = '',
			downloaded_at = ?,
			file_name = ?,
			rel_path = ?,
			size = ?,
			duration = CASE WHEN ? > 0 THEN ? ELSE duration END,
			bit_rate = ?,
			sample_rate = ?,
			channels = ?,
			suffix = ?,
			content_type = ?,
			updated_at = ?
		WHERE id = ?`,
		downloadedAt, fileName, relPath, size,
		duration, duration, bitRate, sampleRate, channels, suffix, contentType, now, epID,
	)
	return err
}

func (s *Store) ClearPodcastEpisodeLocalFile(ctx context.Context, epID string) error {
	_, err := s.writer.ExecContext(ctx, `
		UPDATE podcast_episodes
		SET download_status = 'none',
			download_error = '',
			downloaded_at = 0,
			file_name = '',
			rel_path = '',
			size = 0,
			bit_rate = 0,
			sample_rate = 0,
			channels = 0,
			suffix = '',
			content_type = '',
			updated_at = ?
		WHERE id = ?`,
		time.Now().Unix(), epID,
	)
	return err
}

func (s *Store) ListPodcastEpisodesByStatus(ctx context.Context, statuses ...string) ([]PodcastEpisode, error) {
	if len(statuses) == 0 {
		return []PodcastEpisode{}, nil
	}
	placeholders := make([]string, len(statuses))
	args := make([]any, len(statuses))
	for i, st := range statuses {
		placeholders[i] = "?"
		args[i] = st
	}
	rows, err := s.reader().QueryContext(ctx,
		`SELECT `+strings.ReplaceAll(podcastEpisodeSelectCols, "pe.", "")+`
		FROM podcast_episodes WHERE download_status IN (`+strings.Join(placeholders, ",")+`)
		ORDER BY published_at DESC`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]PodcastEpisode, 0)
	for rows.Next() {
		ep, err := scanPodcastEpisodeWithMeta(rows, false)
		if err != nil {
			return nil, err
		}
		res = append(res, ep)
	}
	return res, rows.Err()
}

func (s *Store) ListUndownloadedEpisodeIDs(ctx context.Context, podcastID string, limit int) ([]string, error) {
	query := `SELECT id FROM podcast_episodes
		WHERE podcast_id = ? AND download_status IN ('none', 'failed') AND audio_url != ''
		ORDER BY published_at DESC, created_at DESC`
	var args []any
	args = append(args, podcastID)
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) ResetStaleDownloadingEpisodes(ctx context.Context) (int64, error) {
	res, err := s.writer.ExecContext(ctx,
		`UPDATE podcast_episodes SET download_status = 'queued', updated_at = ? WHERE download_status = 'downloading'`,
		time.Now().Unix(),
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) ListDownloadedEpisodesForRetention(ctx context.Context, podcastID string) ([]PodcastEpisode, error) {
	rows, err := s.reader().QueryContext(ctx,
		`SELECT `+strings.ReplaceAll(podcastEpisodeSelectCols, "pe.", "")+`
		FROM podcast_episodes
		WHERE podcast_id = ? AND download_status = 'downloaded'
		ORDER BY published_at DESC, downloaded_at DESC`,
		podcastID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]PodcastEpisode, 0)
	for rows.Next() {
		ep, err := scanPodcastEpisodeWithMeta(rows, false)
		if err != nil {
			return nil, err
		}
		res = append(res, ep)
	}
	return res, rows.Err()
}

func getPodcastProgressWithQueryer(ctx context.Context, q queryer, username, episodeID string) (*PodcastProgress, error) {
	var p PodcastProgress
	var isFin int
	err := q.QueryRowContext(ctx, `
		SELECT username, podcast_id, episode_id, position_sec, duration_sec,
			progress_ratio, playback_speed, is_finished, last_played_at, updated_at,
			updated_at_ms, client_updated_at_ms, device_id
		FROM podcast_progress WHERE username = ? AND episode_id = ?`, username, episodeID,
	).Scan(
		&p.Username, &p.PodcastID, &p.EpisodeID, &p.PositionSec, &p.DurationSec,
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

func (s *Store) GetPodcastProgress(ctx context.Context, username, episodeID string) (*PodcastProgress, error) {
	return getPodcastProgressWithQueryer(ctx, s.reader(), username, episodeID)
}

func (s *Store) ListPodcastProgressByUser(ctx context.Context, username string) ([]PodcastProgress, error) {
	rows, err := s.reader().QueryContext(ctx, `
		SELECT username, podcast_id, episode_id, position_sec, duration_sec,
			progress_ratio, playback_speed, is_finished, last_played_at, updated_at,
			updated_at_ms, client_updated_at_ms, device_id
		FROM podcast_progress
		WHERE username = ?
		ORDER BY updated_at DESC`, username,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]PodcastProgress, 0)
	for rows.Next() {
		var p PodcastProgress
		var isFin int
		if err := rows.Scan(
			&p.Username, &p.PodcastID, &p.EpisodeID, &p.PositionSec, &p.DurationSec,
			&p.ProgressRatio, &p.PlaybackSpeed, &isFin, &p.LastPlayedAt, &p.UpdatedAt,
			&p.UpdatedAtMs, &p.ClientUpdatedAtMs, &p.DeviceID,
		); err != nil {
			return nil, err
		}
		p.IsFinished = isFin == 1
		if p.UpdatedAtMs == 0 && p.UpdatedAt > 0 {
			p.UpdatedAtMs = p.UpdatedAt * 1000
		}
		res = append(res, p)
	}
	return res, rows.Err()
}

// PodcastProgressTx exposes transactional context for computing a podcast episode progress transition.
type PodcastProgressTx struct {
	PodcastID       string
	EpisodeDuration int
	Existing        *PodcastProgress
}

func upsertPodcastProgressRow(ctx context.Context, exec interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, p PodcastProgress) error {
	_, err := exec.ExecContext(ctx, `
		INSERT INTO podcast_progress (
			username, podcast_id, episode_id, position_sec, duration_sec,
			progress_ratio, playback_speed, is_finished, last_played_at, updated_at,
			updated_at_ms, client_updated_at_ms, device_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(username, episode_id) DO UPDATE SET
			position_sec=excluded.position_sec,
			duration_sec=excluded.duration_sec,
			progress_ratio=excluded.progress_ratio,
			playback_speed=excluded.playback_speed,
			is_finished=excluded.is_finished,
			last_played_at=excluded.last_played_at,
			updated_at=excluded.updated_at,
			updated_at_ms=excluded.updated_at_ms,
			client_updated_at_ms=excluded.client_updated_at_ms,
			device_id=excluded.device_id`,
		p.Username, p.PodcastID, p.EpisodeID, p.PositionSec, p.DurationSec,
		p.ProgressRatio, p.PlaybackSpeed, boolToInt(p.IsFinished), p.LastPlayedAt, p.UpdatedAt,
		p.UpdatedAtMs, p.ClientUpdatedAtMs, p.DeviceID,
	)
	return err
}

// SavePodcastProgress writes a PodcastProgress row verbatim without applying transition rules.
func (s *Store) SavePodcastProgress(ctx context.Context, p PodcastProgress) error {
	return upsertPodcastProgressRow(ctx, s.writer, p)
}

// UpdatePodcastProgressTx runs a caller-supplied transition inside a write transaction and persists changes atomically.
func (s *Store) UpdatePodcastProgressTx(
	ctx context.Context,
	username, episodeID string,
	fn func(tx PodcastProgressTx) (next PodcastProgress, persist bool, err error),
) (PodcastProgress, bool, error) {
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return PodcastProgress{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var podcastID string
	var epDur int
	err = tx.QueryRowContext(ctx, `SELECT podcast_id, duration FROM podcast_episodes WHERE id = ?`, episodeID).Scan(&podcastID, &epDur)
	if errors.Is(err, sql.ErrNoRows) {
		return PodcastProgress{}, false, sql.ErrNoRows
	}
	if err != nil {
		return PodcastProgress{}, false, err
	}

	existing, err := getPodcastProgressWithQueryer(ctx, tx, username, episodeID)
	if err != nil {
		return PodcastProgress{}, false, err
	}

	next, persist, err := fn(PodcastProgressTx{
		PodcastID:       podcastID,
		EpisodeDuration: epDur,
		Existing:        existing,
	})
	if err != nil {
		return PodcastProgress{}, false, err
	}
	if !persist {
		return next, false, nil
	}
	if err := upsertPodcastProgressRow(ctx, tx, next); err != nil {
		return PodcastProgress{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return PodcastProgress{}, false, err
	}
	return next, true, nil
}

// MarkOlderPodcastEpisodesFinished marks episodes older than the newest keepLatest
// episodes of a podcast as finished for the given user without overwriting existing progress rows.
func (s *Store) MarkOlderPodcastEpisodesFinished(ctx context.Context, username, podcastID string, keepLatest int) (int64, error) {
	username = strings.TrimSpace(username)
	if username == "" || keepLatest < 0 {
		return 0, nil
	}

	rows, err := s.reader().QueryContext(ctx, `
		SELECT id, duration
		FROM podcast_episodes
		WHERE podcast_id = ?
		ORDER BY published_at DESC, created_at DESC, id DESC
		LIMIT -1 OFFSET ?`,
		podcastID, keepLatest,
	)
	if err != nil {
		return 0, err
	}
	type epItem struct {
		id       string
		duration int
	}
	var older []epItem
	for rows.Next() {
		var item epItem
		if scanErr := rows.Scan(&item.id, &item.duration); scanErr != nil {
			_ = rows.Close()
			return 0, scanErr
		}
		older = append(older, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	_ = rows.Close()

	if len(older) == 0 {
		return 0, nil
	}

	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO podcast_progress (
			username, podcast_id, episode_id, position_sec, duration_sec,
			progress_ratio, playback_speed, is_finished, last_played_at, updated_at,
			updated_at_ms, client_updated_at_ms, device_id
		) VALUES (?, ?, ?, ?, ?, 1.0, 1.0, 1, 0, ?, ?, ?, 'server-subscribe')
		ON CONFLICT(username, episode_id) DO NOTHING`,
	)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	nowMs := time.Now().UnixMilli()
	now := nowMs / 1000
	var inserted int64
	for _, ep := range older {
		durSec := float64(ep.duration)
		posSec := 0.0
		if durSec > 0 {
			posSec = durSec
		}
		res, execErr := stmt.ExecContext(ctx, username, podcastID, ep.id, posSec, durSec, now, nowMs, nowMs)
		if execErr != nil {
			return 0, execErr
		}
		if n, raErr := res.RowsAffected(); raErr == nil {
			inserted += n
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}
