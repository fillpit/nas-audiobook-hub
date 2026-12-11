import { create } from 'zustand'
import { api, type Book, type Episode, type Podcast, type PodcastEpisode } from '../api/client'

export type PlaybackSpeed = 0.75 | 1 | 1.25 | 1.5 | 1.75 | 2 | 2.5
export type PlayerMode = 'book' | 'podcast'

interface PlayerState {
  mode: PlayerMode
  book: Book | null
  episodes: Episode[]
  currentEpisode: Episode | null
  podcast: Podcast | null
  podcastEpisodes: PodcastEpisode[]
  currentPodcastEpisode: PodcastEpisode | null
  playing: boolean
  currentTime: number
  duration: number
  speed: PlaybackSpeed
  buffering: boolean
  pendingSeekSec: number | null

  playBookEpisode: (book: Book, episode: Episode, startSec?: number, cachedEpisodes?: Episode[]) => Promise<void>
  resumeBook: (book: Book) => Promise<void>
  playPodcastEpisode: (
    podcast: Podcast | null,
    episode: PodcastEpisode,
    startSec?: number,
    cachedEpisodes?: PodcastEpisode[],
  ) => Promise<void>
  togglePlay: () => void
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
  syncProgressNow: () => Promise<void>
  updateBookLocally: (updated: Book) => void
  updateBookPrefsLocally: (bookId: string, skipIntroSec: number, skipOutroSec: number) => void
  updatePodcastPrefsLocally: (podcastId: string, skipIntroSec: number, skipOutroSec: number) => void
  stop: () => void
}

function normalizeSpeed(raw: number | undefined, fallback: PlaybackSpeed): PlaybackSpeed {
  if (raw && [0.75, 1, 1.25, 1.5, 1.75, 2, 2.5].includes(raw)) {
    return raw as PlaybackSpeed
  }
  return fallback
}

export const usePlayerStore = create<PlayerState>((set, get) => ({
  mode: 'book',
  book: null,
  episodes: [],
  currentEpisode: null,
  podcast: null,
  podcastEpisodes: [],
  currentPodcastEpisode: null,
  playing: false,
  currentTime: 0,
  duration: 0,
  speed: 1,
  buffering: false,
  pendingSeekSec: null,

  playBookEpisode: async (book, episode, startSec, cachedEpisodes) => {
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

    set({
      mode: 'book',
      book,
      episodes: eps,
      currentEpisode: episode,
      podcast: null,
      podcastEpisodes: [],
      currentPodcastEpisode: null,
      playing: true,
      currentTime: initialPos,
      duration: episode.duration || 0,
      speed,
      pendingSeekSec: initialPos > 0 ? initialPos : null,
    })

    try {
      await api.updateProgress(book.id, {
        episodeId: episode.id,
        episodePositionSec: initialPos,
        playbackSpeed: speed,
      })
    } catch {
      // ignore transient sync error
    }
  },

  resumeBook: async (book) => {
    const res = await api.listEpisodes(book.id, 0, 5000, 'asc')
    const eps = res.items
    if (eps.length === 0) return

    let targetEp = eps[0]
    let startPos = book.skipIntroSec || 0
    if (book.progress?.currentEpisodeId) {
      const found = eps.find((e) => e.id === book.progress?.currentEpisodeId)
      if (found) {
        targetEp = found
        startPos = book.progress.episodePositionSec || 0
      }
    }
    await get().playBookEpisode(book, targetEp, startPos, eps)
  },

  playPodcastEpisode: async (podcastInput, episode, startSec, cachedEpisodes) => {
    let pod: Podcast = podcastInput ?? {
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

    let eps = cachedEpisodes && cachedEpisodes.length > 0 ? cachedEpisodes : get().podcastEpisodes
    if (get().podcast?.id !== pod.id || eps.length === 0 || eps[0]?.podcastId !== pod.id) {
      eps = [episode]
    }

    let initialPos = startSec ?? 0
    if (startSec === undefined) {
      if (episode.progress && !episode.progress.isFinished && episode.progress.positionSec > 0) {
        initialPos = episode.progress.positionSec
      } else if (pod.skipIntroSec > 0) {
        initialPos = pod.skipIntroSec
      }
    }
    const speed = normalizeSpeed(episode.progress?.playbackSpeed, get().speed)

    set({
      mode: 'podcast',
      book: null,
      episodes: [],
      currentEpisode: null,
      podcast: pod,
      podcastEpisodes: eps,
      currentPodcastEpisode: episode,
      playing: true,
      currentTime: initialPos,
      duration: episode.duration || 0,
      speed,
      pendingSeekSec: initialPos > 0 ? initialPos : null,
    })

    if (!podcastInput) {
      void api
        .getPodcast(episode.podcastId)
        .then((res) => {
          if (get().mode === 'podcast' && get().currentPodcastEpisode?.id === episode.id) {
            set({ podcast: res.podcast })
          }
        })
        .catch(() => {})
    }

    try {
      await api.updatePodcastEpisodeProgress(episode.id, {
        positionSec: initialPos,
        durationSec: episode.duration || 0,
        playbackSpeed: speed,
      })
    } catch {
      // ignore transient sync error
    }
  },

  togglePlay: () => {
    const next = !get().playing
    set({ playing: next })
    if (!next) {
      void get().syncProgressNow()
    }
  },

  setPlaying: (playing) => set({ playing }),
  setCurrentTime: (currentTime) => set({ currentTime }),
  setDuration: (duration) => set({ duration }),
  setBuffering: (buffering) => set({ buffering }),

  seekTo: (sec) => {
    const clamped = Math.max(0, sec)
    set({ pendingSeekSec: clamped, currentTime: clamped })
  },

  skipBy: (deltaSec) => {
    const st = get()
    const fallbackDur =
      st.mode === 'podcast' ? st.currentPodcastEpisode?.duration || 999999 : st.currentEpisode?.duration || 999999
    const maxD = st.duration > 0 ? st.duration : fallbackDur
    const target = Math.max(0, Math.min(maxD, st.currentTime + deltaSec))
    set({ pendingSeekSec: target, currentTime: target })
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
      if (!st.podcast || !st.currentPodcastEpisode || st.podcastEpisodes.length === 0) return
      const idx = st.podcastEpisodes.findIndex((e) => e.id === st.currentPodcastEpisode?.id)
      if (idx >= 0 && idx + 1 < st.podcastEpisodes.length) {
        const nextEp = st.podcastEpisodes[idx + 1]
        await st.playPodcastEpisode(st.podcast, nextEp, st.podcast.skipIntroSec || 0, st.podcastEpisodes)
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
      await api.updateProgress(st.book.id, { isFinished: true })
    }
  },

  prevEpisode: async () => {
    const st = get()
    if (st.mode === 'podcast') {
      if (!st.podcast || !st.currentPodcastEpisode || st.podcastEpisodes.length === 0) return
      const idx = st.podcastEpisodes.findIndex((e) => e.id === st.currentPodcastEpisode?.id)
      if (idx > 0) {
        const prevEp = st.podcastEpisodes[idx - 1]
        await st.playPodcastEpisode(st.podcast, prevEp, st.podcast.skipIntroSec || 0, st.podcastEpisodes)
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
      if (st.currentPodcastEpisode) {
        const dur = st.duration || st.currentPodcastEpisode.duration || st.currentTime
        set({ playing: false })
        try {
          await api.updatePodcastEpisodeProgress(st.currentPodcastEpisode.id, {
            positionSec: dur,
            durationSec: dur,
            playbackSpeed: st.speed,
            isFinished: true,
          })
        } catch {
          // ignore
        }
      }
      return
    }
    await st.nextEpisode()
  },

  syncProgressNow: async () => {
    const st = get()
    if (st.mode === 'podcast') {
      if (!st.currentPodcastEpisode) return
      try {
        await api.updatePodcastEpisodeProgress(st.currentPodcastEpisode.id, {
          positionSec: st.currentTime,
          durationSec: st.duration || st.currentPodcastEpisode.duration || 0,
          playbackSpeed: st.speed,
        })
      } catch {
        // ignore
      }
      return
    }
    if (!st.book || !st.currentEpisode) return
    try {
      await api.updateProgress(st.book.id, {
        episodeId: st.currentEpisode.id,
        episodePositionSec: st.currentTime,
        playbackSpeed: st.speed,
      })
    } catch {
      // ignore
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

  updatePodcastPrefsLocally: (podcastId, skipIntroSec, skipOutroSec) =>
    set((s) => ({
      podcast:
        s.podcast && s.podcast.id === podcastId
          ? { ...s.podcast, skipIntroSec, skipOutroSec }
          : s.podcast,
    })),

  stop: () =>
    set({
      mode: 'book',
      book: null,
      episodes: [],
      currentEpisode: null,
      podcast: null,
      podcastEpisodes: [],
      currentPodcastEpisode: null,
      playing: false,
      currentTime: 0,
      duration: 0,
    }),
}))
