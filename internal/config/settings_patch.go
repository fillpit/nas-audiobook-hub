package config

import "strings"

// AISettingsView is the secret-masked representation of AISettings returned to clients.
type AISettingsView struct {
	Enabled         bool   `json:"enabled"`
	UseProxy        bool   `json:"useProxy"`
	PodcastProxyURL string `json:"podcastProxyUrl"`
	ASRProvider     string `json:"asrProvider"`
	ASRBaseURL      string `json:"asrBaseUrl"`
	HasASRAPIKey    bool   `json:"hasAsrApiKey"`
	ASRAPIKeyMask   string `json:"asrApiKeyMask"`
	ASRModel        string `json:"asrModel"`
	ASRLanguage     string `json:"asrLanguage"`
	ASRDiarize      bool   `json:"asrDiarize"`
	LLMBaseURL      string `json:"llmBaseUrl"`
	HasLLMAPIKey    bool   `json:"hasLlmApiKey"`
	LLMAPIKeyMask   string `json:"llmApiKeyMask"`
	LLMModel        string `json:"llmModel"`
	SummaryLanguage string `json:"summaryLanguage"`
}

// AISettingsPatch describes a partial update to AISettings shared by persistence and connection tests.
type AISettingsPatch struct {
	Enabled         *bool   `json:"enabled"`
	UseProxy        *bool   `json:"useProxy"`
	ASRProvider     *string `json:"asrProvider"`
	ASRBaseURL      *string `json:"asrBaseUrl"`
	ASRAPIKey       *string `json:"asrApiKey"`
	ClearASRAPIKey  bool    `json:"clearAsrApiKey"`
	ASRModel        *string `json:"asrModel"`
	ASRLanguage     *string `json:"asrLanguage"`
	ASRDiarize      *bool   `json:"asrDiarize"`
	LLMBaseURL      *string `json:"llmBaseUrl"`
	LLMAPIKey       *string `json:"llmApiKey"`
	ClearLLMAPIKey  bool    `json:"clearLlmApiKey"`
	LLMModel        *string `json:"llmModel"`
	SummaryLanguage *string `json:"summaryLanguage"`
}

// Normalize trims strings, normalizes provider identifiers, and fills provider-specific defaults.
func (s AISettings) Normalize() AISettings {
	out := s
	out.ASRProvider = NormalizeASRProvider(out.ASRProvider)
	out.ASRBaseURL = strings.TrimRight(strings.TrimSpace(out.ASRBaseURL), "/")
	out.ASRAPIKey = strings.TrimSpace(out.ASRAPIKey)
	out.ASRModel = strings.TrimSpace(out.ASRModel)
	if out.ASRModel == "" {
		if out.ASRProvider == ASRProviderOpenAI {
			out.ASRModel = DefaultOpenAIASRModel
		} else {
			out.ASRModel = DefaultDeepgramModel
		}
	}
	out.ASRLanguage = strings.TrimSpace(out.ASRLanguage)
	if out.ASRLanguage == "" {
		out.ASRLanguage = "auto"
	}
	out.LLMBaseURL = strings.TrimRight(strings.TrimSpace(out.LLMBaseURL), "/")
	if out.LLMBaseURL == "" {
		out.LLMBaseURL = DefaultOpenAIBaseURL
	}
	out.LLMAPIKey = strings.TrimSpace(out.LLMAPIKey)
	out.LLMModel = strings.TrimSpace(out.LLMModel)
	if out.LLMModel == "" {
		out.LLMModel = DefaultLLMModel
	}
	out.SummaryLanguage = strings.TrimSpace(out.SummaryLanguage)
	if out.SummaryLanguage == "" {
		out.SummaryLanguage = "zh-CN"
	}
	return out
}

// MaskedView returns a client-safe view of AISettings with API keys masked.
func (s AISettings) MaskedView(proxyURL string) AISettingsView {
	norm := s.Normalize()
	return AISettingsView{
		Enabled:         norm.Enabled,
		UseProxy:        norm.UseProxy,
		PodcastProxyURL: strings.TrimSpace(proxyURL),
		ASRProvider:     norm.ASRProvider,
		ASRBaseURL:      norm.ASRBaseURL,
		HasASRAPIKey:    norm.ASRAPIKey != "",
		ASRAPIKeyMask:   MaskSecret(norm.ASRAPIKey),
		ASRModel:        norm.ASRModel,
		ASRLanguage:     norm.ASRLanguage,
		ASRDiarize:      norm.ASRDiarize,
		LLMBaseURL:      norm.LLMBaseURL,
		HasLLMAPIKey:    norm.LLMAPIKey != "",
		LLMAPIKeyMask:   MaskSecret(norm.LLMAPIKey),
		LLMModel:        norm.LLMModel,
		SummaryLanguage: norm.SummaryLanguage,
	}
}

// ApplyAISettingsPatch merges a partial patch onto cur, validates HTTP base URLs, and normalizes defaults.
func ApplyAISettingsPatch(cur AISettings, patch AISettingsPatch) (AISettings, error) {
	next := cur
	if patch.Enabled != nil {
		next.Enabled = *patch.Enabled
	}
	if patch.UseProxy != nil {
		next.UseProxy = *patch.UseProxy
	}
	if patch.ASRProvider != nil {
		next.ASRProvider = NormalizeASRProvider(*patch.ASRProvider)
	}
	if patch.ASRBaseURL != nil {
		v, err := ValidateHTTPBaseURL(*patch.ASRBaseURL)
		if err != nil {
			return AISettings{}, errWithPrefix("ASR ", err)
		}
		next.ASRBaseURL = v
	}
	if patch.ClearASRAPIKey {
		next.ASRAPIKey = ""
	} else if patch.ASRAPIKey != nil && strings.TrimSpace(*patch.ASRAPIKey) != "" {
		next.ASRAPIKey = strings.TrimSpace(*patch.ASRAPIKey)
	}
	if patch.ASRModel != nil {
		next.ASRModel = strings.TrimSpace(*patch.ASRModel)
	}
	if patch.ASRLanguage != nil {
		next.ASRLanguage = strings.TrimSpace(*patch.ASRLanguage)
	}
	if patch.ASRDiarize != nil {
		next.ASRDiarize = *patch.ASRDiarize
	}
	if patch.LLMBaseURL != nil {
		v, err := ValidateHTTPBaseURL(*patch.LLMBaseURL)
		if err != nil {
			return AISettings{}, errWithPrefix("LLM ", err)
		}
		next.LLMBaseURL = v
	}
	if patch.ClearLLMAPIKey {
		next.LLMAPIKey = ""
	} else if patch.LLMAPIKey != nil && strings.TrimSpace(*patch.LLMAPIKey) != "" {
		next.LLMAPIKey = strings.TrimSpace(*patch.LLMAPIKey)
	}
	if patch.LLMModel != nil {
		next.LLMModel = strings.TrimSpace(*patch.LLMModel)
	}
	if patch.SummaryLanguage != nil {
		next.SummaryLanguage = strings.TrimSpace(*patch.SummaryLanguage)
	}
	return next.Normalize(), nil
}

type prefixedError struct {
	prefix string
	err    error
}

func errWithPrefix(prefix string, err error) error {
	return &prefixedError{prefix: prefix, err: err}
}

func (e *prefixedError) Error() string { return e.prefix + e.err.Error() }
func (e *prefixedError) Unwrap() error { return e.err }

// RuntimeSettingsPatch describes a full or partial update to RuntimeSettings.
type RuntimeSettingsPatch struct {
	AutoScrapeEnabled             *bool     `json:"autoScrapeEnabled"`
	AutoScrapeIntervalSec         *int      `json:"autoScrapeIntervalSec"`
	DirSettleSec                  *int      `json:"dirSettleSec"`
	TrashRetentionDays            *int      `json:"trashRetentionDays"`
	DownloadDirs                  *[]string `json:"downloadDirs"`
	TransferMode                  *string   `json:"transferMode"`
	AbsCompatEnabled              *bool     `json:"absCompatEnabled"`
	PublicLoginUsersEnabled       *bool     `json:"publicLoginUsersEnabled"`
	PauseUnmatchedScrape          *bool     `json:"pauseUnmatchedScrape"`
	ScraperSources                *[]string `json:"scraperSources"`
	PodcastAutoRefreshEnabled     *bool     `json:"podcastAutoRefreshEnabled"`
	PodcastRefreshIntervalMin     *int      `json:"podcastRefreshIntervalMin"`
	PodcastAutoDownload           *bool     `json:"podcastAutoDownload"`
	PodcastMaxConcurrentDownloads *int      `json:"podcastMaxConcurrentDownloads"`
	PodcastProxyURL               *string   `json:"podcastProxyUrl"`
}

func cloneStringSlice(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// Normalize clamps numeric bounds, normalizes enums and scraper sources, and clones slices.
func (s RuntimeSettings) Normalize() RuntimeSettings {
	out := s
	if out.AutoScrapeIntervalSec < 5 {
		out.AutoScrapeIntervalSec = 5
	}
	if out.DirSettleSec < 0 {
		out.DirSettleSec = 0
	}
	if out.TrashRetentionDays < 0 {
		out.TrashRetentionDays = 0
	}
	if out.PodcastRefreshIntervalMin < 10 {
		out.PodcastRefreshIntervalMin = 10
	}
	if out.PodcastMaxConcurrentDownloads < 1 {
		out.PodcastMaxConcurrentDownloads = 1
	} else if out.PodcastMaxConcurrentDownloads > 5 {
		out.PodcastMaxConcurrentDownloads = 5
	}
	if mode, ok := NormalizeTransferMode(out.TransferMode); ok {
		out.TransferMode = mode
	} else {
		out.TransferMode = TransferModeMove
	}
	out.DownloadDirs = cloneStringSlice(out.DownloadDirs)
	if out.ScraperSources != nil {
		out.ScraperSources = NormalizeScraperSources(out.ScraperSources)
	}
	out.PodcastProxyURL = strings.TrimSpace(out.PodcastProxyURL)
	return out
}

// ApplyRuntimeSettingsPatch merges a partial patch onto cur without mutating cur's slices.
func ApplyRuntimeSettingsPatch(cur RuntimeSettings, patch RuntimeSettingsPatch) (RuntimeSettings, error) {
	next := cur
	next.DownloadDirs = cloneStringSlice(cur.DownloadDirs)
	next.ScraperSources = cloneStringSlice(cur.ScraperSources)

	if patch.AutoScrapeEnabled != nil {
		next.AutoScrapeEnabled = *patch.AutoScrapeEnabled
	}
	if patch.AutoScrapeIntervalSec != nil {
		next.AutoScrapeIntervalSec = *patch.AutoScrapeIntervalSec
	}
	if patch.DirSettleSec != nil {
		next.DirSettleSec = *patch.DirSettleSec
	}
	if patch.TrashRetentionDays != nil {
		next.TrashRetentionDays = *patch.TrashRetentionDays
	}
	if patch.DownloadDirs != nil {
		if *patch.DownloadDirs == nil {
			next.DownloadDirs = []string{}
		} else {
			next.DownloadDirs = cloneStringSlice(*patch.DownloadDirs)
		}
	}
	if patch.TransferMode != nil {
		if mode, ok := NormalizeTransferMode(*patch.TransferMode); ok {
			next.TransferMode = mode
		}
	}
	if patch.AbsCompatEnabled != nil {
		next.AbsCompatEnabled = *patch.AbsCompatEnabled
	}
	if patch.PublicLoginUsersEnabled != nil {
		next.PublicLoginUsersEnabled = *patch.PublicLoginUsersEnabled
	}
	if patch.PauseUnmatchedScrape != nil {
		next.PauseUnmatchedScrape = *patch.PauseUnmatchedScrape
	}
	if patch.ScraperSources != nil {
		next.ScraperSources = NormalizeScraperSources(*patch.ScraperSources)
	}
	if patch.PodcastAutoRefreshEnabled != nil {
		next.PodcastAutoRefreshEnabled = *patch.PodcastAutoRefreshEnabled
	}
	if patch.PodcastRefreshIntervalMin != nil {
		next.PodcastRefreshIntervalMin = *patch.PodcastRefreshIntervalMin
	}
	if patch.PodcastAutoDownload != nil {
		next.PodcastAutoDownload = *patch.PodcastAutoDownload
	}
	if patch.PodcastMaxConcurrentDownloads != nil {
		next.PodcastMaxConcurrentDownloads = *patch.PodcastMaxConcurrentDownloads
	}
	if patch.PodcastProxyURL != nil {
		validated, err := ValidateProxyURL(*patch.PodcastProxyURL)
		if err != nil {
			return RuntimeSettings{}, err
		}
		next.PodcastProxyURL = validated
	}
	return next.Normalize(), nil
}
