import { buildQuery, getWebDeviceId, request, sendKeepalive } from './http'
import type {
  OPMLImportResult,
  Podcast,
  PodcastCapabilities,
  PodcastDownloadStatus,
  PodcastEpisode,
  PodcastFeedPreview,
  PodcastProgress,
  PodcastQueueResponse,
  PodcastSearchResult,
  ProgressSyncResponse,
} from './types'

export const podcastsApi = {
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

  listPodcasts: (q = '', sort: 'recent' | 'title' | 'added' = 'recent') =>
    request<{ items: Podcast[] }>(`/podcasts?${buildQuery({ q, sort })}`),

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
  ) =>
    request<{ items: PodcastEpisode[]; total: number; offset: number; limit: number }>(
      `/podcasts/${encodeURIComponent(podcastId)}/episodes?${buildQuery(params)}`,
    ),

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
    sendKeepalive(`/podcast-episodes/${encodeURIComponent(id)}/progress`, {
      clientUpdatedAtMs: Date.now(),
      deviceId: getWebDeviceId(),
      ...payload,
    })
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

  getPodcastQueue: () => request<PodcastQueueResponse>('/podcast-queue'),

  savePodcastQueue: (episodeIds: string[]) =>
    request<PodcastQueueResponse>('/podcast-queue', {
      method: 'PUT',
      body: JSON.stringify({ episodeIds }),
    }),

  enqueuePodcastQueueItem: (episodeId: string, position: 'next' | 'last' = 'last') =>
    request<PodcastQueueResponse>('/podcast-queue/items', {
      method: 'POST',
      body: JSON.stringify({ episodeId, position }),
    }),

  removePodcastQueueItem: (episodeId: string) =>
    request<PodcastQueueResponse>(`/podcast-queue/items/${encodeURIComponent(episodeId)}`, {
      method: 'DELETE',
    }),

  clearPodcastQueue: () =>
    request<PodcastQueueResponse>('/podcast-queue', { method: 'DELETE' }),
}
