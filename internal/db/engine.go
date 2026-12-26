package db

import (
	"bytes"
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"

	_ "modernc.org/sqlite"
)

// Store wraps SQLite persistence and helper operations.
// writer is the single writer connection; readDB is a concurrent read-only pool in WAL mode.
// DB is the single writer connection; readDB is a concurrent read-only pool in WAL mode.
type Store struct {
	writer              *sql.DB
	readDB              *sql.DB
	key                 []byte
	defaultDownloadDirs []string
	defaultTransferMode string

	cacheMu       sync.RWMutex
	rtSettings    *config.RuntimeSettings
	aiSettings    *config.AISettings
	userCache     map[string]User
	rtChangeHooks []func(config.RuntimeSettings)
}

// SigningKey returns a defensive copy of the store's secret key for constructing auth.Authenticator.
func (s *Store) SigningKey() []byte {
	return bytes.Clone(s.key)
}

func (s *Store) reader() *sql.DB {
	if s.readDB != nil {
		return s.readDB
	}
	return s.writer
}

func isMemoryDB(dbPath string) bool {
	low := strings.ToLower(strings.TrimSpace(dbPath))
	return low == ":memory:" || strings.HasPrefix(low, "file::memory:") || strings.Contains(low, "mode=memory")
}

func buildSQLiteDSN(dbPath string, readOnly bool) string {
	sep := "?"
	if strings.Contains(dbPath, "?") {
		sep = "&"
	}
	if readOnly {
		return dbPath + sep +
			"_busy_timeout=10000" +
			"&_foreign_keys=1" +
			"&_pragma=temp_store(MEMORY)" +
			"&_pragma=cache_size(-8000)" +
			"&_pragma=mmap_size(67108864)" +
			"&_query_only=1"
	}
	return dbPath + sep +
		"_busy_timeout=10000" +
		"&_journal_mode=WAL" +
		"&_synchronous=NORMAL" +
		"&_foreign_keys=1" +
		"&_txlock=immediate" +
		"&_pragma=temp_store(MEMORY)" +
		"&_pragma=cache_size(-16000)" +
		"&_pragma=mmap_size(67108864)" +
		"&_pragma=wal_autocheckpoint(1000)"
}

func Open(dbPath string, secretKey []byte, cfg config.Config) (*Store, error) {
	writerDSN := buildSQLiteDSN(dbPath, false)
	sqlDB, err := sql.Open("sqlite", writerDSN)
	if err != nil {
		return nil, err
	}
	// Keep single writer connection to serialize writes and avoid SQLITE_BUSY under concurrent tasks.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(0)

	s := &Store{
		writer:              sqlDB,
		key:                 bytes.Clone(secretKey),
		defaultDownloadDirs: cfg.DefaultDownloadDirs(),
		defaultTransferMode: cfg.DefaultTransferMode(),
		userCache:           make(map[string]User),
	}
	if err := s.migrate(context.Background()); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	if err := s.ensureDefaults(context.Background(), cfg); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	if isMemoryDB(dbPath) {
		s.readDB = sqlDB
	} else {
		readDB, err := sql.Open("sqlite", buildSQLiteDSN(dbPath, true))
		if err != nil {
			_ = sqlDB.Close()
			return nil, err
		}
		maxReaders := runtime.NumCPU()
		if maxReaders < 4 {
			maxReaders = 4
		} else if maxReaders > 8 {
			maxReaders = 8
		}
		readDB.SetMaxOpenConns(maxReaders)
		readDB.SetMaxIdleConns(maxReaders)
		readDB.SetConnMaxIdleTime(5 * time.Minute)
		readDB.SetConnMaxLifetime(0)
		if err := readDB.PingContext(context.Background()); err != nil {
			_ = readDB.Close()
			_ = sqlDB.Close()
			return nil, err
		}
		s.readDB = readDB
	}

	return s, nil
}

func (s *Store) Close() error {
	if s.writer != nil {
		_, _ = s.writer.Exec(`PRAGMA optimize`)
	}
	var readErr, writeErr error
	if s.readDB != nil && s.readDB != s.writer {
		readErr = s.readDB.Close()
	}
	if s.writer != nil {
		writeErr = s.writer.Close()
	}
	return errors.Join(readErr, writeErr)
}

// StatsSummary formats current SQLite connection pool metrics for diagnostic logs.
func (s *Store) StatsSummary() string {
	if s == nil || s.writer == nil {
		return "db=nil"
	}
	wst := s.writer.Stats()
	if s.readDB == nil || s.readDB == s.writer {
		return fmt.Sprintf("write={open=%d inUse=%d idle=%d waitCount=%d waitDur=%s}",
			wst.OpenConnections, wst.InUse, wst.Idle, wst.WaitCount, wst.WaitDuration.Round(time.Millisecond))
	}
	rst := s.readDB.Stats()
	return fmt.Sprintf("write={open=%d inUse=%d idle=%d waitCount=%d waitDur=%s} read={open=%d inUse=%d idle=%d waitCount=%d waitDur=%s}",
		wst.OpenConnections, wst.InUse, wst.Idle, wst.WaitCount, wst.WaitDuration.Round(time.Millisecond),
		rst.OpenConnections, rst.InUse, rst.Idle, rst.WaitCount, rst.WaitDuration.Round(time.Millisecond))
}

func (s *Store) migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT UNIQUE NOT NULL,
			display_name TEXT NOT NULL DEFAULT '',
			password_enc TEXT NOT NULL,
			is_admin INTEGER NOT NULL DEFAULT 1,
			is_disabled INTEGER NOT NULL DEFAULT 0,
			policy_json TEXT NOT NULL DEFAULT '',
			token_version INTEGER NOT NULL DEFAULT 1,
			last_login_at INTEGER NOT NULL DEFAULT 0,
			last_active_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS books (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			subtitle TEXT NOT NULL DEFAULT '',
			author TEXT NOT NULL DEFAULT '',
			narrator TEXT NOT NULL DEFAULT '',
			series TEXT NOT NULL DEFAULT '',
			series_seq TEXT NOT NULL DEFAULT '',
			year INTEGER NOT NULL DEFAULT 0,
			genre TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL DEFAULT '',
			language TEXT NOT NULL DEFAULT 'zh-CN',
			rel_dir TEXT UNIQUE NOT NULL,
			original_rel_dir TEXT NOT NULL DEFAULT '',
			episode_count INTEGER NOT NULL DEFAULT 0,
			total_duration INTEGER NOT NULL DEFAULT 0,
			total_size INTEGER NOT NULL DEFAULT 0,
			cover_art_id TEXT NOT NULL DEFAULT '',
			scrape_status TEXT NOT NULL DEFAULT 'matched',
			scrape_source TEXT NOT NULL DEFAULT '',
			scrape_confidence INTEGER NOT NULL DEFAULT 0,
			skip_intro_sec INTEGER NOT NULL DEFAULT 0,
			skip_outro_sec INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'active',
			trashed_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_books_status ON books(status);`,
		`CREATE INDEX IF NOT EXISTS idx_books_author ON books(author);`,
		`CREATE INDEX IF NOT EXISTS idx_books_narrator ON books(narrator);`,
		`CREATE INDEX IF NOT EXISTS idx_books_series ON books(series);`,
		`CREATE INDEX IF NOT EXISTS idx_books_scrape_status ON books(scrape_status);`,
		`CREATE TABLE IF NOT EXISTS episodes (
			id TEXT PRIMARY KEY,
			book_id TEXT NOT NULL,
			index_num INTEGER NOT NULL,
			title TEXT NOT NULL,
			file_name TEXT NOT NULL,
			rel_path TEXT NOT NULL,
			duration INTEGER NOT NULL DEFAULT 0,
			start_offset INTEGER NOT NULL DEFAULT 0,
			bit_rate INTEGER NOT NULL DEFAULT 0,
			sample_rate INTEGER NOT NULL DEFAULT 0,
			channels INTEGER NOT NULL DEFAULT 0,
			size INTEGER NOT NULL DEFAULT 0,
			suffix TEXT NOT NULL,
			content_type TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			FOREIGN KEY(book_id) REFERENCES books(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_episodes_book_idx ON episodes(book_id, index_num);`,
		`CREATE INDEX IF NOT EXISTS idx_episodes_rel_path ON episodes(rel_path);`,
		`CREATE TABLE IF NOT EXISTS playback_progress (
			username TEXT NOT NULL,
			book_id TEXT NOT NULL,
			current_episode_id TEXT NOT NULL DEFAULT '',
			episode_position_sec REAL NOT NULL DEFAULT 0,
			total_position_sec REAL NOT NULL DEFAULT 0,
			progress_ratio REAL NOT NULL DEFAULT 0,
			playback_speed REAL NOT NULL DEFAULT 1.0,
			is_finished INTEGER NOT NULL DEFAULT 0,
			last_played_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY(username, book_id),
			FOREIGN KEY(book_id) REFERENCES books(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_progress_user_played ON playback_progress(username, last_played_at DESC);`,
		`CREATE TABLE IF NOT EXISTS episode_played (
			username TEXT NOT NULL,
			book_id TEXT NOT NULL,
			episode_id TEXT NOT NULL,
			played_at INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY(username, book_id, episode_id),
			FOREIGN KEY(book_id) REFERENCES books(id) ON DELETE CASCADE,
			FOREIGN KEY(episode_id) REFERENCES episodes(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_episode_played_user_book ON episode_played(username, book_id);`,
		`CREATE TABLE IF NOT EXISTS bookmarks (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL,
			book_id TEXT NOT NULL,
			episode_id TEXT NOT NULL DEFAULT '',
			position_sec REAL NOT NULL DEFAULT 0,
			total_position_sec REAL NOT NULL DEFAULT 0,
			title TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			FOREIGN KEY(book_id) REFERENCES books(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_bookmarks_user_book ON bookmarks(username, book_id);`,
		`CREATE TABLE IF NOT EXISTS scrape_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			dir_name TEXT NOT NULL,
			status TEXT NOT NULL,
			source TEXT NOT NULL DEFAULT '',
			confidence INTEGER NOT NULL DEFAULT 0,
			title TEXT NOT NULL DEFAULT '',
			author TEXT NOT NULL DEFAULT '',
			narrator TEXT NOT NULL DEFAULT '',
			episode_count INTEGER NOT NULL DEFAULT 0,
			src_path TEXT NOT NULL DEFAULT '',
			dst_path TEXT NOT NULL DEFAULT '',
			message TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS processed_downloads (
			src_dir TEXT PRIMARY KEY,
			file_count INTEGER NOT NULL,
			total_size INTEGER NOT NULL,
			latest_mtime_ns INTEGER NOT NULL,
			transfer_mode TEXT NOT NULL,
			book_id TEXT NOT NULL DEFAULT '',
			dst_rel_dir TEXT NOT NULL DEFAULT '',
			processed_at INTEGER NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS download_reviews (
			src_dir TEXT PRIMARY KEY,
			dir_name TEXT NOT NULL DEFAULT '',
			download_root TEXT NOT NULL DEFAULT '',
			file_count INTEGER NOT NULL DEFAULT 0,
			total_size INTEGER NOT NULL DEFAULT 0,
			latest_mtime_ns INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'pending',
			reason TEXT NOT NULL DEFAULT '',
			guess_title TEXT NOT NULL DEFAULT '',
			guess_author TEXT NOT NULL DEFAULT '',
			guess_narrator TEXT NOT NULL DEFAULT '',
			is_single_file INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_download_reviews_status ON download_reviews(status);`,
		`CREATE TABLE IF NOT EXISTS podcasts (
			id TEXT PRIMARY KEY,
			feed_url TEXT UNIQUE NOT NULL,
			title TEXT NOT NULL,
			author TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL DEFAULT '',
			link TEXT NOT NULL DEFAULT '',
			language TEXT NOT NULL DEFAULT '',
			category TEXT NOT NULL DEFAULT '',
			explicit INTEGER NOT NULL DEFAULT 0,
			image_url TEXT NOT NULL DEFAULT '',
			cover_art_id TEXT NOT NULL DEFAULT '',
			rel_dir TEXT NOT NULL DEFAULT '',
			auto_download INTEGER NOT NULL DEFAULT 1,
			auto_download_limit INTEGER NOT NULL DEFAULT 0,
			retention_count INTEGER NOT NULL DEFAULT 0,
			skip_intro_sec INTEGER NOT NULL DEFAULT 0,
			skip_outro_sec INTEGER NOT NULL DEFAULT 0,
			etag TEXT NOT NULL DEFAULT '',
			last_modified TEXT NOT NULL DEFAULT '',
			last_fetched_at INTEGER NOT NULL DEFAULT 0,
			last_episode_at INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '',
			episode_count INTEGER NOT NULL DEFAULT 0,
			downloaded_count INTEGER NOT NULL DEFAULT 0,
			total_size INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_podcasts_last_episode ON podcasts(last_episode_at DESC);`,
		`CREATE TABLE IF NOT EXISTS podcast_episodes (
			id TEXT PRIMARY KEY,
			podcast_id TEXT NOT NULL,
			guid TEXT NOT NULL,
			title TEXT NOT NULL,
			subtitle TEXT NOT NULL DEFAULT '',
			summary TEXT NOT NULL DEFAULT '',
			description_html TEXT NOT NULL DEFAULT '',
			link TEXT NOT NULL DEFAULT '',
			audio_url TEXT NOT NULL DEFAULT '',
			image_url TEXT NOT NULL DEFAULT '',
			published_at INTEGER NOT NULL DEFAULT 0,
			duration INTEGER NOT NULL DEFAULT 0,
			season INTEGER NOT NULL DEFAULT 0,
			episode_num INTEGER NOT NULL DEFAULT 0,
			episode_type TEXT NOT NULL DEFAULT '',
			explicit INTEGER NOT NULL DEFAULT 0,
			enclosure_type TEXT NOT NULL DEFAULT '',
			enclosure_length INTEGER NOT NULL DEFAULT 0,
			download_status TEXT NOT NULL DEFAULT 'none',
			download_error TEXT NOT NULL DEFAULT '',
			downloaded_at INTEGER NOT NULL DEFAULT 0,
			file_name TEXT NOT NULL DEFAULT '',
			rel_path TEXT NOT NULL DEFAULT '',
			size INTEGER NOT NULL DEFAULT 0,
			bit_rate INTEGER NOT NULL DEFAULT 0,
			sample_rate INTEGER NOT NULL DEFAULT 0,
			channels INTEGER NOT NULL DEFAULT 0,
			suffix TEXT NOT NULL DEFAULT '',
			content_type TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			UNIQUE(podcast_id, guid),
			FOREIGN KEY(podcast_id) REFERENCES podcasts(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_episodes_pod_pub ON podcast_episodes(podcast_id, published_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_episodes_dl_status ON podcast_episodes(download_status);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_episodes_pub ON podcast_episodes(published_at DESC);`,
		`CREATE TABLE IF NOT EXISTS podcast_progress (
			username TEXT NOT NULL,
			podcast_id TEXT NOT NULL,
			episode_id TEXT NOT NULL,
			position_sec REAL NOT NULL DEFAULT 0,
			duration_sec REAL NOT NULL DEFAULT 0,
			progress_ratio REAL NOT NULL DEFAULT 0,
			playback_speed REAL NOT NULL DEFAULT 1.0,
			is_finished INTEGER NOT NULL DEFAULT 0,
			last_played_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY(username, episode_id),
			FOREIGN KEY(podcast_id) REFERENCES podcasts(id) ON DELETE CASCADE,
			FOREIGN KEY(episode_id) REFERENCES podcast_episodes(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_progress_user_played ON podcast_progress(username, last_played_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_progress_user_pod ON podcast_progress(username, podcast_id);`,
		`CREATE TABLE IF NOT EXISTS podcast_episode_ai (
			episode_id TEXT PRIMARY KEY,
			podcast_id TEXT NOT NULL,
			transcript_status TEXT NOT NULL DEFAULT 'none',
			transcript_stage TEXT NOT NULL DEFAULT '',
			transcript_error TEXT NOT NULL DEFAULT '',
			transcript_provider TEXT NOT NULL DEFAULT '',
			transcript_model TEXT NOT NULL DEFAULT '',
			transcript_language TEXT NOT NULL DEFAULT '',
			transcript_duration_sec REAL NOT NULL DEFAULT 0,
			has_diarization INTEGER NOT NULL DEFAULT 0,
			speaker_count INTEGER NOT NULL DEFAULT 0,
			speaker_names_json TEXT NOT NULL DEFAULT '{}',
			segments_json TEXT NOT NULL DEFAULT '[]',
			transcript_text TEXT NOT NULL DEFAULT '',
			transcribed_at INTEGER NOT NULL DEFAULT 0,
			summary_status TEXT NOT NULL DEFAULT 'none',
			summary_error TEXT NOT NULL DEFAULT '',
			summary_model TEXT NOT NULL DEFAULT '',
			overview TEXT NOT NULL DEFAULT '',
			key_points_json TEXT NOT NULL DEFAULT '[]',
			chapters_json TEXT NOT NULL DEFAULT '[]',
			summarized_at INTEGER NOT NULL DEFAULT 0,
			translation_status TEXT NOT NULL DEFAULT 'none',
			translation_error TEXT NOT NULL DEFAULT '',
			translation_model TEXT NOT NULL DEFAULT '',
			translation_target_lang TEXT NOT NULL DEFAULT '',
			translations_json TEXT NOT NULL DEFAULT '{}',
			translated_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			FOREIGN KEY(podcast_id) REFERENCES podcasts(id) ON DELETE CASCADE,
			FOREIGN KEY(episode_id) REFERENCES podcast_episodes(id) ON DELETE CASCADE
		);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_episode_ai_podcast ON podcast_episode_ai(podcast_id);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_episode_ai_status ON podcast_episode_ai(transcript_status, summary_status);`,
		// Composite & partial indexes for hot list/filter/aggregate/cascade paths
		`CREATE INDEX IF NOT EXISTS idx_books_status_created ON books(status, created_at DESC, title ASC);`,
		`CREATE INDEX IF NOT EXISTS idx_books_status_trashed ON books(status, trashed_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_books_status_author ON books(status, author);`,
		`CREATE INDEX IF NOT EXISTS idx_books_status_narrator ON books(status, narrator);`,
		`CREATE INDEX IF NOT EXISTS idx_books_status_series ON books(status, series);`,
		`CREATE INDEX IF NOT EXISTS idx_progress_book ON playback_progress(book_id);`,
		`CREATE INDEX IF NOT EXISTS idx_progress_user_updated ON playback_progress(username, updated_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_bookmarks_book ON bookmarks(book_id);`,
		`CREATE INDEX IF NOT EXISTS idx_processed_downloads_book ON processed_downloads(book_id);`,
		`CREATE INDEX IF NOT EXISTS idx_download_reviews_status_updated ON download_reviews(status, updated_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_episodes_active_dl ON podcast_episodes(podcast_id, download_status) WHERE download_status IN ('downloading', 'queued', 'failed');`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_episodes_pod_dl_pub ON podcast_episodes(podcast_id, download_status, published_at DESC, created_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_episodes_pub_created ON podcast_episodes(published_at DESC, created_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_episodes_dl_pub ON podcast_episodes(download_status, published_at DESC, created_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_progress_episode ON podcast_progress(episode_id);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_progress_user_updated ON podcast_progress(username, updated_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_podcast_progress_user_inprog ON podcast_progress(username, last_played_at DESC) WHERE is_finished = 0 AND position_sec > 0;`,
		`CREATE TABLE IF NOT EXISTS listening_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL,
			media_type TEXT NOT NULL,
			book_id TEXT NOT NULL DEFAULT '',
			podcast_id TEXT NOT NULL DEFAULT '',
			episode_id TEXT NOT NULL DEFAULT '',
			listened_sec INTEGER NOT NULL DEFAULT 0,
			completed INTEGER NOT NULL DEFAULT 0,
			source TEXT NOT NULL DEFAULT 'web',
			device_id TEXT NOT NULL DEFAULT '',
			started_at INTEGER NOT NULL,
			ended_at INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_listening_events_user_ended ON listening_events(username, ended_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_listening_events_user_media ON listening_events(username, media_type, ended_at DESC);`,
		`CREATE TABLE IF NOT EXISTS podcast_queues (
			username TEXT PRIMARY KEY,
			episode_ids_json TEXT NOT NULL DEFAULT '[]',
			updated_at INTEGER NOT NULL DEFAULT 0
		);`,
	}

	for _, stmt := range stmts {
		if _, err := s.writer.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migrate stmt failed: %w", err)
		}
	}
	if err := s.ensureUserColumns(ctx); err != nil {
		return err
	}
	if err := s.ensurePodcastEpisodeAIColumns(ctx); err != nil {
		return err
	}
	if err := s.ensureProgressSyncColumns(ctx); err != nil {
		return err
	}
	// Create partial index referencing finish_count after ensureProgressSyncColumns ensures the column exists.
	if _, err := s.writer.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_progress_user_inprog ON playback_progress(username, last_played_at DESC) WHERE is_finished = 0 AND (total_position_sec > 0 OR finish_count > 0)`); err != nil {
		return fmt.Errorf("create idx_progress_user_inprog failed: %w", err)
	}
	_, _ = s.writer.ExecContext(ctx, `PRAGMA optimize`)
	return nil
}

func (s *Store) ensureTableColumns(ctx context.Context, table string, addCols []struct {
	name string
	ddl  string
}) error {
	rows, err := s.writer.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return fmt.Errorf("inspect %s columns: %w", table, err)
	}
	existing := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if scanErr := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		existing[strings.ToLower(strings.TrimSpace(name))] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	for _, col := range addCols {
		if !existing[col.name] {
			if _, err := s.writer.ExecContext(ctx, col.ddl); err != nil {
				return fmt.Errorf("alter %s add %s: %w", table, col.name, err)
			}
		}
	}
	return nil
}

func (s *Store) ensureProgressSyncColumns(ctx context.Context) error {
	for _, table := range []string{"playback_progress", "podcast_progress"} {
		cols := []struct {
			name string
			ddl  string
		}{
			{"updated_at_ms", fmt.Sprintf(`ALTER TABLE %s ADD COLUMN updated_at_ms INTEGER NOT NULL DEFAULT 0`, table)},
			{"client_updated_at_ms", fmt.Sprintf(`ALTER TABLE %s ADD COLUMN client_updated_at_ms INTEGER NOT NULL DEFAULT 0`, table)},
			{"device_id", fmt.Sprintf(`ALTER TABLE %s ADD COLUMN device_id TEXT NOT NULL DEFAULT ''`, table)},
		}
		if err := s.ensureTableColumns(ctx, table, cols); err != nil {
			return err
		}
	}
	bookProgressCols := []struct {
		name string
		ddl  string
	}{
		{"finish_count", `ALTER TABLE playback_progress ADD COLUMN finish_count INTEGER NOT NULL DEFAULT 0`},
	}
	if err := s.ensureTableColumns(ctx, "playback_progress", bookProgressCols); err != nil {
		return err
	}
	if _, err := s.writer.ExecContext(ctx, `UPDATE playback_progress SET finish_count = 1 WHERE is_finished = 1 AND finish_count = 0`); err != nil {
		return fmt.Errorf("backfill playback_progress finish_count: %w", err)
	}
	return nil
}

func (s *Store) ensureUserColumns(ctx context.Context) error {
	cols := []struct {
		name string
		ddl  string
	}{
		{"display_name", `ALTER TABLE users ADD COLUMN display_name TEXT NOT NULL DEFAULT ''`},
		{"is_disabled", `ALTER TABLE users ADD COLUMN is_disabled INTEGER NOT NULL DEFAULT 0`},
		{"policy_json", `ALTER TABLE users ADD COLUMN policy_json TEXT NOT NULL DEFAULT ''`},
		{"token_version", `ALTER TABLE users ADD COLUMN token_version INTEGER NOT NULL DEFAULT 1`},
		{"last_login_at", `ALTER TABLE users ADD COLUMN last_login_at INTEGER NOT NULL DEFAULT 0`},
		{"last_active_at", `ALTER TABLE users ADD COLUMN last_active_at INTEGER NOT NULL DEFAULT 0`},
		{"updated_at", `ALTER TABLE users ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0`},
	}
	if err := s.ensureTableColumns(ctx, "users", cols); err != nil {
		return err
	}
	if _, err := s.writer.ExecContext(ctx, `UPDATE users SET updated_at = created_at WHERE updated_at = 0`); err != nil {
		return fmt.Errorf("backfill users updated_at: %w", err)
	}
	if _, err := s.writer.ExecContext(ctx, `UPDATE users SET token_version = 1 WHERE token_version <= 0`); err != nil {
		return fmt.Errorf("backfill users token_version: %w", err)
	}
	return nil
}

func (s *Store) ensurePodcastEpisodeAIColumns(ctx context.Context) error {
	addCols := []struct {
		name string
		ddl  string
	}{
		{"translation_status", `ALTER TABLE podcast_episode_ai ADD COLUMN translation_status TEXT NOT NULL DEFAULT 'none'`},
		{"translation_error", `ALTER TABLE podcast_episode_ai ADD COLUMN translation_error TEXT NOT NULL DEFAULT ''`},
		{"translation_model", `ALTER TABLE podcast_episode_ai ADD COLUMN translation_model TEXT NOT NULL DEFAULT ''`},
		{"translation_target_lang", `ALTER TABLE podcast_episode_ai ADD COLUMN translation_target_lang TEXT NOT NULL DEFAULT ''`},
		{"translations_json", `ALTER TABLE podcast_episode_ai ADD COLUMN translations_json TEXT NOT NULL DEFAULT '{}'`},
		{"translated_at", `ALTER TABLE podcast_episode_ai ADD COLUMN translated_at INTEGER NOT NULL DEFAULT 0`},
	}
	return s.ensureTableColumns(ctx, "podcast_episode_ai", addCols)
}

func (s *Store) ensureDefaults(ctx context.Context, cfg config.Config) error {
	now := time.Now().Unix()

	var userCount int
	if err := s.writer.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&userCount); err != nil {
		return err
	}
	if userCount == 0 {
		encPass, err := crypto.Encrypt(s.key, cfg.AdminPass)
		if err != nil {
			return err
		}
		policyJSON, err := json.Marshal(DefaultUserPolicy(true))
		if err != nil {
			return err
		}
		_, err = s.writer.ExecContext(ctx,
			`INSERT INTO users (id, username, display_name, password_enc, is_admin, is_disabled, policy_json, token_version, last_login_at, last_active_at, created_at, updated_at) VALUES (?, ?, ?, ?, 1, 0, ?, 1, 0, 0, ?, ?)`,
			StableID("user", cfg.AdminUser), cfg.AdminUser, cfg.AdminUser, encPass, string(policyJSON), now, now,
		)
		if err != nil {
			return err
		}
	}

	defaults := config.DefaultRuntimeSettings()
	defaultDirsJSON, err := json.Marshal(cfg.DefaultDownloadDirs())
	if err != nil {
		return err
	}
	defaultSourcesJSON, err := json.Marshal(defaults.ScraperSources)
	if err != nil {
		return err
	}
	defaultMap := map[string]string{
		"auto_scrape_enabled":              fmt.Sprintf("%v", defaults.AutoScrapeEnabled),
		"auto_scrape_interval_sec":         fmt.Sprintf("%d", defaults.AutoScrapeIntervalSec),
		"dir_settle_sec":                   fmt.Sprintf("%d", defaults.DirSettleSec),
		"trash_retention_days":             fmt.Sprintf("%d", defaults.TrashRetentionDays),
		"download_dirs":                    string(defaultDirsJSON),
		"transfer_mode":                    cfg.DefaultTransferMode(),
		"abs_compat_enabled":               fmt.Sprintf("%v", defaults.AbsCompatEnabled),
		"public_login_users_enabled":       fmt.Sprintf("%v", defaults.PublicLoginUsersEnabled),
		"pause_unmatched_scrape":           fmt.Sprintf("%v", defaults.PauseUnmatchedScrape),
		"scraper_sources":                  string(defaultSourcesJSON),
		"podcast_auto_refresh_enabled":     fmt.Sprintf("%v", defaults.PodcastAutoRefreshEnabled),
		"podcast_refresh_interval_min":     fmt.Sprintf("%d", defaults.PodcastRefreshIntervalMin),
		"podcast_auto_download":            fmt.Sprintf("%v", defaults.PodcastAutoDownload),
		"podcast_max_concurrent_downloads": fmt.Sprintf("%d", defaults.PodcastMaxConcurrentDownloads),
		"podcast_proxy_url":                defaults.PodcastProxyURL,
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for k, v := range defaultMap {
		if _, err := stmt.ExecContext(ctx, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// StableID generates a deterministic short hex ID with a semantic prefix.
func StableID(prefix, key string) string {
	h := sha1.Sum([]byte(prefix + ":" + strings.TrimSpace(key)))
	return prefix + "-" + hex.EncodeToString(h[:8])
}

