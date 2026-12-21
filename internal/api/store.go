package api

import (
	"context"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
)

// Store is the narrow persistence seam required by internal/api.
type Store interface {
	ClearProcessedDownloads(ctx context.Context) (int64, error)
	CreateBookmark(ctx context.Context, bm db.Bookmark) (db.Bookmark, error)
	DeleteBookmark(ctx context.Context, username, bookmarkID string) error
	GetAISettings(ctx context.Context) (config.AISettings, error)
	GetBookByID(ctx context.Context, id string) (*db.Book, error)
	GetEpisodeByID(ctx context.Context, id string) (*db.Episode, error)
	GetPodcastByID(ctx context.Context, id string) (*db.Podcast, error)
	GetPodcastEpisodeAI(ctx context.Context, episodeID string) (*db.PodcastEpisodeAI, error)
	GetPodcastEpisodeByID(ctx context.Context, id, username string) (*db.PodcastEpisode, error)
	GetPodcastProgress(ctx context.Context, username, episodeID string) (*db.PodcastProgress, error)
	GetPodcastProgressStamp(ctx context.Context, username, podcastID string) (count int, maxUpdatedAtMs int64, maxUpdatedAt int64, err error)
	GetProgress(ctx context.Context, username, bookID string) (*db.PlaybackProgress, error)
	GetRuntimeSettings(ctx context.Context) (config.RuntimeSettings, error)
	GetStats(ctx context.Context, username string) (db.LibraryStats, error)
	ListBookmarks(ctx context.Context, username, bookID string) ([]db.Bookmark, error)
	ListBooks(ctx context.Context, f db.BookFilter) ([]db.Book, int, error)
	ListEpisodes(ctx context.Context, bookID string, q db.EpisodeQuery) ([]db.Episode, int, error)
	ListFacets(ctx context.Context, field string) ([]db.FacetItem, error)
	ListInProgressBooks(ctx context.Context, username string, limit int) ([]db.Book, error)
	ListInProgressPodcastEpisodes(ctx context.Context, username string, limit int) ([]db.PodcastEpisode, error)
	ListLatestPodcastEpisodes(ctx context.Context, username string, f db.PodcastLatestFilter) ([]db.PodcastEpisode, int, error)
	ListPlayedEpisodeIDs(ctx context.Context, username, bookID string) ([]string, error)
	ListPodcastEpisodes(ctx context.Context, podcastID, username string, q db.PodcastEpisodeQuery) ([]db.PodcastEpisode, int, error)
	ListPodcasts(ctx context.Context, f db.PodcastFilter) ([]db.Podcast, error)
	ListScrapeLogs(ctx context.Context, limit int) ([]db.ScrapeLog, error)
	ListTrashedBooks(ctx context.Context) ([]db.Book, error)
	ReorderEpisodes(ctx context.Context, bookID string, orderedIDs []string) error
	SaveAISettings(ctx context.Context, st config.AISettings) error
	SaveRuntimeSettings(ctx context.Context, st config.RuntimeSettings) error
	UpdateBookMetadata(ctx context.Context, b db.Book) error
	UpdateBookPlaybackPrefs(ctx context.Context, bookID string, skipIntroSec, skipOutroSec int) error
	UpdatePodcastEpisodeAISpeakerNames(ctx context.Context, episodeID string, names map[string]string) error
	UpdatePodcastSettings(ctx context.Context, id string, autoDownload bool, autoDownloadLimit, retentionCount, skipIntroSec, skipOutroSec int) error
}

var _ Store = (*db.Store)(nil)
