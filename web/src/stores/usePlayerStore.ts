import { create } from 'zustand'
import type { Book, Episode, PlaybackProgress, Podcast, PodcastEpisode, PodcastProgress } from '../api/client'
import {
  playbackEngine,
  type PlaybackSnapshot,
  type PlaybackSpeed,
  type PlayerMode,
  type ProgressSyncEvent,
  type SyncConflictNotice,
  type SyncInvalidation,
  type SyncInvalidationTarget,
} from '../playback'

export type {
  PlaybackSpeed,
  PlayerMode,
  ProgressSyncEvent,
  SyncConflictNotice,
  SyncInvalidation,
  SyncInvalidationTarget,
}

interface PlayerProjectedFields {
  mode: PlayerMode
  book: Book | null
  episodes: Episode[]
  currentEpisode: Episode | null
  podcast: Podcast | null
  podcastEpisodes: PodcastEpisode[]
  podcastQueueTitle: string
  podcastQueueLoading: boolean
  currentPodcastEpisode: PodcastEpisode | null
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

let airPlayPickerHandler: (() => void) | null = null

export function registerAirPlayPicker(fn: (() => void) | null): void {
  airPlayPickerHandler = fn
}

export interface PlayerState extends PlayerProjectedFields {
  airplayAvailable: boolean
  airplayActive: boolean
  setAirPlayState: (partial: { airplayAvailable?: boolean; airplayActive?: boolean }) => void
  showAirPlayPicker: () => void
  playBookEpisode: (
    book: Book,
    episode: Episode,
    startSec?: number,
    cachedEpisodes?: Episode[],
    skipRemoteWrite?: boolean,
  ) => Promise<void>
  resumeBook: (book: Book) => Promise<void>
  relistenBook: (book: Book) => Promise<void>
  markCurrentBookEpisodePlayed: () => Promise<void>
  setBookFinished: (book: Book, finished: boolean) => Promise<{ progress: PlaybackProgress | null; skipped?: boolean }>
  setPodcastEpisodeFinished: (
    episode: PodcastEpisode,
    finished: boolean,
  ) => Promise<{ progress: PodcastProgress | null; skipped?: boolean }>
  playPodcastEpisode: (
    podcast: Podcast | null,
    episode: PodcastEpisode,
    startSec?: number,
    cachedEpisodes?: PodcastEpisode[],
    queueTitle?: string,
  ) => Promise<void>
  playPodcastEpisodeWithAllUnplayed: (
    episode: PodcastEpisode,
    initialQueue: PodcastEpisode[],
    queueTitle?: string,
  ) => Promise<void>
  playFromPodcastQueue: (episodeId: string) => Promise<void>
  removeFromPodcastQueue: (episodeId: string) => Promise<void>
  clearPodcastQueue: () => void
  syncPodcastQueueEpisodes: (episodes: PodcastEpisode[], matchTitle: string) => void
  togglePlay: () => Promise<void>
  setPlaying: (playing: boolean) => void
  setCurrentTime: (sec: number) => void
  setDuration: (sec: number) => void
  setBuffering: (b: boolean) => void
  seekTo: (sec: number) => void
  skipBy: (deltaSec: number) => void
  clearPendingSeek: () => void
  setSpeed: (speed: PlaybackSpeed) => void
  nextEpisode: () => Promise<void>
  prevEpisode: () => Promise<void>
  onAudioEnded: () => Promise<void>
  syncProgressNow: (opts?: { force?: boolean; keepalive?: boolean }) => Promise<void>
  bumpProgressSyncVersion: (target?: SyncInvalidationTarget) => void
  applyRemoteProgressEvent: (evt: ProgressSyncEvent) => void
  resolveSyncConflict: (action: 'acceptRemote' | 'keepLocal') => Promise<void>
  dismissSyncConflict: () => void
  checkActiveMediaRemoteProgress: () => Promise<void>
  updateBookLocally: (updated: Book) => void
  updateBookPrefsLocally: (bookId: string, skipIntroSec: number, skipOutroSec: number) => void
  updatePodcastPrefsLocally: (podcastId: string, skipIntroSec: number, skipOutroSec: number) => void
  stop: () => void
}

function projectSnapshotToState(snap: PlaybackSnapshot): PlayerProjectedFields {
  const active = snap.active
  if (active?.kind === 'podcast') {
    return {
      mode: 'podcast',
      book: null,
      episodes: [],
      currentEpisode: null,
      podcast: active.podcast,
      podcastEpisodes: active.episodes,
      podcastQueueTitle: active.queueTitle,
      podcastQueueLoading: active.queueLoading,
      currentPodcastEpisode: active.currentEpisode,
      playing: snap.playing,
      currentTime: snap.currentTime,
      duration: snap.duration,
      speed: snap.speed,
      buffering: snap.buffering,
      pendingSeekSec: snap.pendingSeekSec,
      progressSyncVersion: snap.progressSyncVersion,
      lastSyncInvalidation: snap.lastSyncInvalidation,
      syncConflict: snap.syncConflict,
      lastLocalActivityAt: snap.lastLocalActivityAt,
    }
  }
  if (active?.kind === 'book') {
    return {
      mode: 'book',
      book: active.book,
      episodes: active.episodes,
      currentEpisode: active.currentEpisode,
      podcast: null,
      podcastEpisodes: [],
      podcastQueueTitle: '',
      podcastQueueLoading: false,
      currentPodcastEpisode: null,
      playing: snap.playing,
      currentTime: snap.currentTime,
      duration: snap.duration,
      speed: snap.speed,
      buffering: snap.buffering,
      pendingSeekSec: snap.pendingSeekSec,
      progressSyncVersion: snap.progressSyncVersion,
      lastSyncInvalidation: snap.lastSyncInvalidation,
      syncConflict: snap.syncConflict,
      lastLocalActivityAt: snap.lastLocalActivityAt,
    }
  }
  return {
    mode: 'book',
    book: null,
    episodes: [],
    currentEpisode: null,
    podcast: null,
    podcastEpisodes: [],
    podcastQueueTitle: '',
    podcastQueueLoading: false,
    currentPodcastEpisode: null,
    playing: snap.playing,
    currentTime: snap.currentTime,
    duration: snap.duration,
    speed: snap.speed,
    buffering: snap.buffering,
    pendingSeekSec: snap.pendingSeekSec,
    progressSyncVersion: snap.progressSyncVersion,
    lastSyncInvalidation: snap.lastSyncInvalidation,
    syncConflict: snap.syncConflict,
    lastLocalActivityAt: snap.lastLocalActivityAt,
  }
}

export const usePlayerStore = create<PlayerState>((set) => ({
  ...projectSnapshotToState(playbackEngine.getSnapshot()),
  airplayAvailable: false,
  airplayActive: false,
  setAirPlayState: (partial) => set((state) => ({ ...state, ...partial })),
  showAirPlayPicker: () => {
    airPlayPickerHandler?.()
  },
  playBookEpisode: playbackEngine.playBookEpisode,
  resumeBook: playbackEngine.resumeBook,
  relistenBook: playbackEngine.relistenBook,
  markCurrentBookEpisodePlayed: playbackEngine.markCurrentBookEpisodePlayed,
  setBookFinished: playbackEngine.setBookFinished,
  setPodcastEpisodeFinished: playbackEngine.setPodcastEpisodeFinished,
  playPodcastEpisode: playbackEngine.playPodcastEpisode,
  playPodcastEpisodeWithAllUnplayed: playbackEngine.playPodcastEpisodeWithAllUnplayed,
  playFromPodcastQueue: playbackEngine.playFromPodcastQueue,
  removeFromPodcastQueue: playbackEngine.removeFromPodcastQueue,
  clearPodcastQueue: playbackEngine.clearPodcastQueue,
  syncPodcastQueueEpisodes: playbackEngine.syncPodcastQueueEpisodes,
  togglePlay: playbackEngine.togglePlay,
  setPlaying: playbackEngine.setPlaying,
  setCurrentTime: playbackEngine.setCurrentTime,
  setDuration: playbackEngine.setDuration,
  setBuffering: playbackEngine.setBuffering,
  seekTo: playbackEngine.seekTo,
  skipBy: playbackEngine.skipBy,
  clearPendingSeek: playbackEngine.clearPendingSeek,
  setSpeed: playbackEngine.setSpeed,
  nextEpisode: playbackEngine.nextEpisode,
  prevEpisode: playbackEngine.prevEpisode,
  onAudioEnded: playbackEngine.onAudioEnded,
  syncProgressNow: playbackEngine.syncProgressNow,
  bumpProgressSyncVersion: playbackEngine.bumpProgressSyncVersion,
  applyRemoteProgressEvent: playbackEngine.applyRemoteProgressEvent,
  resolveSyncConflict: playbackEngine.resolveSyncConflict,
  dismissSyncConflict: playbackEngine.dismissSyncConflict,
  checkActiveMediaRemoteProgress: playbackEngine.checkActiveMediaRemoteProgress,
  updateBookLocally: playbackEngine.updateBookLocally,
  updateBookPrefsLocally: playbackEngine.updateBookPrefsLocally,
  updatePodcastPrefsLocally: playbackEngine.updatePodcastPrefsLocally,
  stop: playbackEngine.stop,
}))

playbackEngine.subscribe((snap) => {
  usePlayerStore.setState(projectSnapshotToState(snap))
})
