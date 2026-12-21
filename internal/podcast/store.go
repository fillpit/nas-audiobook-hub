package podcast

import (
	"context"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
)

// Store is the narrow persistence seam required by internal/podcast.
type Store interface {
	ClearPodcastEpisodeLocalFile(ctx context.Context, epID string) error
	DeletePodcast(ctx context.Context, id string) error
	GetPodcastByFeedURL(ctx context.Context, feedURL string) (*db.Podcast, error)
	GetPodcastByID(ctx context.Context, id string) (*db.Podcast, error)
	GetPodcastEpisodeByID(ctx context.Context, id, username string) (*db.PodcastEpisode, error)
	GetRuntimeSettings(ctx context.Context) (config.RuntimeSettings, error)
	ListDownloadedEpisodesForRetention(ctx context.Context, podcastID string) ([]db.PodcastEpisode, error)
	ListPodcastEpisodesByStatus(ctx context.Context, statuses ...string) ([]db.PodcastEpisode, error)
	ListPodcasts(ctx context.Context, f db.PodcastFilter) ([]db.Podcast, error)
	ListUndownloadedEpisodeIDs(ctx context.Context, podcastID string, limit int) ([]string, error)
	MarkOlderPodcastEpisodesFinished(ctx context.Context, username, podcastID string, keepLatest int) (int64, error)
	MarkPodcastEpisodeDownloaded(ctx context.Context, epID, fileName, relPath string, size int64, duration, bitRate, sampleRate, channels int, suffix, contentType string, downloadedAt int64) error
	RecalcPodcastStats(ctx context.Context, podcastID string) error
	ResetStaleDownloadingEpisodes(ctx context.Context) (int64, error)
	UpdatePodcastEpisodeDownloadState(ctx context.Context, epID, status, errMsg string) error
	UpdatePodcastFetchState(ctx context.Context, id, etag, lastModified, lastError string, fetchedAt int64) error
	UpsertPodcast(ctx context.Context, p *db.Podcast) error
	UpsertPodcastEpisodes(ctx context.Context, podcastID string, eps []db.PodcastEpisode) ([]string, error)
}

var _ Store = (*db.Store)(nil)
