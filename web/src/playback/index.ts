import { api, getWebDeviceId } from '../api/client'
import { createPlaybackEngine } from './engine'

export const playbackEngine = createPlaybackEngine({
  api,
  getDeviceId: getWebDeviceId,
})

export { createPlaybackEngine, type PlaybackEngine, type PlaybackEngineDeps } from './engine'
export {
  getAirPlaySnapshot,
  registerAirPlayPicker,
  setAirPlayState,
  showAirPlayPicker,
  subscribeAirPlay,
  type AirPlayState,
} from './airplay'
export {
  CONFLICT_DIFF_THRESHOLD_SEC,
  derivePlayerBarView,
  evaluateTimeUpdate,
  FOREGROUND_REFRESH_THROTTLE_MS,
  IDLE_REMOTE_CHECK_MS,
  KEEPALIVE_ACTIVITY_WINDOW_MS,
  matchesSyncInvalidation,
  nextSyncInvalidation,
  patchPodcastEpisodeProgress,
  PERIODIC_SYNC_INTERVAL_MS,
  PLAYBACK_SPEEDS,
  PODCAST_UP_NEXT_TITLE,
  podcastQueueLabel,
  reconcileRemoteProgressEvent,
  REMOTE_NEWER_THRESHOLD_MS,
  resolveSyncConflictTransition,
  SEEK_SYNC_DEBOUNCE_MS,
  shouldApplyFetchedRemoteProgress,
  shouldFlushKeepalive,
} from './policy'
export {
  createBrowserSyncPorts,
  startPlaybackSyncRuntime,
  type PlaybackSyncRuntimePorts,
} from './syncRuntime'
export type {
  ActiveBookMedia,
  ActiveMedia,
  ActivePodcastMedia,
  BrowserLifecyclePort,
  EventSourceFactory,
  EventSourceLike,
  PlaybackApiPort,
  PlaybackClock,
  PlaybackScheduler,
  PlaybackSnapshot,
  PlaybackSpeed,
  PlayerBarView,
  PlayerMode,
  PodcastQueueSource,
  ProgressSyncEvent,
  SyncConflictNotice,
  SyncInvalidation,
  SyncInvalidationScope,
  SyncInvalidationTarget,
  UpNextQueueState,
} from './types'
