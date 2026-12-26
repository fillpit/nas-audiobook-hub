package library

import (
	"context"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
)

// Store is the narrow persistence seam required by internal/library.
type Store interface {
	AddScrapeLog(ctx context.Context, entry db.ScrapeLog) error
	ClearPendingDownloadReviews(ctx context.Context) (int64, error)
	DeleteBookHard(ctx context.Context, bookID string) error
	DeleteDownloadReview(ctx context.Context, srcDir string) error
	GetBookByID(ctx context.Context, id string) (*db.Book, error)
	GetBookByRelDir(ctx context.Context, relDir string) (*db.Book, error)
	GetRuntimeSettings(ctx context.Context) (config.RuntimeSettings, error)
	IsDownloadProcessed(ctx context.Context, srcDir string, fileCount int, totalSize int64, latestMtimeNs int64) (bool, error)
	ListActiveBookRelDirs(ctx context.Context) (map[string]string, error)
	ListDownloadReviews(ctx context.Context, status string) ([]db.DownloadReview, error)
	ListEpisodes(ctx context.Context, bookID string, q db.EpisodeQuery) ([]db.Episode, int, error)
	ListExpiredTrashedBooks(ctx context.Context, cutoffUnix int64) ([]db.Book, error)
	ListTrashedBooks(ctx context.Context) ([]db.Book, error)
	RelocateBookPaths(ctx context.Context, bookID, newRelDir string, epRelPaths map[string]string) error
	RestoreBook(ctx context.Context, bookID, restoredRelDir string, epRelPaths map[string]string) error
	SaveTrashedBookSnapshot(ctx context.Context, book db.Book, episodes []db.Episode) error
	SetBookTrashed(ctx context.Context, bookID, trashRelDir, originalRelDir string) error
	UpdateBookMetadata(ctx context.Context, b db.Book) error
	UpdateBookPlaybackPrefs(ctx context.Context, bookID string, skipIntroSec, skipOutroSec int) error
	UpsertBookWithEpisodes(ctx context.Context, book db.Book, episodes []db.Episode) error
	UpsertDownloadReview(ctx context.Context, r db.DownloadReview) error
	UpsertProcessedDownload(ctx context.Context, pd db.ProcessedDownload) error
}

var _ Store = (*db.Store)(nil)
