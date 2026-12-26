import { useSyncExternalStore } from 'react'
import { playbackEngine, type UpNextQueueState } from '../playback'

const getSnapshot = (): UpNextQueueState => playbackEngine.getSnapshot().upNextQueue

export function useUpNextQueue(): UpNextQueueState {
  return useSyncExternalStore(playbackEngine.subscribe, getSnapshot, getSnapshot)
}
