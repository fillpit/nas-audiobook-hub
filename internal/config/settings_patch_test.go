package config

import (
	"reflect"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }
func intPtr(n int) *int       { return &n }
func boolPtr(b bool) *bool    { return &b }

func TestApplyAISettingsPatchAndMaskedView(t *testing.T) {
	cur := AISettings{
		Enabled:         true,
		UseProxy:        true,
		ASRProvider:     ASRProviderDeepgram,
		ASRBaseURL:      "https://asr.example.com",
		ASRAPIKey:       "dg-1234567890abcd",
		ASRModel:        "nova-3",
		ASRLanguage:     "zh",
		ASRDiarize:      true,
		LLMBaseURL:      "https://llm.example.com/v1",
		LLMAPIKey:       "sk-abcdef123456",
		LLMModel:        "custom-llm",
		SummaryLanguage: "zh-CN",
	}

	// Switch provider to openai and explicitly clear asrModel / llmBaseUrl -> falls back to provider defaults.
	next, err := ApplyAISettingsPatch(cur, AISettingsPatch{
		ASRProvider:    strPtr("openai_compat"),
		ASRModel:       strPtr("   "),
		ClearASRAPIKey: true,
		LLMBaseURL:     strPtr(""),
		LLMAPIKey:      strPtr("   "), // blank without ClearLLMAPIKey preserves old key
		LLMModel:       strPtr(""),
	})
	if err != nil {
		t.Fatalf("ApplyAISettingsPatch: %v", err)
	}
	if next.ASRProvider != ASRProviderOpenAI {
		t.Fatalf("expected openai provider, got %s", next.ASRProvider)
	}
	if next.ASRModel != DefaultOpenAIASRModel {
		t.Fatalf("expected fallback ASR model %s, got %s", DefaultOpenAIASRModel, next.ASRModel)
	}
	if next.ASRAPIKey != "" {
		t.Fatalf("expected ASR key cleared, got %q", next.ASRAPIKey)
	}
	if next.LLMBaseURL != DefaultOpenAIBaseURL {
		t.Fatalf("expected fallback LLM base URL %s, got %s", DefaultOpenAIBaseURL, next.LLMBaseURL)
	}
	if next.LLMAPIKey != "sk-abcdef123456" {
		t.Fatalf("expected LLM key preserved, got %q", next.LLMAPIKey)
	}
	if next.LLMModel != DefaultLLMModel {
		t.Fatalf("expected fallback LLM model %s, got %s", DefaultLLMModel, next.LLMModel)
	}

	// Invalid URLs fail with prefixed message
	if _, err := ApplyAISettingsPatch(cur, AISettingsPatch{ASRBaseURL: strPtr("ftp://bad")}); err == nil || !strings.HasPrefix(err.Error(), "ASR ") {
		t.Fatalf("expected prefixed ASR URL error, got %v", err)
	}
	if _, err := ApplyAISettingsPatch(cur, AISettingsPatch{LLMBaseURL: strPtr("http://")}); err == nil || !strings.HasPrefix(err.Error(), "LLM ") {
		t.Fatalf("expected prefixed LLM URL error, got %v", err)
	}

	// MaskedView masks keys and preserves flags
	view := next.MaskedView("  http://127.0.0.1:7890 ")
	if view.HasASRAPIKey || view.ASRAPIKeyMask != "" {
		t.Fatalf("expected empty ASR mask, got %+v", view)
	}
	if !view.HasLLMAPIKey || view.LLMAPIKeyMask != "sk-a…3456" {
		t.Fatalf("unexpected LLM mask: %+v", view)
	}
	if view.PodcastProxyURL != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected trimmed proxy URL: %q", view.PodcastProxyURL)
	}
}

func TestApplyRuntimeSettingsPatchAndCloneSafety(t *testing.T) {
	origDirs := []string{"/dl/a"}
	origSources := []string{"ximalaya", "douban"}
	cur := DefaultRuntimeSettings()
	cur.DownloadDirs = origDirs
	cur.ScraperSources = origSources
	cur.TransferMode = TransferModeCopy

	// Partial patch preserves omitted fields, clamps bounds, ignores invalid transferMode, keeps empty scraperSources.
	emptySources := []string{}
	next, err := ApplyRuntimeSettingsPatch(cur, RuntimeSettingsPatch{
		AutoScrapeIntervalSec:         intPtr(1),
		DirSettleSec:                  intPtr(-5),
		TrashRetentionDays:            intPtr(-2),
		PodcastRefreshIntervalMin:     intPtr(2),
		PodcastMaxConcurrentDownloads: intPtr(99),
		TransferMode:                  strPtr("bogus"),
		ScraperSources:                &emptySources,
		PublicLoginUsersEnabled:       boolPtr(false),
	})
	if err != nil {
		t.Fatalf("ApplyRuntimeSettingsPatch: %v", err)
	}
	if next.AutoScrapeIntervalSec != 5 || next.DirSettleSec != 0 || next.TrashRetentionDays != 0 ||
		next.PodcastRefreshIntervalMin != 10 || next.PodcastMaxConcurrentDownloads != 5 {
		t.Fatalf("unexpected clamped bounds: %+v", next)
	}
	if next.TransferMode != TransferModeCopy {
		t.Fatalf("expected invalid transferMode to keep cur copy, got %s", next.TransferMode)
	}
	if next.ScraperSources == nil || len(next.ScraperSources) != 0 {
		t.Fatalf("expected empty non-nil scraperSources preserved, got %#v", next.ScraperSources)
	}
	if next.PublicLoginUsersEnabled {
		t.Fatalf("expected PublicLoginUsersEnabled=false")
	}
	if !reflect.DeepEqual(next.DownloadDirs, []string{"/dl/a"}) {
		t.Fatalf("expected downloadDirs preserved, got %v", next.DownloadDirs)
	}

	// Mutating returned slice must not mutate cur's slice.
	next.DownloadDirs[0] = "/dl/mutated"
	if cur.DownloadDirs[0] != "/dl/a" {
		t.Fatalf("expected cur.DownloadDirs isolated from next, got %v", cur.DownloadDirs)
	}

	// Invalid proxy URL returns error.
	if _, err := ApplyRuntimeSettingsPatch(cur, RuntimeSettingsPatch{PodcastProxyURL: strPtr("ftp://bad:21")}); err == nil {
		t.Fatalf("expected error for invalid proxy scheme")
	}
}
