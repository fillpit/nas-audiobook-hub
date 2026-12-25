import { request } from './http'
import type {
  Book,
  BookCandidate,
  BrowseDirsResult,
  CreateUserPayload,
  DownloadDirStatus,
  DownloadPreviewResult,
  DownloadProcessProgress,
  RuntimeSettings,
  ScrapeLog,
  ScraperSourceInfo,
  TranscodeCacheStats,
  UpdateUserPayload,
  User,
} from './types'

export const adminApi = {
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
      transcodeCache?: TranscodeCacheStats
    }>('/settings'),

  getTranscodeCacheStats: () => request<TranscodeCacheStats>('/cache/transcode'),

  clearTranscodeCache: () =>
    request<{ removed: number; freedBytes: number; stats: TranscodeCacheStats }>(
      '/cache/transcode',
      { method: 'DELETE' },
    ),

  saveSettings: (settings: RuntimeSettings) =>
    request<{ settings: RuntimeSettings; downloadDirStatuses: DownloadDirStatus[] }>('/settings', {
      method: 'PUT',
      body: JSON.stringify(settings),
    }),

  browseDirs: (path = '') =>
    request<BrowseDirsResult>(`/fs/dirs${path ? `?path=${encodeURIComponent(path)}` : ''}`),

  listUsers: () => request<{ items: User[] }>('/users'),

  createUser: (payload: CreateUserPayload) =>
    request<{ user: User }>('/users', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  updateUser: (id: string, payload: UpdateUserPayload) =>
    request<{ user: User }>(`/users/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),

  resetUserPassword: (id: string, newPassword: string) =>
    request<{ ok: boolean; user: User; token?: string }>(
      `/users/${encodeURIComponent(id)}/password`,
      {
        method: 'POST',
        body: JSON.stringify({ newPassword }),
      },
    ),

  revokeUserTokens: (id: string) =>
    request<{ ok: boolean; user: User }>(
      `/users/${encodeURIComponent(id)}/revoke-tokens`,
      { method: 'POST' },
    ),

  deleteUser: (id: string) =>
    request<{ ok: boolean }>(`/users/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
}
