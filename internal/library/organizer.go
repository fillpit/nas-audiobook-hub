package library

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"nas-audiobook-hub/internal/audio"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/scraper"
)

type DownloadBookPreview struct {
	SrcDir        string `json:"srcDir"`
	DirName       string `json:"dirName"`
	DisplayName   string `json:"displayName"`
	DownloadRoot  string `json:"downloadRoot"`
	EpisodeCount  int    `json:"episodeCount"`
	TotalSize     int64  `json:"totalSize"`
	GuessTitle    string `json:"guessTitle"`
	GuessAuthor   string `json:"guessAuthor"`
	GuessNarrator string `json:"guessNarrator"`
	Settling      bool   `json:"settling"`
}

type DownloadReviewItem struct {
	SrcDir        string `json:"srcDir"`
	DirName       string `json:"dirName"`
	DisplayName   string `json:"displayName"`
	DownloadRoot  string `json:"downloadRoot"`
	EpisodeCount  int    `json:"episodeCount"`
	TotalSize     int64  `json:"totalSize"`
	GuessTitle    string `json:"guessTitle"`
	GuessAuthor   string `json:"guessAuthor"`
	GuessNarrator string `json:"guessNarrator"`
	Status        string `json:"status"`
	Reason        string `json:"reason"`
	IsSingleFile  bool   `json:"isSingleFile"`
	Settling      bool   `json:"settling"`
	UpdatedAt     int64  `json:"updatedAt"`
}

type ManualArchiveInput struct {
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle"`
	Author      string `json:"author"`
	Narrator    string `json:"narrator"`
	Series      string `json:"series"`
	SeriesSeq   string `json:"seriesSeq"`
	Year        int    `json:"year"`
	Genre       string `json:"genre"`
	Description string `json:"description"`
}

type OrganizeSummary struct {
	Processed int `json:"processed"`
	Matched   int `json:"matched"`
	Unmatched int `json:"unmatched"`
	Paused    int `json:"paused"`
	Failed    int `json:"failed"`
	Skipped   int `json:"skipped"`
}

type DownloadProcessProgress struct {
	Running     bool   `json:"running"`
	Phase       string `json:"phase"`   // "idle" | "scanning" | "processing" | "finalizing"
	Trigger     string `json:"trigger"` // "auto" | "manual" | ""
	Total       int    `json:"total"`
	Processed   int    `json:"processed"`
	Matched     int    `json:"matched"`
	Unmatched   int    `json:"unmatched"`
	Paused      int    `json:"paused"`
	Failed      int    `json:"failed"`
	Skipped     int    `json:"skipped"`
	CurrentBook string `json:"currentBook"`
	CurrentPath string `json:"currentPath"`
	StartedAt   int64  `json:"startedAt"`
	FinishedAt  int64  `json:"finishedAt"`
	UpdatedAt   int64  `json:"updatedAt"`
	LastError   string `json:"lastError,omitempty"`
}

type DownloadPreviewResult struct {
	Items                 []DownloadBookPreview   `json:"items"`
	ReviewItems           []DownloadReviewItem    `json:"reviewItems"`
	IgnoredItems          []DownloadReviewItem    `json:"ignoredItems"`
	SkippedProcessedCount int                     `json:"skippedProcessedCount"`
	TransferMode          string                  `json:"transferMode"`
	DirSettleSec          int                     `json:"dirSettleSec"`
	PauseUnmatchedScrape  bool                    `json:"pauseUnmatchedScrape"`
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
	m.scrapeProgress.Paused = sum.Paused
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
	srcDir            string
	downloadRoot      string
	dirName           string
	displayName       string
	audioFiles        []string
	totalSize         int64
	latestMtimeNs     int64
	allSettled        bool
	parsed            audio.ParsedBookName
	genericSeasonOnly bool
	isSingleFile      bool
}

type discoverResult struct {
	pending          []discoveredBookDir
	reviewItems      []DownloadReviewItem
	ignoredItems     []DownloadReviewItem
	skippedProcessed int
	transferMode     string
	pauseUnmatched   bool
	settleSec        int
}

func (m *Manager) scanDownloadCandidates(ctx context.Context, settleSec int) ([]discoveredBookDir, int, string, bool, int) {
	roots := m.Cfg.DefaultDownloadDirs()
	transferMode := m.Cfg.DefaultTransferMode()
	pauseUnmatched := true
	if m.Store != nil {
		if st, err := m.Store.GetRuntimeSettings(ctx); err == nil {
			if st.DownloadDirs != nil {
				roots = st.DownloadDirs
			}
			if mode, ok := config.NormalizeTransferMode(st.TransferMode); ok {
				transferMode = mode
			}
			pauseUnmatched = st.PauseUnmatchedScrape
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
					parsed, genericOnly := audio.ParseBookDirWithParent(baseNoExt, "")
					singleFileBooks = append(singleFileBooks, discoveredBookDir{
						srcDir:            filepath.Clean(path),
						downloadRoot:      root,
						dirName:           baseNoExt,
						displayName:       baseNoExt,
						audioFiles:        []string{path},
						totalSize:         st.Size(),
						latestMtimeNs:     st.ModTime().UnixNano(),
						allSettled:        settleSec == 0 || !st.ModTime().After(settleCutoff),
						parsed:            parsed,
						genericSeasonOnly: genericOnly,
						isSingleFile:      true,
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
		parentDir := filepath.Dir(acc.dir)
		parentName := ""
		displayName := dirName
		if filepath.Clean(parentDir) != filepath.Clean(acc.root) {
			parentName = filepath.Base(parentDir)
			if audio.IsGenericSeasonDirName(dirName) {
				displayName = parentName + " / " + dirName
			}
		}
		parsed, genericOnly := audio.ParseBookDirWithParent(dirName, parentName)
		settled := !acc.hasTempFile && (settleSec == 0 || !acc.latestTime.After(settleCutoff))
		candidates = append(candidates, discoveredBookDir{
			srcDir:            filepath.Clean(acc.dir),
			downloadRoot:      acc.root,
			dirName:           dirName,
			displayName:       displayName,
			audioFiles:        acc.audioFiles,
			totalSize:         acc.totalSize,
			latestMtimeNs:     acc.latestMtimeNs,
			allSettled:        settled,
			parsed:            parsed,
			genericSeasonOnly: genericOnly,
		})
	}
	candidates = append(candidates, singleFileBooks...)
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].srcDir < candidates[j].srcDir
	})
	return candidates, settleSec, transferMode, pauseUnmatched, len(roots)
}

func (m *Manager) discoverDownloadBooks(ctx context.Context, settleSec int) discoverResult {
	candidates, resolvedSettle, transferMode, pauseUnmatched, _ := m.scanDownloadCandidates(ctx, settleSec)
	res := discoverResult{
		transferMode:   transferMode,
		pauseUnmatched: pauseUnmatched,
		settleSec:      resolvedSettle,
	}

	reviewsBySrc := make(map[string]db.DownloadReview)
	if m.Store != nil {
		if reviews, err := m.Store.ListDownloadReviews(ctx, ""); err == nil {
			candSet := make(map[string]bool, len(candidates))
			for _, c := range candidates {
				candSet[c.srcDir] = true
			}
			for _, rev := range reviews {
				if !candSet[rev.SrcDir] {
					if _, statErr := os.Stat(rev.SrcDir); os.IsNotExist(statErr) {
						_ = m.Store.DeleteDownloadReview(ctx, rev.SrcDir)
						continue
					}
				}
				reviewsBySrc[rev.SrcDir] = rev
			}
		}
	}

	for _, cand := range candidates {
		if transferMode == config.TransferModeCopy && m.Store != nil {
			done, err := m.Store.IsDownloadProcessed(ctx, cand.srcDir, len(cand.audioFiles), cand.totalSize, cand.latestMtimeNs)
			if err == nil && done {
				res.skippedProcessed++
				continue
			}
		}

		if rev, ok := reviewsBySrc[cand.srcDir]; ok &&
			rev.FileCount == len(cand.audioFiles) &&
			rev.TotalSize == cand.totalSize &&
			rev.LatestMtimeNs == cand.latestMtimeNs {
			guessTitle := rev.GuessTitle
			if guessTitle == "" {
				guessTitle = cand.parsed.Title
			}
			guessAuthor := rev.GuessAuthor
			if guessAuthor == "" {
				guessAuthor = cand.parsed.Author
			}
			guessNarrator := rev.GuessNarrator
			if guessNarrator == "" {
				guessNarrator = cand.parsed.Narrator
			}
			item := DownloadReviewItem{
				SrcDir:        cand.srcDir,
				DirName:       cand.dirName,
				DisplayName:   cand.displayName,
				DownloadRoot:  cand.downloadRoot,
				EpisodeCount:  len(cand.audioFiles),
				TotalSize:     cand.totalSize,
				GuessTitle:    guessTitle,
				GuessAuthor:   guessAuthor,
				GuessNarrator: guessNarrator,
				Status:        rev.Status,
				Reason:        rev.Reason,
				IsSingleFile:  cand.isSingleFile,
				Settling:      !cand.allSettled,
				UpdatedAt:     rev.UpdatedAt,
			}
			if rev.Status == "ignored" {
				res.ignoredItems = append(res.ignoredItems, item)
			} else {
				res.reviewItems = append(res.reviewItems, item)
			}
			continue
		}

		res.pending = append(res.pending, cand)
	}
	return res
}

// PreviewDownloadsDetailed lists pending, review-paused, and ignored audiobook folders in configured download directories.
func (m *Manager) PreviewDownloadsDetailed(ctx context.Context) (DownloadPreviewResult, error) {
	disc := m.discoverDownloadBooks(ctx, -1)
	items := make([]DownloadBookPreview, 0, len(disc.pending))
	for _, c := range disc.pending {
		items = append(items, DownloadBookPreview{
			SrcDir:        c.srcDir,
			DirName:       c.dirName,
			DisplayName:   c.displayName,
			DownloadRoot:  c.downloadRoot,
			EpisodeCount:  len(c.audioFiles),
			TotalSize:     c.totalSize,
			GuessTitle:    c.parsed.Title,
			GuessAuthor:   c.parsed.Author,
			GuessNarrator: c.parsed.Narrator,
			Settling:      !c.allSettled,
		})
	}
	if disc.reviewItems == nil {
		disc.reviewItems = []DownloadReviewItem{}
	}
	if disc.ignoredItems == nil {
		disc.ignoredItems = []DownloadReviewItem{}
	}
	return DownloadPreviewResult{
		Items:                 items,
		ReviewItems:           disc.reviewItems,
		IgnoredItems:          disc.ignoredItems,
		SkippedProcessedCount: disc.skippedProcessed,
		TransferMode:          disc.transferMode,
		DirSettleSec:          disc.settleSec,
		PauseUnmatchedScrape:  disc.pauseUnmatched,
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

	disc := m.discoverDownloadBooks(ctx, -1)
	sum.Skipped = disc.skippedProcessed

	m.updateProgress(func(p *DownloadProcessProgress) {
		p.Phase = "processing"
		p.Total = len(disc.pending)
		p.Skipped = sum.Skipped
	})

	for _, cand := range disc.pending {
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

		outcome, err := m.processOneDownloadBook(ctx, sc, cand, disc.transferMode, disc.pauseUnmatched)
		sum.Processed++
		if err != nil {
			sum.Failed++
		} else {
			switch outcome {
			case processOutcomeMatched:
				sum.Matched++
			case processOutcomePaused:
				sum.Paused++
			default:
				sum.Unmatched++
			}
		}

		m.updateProgress(func(p *DownloadProcessProgress) {
			p.Processed = sum.Processed
			p.Matched = sum.Matched
			p.Unmatched = sum.Unmatched
			p.Paused = sum.Paused
			p.Failed = sum.Failed
		})
	}

	m.updateProgress(func(p *DownloadProcessProgress) {
		p.Phase = "finalizing"
	})
	return sum, nil
}

type processOutcome int

const (
	processOutcomeUnmatched processOutcome = iota
	processOutcomeMatched
	processOutcomePaused
)

type preparedEpEntry struct {
	srcPath string
	parsed  audio.ParsedEpisode
	meta    audio.AudioMeta
	size    int64
}

type preparedBookData struct {
	entries         []preparedEpEntry
	title           string
	subtitle        string
	author          string
	narrator        string
	series          string
	seriesSeq       string
	year            int
	genre           string
	description     string
	localCoverBytes []byte
}

func prepareDownloadBookData(cand discoveredBookDir) preparedBookData {
	entries := make([]preparedEpEntry, 0, len(cand.audioFiles))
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
		meta := audio.ProbeAudioFile(srcPath, i == 0)
		var sz int64
		if st, err := os.Stat(srcPath); err == nil {
			sz = st.Size()
		}
		entries = append(entries, preparedEpEntry{
			srcPath: srcPath,
			parsed:  pe,
			meta:    meta,
			size:    sz,
		})
	}

	title := cand.parsed.Title
	author := cand.parsed.Author
	narrator := cand.parsed.Narrator
	year := 0
	genre := ""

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

	var localCoverBytes []byte
	if !cand.isSingleFile {
		localCoverBytes = readLocalCoverInDir(cand.srcDir)
	}
	if len(localCoverBytes) == 0 && len(entries) > 0 && len(entries[0].meta.CoverBytes) > 0 {
		localCoverBytes = entries[0].meta.CoverBytes
	}

	return preparedBookData{
		entries:         entries,
		title:           title,
		author:          author,
		narrator:        narrator,
		year:            year,
		genre:           genre,
		localCoverBytes: localCoverBytes,
	}
}

func (m *Manager) processOneDownloadBook(ctx context.Context, sc *scraper.Coordinator, cand discoveredBookDir, transferMode string, pauseUnmatched bool) (processOutcome, error) {
	prep := prepareDownloadBookData(cand)

	if cand.genericSeasonOnly && pauseUnmatched {
		reason := "目录名为通用分季/分部名称，缺少主书名，请人工确认"
		m.pauseForReview(ctx, cand, prep.title, prep.author, prep.narrator, reason)
		return processOutcomePaused, nil
	}

	scrapeStatus := "unmatched"
	scrapeSource := "local"
	scrapeConf := 0
	var coverBytes []byte

	if sc != nil {
		res := sc.AutoMatch(ctx, prep.title, prep.author, prep.narrator)
		if res.Matched {
			scrapeStatus = "matched"
			scrapeSource = res.Candidate.Source
			scrapeConf = res.Candidate.Confidence
			if res.Candidate.Title != "" {
				prep.title = res.Candidate.Title
			}
			if res.Candidate.Subtitle != "" {
				prep.subtitle = res.Candidate.Subtitle
			}
			if res.Candidate.Author != "" {
				prep.author = res.Candidate.Author
			}
			if res.Candidate.Narrator != "" {
				prep.narrator = res.Candidate.Narrator
			}
			if res.Candidate.Series != "" {
				prep.series = res.Candidate.Series
			}
			if res.Candidate.Year > 0 {
				prep.year = res.Candidate.Year
			}
			if res.Candidate.Genre != "" {
				prep.genre = res.Candidate.Genre
			}
			if res.Candidate.Description != "" {
				prep.description = res.Candidate.Description
			}
			if len(res.CoverBytes) > 0 {
				coverBytes = res.CoverBytes
			}
		}
	}

	if scrapeStatus != "matched" && pauseUnmatched {
		reason := "未匹配到在线元数据，已暂停归档等待人工确认"
		m.pauseForReview(ctx, cand, prep.title, prep.author, prep.narrator, reason)
		return processOutcomePaused, nil
	}

	if len(coverBytes) == 0 && len(prep.localCoverBytes) > 0 {
		coverBytes = prep.localCoverBytes
	}

	if _, err := m.archiveDownloadBook(ctx, cand, prep, coverBytes, scrapeStatus, scrapeSource, scrapeConf, transferMode, "归档成功"); err != nil {
		return processOutcomeUnmatched, err
	}
	if scrapeStatus == "matched" {
		return processOutcomeMatched, nil
	}
	return processOutcomeUnmatched, nil
}

func (m *Manager) pauseForReview(ctx context.Context, cand discoveredBookDir, title, author, narrator, reason string) {
	if m.Store != nil {
		_ = m.Store.UpsertDownloadReview(ctx, db.DownloadReview{
			SrcDir:        cand.srcDir,
			DirName:       cand.dirName,
			DownloadRoot:  cand.downloadRoot,
			FileCount:     len(cand.audioFiles),
			TotalSize:     cand.totalSize,
			LatestMtimeNs: cand.latestMtimeNs,
			Status:        "pending",
			Reason:        reason,
			GuessTitle:    title,
			GuessAuthor:   author,
			GuessNarrator: narrator,
			IsSingleFile:  cand.isSingleFile,
		})
	}
	m.logScrapeResult(ctx, cand, "needs_review", "local", 0, title, author, narrator, "", reason)
}

func buildBookRelDir(narrator, author, title string) string {
	group := ""
	if n := strings.TrimSpace(narrator); n != "" && n != "未知演播者" {
		group = n
	} else if a := strings.TrimSpace(author); a != "" && a != "未知作者" {
		group = a
	} else {
		group = "未知演播者"
	}
	safeGroup := audio.SanitizePathSegment(group, "未知演播者")
	safeTitle := audio.SanitizePathSegment(title, "未命名有声书")
	return filepath.ToSlash(filepath.Join(safeGroup, safeTitle))
}

func (m *Manager) archiveDownloadBook(
	ctx context.Context,
	cand discoveredBookDir,
	prep preparedBookData,
	coverBytes []byte,
	scrapeStatus, scrapeSource string,
	scrapeConf int,
	transferMode, logMsg string,
) (*db.Book, error) {
	title := strings.TrimSpace(prep.title)
	if title == "" {
		title = cand.dirName
	}
	author := strings.TrimSpace(prep.author)
	if author == "" {
		author = "未知作者"
	}
	narrator := strings.TrimSpace(prep.narrator)

	relDirSlash := buildBookRelDir(narrator, author, title)
	targetDir := filepath.Join(m.Cfg.BookDir, filepath.FromSlash(relDirSlash))

	stageDir := UniqueDir(filepath.Join(m.Cfg.BookDir, ".staging-"+db.StableID("stage", relDirSlash)))
	if err := os.MkdirAll(stageDir, 0o777); err != nil {
		m.logScrapeResult(ctx, cand, "failed", scrapeSource, scrapeConf, title, author, narrator, targetDir, err.Error())
		return nil, err
	}

	type movedFilePair struct {
		src string
		dst string
	}
	movedPairs := make([]movedFilePair, 0, len(prep.entries))
	rollbackStage := func() {
		if transferMode != config.TransferModeCopy {
			for i := len(movedPairs) - 1; i >= 0; i-- {
				p := movedPairs[i]
				_ = MoveFileSafe(p.dst, p.src)
			}
		}
		_ = os.RemoveAll(stageDir)
	}

	totalEps := len(prep.entries)
	type stagedEp struct {
		fileName string
		ent      preparedEpEntry
		ext      string
	}
	stagedEps := make([]stagedEp, 0, totalEps)
	for i, ent := range prep.entries {
		ext := strings.ToLower(filepath.Ext(ent.srcPath))
		newName := audio.FormatEpisodeFileName(i+1, totalEps, ent.parsed.CleanTitle, ext)
		dstPath := filepath.Join(stageDir, newName)

		var xferErr error
		if transferMode == config.TransferModeCopy {
			xferErr = CopyFileSafe(ent.srcPath, dstPath)
		} else {
			xferErr = MoveFileSafe(ent.srcPath, dstPath)
		}
		if xferErr != nil {
			rollbackStage()
			m.logScrapeResult(ctx, cand, "failed", scrapeSource, scrapeConf, title, author, narrator, targetDir, xferErr.Error())
			return nil, xferErr
		}
		if transferMode != config.TransferModeCopy {
			movedPairs = append(movedPairs, movedFilePair{src: ent.srcPath, dst: dstPath})
		}
		stagedEps = append(stagedEps, stagedEp{fileName: newName, ent: ent, ext: ext})
	}

	if len(coverBytes) > 0 {
		_ = writeBookCoverToDir(stageDir, coverBytes)
	}

	m.bookDirMu.Lock()
	var existingBook *db.Book
	var existingEps []db.Episode
	if m.Store != nil {
		if eb, gErr := m.Store.GetBookByRelDir(ctx, relDirSlash); gErr == nil && eb != nil {
			existingBook = eb
			if eb.Status == "active" {
				existingEps, _, _ = m.Store.ListEpisodes(ctx, eb.ID, db.EpisodeQuery{Order: "asc"})
			}
		}
	}

	bookID := db.StableID("book", relDirSlash)
	if existingBook != nil && existingBook.Status == "active" {
		bookID = existingBook.ID
	}

	dbEpisodes := make([]db.Episode, 0, totalEps)
	for i, se := range stagedEps {
		epRelPath := filepath.ToSlash(filepath.Join(relDirSlash, se.fileName))
		dbEpisodes = append(dbEpisodes, db.Episode{
			ID:          db.StableID("ep", epRelPath),
			BookID:      bookID,
			IndexNum:    i + 1,
			Title:       se.ent.parsed.CleanTitle,
			FileName:    se.fileName,
			RelPath:     epRelPath,
			Duration:    se.ent.meta.DurationSec,
			BitRate:     se.ent.meta.BitRate,
			SampleRate:  se.ent.meta.SampleRate,
			Channels:    se.ent.meta.Channels,
			Size:        se.ent.size,
			Suffix:      strings.TrimPrefix(se.ext, "."),
			ContentType: audio.ContentTypeForExt(se.ext),
		})
	}

	book := db.Book{
		ID:               bookID,
		Title:            title,
		Subtitle:         prep.subtitle,
		Author:           author,
		Narrator:         narrator,
		Series:           prep.series,
		SeriesSeq:        prep.seriesSeq,
		Year:             prep.year,
		Genre:            prep.genre,
		Description:      prep.description,
		Language:         "zh-CN",
		RelDir:           relDirSlash,
		OriginalRelDir:   relDirSlash,
		ScrapeStatus:     scrapeStatus,
		ScrapeSource:     scrapeSource,
		ScrapeConfidence: scrapeConf,
		Status:           "active",
	}
	if existingBook != nil && existingBook.Status == "active" {
		book.SkipIntroSec = existingBook.SkipIntroSec
		book.SkipOutroSec = existingBook.SkipOutroSec
	}

	if err := writeBookMetadata(stageDir, book); err != nil {
		m.bookDirMu.Unlock()
		rollbackStage()
		m.logScrapeResult(ctx, cand, "failed", scrapeSource, scrapeConf, title, author, narrator, targetDir, err.Error())
		return nil, err
	}

	var backupTrashAbs string
	movedOld := false
	if _, statErr := os.Lstat(targetDir); statErr == nil {
		if existingBook != nil {
			backupTrashAbs = UniqueDir(filepath.Join(m.Cfg.TrashDir(), fmt.Sprintf("replaced-%s-%d", existingBook.ID, time.Now().Unix())))
		} else {
			backupTrashAbs = UniqueDir(filepath.Join(m.Cfg.TrashDir(), fmt.Sprintf("replaced-untracked-%d", time.Now().Unix())))
		}
		var bErr error
		movedOld, bErr = movePathToTrashBackup(targetDir, backupTrashAbs)
		if bErr != nil {
			m.bookDirMu.Unlock()
			rollbackStage()
			m.logScrapeResult(ctx, cand, "failed", scrapeSource, scrapeConf, title, author, narrator, targetDir, bErr.Error())
			return nil, bErr
		}
	}

	if err := os.MkdirAll(filepath.Dir(targetDir), 0o777); err != nil {
		if movedOld {
			_ = restorePathFromTrashBackup(backupTrashAbs, targetDir)
		}
		m.bookDirMu.Unlock()
		rollbackStage()
		m.logScrapeResult(ctx, cand, "failed", scrapeSource, scrapeConf, title, author, narrator, targetDir, err.Error())
		return nil, err
	}
	if err := MoveDirSafe(stageDir, targetDir); err != nil {
		if movedOld {
			_ = restorePathFromTrashBackup(backupTrashAbs, targetDir)
		}
		m.bookDirMu.Unlock()
		rollbackStage()
		m.logScrapeResult(ctx, cand, "failed", scrapeSource, scrapeConf, title, author, narrator, targetDir, err.Error())
		return nil, err
	}

	if len(coverBytes) > 0 && m.Media != nil {
		if cid, _, cErr := m.Media.SaveBookCover(bookID, coverBytes); cErr == nil {
			book.CoverArtID = cid
		}
	}

	if m.Store != nil {
		var snapshotBookID string
		if existingBook != nil && existingBook.Status == "active" && movedOld {
			trashRel, _ := filepath.Rel(m.Cfg.BookDir, backupTrashAbs)
			trashRelSlash := filepath.ToSlash(trashRel)
			snapshotBook := *existingBook
			snapshotBook.ID = db.StableID("trash", trashRelSlash)
			snapshotBook.RelDir = trashRelSlash
			snapshotBook.OriginalRelDir = relDirSlash
			snapshotBook.Status = "trashed"
			snapshotBook.TrashedAt = time.Now().Unix()

			snapshotEps := make([]db.Episode, 0, len(existingEps))
			for _, ep := range existingEps {
				epCopy := ep
				epCopy.BookID = snapshotBook.ID
				epCopy.RelPath = filepath.ToSlash(filepath.Join(trashRelSlash, ep.FileName))
				epCopy.ID = db.StableID("ep", epCopy.RelPath)
				snapshotEps = append(snapshotEps, epCopy)
			}
			if sErr := m.Store.SaveTrashedBookSnapshot(ctx, snapshotBook, snapshotEps); sErr == nil {
				snapshotBookID = snapshotBook.ID
			}
		} else if existingBook != nil && existingBook.Status != "active" {
			trashRelSlash := filepath.ToSlash(filepath.Join(".trash", fmt.Sprintf("replaced-%s-%d", existingBook.ID, time.Now().Unix())))
			if movedOld {
				if r, rErr := filepath.Rel(m.Cfg.BookDir, backupTrashAbs); rErr == nil {
					trashRelSlash = filepath.ToSlash(r)
				}
			}
			origRel := existingBook.OriginalRelDir
			if origRel == "" {
				origRel = relDirSlash
			}
			_ = m.Store.SetBookTrashed(ctx, existingBook.ID, trashRelSlash, origRel)
		}

		if err := m.Store.UpsertBookWithEpisodes(ctx, book, dbEpisodes); err != nil {
			if snapshotBookID != "" {
				_ = m.Store.DeleteBookHard(ctx, snapshotBookID)
			}
			_ = MoveDirSafe(targetDir, stageDir)
			if movedOld {
				_ = restorePathFromTrashBackup(backupTrashAbs, targetDir)
			}
			m.bookDirMu.Unlock()
			rollbackStage()
			m.logScrapeResult(ctx, cand, "failed", scrapeSource, scrapeConf, title, author, narrator, targetDir, err.Error())
			return nil, err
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
		_ = m.Store.DeleteDownloadReview(ctx, cand.srcDir)
	}
	m.bookDirMu.Unlock()

	if transferMode == config.TransferModeMove && !cand.isSingleFile {
		cleanDownloadJunkAndEmptyDir(cand.srcDir, cand.downloadRoot)
	}

	finalLogMsg := logMsg
	if movedOld {
		finalLogMsg += "（已覆盖同名目录，旧版已移入回收站）"
	}
	m.logScrapeResult(ctx, cand, scrapeStatus, scrapeSource, scrapeConf, title, author, narrator, targetDir, finalLogMsg)
	if m.Store != nil {
		if saved, gErr := m.Store.GetBookByID(ctx, bookID); gErr == nil && saved != nil {
			return saved, nil
		}
	}
	return &book, nil
}

func (m *Manager) findDownloadCandidate(ctx context.Context, srcDir string) (discoveredBookDir, string, error) {
	cleanSrc := filepath.Clean(strings.TrimSpace(srcDir))
	if cleanSrc == "" || cleanSrc == "." {
		return discoveredBookDir{}, "", fmt.Errorf("源目录路径不能为空")
	}
	normSrc := normalizePathForCompare(cleanSrc)

	roots := m.EffectiveDownloadDirs(ctx)
	allowed := false
	for _, root := range roots {
		normRoot := normalizePathForCompare(root)
		if normRoot != "" && normSrc != normRoot && pathContainsOrEqual(normRoot, normSrc) {
			allowed = true
			break
		}
	}
	if !allowed {
		return discoveredBookDir{}, "", fmt.Errorf("源路径不在配置的下载监控目录范围内")
	}

	candidates, _, transferMode, _, _ := m.scanDownloadCandidates(ctx, 0)
	for _, c := range candidates {
		if normalizePathForCompare(c.srcDir) == normSrc {
			return c, transferMode, nil
		}
	}
	return discoveredBookDir{}, "", fmt.Errorf("未找到待处理的音频目录或目录中无有效音频文件")
}

// ResolveDownloadWithCandidate manually matches a pending/ignored download directory to a scraper candidate and archives it.
func (m *Manager) ResolveDownloadWithCandidate(ctx context.Context, srcDir string, cand scraper.BookCandidate, sc *scraper.Coordinator) (*db.Book, error) {
	if !m.organizeMu.TryLock() {
		return nil, fmt.Errorf("整理任务正在运行中，请稍后再试")
	}
	defer m.organizeMu.Unlock()

	target, transferMode, err := m.findDownloadCandidate(ctx, srcDir)
	if err != nil {
		return nil, err
	}
	prep := prepareDownloadBookData(target)
	if strings.TrimSpace(cand.Title) != "" {
		prep.title = strings.TrimSpace(cand.Title)
	}
	if strings.TrimSpace(cand.Subtitle) != "" {
		prep.subtitle = strings.TrimSpace(cand.Subtitle)
	}
	if strings.TrimSpace(cand.Author) != "" {
		prep.author = strings.TrimSpace(cand.Author)
	}
	if strings.TrimSpace(cand.Narrator) != "" {
		prep.narrator = strings.TrimSpace(cand.Narrator)
	}
	if strings.TrimSpace(cand.Series) != "" {
		prep.series = strings.TrimSpace(cand.Series)
	}
	if cand.Year > 0 {
		prep.year = cand.Year
	}
	if strings.TrimSpace(cand.Genre) != "" {
		prep.genre = strings.TrimSpace(cand.Genre)
	}
	if strings.TrimSpace(cand.Description) != "" {
		prep.description = strings.TrimSpace(cand.Description)
	}

	coverBytes := prep.localCoverBytes
	if strings.TrimSpace(cand.CoverURL) != "" && sc != nil {
		if img, dlErr := sc.DownloadCover(ctx, cand.CoverURL); dlErr == nil && len(img) > 0 {
			coverBytes = img
		}
	}

	source := strings.TrimSpace(cand.Source)
	if source == "" {
		source = "manual"
	}
	return m.archiveDownloadBook(ctx, target, prep, coverBytes, "matched", source, cand.Confidence, transferMode, "人工匹配归档成功")
}

// ResolveDownloadManual archives a pending/ignored download directory using manually supplied metadata.
func (m *Manager) ResolveDownloadManual(ctx context.Context, srcDir string, in ManualArchiveInput) (*db.Book, error) {
	if strings.TrimSpace(in.Title) == "" {
		return nil, fmt.Errorf("书名不能为空")
	}
	if !m.organizeMu.TryLock() {
		return nil, fmt.Errorf("整理任务正在运行中，请稍后再试")
	}
	defer m.organizeMu.Unlock()

	target, transferMode, err := m.findDownloadCandidate(ctx, srcDir)
	if err != nil {
		return nil, err
	}
	prep := prepareDownloadBookData(target)
	prep.title = strings.TrimSpace(in.Title)
	prep.subtitle = strings.TrimSpace(in.Subtitle)
	prep.author = strings.TrimSpace(in.Author)
	prep.narrator = strings.TrimSpace(in.Narrator)
	prep.series = strings.TrimSpace(in.Series)
	prep.seriesSeq = strings.TrimSpace(in.SeriesSeq)
	if in.Year > 0 {
		prep.year = in.Year
	}
	prep.genre = strings.TrimSpace(in.Genre)
	prep.description = strings.TrimSpace(in.Description)

	return m.archiveDownloadBook(ctx, target, prep, prep.localCoverBytes, "manual", "manual", 100, transferMode, "手工填写归档成功")
}

// SetDownloadIgnored marks or unmarks a download directory as ignored.
func (m *Manager) SetDownloadIgnored(ctx context.Context, srcDir string, ignored bool) error {
	if m.Store == nil {
		return nil
	}
	if !ignored {
		cleanSrc := filepath.Clean(strings.TrimSpace(srcDir))
		if err := m.Store.DeleteDownloadReview(ctx, cleanSrc); err != nil {
			return err
		}
		if cleanSrc != srcDir {
			return m.Store.DeleteDownloadReview(ctx, srcDir)
		}
		return nil
	}

	target, _, err := m.findDownloadCandidate(ctx, srcDir)
	if err != nil {
		return err
	}
	prep := prepareDownloadBookData(target)
	return m.Store.UpsertDownloadReview(ctx, db.DownloadReview{
		SrcDir:        target.srcDir,
		DirName:       target.dirName,
		DownloadRoot:  target.downloadRoot,
		FileCount:     len(target.audioFiles),
		TotalSize:     target.totalSize,
		LatestMtimeNs: target.latestMtimeNs,
		Status:        "ignored",
		Reason:        "已手动忽略",
		GuessTitle:    prep.title,
		GuessAuthor:   prep.author,
		GuessNarrator: prep.narrator,
		IsSingleFile:  target.isSingleFile,
	})
}

// RetryPendingDownloadReviews clears all pending review records so they can be re-scraped on the next run.
func (m *Manager) RetryPendingDownloadReviews(ctx context.Context) (int64, error) {
	if m.Store == nil {
		return 0, nil
	}
	return m.Store.ClearPendingDownloadReviews(ctx)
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
	ext := media.DetectCoverExt(data)
	targetName := "cover" + ext
	dst := filepath.Join(dir, targetName)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o666); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	for _, oldName := range []string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "cover.gif"} {
		if oldName != targetName {
			_ = os.Remove(filepath.Join(dir, oldName))
		}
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

// BookMetadataUpdate carries manual metadata edits for an existing audiobook.
type BookMetadataUpdate struct {
	Title        string `json:"title"`
	Subtitle     string `json:"subtitle"`
	Author       string `json:"author"`
	Narrator     string `json:"narrator"`
	Series       string `json:"series"`
	SeriesSeq    string `json:"seriesSeq"`
	Year         int    `json:"year"`
	Genre        string `json:"genre"`
	Description  string `json:"description"`
	SkipIntroSec *int   `json:"skipIntroSec"`
	SkipOutroSec *int   `json:"skipOutroSec"`
	RenameDir    bool   `json:"renameDir"`
}

// RelocateBookDir moves an existing active book folder on disk to match its current Narrator(or Author)/Title and updates DB paths without changing IDs.
func (m *Manager) RelocateBookDir(ctx context.Context, bookID string) (*db.Book, error) {
	m.bookDirMu.Lock()
	defer m.bookDirMu.Unlock()
	return m.relocateBookDirLocked(ctx, bookID)
}

func (m *Manager) relocateBookDirLocked(ctx context.Context, bookID string) (*db.Book, error) {
	book, err := m.Store.GetBookByID(ctx, bookID)
	if err != nil {
		return nil, err
	}
	if book == nil {
		return nil, ErrBookNotFound
	}
	if book.Status != "active" {
		return nil, fmt.Errorf("仅支持对书库中的正常书籍重命名目录")
	}

	desiredRel := buildBookRelDir(book.Narrator, book.Author, book.Title)
	if desiredRel == book.RelDir {
		return book, nil
	}

	bookRootNorm := normalizePathForCompare(m.Cfg.BookDir)
	srcAbs := filepath.Join(m.Cfg.BookDir, filepath.FromSlash(book.RelDir))
	srcNorm := normalizePathForCompare(srcAbs)
	if !pathContainsOrEqual(bookRootNorm, srcNorm) || srcNorm == bookRootNorm {
		return nil, fmt.Errorf("原书籍目录路径异常")
	}
	if st, err := os.Stat(srcAbs); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("原书籍磁盘目录不存在，请先重扫书库")
	}

	desiredAbs := filepath.Join(m.Cfg.BookDir, filepath.FromSlash(desiredRel))
	isCaseOnly := strings.EqualFold(filepath.Clean(srcAbs), filepath.Clean(desiredAbs))

	var conflictBook *db.Book
	if !isCaseOnly && m.Store != nil {
		if cb, cErr := m.Store.GetBookByRelDir(ctx, desiredRel); cErr == nil && cb != nil && cb.ID != book.ID {
			conflictBook = cb
		}
	}

	var backupTrashAbs string
	if conflictBook != nil {
		backupTrashAbs = UniqueDir(filepath.Join(m.Cfg.TrashDir(), conflictBook.ID))
	} else {
		backupTrashAbs = UniqueDir(filepath.Join(m.Cfg.TrashDir(), fmt.Sprintf("replaced-untracked-%d", time.Now().Unix())))
	}
	movedOld := false
	dstAbs := desiredAbs

	switch {
	case isCaseOnly:
		// Case-only rename on case-insensitive filesystems needs a temporary sibling hop.
		tmpAbs := UniqueDir(srcAbs + ".renaming")
		if err := MoveDirSafe(srcAbs, tmpAbs); err != nil {
			return nil, err
		}
		if err := MoveDirSafe(tmpAbs, dstAbs); err != nil {
			_ = MoveDirSafe(tmpAbs, srcAbs)
			return nil, err
		}
	case pathContainsOrEqual(srcAbs, desiredAbs):
		// Target sits inside source (e.g. BOOK_DIR/Narrator -> BOOK_DIR/Narrator/Title): stage outside srcAbs first.
		stageAbs := UniqueDir(filepath.Join(m.Cfg.BookDir, ".relocate-"+book.ID))
		if err := MoveDirSafe(srcAbs, stageAbs); err != nil {
			return nil, err
		}
		var bErr error
		movedOld, bErr = movePathToTrashBackup(dstAbs, backupTrashAbs)
		if bErr != nil {
			_ = MoveDirSafe(stageAbs, srcAbs)
			return nil, bErr
		}
		if err := MoveDirSafe(stageAbs, dstAbs); err != nil {
			if movedOld {
				_ = restorePathFromTrashBackup(backupTrashAbs, dstAbs)
			}
			_ = MoveDirSafe(stageAbs, srcAbs)
			return nil, err
		}
	case pathContainsOrEqual(desiredAbs, srcAbs):
		// Source sits inside target (e.g. BOOK_DIR/Narrator/Title -> BOOK_DIR/Narrator): stage outside desiredAbs first.
		stageAbs := UniqueDir(filepath.Join(m.Cfg.BookDir, ".relocate-"+book.ID))
		if err := MoveDirSafe(srcAbs, stageAbs); err != nil {
			return nil, err
		}
		var bErr error
		movedOld, bErr = movePathToTrashBackup(dstAbs, backupTrashAbs)
		if bErr != nil {
			_ = MoveDirSafe(stageAbs, srcAbs)
			return nil, bErr
		}
		if err := MoveDirSafe(stageAbs, dstAbs); err != nil {
			if movedOld {
				_ = restorePathFromTrashBackup(backupTrashAbs, dstAbs)
			}
			_ = MoveDirSafe(stageAbs, srcAbs)
			return nil, err
		}
	default:
		var bErr error
		movedOld, bErr = movePathToTrashBackup(dstAbs, backupTrashAbs)
		if bErr != nil {
			return nil, bErr
		}
		if err := MoveDirSafe(srcAbs, dstAbs); err != nil {
			if movedOld {
				_ = restorePathFromTrashBackup(backupTrashAbs, dstAbs)
			}
			return nil, err
		}
	}

	finalRel, err := filepath.Rel(m.Cfg.BookDir, dstAbs)
	if err != nil {
		_ = MoveDirSafe(dstAbs, srcAbs)
		if movedOld {
			_ = restorePathFromTrashBackup(backupTrashAbs, dstAbs)
		}
		return nil, err
	}
	finalRelSlash := filepath.ToSlash(finalRel)

	eps, _, err := m.Store.ListEpisodes(ctx, book.ID, db.EpisodeQuery{Order: "asc"})
	if err != nil {
		_ = MoveDirSafe(dstAbs, srcAbs)
		if movedOld {
			_ = restorePathFromTrashBackup(backupTrashAbs, dstAbs)
		}
		return nil, err
	}
	epRelPaths := make(map[string]string, len(eps))
	for _, ep := range eps {
		epRelPaths[ep.ID] = filepath.ToSlash(filepath.Join(finalRelSlash, filepath.Base(ep.RelPath)))
	}

	if conflictBook != nil {
		conflictTrashRel := filepath.ToSlash(filepath.Join(".trash", conflictBook.ID))
		if movedOld {
			if r, rErr := filepath.Rel(m.Cfg.BookDir, backupTrashAbs); rErr == nil {
				conflictTrashRel = filepath.ToSlash(r)
			}
		}
		conflictOrigRel := conflictBook.OriginalRelDir
		if conflictOrigRel == "" {
			conflictOrigRel = desiredRel
		}
		if err := m.Store.SetBookTrashed(ctx, conflictBook.ID, conflictTrashRel, conflictOrigRel); err != nil {
			_ = MoveDirSafe(dstAbs, srcAbs)
			if movedOld {
				_ = restorePathFromTrashBackup(backupTrashAbs, dstAbs)
			}
			return nil, err
		}
	}

	if err := m.Store.RelocateBookPaths(ctx, book.ID, finalRelSlash, epRelPaths); err != nil {
		_ = MoveDirSafe(dstAbs, srcAbs)
		if movedOld {
			_ = restorePathFromTrashBackup(backupTrashAbs, dstAbs)
		}
		return nil, err
	}

	CleanupEmptyParents(filepath.Dir(srcAbs), m.Cfg.BookDir)

	updated, err := m.Store.GetBookByID(ctx, book.ID)
	if err != nil || updated == nil {
		return nil, err
	}
	_ = writeBookMetadata(dstAbs, *updated)
	return updated, nil
}

// UpdateBookMetadata applies manual metadata edits, persists metadata.json and DB under bookDirMu,
// and optionally relocates the book directory on disk.
func (m *Manager) UpdateBookMetadata(ctx context.Context, bookID string, in BookMetadataUpdate) (*db.Book, error) {
	m.bookDirMu.Lock()
	defer m.bookDirMu.Unlock()

	book, err := m.Store.GetBookByID(ctx, bookID)
	if err != nil {
		return nil, err
	}
	if book == nil {
		return nil, ErrBookNotFound
	}

	if strings.TrimSpace(in.Title) != "" {
		book.Title = strings.TrimSpace(in.Title)
	}
	book.Subtitle = strings.TrimSpace(in.Subtitle)
	book.Author = strings.TrimSpace(in.Author)
	if book.Author == "" {
		book.Author = "未知作者"
	}
	book.Narrator = strings.TrimSpace(in.Narrator)
	book.Series = strings.TrimSpace(in.Series)
	book.SeriesSeq = strings.TrimSpace(in.SeriesSeq)
	book.Year = in.Year
	book.Genre = strings.TrimSpace(in.Genre)
	book.Description = strings.TrimSpace(in.Description)
	if in.SkipIntroSec != nil && *in.SkipIntroSec >= 0 {
		book.SkipIntroSec = *in.SkipIntroSec
	}
	if in.SkipOutroSec != nil && *in.SkipOutroSec >= 0 {
		book.SkipOutroSec = *in.SkipOutroSec
	}
	book.ScrapeStatus = "manual"
	if book.ScrapeSource == "" {
		book.ScrapeSource = "manual"
	}

	bookDir := filepath.Join(m.Cfg.BookDir, filepath.FromSlash(book.RelDir))
	if err := writeBookMetadata(bookDir, *book); err != nil {
		return nil, err
	}
	if err := m.Store.UpdateBookMetadata(ctx, *book); err != nil {
		return nil, err
	}
	if in.RenameDir {
		relocated, relErr := m.relocateBookDirLocked(ctx, bookID)
		if relErr != nil {
			if relErr == ErrBookNotFound {
				return nil, relErr
			}
			return nil, &RelocateError{Err: relErr}
		}
		return relocated, nil
	}
	return m.Store.GetBookByID(ctx, bookID)
}

// UpdateBookPlaybackPrefs persists skip intro/outro settings to DB under bookDirMu and updates metadata.json best-effort.
func (m *Manager) UpdateBookPlaybackPrefs(ctx context.Context, bookID string, skipIntroSec, skipOutroSec int) (*db.Book, error) {
	if skipIntroSec < 0 {
		skipIntroSec = 0
	}
	if skipOutroSec < 0 {
		skipOutroSec = 0
	}

	m.bookDirMu.Lock()
	defer m.bookDirMu.Unlock()

	book, err := m.Store.GetBookByID(ctx, bookID)
	if err != nil {
		return nil, err
	}
	if book == nil {
		return nil, ErrBookNotFound
	}
	if err := m.Store.UpdateBookPlaybackPrefs(ctx, bookID, skipIntroSec, skipOutroSec); err != nil {
		return nil, err
	}
	updated, err := m.Store.GetBookByID(ctx, bookID)
	if err != nil || updated == nil {
		cp := *book
		cp.SkipIntroSec = skipIntroSec
		cp.SkipOutroSec = skipOutroSec
		updated = &cp
	}
	bookDir := filepath.Join(m.Cfg.BookDir, filepath.FromSlash(updated.RelDir))
	if wErr := writeBookMetadata(bookDir, *updated); wErr != nil {
		log.Printf("[library] update playback prefs: write metadata.json failed (book=%s dir=%s): %v", bookID, bookDir, wErr)
	}
	return updated, nil
}

// ApplyBookScrape applies a manually selected scraper candidate to an existing book and updates metadata.json + cover, optionally renaming its disk folder.
func (m *Manager) ApplyBookScrape(ctx context.Context, bookID string, cand scraper.BookCandidate, sc *scraper.Coordinator, renameDir bool) (*db.Book, error) {
	existing, err := m.Store.GetBookByID(ctx, bookID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrBookNotFound
	}

	// Download cover outside bookDirMu so slow network IO never blocks local book mutations.
	var downloadedCover []byte
	if cand.CoverURL != "" && sc != nil {
		if img, dlErr := sc.DownloadCover(ctx, cand.CoverURL); dlErr == nil && len(img) > 0 {
			downloadedCover = img
		}
	}

	m.bookDirMu.Lock()
	defer m.bookDirMu.Unlock()

	book, err := m.Store.GetBookByID(ctx, bookID)
	if err != nil {
		return nil, err
	}
	if book == nil {
		return nil, ErrBookNotFound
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
	if len(downloadedCover) > 0 {
		_ = writeBookCoverToDir(bookDir, downloadedCover)
		if m.Media != nil {
			if cid, _, cErr := m.Media.SaveBookCover(book.ID, downloadedCover); cErr == nil {
				book.CoverArtID = cid
			}
		}
	}

	if err := writeBookMetadata(bookDir, *book); err != nil {
		return nil, err
	}
	if err := m.Store.UpdateBookMetadata(ctx, *book); err != nil {
		return nil, err
	}
	if renameDir {
		relocated, relErr := m.relocateBookDirLocked(ctx, bookID)
		if relErr != nil {
			if relErr == ErrBookNotFound {
				return nil, relErr
			}
			return nil, &RelocateError{Err: relErr}
		}
		return relocated, nil
	}
	return m.Store.GetBookByID(ctx, bookID)
}

// UpdateBookCover saves a user-uploaded cover image to the book directory and cover cache under bookDirMu.
func (m *Manager) UpdateBookCover(ctx context.Context, bookID string, coverBytes []byte) (*db.Book, error) {
	if !scraper.IsValidImageBytes(coverBytes) {
		return nil, fmt.Errorf("无效的图片格式，请上传 JPG/PNG/WebP/GIF")
	}

	m.bookDirMu.Lock()
	defer m.bookDirMu.Unlock()

	book, err := m.Store.GetBookByID(ctx, bookID)
	if err != nil {
		return nil, err
	}
	if book == nil {
		return nil, ErrBookNotFound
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
