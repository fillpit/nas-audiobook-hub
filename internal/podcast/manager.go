package podcast

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"nas-audiobook-hub/internal/audio"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/netutil"
)

const (
	userAgentValue       = "StoryHub/1.0 (+https://github.com/fillpit/nas-audiobook-hub)"
	maxWorkerConcurrency = 5
	feedFetchTimeout     = 60 * time.Second
	coverFetchTimeout    = 20 * time.Second
	episodeDlTimeout     = 30 * time.Minute
	maxFeedBytes         = 64 * 1024 * 1024
	maxCoverBytes        = 10 * 1024 * 1024
	maxRemoteAudioBytes  = 512 * 1024 * 1024
	podcastRespHdrWait   = 30 * time.Second
)

// Option configures a podcast Manager created by NewManager.
type Option func(*Manager)

// WithTransportPool injects a shared netutil.TransportPool that is not closed when Manager.Close runs.
func WithTransportPool(pool *netutil.TransportPool) Option {
	return func(m *Manager) {
		if pool != nil {
			m.pool = pool
			m.ownsPool = false
		}
	}
}

// WithWorkers overrides the number of background download worker goroutines (0 disables workers).
func WithWorkers(n int) Option {
	return func(m *Manager) {
		if n < 0 {
			n = 0
		}
		if n > maxWorkerConcurrency {
			n = maxWorkerConcurrency
		}
		m.workerCount = n
	}
}

type SubscribeRequest struct {
	FeedURL              string `json:"feedUrl"`
	AutoDownload         *bool  `json:"autoDownload"`
	InitialDownloadCount int    `json:"initialDownloadCount"` // -1=all, 0=none, >0=latest N
	InitialUnplayedCount *int   `json:"initialUnplayedCount,omitempty"` // <0=keep all unplayed, 0=mark all finished, >0=keep latest N unplayed
	AutoDownloadLimit    int    `json:"autoDownloadLimit"`
	RetentionCount       int    `json:"retentionCount"`
	SkipIntroSec         int    `json:"skipIntroSec"`
	SkipOutroSec         int    `json:"skipOutroSec"`
	Username             string `json:"-"`
}

type FeedPreview struct {
	FeedURL      string          `json:"feedUrl"`
	Title        string          `json:"title"`
	Author       string          `json:"author"`
	Description  string          `json:"description"`
	Link         string          `json:"link,omitempty"`
	Language     string          `json:"language"`
	Category     string          `json:"category"`
	ImageURL     string          `json:"imageUrl"`
	EpisodeCount int             `json:"episodeCount"`
	AlreadyAdded bool            `json:"alreadyAdded"`
	ExistingID   string          `json:"existingId,omitempty"`
	Source       string          `json:"source,omitempty"`
	SourceLabel  string          `json:"sourceLabel,omitempty"`
	Episodes     []ParsedEpisode `json:"episodes"`
}

type RefreshResult struct {
	PodcastID   string `json:"podcastId"`
	Title       string `json:"title"`
	NotModified bool   `json:"notModified"`
	NewEpisodes int    `json:"newEpisodes"`
	QueuedCount int    `json:"queuedCount"`
	Error       string `json:"error,omitempty"`
}

type RefreshAllResult struct {
	Total       int             `json:"total"`
	Refreshed   int             `json:"refreshed"`
	NewEpisodes int             `json:"newEpisodes"`
	Errors      int             `json:"errors"`
	Items       []RefreshResult `json:"items"`
}

type OPMLImportItemResult struct {
	Title   string `json:"title"`
	FeedURL string `json:"feedUrl"`
	Status  string `json:"status"` // "added" | "skipped" | "failed"
	Error   string `json:"error,omitempty"`
}

type OPMLImportResult struct {
	Total   int                    `json:"total"`
	Added   int                    `json:"added"`
	Skipped int                    `json:"skipped"`
	Failed  int                    `json:"failed"`
	Items   []OPMLImportItemResult `json:"items"`
}

type ActiveDownload struct {
	EpisodeID       string `json:"episodeId"`
	PodcastID       string `json:"podcastId"`
	PodcastTitle    string `json:"podcastTitle"`
	EpisodeTitle    string `json:"episodeTitle"`
	BytesDownloaded int64  `json:"bytesDownloaded"`
	BytesTotal      int64  `json:"bytesTotal"`
	StartedAt       int64  `json:"startedAt"`
}

type DownloadStatusSnapshot struct {
	Refreshing      bool             `json:"refreshing"`
	LastRefreshAt   int64            `json:"lastRefreshAt"`
	QueuedCount     int              `json:"queuedCount"`
	QueuedByPodcast map[string]int   `json:"queuedByPodcast"`
	ActiveDownloads []ActiveDownload `json:"activeDownloads"`
}

type Manager struct {
	Cfg     config.Config
	Store   *db.Store
	Media   *media.Manager
	BaseCtx context.Context

	mu              sync.RWMutex
	activeDownloads map[string]*ActiveDownload
	queuedSet       map[string]bool
	queueCh         chan string
	slotNotify      chan struct{}
	refreshing      bool
	lastRefreshAt   int64
	refreshMu       sync.Mutex

	cancel      context.CancelFunc
	wg          sync.WaitGroup
	closeOnce   sync.Once
	pool        *netutil.TransportPool
	ownsPool    bool
	poolMu      sync.Mutex
	workerCount int
}

func NewManager(cfg config.Config, store *db.Store, mm *media.Manager, baseCtx context.Context, opts ...Option) *Manager {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	if mm == nil {
		mm = media.NewManager(cfg)
	}
	ctx, cancel := context.WithCancel(baseCtx)
	m := &Manager{
		Cfg:             cfg,
		Store:           store,
		Media:           mm,
		BaseCtx:         ctx,
		cancel:          cancel,
		activeDownloads: make(map[string]*ActiveDownload),
		queuedSet:       make(map[string]bool),
		queueCh:         make(chan string, 4096),
		slotNotify:      make(chan struct{}, 16),
		workerCount:     maxWorkerConcurrency,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	if m.pool == nil {
		m.pool = netutil.NewTransportPool()
		m.ownsPool = true
	}
	m.initAndStartWorkers()
	return m
}

// Close cancels background download workers, waits for them to exit, and closes idle
// connections if this Manager owns its TransportPool. Close is safe to call multiple times.
func (m *Manager) Close() {
	m.closeOnce.Do(func() {
		if m.cancel != nil {
			m.cancel()
		}
		m.wg.Wait()
		if m.ownsPool && m.pool != nil {
			m.pool.CloseIdleConnections()
		}
	})
}

func (m *Manager) transportPool() *netutil.TransportPool {
	m.poolMu.Lock()
	defer m.poolMu.Unlock()
	if m.pool == nil {
		m.pool = netutil.NewTransportPool()
		m.ownsPool = true
	}
	return m.pool
}

func (m *Manager) initAndStartWorkers() {
	m.cleanPartFiles()
	if m.Store != nil {
		ctx, cancel := context.WithTimeout(m.BaseCtx, 15*time.Second)
		_, _ = m.Store.ResetStaleDownloadingEpisodes(ctx)
		queued, err := m.Store.ListPodcastEpisodesByStatus(ctx, "queued")
		cancel()
		if err == nil {
			for _, ep := range queued {
				m.pushQueue(ep.ID)
			}
		}
	}
	for i := 0; i < m.workerCount; i++ {
		m.wg.Add(1)
		go m.downloadWorker()
	}
}

func (m *Manager) cleanPartFiles() {
	root := m.Cfg.EffectivePodcastDir()
	if root == "" {
		return
	}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if strings.Contains(d.Name(), ".part.") {
			_ = os.Remove(p)
		}
		return nil
	})
}

func (m *Manager) pushQueue(epID string) {
	m.mu.Lock()
	if m.queuedSet[epID] || m.activeDownloads[epID] != nil {
		m.mu.Unlock()
		return
	}
	m.queuedSet[epID] = true
	m.mu.Unlock()

	select {
	case m.queueCh <- epID:
	default:
		// If channel is full, drop queuedSet marker so it can be retried later.
		m.mu.Lock()
		delete(m.queuedSet, epID)
		m.mu.Unlock()
	}
}

func (m *Manager) notifySlotChanged() {
	select {
	case m.slotNotify <- struct{}{}:
	default:
	}
}

func (m *Manager) maxConcurrentDownloads() int {
	if m.Store != nil {
		if st, err := m.Store.GetRuntimeSettings(m.BaseCtx); err == nil {
			if st.PodcastMaxConcurrentDownloads >= 1 && st.PodcastMaxConcurrentDownloads <= maxWorkerConcurrency {
				return st.PodcastMaxConcurrentDownloads
			}
		}
	}
	return 2
}

func (m *Manager) acquireDownloadSlot(epID string, pod *db.Podcast, ep *db.PodcastEpisode) bool {
	for {
		m.mu.Lock()
		maxConc := m.maxConcurrentDownloads()
		if len(m.activeDownloads) < maxConc {
			delete(m.queuedSet, epID)
			m.activeDownloads[epID] = &ActiveDownload{
				EpisodeID:    ep.ID,
				PodcastID:    ep.PodcastID,
				PodcastTitle: pod.Title,
				EpisodeTitle: ep.Title,
				BytesTotal:   ep.EnclosureLength,
				StartedAt:    time.Now().Unix(),
			}
			m.mu.Unlock()
			return true
		}
		m.mu.Unlock()

		select {
		case <-m.BaseCtx.Done():
			return false
		case <-m.slotNotify:
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (m *Manager) releaseDownloadSlot(epID string) {
	m.mu.Lock()
	delete(m.activeDownloads, epID)
	delete(m.queuedSet, epID)
	m.mu.Unlock()
	m.notifySlotChanged()
}

func (m *Manager) downloadWorker() {
	defer m.wg.Done()
	for {
		select {
		case <-m.BaseCtx.Done():
			return
		case epID := <-m.queueCh:
			m.processQueuedEpisode(epID)
		}
	}
}

type uaTransport struct {
	base http.RoundTripper
}

func (t *uaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	if cloned.Header.Get("User-Agent") == "" {
		cloned.Header.Set("User-Agent", userAgentValue)
	}
	return t.base.RoundTrip(cloned)
}

func (m *Manager) podcastProxyURL(ctx context.Context) string {
	if m.Store != nil {
		if st, err := m.Store.GetRuntimeSettings(ctx); err == nil {
			return strings.TrimSpace(st.PodcastProxyURL)
		}
	}
	return ""
}

// BuildHTTPClient constructs an HTTP client backed by the shared TransportPool,
// respecting runtime PodcastProxyURL settings and bypassing proxies for LAN/loopback hosts.
// If totalTimeout is 0, no overall request timeout is set (suitable for long audio streams).
func (m *Manager) BuildHTTPClient(ctx context.Context, totalTimeout time.Duration) *http.Client {
	return m.transportPool().Client(
		m.podcastProxyURL(ctx),
		podcastRespHdrWait,
		totalTimeout,
		func(rt http.RoundTripper) http.RoundTripper {
			return &uaTransport{base: rt}
		},
	)
}

// Search searches Apple Podcasts directory for keywords, or resolves pasted multi-platform podcast links/share text directly.
func (m *Manager) Search(ctx context.Context, query, country string, limit int) ([]SearchResult, error) {
	client := m.BuildHTTPClient(ctx, feedFetchTimeout)
	if extracted, ok := ExtractURLFromText(query); ok {
		res, parsed, extraResults, err := m.resolveAndFetchFeedWithExtras(ctx, extracted, "", "")
		if err != nil {
			return nil, err
		}
		primary := SearchResult{
			TrackID:           1,
			Title:             parsed.Title,
			Author:            parsed.Author,
			FeedURL:           res.FeedURL,
			ImageURL:          parsed.ImageURL,
			Genre:             parsed.Category,
			EpisodeCount:      len(parsed.Episodes),
			CollectionViewURL: parsed.Link,
			Source:            res.Platform,
			SourceLabel:       res.PlatformLabel,
			ResolvedFrom:      res.OriginalURL,
		}
		out := []SearchResult{primary}
		seen := map[string]bool{strings.ToLower(strings.TrimSpace(res.FeedURL)): true}
		for _, ex := range extraResults {
			k := strings.ToLower(strings.TrimSpace(ex.FeedURL))
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, ex)
			if len(out) >= 5 {
				break
			}
		}
		return m.annotateSearchResults(ctx, out), nil
	}
	items, err := SearchPodcastsMultiCountry(ctx, client, query, country, limit)
	if err != nil {
		return nil, err
	}
	return m.annotateSearchResults(ctx, items), nil
}

func normalizeFeedLookupKey(raw string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(raw)), "/")
}

func (m *Manager) annotateSearchResults(ctx context.Context, items []SearchResult) []SearchResult {
	if m.Store == nil || len(items) == 0 {
		return items
	}
	pods, err := m.Store.ListPodcasts(ctx, db.PodcastFilter{})
	if err != nil || len(pods) == 0 {
		return items
	}
	byFeed := make(map[string]string, len(pods)*2)
	for _, p := range pods {
		exact := strings.ToLower(strings.TrimSpace(p.FeedURL))
		if exact == "" {
			continue
		}
		byFeed[exact] = p.ID
		trimmed := normalizeFeedLookupKey(exact)
		if trimmed != "" {
			byFeed[trimmed] = p.ID
		}
	}
	for i := range items {
		exact := strings.ToLower(strings.TrimSpace(items[i].FeedURL))
		id, ok := byFeed[exact]
		if !ok {
			id, ok = byFeed[normalizeFeedLookupKey(exact)]
		}
		if ok && id != "" {
			items[i].AlreadyAdded = true
			items[i].ExistingID = id
		}
	}
	return items
}

func (m *Manager) resolveAndFetchFeedWithExtras(ctx context.Context, rawURL, etag, lastMod string) (resolved *ResolvedSource, parsed *ParsedFeed, extras []SearchResult, err error) {
	client := m.BuildHTTPClient(ctx, feedFetchTimeout)
	resolved, err = ResolveSource(ctx, client, m.podcastProxyURL(ctx), rawURL)
	if err != nil {
		return nil, nil, nil, err
	}
	extras = resolved.ExtraResults
	if resolved.ParsedFeed != nil {
		sortParsedEpisodesDesc(resolved.ParsedFeed.Episodes)
		return resolved, resolved.ParsedFeed, extras, nil
	}
	_, parsed, _, _, _, fetchErr := m.fetchRSSFeed(ctx, client, resolved.FeedURL, etag, lastMod)
	if fetchErr != nil {
		return nil, nil, nil, fetchErr
	}
	return resolved, parsed, extras, nil
}

func (m *Manager) fetchRSSFeed(ctx context.Context, client *http.Client, feedURL, etag, lastMod string) (resolvedURL string, parsed *ParsedFeed, newETag, newLastMod string, notModified bool, err error) {
	resolvedURL, err = netutil.ValidateHTTPURL(feedURL)
	if err != nil {
		return "", nil, "", "", false, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolvedURL, nil)
	if err != nil {
		return resolvedURL, nil, "", "", false, err
	}
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml;q=0.9, */*;q=0.8")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if lastMod != "" {
		req.Header.Set("If-Modified-Since", lastMod)
	}

	resp, err := client.Do(req)
	if err != nil {
		return resolvedURL, nil, "", "", false, fmt.Errorf("抓取 RSS 失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		return resolvedURL, nil, etag, lastMod, true, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resolvedURL, nil, "", "", false, fmt.Errorf("RSS 服务器返回 HTTP %d", resp.StatusCode)
	}

	parsed, err = ParseFeed(io.LimitReader(resp.Body, maxFeedBytes))
	if err != nil {
		return resolvedURL, nil, "", "", false, err
	}
	sortParsedEpisodesDesc(parsed.Episodes)

	return resolvedURL, parsed, strings.TrimSpace(resp.Header.Get("ETag")), strings.TrimSpace(resp.Header.Get("Last-Modified")), false, nil
}

func (m *Manager) resolveAndFetchFeed(ctx context.Context, rawURL, etag, lastMod string) (resolvedURL string, parsed *ParsedFeed, platform string, newETag, newLastMod string, notModified bool, err error) {
	client := m.BuildHTTPClient(ctx, feedFetchTimeout)
	res, err := ResolveSource(ctx, client, m.podcastProxyURL(ctx), rawURL)
	if err != nil {
		return "", nil, "", "", "", false, err
	}
	if res.ParsedFeed != nil {
		sortParsedEpisodesDesc(res.ParsedFeed.Episodes)
		return res.FeedURL, res.ParsedFeed, res.Platform, "", "", false, nil
	}
	resolvedURL, parsed, newETag, newLastMod, notModified, err = m.fetchRSSFeed(ctx, client, res.FeedURL, etag, lastMod)
	return resolvedURL, parsed, res.Platform, newETag, newLastMod, notModified, err
}

func sortParsedEpisodesDesc(eps []ParsedEpisode) {
	sort.SliceStable(eps, func(i, j int) bool {
		if eps[i].PublishedAt != eps[j].PublishedAt {
			return eps[i].PublishedAt > eps[j].PublishedAt
		}
		return i < j
	})
}

// PreviewFeed fetches and parses a feed URL (or any supported podcast platform link) without saving it.
func (m *Manager) PreviewFeed(ctx context.Context, rawURL string) (*FeedPreview, error) {
	resolvedURL, parsed, platform, _, _, _, err := m.resolveAndFetchFeed(ctx, rawURL, "", "")
	if err != nil {
		return nil, err
	}
	preview := &FeedPreview{
		FeedURL:      resolvedURL,
		Title:        parsed.Title,
		Author:       parsed.Author,
		Description:  parsed.Description,
		Link:         parsed.Link,
		Language:     parsed.Language,
		Category:     parsed.Category,
		ImageURL:     parsed.ImageURL,
		EpisodeCount: len(parsed.Episodes),
		Source:       platform,
		SourceLabel:  PlatformLabel(platform),
	}
	if m.Store != nil {
		if existing, err := m.Store.GetPodcastByFeedURL(ctx, resolvedURL); err == nil && existing != nil {
			preview.AlreadyAdded = true
			preview.ExistingID = existing.ID
		}
	}
	const previewEpisodeLimit = 10
	limit := previewEpisodeLimit
	if len(parsed.Episodes) < limit {
		limit = len(parsed.Episodes)
	}
	preview.Episodes = append([]ParsedEpisode{}, parsed.Episodes[:limit]...)
	return preview, nil
}

// Subscribe subscribes to a podcast feed, archives cover/metadata, stores all episodes, and queues initial downloads.
func (m *Manager) Subscribe(ctx context.Context, req SubscribeRequest) (*db.Podcast, bool, error) {
	resolvedURL, parsed, _, etag, lastMod, _, err := m.resolveAndFetchFeed(ctx, req.FeedURL, "", "")
	if err != nil {
		return nil, false, err
	}
	if existing, err := m.Store.GetPodcastByFeedURL(ctx, resolvedURL); err == nil && existing != nil {
		return existing, true, nil
	}

	autoDl := true
	if req.AutoDownload != nil {
		autoDl = *req.AutoDownload
	} else if st, err := m.Store.GetRuntimeSettings(ctx); err == nil {
		autoDl = st.PodcastAutoDownload
	}

	podID := db.StableID("pod", resolvedURL)
	relDir := m.allocatePodcastDir(parsed.Title, podID)
	podDir := filepath.Join(m.Cfg.EffectivePodcastDir(), filepath.FromSlash(relDir))
	if err := os.MkdirAll(podDir, 0o777); err != nil {
		return nil, false, fmt.Errorf("创建播客目录失败: %w", err)
	}

	now := time.Now().Unix()
	pod := &db.Podcast{
		ID:                podID,
		FeedURL:           resolvedURL,
		Title:             parsed.Title,
		Author:            parsed.Author,
		Description:       parsed.Description,
		Link:              parsed.Link,
		Language:          parsed.Language,
		Category:          parsed.Category,
		Explicit:          parsed.Explicit,
		ImageURL:          parsed.ImageURL,
		RelDir:            relDir,
		AutoDownload:      autoDl,
		AutoDownloadLimit: maxInt(0, req.AutoDownloadLimit),
		RetentionCount:    maxInt(0, req.RetentionCount),
		SkipIntroSec:      maxInt(0, req.SkipIntroSec),
		SkipOutroSec:      maxInt(0, req.SkipOutroSec),
		ETag:              etag,
		LastModified:      lastMod,
		LastFetchedAt:     now,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if coverID := m.fetchAndSaveCover(ctx, podID, parsed.ImageURL, podDir); coverID != "" {
		pod.CoverArtID = coverID
	}

	if err := m.Store.UpsertPodcast(ctx, pod); err != nil {
		return nil, false, err
	}

	dbEps := parsedToDBEpisodes(podID, parsed.Episodes)
	if _, err := m.Store.UpsertPodcastEpisodes(ctx, podID, dbEps); err != nil {
		return nil, false, err
	}
	if req.Username != "" && req.InitialUnplayedCount != nil && *req.InitialUnplayedCount >= 0 {
		_, _ = m.Store.MarkOlderPodcastEpisodesFinished(ctx, req.Username, podID, *req.InitialUnplayedCount)
	}
	_ = m.Store.RecalcPodcastStats(ctx, podID)
	m.writePodcastMetaJSON(pod, podDir)

	if req.InitialDownloadCount != 0 {
		limit := req.InitialDownloadCount
		if limit < 0 {
			limit = 0 // ListUndownloadedEpisodeIDs uses 0 for all
		}
		if ids, err := m.Store.ListUndownloadedEpisodeIDs(ctx, podID, limit); err == nil {
			for _, id := range ids {
				_ = m.EnqueueEpisode(ctx, id)
			}
		}
	}

	saved, err := m.Store.GetPodcastByID(ctx, podID)
	if err == nil && saved != nil {
		return saved, false, nil
	}
	return pod, false, nil
}

func (m *Manager) allocatePodcastDir(title, podID string) string {
	base := sanitizePathSegment(title, 60)
	if base == "" {
		base = podID
	}
	root := m.Cfg.EffectivePodcastDir()
	candidate := base
	if _, err := os.Stat(filepath.Join(root, candidate)); err == nil {
		short := strings.TrimPrefix(podID, "pod-")
		if len(short) > 6 {
			short = short[:6]
		}
		candidate = base + " [" + short + "]"
	}
	return filepath.ToSlash(candidate)
}

func parsedToDBEpisodes(podID string, parsed []ParsedEpisode) []db.PodcastEpisode {
	out := make([]db.PodcastEpisode, 0, len(parsed))
	for _, ep := range parsed {
		out = append(out, db.PodcastEpisode{
			ID:              db.StableID("pep", podID+"|"+ep.GUID),
			PodcastID:       podID,
			GUID:            ep.GUID,
			Title:           ep.Title,
			Subtitle:        ep.Subtitle,
			Summary:         ep.Summary,
			DescriptionHTML: ep.DescriptionHTML,
			Link:            ep.Link,
			AudioURL:        ep.AudioURL,
			ImageURL:        ep.ImageURL,
			PublishedAt:     ep.PublishedAt,
			Duration:        ep.Duration,
			Season:          ep.Season,
			EpisodeNum:      ep.EpisodeNum,
			EpisodeType:     ep.EpisodeType,
			Explicit:        ep.Explicit,
			EnclosureType:   ep.EnclosureType,
			EnclosureLength: ep.EnclosureLength,
			DownloadStatus:  "none",
		})
	}
	return out
}

func (m *Manager) fetchAndSaveCover(ctx context.Context, podID, imageURL, podDir string) string {
	if strings.TrimSpace(imageURL) == "" {
		return ""
	}
	cleanURL, err := netutil.ValidateHTTPURL(imageURL)
	if err != nil {
		return ""
	}
	client := m.BuildHTTPClient(ctx, coverFetchTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cleanURL, nil)
	if err != nil {
		return ""
	}
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp != nil {
			resp.Body.Close()
		}
		return ""
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCoverBytes))
	if err != nil || len(data) < 64 {
		return ""
	}
	coverID, ext, err := m.Media.SaveBookCover(podID, data)
	if err != nil {
		return ""
	}
	if podDir != "" {
		_ = os.MkdirAll(podDir, 0o777)
		dst := filepath.Join(podDir, "cover"+ext)
		_ = os.WriteFile(dst, data, 0o666)
	}
	return coverID
}

func (m *Manager) writePodcastMetaJSON(pod *db.Podcast, podDir string) {
	if pod == nil || podDir == "" {
		return
	}
	_ = os.MkdirAll(podDir, 0o777)
	payload := map[string]any{
		"id":          pod.ID,
		"feedUrl":     pod.FeedURL,
		"title":       pod.Title,
		"author":      pod.Author,
		"description": pod.Description,
		"link":        pod.Link,
		"language":    pod.Language,
		"category":    pod.Category,
		"imageUrl":    pod.ImageURL,
		"updatedAt":   time.Now().Unix(),
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(podDir, "podcast.json"), raw, 0o666)
}

// ImportOPML parses an OPML document and subscribes to each unique feed URL.
func (m *Manager) ImportOPML(ctx context.Context, r io.Reader, autoDownload bool, initialDownloadCount int, username string, initialUnplayedCount *int) (*OPMLImportResult, error) {
	outlines, err := ParseOPML(r)
	if err != nil {
		return nil, err
	}
	res := &OPMLImportResult{
		Total: len(outlines),
		Items: make([]OPMLImportItemResult, 0, len(outlines)),
	}
	for _, item := range outlines {
		auto := autoDownload
		pod, already, subErr := m.Subscribe(ctx, SubscribeRequest{
			FeedURL:              item.FeedURL,
			AutoDownload:         &auto,
			InitialDownloadCount: initialDownloadCount,
			InitialUnplayedCount: initialUnplayedCount,
			Username:             username,
		})
		if subErr != nil {
			res.Failed++
			res.Items = append(res.Items, OPMLImportItemResult{
				Title:   item.Title,
				FeedURL: item.FeedURL,
				Status:  "failed",
				Error:   subErr.Error(),
			})
			continue
		}
		if already {
			res.Skipped++
			res.Items = append(res.Items, OPMLImportItemResult{
				Title:   pod.Title,
				FeedURL: item.FeedURL,
				Status:  "skipped",
			})
			continue
		}
		res.Added++
		res.Items = append(res.Items, OPMLImportItemResult{
			Title:   pod.Title,
			FeedURL: item.FeedURL,
			Status:  "added",
		})
	}
	return res, nil
}

// RefreshPodcast fetches the latest RSS feed for a subscribed podcast, adds new episodes without deleting archived ones,
// queues new downloads if autoDownload is enabled, and applies retention cleanup if configured.
func (m *Manager) RefreshPodcast(ctx context.Context, podcastID string) (*RefreshResult, error) {
	pod, err := m.Store.GetPodcastByID(ctx, podcastID)
	if err != nil {
		return nil, err
	}
	if pod == nil {
		return nil, fmt.Errorf("播客不存在")
	}

	res := &RefreshResult{
		PodcastID: pod.ID,
		Title:     pod.Title,
	}
	now := time.Now().Unix()
	_, parsed, _, newETag, newLastMod, notMod, fetchErr := m.resolveAndFetchFeed(ctx, pod.FeedURL, pod.ETag, pod.LastModified)
	if fetchErr != nil {
		_ = m.Store.UpdatePodcastFetchState(ctx, pod.ID, pod.ETag, pod.LastModified, fetchErr.Error(), now)
		res.Error = fetchErr.Error()
		return res, fetchErr
	}
	if notMod {
		_ = m.Store.UpdatePodcastFetchState(ctx, pod.ID, newETag, newLastMod, "", now)
		res.NotModified = true
		return res, nil
	}

	pod.Title = parsed.Title
	pod.Author = parsed.Author
	pod.Description = parsed.Description
	pod.Link = parsed.Link
	pod.Language = parsed.Language
	pod.Category = parsed.Category
	pod.Explicit = parsed.Explicit
	if parsed.ImageURL != "" {
		pod.ImageURL = parsed.ImageURL
	}
	pod.ETag = newETag
	pod.LastModified = newLastMod
	pod.LastFetchedAt = now
	pod.LastError = ""

	podDir := filepath.Join(m.Cfg.EffectivePodcastDir(), filepath.FromSlash(pod.RelDir))
	if pod.CoverArtID == "" && pod.ImageURL != "" {
		if coverID := m.fetchAndSaveCover(ctx, pod.ID, pod.ImageURL, podDir); coverID != "" {
			pod.CoverArtID = coverID
		}
	}

	_ = m.Store.UpsertPodcast(ctx, pod)

	newIDs, err := m.Store.UpsertPodcastEpisodes(ctx, pod.ID, parsedToDBEpisodes(pod.ID, parsed.Episodes))
	if err != nil {
		res.Error = err.Error()
		return res, err
	}
	res.NewEpisodes = len(newIDs)
	_ = m.Store.RecalcPodcastStats(ctx, pod.ID)
	m.writePodcastMetaJSON(pod, podDir)

	if pod.AutoDownload && len(newIDs) > 0 {
		toQueue := newIDs
		if pod.AutoDownloadLimit > 0 && len(toQueue) > pod.AutoDownloadLimit {
			toQueue = toQueue[:pod.AutoDownloadLimit]
		}
		for _, epID := range toQueue {
			if err := m.EnqueueEpisode(ctx, epID); err == nil {
				res.QueuedCount++
			}
		}
	}

	if pod.RetentionCount > 0 {
		m.applyRetention(ctx, pod.ID, pod.RetentionCount)
	}

	return res, nil
}

func (m *Manager) applyRetention(ctx context.Context, podcastID string, keepCount int) {
	if keepCount <= 0 {
		return
	}
	eps, err := m.Store.ListDownloadedEpisodesForRetention(ctx, podcastID)
	if err != nil || len(eps) <= keepCount {
		return
	}
	root := m.Cfg.EffectivePodcastDir()
	for _, ep := range eps[keepCount:] {
		if ep.RelPath != "" {
			abs := filepath.Join(root, filepath.FromSlash(ep.RelPath))
			_ = os.Remove(abs)
		}
		_ = m.Store.ClearPodcastEpisodeLocalFile(ctx, ep.ID)
	}
	_ = m.Store.RecalcPodcastStats(ctx, podcastID)
}

// RefreshAll refreshes every subscribed podcast sequentially, skipping if a refresh is already running.
func (m *Manager) RefreshAll(ctx context.Context) (*RefreshAllResult, error) {
	if !m.refreshMu.TryLock() {
		return &RefreshAllResult{}, fmt.Errorf("已有刷新任务正在运行")
	}
	defer m.refreshMu.Unlock()

	m.mu.Lock()
	m.refreshing = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.refreshing = false
		m.lastRefreshAt = time.Now().Unix()
		m.mu.Unlock()
	}()

	pods, err := m.Store.ListPodcasts(ctx, db.PodcastFilter{Sort: "added"})
	if err != nil {
		return nil, err
	}

	out := &RefreshAllResult{
		Total: len(pods),
		Items: make([]RefreshResult, 0, len(pods)),
	}
	for _, p := range pods {
		if ctx.Err() != nil {
			break
		}
		res, rErr := m.RefreshPodcast(ctx, p.ID)
		if rErr != nil {
			out.Errors++
			if res != nil {
				out.Items = append(out.Items, *res)
			} else {
				out.Items = append(out.Items, RefreshResult{PodcastID: p.ID, Title: p.Title, Error: rErr.Error()})
			}
			continue
		}
		out.Refreshed++
		out.NewEpisodes += res.NewEpisodes
		out.Items = append(out.Items, *res)
	}
	return out, nil
}

// EnqueueEpisode marks an episode as queued and pushes it to the background download queue.
func (m *Manager) EnqueueEpisode(ctx context.Context, episodeID string) error {
	ep, err := m.Store.GetPodcastEpisodeByID(ctx, episodeID, "")
	if err != nil {
		return err
	}
	if ep == nil {
		return fmt.Errorf("单集不存在")
	}
	if ep.AudioURL == "" {
		return fmt.Errorf("单集缺少音频链接")
	}
	if ep.DownloadStatus == "downloaded" && ep.RelPath != "" {
		abs := filepath.Join(m.Cfg.EffectivePodcastDir(), filepath.FromSlash(ep.RelPath))
		if st, stErr := os.Stat(abs); stErr == nil && !st.IsDir() && st.Size() > 0 {
			return nil
		}
	}
	if err := m.Store.UpdatePodcastEpisodeDownloadState(ctx, episodeID, "queued", ""); err != nil {
		return err
	}
	m.pushQueue(episodeID)
	return nil
}

// EnqueueAllUndownloaded queues all undownloaded/failed episodes of a podcast for archival.
func (m *Manager) EnqueueAllUndownloaded(ctx context.Context, podcastID string) (int, error) {
	ids, err := m.Store.ListUndownloadedEpisodeIDs(ctx, podcastID, 0)
	if err != nil {
		return 0, err
	}
	queued := 0
	for _, id := range ids {
		if err := m.EnqueueEpisode(ctx, id); err == nil {
			queued++
		}
	}
	return queued, nil
}

func (m *Manager) processQueuedEpisode(epID string) {
	ep, err := m.Store.GetPodcastEpisodeByID(m.BaseCtx, epID, "")
	if err != nil || ep == nil || ep.AudioURL == "" {
		m.mu.Lock()
		delete(m.queuedSet, epID)
		m.mu.Unlock()
		return
	}
	if ep.DownloadStatus == "downloaded" && ep.RelPath != "" {
		abs := filepath.Join(m.Cfg.EffectivePodcastDir(), filepath.FromSlash(ep.RelPath))
		if st, stErr := os.Stat(abs); stErr == nil && st.Size() > 0 {
			m.mu.Lock()
			delete(m.queuedSet, epID)
			m.mu.Unlock()
			return
		}
	}
	pod, err := m.Store.GetPodcastByID(m.BaseCtx, ep.PodcastID)
	if err != nil || pod == nil {
		m.mu.Lock()
		delete(m.queuedSet, epID)
		m.mu.Unlock()
		return
	}

	if !m.acquireDownloadSlot(epID, pod, ep) {
		return
	}
	defer m.releaseDownloadSlot(epID)

	if err := m.downloadEpisode(m.BaseCtx, pod, ep); err != nil {
		log.Printf("播客单集归档失败 [%s - %s]: %v", pod.Title, ep.Title, err)
		_ = m.Store.UpdatePodcastEpisodeDownloadState(m.BaseCtx, ep.ID, "failed", err.Error())
	}
}

type fetchAudioOptions struct {
	dstDir     string
	tempPrefix string
	maxBytes   int64
	onTotal    func(int64)
	onProgress func(int64)
}

type fetchedAudio struct {
	filePath    string
	ext         string
	contentType string
	size        int64
}

func resolvePodcastAudioContentType(ext, headerCT, fallbackCT string) string {
	ct := strings.TrimSpace(headerCT)
	if semi := strings.Index(ct, ";"); semi > 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	if ct != "" && !strings.EqualFold(ct, "application/octet-stream") {
		return ct
	}
	normExt := strings.ToLower(strings.TrimSpace(ext))
	if normExt != "" && !strings.HasPrefix(normExt, ".") {
		normExt = "." + normExt
	}
	if mapped := audio.ContentTypeForExt(normExt); mapped != "application/octet-stream" {
		return mapped
	}
	switch normExt {
	case ".webm":
		return "audio/webm"
	case ".m4a", ".mp4":
		return "audio/mp4"
	}
	if fb := strings.TrimSpace(fallbackCT); fb != "" {
		return fb
	}
	return "application/octet-stream"
}

func (m *Manager) fetchRemoteAudioToFile(ctx context.Context, ep *db.PodcastEpisode, audioURL string, opts fetchAudioOptions) (fetchedAudio, error) {
	if err := os.MkdirAll(opts.dstDir, 0o777); err != nil {
		return fetchedAudio{}, err
	}

	if IsYouTubeURL(audioURL) {
		tmpPath, err := DownloadYouTubeAudio(ctx, m.podcastProxyURL(ctx), audioURL, opts.dstDir, opts.tempPrefix)
		if err != nil {
			return fetchedAudio{}, err
		}
		st, err := os.Stat(tmpPath)
		if err != nil {
			_ = os.Remove(tmpPath)
			return fetchedAudio{}, err
		}
		size := st.Size()
		if size == 0 {
			_ = os.Remove(tmpPath)
			return fetchedAudio{}, fmt.Errorf("下载的音频文件为空")
		}
		if opts.maxBytes > 0 && size > opts.maxBytes {
			_ = os.Remove(tmpPath)
			return fetchedAudio{}, fmt.Errorf("远端音频超过 %dMB 上限", opts.maxBytes/(1024*1024))
		}
		ext := strings.ToLower(filepath.Ext(tmpPath))
		if ext == "" {
			ext = ".m4a"
		}
		ct := resolvePodcastAudioContentType(ext, "", ep.ContentType)
		if ct == "application/octet-stream" {
			ct = "audio/mpeg"
		}
		return fetchedAudio{
			filePath:    tmpPath,
			ext:         ext,
			contentType: ct,
			size:        size,
		}, nil
	}

	client := m.BuildHTTPClient(ctx, 0)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, audioURL, nil)
	if err != nil {
		return fetchedAudio{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fetchedAudio{}, fmt.Errorf("下载请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fetchedAudio{}, fmt.Errorf("音频服务器返回 HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > 0 && opts.onTotal != nil {
		opts.onTotal(resp.ContentLength)
	}
	if opts.maxBytes > 0 && resp.ContentLength > opts.maxBytes {
		return fetchedAudio{}, fmt.Errorf("远端音频超过 %dMB 上限", opts.maxBytes/(1024*1024))
	}

	ext := detectAudioExt(audioURL, resp.Header.Get("Content-Type"), ep.EnclosureType)
	tmpPath := filepath.Join(opts.dstDir, opts.tempPrefix+ext)
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	if err != nil {
		return fetchedAudio{}, err
	}
	cleanup := true
	defer func() {
		_ = f.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	buf := make([]byte, 64*1024)
	var written int64
	lastReport := time.Now()
	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if opts.maxBytes > 0 && written > opts.maxBytes {
				return fetchedAudio{}, fmt.Errorf("远端音频超过 %dMB 上限", opts.maxBytes/(1024*1024))
			}
			wn, wErr := f.Write(buf[:n])
			if wErr != nil {
				return fetchedAudio{}, wErr
			}
			if wn != n {
				return fetchedAudio{}, io.ErrShortWrite
			}
			if opts.onProgress != nil && time.Since(lastReport) >= 250*time.Millisecond {
				lastReport = time.Now()
				opts.onProgress(written)
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fetchedAudio{}, rErr
		}
	}

	if written == 0 {
		return fetchedAudio{}, fmt.Errorf("下载的音频文件为空")
	}
	if err := f.Close(); err != nil {
		return fetchedAudio{}, err
	}
	cleanup = false

	return fetchedAudio{
		filePath:    tmpPath,
		ext:         ext,
		contentType: resolvePodcastAudioContentType(ext, resp.Header.Get("Content-Type"), ep.ContentType),
		size:        written,
	}, nil
}

func (m *Manager) finalizeArchivedEpisode(ctx context.Context, pod *db.Podcast, ep *db.PodcastEpisode, relDir, podDir string, fetched fetchedAudio) error {
	fileName := buildEpisodeFileName(ep, fetched.ext)
	dstPath := filepath.Join(podDir, fileName)
	if err := os.Rename(fetched.filePath, dstPath); err != nil {
		_ = os.Remove(fetched.filePath)
		return err
	}

	meta := audio.ProbeAudioFile(dstPath, false)
	dur := meta.DurationSec
	if dur <= 0 {
		dur = ep.Duration
	}
	suffix := strings.TrimPrefix(strings.ToLower(fetched.ext), ".")
	contentType := resolvePodcastAudioContentType(fetched.ext, "", "")
	relPath := filepath.ToSlash(filepath.Join(relDir, fileName))

	if err := m.Store.MarkPodcastEpisodeDownloaded(
		ctx, ep.ID, fileName, relPath, fetched.size,
		dur, meta.BitRate, meta.SampleRate, meta.Channels,
		suffix, contentType, time.Now().Unix(),
	); err != nil {
		return err
	}
	_ = m.Store.RecalcPodcastStats(ctx, pod.ID)

	if pod.RetentionCount > 0 {
		m.applyRetention(ctx, pod.ID, pod.RetentionCount)
	}
	return nil
}

func (m *Manager) downloadEpisode(ctx context.Context, pod *db.Podcast, ep *db.PodcastEpisode) error {
	_ = m.Store.UpdatePodcastEpisodeDownloadState(ctx, ep.ID, "downloading", "")

	audioURL, err := netutil.ValidateHTTPURL(ep.AudioURL)
	if err != nil {
		return err
	}
	dlCtx, cancel := context.WithTimeout(ctx, episodeDlTimeout)
	defer cancel()

	relDir := pod.RelDir
	if relDir == "" {
		relDir = m.allocatePodcastDir(pod.Title, pod.ID)
	}
	podDir := filepath.Join(m.Cfg.EffectivePodcastDir(), filepath.FromSlash(relDir))

	fetched, err := m.fetchRemoteAudioToFile(dlCtx, ep, audioURL, fetchAudioOptions{
		dstDir:     podDir,
		tempPrefix: "dl-" + sanitizePathSegment(ep.ID, 32) + "-" + randomHex(),
		onTotal: func(total int64) {
			m.mu.Lock()
			if ad := m.activeDownloads[ep.ID]; ad != nil {
				ad.BytesTotal = total
			}
			m.mu.Unlock()
		},
		onProgress: func(downloaded int64) {
			m.mu.Lock()
			if ad := m.activeDownloads[ep.ID]; ad != nil {
				ad.BytesDownloaded = downloaded
			}
			m.mu.Unlock()
		},
	})
	if err != nil {
		return err
	}
	return m.finalizeArchivedEpisode(dlCtx, pod, ep, relDir, podDir, fetched)
}

// DeleteEpisodeFile removes the locally archived file of an episode while keeping its RSS metadata.
func (m *Manager) DeleteEpisodeFile(ctx context.Context, episodeID string) error {
	ep, err := m.Store.GetPodcastEpisodeByID(ctx, episodeID, "")
	if err != nil {
		return err
	}
	if ep == nil {
		return fmt.Errorf("单集不存在")
	}
	if ep.RelPath != "" {
		abs := filepath.Join(m.Cfg.EffectivePodcastDir(), filepath.FromSlash(ep.RelPath))
		if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := m.Store.ClearPodcastEpisodeLocalFile(ctx, episodeID); err != nil {
		return err
	}
	return m.Store.RecalcPodcastStats(ctx, ep.PodcastID)
}

// Unsubscribe deletes the podcast subscription and optionally deletes archived audio files.
func (m *Manager) Unsubscribe(ctx context.Context, podcastID string, deleteFiles bool) error {
	pod, err := m.Store.GetPodcastByID(ctx, podcastID)
	if err != nil {
		return err
	}
	if pod == nil {
		return fmt.Errorf("播客不存在")
	}
	if err := m.Store.DeletePodcast(ctx, podcastID); err != nil {
		return err
	}
	if deleteFiles && strings.TrimSpace(pod.RelDir) != "" {
		root := filepath.Clean(m.Cfg.EffectivePodcastDir())
		target := filepath.Clean(filepath.Join(root, filepath.FromSlash(pod.RelDir)))
		if target != root && strings.HasPrefix(target, root+string(filepath.Separator)) {
			_ = os.RemoveAll(target)
		}
	}
	return nil
}

// AcquireEpisodeAudio returns a readable local audio file path and content type for ep.
// Archived episodes are returned zero-copy; undownloaded YouTube episodes are fetched via yt-dlp;
// other remote episodes are downloaded into dstDir using the pooled proxy-aware HTTP client.
func (m *Manager) AcquireEpisodeAudio(ctx context.Context, ep *db.PodcastEpisode, dstDir string) (string, string, error) {
	if ep == nil {
		return "", "", fmt.Errorf("播客单集不存在")
	}
	srcCT := strings.TrimSpace(ep.ContentType)
	if ep.DownloadStatus == "downloaded" && strings.TrimSpace(ep.RelPath) != "" {
		candidate := filepath.Join(m.Cfg.EffectivePodcastDir(), filepath.FromSlash(ep.RelPath))
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() && st.Size() > 0 {
			return candidate, srcCT, nil
		}
	}

	audioURL, err := netutil.ValidateHTTPURL(ep.AudioURL)
	if err != nil {
		return "", "", fmt.Errorf("单集音频链接无效: %w", err)
	}
	fetched, err := m.fetchRemoteAudioToFile(ctx, ep, audioURL, fetchAudioOptions{
		dstDir:     dstDir,
		tempPrefix: "ai-" + randomHex(),
		maxBytes:   maxRemoteAudioBytes,
	})
	if err != nil {
		return "", "", err
	}
	return fetched.filePath, fetched.contentType, nil
}

// ProxyRemoteAudio streams an undownloaded episode audio from its remote URL with Range support.
func (m *Manager) ProxyRemoteAudio(w http.ResponseWriter, r *http.Request, ep *db.PodcastEpisode) {
	if ep == nil || strings.TrimSpace(ep.AudioURL) == "" {
		http.NotFound(w, r)
		return
	}
	targetURL, err := netutil.ValidateHTTPURL(ep.AudioURL)
	if err != nil {
		http.Error(w, "无效的远程音频地址", http.StatusBadRequest)
		return
	}
	if IsYouTubeURL(targetURL) {
		streamURL, ytErr := ResolveYouTubeAudioStreamURL(r.Context(), m.podcastProxyURL(r.Context()), targetURL)
		if ytErr != nil {
			http.Error(w, ytErr.Error(), http.StatusBadGateway)
			return
		}
		targetURL = streamURL
	}
	client := m.BuildHTTPClient(r.Context(), 0)
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		http.Error(w, "构建代理请求失败", http.StatusBadGateway)
		return
	}
	if rng := r.Header.Get("Range"); rng != "" {
		upReq.Header.Set("Range", rng)
	}
	if ifRange := r.Header.Get("If-Range"); ifRange != "" {
		upReq.Header.Set("If-Range", ifRange)
	}

	resp, err := client.Do(upReq)
	if err != nil {
		http.Error(w, "代理音频请求失败", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for _, hdr := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if v := resp.Header.Get(hdr); v != "" {
			w.Header().Set(hdr, v)
		}
	}
	if w.Header().Get("Content-Type") == "" {
		if ep.EnclosureType != "" {
			w.Header().Set("Content-Type", ep.EnclosureType)
		} else {
			w.Header().Set("Content-Type", "audio/mpeg")
		}
	}
	w.Header().Set("X-StoryHub-Proxy", "1")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// GetDownloadStatus returns a live snapshot of podcast refreshes, queued episodes, and active downloads.
func (m *Manager) GetDownloadStatus(ctx context.Context) DownloadStatusSnapshot {
	m.mu.RLock()
	active := make([]ActiveDownload, 0, len(m.activeDownloads))
	for _, ad := range m.activeDownloads {
		active = append(active, *ad)
	}
	refreshing := m.refreshing
	lastRefreshAt := m.lastRefreshAt
	queuedCount := len(m.queuedSet)
	m.mu.RUnlock()

	sort.Slice(active, func(i, j int) bool {
		return active[i].StartedAt < active[j].StartedAt
	})

	queuedByPodcast := make(map[string]int)
	if m.Store != nil {
		if list, err := m.Store.ListPodcastEpisodesByStatus(ctx, "queued"); err == nil {
			queuedCount = len(list)
			for _, ep := range list {
				queuedByPodcast[ep.PodcastID]++
			}
		}
	}

	return DownloadStatusSnapshot{
		Refreshing:      refreshing,
		LastRefreshAt:   lastRefreshAt,
		QueuedCount:     queuedCount,
		QueuedByPodcast: queuedByPodcast,
		ActiveDownloads: active,
	}
}

func detectAudioExt(rawURL, respContentType, enclosureType string) string {
	if u, err := url.Parse(rawURL); err == nil {
		ext := strings.ToLower(path.Ext(u.Path))
		switch ext {
		case ".mp3", ".m4a", ".m4b", ".aac", ".ogg", ".opus", ".wav", ".flac", ".webm":
			return ext
		}
	}
	for _, ct := range []string{respContentType, enclosureType} {
		low := strings.ToLower(strings.TrimSpace(ct))
		if semi := strings.Index(low, ";"); semi > 0 {
			low = strings.TrimSpace(low[:semi])
		}
		switch low {
		case "audio/mpeg", "audio/mp3":
			return ".mp3"
		case "audio/mp4", "audio/m4a", "audio/x-m4a":
			return ".m4a"
		case "audio/aac", "audio/x-aac":
			return ".aac"
		case "audio/ogg", "application/ogg", "application/x-ogg":
			return ".ogg"
		case "audio/opus":
			return ".opus"
		case "audio/wav", "audio/x-wav":
			return ".wav"
		case "audio/flac", "audio/x-flac":
			return ".flac"
		case "audio/webm", "video/webm":
			return ".webm"
		}
	}
	return ".mp3"
}

func buildEpisodeFileName(ep *db.PodcastEpisode, ext string) string {
	datePrefix := "undated"
	if ep.PublishedAt > 0 {
		datePrefix = time.Unix(ep.PublishedAt, 0).Format("2006-01-02")
	}
	title := sanitizePathSegment(ep.Title, 80)
	if title == "" {
		title = "episode"
	}
	shortID := strings.TrimPrefix(ep.ID, "pep-")
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	return fmt.Sprintf("%s - %s [%s]%s", datePrefix, title, shortID, ext)
}

func sanitizePathSegment(raw string, maxRunes int) string {
	s := strings.TrimSpace(raw)
	replacer := strings.NewReplacer(
		"<", "_", ">", "_", ":", "_", "\"", "_", "/", "_", "\\", "_", "|", "_", "?", "_", "*", "_",
		"\r", " ", "\n", " ", "\t", " ",
	)
	s = replacer.Replace(s)
	s = strings.Trim(s, " .")
	if maxRunes > 0 && utf8.RuneCountInString(s) > maxRunes {
		runes := []rune(s)
		s = strings.TrimSpace(string(runes[:maxRunes]))
	}
	return s
}

func randomHex() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
