export interface User {
  id: string
  username: string
  isAdmin: boolean
  createdAt: number
}

export interface PlaybackProgress {
  username: string
  bookId: string
  currentEpisodeId: string
  currentEpisodeIndex?: number
  episodePositionSec: number
  totalPositionSec: number
  progressRatio: number
  playbackSpeed: number
  isFinished: boolean
  finishCount?: number
  lastPlayedAt: number
  updatedAt: number
  updatedAtMs?: number
  deviceId?: string
}

export interface ProgressSyncResponse<T> {
  progress: T
  applied?: boolean
  stale?: boolean
}

export interface Book {
  id: string
  title: string
  subtitle: string
  author: string
  narrator: string
  series: string
  seriesSeq: string
  year: number
  genre: string
  description: string
  language: string
  relDir: string
  originalRelDir: string
  episodeCount: number
  totalDuration: number
  totalSize: number
  coverArtId: string
  scrapeStatus: string
  scrapeSource: string
  scrapeConfidence: number
  skipIntroSec: number
  skipOutroSec: number
  status: string
  trashedAt: number
  createdAt: number
  updatedAt: number
  progress?: PlaybackProgress
}

export interface Episode {
  id: string
  bookId: string
  indexNum: number
  title: string
  fileName: string
  relPath: string
  duration: number
  startOffset: number
  bitRate: number
  sampleRate: number
  channels: number
  size: number
  suffix: string
  contentType: string
}

export interface Bookmark {
  id: string
  username: string
  bookId: string
  episodeId: string
  positionSec: number
  totalPositionSec: number
  title: string
  createdAt: number
}

export interface FacetItem {
  name: string
  bookCount: number
  episodeCount: number
  coverBookId: string
}

export interface LibraryStats {
  bookCount: number
  episodeCount: number
  totalDuration: number
  totalSize: number
  matchedCount: number
  unmatchedCount: number
  trashedCount: number
  inProgressCount: number
}

export interface DownloadBookPreview {
  srcDir: string
  dirName: string
  displayName: string
  downloadRoot: string
  episodeCount: number
  totalSize: number
  guessTitle: string
  guessAuthor: string
  guessNarrator: string
  settling: boolean
}

export interface DownloadReviewItem {
  srcDir: string
  dirName: string
  displayName: string
  downloadRoot: string
  episodeCount: number
  totalSize: number
  guessTitle: string
  guessAuthor: string
  guessNarrator: string
  status: 'pending' | 'ignored' | string
  reason: string
  isSingleFile: boolean
  settling: boolean
  updatedAt: number
}

export interface DownloadProcessProgress {
  running: boolean
  phase: 'idle' | 'scanning' | 'processing' | 'finalizing'
  trigger: 'auto' | 'manual' | ''
  total: number
  processed: number
  matched: number
  unmatched: number
  paused: number
  failed: number
  skipped: number
  currentBook: string
  currentPath: string
  startedAt: number
  finishedAt: number
  updatedAt: number
  lastError?: string
}

export interface DownloadPreviewResult {
  items: DownloadBookPreview[]
  reviewItems: DownloadReviewItem[]
  ignoredItems: DownloadReviewItem[]
  skippedProcessedCount: number
  transferMode: 'move' | 'copy'
  dirSettleSec: number
  pauseUnmatchedScrape: boolean
  progress: DownloadProcessProgress
}

export interface ScrapeLog {
  id: number
  dirName: string
  status: string
  source: string
  confidence: number
  title: string
  author: string
  narrator: string
  episodeCount: number
  srcPath: string
  dstPath: string
  message: string
  createdAt: number
}

export interface BookCandidate {
  source: string
  sourceId: string
  title: string
  subtitle: string
  author: string
  narrator: string
  series: string
  year: number
  genre: string
  description: string
  coverUrl: string
  confidence: number
}

export interface ScraperSourceInfo {
  id: string
  name: string
  description: string
  category: string
}

const SCRAPER_SOURCE_LABELS: Record<string, string> = {
  ximalaya: '喜马拉雅',
  dedao: '得到',
  qingting: '蜻蜓 FM',
  fandeng: '樊登读书',
  maoer: '猫耳 FM',
  lanren: '懒人听书',
  douban: '豆瓣读书',
  applebooks: 'Apple Books',
}

export function scraperSourceLabel(source: string): string {
  return SCRAPER_SOURCE_LABELS[source] || source
}

export interface RuntimeSettings {
  autoScrapeEnabled: boolean
  autoScrapeIntervalSec: number
  dirSettleSec: number
  trashRetentionDays: number
  downloadDirs: string[]
  transferMode: 'move' | 'copy'
  absCompatEnabled: boolean
  pauseUnmatchedScrape: boolean
  scraperSources: string[]
  podcastAutoRefreshEnabled: boolean
  podcastRefreshIntervalMin: number
  podcastAutoDownload: boolean
  podcastMaxConcurrentDownloads: number
  podcastProxyUrl: string
}

export interface PodcastProgress {
  username: string
  podcastId: string
  episodeId: string
  positionSec: number
  durationSec: number
  progressRatio: number
  playbackSpeed: number
  isFinished: boolean
  finishCount?: number
  lastPlayedAt: number
  updatedAt: number
  updatedAtMs?: number
  deviceId?: string
}

export interface Podcast {
  id: string
  feedUrl: string
  title: string
  author: string
  description: string
  link: string
  language: string
  category: string
  explicit: boolean
  imageUrl: string
  coverArtId: string
  relDir: string
  autoDownload: boolean
  autoDownloadLimit: number
  retentionCount: number
  skipIntroSec: number
  skipOutroSec: number
  lastFetchedAt: number
  lastEpisodeAt: number
  lastError: string
  episodeCount: number
  downloadedCount: number
  downloadingCount?: number
  queuedCount?: number
  failedCount?: number
  totalSize: number
  createdAt: number
  updatedAt: number
}

export interface PodcastEpisode {
  id: string
  podcastId: string
  guid: string
  title: string
  subtitle: string
  summary: string
  descriptionHtml: string
  link: string
  audioUrl: string
  imageUrl: string
  publishedAt: number
  duration: number
  season: number
  episodeNum: number
  episodeType: string
  explicit: boolean
  enclosureType: string
  enclosureLength: number
  downloadStatus: 'none' | 'queued' | 'downloading' | 'downloaded' | 'failed' | string
  downloadError: string
  downloadedAt: number
  fileName: string
  relPath: string
  size: number
  bitRate: number
  sampleRate: number
  channels: number
  suffix: string
  contentType: string
  createdAt: number
  updatedAt: number
  progress?: PodcastProgress
  podcastTitle?: string
  podcastAuthor?: string
  podcastCoverArtId?: string
  aiTranscriptStatus?: string
  aiSummaryStatus?: string
  aiTranslationStatus?: string
}

export interface AISettingsView {
  enabled: boolean
  useProxy: boolean
  podcastProxyUrl: string
  asrProvider: 'deepgram' | 'openai' | string
  asrBaseUrl: string
  hasAsrApiKey: boolean
  asrApiKeyMask: string
  asrModel: string
  asrLanguage: string
  asrDiarize: boolean
  llmBaseUrl: string
  hasLlmApiKey: boolean
  llmApiKeyMask: string
  llmModel: string
  summaryLanguage: string
}

export interface AISettingsUpdate {
  enabled?: boolean
  useProxy?: boolean
  asrProvider?: string
  asrBaseUrl?: string
  asrApiKey?: string
  clearAsrApiKey?: boolean
  asrModel?: string
  asrLanguage?: string
  asrDiarize?: boolean
  llmBaseUrl?: string
  llmApiKey?: string
  clearLlmApiKey?: boolean
  llmModel?: string
  summaryLanguage?: string
}

export interface AICapabilities {
  enabled: boolean
  asrConfigured: boolean
  llmConfigured: boolean
  asrProvider: string
  asrModel: string
  llmModel: string
}

export interface TranscriptSegment {
  id: number
  startSec: number
  endSec: number
  speaker?: string
  text: string
  translatedText?: string
}

export interface AIChapter {
  title: string
  startSec: number
  endSec: number
  summary: string
}

export interface PodcastEpisodeAI {
  episodeId: string
  podcastId: string
  transcriptStatus: 'none' | 'queued' | 'processing' | 'completed' | 'failed' | string
  transcriptStage: string
  transcriptError: string
  transcriptProvider: string
  transcriptModel: string
  transcriptLanguage: string
  transcriptDurationSec: number
  hasDiarization: boolean
  speakerCount: number
  speakerNames: Record<string, string>
  segments: TranscriptSegment[]
  transcriptText: string
  transcribedAt: number
  summaryStatus: 'none' | 'queued' | 'processing' | 'completed' | 'failed' | string
  summaryError: string
  summaryModel: string
  overview: string
  keyPoints: string[]
  chapters: AIChapter[]
  summarizedAt: number
  translationStatus: 'none' | 'queued' | 'processing' | 'completed' | 'failed' | string
  translationError: string
  translationModel: string
  translationTargetLang: string
  translatedAt: number
  createdAt: number
  updatedAt: number
}

export interface AITestResult {
  ok: boolean
  message: string
  latencyMs: number
}

export interface PodcastSearchResult {
  trackId: number
  title: string
  author: string
  feedUrl: string
  imageUrl: string
  genre: string
  episodeCount: number
  country: string
  collectionViewUrl: string
  source?: string
  sourceLabel?: string
  resolvedFrom?: string
  alreadyAdded?: boolean
  existingId?: string
}

export interface PodcastPlatformCapability {
  id: string
  name: string
  available: boolean
  hint?: string
  supportsUrl: boolean
}

export interface PodcastCapabilities {
  searchProviders: string[]
  platforms: PodcastPlatformCapability[]
  youtubeEnabled: boolean
}

export interface PodcastFeedPreview {
  feedUrl: string
  title: string
  author: string
  description: string
  link?: string
  language: string
  category: string
  imageUrl: string
  episodeCount: number
  alreadyAdded: boolean
  existingId?: string
  source?: string
  sourceLabel?: string
  episodes: {
    guid: string
    title: string
    summary: string
    publishedAt: number
    duration: number
    audioUrl: string
  }[]
}

export interface PodcastDownloadStatus {
  refreshing: boolean
  lastRefreshAt: number
  queuedCount: number
  queuedByPodcast?: Record<string, number>
  activeDownloads: {
    episodeId: string
    podcastId: string
    podcastTitle: string
    episodeTitle: string
    bytesDownloaded: number
    bytesTotal: number
    startedAt: number
  }[]
}

export interface OPMLImportResult {
  total: number
  added: number
  skipped: number
  failed: number
  items: {
    title: string
    feedUrl: string
    status: string
    error?: string
  }[]
}

export interface DownloadDirStatus {
  path: string
  exists: boolean
  readable: boolean
  writable: boolean
  error: string
}

export interface BrowseDirsResult {
  current: {
    path: string
    parent: string
    canSelect: boolean
    selectBlockedReason: string
    readable: boolean
    writable: boolean
  }
  quickPaths: { label: string; path: string }[]
  entries: {
    name: string
    path: string
    canSelect: boolean
    selectBlockedReason: string
  }[]
}

const TOKEN_KEY = 'storyhub_token'
const WEB_DEVICE_ID_KEY = 'storyhub_web_device_id'

let fallbackWebDeviceId = ''

export function getWebDeviceId(): string {
  try {
    const existing = sessionStorage.getItem(WEB_DEVICE_ID_KEY)
    if (existing) return existing
    const rand =
      typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
        ? crypto.randomUUID()
        : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
    const created = `web-${rand}`
    sessionStorage.setItem(WEB_DEVICE_ID_KEY, created)
    return created
  } catch {
    if (!fallbackWebDeviceId) {
      fallbackWebDeviceId = `web-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`
    }
    return fallbackWebDeviceId
  }
}

export function progressEventsUrl(): string {
  const tok = encodeURIComponent(getToken())
  return `/api/v1/events/progress?token=${tok}`
}

export function getToken(): string {
  return localStorage.getItem(TOKEN_KEY) || ''
}

export function setToken(token: string) {
  if (token) {
    localStorage.setItem(TOKEN_KEY, token)
  } else {
    localStorage.removeItem(TOKEN_KEY)
  }
}

export function coverUrl(bookId: string, size = 320): string {
  const tok = encodeURIComponent(getToken())
  return `/api/v1/books/${encodeURIComponent(bookId)}/cover?size=${size}&token=${tok}`
}

export function bookCoverUrl(bookId: string, size = 320, cacheBust?: string | number): string {
  const tok = encodeURIComponent(getToken())
  const bust = cacheBust ? `&v=${encodeURIComponent(String(cacheBust))}` : ''
  return `/api/v1/books/${encodeURIComponent(bookId)}/cover?size=${size}&token=${tok}${bust}`
}

export function streamUrl(episodeId: string, quality = 'original'): string {
  const tok = encodeURIComponent(getToken())
  const q = quality && quality !== 'original' ? `&quality=${encodeURIComponent(quality)}` : ''
  return `/api/v1/episodes/${encodeURIComponent(episodeId)}/stream?token=${tok}${q}`
}

export function episodeStreamUrl(episodeId: string, quality = 'original'): string {
  return streamUrl(episodeId, quality)
}

export function podcastCoverUrl(podcastId: string, size = 320, cacheBust?: string | number): string {
  const tok = encodeURIComponent(getToken())
  const bust = cacheBust ? `&v=${encodeURIComponent(String(cacheBust))}` : ''
  return `/api/v1/podcasts/${encodeURIComponent(podcastId)}/cover?size=${size}&token=${tok}${bust}`
}

export function podcastEpisodeStreamUrl(episodeId: string, quality = 'original'): string {
  const tok = encodeURIComponent(getToken())
  const q = quality && quality !== 'original' ? `&quality=${encodeURIComponent(quality)}` : ''
  return `/api/v1/podcast-episodes/${encodeURIComponent(episodeId)}/stream?token=${tok}${q}`
}

export function podcastExportOpmlUrl(): string {
  const tok = encodeURIComponent(getToken())
  return `/api/v1/podcasts/export-opml?token=${tok}`
}

export function formatBookListenBadge(
  progress?: PlaybackProgress | null,
): { text: string; variant: 'finished' | 'relistening' } | null {
  if (!progress) return null
  if (progress.isFinished) {
    const count = Math.max(1, progress.finishCount || 1)
    return { text: `已听完 ${count} 遍`, variant: 'finished' }
  }
  const count = progress.finishCount || 0
  if (count >= 1) {
    const round = count + 1
    const label = round === 2 ? '二刷中' : round === 3 ? '三刷中' : `第 ${round} 刷中`
    return { text: label, variant: 'relistening' }
  }
  return null
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers || {})
  const tok = getToken()
  if (tok && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${tok}`)
  }
  if (init?.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }

  const res = await fetch(`/api/v1${path}`, { ...init, headers })
  if (res.status === 401) {
    setToken('')
    window.dispatchEvent(new CustomEvent('storyhub:unauthorized'))
  }
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(data?.error || `请求失败 (${res.status})`)
  }
  return data as T
}

export const api = {
  login: (username: string, password: string) =>
    request<{ token: string; user: User }>('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  me: () => request<{ user: User }>('/auth/me'),
  changePassword: (oldPassword: string, newPassword: string) =>
    request<{ ok: boolean }>('/auth/password', {
      method: 'POST',
      body: JSON.stringify({ oldPassword, newPassword }),
    }),
  stats: () => request<LibraryStats>('/stats'),

  listBooks: (params: Record<string, string | number | undefined>) => {
    const sp = new URLSearchParams()
    Object.entries(params).forEach(([k, v]) => {
      if (v !== undefined && v !== '') sp.set(k, String(v))
    })
    return request<{ items: Book[]; total: number }>(`/books?${sp.toString()}`)
  },
  inProgressBooks: (limit = 12) =>
    request<{ items: Book[] }>(`/books/in-progress?limit=${limit}`),
  listFacets: (field: 'author' | 'narrator' | 'series') =>
    request<{ items: FacetItem[] }>(`/books/facets?field=${field}`),
  getBook: (id: string) =>
    request<{ book: Book; bookmarks: Bookmark[]; playedEpisodeIds?: string[] }>(
      `/books/${encodeURIComponent(id)}`,
    ),
  listEpisodes: (bookId: string, offset = 0, limit = 50, order: 'asc' | 'desc' = 'asc') =>
    request<{ items: Episode[]; total: number }>(
      `/books/${encodeURIComponent(bookId)}/episodes?offset=${offset}&limit=${limit}&order=${order}`,
    ),

  getBookProgress: (bookId: string) =>
    request<{ progress: PlaybackProgress | null; playedEpisodeIds?: string[] }>(
      `/books/${encodeURIComponent(bookId)}/progress`,
    ),

  updateProgress: (
    bookId: string,
    payload: {
      episodeId?: string
      episodePositionSec?: number
      totalPositionSec?: number
      playbackSpeed?: number
      isFinished?: boolean
      undoFinish?: boolean
      clientUpdatedAtMs?: number
      deviceId?: string
      force?: boolean
    },
  ) =>
    request<ProgressSyncResponse<PlaybackProgress>>(`/books/${encodeURIComponent(bookId)}/progress`, {
      method: 'PUT',
      body: JSON.stringify({
        clientUpdatedAtMs: Date.now(),
        deviceId: getWebDeviceId(),
        ...payload,
      }),
    }),

  relistenBook: (bookId: string) =>
    request<{ progress: PlaybackProgress; playedEpisodeIds: string[] }>(
      `/books/${encodeURIComponent(bookId)}/relisten`,
      {
        method: 'POST',
        body: JSON.stringify({
          clientUpdatedAtMs: Date.now(),
          deviceId: getWebDeviceId(),
        }),
      },
    ),

  getPlayedEpisodes: (bookId: string) =>
    request<{ playedEpisodeIds: string[] }>(`/books/${encodeURIComponent(bookId)}/played-episodes`),

  updatePlayedEpisodes: (
    bookId: string,
    payload: {
      action: 'mark' | 'unmark' | 'mark_up_to' | 'reset'
      episodeId?: string
      episodeIds?: string[]
      includeTarget?: boolean
    },
  ) =>
    request<{ playedEpisodeIds: string[] }>(`/books/${encodeURIComponent(bookId)}/played-episodes`, {
      method: 'PUT',
      body: JSON.stringify({
        deviceId: getWebDeviceId(),
        ...payload,
      }),
    }),

  syncBookProgressKeepalive: (
    bookId: string,
    payload: {
      episodeId?: string
      episodePositionSec?: number
      totalPositionSec?: number
      playbackSpeed?: number
      isFinished?: boolean
      undoFinish?: boolean
      clientUpdatedAtMs?: number
      deviceId?: string
      force?: boolean
    },
  ) => {
    const tok = getToken()
    if (!tok) return
    void fetch(`/api/v1/books/${encodeURIComponent(bookId)}/progress`, {
      method: 'PUT',
      keepalive: true,
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${tok}`,
      },
      body: JSON.stringify({
        clientUpdatedAtMs: Date.now(),
        deviceId: getWebDeviceId(),
        ...payload,
      }),
    }).catch(() => {})
  },

  updatePlaybackPrefs: (bookId: string, skipIntroSec: number, skipOutroSec: number) =>
    request<{ ok: boolean }>(`/books/${encodeURIComponent(bookId)}/playback-prefs`, {
      method: 'PUT',
      body: JSON.stringify({ skipIntroSec, skipOutroSec }),
    }),

  createBookmark: (
    bookId: string,
    payload: { episodeId: string; positionSec: number; totalPositionSec?: number; title: string },
  ) =>
    request<{ bookmark: Bookmark }>(`/books/${encodeURIComponent(bookId)}/bookmarks`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteBookmark: (bookmarkId: string) =>
    request<{ ok: boolean }>(`/bookmarks/${encodeURIComponent(bookmarkId)}`, { method: 'DELETE' }),

  updateBookMetadata: (bookId: string, payload: Partial<Book> & { renameDir?: boolean }) =>
    request<{ book: Book }>(`/books/${encodeURIComponent(bookId)}/metadata`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  uploadBookCover: (bookId: string, file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    return request<{ book: Book }>(`/books/${encodeURIComponent(bookId)}/cover`, {
      method: 'POST',
      body: fd,
    })
  },
  applyBookScrape: (bookId: string, candidate: BookCandidate, renameDir = false) =>
    request<{ book: Book }>(`/books/${encodeURIComponent(bookId)}/apply-scrape`, {
      method: 'POST',
      body: JSON.stringify({ ...candidate, renameDir }),
    }),
  trashBooks: (bookIds: string[]) =>
    request<{ moved: number }>('/books/trash', {
      method: 'POST',
      body: JSON.stringify({ bookIds }),
    }),

  scraperSearch: (title: string, author = '', narrator = '', sources?: string[]) => {
    const sp = new URLSearchParams({ title })
    if (author) sp.set('author', author)
    if (narrator) sp.set('narrator', narrator)
    if (sources && sources.length > 0) sp.set('sources', sources.join(','))
    return request<{
      items: BookCandidate[]
      queriedSources?: string[]
      sourceErrors?: Record<string, string>
    }>(`/scraper/search?${sp.toString()}`)
  },
  scraperStatus: () => request<DownloadProcessProgress>('/scraper/status'),
  triggerDownloads: (sync = false) =>
    request<{ started?: boolean; progress: DownloadProcessProgress }>(
      `/scraper/trigger-downloads${sync ? '?sync=1' : ''}`,
      { method: 'POST' },
    ),
  scrapeLogs: (limit = 100) => request<{ items: ScrapeLog[] }>(`/scraper/logs?limit=${limit}`),
  downloadsPreview: () => request<DownloadPreviewResult>('/downloads/preview'),
  resolveDownloadScrape: (srcDir: string, candidate: BookCandidate) =>
    request<{ book: Book }>('/downloads/resolve-scrape', {
      method: 'POST',
      body: JSON.stringify({ srcDir, candidate }),
    }),
  resolveDownloadManual: (payload: {
    srcDir: string
    title: string
    subtitle?: string
    author?: string
    narrator?: string
    series?: string
    seriesSeq?: string
    year?: number
    genre?: string
    description?: string
  }) =>
    request<{ book: Book }>('/downloads/resolve-manual', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  setDownloadIgnored: (srcDir: string, ignored: boolean) =>
    request<{ ok: boolean }>('/downloads/ignore', {
      method: 'POST',
      body: JSON.stringify({ srcDir, ignored }),
    }),
  retryDownloadReviews: () =>
    request<{ cleared: number }>('/downloads/retry-reviews', { method: 'POST' }),
  resetProcessedDownloads: () =>
    request<{ cleared: number }>('/downloads/reset-processed', { method: 'POST' }),
  rescanLibrary: () =>
    request<{ summary: { added: number; updated: number; removed: number } }>('/library/rescan', {
      method: 'POST',
    }),

  listTrash: () => request<{ items: Book[] }>('/trash'),
  restoreTrash: (bookIds: string[]) =>
    request<{ restored: number }>('/trash/restore', {
      method: 'POST',
      body: JSON.stringify({ bookIds }),
    }),
  purgeTrash: (bookIds?: string[]) =>
    request<{ purged: number }>(bookIds ? '/trash' : '/trash?all=1', {
      method: 'DELETE',
      body: bookIds ? JSON.stringify({ bookIds }) : undefined,
    }),
  emptyTrash: () => request<{ purged: number }>('/trash?all=1', { method: 'DELETE' }),

  getSettings: () =>
    request<{
      settings: RuntimeSettings
      downloadDirStatuses: DownloadDirStatus[]
      scraperSourceCatalog?: ScraperSourceInfo[]
      bookDir: string
      podcastDir: string
      dataDir: string
      port: string
    }>('/settings'),
  saveSettings: (settings: RuntimeSettings) =>
    request<{ settings: RuntimeSettings; downloadDirStatuses: DownloadDirStatus[] }>('/settings', {
      method: 'PUT',
      body: JSON.stringify(settings),
    }),
  browseDirs: (path = '') =>
    request<BrowseDirsResult>(`/fs/dirs${path ? `?path=${encodeURIComponent(path)}` : ''}`),

  // Podcasts
  podcastCapabilities: () => request<PodcastCapabilities>('/podcasts/capabilities'),
  searchPodcasts: (q: string, country = 'cn', limit = 20) =>
    request<{ items: PodcastSearchResult[] }>(
      `/podcasts/search?q=${encodeURIComponent(q)}&country=${encodeURIComponent(country)}&limit=${limit}`,
    ),
  previewPodcastFeed: (url: string) =>
    request<{ preview: PodcastFeedPreview }>('/podcasts/preview', {
      method: 'POST',
      body: JSON.stringify({ url }),
    }),
  listPodcasts: (q = '', sort: 'recent' | 'title' | 'added' = 'recent') => {
    const sp = new URLSearchParams()
    if (q) sp.set('q', q)
    if (sort) sp.set('sort', sort)
    return request<{ items: Podcast[] }>(`/podcasts?${sp.toString()}`)
  },
  subscribePodcast: (payload: {
    feedUrl: string
    autoDownload?: boolean
    initialDownloadCount?: number
    initialUnplayedCount?: number
    autoDownloadLimit?: number
    retentionCount?: number
  }) =>
    request<{ podcast: Podcast; alreadyExists: boolean }>('/podcasts', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getPodcast: (id: string) =>
    request<{ podcast: Podcast }>(`/podcasts/${encodeURIComponent(id)}`),
  updatePodcast: (
    id: string,
    payload: {
      autoDownload?: boolean
      autoDownloadLimit?: number
      retentionCount?: number
      skipIntroSec?: number
      skipOutroSec?: number
    },
  ) =>
    request<{ podcast: Podcast }>(`/podcasts/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  unsubscribePodcast: (id: string, deleteFiles = false) =>
    request<{ ok: boolean }>(
      `/podcasts/${encodeURIComponent(id)}?deleteFiles=${deleteFiles ? 'true' : 'false'}`,
      { method: 'DELETE' },
    ),
  refreshPodcast: (id: string) =>
    request<{
      result: { podcastId: string; title: string; notModified: boolean; newEpisodes: number; queuedCount: number }
      podcast: Podcast
    }>(`/podcasts/${encodeURIComponent(id)}/refresh`, { method: 'POST' }),
  refreshAllPodcasts: () =>
    request<{ result: { total: number; refreshed: number; newEpisodes: number; errors: number } }>(
      '/podcasts/refresh-all',
      { method: 'POST' },
    ),
  downloadAllPodcastEpisodes: (id: string) =>
    request<{ queued: number }>(`/podcasts/${encodeURIComponent(id)}/download-all`, {
      method: 'POST',
    }),
  listPodcastEpisodes: (
    podcastId: string,
    params: { q?: string; status?: string; order?: 'desc' | 'asc'; offset?: number; limit?: number } = {},
  ) => {
    const sp = new URLSearchParams()
    Object.entries(params).forEach(([k, v]) => {
      if (v !== undefined && v !== '') sp.set(k, String(v))
    })
    return request<{ items: PodcastEpisode[]; total: number; offset: number; limit: number }>(
      `/podcasts/${encodeURIComponent(podcastId)}/episodes?${sp.toString()}`,
    )
  },
  latestPodcastEpisodes: (filter: 'all' | 'unplayed' | 'downloaded' = 'all', offset = 0, limit = 50) =>
    request<{ items: PodcastEpisode[]; total: number }>(
      `/podcast-episodes/latest?filter=${filter}&offset=${offset}&limit=${limit}`,
    ),
  inProgressPodcastEpisodes: (limit = 12) =>
    request<{ items: PodcastEpisode[] }>(`/podcast-episodes/in-progress?limit=${limit}`),
  getPodcastEpisode: (id: string) =>
    request<{ episode: PodcastEpisode }>(`/podcast-episodes/${encodeURIComponent(id)}`),
  downloadPodcastEpisode: (id: string) =>
    request<{ ok: boolean }>(`/podcast-episodes/${encodeURIComponent(id)}/download`, {
      method: 'POST',
    }),
  deletePodcastEpisodeFile: (id: string) =>
    request<{ ok: boolean }>(`/podcast-episodes/${encodeURIComponent(id)}/file`, {
      method: 'DELETE',
    }),
  getPodcastEpisodeProgress: (id: string) =>
    request<{ progress: PodcastProgress | null }>(`/podcast-episodes/${encodeURIComponent(id)}/progress`),

  updatePodcastEpisodeProgress: (
    id: string,
    payload: {
      positionSec: number
      durationSec?: number
      playbackSpeed?: number
      isFinished?: boolean
      clientUpdatedAtMs?: number
      deviceId?: string
      force?: boolean
    },
  ) =>
    request<ProgressSyncResponse<PodcastProgress>>(`/podcast-episodes/${encodeURIComponent(id)}/progress`, {
      method: 'PUT',
      body: JSON.stringify({
        clientUpdatedAtMs: Date.now(),
        deviceId: getWebDeviceId(),
        ...payload,
      }),
    }),

  syncPodcastProgressKeepalive: (
    id: string,
    payload: {
      positionSec: number
      durationSec?: number
      playbackSpeed?: number
      isFinished?: boolean
      clientUpdatedAtMs?: number
      deviceId?: string
      force?: boolean
    },
  ) => {
    const tok = getToken()
    if (!tok) return
    void fetch(`/api/v1/podcast-episodes/${encodeURIComponent(id)}/progress`, {
      method: 'PUT',
      keepalive: true,
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${tok}`,
      },
      body: JSON.stringify({
        clientUpdatedAtMs: Date.now(),
        deviceId: getWebDeviceId(),
        ...payload,
      }),
    }).catch(() => {})
  },
  podcastDownloadStatus: () => request<PodcastDownloadStatus>('/podcasts/download-status'),
  importOPML: (file: File, autoDownload = true, initialDownloadCount = 5, initialUnplayedCount = 5) => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('autoDownload', String(autoDownload))
    fd.append('initialDownloadCount', String(initialDownloadCount))
    fd.append('initialUnplayedCount', String(initialUnplayedCount))
    return request<OPMLImportResult>('/podcasts/import-opml', {
      method: 'POST',
      body: fd,
    })
  },

  // Podcast AI
  getAISettings: () => request<{ settings: AISettingsView }>('/ai/settings'),
  saveAISettings: (payload: AISettingsUpdate) =>
    request<{ settings: AISettingsView }>('/ai/settings', {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  testAISettings: (payload: { target: 'asr' | 'llm' } & AISettingsUpdate) =>
    request<AITestResult>('/ai/settings/test', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getPodcastEpisodeAI: (episodeId: string) =>
    request<{ episode: PodcastEpisode; ai: PodcastEpisodeAI | null; capabilities: AICapabilities }>(
      `/podcast-episodes/${encodeURIComponent(episodeId)}/ai`,
    ),
  transcribePodcastEpisode: (
    episodeId: string,
    payload: { autoSummarize?: boolean; autoTranslate?: boolean; force?: boolean } = {},
  ) =>
    request<{ ai: PodcastEpisodeAI | null; started: boolean }>(
      `/podcast-episodes/${encodeURIComponent(episodeId)}/ai/transcribe`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    ),
  translatePodcastEpisode: (episodeId: string, payload: { targetLang?: string; force?: boolean } = {}) =>
    request<{ ai: PodcastEpisodeAI | null; started: boolean }>(
      `/podcast-episodes/${encodeURIComponent(episodeId)}/ai/translate`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    ),
  summarizePodcastEpisode: (episodeId: string, payload: { force?: boolean } = {}) =>
    request<{ ai: PodcastEpisodeAI | null; started: boolean }>(
      `/podcast-episodes/${encodeURIComponent(episodeId)}/ai/summarize`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    ),
  updatePodcastEpisodeSpeakers: (episodeId: string, speakerNames: Record<string, string>) =>
    request<{ ai: PodcastEpisodeAI }>(
      `/podcast-episodes/${encodeURIComponent(episodeId)}/ai/speakers`,
      {
        method: 'PATCH',
        body: JSON.stringify({ speakerNames }),
      },
    ),
  deletePodcastEpisodeAI: (episodeId: string) =>
    request<{ ok: boolean }>(`/podcast-episodes/${encodeURIComponent(episodeId)}/ai`, {
      method: 'DELETE',
    }),
}

export function formatDuration(sec: number): string {
  if (!sec || sec < 0) return '00:00'
  const s = Math.floor(sec)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const rem = s % 60
  if (h > 0) {
    return `${h}:${String(m).padStart(2, '0')}:${String(rem).padStart(2, '0')}`
  }
  return `${String(m).padStart(2, '0')}:${String(rem).padStart(2, '0')}`
}

export function formatTotalHours(sec: number): string {
  if (!sec || sec <= 0) return '0 分钟'
  const mins = Math.round(sec / 60)
  if (mins < 60) return `${mins} 分钟`
  const h = Math.floor(mins / 60)
  const m = mins % 60
  return m > 0 ? `${h} 小时 ${m} 分` : `${h} 小时`
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = bytes
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}
