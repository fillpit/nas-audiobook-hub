package db

type UserPolicy struct {
	AllowAudiobooks    bool `json:"allowAudiobooks"`
	AllowPodcasts      bool `json:"allowPodcasts"`
	AllowManagePodcast bool `json:"allowManagePodcast"`
	AllowAI            bool `json:"allowAI"`
	HideFromLogin      bool `json:"hideFromLogin"`
}

// DefaultUserPolicy returns the default permission policy for an admin or regular user.
func DefaultUserPolicy(isAdmin bool) UserPolicy {
	if isAdmin {
		return UserPolicy{
			AllowAudiobooks:    true,
			AllowPodcasts:      true,
			AllowManagePodcast: true,
			AllowAI:            true,
			HideFromLogin:      false,
		}
	}
	return UserPolicy{
		AllowAudiobooks:    true,
		AllowPodcasts:      true,
		AllowManagePodcast: false,
		AllowAI:            false,
		HideFromLogin:      false,
	}
}

type User struct {
	ID           string     `json:"id"`
	Username     string     `json:"username"`
	DisplayName  string     `json:"displayName"`
	PasswordEnc  string     `json:"-"`
	IsAdmin      bool       `json:"isAdmin"`
	IsDisabled   bool       `json:"isDisabled"`
	Policy       UserPolicy `json:"policy"`
	TokenVersion int        `json:"-"`
	LastLoginAt  int64      `json:"lastLoginAt"`
	LastActiveAt int64      `json:"lastActiveAt"`
	CreatedAt    int64      `json:"createdAt"`
	UpdatedAt    int64      `json:"updatedAt"`
}

// CanAccessAudiobooks reports whether the user may browse and listen to audiobooks.
func (u *User) CanAccessAudiobooks() bool {
	return u != nil && (u.IsAdmin || u.Policy.AllowAudiobooks)
}

// CanAccessPodcasts reports whether the user may browse and listen to podcasts.
func (u *User) CanAccessPodcasts() bool {
	return u != nil && (u.IsAdmin || u.Policy.AllowPodcasts)
}

// CanManagePodcasts reports whether the user may subscribe, refresh, download, or delete podcast files.
func (u *User) CanManagePodcasts() bool {
	return u != nil && (u.IsAdmin || (u.Policy.AllowPodcasts && u.Policy.AllowManagePodcast))
}

// CanUseAI reports whether the user may trigger podcast AI transcription, translation, summarization, or speaker edits.
func (u *User) CanUseAI() bool {
	return u != nil && (u.IsAdmin || (u.Policy.AllowPodcasts && u.Policy.AllowAI))
}

// PublicUser exposes minimal non-sensitive profile data for the optional Emby-style login picker.
type PublicUser struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	IsAdmin     bool   `json:"isAdmin"`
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
	Username            string  `json:"username"`
	BookID              string  `json:"bookId"`
	CurrentEpisodeID    string  `json:"currentEpisodeId"`
	CurrentEpisodeIndex int     `json:"currentEpisodeIndex,omitempty"`
	EpisodePositionSec  float64 `json:"episodePositionSec"`
	TotalPositionSec   float64 `json:"totalPositionSec"`
	ProgressRatio      float64 `json:"progressRatio"`
	PlaybackSpeed       float64 `json:"playbackSpeed"`
	IsFinished          bool    `json:"isFinished"`
	FinishCount         int     `json:"finishCount"`
	LastPlayedAt        int64   `json:"lastPlayedAt"`
	UpdatedAt          int64   `json:"updatedAt"`
	UpdatedAtMs        int64   `json:"updatedAtMs"`
	ClientUpdatedAtMs  int64   `json:"-"`
	DeviceID           string  `json:"deviceId,omitempty"`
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
	SkipCount      bool
}

type EpisodeQuery struct {
	Offset int
	Limit  int
	Order  string // "asc" | "desc"
}

type Podcast struct {
	ID                string `json:"id"`
	FeedURL           string `json:"feedUrl"`
	Title             string `json:"title"`
	Author            string `json:"author"`
	Description       string `json:"description"`
	Link              string `json:"link"`
	Language          string `json:"language"`
	Category          string `json:"category"`
	Explicit          bool   `json:"explicit"`
	ImageURL          string `json:"imageUrl"`
	CoverArtID        string `json:"coverArtId"`
	RelDir            string `json:"relDir"`
	AutoDownload      bool   `json:"autoDownload"`
	AutoDownloadLimit int    `json:"autoDownloadLimit"`
	RetentionCount    int    `json:"retentionCount"`
	SkipIntroSec      int    `json:"skipIntroSec"`
	SkipOutroSec      int    `json:"skipOutroSec"`
	ETag              string `json:"etag,omitempty"`
	LastModified      string `json:"lastModified,omitempty"`
	LastFetchedAt     int64  `json:"lastFetchedAt"`
	LastEpisodeAt     int64  `json:"lastEpisodeAt"`
	LastError         string `json:"lastError"`
	EpisodeCount      int    `json:"episodeCount"`
	DownloadedCount   int    `json:"downloadedCount"`
	DownloadingCount  int    `json:"downloadingCount"`
	QueuedCount       int    `json:"queuedCount"`
	FailedCount       int    `json:"failedCount"`
	TotalSize         int64  `json:"totalSize"`
	CreatedAt         int64  `json:"createdAt"`
	UpdatedAt         int64  `json:"updatedAt"`
}

type PodcastProgress struct {
	Username          string  `json:"username"`
	PodcastID         string  `json:"podcastId"`
	EpisodeID         string  `json:"episodeId"`
	PositionSec       float64 `json:"positionSec"`
	DurationSec       float64 `json:"durationSec"`
	ProgressRatio     float64 `json:"progressRatio"`
	PlaybackSpeed     float64 `json:"playbackSpeed"`
	IsFinished        bool    `json:"isFinished"`
	LastPlayedAt      int64   `json:"lastPlayedAt"`
	UpdatedAt         int64   `json:"updatedAt"`
	UpdatedAtMs       int64   `json:"updatedAtMs"`
	ClientUpdatedAtMs int64   `json:"-"`
	DeviceID          string  `json:"deviceId,omitempty"`
}

type PodcastEpisode struct {
	ID              string           `json:"id"`
	PodcastID       string           `json:"podcastId"`
	GUID            string           `json:"guid"`
	Title           string           `json:"title"`
	Subtitle        string           `json:"subtitle"`
	Summary         string           `json:"summary"`
	DescriptionHTML string           `json:"descriptionHtml"`
	Link            string           `json:"link"`
	AudioURL        string           `json:"audioUrl"`
	ImageURL        string           `json:"imageUrl"`
	PublishedAt     int64            `json:"publishedAt"`
	Duration        int              `json:"duration"`
	Season          int              `json:"season"`
	EpisodeNum      int              `json:"episodeNum"`
	EpisodeType     string           `json:"episodeType"`
	Explicit        bool             `json:"explicit"`
	EnclosureType   string           `json:"enclosureType"`
	EnclosureLength int64            `json:"enclosureLength"`
	DownloadStatus  string           `json:"downloadStatus"` // "none" | "queued" | "downloading" | "downloaded" | "failed"
	DownloadError   string           `json:"downloadError"`
	DownloadedAt    int64            `json:"downloadedAt"`
	FileName        string           `json:"fileName"`
	RelPath         string           `json:"relPath"`
	Size            int64            `json:"size"`
	BitRate         int              `json:"bitRate"`
	SampleRate      int              `json:"sampleRate"`
	Channels        int              `json:"channels"`
	Suffix          string           `json:"suffix"`
	ContentType     string           `json:"contentType"`
	CreatedAt       int64            `json:"createdAt"`
	UpdatedAt       int64            `json:"updatedAt"`
	Progress           *PodcastProgress `json:"progress,omitempty"`
	PodcastTitle       string           `json:"podcastTitle,omitempty"`
	PodcastAuthor      string           `json:"podcastAuthor,omitempty"`
	PodcastCoverID      string           `json:"podcastCoverArtId,omitempty"`
	AITranscriptStatus  string           `json:"aiTranscriptStatus,omitempty"`
	AISummaryStatus     string           `json:"aiSummaryStatus,omitempty"`
	AITranslationStatus string           `json:"aiTranslationStatus,omitempty"`
}

type TranscriptSegment struct {
	ID             int     `json:"id"`
	StartSec       float64 `json:"startSec"`
	EndSec         float64 `json:"endSec"`
	Speaker        string  `json:"speaker,omitempty"`
	Text           string  `json:"text"`
	TranslatedText string  `json:"translatedText,omitempty"`
}

type AIChapter struct {
	Title    string  `json:"title"`
	StartSec float64 `json:"startSec"`
	EndSec   float64 `json:"endSec"`
	Summary  string  `json:"summary"`
}

type PodcastEpisodeAI struct {
	EpisodeID             string              `json:"episodeId"`
	PodcastID             string              `json:"podcastId"`
	TranscriptStatus      string              `json:"transcriptStatus"` // "none" | "queued" | "processing" | "completed" | "failed"
	TranscriptStage       string              `json:"transcriptStage"`
	TranscriptError       string              `json:"transcriptError"`
	TranscriptProvider    string              `json:"transcriptProvider"`
	TranscriptModel       string              `json:"transcriptModel"`
	TranscriptLanguage    string              `json:"transcriptLanguage"`
	TranscriptDurationSec float64             `json:"transcriptDurationSec"`
	HasDiarization        bool                `json:"hasDiarization"`
	SpeakerCount          int                 `json:"speakerCount"`
	SpeakerNames          map[string]string   `json:"speakerNames"`
	Segments              []TranscriptSegment `json:"segments"`
	TranscriptText        string              `json:"transcriptText"`
	TranscribedAt         int64               `json:"transcribedAt"`
	SummaryStatus         string              `json:"summaryStatus"` // "none" | "queued" | "processing" | "completed" | "failed"
	SummaryError          string              `json:"summaryError"`
	SummaryModel          string              `json:"summaryModel"`
	Overview              string              `json:"overview"`
	KeyPoints             []string            `json:"keyPoints"`
	Chapters              []AIChapter         `json:"chapters"`
	SummarizedAt          int64               `json:"summarizedAt"`
	TranslationStatus     string              `json:"translationStatus"` // "none" | "queued" | "processing" | "completed" | "failed"
	TranslationError      string              `json:"translationError"`
	TranslationModel      string              `json:"translationModel"`
	TranslationTargetLang string              `json:"translationTargetLang"`
	TranslatedAt          int64               `json:"translatedAt"`
	CreatedAt             int64               `json:"createdAt"`
	UpdatedAt             int64               `json:"updatedAt"`
}

type PodcastFilter struct {
	Query string
	Sort  string // "recent" | "title" | "added"
}

type PodcastEpisodeQuery struct {
	Query     string
	Status    string // "all" | "downloaded" | "unplayed" | "in_progress" | "finished"
	Order     string // "desc" | "asc"
	Offset    int
	Limit     int
	SkipCount bool
	Compact   bool
}

type PodcastLatestFilter struct {
	Filter    string // "all" | "unplayed" | "downloaded"
	Offset    int
	Limit     int
	SkipCount bool
	Compact   bool
}
