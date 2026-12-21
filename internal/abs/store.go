package abs

import (
	"context"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
)

// Store is the narrow persistence seam required by internal/abs.
type Store interface {
	CreateBookmark(ctx context.Context, bm db.Bookmark) (db.Bookmark, error)
	DeleteBookmarkByTime(ctx context.Context, username, bookID string, totalSec float64) error
	GetBookByID(ctx context.Context, id string) (*db.Book, error)
	GetEpisodeByID(ctx context.Context, id string) (*db.Episode, error)
	GetPodcastByID(ctx context.Context, id string) (*db.Podcast, error)
	GetPodcastEpisodeByID(ctx context.Context, id, username string) (*db.PodcastEpisode, error)
	GetPodcastsByIDs(ctx context.Context, ids []string) (map[string]db.Podcast, error)
	GetProgress(ctx context.Context, username, bookID string) (*db.PlaybackProgress, error)
	GetRuntimeSettings(ctx context.Context) (config.RuntimeSettings, error)
	ListAllBookmarksByUser(ctx context.Context, username string) ([]db.Bookmark, error)
	ListBookProgressByUser(ctx context.Context, username string) ([]db.BookProgressItem, error)
	ListBooks(ctx context.Context, f db.BookFilter) ([]db.Book, int, error)
	ListEpisodes(ctx context.Context, bookID string, q db.EpisodeQuery) ([]db.Episode, int, error)
	ListFacets(ctx context.Context, field string) ([]db.FacetItem, error)
	ListInProgressBooks(ctx context.Context, username string, limit int) ([]db.Book, error)
	ListInProgressPodcastEpisodes(ctx context.Context, username string, limit int) ([]db.PodcastEpisode, error)
	ListLatestPodcastEpisodes(ctx context.Context, username string, f db.PodcastLatestFilter) ([]db.PodcastEpisode, int, error)
	ListPodcastEpisodes(ctx context.Context, podcastID, username string, q db.PodcastEpisodeQuery) ([]db.PodcastEpisode, int, error)
	ListPodcastProgressByUser(ctx context.Context, username string) ([]db.PodcastProgress, error)
	ListPodcasts(ctx context.Context, f db.PodcastFilter) ([]db.Podcast, error)
}

var _ Store = (*db.Store)(nil)
