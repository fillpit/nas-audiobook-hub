package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	TransferModeMove = "move"
	TransferModeCopy = "copy"

	ASRProviderDeepgram = "deepgram"
	ASRProviderOpenAI   = "openai"

	DefaultDeepgramBaseURL = "https://api.deepgram.com"
	DefaultOpenAIBaseURL   = "https://api.openai.com/v1"
	DefaultDeepgramModel   = "nova-3"
	DefaultOpenAIASRModel  = "gpt-4o-transcribe-diarize"
	DefaultLLMModel        = "gpt-4o-mini"
)

// NormalizeTransferMode validates and normalizes a download transfer mode string.
func NormalizeTransferMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TransferModeMove:
		return TransferModeMove, true
	case TransferModeCopy:
		return TransferModeCopy, true
	default:
		return "", false
	}
}

// Config holds static startup configuration loaded from environment variables.
type Config struct {
	Port                string
	DownloadDir         string
	DownloadDirs        []string
	TransferMode        string
	BookDir             string
	PodcastDir          string
	DataDir             string
	AdminUser           string
	AdminPass           string
	TranscodeCacheMaxMB int
	LogLevel            string
	LogFile             string
	LogMaxSizeMB        int
	LogMaxBackups       int
}

// DefaultScraperSources returns the ordered list of built-in online scraper source IDs.
func DefaultScraperSources() []string {
	return []string{
		"ximalaya",
		"dedao",
		"qingting",
		"fandeng",
		"maoer",
		"lanren",
		"douban",
		"applebooks",
	}
}

// NormalizeScraperSources filters unknown source IDs, deduplicates them, and preserves canonical order.
// A non-nil empty slice is preserved as []string{} (meaning all sources disabled).
func NormalizeScraperSources(ids []string) []string {
	if ids == nil {
		return DefaultScraperSources()
	}
	allowed := make(map[string]bool, len(ids))
	for _, id := range ids {
		clean := strings.ToLower(strings.TrimSpace(id))
		if clean != "" {
			allowed[clean] = true
		}
	}
	out := make([]string, 0, len(allowed))
	for _, std := range DefaultScraperSources() {
		if allowed[std] {
			out = append(out, std)
		}
	}
	return out
}

// RuntimeSettings holds dynamic settings persisted in SQLite.
type RuntimeSettings struct {
	AutoScrapeEnabled             bool     `json:"autoScrapeEnabled"`
	AutoScrapeIntervalSec         int      `json:"autoScrapeIntervalSec"`
	DirSettleSec                  int      `json:"dirSettleSec"`
	TrashRetentionDays            int      `json:"trashRetentionDays"`
	DownloadDirs                  []string `json:"downloadDirs"`
	TransferMode                  string   `json:"transferMode"`
	AbsCompatEnabled              bool     `json:"absCompatEnabled"`
	PublicLoginUsersEnabled       bool     `json:"publicLoginUsersEnabled"`
	PauseUnmatchedScrape          bool     `json:"pauseUnmatchedScrape"`
	ScraperSources                []string `json:"scraperSources"`
	PodcastAutoRefreshEnabled     bool     `json:"podcastAutoRefreshEnabled"`
	PodcastRefreshIntervalMin     int      `json:"podcastRefreshIntervalMin"`
	PodcastAutoDownload           bool     `json:"podcastAutoDownload"`
	PodcastMaxConcurrentDownloads int      `json:"podcastMaxConcurrentDownloads"`
	PodcastProxyURL               string   `json:"podcastProxyUrl"`
}

func DefaultRuntimeSettings() RuntimeSettings {
	return RuntimeSettings{
		AutoScrapeEnabled:             true,
		AutoScrapeIntervalSec:         30,
		DirSettleSec:                  15,
		TrashRetentionDays:            30,
		TransferMode:                  TransferModeMove,
		AbsCompatEnabled:              true,
		PublicLoginUsersEnabled:       true,
		PauseUnmatchedScrape:          true,
		ScraperSources:                DefaultScraperSources(),
		PodcastAutoRefreshEnabled:     true,
		PodcastRefreshIntervalMin:     60,
		PodcastAutoDownload:           true,
		PodcastMaxConcurrentDownloads: 2,
		PodcastProxyURL:               "",
	}
}

// AISettings holds cloud ASR and LLM configuration persisted in SQLite (with encrypted API keys).
type AISettings struct {
	Enabled         bool
	UseProxy        bool
	ASRProvider     string
	ASRBaseURL      string
	ASRAPIKey       string
	ASRModel        string
	ASRLanguage     string
	ASRDiarize      bool
	LLMBaseURL      string
	LLMAPIKey       string
	LLMModel        string
	SummaryLanguage string
}

// DefaultAISettings returns sensible defaults for on-demand podcast transcription and summarization.
func DefaultAISettings() AISettings {
	return AISettings{
		Enabled:         false,
		UseProxy:        true,
		ASRProvider:     ASRProviderDeepgram,
		ASRBaseURL:      "",
		ASRAPIKey:       "",
		ASRModel:        DefaultDeepgramModel,
		ASRLanguage:     "auto",
		ASRDiarize:      true,
		LLMBaseURL:      DefaultOpenAIBaseURL,
		LLMAPIKey:       "",
		LLMModel:        DefaultLLMModel,
		SummaryLanguage: "zh-CN",
	}
}

// HasCustomASRBaseURL reports whether ASRBaseURL points to a non-default endpoint.
func (s AISettings) HasCustomASRBaseURL() bool {
	b := strings.TrimRight(strings.TrimSpace(s.ASRBaseURL), "/")
	if b == "" {
		return false
	}
	if NormalizeASRProvider(s.ASRProvider) == ASRProviderOpenAI {
		return !strings.EqualFold(b, DefaultOpenAIBaseURL)
	}
	return !strings.EqualFold(b, DefaultDeepgramBaseURL)
}

// HasCustomLLMBaseURL reports whether LLMBaseURL points to a non-default endpoint.
func (s AISettings) HasCustomLLMBaseURL() bool {
	b := strings.TrimRight(strings.TrimSpace(s.LLMBaseURL), "/")
	return b != "" && !strings.EqualFold(b, DefaultOpenAIBaseURL)
}

// IsASRConfigured reports whether ASR has an API key or a custom base URL (e.g. keyless local service).
func (s AISettings) IsASRConfigured() bool {
	return strings.TrimSpace(s.ASRAPIKey) != "" || s.HasCustomASRBaseURL()
}

// IsLLMConfigured reports whether LLM has an API key or a custom base URL (e.g. keyless local service).
func (s AISettings) IsLLMConfigured() bool {
	return strings.TrimSpace(s.LLMAPIKey) != "" || s.HasCustomLLMBaseURL()
}

// NormalizeASRProvider normalizes an ASR provider identifier to deepgram or openai.
func NormalizeASRProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ASRProviderOpenAI, "openai_compat", "openai-compatible":
		return ASRProviderOpenAI
	default:
		return ASRProviderDeepgram
	}
}

// ValidateHTTPBaseURL validates an optional HTTP/HTTPS API base URL and trims trailing slashes.
func ValidateHTTPBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("API 地址格式无效: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("API 地址仅支持 http 或 https 协议")
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("API 地址缺少主机名")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// MaskSecret masks an API key for safe display in UI and API responses.
func MaskSecret(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= 8 {
		return "****"
	}
	return string(r[:4]) + "…" + string(r[len(r)-4:])
}

// ValidateProxyURL validates an optional proxy URL supporting http, https, socks5, and socks5h schemes.
func ValidateProxyURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("代理地址格式无效: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", fmt.Errorf("代理协议仅支持 http、https、socks5 或 socks5h")
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("代理地址缺少主机或端口")
	}
	return u.String(), nil
}

func Load() Config {
	transferMode, ok := NormalizeTransferMode(getEnv("TRANSFER_MODE", TransferModeMove))
	if !ok {
		transferMode = TransferModeMove
	}
	transcodeCacheMaxMB := ParseInt(getEnv("TRANSCODE_CACHE_MAX_MB", "512"), 512)
	if transcodeCacheMaxMB <= 0 {
		transcodeCacheMaxMB = 512
	}
	logMaxSizeMB := ParseInt(getEnv("LOG_MAX_SIZE_MB", "10"), 10)
	if logMaxSizeMB <= 0 {
		logMaxSizeMB = 10
	}
	logMaxBackups := ParseInt(getEnv("LOG_MAX_BACKUPS", "3"), 3)
	if logMaxBackups < 0 {
		logMaxBackups = 3
	}
	cfg := Config{
		Port:                getEnv("PORT", "4534"),
		DownloadDir:         getEnv("DOWNLOAD_DIR", "./data/downloads"),
		TransferMode:        transferMode,
		BookDir:             getEnv("BOOK_DIR", "./data/audiobooks"),
		PodcastDir:          getEnv("PODCAST_DIR", "./data/podcasts"),
		DataDir:             getEnv("DATA_DIR", "./data/db"),
		AdminUser:           getEnv("ADMIN_USER", "admin"),
		AdminPass:           getEnv("ADMIN_PASS", "admin123"),
		TranscodeCacheMaxMB: transcodeCacheMaxMB,
		LogLevel:            strings.ToLower(strings.TrimSpace(getEnv("LOG_LEVEL", "info"))),
		LogFile:             strings.TrimSpace(getEnv("LOG_FILE", "")),
		LogMaxSizeMB:        logMaxSizeMB,
		LogMaxBackups:       logMaxBackups,
	}
	if p, err := filepath.Abs(cfg.DownloadDir); err == nil {
		cfg.DownloadDir = filepath.Clean(p)
	}
	if p, err := filepath.Abs(cfg.BookDir); err == nil {
		cfg.BookDir = filepath.Clean(p)
	}
	if p, err := filepath.Abs(cfg.PodcastDir); err == nil {
		cfg.PodcastDir = filepath.Clean(p)
	}
	if p, err := filepath.Abs(cfg.DataDir); err == nil {
		cfg.DataDir = filepath.Clean(p)
	}

	rawDirs := getEnv("DOWNLOAD_DIRS", "")
	cfg.DownloadDirs = parseDirList(rawDirs)
	if len(cfg.DownloadDirs) == 0 && cfg.DownloadDir != "" {
		cfg.DownloadDirs = []string{cfg.DownloadDir}
	}
	if len(cfg.DownloadDirs) > 0 {
		cfg.DownloadDir = cfg.DownloadDirs[0]
	}
	return cfg
}

// DefaultTransferMode returns the validated startup default download transfer mode.
func (c Config) DefaultTransferMode() string {
	if mode, ok := NormalizeTransferMode(c.TransferMode); ok {
		return mode
	}
	return TransferModeMove
}

// DefaultDownloadDirs returns a clean copy of the startup download directories.
func (c Config) DefaultDownloadDirs() []string {
	if len(c.DownloadDirs) > 0 {
		out := make([]string, len(c.DownloadDirs))
		for i, d := range c.DownloadDirs {
			out[i] = filepath.Clean(d)
		}
		return out
	}
	if c.DownloadDir != "" {
		return []string{filepath.Clean(c.DownloadDir)}
	}
	return []string{}
}

// EffectivePodcastDir returns the configured podcast archive directory or falls back inside DataDir.
func (c Config) EffectivePodcastDir() string {
	if strings.TrimSpace(c.PodcastDir) != "" {
		return filepath.Clean(c.PodcastDir)
	}
	if strings.TrimSpace(c.DataDir) != "" {
		return filepath.Join(filepath.Clean(c.DataDir), "podcasts")
	}
	return filepath.Clean("./data/podcasts")
}

func (c Config) EnsureDirs() error {
	dirs := append([]string{}, c.DefaultDownloadDirs()...)
	dirs = append(dirs,
		c.BookDir,
		c.EffectivePodcastDir(),
		c.TrashDir(),
		c.DataDir,
		c.CoversDir(),
		c.CoverThumbsDir(),
		c.TranscodeCacheDir(),
		c.AITmpDir(),
		c.LogsDir(),
	)
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o777); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) TrashDir() string {
	return filepath.Join(c.BookDir, ".trash")
}

func (c Config) CoversDir() string {
	return filepath.Join(c.DataDir, "covers")
}

func (c Config) CoverThumbsDir() string {
	return filepath.Join(c.DataDir, "covers", "thumbs")
}

func (c Config) TranscodeCacheDir() string {
	return filepath.Join(c.DataDir, "cache", "transcode")
}

func (c Config) AITmpDir() string {
	return filepath.Join(c.DataDir, "cache", "ai-tmp")
}

func (c Config) LogsDir() string {
	return filepath.Join(c.DataDir, "logs")
}

// LogFilePath returns the resolved rotating log file path, or "" if disabled via LOG_FILE=off/none.
func (c Config) LogFilePath() string {
	trimmed := strings.TrimSpace(c.LogFile)
	switch strings.ToLower(trimmed) {
	case "off", "none":
		return ""
	case "":
		return filepath.Join(c.LogsDir(), "storyhub.log")
	default:
		return filepath.Clean(trimmed)
	}
}

func (c Config) DBPath() string {
	return filepath.Join(c.DataDir, "storyhub.db")
}

func (c Config) SecretKeyPath() string {
	return filepath.Join(c.DataDir, "secret.key")
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseDirList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == os.PathListSeparator || r == '\n' || r == '\r'
	})
	var out []string
	seen := make(map[string]bool)
	for _, part := range parts {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		p = filepath.Clean(p)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func ParseBool(s string, fallback bool) bool {
	if s == "" {
		return fallback
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return fallback
	}
	return b
}

func ParseInt(s string, fallback int) int {
	if s == "" {
		return fallback
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return fallback
	}
	return n
}
