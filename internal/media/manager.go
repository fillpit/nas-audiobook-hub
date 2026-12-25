package media

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"nas-audiobook-hub/internal/config"
)

const (
	defaultMaxCacheMB   = 512
	evictDebounceWindow = 30 * time.Second
	orphanTmpMaxAge     = 10 * time.Minute
)

type inflightJob struct {
	done chan struct{}
	path string
	err  error
}

// Manager coordinates disk-cached audio transcoding and cover image thumbnail generation.
type Manager struct {
	cfg           config.Config
	maxCacheBytes int64
	transcodeSem  chan struct{}
	transcoder    TranscodeFunc
	syncEvict     bool

	mu       sync.Mutex
	inflight map[string]*inflightJob

	evictMu   sync.Mutex
	lastEvict time.Time
}

// Option customizes Manager construction (primarily for deterministic testing).
type Option func(*Manager)

// WithTranscoder overrides the ffmpeg transcoding implementation.
func WithTranscoder(fn TranscodeFunc) Option {
	return func(m *Manager) {
		m.transcoder = fn
	}
}

// WithMaxCacheBytes overrides the transcode cache eviction threshold in bytes.
func WithMaxCacheBytes(maxBytes int64) Option {
	return func(m *Manager) {
		if maxBytes > 0 {
			m.maxCacheBytes = maxBytes
		}
	}
}

// WithSyncEviction runs cache eviction synchronously instead of spawning a goroutine.
func WithSyncEviction() Option {
	return func(m *Manager) {
		m.syncEvict = true
	}
}

// NewManager creates a media Manager configured for the given Config and cleans stale temp files.
func NewManager(cfg config.Config, opts ...Option) *Manager {
	maxMB := cfg.TranscodeCacheMaxMB
	if maxMB <= 0 {
		maxMB = defaultMaxCacheMB
	}
	workers := runtime.NumCPU() / 2
	if workers < 2 {
		workers = 2
	}
	if workers > 4 {
		workers = 4
	}
	m := &Manager{
		cfg:           cfg,
		maxCacheBytes: int64(maxMB) * 1024 * 1024,
		transcodeSem:  make(chan struct{}, workers),
		transcoder:    defaultFFmpegTranscoder,
		inflight:      make(map[string]*inflightJob),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	m.cleanStaleTempFiles()
	return m
}

func (m *Manager) runSingleflight(key string, fn func() (string, error)) (string, error) {
	m.mu.Lock()
	if job, ok := m.inflight[key]; ok {
		m.mu.Unlock()
		<-job.done
		return job.path, job.err
	}
	job := &inflightJob{done: make(chan struct{})}
	m.inflight[key] = job
	m.mu.Unlock()

	path, err := fn()
	job.path = path
	job.err = err

	m.mu.Lock()
	delete(m.inflight, key)
	close(job.done)
	m.mu.Unlock()

	return path, err
}

func (m *Manager) joinOrStartJob(key string, fn func() (string, error)) *inflightJob {
	m.mu.Lock()
	if job, ok := m.inflight[key]; ok {
		m.mu.Unlock()
		return job
	}
	job := &inflightJob{done: make(chan struct{})}
	m.inflight[key] = job
	m.mu.Unlock()

	go func() {
		path, err := fn()
		job.path = path
		job.err = err

		m.mu.Lock()
		delete(m.inflight, key)
		close(job.done)
		m.mu.Unlock()
	}()

	return job
}

func (m *Manager) cleanStaleTempFiles() {
	cutoff := time.Now().Add(-orphanTmpMaxAge)
	for _, dir := range []string{m.cfg.TranscodeCacheDir(), m.cfg.CoverThumbsDir()} {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.Contains(entry.Name(), ".tmp.") {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			if info.ModTime().Before(cutoff) {
				_ = os.Remove(filepath.Join(dir, entry.Name()))
			}
		}
	}
}

func (m *Manager) triggerEvictionAsync() {
	if m.maxCacheBytes <= 0 {
		return
	}
	m.evictMu.Lock()
	if !m.lastEvict.IsZero() && time.Since(m.lastEvict) < evictDebounceWindow {
		m.evictMu.Unlock()
		return
	}
	m.lastEvict = time.Now()
	m.evictMu.Unlock()

	if m.syncEvict {
		m.evictTranscodeCache()
		return
	}
	go m.evictTranscodeCache()
}

func (m *Manager) evictTranscodeCache() {
	if m.maxCacheBytes <= 0 {
		return
	}
	dir := m.cfg.TranscodeCacheDir()
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	type cachedFile struct {
		path    string
		size    int64
		modTime time.Time
	}
	var files []cachedFile
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || strings.Contains(entry.Name(), ".tmp.") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		sz := info.Size()
		total += sz
		files = append(files, cachedFile{
			path:    filepath.Join(dir, entry.Name()),
			size:    sz,
			modTime: info.ModTime(),
		})
	}
	if total <= m.maxCacheBytes {
		return
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})

	targetBytes := (m.maxCacheBytes * 80) / 100
	for _, f := range files {
		if total <= targetBytes {
			break
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
		}
	}
}

// TranscodeCacheStats describes disk usage for the audio transcode cache directory.
type TranscodeCacheStats struct {
	FileCount  int    `json:"fileCount"`
	TotalBytes int64  `json:"totalBytes"`
	MaxBytes   int64  `json:"maxBytes"`
	CacheDir   string `json:"cacheDir"`
}

// GetTranscodeCacheStats scans completed transcode cache files and returns usage statistics.
func (m *Manager) GetTranscodeCacheStats() TranscodeCacheStats {
	dir := m.cfg.TranscodeCacheDir()
	stats := TranscodeCacheStats{
		MaxBytes: m.maxCacheBytes,
		CacheDir: dir,
	}
	if dir == "" {
		return stats
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return stats
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.Contains(entry.Name(), ".tmp.") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		stats.FileCount++
		stats.TotalBytes += info.Size()
	}
	return stats
}

// ClearTranscodeCache removes all completed transcode cache files and returns the removed count and freed bytes.
func (m *Manager) ClearTranscodeCache() (removed int, freedBytes int64, err error) {
	dir := m.cfg.TranscodeCacheDir()
	if dir == "" {
		return 0, 0, nil
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			return 0, 0, nil
		}
		return 0, 0, readErr
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.Contains(entry.Name(), ".tmp.") {
			continue
		}
		info, infoErr := entry.Info()
		sz := int64(0)
		if infoErr == nil {
			sz = info.Size()
		}
		fullPath := filepath.Join(dir, entry.Name())
		if rmErr := os.Remove(fullPath); rmErr == nil {
			removed++
			freedBytes += sz
		}
	}
	return removed, freedBytes, nil
}

func touchCacheFile(path string, modTime time.Time) {
	if time.Since(modTime) > time.Minute {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	}
}

func randomHexSuffix() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405")))
	}
	return hex.EncodeToString(b[:])
}
