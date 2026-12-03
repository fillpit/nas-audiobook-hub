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
  episodePositionSec: number
  totalPositionSec: number
  progressRatio: number
  playbackSpeed: number
  isFinished: boolean
  lastPlayedAt: number
  updatedAt: number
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
    request<{ book: Book; bookmarks: Bookmark[] }>(`/books/${encodeURIComponent(id)}`),
  listEpisodes: (bookId: string, offset = 0, limit = 50, order: 'asc' | 'desc' = 'asc') =>
    request<{ items: Episode[]; total: number }>(
      `/books/${encodeURIComponent(bookId)}/episodes?offset=${offset}&limit=${limit}&order=${order}`,
    ),

  updateProgress: (
    bookId: string,
    payload: {
      episodeId?: string
      episodePositionSec?: number
      totalPositionSec?: number
      playbackSpeed?: number
      isFinished?: boolean
    },
  ) =>
    request<{ progress: PlaybackProgress }>(`/books/${encodeURIComponent(bookId)}/progress`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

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
