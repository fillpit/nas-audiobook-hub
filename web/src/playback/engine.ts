import type { Book, Episode, PlaybackProgress, Podcast, PodcastEpisode, PodcastProgress } from '../api/client'
import {
  activeMediaKey,
  bookProgressToEvent,
  buildFallbackPodcast,
  dedupePodcastEpisodes,
  evaluateTimeUpdate,
  IDLE_REMOTE_CHECK_MS,
  nextSyncInvalidation,
  normalizeSpeed,
  patchPodcastEpisodeProgress,
  podcastProgressToEvent,
  reconcileRemoteProgressEvent,
  resolveSyncConflictTransition,
  SEEK_SYNC_DEBOUNCE_MS,
  shouldApplyFetchedRemoteProgress,
  shouldFlushKeepalive,
} from './policy'
import type {
  ActiveMedia,
  PlaybackApiPort,
  PlaybackClock,
  PlaybackScheduler,
  PlaybackSnapshot,
  PlaybackSpeed,
  PodcastQueueSource,
  ProgressSyncEvent,
  SyncInvalidationTarget,
  TimerHandle,
  UpNextQueueState,
} from './types'

function createInitialUpNextQueue(): UpNextQueueState {
  return {
    items: [],
    loaded: false,
    loading: false,
    updatedAt: 0,
  }
}

export interface PlaybackEngineDeps {
  api: PlaybackApiPort
  getDeviceId: () => string
  clock?: PlaybackClock
  scheduler?: PlaybackScheduler
}

function createInitialSnapshot(): PlaybackSnapshot {
  return {
    active: null,
    upNextQueue: createInitialUpNextQueue(),
    playing: false,
    currentTime: 0,
    duration: 0,
    speed: 1,
    buffering: false,
    pendingSeekSec: null,
    progressSyncVersion: 0,
    lastSyncInvalidation: null,
    syncConflict: null,
    lastLocalActivityAt: 0,
  }
}

const defaultClock: PlaybackClock = {
  now: () => Date.now(),
}

const defaultScheduler: PlaybackScheduler = {
  setTimeout: (fn, delayMs) => setTimeout(fn, delayMs),
  clearTimeout: (handle) => clearTimeout(handle as ReturnType<typeof setTimeout>),
}

export function createPlaybackEngine(deps: PlaybackEngineDeps) {
  const { api, getDeviceId } = deps
  const clock = deps.clock ?? defaultClock
  const scheduler = deps.scheduler ?? defaultScheduler

  let snapshot: PlaybackSnapshot = createInitialSnapshot()
  const listeners = new Set<(snap: PlaybackSnapshot) => void>()

  // Private mutable runtime state (no module-level globals)
  const podcastCache = new Map<string, Podcast>()
  const pendingFinishKeys = new Set<string>()
  let podcastQueueReqSeq = 0
  let upNextReqSeq = 0
  let seekSyncTimer: TimerHandle | null = null
  let lastSyncAtMs = 0
  let outroTriggeredKey = ''
  let markedPlayedKey = ''

  const emit = () => {
    for (const listener of listeners) {
      listener(snapshot)
    }
  }

  const update = (next: PlaybackSnapshot) => {
    const prevKey = activeMediaKey(snapshot.active)
    const nextKey = activeMediaKey(next.active)
    if (prevKey !== nextKey) {
      outroTriggeredKey = ''
      markedPlayedKey = ''
    }
    snapshot = next
    emit()
  }

  const patch = (partial: Partial<PlaybackSnapshot>) => {
    update({ ...snapshot, ...partial })
  }

  const clearSeekTimer = () => {
    if (seekSyncTimer !== null) {
      scheduler.clearTimeout(seekSyncTimer)
      seekSyncTimer = null
    }
  }

  const scheduleDebouncedSeekSync = () => {
    clearSeekTimer()
    seekSyncTimer = scheduler.setTimeout(() => {
      seekSyncTimer = null
      void syncProgressNow({ force: true })
    }, SEEK_SYNC_DEBOUNCE_MS)
  }

  const bumpProgressSyncVersion = (target?: SyncInvalidationTarget) => {
    patch(nextSyncInvalidation(snapshot.progressSyncVersion, target))
  }

  const applyRemoteProgressEvent = (evt: ProgressSyncEvent) => {
    const next = reconcileRemoteProgressEvent(snapshot, evt, getDeviceId())
    if (next !== snapshot) {
      update(next)
    }
  }

  const syncProgressNow = async (opts?: { force?: boolean; keepalive?: boolean }) => {
    const st = snapshot
    const active = st.active
    if (!active) return

    const force = opts?.force ?? false
    const keepalive = opts?.keepalive ?? false

    if (active.kind === 'podcast') {
      const payload = {
        positionSec: st.currentTime,
        durationSec: st.duration || active.currentEpisode.duration || 0,
        playbackSpeed: st.speed,
        force,
      }
      if (keepalive) {
        api.syncPodcastProgressKeepalive(active.currentEpisode.id, payload)
        return
      }
      try {
        const res = await api.updatePodcastEpisodeProgress(active.currentEpisode.id, payload)
        if (res.stale && res.progress) {
          applyRemoteProgressEvent(podcastProgressToEvent(res.progress))
        } else if (res.progress) {
          const nextUpNextItems = patchPodcastEpisodeProgress(
            snapshot.upNextQueue.items,
            active.currentEpisode.id,
            res.progress,
          )
          const nextUpNextQueue =
            nextUpNextItems !== snapshot.upNextQueue.items
              ? { ...snapshot.upNextQueue, items: nextUpNextItems }
              : snapshot.upNextQueue
          if (snapshot.active?.kind === 'podcast' && snapshot.active.currentEpisode.id === active.currentEpisode.id) {
            const nextEps = patchPodcastEpisodeProgress(
              snapshot.active.episodes,
              active.currentEpisode.id,
              res.progress,
            )
            patch({
              upNextQueue: nextUpNextQueue,
              active: {
                ...snapshot.active,
                episodes: nextEps,
                currentEpisode: { ...snapshot.active.currentEpisode, progress: res.progress },
              },
            })
          } else if (nextUpNextQueue !== snapshot.upNextQueue) {
            patch({ upNextQueue: nextUpNextQueue })
          }
        }
      } catch {
        // ignore transient sync error
      }
      return
    }

    const payload = {
      episodeId: active.currentEpisode.id,
      episodePositionSec: st.currentTime,
      playbackSpeed: st.speed,
      isFinished: false,
      force,
    }
    if (keepalive) {
      api.syncBookProgressKeepalive(active.book.id, payload)
      return
    }
    try {
      const res = await api.updateProgress(active.book.id, payload)
      if (res.stale && res.progress) {
        applyRemoteProgressEvent(bookProgressToEvent(res.progress))
      } else if (res.progress && snapshot.active?.kind === 'book' && snapshot.active.book.id === active.book.id) {
        patch({
          active: {
            ...snapshot.active,
            book: { ...snapshot.active.book, progress: res.progress },
          },
        })
      }
    } catch {
      // ignore transient sync error
    }
  }

  const flushKeepaliveIfActive = () => {
    if (shouldFlushKeepalive(snapshot, clock.now())) {
      void syncProgressNow({ keepalive: true })
    }
  }

  const checkActiveMediaRemoteProgress = async () => {
    const st = snapshot
    const active = st.active
    if (!active) return

    if (active.kind === 'podcast') {
      try {
        const res = await api.getPodcastEpisodeProgress(active.currentEpisode.id)
        const remote = res.progress
        if (!remote) return
        const remoteMs = remote.updatedAtMs || remote.updatedAt * 1000
        const localMs =
          active.currentEpisode.progress?.updatedAtMs || (active.currentEpisode.progress?.updatedAt || 0) * 1000
        if (
          shouldApplyFetchedRemoteProgress({
            remoteMs,
            localMs,
            remoteDeviceId: remote.deviceId,
            myDeviceId: getDeviceId(),
            playing: st.playing,
            crossEpisode: false,
            positionDiffSec: Math.abs(remote.positionSec - st.currentTime),
          })
        ) {
          applyRemoteProgressEvent(podcastProgressToEvent(remote))
        }
      } catch {
        // ignore network check failure
      }
      return
    }

    try {
      const res = await api.getBookProgress(active.book.id)
      const remote = res.progress
      if (!remote) return
      const remoteMs = remote.updatedAtMs || remote.updatedAt * 1000
      const localMs = active.book.progress?.updatedAtMs || (active.book.progress?.updatedAt || 0) * 1000
      const crossEpisode = Boolean(remote.currentEpisodeId && remote.currentEpisodeId !== active.currentEpisode.id)
      if (
        shouldApplyFetchedRemoteProgress({
          remoteMs,
          localMs,
          remoteDeviceId: remote.deviceId,
          myDeviceId: getDeviceId(),
          playing: st.playing,
          crossEpisode,
          positionDiffSec: Math.abs(remote.episodePositionSec - st.currentTime),
        })
      ) {
        applyRemoteProgressEvent(bookProgressToEvent(remote))
      }
    } catch {
      // ignore network check failure
    }
  }

  const playBookEpisode = async (
    book: Book,
    episode: Episode,
    startSec?: number,
    cachedEpisodes?: Episode[],
    skipRemoteWrite = false,
  ) => {
    const currentBook = snapshot.active?.kind === 'book' ? snapshot.active : null
    let eps = cachedEpisodes && cachedEpisodes.length > 0 ? cachedEpisodes : currentBook?.episodes ?? []
    if (currentBook?.book.id !== book.id || eps.length === 0 || eps[0]?.bookId !== book.id) {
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
    const speed = normalizeSpeed(book.progress?.playbackSpeed, snapshot.speed)
    const preservedFinishCount = book.progress?.finishCount ?? (book.progress?.isFinished ? 1 : 0)
    const nowMs = clock.now()
    const nowSec = Math.floor(nowMs / 1000)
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
      lastPlayedAt: nowSec,
      updatedAt: nowSec,
      updatedAtMs: nowMs,
    }

    update({
      ...snapshot,
      active: {
        kind: 'book',
        book: { ...book, progress: optimisticProgress },
        episodes: eps,
        currentEpisode: episode,
      },
      playing: true,
      currentTime: initialPos,
      duration: episode.duration || 0,
      speed,
      pendingSeekSec: initialPos > 0 ? initialPos : null,
      syncConflict: null,
      lastLocalActivityAt: nowMs,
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
        if (res.progress && snapshot.active?.kind === 'book' && snapshot.active.book.id === book.id) {
          patch({
            active: {
              ...snapshot.active,
              book: { ...snapshot.active.book, progress: res.progress },
            },
            ...nextSyncInvalidation(snapshot.progressSyncVersion, {
              scope: 'book',
              bookId: book.id,
              episodeId: episode.id,
            }),
          })
        }
      } catch {
        // ignore transient sync error
      }
    }
  }

  const relistenBook = async (book: Book) => {
    const [epRes, relistenRes] = await Promise.all([
      api.listEpisodes(book.id, 0, 5000, 'asc'),
      api.relistenBook(book.id).catch(() => null),
    ])
    const eps = epRes.items
    if (eps.length === 0) return

    const nowMs = clock.now()
    const nowSec = Math.floor(nowMs / 1000)
    const relistenProg: PlaybackProgress = relistenRes?.progress ?? {
      username: book.progress?.username || '',
      bookId: book.id,
      currentEpisodeId: eps[0].id,
      currentEpisodeIndex: eps[0].indexNum,
      episodePositionSec: 0,
      totalPositionSec: 0,
      progressRatio: 0,
      playbackSpeed: book.progress?.playbackSpeed ?? snapshot.speed,
      isFinished: false,
      finishCount: Math.max(1, book.progress?.finishCount ?? (book.progress?.isFinished ? 1 : 0)),
      lastPlayedAt: nowSec,
      updatedAt: nowSec,
      updatedAtMs: nowMs,
    }
    const bookWithRelisten: Book = { ...book, progress: relistenProg }
    const startPos = book.skipIntroSec || 0
    await playBookEpisode(bookWithRelisten, eps[0], startPos, eps, startPos <= 0)
    bumpProgressSyncVersion({ scope: 'book', bookId: book.id })
  }

  const resumeBook = async (book: Book) => {
    const [epRes, progRes] = await Promise.all([
      api.listEpisodes(book.id, 0, 5000, 'asc'),
      api.getBookProgress(book.id).catch(() => ({ progress: book.progress ?? null })),
    ])
    const eps = epRes.items
    if (eps.length === 0) return

    const latestProgress = progRes.progress ?? book.progress
    const bookWithLatest: Book = latestProgress ? { ...book, progress: latestProgress } : book

    if (latestProgress?.isFinished) {
      await relistenBook(bookWithLatest)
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
    await playBookEpisode(bookWithLatest, targetEp, startPos, eps, true)
  }

  const markCurrentBookEpisodePlayed = async () => {
    if (snapshot.active?.kind !== 'book') return
    try {
      await api.updatePlayedEpisodes(snapshot.active.book.id, {
        action: 'mark',
        episodeId: snapshot.active.currentEpisode.id,
      })
      bumpProgressSyncVersion({
        scope: 'book',
        bookId: snapshot.active.book.id,
        episodeId: snapshot.active.currentEpisode.id,
      })
    } catch {
      // ignore transient error
    }
  }

  const playPodcastEpisode = async (
    podcastInput: Podcast | null,
    episode: PodcastEpisode,
    startSec?: number,
    cachedEpisodes?: PodcastEpisode[],
    queueSource?: PodcastQueueSource,
  ) => {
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
    const prevPod = snapshot.active?.kind === 'podcast' ? snapshot.active : null
    const isSwitchingInExistingQueue =
      !hasExplicitQueue && Boolean(prevPod?.episodes.some((e) => e.id === episode.id))

    let eps: PodcastEpisode[]
    let nextQueueSource: PodcastQueueSource
    let nextQueueLoading: boolean
    if (hasExplicitQueue) {
      eps = dedupePodcastEpisodes(cachedEpisodes!, episode)
      nextQueueSource = queueSource ?? { kind: 'context', label: pod.title || '播客列表' }
      nextQueueLoading = false
    } else if (isSwitchingInExistingQueue && prevPod) {
      eps = prevPod.episodes
      nextQueueSource = queueSource ?? prevPod.queueSource
      nextQueueLoading = prevPod.queueLoading
    } else {
      podcastQueueReqSeq += 1
      eps = [episode]
      nextQueueSource = queueSource ?? { kind: 'context', label: pod.title }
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
    const speed = normalizeSpeed(latestProg?.playbackSpeed, snapshot.speed)
    const episodeWithLatest: PodcastEpisode = latestProg ? { ...episode, progress: latestProg } : episode
    const syncedEps = eps.map((item) => (item.id === episodeWithLatest.id ? episodeWithLatest : item))

    update({
      ...snapshot,
      active: {
        kind: 'podcast',
        podcast: pod,
        episodes: syncedEps,
        currentEpisode: episodeWithLatest,
        queueSource: nextQueueSource,
        queueLoading: nextQueueLoading,
      },
      playing: true,
      currentTime: initialPos,
      duration: episode.duration || 0,
      speed,
      pendingSeekSec: initialPos > 0 ? initialPos : null,
      syncConflict: null,
      lastLocalActivityAt: clock.now(),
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
  }

  const playPodcastEpisodeWithAllUnplayed = async (
    episode: PodcastEpisode,
    initialQueue: PodcastEpisode[],
    queueTitle = '最新未听单集',
  ) => {
    const queueSource: PodcastQueueSource = { kind: 'context', label: queueTitle }
    const seedQueue = dedupePodcastEpisodes(initialQueue, episode)
    await playPodcastEpisode(null, episode, undefined, seedQueue, queueSource)

    if (snapshot.active?.kind !== 'podcast' || snapshot.active.currentEpisode.id !== episode.id) {
      return
    }
    const activeReqId = ++podcastQueueReqSeq
    patch({
      active: { ...snapshot.active, queueSource, queueLoading: true },
    })

    try {
      const collected: PodcastEpisode[] = []
      let offset = 0
      const pageSize = 500
      const maxTotal = 1000
      while (collected.length < maxTotal) {
        const res = await api.latestPodcastEpisodes('unplayed', offset, pageSize)
        if (podcastQueueReqSeq !== activeReqId || snapshot.active?.kind !== 'podcast') return
        const batch = res.items || []
        collected.push(...batch)
        offset += batch.length
        if (batch.length === 0 || collected.length >= (res.total || 0) || batch.length < pageSize) {
          break
        }
      }

      if (podcastQueueReqSeq !== activeReqId || snapshot.active?.kind !== 'podcast') return
      const curEp = snapshot.active.currentEpisode
      const merged = dedupePodcastEpisodes(collected.length > 0 ? collected : seedQueue, curEp).map((item) =>
        item.id === curEp.id ? curEp : item,
      )
      patch({
        active: { ...snapshot.active, episodes: merged, queueLoading: false },
      })
    } catch {
      if (podcastQueueReqSeq === activeReqId && snapshot.active?.kind === 'podcast') {
        patch({
          active: { ...snapshot.active, queueLoading: false },
        })
      }
    }
  }

  const stop = () => {
    podcastQueueReqSeq += 1
    clearSeekTimer()
    update({
      ...snapshot,
      active: null,
      playing: false,
      currentTime: 0,
      duration: 0,
      buffering: false,
      pendingSeekSec: null,
      syncConflict: null,
    })
  }

  const reset = () => {
    podcastQueueReqSeq += 1
    upNextReqSeq += 1
    podcastCache.clear()
    pendingFinishKeys.clear()
    clearSeekTimer()
    lastSyncAtMs = 0
    outroTriggeredKey = ''
    markedPlayedKey = ''
    snapshot = createInitialSnapshot()
    emit()
  }

  const applyUpNextQueueItems = (items: PodcastEpisode[], updatedAt: number) => {
    const nextUpNextQueue: UpNextQueueState = {
      items,
      loaded: true,
      loading: false,
      updatedAt,
    }
    if (snapshot.active?.kind === 'podcast' && snapshot.active.queueSource.kind === 'up-next') {
      const curEp = snapshot.active.currentEpisode
      if (items.some((e) => e.id === curEp.id)) {
        const merged = dedupePodcastEpisodes(items, curEp).map((item) =>
          item.id === curEp.id ? curEp : item,
        )
        patch({
          upNextQueue: nextUpNextQueue,
          active: { ...snapshot.active, episodes: merged },
        })
        return
      }
    }
    patch({ upNextQueue: nextUpNextQueue })
  }

  const loadUpNextQueue = async (force = false) => {
    if (!force && (snapshot.upNextQueue.loading || snapshot.upNextQueue.loaded)) return
    const reqId = ++upNextReqSeq
    patch({ upNextQueue: { ...snapshot.upNextQueue, loading: true } })
    try {
      const res = await api.getPodcastQueue()
      if (reqId !== upNextReqSeq) return
      applyUpNextQueueItems(res.items || [], res.updatedAt || 0)
    } catch {
      if (reqId === upNextReqSeq) {
        patch({ upNextQueue: { ...snapshot.upNextQueue, loading: false } })
      }
    }
  }

  const enqueueUpNextItem = async (episodeId: string, position: 'next' | 'last' = 'last') => {
    const reqId = ++upNextReqSeq
    const res = await api.enqueuePodcastQueueItem(episodeId, position)
    if (reqId !== upNextReqSeq) return
    applyUpNextQueueItems(res.items || [], res.updatedAt || 0)
  }

  const removeUpNextItem = async (episodeId: string) => {
    const prevActive =
      snapshot.active?.kind === 'podcast' && snapshot.active.queueSource.kind === 'up-next'
        ? snapshot.active
        : null
    const prevIdx = prevActive ? prevActive.episodes.findIndex((e) => e.id === episodeId) : -1

    const reqId = ++upNextReqSeq
    const res = await api.removePodcastQueueItem(episodeId)
    if (reqId !== upNextReqSeq) return

    const items = res.items || []
    const updatedAt = res.updatedAt || 0
    const curActive =
      snapshot.active?.kind === 'podcast' && snapshot.active.queueSource.kind === 'up-next'
        ? snapshot.active
        : null

    if (curActive && curActive.currentEpisode.id === episodeId) {
      patch({ upNextQueue: { items, loaded: true, loading: false, updatedAt } })
      if (items.length === 0) {
        stop()
        return
      }
      const nextTarget = items[prevIdx >= 0 ? Math.min(prevIdx, items.length - 1) : 0]
      const nextPod = curActive.podcast.id === nextTarget.podcastId ? curActive.podcast : null
      await playPodcastEpisode(nextPod, nextTarget, undefined, items, { kind: 'up-next' })
      return
    }

    applyUpNextQueueItems(items, updatedAt)
  }

  const moveUpNextItem = async (episodeId: string, direction: 'up' | 'down') => {
    const cur = snapshot.upNextQueue.items
    const idx = cur.findIndex((item) => item.id === episodeId)
    if (idx < 0) return
    const targetIdx = direction === 'up' ? idx - 1 : idx + 1
    if (targetIdx < 0 || targetIdx >= cur.length) return
    const next = [...cur]
    const [moved] = next.splice(idx, 1)
    next.splice(targetIdx, 0, moved)
    applyUpNextQueueItems(next, snapshot.upNextQueue.updatedAt)

    const reqId = ++upNextReqSeq
    try {
      const res = await api.savePodcastQueue(next.map((item) => item.id))
      if (reqId !== upNextReqSeq) return
      applyUpNextQueueItems(res.items || [], res.updatedAt || 0)
    } catch {
      if (reqId === upNextReqSeq) {
        void loadUpNextQueue(true)
      }
    }
  }

  const removeFinishedFromUpNextQueue = async () => {
    const remaining = snapshot.upNextQueue.items.filter((item) => !item.progress?.isFinished)
    const reqId = ++upNextReqSeq
    const res = await api.savePodcastQueue(remaining.map((item) => item.id))
    if (reqId !== upNextReqSeq) return

    const items = res.items || []
    const updatedAt = res.updatedAt || 0
    const curActive =
      snapshot.active?.kind === 'podcast' && snapshot.active.queueSource.kind === 'up-next'
        ? snapshot.active
        : null

    if (curActive && !items.some((e) => e.id === curActive.currentEpisode.id)) {
      patch({ upNextQueue: { items, loaded: true, loading: false, updatedAt } })
      if (items.length === 0) {
        stop()
        return
      }
      const nextTarget = items[0]
      const nextPod = curActive.podcast.id === nextTarget.podcastId ? curActive.podcast : null
      await playPodcastEpisode(nextPod, nextTarget, undefined, items, { kind: 'up-next' })
      return
    }

    applyUpNextQueueItems(items, updatedAt)
  }

  const clearUpNextQueue = async () => {
    const reqId = ++upNextReqSeq
    const res = await api.clearPodcastQueue()
    if (reqId !== upNextReqSeq) return
    patch({
      upNextQueue: {
        items: res.items || [],
        loaded: true,
        loading: false,
        updatedAt: res.updatedAt || 0,
      },
    })
    if (snapshot.active?.kind === 'podcast' && snapshot.active.queueSource.kind === 'up-next') {
      stop()
    }
  }

  const playFromUpNextQueue = async (startEpisodeId?: string) => {
    const items = snapshot.upNextQueue.items
    if (items.length === 0) return
    const target = startEpisodeId ? items.find((item) => item.id === startEpisodeId) || items[0] : items[0]
    await playPodcastEpisode(null, target, undefined, items, { kind: 'up-next' })
  }

  const resetUpNextQueue = () => {
    upNextReqSeq += 1
    patch({ upNextQueue: createInitialUpNextQueue() })
  }

  const togglePlay = async () => {
    const next = !snapshot.playing
    if (next) {
      const idleMs = clock.now() - snapshot.lastLocalActivityAt
      if (idleMs >= IDLE_REMOTE_CHECK_MS) {
        await checkActiveMediaRemoteProgress()
      }
      patch({ playing: true, lastLocalActivityAt: clock.now() })
    } else {
      patch({ playing: false, lastLocalActivityAt: clock.now() })
      await syncProgressNow()
    }
  }

  const playFromPodcastQueue = async (episodeId: string) => {
    if (snapshot.active?.kind !== 'podcast') return
    const target = snapshot.active.episodes.find((e) => e.id === episodeId)
    if (!target) return
    if (snapshot.active.currentEpisode.id === episodeId) {
      await togglePlay()
      return
    }
    const nextPod = snapshot.active.podcast.id === target.podcastId ? snapshot.active.podcast : null
    await playPodcastEpisode(nextPod, target, undefined, snapshot.active.episodes, snapshot.active.queueSource)
  }

  const removeFromPodcastQueue = async (episodeId: string) => {
    if (snapshot.active?.kind !== 'podcast') return
    const active = snapshot.active
    if (active.queueSource.kind === 'up-next') {
      await removeUpNextItem(episodeId)
      return
    }
    const idx = active.episodes.findIndex((e) => e.id === episodeId)
    if (idx < 0) return
    const nextList = active.episodes.filter((e) => e.id !== episodeId)
    if (active.currentEpisode.id !== episodeId) {
      patch({ active: { ...active, episodes: nextList } })
      return
    }
    if (nextList.length === 0) {
      stop()
      return
    }
    const nextTarget = nextList[Math.min(idx, nextList.length - 1)]
    patch({ active: { ...active, episodes: nextList } })
    const nextPod = active.podcast.id === nextTarget.podcastId ? active.podcast : null
    await playPodcastEpisode(nextPod, nextTarget, undefined, nextList, active.queueSource)
  }

  const clearPodcastQueue = async () => {
    if (snapshot.active?.kind === 'podcast' && snapshot.active.queueSource.kind === 'up-next') {
      await clearUpNextQueue()
      return
    }
    stop()
  }

  const seekTo = (sec: number) => {
    const clamped = Math.max(0, sec)
    patch({
      pendingSeekSec: clamped,
      currentTime: clamped,
      syncConflict: null,
      lastLocalActivityAt: clock.now(),
    })
    scheduleDebouncedSeekSync()
  }

  const skipBy = (deltaSec: number) => {
    const active = snapshot.active
    const fallbackDur = active ? active.currentEpisode.duration || 999999 : 999999
    const maxD = snapshot.duration > 0 ? snapshot.duration : fallbackDur
    const target = Math.max(0, Math.min(maxD, snapshot.currentTime + deltaSec))
    patch({
      pendingSeekSec: target,
      currentTime: target,
      syncConflict: null,
      lastLocalActivityAt: clock.now(),
    })
    scheduleDebouncedSeekSync()
  }

  const setSpeed = (speed: PlaybackSpeed) => {
    patch({ speed })
    const active = snapshot.active
    if (!active) return
    if (active.kind === 'podcast') {
      void api.updatePodcastEpisodeProgress(active.currentEpisode.id, {
        positionSec: snapshot.currentTime,
        durationSec: snapshot.duration || active.currentEpisode.duration || 0,
        playbackSpeed: speed,
      })
    } else {
      void api.updateProgress(active.book.id, {
        episodeId: active.currentEpisode.id,
        episodePositionSec: snapshot.currentTime,
        playbackSpeed: speed,
      })
    }
  }

  const nextEpisode = async () => {
    const active = snapshot.active
    if (!active || active.episodes.length === 0) return

    const idx = active.episodes.findIndex((e) => e.id === active.currentEpisode.id)
    if (active.kind === 'podcast') {
      if (idx >= 0 && idx + 1 < active.episodes.length) {
        const nextEp = active.episodes[idx + 1]
        const nextPod = active.podcast.id === nextEp.podcastId ? active.podcast : null
        await playPodcastEpisode(nextPod, nextEp, undefined, active.episodes, active.queueSource)
      }
      return
    }

    if (idx >= 0 && idx + 1 < active.episodes.length) {
      const nextEp = active.episodes[idx + 1]
      await playBookEpisode(active.book, nextEp, active.book.skipIntroSec || 0, active.episodes)
      return
    }

    // Manual next on the final audiobook episode pauses & marks the book finished
    // WITHOUT marking the final episode played (only natural completion in onAudioEnded marks it played).
    patch({ playing: false })
    try {
      const res = await api.updateProgress(active.book.id, {
        episodeId: active.currentEpisode.id,
        episodePositionSec: active.currentEpisode.duration || snapshot.duration || snapshot.currentTime,
        isFinished: true,
        force: true,
      })
      if (res.progress && snapshot.active?.kind === 'book' && snapshot.active.book.id === active.book.id) {
        patch({
          active: {
            ...snapshot.active,
            book: { ...snapshot.active.book, progress: res.progress },
          },
          ...nextSyncInvalidation(snapshot.progressSyncVersion, {
            scope: 'book',
            bookId: active.book.id,
            episodeId: active.currentEpisode.id,
          }),
        })
      }
    } catch {
      // ignore transient error
    }
  }

  const prevEpisode = async () => {
    const active = snapshot.active
    if (!active || active.episodes.length === 0) return

    const idx = active.episodes.findIndex((e) => e.id === active.currentEpisode.id)
    if (idx <= 0) return

    if (active.kind === 'podcast') {
      const prevEp = active.episodes[idx - 1]
      const prevPod = active.podcast.id === prevEp.podcastId ? active.podcast : null
      await playPodcastEpisode(prevPod, prevEp, undefined, active.episodes, active.queueSource)
    } else {
      const prevEp = active.episodes[idx - 1]
      await playBookEpisode(active.book, prevEp, active.book.skipIntroSec || 0, active.episodes)
    }
  }

  const onAudioEnded = async () => {
    const active = snapshot.active
    if (!active) return

    if (active.kind === 'podcast') {
      const finishedEp = active.currentEpisode
      const dur = snapshot.duration || finishedEp.duration || snapshot.currentTime
      let updatedProg = finishedEp.progress
      try {
        const res = await api.updatePodcastEpisodeProgress(finishedEp.id, {
          positionSec: dur,
          durationSec: dur,
          playbackSpeed: snapshot.speed,
          isFinished: true,
          force: true,
        })
        if (res.progress) {
          updatedProg = res.progress
        }
      } catch {
        // ignore transient error
      }

      const nowMs = clock.now()
      const nowSec = Math.floor(nowMs / 1000)
      const finishedProg: PodcastProgress = updatedProg
        ? { ...updatedProg, isFinished: true }
        : {
            username: finishedEp.progress?.username || '',
            podcastId: finishedEp.podcastId,
            episodeId: finishedEp.id,
            positionSec: dur,
            durationSec: dur,
            progressRatio: 1,
            playbackSpeed: snapshot.speed,
            isFinished: true,
            lastPlayedAt: nowSec,
            updatedAt: nowSec,
            updatedAtMs: nowMs,
          }
      const nextUpNextItems = patchPodcastEpisodeProgress(
        snapshot.upNextQueue.items,
        finishedEp.id,
        finishedProg,
      )
      const nextUpNextQueue =
        nextUpNextItems !== snapshot.upNextQueue.items
          ? { ...snapshot.upNextQueue, items: nextUpNextItems }
          : snapshot.upNextQueue

      if (snapshot.active?.kind === 'podcast') {
        const nextEpisodes = patchPodcastEpisodeProgress(
          snapshot.active.episodes,
          finishedEp.id,
          finishedProg,
        )
        const updatedCur =
          snapshot.active.currentEpisode.id === finishedEp.id
            ? nextEpisodes.find((ep) => ep.id === finishedEp.id) ?? {
                ...snapshot.active.currentEpisode,
                progress: finishedProg,
              }
            : snapshot.active.currentEpisode
        patch({
          ...nextSyncInvalidation(snapshot.progressSyncVersion, {
            scope: 'podcast',
            podcastId: finishedEp.podcastId,
            episodeId: finishedEp.id,
          }),
          upNextQueue: nextUpNextQueue,
          active: {
            ...snapshot.active,
            episodes: nextEpisodes,
            currentEpisode: updatedCur,
          },
        })
      } else {
        patch({
          ...nextSyncInvalidation(snapshot.progressSyncVersion, {
            scope: 'podcast',
            podcastId: finishedEp.podcastId,
            episodeId: finishedEp.id,
          }),
          upNextQueue: nextUpNextQueue,
        })
      }

      if (snapshot.active?.kind !== 'podcast' || snapshot.active.currentEpisode.id !== finishedEp.id) {
        return
      }
      const idx = snapshot.active.episodes.findIndex((e) => e.id === finishedEp.id)
      if (idx >= 0 && idx + 1 < snapshot.active.episodes.length) {
        const nextEp = snapshot.active.episodes[idx + 1]
        const nextPod = snapshot.active.podcast.id === nextEp.podcastId ? snapshot.active.podcast : null
        await playPodcastEpisode(nextPod, nextEp, undefined, snapshot.active.episodes, snapshot.active.queueSource)
      } else {
        patch({ playing: false })
      }
      return
    }

    await markCurrentBookEpisodePlayed()
    await nextEpisode()
  }

  const handleAudioTimeUpdate = (currentTime: number, reportedDuration: number) => {
    const active = snapshot.active
    if (!active) return

    const nowMs = clock.now()
    const decision = evaluateTimeUpdate({
      active,
      playing: snapshot.playing,
      currentTime,
      reportedDuration,
      nowMs,
      lastSyncAtMs,
      markedPlayedKey,
      outroTriggeredKey,
    })

    patch({
      currentTime,
      lastLocalActivityAt: snapshot.playing ? nowMs : snapshot.lastLocalActivityAt,
    })

    if (decision.shouldMarkBookEpisodePlayed) {
      markedPlayedKey = decision.activeKey
      void markCurrentBookEpisodePlayed()
    }

    if (decision.shouldTriggerOutroEnd) {
      outroTriggeredKey = decision.activeKey
      void onAudioEnded()
      return
    }

    if (decision.shouldPeriodicSync) {
      lastSyncAtMs = nowMs
      void syncProgressNow()
    }
  }

  const resolveSyncConflict = async (action: 'acceptRemote' | 'keepLocal') => {
    const { nextSnapshot, shouldForceSync } = resolveSyncConflictTransition(snapshot, action, clock.now())
    if (nextSnapshot !== snapshot) {
      update(nextSnapshot)
    }
    if (shouldForceSync) {
      await syncProgressNow({ force: true })
    }
  }

  const updateBookLocally = (updated: Book) => {
    if (snapshot.active?.kind !== 'book' || snapshot.active.book.id !== updated.id) return
    const curBook = snapshot.active.book
    patch({
      active: {
        ...snapshot.active,
        book: { ...curBook, ...updated, progress: updated.progress ?? curBook.progress },
      },
    })
  }

  const updateBookPrefsLocally = (bookId: string, skipIntroSec: number, skipOutroSec: number) => {
    if (snapshot.active?.kind !== 'book' || snapshot.active.book.id !== bookId) return
    patch({
      active: {
        ...snapshot.active,
        book: { ...snapshot.active.book, skipIntroSec, skipOutroSec },
      },
    })
  }

  const updatePodcastPrefsLocally = (podcastId: string, skipIntroSec: number, skipOutroSec: number) => {
    const cached = podcastCache.get(podcastId)
    if (cached) {
      podcastCache.set(podcastId, { ...cached, skipIntroSec, skipOutroSec })
    }
    if (snapshot.active?.kind !== 'podcast' || snapshot.active.podcast.id !== podcastId) return
    patch({
      active: {
        ...snapshot.active,
        podcast: { ...snapshot.active.podcast, skipIntroSec, skipOutroSec },
      },
    })
  }

  const setPodcastEpisodeFinished = async (
    episode: PodcastEpisode,
    finished: boolean,
  ): Promise<{ progress: PodcastProgress | null; skipped?: boolean }> => {
    const key = `podcast:${episode.id}`
    if (pendingFinishKeys.has(key)) {
      return { progress: episode.progress ?? null, skipped: true }
    }
    pendingFinishKeys.add(key)
    try {
      const dur = episode.duration || 0
      const positionSec = finished ? dur || episode.progress?.positionSec || 0 : 0
      const res = await api.updatePodcastEpisodeProgress(episode.id, {
        positionSec,
        durationSec: dur,
        isFinished: finished,
        force: true,
      })
      const nowMs = clock.now()
      const nowSec = Math.floor(nowMs / 1000)
      const updatedProg: PodcastProgress =
        res.progress ?? {
          username: episode.progress?.username || '',
          podcastId: episode.podcastId,
          episodeId: episode.id,
          positionSec,
          durationSec: dur,
          progressRatio: finished ? 1 : 0,
          playbackSpeed: episode.progress?.playbackSpeed ?? snapshot.speed,
          isFinished: finished,
          lastPlayedAt: nowSec,
          updatedAt: nowSec,
          updatedAtMs: nowMs,
        }

      const nextUpNextItems = patchPodcastEpisodeProgress(
        snapshot.upNextQueue.items,
        episode.id,
        updatedProg,
      )
      const nextUpNextQueue =
        nextUpNextItems !== snapshot.upNextQueue.items
          ? { ...snapshot.upNextQueue, items: nextUpNextItems }
          : snapshot.upNextQueue

      if (snapshot.active?.kind === 'podcast') {
        const active = snapshot.active
        const idx = active.episodes.findIndex((e) => e.id === episode.id)
        if (finished && active.currentEpisode.id === episode.id) {
          if (active.queueSource.kind === 'up-next') {
            const nextEpisodes = patchPodcastEpisodeProgress(active.episodes, episode.id, updatedProg)
            if (idx >= 0 && idx + 1 < nextEpisodes.length) {
              const nextTarget = nextEpisodes[idx + 1]
              patch({
                upNextQueue: nextUpNextQueue,
                active: {
                  ...active,
                  episodes: nextEpisodes,
                  currentEpisode: { ...active.currentEpisode, progress: updatedProg },
                },
              })
              const nextPod = active.podcast.id === nextTarget.podcastId ? active.podcast : null
              await playPodcastEpisode(nextPod, nextTarget, undefined, nextEpisodes, active.queueSource)
            } else {
              patch({
                upNextQueue: nextUpNextQueue,
                active: {
                  ...active,
                  episodes: nextEpisodes,
                  currentEpisode: { ...active.currentEpisode, progress: updatedProg },
                },
              })
              stop()
            }
          } else {
            const nextList = active.episodes.filter((e) => e.id !== episode.id)
            if (idx >= 0 && idx < nextList.length) {
              const nextTarget = nextList[idx]
              patch({ upNextQueue: nextUpNextQueue, active: { ...active, episodes: nextList } })
              const nextPod = active.podcast.id === nextTarget.podcastId ? active.podcast : null
              await playPodcastEpisode(nextPod, nextTarget, undefined, nextList, active.queueSource)
            } else {
              if (nextUpNextQueue !== snapshot.upNextQueue) {
                patch({ upNextQueue: nextUpNextQueue })
              }
              stop()
            }
          }
        } else if (idx >= 0 || active.currentEpisode.id === episode.id) {
          const nextEpisodes = patchPodcastEpisodeProgress(active.episodes, episode.id, updatedProg)
          const nextCurrent =
            active.currentEpisode.id === episode.id
              ? { ...active.currentEpisode, progress: updatedProg }
              : active.currentEpisode
          patch({
            upNextQueue: nextUpNextQueue,
            active: {
              ...active,
              episodes: nextEpisodes,
              currentEpisode: nextCurrent,
            },
          })
        } else if (nextUpNextQueue !== snapshot.upNextQueue) {
          patch({ upNextQueue: nextUpNextQueue })
        }
      } else if (nextUpNextQueue !== snapshot.upNextQueue) {
        patch({ upNextQueue: nextUpNextQueue })
      }

      bumpProgressSyncVersion({
        scope: 'podcast',
        podcastId: episode.podcastId,
        episodeId: episode.id,
      })
      return { progress: updatedProg }
    } finally {
      pendingFinishKeys.delete(key)
    }
  }

  const setBookFinished = async (
    book: Book,
    finished: boolean,
  ): Promise<{ progress: PlaybackProgress | null; skipped?: boolean }> => {
    const key = `book:${book.id}`
    if (pendingFinishKeys.has(key)) {
      return { progress: book.progress ?? null, skipped: true }
    }
    pendingFinishKeys.add(key)
    try {
      const wasFinished = Boolean(book.progress?.isFinished)
      const res = await api.updateProgress(book.id, {
        isFinished: finished,
        undoFinish: wasFinished && !finished,
        force: true,
      })
      const updatedProg = res.progress ?? null
      if (updatedProg && snapshot.active?.kind === 'book' && snapshot.active.book.id === book.id) {
        patch({
          ...(finished ? { playing: false } : {}),
          active: {
            ...snapshot.active,
            book: { ...snapshot.active.book, progress: updatedProg },
          },
        })
      }
      bumpProgressSyncVersion({
        scope: 'book',
        bookId: book.id,
      })
      return { progress: updatedProg }
    } finally {
      pendingFinishKeys.delete(key)
    }
  }

  return {
    getSnapshot: () => snapshot,
    subscribe: (listener: (snap: PlaybackSnapshot) => void) => {
      listeners.add(listener)
      return () => {
        listeners.delete(listener)
      }
    },
    playBookEpisode,
    resumeBook,
    relistenBook,
    markCurrentBookEpisodePlayed,
    setBookFinished,
    setPodcastEpisodeFinished,
    playPodcastEpisode,
    playPodcastEpisodeWithAllUnplayed,
    playFromPodcastQueue,
    removeFromPodcastQueue,
    clearPodcastQueue,
    loadUpNextQueue,
    enqueueUpNextItem,
    removeUpNextItem,
    moveUpNextItem,
    removeFinishedFromUpNextQueue,
    clearUpNextQueue,
    playFromUpNextQueue,
    resetUpNextQueue,
    togglePlay,
    setPlaying: (playing: boolean) => patch({ playing }),
    setCurrentTime: (currentTime: number) =>
      patch({
        currentTime,
        lastLocalActivityAt: snapshot.playing ? clock.now() : snapshot.lastLocalActivityAt,
      }),
    setDuration: (duration: number) => patch({ duration }),
    setBuffering: (buffering: boolean) => patch({ buffering }),
    seekTo,
    skipBy,
    clearPendingSeek: () => patch({ pendingSeekSec: null }),
    setSpeed,
    nextEpisode,
    prevEpisode,
    onAudioEnded,
    handleAudioTimeUpdate,
    syncProgressNow,
    flushKeepaliveIfActive,
    bumpProgressSyncVersion,
    applyRemoteProgressEvent,
    resolveSyncConflict,
    dismissSyncConflict: () => patch({ syncConflict: null }),
    checkActiveMediaRemoteProgress,
    updateBookLocally,
    updateBookPrefsLocally,
    updatePodcastPrefsLocally,
    stop,
    reset,
  }
}

export type PlaybackEngine = ReturnType<typeof createPlaybackEngine>
