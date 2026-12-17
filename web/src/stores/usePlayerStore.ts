import { create } from 'zustand'
import {
  api,
  getWebDeviceId,
  type Book,
  type Episode,
  type PlaybackProgress,
  type Podcast,
  type PodcastEpisode,
  type PodcastProgress,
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

interface PlayerState {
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
  syncConflict: SyncConflictNotice | null
  lastLocalActivityAt: number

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
  bumpProgressSyncVersion: () => void
  applyRemoteProgressEvent: (evt: ProgressSyncEvent) => void
  resolveSyncConflict: (action: 'acceptRemote' | 'keepLocal') => Promise<void>
  dismissSyncConflict: () => void
  checkActiveMediaRemoteProgress: () => Promise<void>
  updateBookLocally: (updated: Book) => void
  updateBookPrefsLocally: (bookId: string, skipIntroSec: number, skipOutroSec: number) => void
  updatePodcastPrefsLocally: (podcastId: string, skipIntroSec: number, skipOutroSec: number) => void
  stop: () => void
}

const podcastCache = new Map<string, Podcast>()
let podcastQueueReqSeq = 0

function dedupePodcastEpisodes(items: PodcastEpisode[], ensureEpisode?: PodcastEpisode): PodcastEpisode[] {
  const seen = new Set<string>()
  const out: PodcastEpisode[] = []
  for (const item of items) {
    if (!item?.id || seen.has(item.id)) continue
    seen.add(item.id)
    out.push(item)
  }
  if (ensureEpisode?.id && !seen.has(ensureEpisode.id)) {
    out.unshift(ensureEpisode)
  }
  return out
}

function buildFallbackPodcast(episode: PodcastEpisode): Podcast {
  return {
    id: episode.podcastId,
    feedUrl: '',
    title: episode.podcastTitle || '播客节目',
    author: episode.podcastAuthor || '',
    description: '',
    link: '',
    language: '',
    category: '',
    explicit: false,
    imageUrl: episode.imageUrl || '',
    coverArtId: episode.podcastCoverArtId || '',
    relDir: '',
    autoDownload: true,
    autoDownloadLimit: 0,
    retentionCount: 0,
    skipIntroSec: 0,
    skipOutroSec: 0,
    lastFetchedAt: 0,
    lastEpisodeAt: 0,
    lastError: '',
    episodeCount: 0,
    downloadedCount: 0,
    totalSize: 0,
    createdAt: 0,
    updatedAt: 0,
  }
}

function normalizeSpeed(raw: number | undefined, fallback: PlaybackSpeed): PlaybackSpeed {
  if (raw && [0.75, 1, 1.25, 1.5, 1.75, 2, 2.5].includes(raw)) {
    return raw as PlaybackSpeed
  }
  return fallback
}

let seekSyncTimer: ReturnType<typeof setTimeout> | null = null

function scheduleDebouncedSeekSync(syncFn: (opts?: { force?: boolean }) => Promise<void>) {
  if (seekSyncTimer) {
    clearTimeout(seekSyncTimer)
  }
  seekSyncTimer = setTimeout(() => {
    seekSyncTimer = null
    void syncFn({ force: true })
  }, 800)
}

function bookProgressToEvent(p: PlaybackProgress): ProgressSyncEvent {
  return {
    mediaType: 'book',
    bookId: p.bookId,
    episodeId: p.currentEpisodeId,
    episodePositionSec: p.episodePositionSec,
    totalPositionSec: p.totalPositionSec,
    progressRatio: p.progressRatio,
    isFinished: p.isFinished,
    finishCount: p.finishCount,
    lastPlayedAt: p.lastPlayedAt,
    updatedAt: p.updatedAt,
    updatedAtMs: p.updatedAtMs || p.updatedAt * 1000,
    deviceId: p.deviceId,
  }
}

function podcastProgressToEvent(p: PodcastProgress): ProgressSyncEvent {
  return {
    mediaType: 'podcast',
    podcastId: p.podcastId,
    episodeId: p.episodeId,
    positionSec: p.positionSec,
    durationSec: p.durationSec,
    progressRatio: p.progressRatio,
    isFinished: p.isFinished,
    finishCount: p.finishCount,
    lastPlayedAt: p.lastPlayedAt,
    updatedAt: p.updatedAt,
    updatedAtMs: p.updatedAtMs || p.updatedAt * 1000,
    deviceId: p.deviceId,
  }
}

export const usePlayerStore = create<PlayerState>((set, get) => ({
  mode: 'book',
  book: null,
  episodes: [],
  currentEpisode: null,
  podcast: null,
  podcastEpisodes: [],
  podcastQueueTitle: '',
  podcastQueueLoading: false,
  currentPodcastEpisode: null,
  playing: false,
  currentTime: 0,
  duration: 0,
  speed: 1,
  buffering: false,
  pendingSeekSec: null,
  progressSyncVersion: 0,
  syncConflict: null,
  lastLocalActivityAt: 0,

  playBookEpisode: async (book, episode, startSec, cachedEpisodes, skipRemoteWrite = false) => {
    let eps = cachedEpisodes && cachedEpisodes.length > 0 ? cachedEpisodes : get().episodes
    if (get().book?.id !== book.id || eps.length === 0 || eps[0]?.bookId !== book.id) {
      try {
        const res = await api.listEpisodes(book.id, 0, 5000, 'asc')
        eps = res.items
      } catch {
        eps = [episode]
      }
    }

    let initialPos = startSec ?? 0
    if (initialPos === 0 && book.skipIntroSec > 0) {
      initialPos = book.skipIntroSec
    }
    const speed = normalizeSpeed(book.progress?.playbackSpeed, get().speed)
    const preservedFinishCount =
      book.progress?.finishCount ?? (book.progress?.isFinished ? 1 : 0)
    const optimisticProgress: PlaybackProgress = {
      username: book.progress?.username || '',
      bookId: book.id,
      currentEpisodeId: episode.id,
      currentEpisodeIndex: episode.indexNum,
      episodePositionSec: initialPos,
      totalPositionSec: Math.max(0, (episode.startOffset || 0) + initialPos),
      progressRatio:
        book.totalDuration > 0
          ? Math.min(1, Math.max(0, ((episode.startOffset || 0) + initialPos) / book.totalDuration))
          : 0,
      playbackSpeed: speed,
      isFinished: false,
      finishCount: preservedFinishCount,
      lastPlayedAt: Math.floor(Date.now() / 1000),
      updatedAt: Math.floor(Date.now() / 1000),
      updatedAtMs: Date.now(),
    }

    set({
      mode: 'book',
      book: { ...book, progress: optimisticProgress },
      episodes: eps,
      currentEpisode: episode,
      podcast: null,
      podcastEpisodes: [],
      podcastQueueTitle: '',
      podcastQueueLoading: false,
      currentPodcastEpisode: null,
      playing: true,
      currentTime: initialPos,
      duration: episode.duration || 0,
      speed,
      pendingSeekSec: initialPos > 0 ? initialPos : null,
      syncConflict: null,
      lastLocalActivityAt: Date.now(),
    })

    if (!skipRemoteWrite) {
      try {
        const res = await api.updateProgress(book.id, {
          episodeId: episode.id,
          episodePositionSec: initialPos,
          playbackSpeed: speed,
          isFinished: false,
          force: true,
        })
        if (res.progress) {
          set((cur) => ({
            book: cur.book && cur.book.id === book.id ? { ...cur.book, progress: res.progress } : cur.book,
            progressSyncVersion: cur.progressSyncVersion + 1,
          }))
        }
      } catch {
        // ignore transient sync error
      }
    }
  },

  relistenBook: async (book) => {
    const [epRes, relistenRes] = await Promise.all([
      api.listEpisodes(book.id, 0, 5000, 'asc'),
      api.relistenBook(book.id).catch(() => null),
    ])
    const eps = epRes.items
    if (eps.length === 0) return

    const relistenProg: PlaybackProgress = relistenRes?.progress ?? {
      username: book.progress?.username || '',
      bookId: book.id,
      currentEpisodeId: eps[0].id,
      currentEpisodeIndex: eps[0].indexNum,
      episodePositionSec: 0,
      totalPositionSec: 0,
      progressRatio: 0,
      playbackSpeed: book.progress?.playbackSpeed ?? get().speed,
      isFinished: false,
      finishCount: Math.max(1, book.progress?.finishCount ?? (book.progress?.isFinished ? 1 : 0)),
      lastPlayedAt: Math.floor(Date.now() / 1000),
      updatedAt: Math.floor(Date.now() / 1000),
      updatedAtMs: Date.now(),
    }
    const bookWithRelisten: Book = { ...book, progress: relistenProg }
    const startPos = book.skipIntroSec || 0
    await get().playBookEpisode(bookWithRelisten, eps[0], startPos, eps, startPos <= 0)
    get().bumpProgressSyncVersion()
  },

  resumeBook: async (book) => {
    const [epRes, progRes] = await Promise.all([
      api.listEpisodes(book.id, 0, 5000, 'asc'),
      api.getBookProgress(book.id).catch(() => ({ progress: book.progress ?? null })),
    ])
    const eps = epRes.items
    if (eps.length === 0) return

    const latestProgress = progRes.progress ?? book.progress
    const bookWithLatest: Book = latestProgress ? { ...book, progress: latestProgress } : book

    if (latestProgress?.isFinished) {
      await get().relistenBook(bookWithLatest)
      return
    }

    let targetEp = eps[0]
    let startPos = book.skipIntroSec || 0
    if (latestProgress?.currentEpisodeId) {
      const found = eps.find((e) => e.id === latestProgress.currentEpisodeId)
      if (found) {
        targetEp = found
        startPos = latestProgress.episodePositionSec || 0
      }
    }
    await get().playBookEpisode(bookWithLatest, targetEp, startPos, eps, true)
  },

  markCurrentBookEpisodePlayed: async () => {
    const st = get()
    if (st.mode !== 'book' || !st.book || !st.currentEpisode) return
    try {
      await api.updatePlayedEpisodes(st.book.id, {
        action: 'mark',
        episodeId: st.currentEpisode.id,
      })
      get().bumpProgressSyncVersion()
    } catch {
      // ignore transient error
    }
  },

  playPodcastEpisode: async (podcastInput, episode, startSec, cachedEpisodes, queueTitle) => {
    const hasExplicitQueue = Boolean(cachedEpisodes && cachedEpisodes.length > 0)
    if (hasExplicitQueue) {
      podcastQueueReqSeq += 1
    }

    if (podcastInput && podcastInput.id === episode.podcastId) {
      podcastCache.set(podcastInput.id, podcastInput)
    }

    const cachedPod =
      podcastInput && podcastInput.id === episode.podcastId
        ? podcastInput
        : podcastCache.get(episode.podcastId)

    const [fetchedPod, progRes] = await Promise.all([
      cachedPod
        ? Promise.resolve(cachedPod)
        : api
            .getPodcast(episode.podcastId)
            .then((res) => {
              podcastCache.set(res.podcast.id, res.podcast)
              return res.podcast
            })
            .catch(() => null),
      startSec === undefined
        ? api.getPodcastEpisodeProgress(episode.id).catch(() => null)
        : Promise.resolve(null),
    ])

    const pod = fetchedPod ?? buildFallbackPodcast(episode)

    const prevState = get()
    const isSwitchingInExistingQueue =
      !hasExplicitQueue && prevState.podcastEpisodes.some((e) => e.id === episode.id)

    let eps: PodcastEpisode[]
    let nextQueueTitle: string
    let nextQueueLoading: boolean
    if (hasExplicitQueue) {
      eps = dedupePodcastEpisodes(cachedEpisodes!, episode)
      nextQueueTitle = queueTitle ?? (pod.title || '播客列表')
      nextQueueLoading = false
    } else if (isSwitchingInExistingQueue) {
      eps = prevState.podcastEpisodes
      nextQueueTitle = queueTitle ?? (prevState.podcastQueueTitle || pod.title)
      nextQueueLoading = prevState.podcastQueueLoading
    } else {
      podcastQueueReqSeq += 1
      eps = [episode]
      nextQueueTitle = queueTitle ?? pod.title
      nextQueueLoading = false
    }

    let latestProg = episode.progress
    if (progRes?.progress) {
      latestProg = progRes.progress
    }

    let initialPos = startSec ?? 0
    if (startSec === undefined) {
      if (latestProg && !latestProg.isFinished && latestProg.positionSec > 0) {
        initialPos = latestProg.positionSec
      } else if (pod.skipIntroSec > 0) {
        initialPos = pod.skipIntroSec
      }
    }
    const speed = normalizeSpeed(latestProg?.playbackSpeed, get().speed)
    const episodeWithLatest: PodcastEpisode = latestProg ? { ...episode, progress: latestProg } : episode
    const syncedEps = eps.map((item) => (item.id === episodeWithLatest.id ? episodeWithLatest : item))

    set({
      mode: 'podcast',
      book: null,
      episodes: [],
      currentEpisode: null,
      podcast: pod,
      podcastEpisodes: syncedEps,
      podcastQueueTitle: nextQueueTitle,
      podcastQueueLoading: nextQueueLoading,
      currentPodcastEpisode: episodeWithLatest,
      playing: true,
      currentTime: initialPos,
      duration: episode.duration || 0,
      speed,
      pendingSeekSec: initialPos > 0 ? initialPos : null,
      syncConflict: null,
      lastLocalActivityAt: Date.now(),
    })

    if (startSec !== undefined) {
      try {
        await api.updatePodcastEpisodeProgress(episode.id, {
          positionSec: initialPos,
          durationSec: episode.duration || 0,
          playbackSpeed: speed,
          force: true,
        })
      } catch {
        // ignore transient sync error
      }
    }
  },

  playPodcastEpisodeWithAllUnplayed: async (episode, initialQueue, queueTitle = '最新未听单集') => {
    const reqId = ++podcastQueueReqSeq
    const seedQueue = dedupePodcastEpisodes(initialQueue, episode)

    await get().playPodcastEpisode(null, episode, undefined, seedQueue, queueTitle)
    // playPodcastEpisode increments podcastQueueReqSeq when explicit queue is passed, so re-pin reqId after it.
    if (get().mode !== 'podcast' || get().currentPodcastEpisode?.id !== episode.id) {
      return
    }
    const activeReqId = ++podcastQueueReqSeq
    void reqId // keep explicit reference clear
    set({ podcastQueueTitle: queueTitle, podcastQueueLoading: true })

    try {
      const collected: PodcastEpisode[] = []
      let offset = 0
      const pageSize = 500
      const maxTotal = 1000
      while (collected.length < maxTotal) {
        const res = await api.latestPodcastEpisodes('unplayed', offset, pageSize)
        if (podcastQueueReqSeq !== activeReqId || get().mode !== 'podcast') return
        const batch = res.items || []
        collected.push(...batch)
        offset += batch.length
        if (batch.length === 0 || collected.length >= (res.total || 0) || batch.length < pageSize) {
          break
        }
      }

      if (podcastQueueReqSeq !== activeReqId || get().mode !== 'podcast') return
      const curEp = get().currentPodcastEpisode
      const merged = dedupePodcastEpisodes(collected.length > 0 ? collected : seedQueue, curEp ?? episode).map((item) =>
        curEp && item.id === curEp.id ? curEp : item,
      )
      set({ podcastEpisodes: merged, podcastQueueLoading: false })
    } catch {
      if (podcastQueueReqSeq === activeReqId) {
        set({ podcastQueueLoading: false })
      }
    }
  },

  playFromPodcastQueue: async (episodeId) => {
    const st = get()
    const target = st.podcastEpisodes.find((e) => e.id === episodeId)
    if (!target) return
    if (st.mode === 'podcast' && st.currentPodcastEpisode?.id === episodeId) {
      await st.togglePlay()
      return
    }
    const nextPod = st.podcast?.id === target.podcastId ? st.podcast : null
    await st.playPodcastEpisode(nextPod, target, undefined, st.podcastEpisodes, st.podcastQueueTitle)
  },

  removeFromPodcastQueue: async (episodeId) => {
    const st = get()
    const idx = st.podcastEpisodes.findIndex((e) => e.id === episodeId)
    if (idx < 0) return
    const nextList = st.podcastEpisodes.filter((e) => e.id !== episodeId)
    const isCurrent = st.mode === 'podcast' && st.currentPodcastEpisode?.id === episodeId
    if (!isCurrent) {
      set({ podcastEpisodes: nextList })
      return
    }
    if (nextList.length === 0) {
      st.stop()
      return
    }
    const nextTarget = nextList[Math.min(idx, nextList.length - 1)]
    set({ podcastEpisodes: nextList })
    const nextPod = st.podcast?.id === nextTarget.podcastId ? st.podcast : null
    await st.playPodcastEpisode(nextPod, nextTarget, undefined, nextList, st.podcastQueueTitle)
  },

  clearPodcastQueue: () => {
    podcastQueueReqSeq += 1
    get().stop()
  },

  togglePlay: async () => {
    const st = get()
    const next = !st.playing
    if (next) {
      const idleMs = Date.now() - st.lastLocalActivityAt
      if (idleMs >= 5000) {
        await st.checkActiveMediaRemoteProgress()
      }
      set({ playing: true, lastLocalActivityAt: Date.now() })
    } else {
      set({ playing: false, lastLocalActivityAt: Date.now() })
      await get().syncProgressNow()
    }
  },

  setPlaying: (playing) => set({ playing }),
  setCurrentTime: (currentTime) =>
    set((s) => ({
      currentTime,
      lastLocalActivityAt: s.playing ? Date.now() : s.lastLocalActivityAt,
    })),
  setDuration: (duration) => set({ duration }),
  setBuffering: (buffering) => set({ buffering }),

  seekTo: (sec) => {
    const clamped = Math.max(0, sec)
    set({
      pendingSeekSec: clamped,
      currentTime: clamped,
      syncConflict: null,
      lastLocalActivityAt: Date.now(),
    })
    scheduleDebouncedSeekSync(get().syncProgressNow)
  },

  skipBy: (deltaSec) => {
    const st = get()
    const fallbackDur =
      st.mode === 'podcast' ? st.currentPodcastEpisode?.duration || 999999 : st.currentEpisode?.duration || 999999
    const maxD = st.duration > 0 ? st.duration : fallbackDur
    const target = Math.max(0, Math.min(maxD, st.currentTime + deltaSec))
    set({
      pendingSeekSec: target,
      currentTime: target,
      syncConflict: null,
      lastLocalActivityAt: Date.now(),
    })
    scheduleDebouncedSeekSync(get().syncProgressNow)
  },

  clearPendingSeek: () => set({ pendingSeekSec: null }),

  setSpeed: (speed) => {
    set({ speed })
    const st = get()
    if (st.mode === 'podcast' && st.currentPodcastEpisode) {
      void api.updatePodcastEpisodeProgress(st.currentPodcastEpisode.id, {
        positionSec: st.currentTime,
        durationSec: st.duration || st.currentPodcastEpisode.duration || 0,
        playbackSpeed: speed,
      })
    } else if (st.book && st.currentEpisode) {
      void api.updateProgress(st.book.id, {
        episodeId: st.currentEpisode.id,
        episodePositionSec: st.currentTime,
        playbackSpeed: speed,
      })
    }
  },

  nextEpisode: async () => {
    const st = get()
    if (st.mode === 'podcast') {
      if (!st.currentPodcastEpisode || st.podcastEpisodes.length === 0) return
      const idx = st.podcastEpisodes.findIndex((e) => e.id === st.currentPodcastEpisode?.id)
      if (idx >= 0 && idx + 1 < st.podcastEpisodes.length) {
        const nextEp = st.podcastEpisodes[idx + 1]
        const nextPod = st.podcast?.id === nextEp.podcastId ? st.podcast : null
        await st.playPodcastEpisode(nextPod, nextEp, undefined, st.podcastEpisodes, st.podcastQueueTitle)
      }
      return
    }
    if (!st.book || !st.currentEpisode || st.episodes.length === 0) return
    const idx = st.episodes.findIndex((e) => e.id === st.currentEpisode?.id)
    if (idx >= 0 && idx + 1 < st.episodes.length) {
      const nextEp = st.episodes[idx + 1]
      await st.playBookEpisode(st.book, nextEp, st.book.skipIntroSec || 0, st.episodes)
    } else {
      set({ playing: false })
      try {
        const res = await api.updateProgress(st.book.id, {
          episodeId: st.currentEpisode.id,
          episodePositionSec: st.currentEpisode.duration || st.duration || st.currentTime,
          isFinished: true,
          force: true,
        })
        if (res.progress) {
          set((cur) => ({
            book: cur.book && cur.book.id === st.book?.id ? { ...cur.book, progress: res.progress } : cur.book,
            progressSyncVersion: cur.progressSyncVersion + 1,
          }))
        }
      } catch {
        // ignore
      }
    }
  },

  prevEpisode: async () => {
    const st = get()
    if (st.mode === 'podcast') {
      if (!st.currentPodcastEpisode || st.podcastEpisodes.length === 0) return
      const idx = st.podcastEpisodes.findIndex((e) => e.id === st.currentPodcastEpisode?.id)
      if (idx > 0) {
        const prevEp = st.podcastEpisodes[idx - 1]
        const prevPod = st.podcast?.id === prevEp.podcastId ? st.podcast : null
        await st.playPodcastEpisode(prevPod, prevEp, undefined, st.podcastEpisodes, st.podcastQueueTitle)
      }
      return
    }
    if (!st.book || !st.currentEpisode || st.episodes.length === 0) return
    const idx = st.episodes.findIndex((e) => e.id === st.currentEpisode?.id)
    if (idx > 0) {
      const prevEp = st.episodes[idx - 1]
      await st.playBookEpisode(st.book, prevEp, st.book.skipIntroSec || 0, st.episodes)
    }
  },

  onAudioEnded: async () => {
    const st = get()
    if (st.mode === 'podcast') {
      const finishedEp = st.currentPodcastEpisode
      if (!finishedEp) return
      const dur = st.duration || finishedEp.duration || st.currentTime
      let updatedProg = finishedEp.progress
      try {
        const res = await api.updatePodcastEpisodeProgress(finishedEp.id, {
          positionSec: dur,
          durationSec: dur,
          playbackSpeed: st.speed,
          isFinished: true,
          force: true,
        })
        if (res.progress) {
          updatedProg = res.progress
        }
      } catch {
        // ignore
      }

      set((cur) => ({
        progressSyncVersion: cur.progressSyncVersion + 1,
        podcastEpisodes: cur.podcastEpisodes.map((ep) =>
          ep.id === finishedEp.id
            ? {
                ...ep,
                progress: updatedProg
                  ? { ...updatedProg, isFinished: true }
                  : {
                      username: '',
                      podcastId: ep.podcastId,
                      episodeId: ep.id,
                      positionSec: dur,
                      durationSec: dur,
                      progressRatio: 1,
                      playbackSpeed: cur.speed,
                      isFinished: true,
                      lastPlayedAt: Math.floor(Date.now() / 1000),
                      updatedAt: Math.floor(Date.now() / 1000),
                      updatedAtMs: Date.now(),
                    },
              }
            : ep,
        ),
      }))

      const latest = get()
      if (latest.mode !== 'podcast' || latest.currentPodcastEpisode?.id !== finishedEp.id) {
        return
      }
      const idx = latest.podcastEpisodes.findIndex((e) => e.id === finishedEp.id)
      if (idx >= 0 && idx + 1 < latest.podcastEpisodes.length) {
        const nextEp = latest.podcastEpisodes[idx + 1]
        const nextPod = latest.podcast?.id === nextEp.podcastId ? latest.podcast : null
        await latest.playPodcastEpisode(nextPod, nextEp, undefined, latest.podcastEpisodes, latest.podcastQueueTitle)
      } else {
        set({ playing: false })
      }
      return
    }
    await st.markCurrentBookEpisodePlayed()
    await get().nextEpisode()
  },

  syncProgressNow: async (opts) => {
    const st = get()
    const force = opts?.force ?? false
    const keepalive = opts?.keepalive ?? false

    if (st.mode === 'podcast') {
      if (!st.currentPodcastEpisode) return
      const payload = {
        positionSec: st.currentTime,
        durationSec: st.duration || st.currentPodcastEpisode.duration || 0,
        playbackSpeed: st.speed,
        force,
      }
      if (keepalive) {
        api.syncPodcastProgressKeepalive(st.currentPodcastEpisode.id, payload)
        return
      }
      try {
        const res = await api.updatePodcastEpisodeProgress(st.currentPodcastEpisode.id, payload)
        if (res.stale && res.progress) {
          get().applyRemoteProgressEvent(podcastProgressToEvent(res.progress))
        }
      } catch {
        // ignore
      }
      return
    }

    if (!st.book || !st.currentEpisode) return
    const payload = {
      episodeId: st.currentEpisode.id,
      episodePositionSec: st.currentTime,
      playbackSpeed: st.speed,
      isFinished: false,
      force,
    }
    if (keepalive) {
      api.syncBookProgressKeepalive(st.book.id, payload)
      return
    }
    try {
      const res = await api.updateProgress(st.book.id, payload)
      if (res.stale && res.progress) {
        get().applyRemoteProgressEvent(bookProgressToEvent(res.progress))
      } else if (res.progress) {
        set((cur) => ({
          book: cur.book && cur.book.id === st.book?.id ? { ...cur.book, progress: res.progress } : cur.book,
        }))
      }
    } catch {
      // ignore
    }
  },

  bumpProgressSyncVersion: () => set((s) => ({ progressSyncVersion: s.progressSyncVersion + 1 })),

  applyRemoteProgressEvent: (evt) => {
    const myDeviceId = getWebDeviceId()
    if (evt.deviceId && evt.deviceId === myDeviceId) {
      return
    }

    const st = get()
    set({ progressSyncVersion: st.progressSyncVersion + 1 })

    if (evt.mediaType === 'book_chapters') {
      return
    }

    if (evt.mediaType === 'podcast') {
      if (st.mode !== 'podcast' || !st.currentPodcastEpisode || st.currentPodcastEpisode.id !== evt.episodeId) {
        return
      }
      const remotePos = evt.positionSec ?? 0
      const updatedProgress: PodcastProgress = {
        username: st.currentPodcastEpisode.progress?.username || '',
        podcastId: evt.podcastId || st.currentPodcastEpisode.podcastId,
        episodeId: evt.episodeId || st.currentPodcastEpisode.id,
        positionSec: remotePos,
        durationSec: evt.durationSec ?? st.currentPodcastEpisode.duration ?? 0,
        progressRatio: evt.progressRatio,
        playbackSpeed: st.currentPodcastEpisode.progress?.playbackSpeed ?? st.speed,
        isFinished: evt.isFinished,
        lastPlayedAt: evt.lastPlayedAt,
        updatedAt: evt.updatedAt,
        updatedAtMs: evt.updatedAtMs,
        deviceId: evt.deviceId,
      }
      const diff = Math.abs(remotePos - st.currentTime)
      const finishedChanged = (st.currentPodcastEpisode.progress?.isFinished ?? false) !== evt.isFinished

      set({
        currentPodcastEpisode: { ...st.currentPodcastEpisode, progress: updatedProgress },
      })

      if (diff <= 5 && !finishedChanged) {
        return
      }

      if (!st.playing) {
        set({
          currentTime: remotePos,
          pendingSeekSec: remotePos,
          syncConflict: null,
        })
      } else {
        set({
          syncConflict: {
            mediaType: 'podcast',
            podcastId: updatedProgress.podcastId,
            episodeId: updatedProgress.episodeId,
            remotePositionSec: remotePos,
            localPositionSec: st.currentTime,
            isFinished: evt.isFinished,
            updatedAtMs: evt.updatedAtMs,
          },
        })
      }
      return
    }

    // Book event
    if (st.mode !== 'book' || !st.book || st.book.id !== evt.bookId) {
      return
    }
    const remoteEpId = evt.episodeId || st.currentEpisode?.id || ''
    const remoteEpPos = evt.episodePositionSec ?? 0
    const updatedProgress: PlaybackProgress = {
      username: st.book.progress?.username || '',
      bookId: st.book.id,
      currentEpisodeId: remoteEpId,
      episodePositionSec: remoteEpPos,
      totalPositionSec: evt.totalPositionSec ?? 0,
      progressRatio: evt.progressRatio,
      playbackSpeed: st.book.progress?.playbackSpeed ?? st.speed,
      isFinished: evt.isFinished,
      finishCount: evt.finishCount ?? st.book.progress?.finishCount,
      lastPlayedAt: evt.lastPlayedAt,
      updatedAt: evt.updatedAt,
      updatedAtMs: evt.updatedAtMs,
      deviceId: evt.deviceId,
    }

    const crossEpisode = Boolean(remoteEpId && st.currentEpisode && remoteEpId !== st.currentEpisode.id)
    const diff = crossEpisode ? 999 : Math.abs(remoteEpPos - st.currentTime)
    const finishedChanged = (st.book.progress?.isFinished ?? false) !== evt.isFinished

    set({
      book: { ...st.book, progress: updatedProgress },
    })

    if (!crossEpisode && diff <= 5 && !finishedChanged) {
      return
    }

    const targetEp = remoteEpId ? st.episodes.find((e) => e.id === remoteEpId) : undefined

    if (!st.playing) {
      if (crossEpisode && targetEp) {
        set({
          currentEpisode: targetEp,
          duration: targetEp.duration || 0,
          currentTime: remoteEpPos,
          pendingSeekSec: remoteEpPos,
          syncConflict: null,
        })
      } else if (!crossEpisode) {
        set({
          currentTime: remoteEpPos,
          pendingSeekSec: remoteEpPos,
          syncConflict: null,
        })
      }
    } else {
      set({
        syncConflict: {
          mediaType: 'book',
          bookId: st.book.id,
          episodeId: remoteEpId,
          episodeLabel: targetEp ? `第 ${targetEp.indexNum} 集` : undefined,
          remotePositionSec: remoteEpPos,
          remoteTotalPositionSec: evt.totalPositionSec,
          localPositionSec: st.currentTime,
          isFinished: evt.isFinished,
          updatedAtMs: evt.updatedAtMs,
        },
      })
    }
  },

  resolveSyncConflict: async (action) => {
    const st = get()
    const conflict = st.syncConflict
    if (!conflict) return

    set({ syncConflict: null })
    if (action === 'keepLocal') {
      await st.syncProgressNow({ force: true })
      return
    }

    if (conflict.mediaType === 'podcast') {
      if (st.mode === 'podcast' && st.currentPodcastEpisode?.id === conflict.episodeId) {
        set({
          currentTime: conflict.remotePositionSec,
          pendingSeekSec: conflict.remotePositionSec,
          lastLocalActivityAt: Date.now(),
        })
      }
      return
    }

    if (st.mode === 'book' && st.book?.id === conflict.bookId) {
      const targetEp = conflict.episodeId
        ? st.episodes.find((e) => e.id === conflict.episodeId)
        : st.currentEpisode
      if (targetEp && targetEp.id !== st.currentEpisode?.id) {
        set({
          currentEpisode: targetEp,
          duration: targetEp.duration || 0,
          currentTime: conflict.remotePositionSec,
          pendingSeekSec: conflict.remotePositionSec,
          lastLocalActivityAt: Date.now(),
        })
      } else {
        set({
          currentTime: conflict.remotePositionSec,
          pendingSeekSec: conflict.remotePositionSec,
          lastLocalActivityAt: Date.now(),
        })
      }
    }
  },

  dismissSyncConflict: () => set({ syncConflict: null }),

  checkActiveMediaRemoteProgress: async () => {
    const st = get()
    if (st.mode === 'podcast' && st.currentPodcastEpisode) {
      try {
        const res = await api.getPodcastEpisodeProgress(st.currentPodcastEpisode.id)
        const remote = res.progress
        if (!remote) return
        const remoteMs = remote.updatedAtMs || remote.updatedAt * 1000
        const localMs = st.currentPodcastEpisode.progress?.updatedAtMs || (st.currentPodcastEpisode.progress?.updatedAt || 0) * 1000
        if (remote.deviceId && remote.deviceId === getWebDeviceId()) return
        if (remoteMs > localMs + 1000 || (!st.playing && Math.abs(remote.positionSec - st.currentTime) > 5)) {
          get().applyRemoteProgressEvent(podcastProgressToEvent(remote))
        }
      } catch {
        // ignore network check failure
      }
      return
    }

    if (st.mode === 'book' && st.book) {
      try {
        const res = await api.getBookProgress(st.book.id)
        const remote = res.progress
        if (!remote) return
        const remoteMs = remote.updatedAtMs || remote.updatedAt * 1000
        const localMs = st.book.progress?.updatedAtMs || (st.book.progress?.updatedAt || 0) * 1000
        if (remote.deviceId && remote.deviceId === getWebDeviceId()) return
        const crossEp = Boolean(remote.currentEpisodeId && st.currentEpisode && remote.currentEpisodeId !== st.currentEpisode.id)
        if (remoteMs > localMs + 1000 || (!st.playing && (crossEp || Math.abs(remote.episodePositionSec - st.currentTime) > 5))) {
          get().applyRemoteProgressEvent(bookProgressToEvent(remote))
        }
      } catch {
        // ignore network check failure
      }
    }
  },

  updateBookLocally: (updated) =>
    set((s) => ({
      book:
        s.book && s.book.id === updated.id
          ? { ...s.book, ...updated, progress: updated.progress ?? s.book.progress }
          : s.book,
    })),

  updateBookPrefsLocally: (bookId, skipIntroSec, skipOutroSec) =>
    set((s) => ({
      book: s.book && s.book.id === bookId ? { ...s.book, skipIntroSec, skipOutroSec } : s.book,
    })),

  updatePodcastPrefsLocally: (podcastId, skipIntroSec, skipOutroSec) => {
    const cached = podcastCache.get(podcastId)
    if (cached) {
      podcastCache.set(podcastId, { ...cached, skipIntroSec, skipOutroSec })
    }
    set((s) => ({
      podcast:
        s.podcast && s.podcast.id === podcastId
          ? { ...s.podcast, skipIntroSec, skipOutroSec }
          : s.podcast,
    }))
  },

  stop: () => {
    podcastQueueReqSeq += 1
    set({
      mode: 'book',
      book: null,
      episodes: [],
      currentEpisode: null,
      podcast: null,
      podcastEpisodes: [],
      podcastQueueTitle: '',
      podcastQueueLoading: false,
      currentPodcastEpisode: null,
      playing: false,
      currentTime: 0,
      duration: 0,
      syncConflict: null,
    })
  },
}))
