import type {
  Book,
  Episode,
  PlaybackProgress,
  Podcast,
  PodcastEpisode,
  PodcastProgress,
  PodcastQueueResponse,
  ProgressSyncResponse,
} from '../api/client'

export type PlaybackSpeed = 0.75 | 1 | 1.25 | 1.5 | 1.75 | 2 | 2.5
export type PlayerMode = 'book' | 'podcast'

export interface ProgressSyncEvent {
  mediaType: 'book' | 'podcast' | 'book_chapters'
  bookId?: string
  podcastId?: string
  episodeId?: string
  episodePositionSec?: number
  totalPositionSec?: number
  positionSec?: number
  durationSec?: number
  progressRatio: number
  isFinished: boolean
  finishCount?: number
  playedEpisodesChanged?: boolean
  playedEpisodeIds?: string[]
  lastPlayedAt: number
  updatedAt: number
  updatedAtMs: number
  deviceId?: string
}

export type SyncInvalidationScope = 'all' | 'book' | 'podcast'

export interface SyncInvalidation {
  seq: number
  scope: SyncInvalidationScope
  bookId?: string
  podcastId?: string
  episodeId?: string
}

export type SyncInvalidationTarget = Omit<SyncInvalidation, 'seq'>

export interface SyncConflictNotice {
  mediaType: 'book' | 'podcast'
  bookId?: string
  podcastId?: string
  episodeId?: string
  episodeLabel?: string
  remotePositionSec: number
  remoteTotalPositionSec?: number
  localPositionSec: number
  isFinished: boolean
  updatedAtMs: number
}

export interface ActiveBookMedia {
  kind: 'book'
  book: Book
  episodes: Episode[]
  currentEpisode: Episode
}

export type PodcastQueueSource =
  | { kind: 'up-next' }
  | { kind: 'context'; label: string }

export interface UpNextQueueState {
  items: PodcastEpisode[]
  loaded: boolean
  loading: boolean
  updatedAt: number
}

export interface ActivePodcastMedia {
  kind: 'podcast'
  podcast: Podcast
  episodes: PodcastEpisode[]
  currentEpisode: PodcastEpisode
  queueSource: PodcastQueueSource
  queueLoading: boolean
}

export type ActiveMedia = ActiveBookMedia | ActivePodcastMedia

export interface PlaybackSnapshot {
  active: ActiveMedia | null
  upNextQueue: UpNextQueueState
  playing: boolean
  currentTime: number
  duration: number
  speed: PlaybackSpeed
  buffering: boolean
  pendingSeekSec: number | null
  progressSyncVersion: number
  lastSyncInvalidation: SyncInvalidation | null
  syncConflict: SyncConflictNotice | null
  lastLocalActivityAt: number
}

export interface PlaybackApiPort {
  listEpisodes: (bookId: string, offset?: number, limit?: number, order?: 'asc' | 'desc') => Promise<{ items: Episode[]; total: number }>
  getBookProgress: (bookId: string) => Promise<{ progress: PlaybackProgress | null; playedEpisodeIds?: string[] }>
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
  ) => Promise<ProgressSyncResponse<PlaybackProgress>>
  syncBookProgressKeepalive: (
    bookId: string,
    payload: {
      episodeId?: string
      episodePositionSec?: number
      totalPositionSec?: number
      playbackSpeed?: number
      isFinished?: boolean
      force?: boolean
    },
  ) => void
  relistenBook: (bookId: string) => Promise<{ progress: PlaybackProgress; playedEpisodeIds: string[] }>
  updatePlayedEpisodes: (
    bookId: string,
    payload: {
      action: 'mark' | 'unmark' | 'mark_up_to' | 'reset'
      episodeId?: string
      episodeIds?: string[]
      includeTarget?: boolean
    },
  ) => Promise<{ playedEpisodeIds: string[] }>
  getPodcast: (id: string) => Promise<{ podcast: Podcast }>
  getPodcastEpisodeProgress: (id: string) => Promise<{ progress: PodcastProgress | null }>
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
  ) => Promise<ProgressSyncResponse<PodcastProgress>>
  syncPodcastProgressKeepalive: (
    id: string,
    payload: {
      positionSec: number
      durationSec?: number
      playbackSpeed?: number
      isFinished?: boolean
      force?: boolean
    },
  ) => void
  latestPodcastEpisodes: (
    filter?: 'all' | 'unplayed' | 'downloaded',
    offset?: number,
    limit?: number,
  ) => Promise<{ items: PodcastEpisode[]; total: number }>
  getPodcastQueue: () => Promise<PodcastQueueResponse>
  savePodcastQueue: (episodeIds: string[]) => Promise<PodcastQueueResponse>
  enqueuePodcastQueueItem: (episodeId: string, position?: 'next' | 'last') => Promise<PodcastQueueResponse>
  removePodcastQueueItem: (episodeId: string) => Promise<PodcastQueueResponse>
  clearPodcastQueue: () => Promise<PodcastQueueResponse>
}

export interface PlaybackClock {
  now: () => number
}

export type TimerHandle = unknown

export interface PlaybackScheduler {
  setTimeout: (fn: () => void, delayMs: number) => TimerHandle
  clearTimeout: (handle: TimerHandle) => void
}

export interface EventSourceLike {
  onopen: ((ev: Event) => void) | null
  onerror: ((ev: Event) => void) | null
  addEventListener: (type: string, listener: (ev: MessageEvent) => void) => void
  close: () => void
}

export type EventSourceFactory = (url: string) => EventSourceLike

export interface BrowserLifecyclePort {
  isHidden: () => boolean
  onVisibilityChange: (cb: () => void) => () => void
  onFocus: (cb: () => void) => () => void
  onPageHide: (cb: () => void) => () => void
}

export interface PlayerBarView {
  isPodcast: boolean
  totalCount: number
  currentIdx: number
  hasPrev: boolean
  hasNext: boolean
  maxDur: number
  epTitle: string
  pubDateLabel: string
  queueLabel: string
}
