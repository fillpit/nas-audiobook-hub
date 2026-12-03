package library

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"nas-audiobook-hub/internal/audio"
	"nas-audiobook-hub/internal/db"
)

type ScanSummary struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
}

// ScanBookLibrary walks BOOK_DIR (excluding .trash) and syncs books & episodes into SQLite.
func (m *Manager) ScanBookLibrary(ctx context.Context) (ScanSummary, error) {
	var sum ScanSummary
	if m.Store == nil {
		return sum, nil
	}

	existingRelDirs, err := m.Store.ListActiveBookRelDirs(ctx)
	if err != nil {
		return sum, err
	}

	grouped := make(map[string][]string)
	_ = filepath.WalkDir(m.Cfg.BookDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".trash" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		if !audio.IsSupportedAudioExt(path) {
			return nil
		}
		parent := filepath.Clean(filepath.Dir(path))
		if parent == filepath.Clean(m.Cfg.BookDir) {
			return nil
		}
		grouped[parent] = append(grouped[parent], path)
		return nil
	})

	seenRelDirs := make(map[string]bool, len(grouped))
	dirs := make([]string, 0, len(grouped))
	for dir := range grouped {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)

	for _, bookDir := range dirs {
		if ctx.Err() != nil {
			return sum, ctx.Err()
		}
		rel, err := filepath.Rel(m.Cfg.BookDir, bookDir)
		if err != nil {
			continue
		}
		relSlash := filepath.ToSlash(rel)
		seenRelDirs[relSlash] = true

		audioFiles := grouped[bookDir]
		existingBook, _ := m.Store.GetBookByRelDir(ctx, relSlash)

		parsedName := audio.ParseBookDirName(filepath.Base(bookDir))
		title := parsedName.Title
		author := parsedName.Author
		narrator := parsedName.Narrator
		subtitle := ""
		series := ""
		seriesSeq := ""
		genre := ""
		description := ""
		language := "zh-CN"
		year := 0
		scrapeStatus := "unmatched"
		scrapeSource := "local"
		scrapeConf := 0
		skipIntro := 0
		skipOutro := 0

		parts := strings.Split(relSlash, "/")
		if meta, mErr := ReadBookMetadata(bookDir); mErr == nil && meta != nil {
			if strings.TrimSpace(meta.Title) != "" {
				title = strings.TrimSpace(meta.Title)
			}
			subtitle = strings.TrimSpace(meta.Subtitle)
			if len(meta.Authors) > 0 {
				author = strings.TrimSpace(meta.Authors[0])
			}
			if len(meta.Narrators) > 0 {
				narrator = strings.TrimSpace(meta.Narrators[0])
			}
			if len(meta.Series) > 0 {
				rawSeries := strings.TrimSpace(meta.Series[0])
				if idx := strings.LastIndex(rawSeries, " #"); idx > 0 {
					series = strings.TrimSpace(rawSeries[:idx])
					seriesSeq = strings.TrimSpace(rawSeries[idx+2:])
				} else {
					series = rawSeries
				}
			}
			if len(meta.Genres) > 0 {
				genre = strings.TrimSpace(meta.Genres[0])
			}
			if y, yErr := strconv.Atoi(strings.TrimSpace(meta.PublishedYear)); yErr == nil {
				year = y
			}
			description = strings.TrimSpace(meta.Description)
			if strings.TrimSpace(meta.Language) != "" {
				language = strings.TrimSpace(meta.Language)
			}
			if meta.StoryHub != nil {
				skipIntro = meta.StoryHub.SkipIntroSec
				skipOutro = meta.StoryHub.SkipOutroSec
				if meta.StoryHub.ScrapeSource != "" {
					scrapeSource = meta.StoryHub.ScrapeSource
				}
				if meta.StoryHub.ScrapeStatus != "" {
					scrapeStatus = meta.StoryHub.ScrapeStatus
				}
			}
		} else {
			// Infer narrator from parent directory (<BOOK_DIR>/<Narrator>/<Book>) only when metadata.json is absent.
			if narrator == "" && len(parts) >= 2 && parts[0] != "" && parts[0] != "未知演播者" && parts[0] != "未知作者" {
				narrator = parts[0]
			}
		}

		// Sort episodes naturally
		parsedEps := make([]audio.ParsedEpisode, 0, len(audioFiles))
		byRaw := make(map[string]string, len(audioFiles))
		for _, fp := range audioFiles {
			pe := audio.ParseEpisodeFileName(filepath.Base(fp), title)
			parsedEps = append(parsedEps, pe)
			byRaw[pe.RawFileName] = fp
		}
		audio.SortEpisodes(parsedEps)

		bookID := db.StableID("book", relSlash)
		if existingBook != nil {
			bookID = existingBook.ID
			if skipIntro == 0 {
				skipIntro = existingBook.SkipIntroSec
			}
			if skipOutro == 0 {
				skipOutro = existingBook.SkipOutroSec
			}
		}

		dbEpisodes := make([]db.Episode, 0, len(parsedEps))
		var firstEmbedCover []byte
		for i, pe := range parsedEps {
			fp := byRaw[pe.RawFileName]
			meta := audio.ProbeAudioFile(fp, i == 0)
			if i == 0 && len(meta.CoverBytes) > 0 {
				firstEmbedCover = meta.CoverBytes
			}
			var sz int64
			if st, err := os.Stat(fp); err == nil {
				sz = st.Size()
			}
			ext := strings.ToLower(filepath.Ext(fp))
			epRel := filepath.ToSlash(filepath.Join(relSlash, filepath.Base(fp)))
			dbEpisodes = append(dbEpisodes, db.Episode{
				ID:          db.StableID("ep", epRel),
				BookID:      bookID,
				IndexNum:    i + 1,
				Title:       pe.CleanTitle,
				FileName:    filepath.Base(fp),
				RelPath:     epRel,
				Duration:    meta.DurationSec,
				BitRate:     meta.BitRate,
				SampleRate:  meta.SampleRate,
				Channels:    meta.Channels,
				Size:        sz,
				Suffix:      strings.TrimPrefix(ext, "."),
				ContentType: audio.ContentTypeForExt(ext),
			})
		}

		coverArtID := ""
		if existingBook != nil && existingBook.CoverArtID != "" {
			coverArtID = existingBook.CoverArtID
		}
		if coverArtID == "" {
			coverBytes := readLocalCoverInDir(bookDir)
			if len(coverBytes) == 0 {
				coverBytes = firstEmbedCover
			}
			if len(coverBytes) > 0 && m.Media != nil {
				if cid, _, cErr := m.Media.SaveBookCover(bookID, coverBytes); cErr == nil {
					coverArtID = cid
				}
			}
		}
		if author == "" {
			author = "未知作者"
		}

		book := db.Book{
			ID:               bookID,
			Title:            title,
			Subtitle:         subtitle,
			Author:           author,
			Narrator:         narrator,
			Series:           series,
			SeriesSeq:        seriesSeq,
			Year:             year,
			Genre:            genre,
			Description:      description,
			Language:         language,
			RelDir:           relSlash,
			OriginalRelDir:   relSlash,
			CoverArtID:       coverArtID,
			ScrapeStatus:     scrapeStatus,
			ScrapeSource:     scrapeSource,
			ScrapeConfidence: scrapeConf,
			SkipIntroSec:     skipIntro,
			SkipOutroSec:     skipOutro,
			Status:           "active",
		}
		if err := m.Store.UpsertBookWithEpisodes(ctx, book, dbEpisodes); err != nil {
			continue
		}
		if existingBook == nil {
			sum.Added++
		} else {
			sum.Updated++
		}
	}

	// Clean up DB entries for active books that vanished from disk
	for relDir, id := range existingRelDirs {
		if !seenRelDirs[relDir] {
			if err := m.Store.DeleteBookHard(ctx, id); err == nil {
				sum.Removed++
			}
		}
	}

	return sum, nil
}
