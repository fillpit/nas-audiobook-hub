package db

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"nas-audiobook-hub/internal/config"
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
		case "public_login_users_enabled":
			res.PublicLoginUsersEnabled = config.ParseBool(v, res.PublicLoginUsersEnabled)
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

// OnRuntimeSettingsChange registers a callback invoked after SaveRuntimeSettings commits.
// Callbacks run without holding internal locks and receive a cloned RuntimeSettings value.
func (s *Store) OnRuntimeSettingsChange(fn func(config.RuntimeSettings)) {
	if fn == nil {
		return
	}
	s.cacheMu.Lock()
	s.rtChangeHooks = append(s.rtChangeHooks, fn)
	s.cacheMu.Unlock()
}

func (s *Store) SaveRuntimeSettings(ctx context.Context, st config.RuntimeSettings) error {
	hadDownloadDirs := st.DownloadDirs != nil
	hadTransferMode := strings.TrimSpace(st.TransferMode) != ""
	hadScraperSources := st.ScraperSources != nil
	st = st.Normalize()

	pairs := map[string]string{
		"auto_scrape_enabled":              fmt.Sprintf("%v", st.AutoScrapeEnabled),
		"auto_scrape_interval_sec":         fmt.Sprintf("%d", st.AutoScrapeIntervalSec),
		"dir_settle_sec":                   fmt.Sprintf("%d", st.DirSettleSec),
		"trash_retention_days":             fmt.Sprintf("%d", st.TrashRetentionDays),
		"abs_compat_enabled":               fmt.Sprintf("%v", st.AbsCompatEnabled),
		"public_login_users_enabled":       fmt.Sprintf("%v", st.PublicLoginUsersEnabled),
		"pause_unmatched_scrape":           fmt.Sprintf("%v", st.PauseUnmatchedScrape),
		"podcast_auto_refresh_enabled":     fmt.Sprintf("%v", st.PodcastAutoRefreshEnabled),
		"podcast_refresh_interval_min":     fmt.Sprintf("%d", st.PodcastRefreshIntervalMin),
		"podcast_auto_download":            fmt.Sprintf("%v", st.PodcastAutoDownload),
		"podcast_max_concurrent_downloads": fmt.Sprintf("%d", st.PodcastMaxConcurrentDownloads),
		"podcast_proxy_url":                st.PodcastProxyURL,
	}
	if hadDownloadDirs {
		b, err := json.Marshal(st.DownloadDirs)
		if err != nil {
			return err
		}
		pairs["download_dirs"] = string(b)
	}
	if hadTransferMode {
		pairs["transfer_mode"] = st.TransferMode
	}
	if hadScraperSources {
		b, err := json.Marshal(st.ScraperSources)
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
	hooks := append([]func(config.RuntimeSettings){}, s.rtChangeHooks...)
	s.cacheMu.Unlock()
	if len(hooks) > 0 {
		if latest, lErr := s.GetRuntimeSettings(ctx); lErr == nil {
			for _, fn := range hooks {
				fn(cloneRuntimeSettings(latest))
			}
		}
	}
	return nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
