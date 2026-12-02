package library

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"nas-audiobook-hub/internal/audio"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/scraper"
)

type DownloadBookPreview struct {
	SrcDir        string `json:"srcDir"`
	DirName       string `json:"dirName"`
	DownloadRoot  string `json:"downloadRoot"`
	EpisodeCount  int    `json:"episodeCount"`
	TotalSize     int64  `json:"totalSize"`
	GuessTitle    string `json:"guessTitle"`
	GuessAuthor   string `json:"guessAuthor"`
	GuessNarrator string `json:"guessNarrator"`
	Settling      bool   `json:"settling"`
}

type OrganizeSummary struct {
	Processed int `json:"processed"`
	Matched   int `json:"matched"`
	Unmatched int `json:"unmatched"`
	Failed    int `json:"failed"`
	Skipped   int `json:"skipped"`
}

type DownloadProcessProgress struct {
	Running       bool   `json:"running"`
	Phase         string `json:"phase"`   // "idle" | "scanning" | "processing" | "finalizing"
	Trigger       string `json:"trigger"` // "auto" | "manual" | ""
	Total         int    `json:"total"`
	Processed     int    `json:"processed"`
	Matched       int    `json:"matched"`
	Unmatched     int    `json:"unmatched"`
	Failed        int    `json:"failed"`
	Skipped       int    `json:"skipped"`
	CurrentBook   string `json:"currentBook"`
	CurrentPath   string `json:"currentPath"`
	StartedAt     int64  `json:"startedAt"`
	FinishedAt    int64  `json:"finishedAt"`
	UpdatedAt     int64  `json:"updatedAt"`
	LastError     string `json:"lastError,omitempty"`
}

type DownloadPreviewResult struct {
	Items                 []DownloadBookPreview   `json:"items"`
	SkippedProcessedCount int                     `json:"skippedProcessedCount"`
	TransferMode          string                  `json:"transferMode"`
	DirSettleSec          int                     `json:"dirSettleSec"`
	Progress              DownloadProcessProgress `json:"progress"`
}

func (m *Manager) GetDownloadProgress() DownloadProcessProgress {
	m.progressMu.RLock()
	p := m.scrapeProgress
	m.progressMu.RUnlock()
	if p.Phase == "" {
		p.Phase = "idle"
	}
	return p
}

func (m *Manager) beginProgress(trigger string) {
	now := time.Now().Unix()
	m.progressMu.Lock()
	m.scrapeProgress = DownloadProcessProgress{
		Running:   true,
		Phase:     "scanning",
		Trigger:   trigger,
		StartedAt: now,
		UpdatedAt: now,
	}
	m.progressMu.Unlock()
}

func (m *Manager) updateProgress(fn func(p *DownloadProcessProgress)) {
	m.progressMu.Lock()
	fn(&m.scrapeProgress)
	m.scrapeProgress.UpdatedAt = time.Now().Unix()
	m.progressMu.Unlock()
}

func (m *Manager) finishProgress(sum OrganizeSummary, err error) {
	now := time.Now().Unix()
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}
	m.progressMu.Lock()
	m.scrapeProgress.Running = false
	m.scrapeProgress.Phase = "idle"
	m.scrapeProgress.Processed = sum.Processed
	m.scrapeProgress.Matched = sum.Matched
	m.scrapeProgress.Unmatched = sum.Unmatched
	m.scrapeProgress.Failed = sum.Failed
	m.scrapeProgress.Skipped = sum.Skipped
	m.scrapeProgress.CurrentBook = ""
	m.scrapeProgress.CurrentPath = ""
	m.scrapeProgress.FinishedAt = now
	m.scrapeProgress.UpdatedAt = now
	m.scrapeProgress.LastError = errMsg
	m.progressMu.Unlock()
}

func (m *Manager) EffectiveDownloadDirs(ctx context.Context) []string {
	if m.Store != nil {
		if st, err := m.Store.GetRuntimeSettings(ctx); err == nil && st.DownloadDirs != nil {
			return st.DownloadDirs
		}
	}
	return m.Cfg.DefaultDownloadDirs()
}

type discoveredBookDir struct {
	srcDir        string
	downloadRoot  string
	dirName       string
	audioFiles    []string
	totalSize     int64
	latestMtimeNs int64
	allSettled    bool
	parsed        audio.ParsedBookName
	isSingleFile  bool
}

func (m *Manager) discoverDownloadBooks(ctx context.Context, settleSec int) ([]discoveredBookDir, int, string) {
	roots := m.Cfg.DefaultDownloadDirs()
	transferMode := m.Cfg.DefaultTransferMode()
	if m.Store != nil {
		if st, err := m.Store.GetRuntimeSettings(ctx); err == nil {
			if st.DownloadDirs != nil {
				roots = st.DownloadDirs
			}
			if mode, ok := config.NormalizeTransferMode(st.TransferMode); ok {
				transferMode = mode
			}
			if settleSec < 0 {
				settleSec = st.DirSettleSec
			}
		}
	}
	if settleSec < 0 {
		settleSec = 15
	}
	settleCutoff := time.Now().Add(-time.Duration(settleSec) * time.Second)

	type dirAcc struct {
		root          string
		dir           string
		audioFiles    []string
		totalSize     int64
		latestMtimeNs int64
		latestTime    time.Time
		hasTempFile   bool
	}
	grouped := make(map[string]*dirAcc)
	var singleFileBooks []discoveredBookDir

	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			st, err := d.Info()
			if err != nil {
				return nil
			}
			parent := filepath.Clean(filepath.Dir(path))
			if parent == filepath.Clean(root) {
				if audio.IsSupportedAudioExt(path) {
					baseNoExt := strings.TrimSuffix(name, filepath.Ext(name))
					singleFileBooks = append(singleFileBooks, discoveredBookDir{
						srcDir:        path,
						downloadRoot:  root,
						dirName:       baseNoExt,
						audioFiles:    []string{path},
						totalSize:     st.Size(),
						latestMtimeNs: st.ModTime().UnixNano(),
						allSettled:    settleSec == 0 || !st.ModTime().After(settleCutoff),
						parsed:        audio.ParseBookDirName(baseNoExt),
						isSingleFile:  true,
					})
				}
				return nil
			}

			acc, ok := grouped[parent]
			if !ok {
				acc = &dirAcc{root: root, dir: parent}
				grouped[parent] = acc
			}
			if st.ModTime().After(acc.latestTime) {
				acc.latestTime = st.ModTime()
				acc.latestMtimeNs = st.ModTime().UnixNano()
			}
			lower := strings.ToLower(name)
			if strings.HasSuffix(lower, ".part") || strings.HasSuffix(lower, ".tmp") || strings.HasSuffix(lower, ".crdownload") || strings.HasSuffix(lower, ".downloading") {
				acc.hasTempFile = true
			}
			if audio.IsSupportedAudioExt(path) {
				acc.audioFiles = append(acc.audioFiles, path)
				acc.totalSize += st.Size()
			}
			return nil
		})
	}

	var candidates []discoveredBookDir
	for _, acc := range grouped {
		if len(acc.audioFiles) == 0 {
			continue
		}
		sort.Strings(acc.audioFiles)
		dirName := filepath.Base(acc.dir)
		settled := !acc.hasTempFile && (settleSec == 0 || !acc.latestTime.After(settleCutoff))
		candidates = append(candidates, discoveredBookDir{
			srcDir:        acc.dir,
			downloadRoot:  acc.root,
			dirName:       dirName,
			audioFiles:    acc.audioFiles,
			totalSize:     acc.totalSize,
			latestMtimeNs: acc.latestMtimeNs,
			allSettled:    settled,
			parsed:        audio.ParseBookDirName(dirName),
		})
	}
	candidates = append(candidates, singleFileBooks...)
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].srcDir < candidates[j].srcDir
	})

	skippedProcessed := 0
	var pending []discoveredBookDir
	for _, cand := range candidates {
		if transferMode == config.TransferModeCopy && m.Store != nil {
			done, err := m.Store.IsDownloadProcessed(ctx, cand.srcDir, len(cand.audioFiles), cand.totalSize, cand.latestMtimeNs)
			if err == nil && done {
				skippedProcessed++
				continue
			}
		}
		pending = append(pending, cand)
	}
	return pending, skippedProcessed, transferMode
}

// PreviewDownloadsDetailed lists pending audiobook folders waiting in configured download directories.
func (m *Manager) PreviewDownloadsDetailed(ctx context.Context) (DownloadPreviewResult, error) {
	settleSec := 15
	if m.Store != nil {
		if st, err := m.Store.GetRuntimeSettings(ctx); err == nil {
			settleSec = st.DirSettleSec
		}
	}
	pending, skipped, mode := m.discoverDownloadBooks(ctx, settleSec)
	items := make([]DownloadBookPreview, 0, len(pending))
	for _, c := range pending {
		items = append(items, DownloadBookPreview{
			SrcDir:        c.srcDir,
			DirName:       c.dirName,
			DownloadRoot:  c.downloadRoot,
			EpisodeCount:  len(c.audioFiles),
			TotalSize:     c.totalSize,
			GuessTitle:    c.parsed.Title,
			GuessAuthor:   c.parsed.Author,
			GuessNarrator: c.parsed.Narrator,
			Settling:      !c.allSettled,
		})
	}
	return DownloadPreviewResult{
		Items:                 items,
		SkippedProcessedCount: skipped,
		TransferMode:          mode,
		DirSettleSec:          settleSec,
		Progress:              m.GetDownloadProgress(),
	}, nil
}

// ProcessDownloads organizes settled audiobook folders from DOWNLOAD_DIRS into BOOK_DIR.
func (m *Manager) ProcessDownloads(ctx context.Context, sc *scraper.Coordinator, manual bool) (OrganizeSummary, error) {
	if !m.organizeMu.TryLock() {
		return OrganizeSummary{}, fmt.Errorf("整理任务正在运行中")
	}
	defer m.organizeMu.Unlock()

	trigger := "auto"
	if manual {
		trigger = "manual"
	}
	m.beginProgress(trigger)

	var sum OrganizeSummary
	var finalErr error
	defer func() {
		m.finishProgress(sum, finalErr)
	}()

	settleSec := 15
	if m.Store != nil {
		if st, err := m.Store.GetRuntimeSettings(ctx); err == nil {
			settleSec = st.DirSettleSec
		}
	}

	pending, skippedProcessed, transferMode := m.discoverDownloadBooks(ctx, settleSec)
	sum.Skipped = skippedProcessed

	m.updateProgress(func(p *DownloadProcessProgress) {
		p.Phase = "processing"
		p.Total = len(pending)
		p.Skipped = sum.Skipped
	})

	for _, cand := range pending {
		if ctx.Err() != nil {
			finalErr = ctx.Err()
			return sum, finalErr
		}
		if !cand.allSettled {
			sum.Skipped++
			m.updateProgress(func(p *DownloadProcessProgress) {
				p.Skipped = sum.Skipped
			})
			continue
		}

		m.updateProgress(func(p *DownloadProcessProgress) {
			p.CurrentBook = cand.parsed.Title
			p.CurrentPath = cand.srcDir
		})

		matched, err := m.processOneDownloadBook(ctx, sc, cand, transferMode)
		sum.Processed++
		if err != nil {
			sum.Failed++
		} else if matched {
			sum.Matched++
		} else {
			sum.Unmatched++
		}

		m.updateProgress(func(p *DownloadProcessProgress) {
			p.Processed = sum.Processed
			p.Matched = sum.Matched
			p.Unmatched = sum.Unmatched
			p.Failed = sum.Failed
		})
	}

	m.updateProgress(func(p *DownloadProcessProgress) {
		p.Phase = "finalizing"
	})
	return sum, nil
}

func (m *Manager) processOneDownloadBook(ctx context.Context, sc *scraper.Coordinator, cand discoveredBookDir, transferMode string) (bool, error) {
	// 1. Parse and sort episodes in natural Chinese audiobook order
	type epEntry struct {
		srcPath string
		parsed  audio.ParsedEpisode
		meta    audio.AudioMeta
		size    int64
	}
	entries := make([]epEntry, 0, len(cand.audioFiles))
	parsedList := make([]audio.ParsedEpisode, 0, len(cand.audioFiles))
	byRaw := make(map[string]string, len(cand.audioFiles))

	for _, fpath := range cand.audioFiles {
		base := filepath.Base(fpath)
		pe := audio.ParseEpisodeFileName(base, cand.parsed.Title)
		parsedList = append(parsedList, pe)
		byRaw[pe.RawFileName] = fpath
	}
	audio.SortEpisodes(parsedList)

	for i, pe := range parsedList {
		srcPath := byRaw[pe.RawFileName]
		// Read embedded cover only on the very first episode when needed
		meta := audio.ProbeAudioFile(srcPath, i == 0)
		var sz int64
		if st, err := os.Stat(srcPath); err == nil {
			sz = st.Size()
		}
		entries = append(entries, epEntry{
			srcPath: srcPath,
			parsed:  pe,
			meta:    meta,
			size:    sz,
		})
	}

	// Fill author/narrator fallback from first track tags if folder name omitted them
	title := cand.parsed.Title
	author := cand.parsed.Author
	narrator := cand.parsed.Narrator
	year := 0
	genre := ""
	description := ""
	subtitle := ""

	if len(entries) > 0 {
		if author == "" && entries[0].meta.AlbumArtist != "" {
			author = entries[0].meta.AlbumArtist
		}
		if narrator == "" && entries[0].meta.Artist != "" && entries[0].meta.Artist != author {
			narrator = entries[0].meta.Artist
		}
		if entries[0].meta.Year > 0 {
			year = entries[0].meta.Year
		}
		if entries[0].meta.Genre != "" {
			genre = entries[0].meta.Genre
		}
	}

	// 2. Check local cover in source directory
	var localCoverBytes []byte
	if !cand.isSingleFile {
		localCoverBytes = readLocalCoverInDir(cand.srcDir)
	}
	if len(localCoverBytes) == 0 && len(entries) > 0 && len(entries[0].meta.CoverBytes) > 0 {
		localCoverBytes = entries[0].meta.CoverBytes
	}

	// 3. Online scrape
	scrapeStatus := "unmatched"
	scrapeSource := "local"
	scrapeConf := 0
	var coverBytes []byte

	if sc != nil {
		res := sc.AutoMatch(ctx, title, author, narrator)
		if res.Matched {
			scrapeStatus = "matched"
			scrapeSource = res.Candidate.Source
			scrapeConf = res.Candidate.Confidence
			if res.Candidate.Title != "" {
				title = res.Candidate.Title
			}
			if res.Candidate.Subtitle != "" {
				subtitle = res.Candidate.Subtitle
			}
			if res.Candidate.Author != "" {
				author = res.Candidate.Author
			}
			if res.Candidate.Narrator != "" {
				narrator = res.Candidate.Narrator
			}
			if res.Candidate.Year > 0 {
				year = res.Candidate.Year
			}
			if res.Candidate.Genre != "" {
				genre = res.Candidate.Genre
			}
			if res.Candidate.Description != "" {
				description = res.Candidate.Description
			}
			if len(res.CoverBytes) > 0 {
				coverBytes = res.CoverBytes
			}
		}
	}

	if len(coverBytes) == 0 && len(localCoverBytes) > 0 {
		coverBytes = localCoverBytes
	}
	if author == "" {
		author = "未知作者"
	}

	// 4. Compute clean target folder under BOOK_DIR
	safeAuthor := audio.SanitizePathSegment(author, "未知作者")
	safeTitle := audio.SanitizePathSegment(title, "未命名有声书")
	targetDir := UniqueDir(filepath.Join(m.Cfg.BookDir, safeAuthor, safeTitle))
	if err := os.MkdirAll(targetDir, 0o777); err != nil {
		m.logScrapeResult(ctx, cand, "failed", scrapeSource, scrapeConf, title, author, narrator, targetDir, err.Error())
		return false, err
	}

	relDir, err := filepath.Rel(m.Cfg.BookDir, targetDir)
	if err != nil {
		return false, err
	}
	relDirSlash := filepath.ToSlash(relDir)
	bookID := db.StableID("book", relDirSlash)

	// 5. Move or copy episode files with zero-padded names
	totalEps := len(entries)
	dbEpisodes := make([]db.Episode, 0, totalEps)
	for i, ent := range entries {
		ext := strings.ToLower(filepath.Ext(ent.srcPath))
		newName := audio.FormatEpisodeFileName(i+1, totalEps, ent.parsed.CleanTitle, ext)
		dstPath := filepath.Join(targetDir, newName)

		var xferErr error
		if transferMode == config.TransferModeCopy {
			xferErr = CopyFileSafe(ent.srcPath, dstPath)
		} else {
			xferErr = MoveFileSafe(ent.srcPath, dstPath)
		}
		if xferErr != nil {
			m.logScrapeResult(ctx, cand, "failed", scrapeSource, scrapeConf, title, author, narrator, targetDir, xferErr.Error())
			return false, xferErr
		}

		epRelPath := filepath.ToSlash(filepath.Join(relDirSlash, newName))
		dbEpisodes = append(dbEpisodes, db.Episode{
			ID:          db.StableID("ep", epRelPath),
			BookID:      bookID,
			IndexNum:    i + 1,
			Title:       ent.parsed.CleanTitle,
			FileName:    newName,
			RelPath:     epRelPath,
			Duration:    ent.meta.DurationSec,
			BitRate:     ent.meta.BitRate,
			SampleRate:  ent.meta.SampleRate,
			Channels:    ent.meta.Channels,
			Size:        ent.size,
			Suffix:      strings.TrimPrefix(ext, "."),
			ContentType: audio.ContentTypeForExt(ext),
		})
	}

	// 6. Save directory-level cover.jpg & metadata.json + cover cache
	coverArtID := ""
	if len(coverBytes) > 0 {
		_ = writeBookCoverToDir(targetDir, coverBytes)
		if m.Media != nil {
			if cid, _, cErr := m.Media.SaveBookCover(bookID, coverBytes); cErr == nil {
				coverArtID = cid
			}
		}
	}

	book := db.Book{
		ID:               bookID,
		Title:            title,
		Subtitle:         subtitle,
		Author:           author,
		Narrator:         narrator,
		Year:             year,
		Genre:            genre,
		Description:      description,
		Language:         "zh-CN",
		RelDir:           relDirSlash,
		OriginalRelDir:   relDirSlash,
		CoverArtID:       coverArtID,
		ScrapeStatus:     scrapeStatus,
		ScrapeSource:     scrapeSource,
		ScrapeConfidence: scrapeConf,
		Status:           "active",
	}
	if err := WriteBookMetadata(targetDir, book); err != nil {
		return false, err
	}

	if m.Store != nil {
		if err := m.Store.UpsertBookWithEpisodes(ctx, book, dbEpisodes); err != nil {
			return false, err
		}
		_ = m.Store.UpsertProcessedDownload(ctx, db.ProcessedDownload{
			SrcDir:        cand.srcDir,
			FileCount:     len(cand.audioFiles),
			TotalSize:     cand.totalSize,
			LatestMtimeNs: cand.latestMtimeNs,
			TransferMode:  transferMode,
			BookID:        bookID,
			DstRelDir:     relDirSlash,
		})
	}

	// 7. In move mode, clean up remaining non-audio junk and empty source folders
	if transferMode == config.TransferModeMove && !cand.isSingleFile {
		cleanDownloadJunkAndEmptyDir(cand.srcDir, cand.downloadRoot)
	}

	m.logScrapeResult(ctx, cand, scrapeStatus, scrapeSource, scrapeConf, title, author, narrator, targetDir, "归档成功")
	return scrapeStatus == "matched", nil
}

func (m *Manager) logScrapeResult(ctx context.Context, cand discoveredBookDir, status, source string, conf int, title, author, narrator, dstDir, msg string) {
	if m.Store == nil {
		return
	}
	_ = m.Store.AddScrapeLog(ctx, db.ScrapeLog{
		DirName:      cand.dirName,
		Status:       status,
		Source:       source,
		Confidence:   conf,
		Title:        title,
		Author:       author,
		Narrator:     narrator,
		EpisodeCount: len(cand.audioFiles),
		SrcPath:      cand.srcDir,
		DstPath:      dstDir,
		Message:      msg,
	})
}

func readLocalCoverInDir(dir string) []byte {
	preferred := []string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "folder.jpg", "folder.png"}
	for _, name := range preferred {
		p := filepath.Join(dir, name)
		if data, err := os.ReadFile(p); err == nil && scraper.IsValidImageBytes(data) {
			return data
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp" {
			if data, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil && scraper.IsValidImageBytes(data) {
				return data
			}
		}
	}
	return nil
}

func writeBookCoverToDir(dir string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	// Standardize on cover.jpg for Audiobookshelf & generic players, or preserve png extension if PNG
	dst := filepath.Join(dir, "cover.jpg")
	if len(data) >= 8 && data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G' {
		dst = filepath.Join(dir, "cover.png")
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o666); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func cleanDownloadJunkAndEmptyDir(srcDir, downloadRoot string) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		// Remove leftover advertisement text/url/image/hidden junk when all audio files were moved out
		if strings.HasPrefix(lower, ".") || strings.HasSuffix(lower, ".txt") ||
			strings.HasSuffix(lower, ".url") || strings.HasSuffix(lower, ".nfo") ||
			strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg") ||
			strings.HasSuffix(lower, ".png") {
			_ = os.Remove(filepath.Join(srcDir, e.Name()))
		}
	}
	CleanupEmptyParents(srcDir, downloadRoot)
}

// ApplyBookScrape applies a manually selected scraper candidate to an existing book and updates metadata.json + cover.
func (m *Manager) ApplyBookScrape(ctx context.Context, bookID string, cand scraper.BookCandidate, sc *scraper.Coordinator) (*db.Book, error) {
	book, err := m.Store.GetBookByID(ctx, bookID)
	if err != nil || book == nil {
		return nil, fmt.Errorf("书籍不存在")
	}

	if cand.Title != "" {
		book.Title = cand.Title
	}
	if cand.Subtitle != "" {
		book.Subtitle = cand.Subtitle
	}
	if cand.Author != "" {
		book.Author = cand.Author
	}
	if cand.Narrator != "" {
		book.Narrator = cand.Narrator
	}
	if cand.Series != "" {
		book.Series = cand.Series
	}
	if cand.Year > 0 {
		book.Year = cand.Year
	}
	if cand.Genre != "" {
		book.Genre = cand.Genre
	}
	if cand.Description != "" {
		book.Description = cand.Description
	}
	book.ScrapeStatus = "matched"
	if cand.Source != "" {
		book.ScrapeSource = cand.Source
	} else {
		book.ScrapeSource = "manual"
	}
	book.ScrapeConfidence = cand.Confidence

	bookDir := filepath.Join(m.Cfg.BookDir, filepath.FromSlash(book.RelDir))
	if cand.CoverURL != "" && sc != nil {
		if img, dlErr := sc.DownloadCover(ctx, cand.CoverURL); dlErr == nil && len(img) > 0 {
			_ = writeBookCoverToDir(bookDir, img)
			if m.Media != nil {
				if cid, _, cErr := m.Media.SaveBookCover(book.ID, img); cErr == nil {
					book.CoverArtID = cid
				}
			}
		}
	}

	if err := WriteBookMetadata(bookDir, *book); err != nil {
		return nil, err
	}
	if err := m.Store.UpdateBookMetadata(ctx, *book); err != nil {
		return nil, err
	}
	return m.Store.GetBookByID(ctx, bookID)
}

// UpdateBookCover saves a user-uploaded cover image to the book directory and cover cache.
func (m *Manager) UpdateBookCover(ctx context.Context, bookID string, coverBytes []byte) (*db.Book, error) {
	if !scraper.IsValidImageBytes(coverBytes) {
		return nil, fmt.Errorf("无效的图片格式，请上传 JPG/PNG/WebP/GIF")
	}
	book, err := m.Store.GetBookByID(ctx, bookID)
	if err != nil || book == nil {
		return nil, fmt.Errorf("书籍不存在")
	}
	bookDir := filepath.Join(m.Cfg.BookDir, filepath.FromSlash(book.RelDir))
	if err := writeBookCoverToDir(bookDir, coverBytes); err != nil {
		return nil, err
	}
	if m.Media != nil {
		cid, _, err := m.Media.SaveBookCover(book.ID, coverBytes)
		if err != nil {
			return nil, err
		}
		book.CoverArtID = cid
	}
	if err := m.Store.UpdateBookMetadata(ctx, *book); err != nil {
		return nil, err
	}
	return m.Store.GetBookByID(ctx, bookID)
}
