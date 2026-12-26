import { useRef, useSyncExternalStore } from 'react'
import {
  getAirPlaySnapshot,
  playbackEngine,
  subscribeAirPlay,
  type AirPlayState,
  type PlaybackSnapshot,
} from '../playback'

const getPlaybackSnapshot = (): PlaybackSnapshot => playbackEngine.getSnapshot()

export function usePlaybackSnapshot(): PlaybackSnapshot {
  return useSyncExternalStore(playbackEngine.subscribe, getPlaybackSnapshot, getPlaybackSnapshot)
}

export function usePlaybackSelector<T>(selector: (snap: PlaybackSnapshot) => T): T {
  const selectorRef = useRef(selector)
  selectorRef.current = selector
  const cacheRef = useRef<{ snap: PlaybackSnapshot; value: T } | null>(null)

  const getSelected = () => {
    const snap = playbackEngine.getSnapshot()
    if (cacheRef.current && cacheRef.current.snap === snap) {
      return cacheRef.current.value
    }
    const value = selectorRef.current(snap)
    cacheRef.current = { snap, value }
    return value
  }

  return useSyncExternalStore(playbackEngine.subscribe, getSelected, getSelected)
}

export function useActivePodcastEpisodeId(): string | null {
  return usePlaybackSelector((s) => (s.active?.kind === 'podcast' ? s.active.currentEpisode.id : null))
}

export function useAirPlayState(): AirPlayState {
  return useSyncExternalStore(subscribeAirPlay, getAirPlaySnapshot, getAirPlaySnapshot)
}
