import { buildQuery, getWebDeviceId, request, sendKeepalive } from './http'
import type {
  Book,
  BookCandidate,
  Bookmark,
  Episode,
  FacetItem,
  LibraryStats,
  PlaybackProgress,
  ProgressSyncResponse,
} from './types'

export const booksApi = {
  stats: () => request<LibraryStats>('/stats'),

  listBooks: (params: Record<string, string | number | undefined>) =>
    request<{ items: Book[]; total: number }>(`/books?${buildQuery(params)}`),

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
    sendKeepalive(`/books/${encodeURIComponent(bookId)}/progress`, {
      clientUpdatedAtMs: Date.now(),
      deviceId: getWebDeviceId(),
      ...payload,
    })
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
}
