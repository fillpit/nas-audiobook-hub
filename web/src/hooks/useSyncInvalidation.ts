import { useEffect, useRef } from 'react'
import { matchesSyncInvalidation, type SyncInvalidation, type SyncInvalidationScope } from '../playback'
import { usePlaybackSelector } from './usePlayback'

export interface SyncInvalidationFilter {
  scope: SyncInvalidationScope
  bookId?: string
  podcastId?: string
  episodeId?: string
  enabled?: boolean
}

export function useSyncInvalidation(
  filter: SyncInvalidationFilter,
  onInvalidate: (inv: SyncInvalidation) => void,
) {
  const lastSyncInvalidation = usePlaybackSelector((s) => s.lastSyncInvalidation)
  const callbackRef = useRef(onInvalidate)
  const filterRef = useRef(filter)
  const lastSeqRef = useRef(lastSyncInvalidation?.seq ?? 0)

  callbackRef.current = onInvalidate
  filterRef.current = filter

  useEffect(() => {
    if (!lastSyncInvalidation || lastSyncInvalidation.seq <= lastSeqRef.current) {
      return
    }
    lastSeqRef.current = lastSyncInvalidation.seq
    const curFilter = filterRef.current
    if (curFilter.enabled === false) return
    if (matchesSyncInvalidation(lastSyncInvalidation, curFilter)) {
      callbackRef.current(lastSyncInvalidation)
    }
  }, [lastSyncInvalidation])
}
