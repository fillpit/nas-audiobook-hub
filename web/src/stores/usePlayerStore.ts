import { create } from 'zustand'
import { api, type Book, type Episode } from '../api/client'

export type PlaybackSpeed = 0.75 | 1 | 1.25 | 1.5 | 1.75 | 2 | 2.5

interface PlayerState {
  book: Book | null
  episodes: Episode[]
  currentEpisode: Episode | null
  playing: boolean
  currentTime: number
  duration: number
  speed: PlaybackSpeed
  buffering: boolean
  pendingSeekSec: number | null

  playBookEpisode: (book: Book, episode: Episode, startSec?: number, cachedEpisodes?: Episode[]) => Promise<void>
  resumeBook: (book: Book) => Promise<void>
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
  syncProgressNow: () => Promise<void>
  updateBookPrefsLocally: (bookId: string, skipIntroSec: number, skipOutroSec: number) => void
  stop: () => void
}

export const usePlayerStore = create<PlayerState>((set, get) => ({
  book: null,
  episodes: [],
  currentEpisode: null,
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
    const savedSpeed = book.progress?.playbackSpeed
    const speed: PlaybackSpeed =
      savedSpeed && [0.75, 1, 1.25, 1.5, 1.75, 2, 2.5].includes(savedSpeed)
        ? (savedSpeed as PlaybackSpeed)
        : get().speed

    set({
      book,
      episodes: eps,
      currentEpisode: episode,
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
    const maxD = st.duration > 0 ? st.duration : st.currentEpisode?.duration || 999999
    const target = Math.max(0, Math.min(maxD, st.currentTime + deltaSec))
    set({ pendingSeekSec: target, currentTime: target })
  },

  clearPendingSeek: () => set({ pendingSeekSec: null }),

  setSpeed: (speed) => {
    set({ speed })
    const st = get()
    if (st.book && st.currentEpisode) {
      void api.updateProgress(st.book.id, {
        episodeId: st.currentEpisode.id,
        episodePositionSec: st.currentTime,
        playbackSpeed: speed,
      })
    }
  },

  nextEpisode: async () => {
    const st = get()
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
    if (!st.book || !st.currentEpisode || st.episodes.length === 0) return
    const idx = st.episodes.findIndex((e) => e.id === st.currentEpisode?.id)
    if (idx > 0) {
      const prevEp = st.episodes[idx - 1]
      await st.playBookEpisode(st.book, prevEp, st.book.skipIntroSec || 0, st.episodes)
    }
  },

  syncProgressNow: async () => {
    const st = get()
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

  updateBookPrefsLocally: (bookId, skipIntroSec, skipOutroSec) =>
    set((s) => ({
      book: s.book && s.book.id === bookId ? { ...s.book, skipIntroSec, skipOutroSec } : s.book,
    })),

  stop: () =>
    set({
      book: null,
      episodes: [],
      currentEpisode: null,
      playing: false,
      currentTime: 0,
      duration: 0,
    }),
}))
