package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
)

func cloneRuntimeSettings(st config.RuntimeSettings) config.RuntimeSettings {
	out := st
	if st.DownloadDirs != nil {
		out.DownloadDirs = append([]string(nil), st.DownloadDirs...)
	}
	if st.ScraperSources != nil {
		out.ScraperSources = append([]string(nil), st.ScraperSources...)
	}
	return out
}

// Open initializes SQLite with WAL mode, runs migrations, opens a concurrent read-only pool,
// and ensures default admin & runtime settings exist.
func (s *Store) GetRuntimeSettings(ctx context.Context) (config.RuntimeSettings, error) {
	s.cacheMu.RLock()
	if s.rtSettings != nil {
		cached := cloneRuntimeSettings(*s.rtSettings)
		s.cacheMu.RUnlock()
		return cached, nil
	}
	s.cacheMu.RUnlock()

	res := config.DefaultRuntimeSettings()
	rows, err := s.reader().QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return res, err
	}
	defer rows.Close()

	foundDownloadDirs := false
	foundTransferMode := false
	foundScraperSources := false
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return res, err
		}
		switch k {
		case "auto_scrape_enabled":
			res.AutoScrapeEnabled = config.ParseBool(v, res.AutoScrapeEnabled)
		case "auto_scrape_interval_sec":
			if n := config.ParseInt(v, res.AutoScrapeIntervalSec); n >= 5 {
				res.AutoScrapeIntervalSec = n
			}
		case "dir_settle_sec":
			if n := config.ParseInt(v, res.DirSettleSec); n >= 0 {
				res.DirSettleSec = n
			}
		case "trash_retention_days":
			if n := config.ParseInt(v, res.TrashRetentionDays); n >= 0 {
				res.TrashRetentionDays = n
			}
		case "abs_compat_enabled":
			res.AbsCompatEnabled = config.ParseBool(v, res.AbsCompatEnabled)
		case "pause_unmatched_scrape":
			res.PauseUnmatchedScrape = config.ParseBool(v, res.PauseUnmatchedScrape)
		case "download_dirs":
			var dirs []string
			if uErr := json.Unmarshal([]byte(v), &dirs); uErr == nil {
				foundDownloadDirs = true
				if dirs == nil {
					dirs = []string{}
				}
				res.DownloadDirs = dirs
			}
		case "transfer_mode":
			if mode, ok := config.NormalizeTransferMode(v); ok {
				res.TransferMode = mode
				foundTransferMode = true
			}
		case "scraper_sources":
			var sources []string
			if uErr := json.Unmarshal([]byte(v), &sources); uErr == nil {
				foundScraperSources = true
				if sources == nil {
					sources = []string{}
				}
				res.ScraperSources = config.NormalizeScraperSources(sources)
			}
		case "podcast_auto_refresh_enabled":
			res.PodcastAutoRefreshEnabled = config.ParseBool(v, res.PodcastAutoRefreshEnabled)
		case "podcast_refresh_interval_min":
			if n := config.ParseInt(v, res.PodcastRefreshIntervalMin); n >= 10 {
				res.PodcastRefreshIntervalMin = n
			}
		case "podcast_auto_download":
			res.PodcastAutoDownload = config.ParseBool(v, res.PodcastAutoDownload)
		case "podcast_max_concurrent_downloads":
			if n := config.ParseInt(v, res.PodcastMaxConcurrentDownloads); n >= 1 && n <= 5 {
				res.PodcastMaxConcurrentDownloads = n
			}
		case "podcast_proxy_url":
			res.PodcastProxyURL = strings.TrimSpace(v)
		}
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	if !foundDownloadDirs {
		res.DownloadDirs = append([]string{}, s.defaultDownloadDirs...)
	}
	if !foundTransferMode {
		if mode, ok := config.NormalizeTransferMode(s.defaultTransferMode); ok {
			res.TransferMode = mode
		} else {
			res.TransferMode = config.TransferModeMove
		}
	}
	if !foundScraperSources {
		res.ScraperSources = config.DefaultScraperSources()
	}
	stored := cloneRuntimeSettings(res)
	s.cacheMu.Lock()
	s.rtSettings = &stored
	s.cacheMu.Unlock()
	return res, nil
}

func (s *Store) SaveRuntimeSettings(ctx context.Context, st config.RuntimeSettings) error {
	refreshMin := maxInt(10, st.PodcastRefreshIntervalMin)
	conc := st.PodcastMaxConcurrentDownloads
	if conc < 1 {
		conc = 1
	} else if conc > 5 {
		conc = 5
	}
	pairs := map[string]string{
		"auto_scrape_enabled":              fmt.Sprintf("%v", st.AutoScrapeEnabled),
		"auto_scrape_interval_sec":         fmt.Sprintf("%d", maxInt(5, st.AutoScrapeIntervalSec)),
		"dir_settle_sec":                   fmt.Sprintf("%d", maxInt(0, st.DirSettleSec)),
		"trash_retention_days":             fmt.Sprintf("%d", maxInt(0, st.TrashRetentionDays)),
		"abs_compat_enabled":               fmt.Sprintf("%v", st.AbsCompatEnabled),
		"pause_unmatched_scrape":           fmt.Sprintf("%v", st.PauseUnmatchedScrape),
		"podcast_auto_refresh_enabled":     fmt.Sprintf("%v", st.PodcastAutoRefreshEnabled),
		"podcast_refresh_interval_min":     fmt.Sprintf("%d", refreshMin),
		"podcast_auto_download":            fmt.Sprintf("%v", st.PodcastAutoDownload),
		"podcast_max_concurrent_downloads": fmt.Sprintf("%d", conc),
		"podcast_proxy_url":                strings.TrimSpace(st.PodcastProxyURL),
	}
	if st.DownloadDirs != nil {
		b, err := json.Marshal(st.DownloadDirs)
		if err != nil {
			return err
		}
		pairs["download_dirs"] = string(b)
	}
	if st.TransferMode != "" {
		if mode, ok := config.NormalizeTransferMode(st.TransferMode); ok {
			pairs["transfer_mode"] = mode
		}
	}
	if st.ScraperSources != nil {
		b, err := json.Marshal(config.NormalizeScraperSources(st.ScraperSources))
		if err != nil {
			return err
		}
		pairs["scraper_sources"] = string(b)
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for k, v := range pairs {
		if _, err := stmt.ExecContext(ctx, k, v); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.cacheMu.Lock()
	s.rtSettings = nil
	s.cacheMu.Unlock()
	return nil
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	s.cacheMu.RLock()
	if u, ok := s.userCache[username]; ok {
		s.cacheMu.RUnlock()
		uCopy := u
		return &uCopy, nil
	}
	s.cacheMu.RUnlock()

	var u User
	var isAdmin int
	err := s.reader().QueryRowContext(ctx,
		`SELECT id, username, password_enc, is_admin, created_at FROM users WHERE username = ?`, username,
	).Scan(&u.ID, &u.Username, &u.PasswordEnc, &isAdmin, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.IsAdmin = isAdmin == 1
	s.cacheMu.Lock()
	if s.userCache == nil {
		s.userCache = make(map[string]User)
	}
	s.userCache[username] = u
	s.cacheMu.Unlock()
	uCopy := u
	return &uCopy, nil
}

func (s *Store) DecryptUserPassword(u *User) (string, error) {
	return crypto.Decrypt(s.key, u.PasswordEnc)
}

func (s *Store) UpdateUserPassword(ctx context.Context, username, newPassword string) error {
	enc, err := crypto.Encrypt(s.key, newPassword)
	if err != nil {
		return err
	}
	if _, err := s.writer.ExecContext(ctx, `UPDATE users SET password_enc = ? WHERE username = ?`, enc, username); err != nil {
		return err
	}
	s.cacheMu.Lock()
	delete(s.userCache, username)
	s.cacheMu.Unlock()
	return nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
