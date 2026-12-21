package abs

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nas-audiobook-hub/internal/db"
)

type absAuthorRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type absSeriesRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Sequence string `json:"sequence"`
}

type absBookMetadata struct {
	Title         string         `json:"title"`
	Subtitle      *string        `json:"subtitle"`
	Authors       []absAuthorRef `json:"authors"`
	Narrators     []string       `json:"narrators"`
	Series        []absSeriesRef `json:"series"`
	Genres        []string       `json:"genres"`
	PublishedYear *string        `json:"publishedYear"`
	Description   *string        `json:"description"`
	Language      string         `json:"language"`
	AuthorName    string         `json:"authorName"`
	NarratorName  string         `json:"narratorName"`
	SeriesName    string         `json:"seriesName"`
}

type absFileMeta struct {
	Filename string `json:"filename"`
	Ext      string `json:"ext"`
	Path     string `json:"path,omitempty"`
	RelPath  string `json:"relPath,omitempty"`
	Size     int64  `json:"size"`
}

type absAudioFile struct {
	Index      int         `json:"index"`
	Ino        string      `json:"ino"`
	Duration   float64     `json:"duration"`
	MimeType   string      `json:"mimeType"`
	BitRate    int         `json:"bitRate"`
	Channels   int         `json:"channels"`
	SampleRate int         `json:"sampleRate"`
	Metadata   absFileMeta `json:"metadata"`
}

type absAudioTrackMeta struct {
	Filename string `json:"filename"`
	Ext      string `json:"ext"`
	Size     int64  `json:"size"`
}

type absAudioTrack struct {
	Index       int                `json:"index"`
	StartOffset float64            `json:"startOffset"`
	Duration    float64            `json:"duration"`
	Title       string             `json:"title"`
	ContentURL  string             `json:"contentUrl"`
	MimeType    string             `json:"mimeType"`
	Metadata    *absAudioTrackMeta `json:"metadata,omitempty"`
}

type absChapter struct {
	ID        int     `json:"id"`
	EpisodeID string  `json:"episodeId"`
	Start     float64 `json:"start"`
	End       float64 `json:"end"`
	Title     string  `json:"title"`
}

type absBookMedia struct {
	ID            string          `json:"id"`
	LibraryItemID string          `json:"libraryItemId"`
	Metadata      absBookMetadata `json:"metadata"`
	Duration      float64         `json:"duration"`
	Size          int64           `json:"size"`
	NumTracks     int             `json:"numTracks"`
	NumAudioFiles int             `json:"numAudioFiles"`
	NumChapters   int             `json:"numChapters"`
	CoverPath     string          `json:"coverPath,omitempty"`
	AudioFiles    []absAudioFile  `json:"audioFiles,omitempty"`
	Tracks        []absAudioTrack `json:"tracks,omitempty"`
	Chapters      []absChapter    `json:"chapters,omitempty"`
}

type absBookLibraryItem struct {
	ID                string       `json:"id"`
	Ino               string       `json:"ino"`
	LibraryID         string       `json:"libraryId"`
	FolderID          string       `json:"folderId"`
	Path              string       `json:"path"`
	RelPath           string       `json:"relPath"`
	IsFile            bool         `json:"isFile"`
	MediaType         string       `json:"mediaType"`
	Media             absBookMedia `json:"media"`
	NumFiles          int          `json:"numFiles"`
	Size              int64        `json:"size"`
	AddedAt           int64        `json:"addedAt"`
	UpdatedAt         int64        `json:"updatedAt"`
	UserMediaProgress *absProgress `json:"userMediaProgress,omitempty"`
}

type absProgress struct {
	ID                        string  `json:"id"`
	LibraryItemID             string  `json:"libraryItemId"`
	EpisodeID                 *string `json:"episodeId"`
	MediaItemID               string  `json:"mediaItemId"`
	MediaItemType             string  `json:"mediaItemType"`
	Duration                  float64 `json:"duration"`
	Progress                  float64 `json:"progress"`
	CurrentTime               float64 `json:"currentTime"`
	IsFinished                bool    `json:"isFinished"`
	FinishCount               *int    `json:"finishCount,omitempty"`
	HideFromContinueListening bool    `json:"hideFromContinueListening"`
	LastUpdate                int64   `json:"lastUpdate"`
	StartedAt                 int64   `json:"startedAt"`
}

type absProgressPatchResponse struct {
	absProgress
	Applied bool `json:"applied"`
	Stale   bool `json:"stale"`
}

type absBookmark struct {
	LibraryItemID string  `json:"libraryItemId"`
	Title         string  `json:"title"`
	Time          float64 `json:"time"`
	CreatedAt     int64   `json:"createdAt"`
}

type absPlaySessionResponse struct {
	ID            string          `json:"id"`
	UserID        string          `json:"userId"`
	LibraryID     string          `json:"libraryId"`
	LibraryItemID string          `json:"libraryItemId"`
	EpisodeID     string          `json:"episodeId,omitempty"`
	MediaType     string          `json:"mediaType"`
	DisplayTitle  string          `json:"displayTitle"`
	DisplayAuthor string          `json:"displayAuthor"`
	Duration      float64         `json:"duration"`
	CurrentTime   float64         `json:"currentTime"`
	PlayMethod    int             `json:"playMethod"`
	AudioTracks   []absAudioTrack `json:"audioTracks"`
	Chapters      []absChapter    `json:"chapters"`
	LibraryItem   any             `json:"libraryItem"`
}

type absPodcastMetadata struct {
	Title          string   `json:"title"`
	Author         *string  `json:"author"`
	Description    *string  `json:"description"`
	ReleaseDate    *string  `json:"releaseDate"`
	Genres         []string `json:"genres"`
	FeedURL        *string  `json:"feedUrl"`
	ImageURL       *string  `json:"imageUrl"`
	ItunesPageURL  *string  `json:"itunesPageUrl"`
	ItunesID       *string  `json:"itunesId"`
	ItunesArtistID *string  `json:"itunesArtistId"`
	Explicit       bool     `json:"explicit"`
	Language       *string  `json:"language"`
	Type           string   `json:"type"`
}

type absPodcastEnclosure struct {
	URL    string `json:"url"`
	Type   string `json:"type"`
	Length string `json:"length"`
}

type absPodcastEpisode struct {
	LibraryItemID string              `json:"libraryItemId"`
	PodcastID     string              `json:"podcastId"`
	ID            string              `json:"id"`
	Index         int                 `json:"index"`
	Season        string              `json:"season"`
	Episode       string              `json:"episode"`
	EpisodeType   string              `json:"episodeType"`
	Title         string              `json:"title"`
	Subtitle      string              `json:"subtitle"`
	Description   string              `json:"description"`
	Enclosure     absPodcastEnclosure `json:"enclosure"`
	GUID          string              `json:"guid"`
	PubDate       string              `json:"pubDate"`
	Chapters      []absChapter        `json:"chapters"`
	PublishedAt   int64               `json:"publishedAt"`
	AddedAt       int64               `json:"addedAt"`
	UpdatedAt     int64               `json:"updatedAt"`
	Size          int64               `json:"size"`
	Duration      float64             `json:"duration"`
	AudioFile     *absAudioFile       `json:"audioFile,omitempty"`
	AudioTrack    *absAudioTrack      `json:"audioTrack,omitempty"`
}

type absPodcastMedia struct {
	ID                   string              `json:"id"`
	LibraryItemID        string              `json:"libraryItemId"`
	Metadata             absPodcastMetadata  `json:"metadata"`
	NumEpisodes          int                 `json:"numEpisodes"`
	Size                 int64               `json:"size"`
	AutoDownloadEpisodes bool                `json:"autoDownloadEpisodes"`
	Tags                 []string            `json:"tags"`
	CoverPath            string              `json:"coverPath,omitempty"`
	Episodes             []absPodcastEpisode `json:"episodes,omitempty"`
}

type absPodcastLibraryItem struct {
	ID            string             `json:"id"`
	Ino           string             `json:"ino"`
	LibraryID     string             `json:"libraryId"`
	FolderID      string             `json:"folderId"`
	Path          string             `json:"path"`
	RelPath       string             `json:"relPath"`
	IsFile        bool               `json:"isFile"`
	MediaType     string             `json:"mediaType"`
	Media         absPodcastMedia    `json:"media"`
	NumFiles      int                `json:"numFiles"`
	Size          int64              `json:"size"`
	AddedAt       int64              `json:"addedAt"`
	UpdatedAt     int64              `json:"updatedAt"`
	RecentEpisode *absPodcastEpisode `json:"recentEpisode,omitempty"`
}

func strPtrIfNotEmpty(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := s
	return &v
}

// buildBookTracksAndChapters is shared by both /api/items/{id} and /api/items/{id}/play
// so track and chapter payloads never drift between endpoints.
func buildBookTracksAndChapters(bookID string, eps []db.Episode, includeTrackMeta bool) ([]absAudioTrack, []absChapter) {
	tracks := make([]absAudioTrack, 0, len(eps))
	chapters := make([]absChapter, 0, len(eps))
	for i, ep := range eps {
		track := absAudioTrack{
			Index:       i,
			StartOffset: float64(ep.StartOffset),
			Duration:    float64(ep.Duration),
			Title:       ep.Title,
			ContentURL:  "/api/items/" + bookID + "/file/" + ep.ID,
			MimeType:    ep.ContentType,
		}
		if includeTrackMeta {
			track.Metadata = &absAudioTrackMeta{
				Filename: ep.FileName,
				Ext:      "." + ep.Suffix,
				Size:     ep.Size,
			}
		}
		tracks = append(tracks, track)
		chapters = append(chapters, absChapter{
			ID:        i,
			EpisodeID: ep.ID,
			Start:     float64(ep.StartOffset),
			End:       float64(ep.StartOffset + ep.Duration),
			Title:     ep.Title,
		})
	}
	return tracks, chapters
}

func (s *Server) buildABSLibraryItem(b db.Book, eps []db.Episode, expanded bool) absBookLibraryItem {
	return s.buildABSLibraryItemWithOptions(b, eps, expanded, false)
}

func (s *Server) buildABSLibraryItemWithOptions(b db.Book, eps []db.Episode, expanded bool, compact bool) absBookLibraryItem {
	authors := []absAuthorRef{}
	if strings.TrimSpace(b.Author) != "" {
		authors = append(authors, absAuthorRef{ID: db.StableID("author", b.Author), Name: b.Author})
	}
	narrators := []string{}
	if strings.TrimSpace(b.Narrator) != "" {
		narrators = append(narrators, b.Narrator)
	}
	genres := []string{}
	if strings.TrimSpace(b.Genre) != "" {
		genres = append(genres, b.Genre)
	}
	series := []absSeriesRef{}
	if strings.TrimSpace(b.Series) != "" {
		series = append(series, absSeriesRef{ID: db.StableID("series", b.Series), Name: b.Series, Sequence: b.SeriesSeq})
	}
	pubYear := ""
	if b.Year > 0 {
		pubYear = strconv.Itoa(b.Year)
	}

	mediaObj := absBookMedia{
		ID:            "media-" + b.ID,
		LibraryItemID: b.ID,
		Metadata: absBookMetadata{
			Title:         b.Title,
			Subtitle:      strPtrIfNotEmpty(b.Subtitle),
			Authors:       authors,
			Narrators:     narrators,
			Series:        series,
			Genres:        genres,
			PublishedYear: strPtrIfNotEmpty(pubYear),
			Description:   strPtrIfNotEmpty(b.Description),
			Language:      b.Language,
			AuthorName:    b.Author,
			NarratorName:  b.Narrator,
			SeriesName:    b.Series,
		},
		Duration:      float64(b.TotalDuration),
		Size:          b.TotalSize,
		NumTracks:     b.EpisodeCount,
		NumAudioFiles: b.EpisodeCount,
		NumChapters:   b.EpisodeCount,
	}
	if b.CoverArtID != "" {
		mediaObj.CoverPath = "/api/items/" + b.ID + "/cover"
	}

	if expanded && len(eps) > 0 {
		if !compact {
			audioFiles := make([]absAudioFile, 0, len(eps))
			for _, ep := range eps {
				audioFiles = append(audioFiles, absAudioFile{
					Index:      ep.IndexNum,
					Ino:        ep.ID,
					Duration:   float64(ep.Duration),
					MimeType:   ep.ContentType,
					BitRate:    ep.BitRate * 1000,
					Channels:   ep.Channels,
					SampleRate: ep.SampleRate,
					Metadata: absFileMeta{
						Filename: ep.FileName,
						Ext:      "." + ep.Suffix,
						Path:     filepath.Join(s.Cfg.BookDir, filepath.FromSlash(ep.RelPath)),
						RelPath:  ep.FileName,
						Size:     ep.Size,
					},
				})
			}
			mediaObj.AudioFiles = audioFiles
		}
		tracks, chapters := buildBookTracksAndChapters(b.ID, eps, false)
		mediaObj.Tracks = tracks
		mediaObj.Chapters = chapters
	}

	item := absBookLibraryItem{
		ID:        b.ID,
		Ino:       b.ID,
		LibraryID: DefaultLibraryID,
		FolderID:  "folder-audiobooks",
		Path:      filepath.Join(s.Cfg.BookDir, filepath.FromSlash(b.RelDir)),
		RelPath:   b.RelDir,
		IsFile:    false,
		MediaType: "book",
		Media:     mediaObj,
		NumFiles:  b.EpisodeCount,
		Size:      b.TotalSize,
		AddedAt:   b.CreatedAt * 1000,
		UpdatedAt: b.UpdatedAt * 1000,
	}
	if b.Progress != nil {
		prog := buildABSProgress(b, *b.Progress)
		item.UserMediaProgress = &prog
	}
	return item
}

func buildABSProgress(b db.Book, p db.PlaybackProgress) absProgress {
	lastUpdateMs := p.UpdatedAtMs
	if lastUpdateMs <= 0 {
		lastUpdateMs = p.UpdatedAt * 1000
	}
	fc := p.FinishCount
	return absProgress{
		ID:                        "prog-" + b.ID,
		LibraryItemID:             b.ID,
		EpisodeID:                 nil,
		MediaItemID:               "media-" + b.ID,
		MediaItemType:             "book",
		Duration:                  float64(b.TotalDuration),
		Progress:                  p.ProgressRatio,
		CurrentTime:               p.TotalPositionSec,
		IsFinished:                p.IsFinished,
		FinishCount:               &fc,
		HideFromContinueListening: false,
		LastUpdate:                lastUpdateMs,
		StartedAt:                 p.LastPlayedAt * 1000,
	}
}

func buildABSPodcastProgress(p db.PodcastProgress) absProgress {
	lastUpdateMs := p.UpdatedAtMs
	if lastUpdateMs <= 0 {
		lastUpdateMs = p.UpdatedAt * 1000
	}
	epID := p.EpisodeID
	return absProgress{
		ID:                        p.PodcastID + "-" + p.EpisodeID,
		LibraryItemID:             p.PodcastID,
		EpisodeID:                 &epID,
		MediaItemID:               "media-" + p.PodcastID,
		MediaItemType:             "podcast",
		Duration:                  p.DurationSec,
		Progress:                  p.ProgressRatio,
		CurrentTime:               p.PositionSec,
		IsFinished:                p.IsFinished,
		HideFromContinueListening: false,
		LastUpdate:                lastUpdateMs,
		StartedAt:                 p.LastPlayedAt * 1000,
	}
}

func buildABSBookmark(bm db.Bookmark) absBookmark {
	return absBookmark{
		LibraryItemID: bm.BookID,
		Title:         bm.Title,
		Time:          bm.TotalPositionSec,
		CreatedAt:     bm.CreatedAt * 1000,
	}
}

func (s *Server) buildABSPodcastLibraryItem(p db.Podcast, eps []db.PodcastEpisode, expanded bool) absPodcastLibraryItem {
	genres := []string{}
	for _, part := range strings.Split(p.Category, ",") {
		g := strings.TrimSpace(part)
		if g != "" {
			genres = append(genres, g)
		}
	}

	mediaObj := absPodcastMedia{
		ID:            "media-" + p.ID,
		LibraryItemID: p.ID,
		Metadata: absPodcastMetadata{
			Title:       p.Title,
			Author:      strPtrIfNotEmpty(p.Author),
			Description: strPtrIfNotEmpty(p.Description),
			Genres:      genres,
			FeedURL:     strPtrIfNotEmpty(p.FeedURL),
			ImageURL:    strPtrIfNotEmpty(p.ImageURL),
			Explicit:    p.Explicit,
			Language:    strPtrIfNotEmpty(p.Language),
			Type:        "episodic",
		},
		NumEpisodes:          p.EpisodeCount,
		Size:                 p.TotalSize,
		AutoDownloadEpisodes: p.AutoDownload,
		Tags:                 []string{},
	}
	if p.CoverArtID != "" {
		mediaObj.CoverPath = "/api/items/" + p.ID + "/cover"
	}

	if expanded {
		epList := make([]absPodcastEpisode, 0, len(eps))
		for i, ep := range eps {
			epList = append(epList, s.buildABSPodcastEpisode(ep, i))
		}
		mediaObj.Episodes = epList
	}

	relPath := p.RelDir
	fullPath := ""
	if relPath != "" {
		fullPath = filepath.Join(s.Cfg.EffectivePodcastDir(), filepath.FromSlash(relPath))
	}

	return absPodcastLibraryItem{
		ID:        p.ID,
		Ino:       p.ID,
		LibraryID: PodcastLibraryID,
		FolderID:  "folder-podcasts",
		Path:      fullPath,
		RelPath:   relPath,
		IsFile:    false,
		MediaType: "podcast",
		Media:     mediaObj,
		NumFiles:  p.DownloadedCount,
		Size:      p.TotalSize,
		AddedAt:   p.CreatedAt * 1000,
		UpdatedAt: p.UpdatedAt * 1000,
	}
}

func (s *Server) buildABSPodcastEpisode(ep db.PodcastEpisode, idx int) absPodcastEpisode {
	season := ""
	if ep.Season > 0 {
		season = strconv.Itoa(ep.Season)
	}
	episodeNum := ""
	if ep.EpisodeNum > 0 {
		episodeNum = strconv.Itoa(ep.EpisodeNum)
	}
	episodeType := ep.EpisodeType
	if episodeType == "" {
		episodeType = "full"
	}
	desc := ep.DescriptionHTML
	if strings.TrimSpace(desc) == "" {
		desc = ep.Summary
	}
	pubDate := ""
	if ep.PublishedAt > 0 {
		pubDate = time.Unix(ep.PublishedAt, 0).UTC().Format(time.RFC1123Z)
	}
	size := ep.Size
	if size <= 0 {
		size = ep.EnclosureLength
	}

	epObj := absPodcastEpisode{
		LibraryItemID: ep.PodcastID,
		PodcastID:     "media-" + ep.PodcastID,
		ID:            ep.ID,
		Index:         idx,
		Season:        season,
		Episode:       episodeNum,
		EpisodeType:   episodeType,
		Title:         ep.Title,
		Subtitle:      ep.Subtitle,
		Description:   desc,
		Enclosure: absPodcastEnclosure{
			URL:    ep.AudioURL,
			Type:   ep.EnclosureType,
			Length: strconv.FormatInt(ep.EnclosureLength, 10),
		},
		GUID:        ep.GUID,
		PubDate:     pubDate,
		Chapters:    []absChapter{},
		PublishedAt: ep.PublishedAt * 1000,
		AddedAt:     ep.CreatedAt * 1000,
		UpdatedAt:   ep.UpdatedAt * 1000,
		Size:        size,
		Duration:    float64(ep.Duration),
	}

	if (ep.DownloadStatus == "downloaded" && ep.RelPath != "") || ep.AudioURL != "" {
		mimeType := ep.ContentType
		if mimeType == "" {
			mimeType = ep.EnclosureType
		}
		if mimeType == "" {
			mimeType = "audio/mpeg"
		}
		ext := ".mp3"
		if ep.Suffix != "" {
			ext = "." + strings.TrimPrefix(ep.Suffix, ".")
		}
		filename := ep.FileName
		if filename == "" {
			filename = ep.ID + ext
		}
		contentURL := "/api/items/" + ep.PodcastID + "/file/" + ep.ID

		fileMeta := absFileMeta{
			Filename: filename,
			Ext:      ext,
			Size:     size,
		}
		if ep.RelPath != "" {
			fileMeta.Path = filepath.Join(s.Cfg.EffectivePodcastDir(), filepath.FromSlash(ep.RelPath))
			fileMeta.RelPath = ep.RelPath
		}

		epObj.AudioFile = &absAudioFile{
			Index:      idx,
			Ino:        ep.ID,
			Duration:   float64(ep.Duration),
			MimeType:   mimeType,
			BitRate:    ep.BitRate * 1000,
			Channels:   ep.Channels,
			SampleRate: ep.SampleRate,
			Metadata:   fileMeta,
		}
		epObj.AudioTrack = &absAudioTrack{
			Index:       0,
			StartOffset: 0,
			Duration:    float64(ep.Duration),
			Title:       ep.Title,
			ContentURL:  contentURL,
			MimeType:    mimeType,
			Metadata: &absAudioTrackMeta{
				Filename: filename,
				Ext:      ext,
				Size:     size,
			},
		}
	}

	return epObj
}
