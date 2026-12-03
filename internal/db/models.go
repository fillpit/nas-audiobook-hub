package db

type User struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	PasswordEnc string `json:"-"`
	IsAdmin     bool   `json:"isAdmin"`
	CreatedAt   int64  `json:"createdAt"`
}

type Book struct {
	ID               string  `json:"id"`
	Title            string  `json:"title"`
	Subtitle         string  `json:"subtitle"`
	Author           string  `json:"author"`
	Narrator         string  `json:"narrator"`
	Series           string  `json:"series"`
	SeriesSeq        string  `json:"seriesSeq"`
	Year             int     `json:"year"`
	Genre            string  `json:"genre"`
	Description      string  `json:"description"`
	Language         string  `json:"language"`
	RelDir           string  `json:"relDir"`
	OriginalRelDir   string  `json:"originalRelDir"`
	EpisodeCount     int     `json:"episodeCount"`
	TotalDuration    int     `json:"totalDuration"`
	TotalSize        int64   `json:"totalSize"`
	CoverArtID       string  `json:"coverArtId"`
	ScrapeStatus     string  `json:"scrapeStatus"`
	ScrapeSource     string  `json:"scrapeSource"`
	ScrapeConfidence int     `json:"scrapeConfidence"`
	SkipIntroSec     int     `json:"skipIntroSec"`
	SkipOutroSec     int     `json:"skipOutroSec"`
	Status           string  `json:"status"`
	TrashedAt        int64   `json:"trashedAt"`
	CreatedAt        int64   `json:"createdAt"`
	UpdatedAt        int64   `json:"updatedAt"`
	Progress         *PlaybackProgress `json:"progress,omitempty"`
}

type Episode struct {
	ID          string `json:"id"`
	BookID      string `json:"bookId"`
	IndexNum    int    `json:"indexNum"`
	Title       string `json:"title"`
	FileName    string `json:"fileName"`
	RelPath     string `json:"relPath"`
	Duration    int    `json:"duration"`
	StartOffset int    `json:"startOffset"`
	BitRate     int    `json:"bitRate"`
	SampleRate  int    `json:"sampleRate"`
	Channels    int    `json:"channels"`
	Size        int64  `json:"size"`
	Suffix      string `json:"suffix"`
	ContentType string `json:"contentType"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

type PlaybackProgress struct {
	Username           string  `json:"username"`
	BookID             string  `json:"bookId"`
	CurrentEpisodeID   string  `json:"currentEpisodeId"`
	EpisodePositionSec float64 `json:"episodePositionSec"`
	TotalPositionSec   float64 `json:"totalPositionSec"`
	ProgressRatio      float64 `json:"progressRatio"`
	PlaybackSpeed      float64 `json:"playbackSpeed"`
	IsFinished         bool    `json:"isFinished"`
	LastPlayedAt       int64   `json:"lastPlayedAt"`
	UpdatedAt          int64   `json:"updatedAt"`
}

type Bookmark struct {
	ID               string  `json:"id"`
	Username         string  `json:"username"`
	BookID           string  `json:"bookId"`
	EpisodeID        string  `json:"episodeId"`
	PositionSec      float64 `json:"positionSec"`
	TotalPositionSec float64 `json:"totalPositionSec"`
	Title            string  `json:"title"`
	CreatedAt        int64   `json:"createdAt"`
}

type ScrapeLog struct {
	ID           int64  `json:"id"`
	DirName      string `json:"dirName"`
	Status       string `json:"status"`
	Source       string `json:"source"`
	Confidence   int    `json:"confidence"`
	Title        string `json:"title"`
	Author       string `json:"author"`
	Narrator     string `json:"narrator"`
	EpisodeCount int    `json:"episodeCount"`
	SrcPath      string `json:"srcPath"`
	DstPath      string `json:"dstPath"`
	Message      string `json:"message"`
	CreatedAt    int64  `json:"createdAt"`
}

type ProcessedDownload struct {
	SrcDir       string `json:"srcDir"`
	FileCount    int    `json:"fileCount"`
	TotalSize    int64  `json:"totalSize"`
	LatestMtimeNs int64 `json:"latestMtimeNs"`
	TransferMode string `json:"transferMode"`
	BookID       string `json:"bookId"`
	DstRelDir    string `json:"dstRelDir"`
	ProcessedAt  int64  `json:"processedAt"`
}

type DownloadReview struct {
	SrcDir        string `json:"srcDir"`
	DirName       string `json:"dirName"`
	DownloadRoot  string `json:"downloadRoot"`
	FileCount     int    `json:"fileCount"`
	TotalSize     int64  `json:"totalSize"`
	LatestMtimeNs int64  `json:"latestMtimeNs"`
	Status        string `json:"status"` // "pending" | "ignored"
	Reason        string `json:"reason"`
	GuessTitle    string `json:"guessTitle"`
	GuessAuthor   string `json:"guessAuthor"`
	GuessNarrator string `json:"guessNarrator"`
	IsSingleFile  bool   `json:"isSingleFile"`
	CreatedAt     int64  `json:"createdAt"`
	UpdatedAt     int64  `json:"updatedAt"`
}

type FacetItem struct {
	Name         string `json:"name"`
	BookCount    int    `json:"bookCount"`
	EpisodeCount int    `json:"episodeCount"`
	CoverBookID  string `json:"coverBookId"`
}

type LibraryStats struct {
	BookCount     int   `json:"bookCount"`
	EpisodeCount  int   `json:"episodeCount"`
	TotalDuration int   `json:"totalDuration"`
	TotalSize     int64 `json:"totalSize"`
	MatchedCount  int   `json:"matchedCount"`
	UnmatchedCount int  `json:"unmatchedCount"`
	TrashedCount  int   `json:"trashedCount"`
	InProgressCount int `json:"inProgressCount"`
}

type BookFilter struct {
	Query          string
	Author         string
	Narrator       string
	Series         string
	ScrapeStatus   string
	ProgressFilter string // "all" | "in_progress" | "unstarted" | "finished"
	Sort           string // "recent" | "title" | "duration" | "episodes"
	Offset         int
	Limit          int
	Username       string
}

type EpisodeQuery struct {
	Offset int
	Limit  int
	Order  string // "asc" | "desc"
}
