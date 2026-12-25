package logging

import (
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	defaultMaxSizeMB  = 10
	defaultMaxBackups = 3
	initialStackBuf   = 256 * 1024
	maxStackBuf       = 1024 * 1024
)

var (
	debugEnabled atomic.Bool

	sensitiveQueryKeys = map[string]struct{}{
		"p":             {},
		"t":             {},
		"s":             {},
		"token":         {},
		"password":      {},
		"oldpassword":   {},
		"newpassword":   {},
		"apikey":        {},
		"api_key":       {},
		"key":           {},
		"secret":        {},
		"authorization": {},
	}
)

// Options configures global logging output, rotation, and verbosity.
type Options struct {
	FilePath   string
	MaxSizeMB  int
	MaxBackups int
	Level      string
}

// Handle owns any open log file writer so callers can close it on shutdown.
type Handle struct {
	filePath string
	rotator  *RotatingFileWriter
}

// FilePath returns the active log file path, or an empty string if file logging is disabled.
func (h *Handle) FilePath() string {
	if h == nil {
		return ""
	}
	return h.filePath
}

// Close closes the underlying rotating file writer if one was opened.
func (h *Handle) Close() error {
	if h == nil || h.rotator == nil {
		return nil
	}
	return h.rotator.Close()
}

// RotatingFileWriter writes log data to a file and rotates backups when maxBytes is exceeded.
type RotatingFileWriter struct {
	mu         sync.Mutex
	path       string
	maxBytes   int64
	maxBackups int
	file       *os.File
	size       int64
}

// NewRotatingFileWriter opens path for appending and prepares size-based rotation.
func NewRotatingFileWriter(path string, maxBytes int64, maxBackups int) (*RotatingFileWriter, error) {
	if maxBytes <= 0 {
		maxBytes = int64(defaultMaxSizeMB) * 1024 * 1024
	}
	if maxBackups < 0 {
		maxBackups = defaultMaxBackups
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return nil, err
	}
	w := &RotatingFileWriter{
		path:       path,
		maxBytes:   maxBytes,
		maxBackups: maxBackups,
	}
	if err := w.openLocked(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *RotatingFileWriter) openLocked() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.file = f
	w.size = info.Size()
	return nil
}

// Write appends p to the active file, rotating existing files first when the threshold would be exceeded.
func (w *RotatingFileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		if err := w.openLocked(); err != nil {
			return 0, err
		}
	}
	if w.maxBytes > 0 && w.size > 0 && w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *RotatingFileWriter) rotateLocked() error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
		w.size = 0
	}
	if w.maxBackups == 0 {
		_ = os.Remove(w.path)
		return w.openLocked()
	}

	oldest := fmt.Sprintf("%s.%d", w.path, w.maxBackups)
	_ = os.Remove(oldest)

	for i := w.maxBackups - 1; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", w.path, i)
		dst := fmt.Sprintf("%s.%d", w.path, i+1)
		if _, err := os.Stat(src); err == nil {
			_ = os.Rename(src, dst)
		}
	}
	if _, err := os.Stat(w.path); err == nil {
		if err := os.Rename(w.path, w.path+".1"); err != nil {
			return err
		}
	}
	return w.openLocked()
}

// Close closes the active log file.
func (w *RotatingFileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	w.size = 0
	return err
}

// Setup configures Go's standard logger with microsecond timestamps, optional debug level,
// and dual output to stderr and a rotating file.
func Setup(opts Options) (*Handle, error) {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)

	level := strings.ToLower(strings.TrimSpace(opts.Level))
	debugEnabled.Store(level == "debug")

	maxSizeMB := opts.MaxSizeMB
	if maxSizeMB <= 0 {
		maxSizeMB = defaultMaxSizeMB
	}
	maxBackups := opts.MaxBackups
	if maxBackups < 0 {
		maxBackups = defaultMaxBackups
	}

	h := &Handle{}
	if strings.TrimSpace(opts.FilePath) != "" {
		cleanPath := filepath.Clean(opts.FilePath)
		rotator, err := NewRotatingFileWriter(cleanPath, int64(maxSizeMB)*1024*1024, maxBackups)
		if err != nil {
			log.SetOutput(os.Stderr)
			log.Printf("[LOG] 警告: 无法打开日志文件 %s (%v)，已降级为仅输出到 stderr", cleanPath, err)
			return h, nil
		}
		h.filePath = cleanPath
		h.rotator = rotator
		log.SetOutput(io.MultiWriter(os.Stderr, rotator))
		return h, nil
	}

	log.SetOutput(os.Stderr)
	return h, nil
}

// IsDebug reports whether debug logging is currently enabled.
func IsDebug() bool {
	return debugEnabled.Load()
}

// SanitizeQuery parses a raw URL query string and masks sensitive credential parameters.
func SanitizeQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return "<unparseable-query>"
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		_, sensitive := sensitiveQueryKeys[strings.ToLower(k)]
		escKey := url.QueryEscape(k)
		if sensitive {
			parts = append(parts, escKey+"=***")
			continue
		}
		for _, v := range values[k] {
			parts = append(parts, escKey+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(parts, "&")
}

// DumpGoroutines writes all active goroutine stack traces to the standard logger.
func DumpGoroutines(reason string) {
	buf := make([]byte, initialStackBuf)
	n := runtime.Stack(buf, true)
	if n == len(buf) {
		buf = make([]byte, maxStackBuf)
		n = runtime.Stack(buf, true)
	}
	log.Printf("=== GOROUTINE DUMP BEGIN (reason=%s bytes=%d) ===\n%s\n=== GOROUTINE DUMP END (reason=%s) ===",
		reason, n, string(buf[:n]), reason)
}
