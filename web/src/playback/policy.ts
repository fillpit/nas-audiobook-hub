import type { PlaybackProgress, Podcast, PodcastEpisode, PodcastProgress } from '../api/client'
import type {
  ActiveMedia,
  PlaybackSnapshot,
  PlaybackSpeed,
  PlayerBarView,
  PodcastQueueSource,
  ProgressSyncEvent,
  SyncInvalidation,
  SyncInvalidationScope,
  SyncInvalidationTarget,
} from './types'

export const PODCAST_UP_NEXT_TITLE = '待播队列'

export const PLAYBACK_SPEEDS: PlaybackSpeed[] = [0.75, 1, 1.25, 1.5, 1.75, 2, 2.5]
export const PERIODIC_SYNC_INTERVAL_MS = 10000
export const KEEPALIVE_ACTIVITY_WINDOW_MS = 15000
export const IDLE_REMOTE_CHECK_MS = 5000
export const CONFLICT_DIFF_THRESHOLD_SEC = 5
export const REMOTE_NEWER_THRESHOLD_MS = 1000
export const SEEK_SYNC_DEBOUNCE_MS = 800
export const FOREGROUND_REFRESH_THROTTLE_MS = 3000

export function normalizeSpeed(raw: number | undefined, fallback: PlaybackSpeed): PlaybackSpeed {
  if (raw && PLAYBACK_SPEEDS.includes(raw as PlaybackSpeed)) {
    return raw as PlaybackSpeed
  }
  return fallback
}

export function dedupePodcastEpisodes(items: PodcastEpisode[], ensureEpisode?: PodcastEpisode): PodcastEpisode[] {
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

export function podcastQueueLabel(source: PodcastQueueSource, fallbackTitle?: string): string {
  if (source.kind === 'up-next') {
    return PODCAST_UP_NEXT_TITLE
  }
  return source.label || fallbackTitle || '播客列表'
}

export function patchPodcastEpisodeProgress(
  items: PodcastEpisode[],
  episodeId: string,
  progress: PodcastProgress,
): PodcastEpisode[] {
  let changed = false
  const next = items.map((ep) => {
    if (ep.id !== episodeId) return ep
    changed = true
    return { ...ep, progress }
  })
  return changed ? next : items
}

export function buildFallbackPodcast(episode: PodcastEpisode): Podcast {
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

export function bookProgressToEvent(p: PlaybackProgress): ProgressSyncEvent {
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

export function podcastProgressToEvent(p: PodcastProgress): ProgressSyncEvent {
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

export function activeMediaKey(active: ActiveMedia | null): string {
  if (!active) return ''
  return `${active.kind}:${active.currentEpisode.id}`
}

export function getActiveEpisodeDuration(active: ActiveMedia | null): number {
  return active ? active.currentEpisode.duration || 0 : 0
}

export function getActiveSkipOutroSec(active: ActiveMedia | null): number {
  if (!active) return 0
  return active.kind === 'podcast' ? active.podcast.skipOutroSec || 0 : active.book.skipOutroSec || 0
}

export interface TimeUpdateEvaluationInput {
  active: ActiveMedia | null
  playing: boolean
  currentTime: number
  reportedDuration: number
  nowMs: number
  lastSyncAtMs: number
  markedPlayedKey: string
  outroTriggeredKey: string
}

export interface TimeUpdateDecision {
  activeKey: string
  effectiveDuration: number
  shouldMarkBookEpisodePlayed: boolean
  shouldTriggerOutroEnd: boolean
  shouldPeriodicSync: boolean
}

export function evaluateTimeUpdate(input: TimeUpdateEvaluationInput): TimeUpdateDecision {
  const { active, playing, currentTime, reportedDuration, nowMs, lastSyncAtMs, markedPlayedKey, outroTriggeredKey } =
    input
  const activeKey = activeMediaKey(active)
  const fallbackDur = getActiveEpisodeDuration(active)
  const effectiveDuration =
    Number.isFinite(reportedDuration) && reportedDuration > 0 ? reportedDuration : fallbackDur

  if (!active || !activeKey) {
    return {
      activeKey: '',
      effectiveDuration,
      shouldMarkBookEpisodePlayed: false,
      shouldTriggerOutroEnd: false,
      shouldPeriodicSync: false,
    }
  }

  let shouldMarkBookEpisodePlayed = false
  if (active.kind === 'book' && playing && effectiveDuration > 0 && markedPlayedKey !== activeKey) {
    const nearEndThreshold =
      effectiveDuration >= 30 ? Math.min(10, effectiveDuration * 0.05) : Math.min(3, effectiveDuration * 0.1)
    if (currentTime >= effectiveDuration - nearEndThreshold) {
      shouldMarkBookEpisodePlayed = true
    }
  }

  const outro = getActiveSkipOutroSec(active)
  const shouldTriggerOutroEnd =
    outro > 0 &&
    effectiveDuration > outro + 5 &&
    effectiveDuration - currentTime <= outro &&
    outroTriggeredKey !== activeKey

  const shouldPeriodicSync = !shouldTriggerOutroEnd && nowMs - lastSyncAtMs >= PERIODIC_SYNC_INTERVAL_MS

  return {
    activeKey,
    effectiveDuration,
    shouldMarkBookEpisodePlayed,
    shouldTriggerOutroEnd,
    shouldPeriodicSync,
  }
}

export function shouldFlushKeepalive(snapshot: PlaybackSnapshot, nowMs: number): boolean {
  if (!snapshot.active) return false
  return snapshot.playing || nowMs - snapshot.lastLocalActivityAt < KEEPALIVE_ACTIVITY_WINDOW_MS
}

export function shouldApplyFetchedRemoteProgress(params: {
  remoteMs: number
  localMs: number
  remoteDeviceId?: string
  myDeviceId: string
  playing: boolean
  crossEpisode: boolean
  positionDiffSec: number
}): boolean {
  if (params.remoteDeviceId && params.remoteDeviceId === params.myDeviceId) {
    return false
  }
  if (params.remoteMs > params.localMs + REMOTE_NEWER_THRESHOLD_MS) {
    return true
  }
  return !params.playing && (params.crossEpisode || params.positionDiffSec > CONFLICT_DIFF_THRESHOLD_SEC)
}

export function nextSyncInvalidation(
  prevVersion: number,
  target?: SyncInvalidationTarget,
): { progressSyncVersion: number; lastSyncInvalidation: SyncInvalidation } {
  const seq = prevVersion + 1
  return {
    progressSyncVersion: seq,
    lastSyncInvalidation: {
      seq,
      ...(target ?? { scope: 'all' }),
    },
  }
}

export function matchesSyncInvalidation(
  inv: SyncInvalidation | null,
  filter: {
    scope: SyncInvalidationScope
    bookId?: string
    podcastId?: string
    episodeId?: string
  },
): boolean {
  if (!inv || inv.seq === 0) return false
  if (inv.scope === 'all' || filter.scope === 'all') return true
  if (inv.scope !== filter.scope) return false
  if (filter.scope === 'book') {
    if (inv.bookId && filter.bookId && inv.bookId !== filter.bookId) {
      return false
    }
    return true
  }
  if (inv.episodeId && filter.episodeId && inv.episodeId !== filter.episodeId) {
    return false
  }
  if (inv.podcastId && filter.podcastId && inv.podcastId !== filter.podcastId) {
    return false
  }
  return true
}

export function reconcileRemoteProgressEvent(
  snapshot: PlaybackSnapshot,
  evt: ProgressSyncEvent,
  myDeviceId: string,
): PlaybackSnapshot {
  if (evt.deviceId && evt.deviceId === myDeviceId) {
    return snapshot
  }

  const target: SyncInvalidationTarget =
    evt.mediaType === 'podcast'
      ? { scope: 'podcast', podcastId: evt.podcastId, episodeId: evt.episodeId }
      : { scope: 'book', bookId: evt.bookId, episodeId: evt.episodeId }
  const invPatch = nextSyncInvalidation(snapshot.progressSyncVersion, target)
  if (evt.mediaType === 'book_chapters') {
    return { ...snapshot, ...invPatch }
  }

  if (evt.mediaType === 'podcast') {
    const epId = evt.episodeId
    const remotePos = evt.positionSec ?? 0
    const existingUpNext = epId ? snapshot.upNextQueue.items.find((ep) => ep.id === epId) : undefined
    const existingActivePod = snapshot.active?.kind === 'podcast' ? snapshot.active : null
    const existingActiveEp = epId ? existingActivePod?.episodes.find((ep) => ep.id === epId) : undefined
    const isCurrentPodcastEp = Boolean(existingActivePod && existingActivePod.currentEpisode.id === epId)
    const refEp = isCurrentPodcastEp
      ? existingActivePod!.currentEpisode
      : existingActiveEp ?? existingUpNext

    const makeRemotePodcastProgress = (base?: PodcastEpisode): PodcastProgress => ({
      username: base?.progress?.username || '',
      podcastId: evt.podcastId || base?.podcastId || '',
      episodeId: epId || base?.id || '',
      positionSec: remotePos,
      durationSec: evt.durationSec ?? base?.duration ?? 0,
      progressRatio: evt.progressRatio,
      playbackSpeed: base?.progress?.playbackSpeed ?? snapshot.speed,
      isFinished: evt.isFinished,
      lastPlayedAt: evt.lastPlayedAt,
      updatedAt: evt.updatedAt,
      updatedAtMs: evt.updatedAtMs,
      deviceId: evt.deviceId,
    })

    const nextUpNextItems = epId
      ? patchPodcastEpisodeProgress(snapshot.upNextQueue.items, epId, makeRemotePodcastProgress(existingUpNext ?? refEp))
      : snapshot.upNextQueue.items
    const nextUpNextQueue =
      nextUpNextItems !== snapshot.upNextQueue.items
        ? { ...snapshot.upNextQueue, items: nextUpNextItems }
        : snapshot.upNextQueue

    if (!existingActivePod || !isCurrentPodcastEp) {
      const nextActive =
        existingActivePod && epId
          ? (() => {
              const nextEps = patchPodcastEpisodeProgress(
                existingActivePod.episodes,
                epId,
                makeRemotePodcastProgress(existingActiveEp ?? refEp),
              )
              return nextEps !== existingActivePod.episodes
                ? { ...existingActivePod, episodes: nextEps }
                : existingActivePod
            })()
          : snapshot.active
      return {
        ...snapshot,
        ...invPatch,
        active: nextActive,
        upNextQueue: nextUpNextQueue,
      }
    }

    const curEp = existingActivePod.currentEpisode
    const updatedProgress = makeRemotePodcastProgress(curEp)
    const updatedEp: PodcastEpisode = { ...curEp, progress: updatedProgress }
    const updatedQueue = patchPodcastEpisodeProgress(existingActivePod.episodes, updatedEp.id, updatedProgress)
    const base: PlaybackSnapshot = {
      ...snapshot,
      ...invPatch,
      upNextQueue: nextUpNextQueue,
      active: {
        ...existingActivePod,
        currentEpisode: updatedEp,
        episodes: updatedQueue,
      },
    }

    const diff = Math.abs(remotePos - snapshot.currentTime)
    const finishedChanged = (curEp.progress?.isFinished ?? false) !== evt.isFinished
    if (diff <= CONFLICT_DIFF_THRESHOLD_SEC && !finishedChanged) {
      return base
    }

    if (!snapshot.playing) {
      return {
        ...base,
        currentTime: remotePos,
        pendingSeekSec: remotePos,
        syncConflict: null,
      }
    }

    return {
      ...base,
      syncConflict: {
        mediaType: 'podcast',
        podcastId: updatedProgress.podcastId,
        episodeId: updatedProgress.episodeId,
        remotePositionSec: remotePos,
        localPositionSec: snapshot.currentTime,
        isFinished: evt.isFinished,
        updatedAtMs: evt.updatedAtMs,
      },
    }
  }

  // Book event
  if (!snapshot.active || snapshot.active.kind !== 'book' || snapshot.active.book.id !== evt.bookId) {
    return { ...snapshot, ...invPatch }
  }

  const curBook = snapshot.active.book
  const curEp = snapshot.active.currentEpisode
  const remoteEpId = evt.episodeId || curEp.id || ''
  const remoteEpPos = evt.episodePositionSec ?? 0
  const updatedProgress: PlaybackProgress = {
    username: curBook.progress?.username || '',
    bookId: curBook.id,
    currentEpisodeId: remoteEpId,
    episodePositionSec: remoteEpPos,
    totalPositionSec: evt.totalPositionSec ?? 0,
    progressRatio: evt.progressRatio,
    playbackSpeed: curBook.progress?.playbackSpeed ?? snapshot.speed,
    isFinished: evt.isFinished,
    finishCount: evt.finishCount ?? curBook.progress?.finishCount,
    lastPlayedAt: evt.lastPlayedAt,
    updatedAt: evt.updatedAt,
    updatedAtMs: evt.updatedAtMs,
    deviceId: evt.deviceId,
  }

  const crossEpisode = Boolean(remoteEpId && remoteEpId !== curEp.id)
  const diff = crossEpisode ? 999 : Math.abs(remoteEpPos - snapshot.currentTime)
  const finishedChanged = (curBook.progress?.isFinished ?? false) !== evt.isFinished

  const base: PlaybackSnapshot = {
    ...snapshot,
    ...invPatch,
    active: {
      ...snapshot.active,
      book: { ...curBook, progress: updatedProgress },
    },
  }

  if (!crossEpisode && diff <= CONFLICT_DIFF_THRESHOLD_SEC && !finishedChanged) {
    return base
  }

  const targetEp = remoteEpId ? snapshot.active.episodes.find((e) => e.id === remoteEpId) : undefined

  if (!snapshot.playing) {
    if (crossEpisode && targetEp) {
      return {
        ...base,
        active: {
          ...(base.active as Extract<ActiveMedia, { kind: 'book' }>),
          currentEpisode: targetEp,
        },
        duration: targetEp.duration || 0,
        currentTime: remoteEpPos,
        pendingSeekSec: remoteEpPos,
        syncConflict: null,
      }
    }
    if (!crossEpisode) {
      return {
        ...base,
        currentTime: remoteEpPos,
        pendingSeekSec: remoteEpPos,
        syncConflict: null,
      }
    }
    return base
  }

  return {
    ...base,
    syncConflict: {
      mediaType: 'book',
      bookId: curBook.id,
      episodeId: remoteEpId,
      episodeLabel: targetEp ? `第 ${targetEp.indexNum} 集` : undefined,
      remotePositionSec: remoteEpPos,
      remoteTotalPositionSec: evt.totalPositionSec,
      localPositionSec: snapshot.currentTime,
      isFinished: evt.isFinished,
      updatedAtMs: evt.updatedAtMs,
    },
  }
}

export function resolveSyncConflictTransition(
  snapshot: PlaybackSnapshot,
  action: 'acceptRemote' | 'keepLocal',
  nowMs: number,
): { nextSnapshot: PlaybackSnapshot; shouldForceSync: boolean } {
  const conflict = snapshot.syncConflict
  if (!conflict) {
    return { nextSnapshot: snapshot, shouldForceSync: false }
  }

  const cleared: PlaybackSnapshot = { ...snapshot, syncConflict: null }
  if (action === 'keepLocal') {
    return { nextSnapshot: cleared, shouldForceSync: true }
  }

  if (conflict.mediaType === 'podcast') {
    if (cleared.active?.kind === 'podcast' && cleared.active.currentEpisode.id === conflict.episodeId) {
      return {
        nextSnapshot: {
          ...cleared,
          currentTime: conflict.remotePositionSec,
          pendingSeekSec: conflict.remotePositionSec,
          lastLocalActivityAt: nowMs,
        },
        shouldForceSync: false,
      }
    }
    return { nextSnapshot: cleared, shouldForceSync: false }
  }

  if (cleared.active?.kind === 'book' && cleared.active.book.id === conflict.bookId) {
    const targetEp = conflict.episodeId
      ? cleared.active.episodes.find((e) => e.id === conflict.episodeId)
      : cleared.active.currentEpisode
    if (targetEp && targetEp.id !== cleared.active.currentEpisode.id) {
      return {
        nextSnapshot: {
          ...cleared,
          active: { ...cleared.active, currentEpisode: targetEp },
          duration: targetEp.duration || 0,
          currentTime: conflict.remotePositionSec,
          pendingSeekSec: conflict.remotePositionSec,
          lastLocalActivityAt: nowMs,
        },
        shouldForceSync: false,
      }
    }
    return {
      nextSnapshot: {
        ...cleared,
        currentTime: conflict.remotePositionSec,
        pendingSeekSec: conflict.remotePositionSec,
        lastLocalActivityAt: nowMs,
      },
      shouldForceSync: false,
    }
  }

  return { nextSnapshot: cleared, shouldForceSync: false }
}

export function derivePlayerBarView(snapshot: PlaybackSnapshot): PlayerBarView | null {
  const { active, duration } = snapshot
  if (!active) return null

  const isPodcast = active.kind === 'podcast'
  const totalCount = active.episodes.length
  const currentIdx = active.episodes.findIndex((e) => e.id === active.currentEpisode.id)
  const hasPrev = currentIdx > 0
  const hasNext = currentIdx >= 0 && currentIdx + 1 < totalCount
  const epDuration = active.currentEpisode.duration || 0
  const maxDur = duration > 0 ? duration : Math.max(1, epDuration)

  if (isPodcast) {
    const pubDateLabel =
      active.currentEpisode.publishedAt > 0
        ? new Date(active.currentEpisode.publishedAt * 1000).toLocaleDateString('zh-CN')
        : ''
    return {
      isPodcast: true,
      totalCount,
      currentIdx,
      hasPrev,
      hasNext,
      maxDur,
      epTitle: active.currentEpisode.title,
      pubDateLabel,
      queueLabel: podcastQueueLabel(active.queueSource, active.podcast.title),
    }
  }

  return {
    isPodcast: false,
    totalCount,
    currentIdx,
    hasPrev,
    hasNext,
    maxDur,
    epTitle: active.currentEpisode.title,
    pubDateLabel: '',
    queueLabel: active.book.title || '有声书章节',
  }
}
