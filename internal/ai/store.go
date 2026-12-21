package ai

import (
	"context"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
)

// Store is the narrow persistence seam required by internal/ai.
type Store interface {
	DeletePodcastEpisodeAI(ctx context.Context, episodeID string) error
	GetAISettings(ctx context.Context) (config.AISettings, error)
	GetPodcastEpisodeAI(ctx context.Context, episodeID string) (*db.PodcastEpisodeAI, error)
	GetPodcastEpisodeByID(ctx context.Context, id, username string) (*db.PodcastEpisode, error)
	GetRuntimeSettings(ctx context.Context) (config.RuntimeSettings, error)
	ResetStalePodcastAIJobs(ctx context.Context) error
	SavePodcastEpisodeAISummaryResult(ctx context.Context, episodeID, podcastID, model, overview string, keyPoints []string, chapters []db.AIChapter,) error
	SavePodcastEpisodeAITranscriptResult(ctx context.Context, episodeID, podcastID, provider, model, lang string, durationSec float64, hasDiarization bool, speakerCount int, segments []db.TranscriptSegment, plainText string,) error
	SavePodcastEpisodeAITranslationResult(ctx context.Context, episodeID, podcastID, model, targetLang string, translations map[string]string,) error
	UpdatePodcastEpisodeAISummaryState(ctx context.Context, episodeID, podcastID, status, errMsg string) error
	UpdatePodcastEpisodeAITranslationState(ctx context.Context, episodeID, podcastID, status, targetLang, errMsg string) error
	UpsertPodcastEpisodeAITranscriptState(ctx context.Context, episodeID, podcastID, status, stage, errMsg string) error
}

// EpisodeAudioProvider acquires a readable local audio file for a podcast episode
// (archived local file, YouTube download via yt-dlp, or remote HTTP fetch).
type EpisodeAudioProvider interface {
	AcquireEpisodeAudio(ctx context.Context, ep *db.PodcastEpisode, dstDir string) (filePath string, contentType string, err error)
}

var _ Store = (*db.Store)(nil)
