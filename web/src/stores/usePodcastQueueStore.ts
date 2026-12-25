import { create } from 'zustand'
import { api, type PodcastEpisode } from '../api/client'
import { playbackEngine } from '../playback'

export const PODCAST_UP_NEXT_TITLE = '待播队列'

interface PodcastQueueState {
  items: PodcastEpisode[]
  loaded: boolean
  loading: boolean
  updatedAt: number
  loadQueue: (force?: boolean) => Promise<void>
  enqueue: (episodeId: string, position?: 'next' | 'last') => Promise<void>
  remove: (episodeId: string) => Promise<void>
  moveItem: (episodeId: string, direction: 'up' | 'down') => Promise<void>
  removeFinished: () => Promise<void>
  clear: () => Promise<void>
  playFromQueue: (startEpisodeId?: string) => Promise<void>
  reset: () => void
}

function applyAndSync(
  set: (partial: Partial<PodcastQueueState>) => void,
  items: PodcastEpisode[],
  updatedAt: number,
) {
  set({ items, loaded: true, loading: false, updatedAt })
  playbackEngine.syncPodcastQueueEpisodes(items, PODCAST_UP_NEXT_TITLE)
}

export const usePodcastQueueStore = create<PodcastQueueState>((set, get) => ({
  items: [],
  loaded: false,
  loading: false,
  updatedAt: 0,

  loadQueue: async (force = false) => {
    if (get().loading) return
    if (get().loaded && !force) return
    set({ loading: true })
    try {
      const res = await api.getPodcastQueue()
      set({ items: res.items || [], loaded: true, loading: false, updatedAt: res.updatedAt || 0 })
    } catch {
      set({ loading: false })
    }
  },

  enqueue: async (episodeId, position = 'last') => {
    const res = await api.enqueuePodcastQueueItem(episodeId, position)
    applyAndSync(set, res.items || [], res.updatedAt || 0)
  },

  remove: async (episodeId) => {
    const res = await api.removePodcastQueueItem(episodeId)
    applyAndSync(set, res.items || [], res.updatedAt || 0)
  },

  moveItem: async (episodeId, direction) => {
    const cur = get().items
    const idx = cur.findIndex((item) => item.id === episodeId)
    if (idx < 0) return
    const targetIdx = direction === 'up' ? idx - 1 : idx + 1
    if (targetIdx < 0 || targetIdx >= cur.length) return
    const next = [...cur]
    const [moved] = next.splice(idx, 1)
    next.splice(targetIdx, 0, moved)
    applyAndSync(set, next, get().updatedAt)
    try {
      const res = await api.savePodcastQueue(next.map((item) => item.id))
      applyAndSync(set, res.items || [], res.updatedAt || 0)
    } catch {
      // Revert by reloading authoritative server queue
      void get().loadQueue(true)
    }
  },

  removeFinished: async () => {
    const remaining = get().items.filter((item) => !item.progress?.isFinished)
    const res = await api.savePodcastQueue(remaining.map((item) => item.id))
    applyAndSync(set, res.items || [], res.updatedAt || 0)
  },

  clear: async () => {
    const res = await api.clearPodcastQueue()
    applyAndSync(set, res.items || [], res.updatedAt || 0)
  },

  playFromQueue: async (startEpisodeId) => {
    const items = get().items
    if (items.length === 0) return
    const target = startEpisodeId ? items.find((item) => item.id === startEpisodeId) || items[0] : items[0]
    await playbackEngine.playPodcastEpisode(null, target, undefined, items, PODCAST_UP_NEXT_TITLE)
  },

  reset: () => {
    set({ items: [], loaded: false, loading: false, updatedAt: 0 })
  },
}))
