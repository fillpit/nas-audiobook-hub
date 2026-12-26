import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Book, Episode, PlaybackProgress, Podcast, PodcastEpisode, PodcastProgress } from '../../api/client'
import { createPlaybackEngine } from '../engine'
import { IDLE_REMOTE_CHECK_MS, PERIODIC_SYNC_INTERVAL_MS, SEEK_SYNC_DEBOUNCE_MS } from '../policy'
import type { PlaybackApiPort } from '../types'

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 'book-1',
    title: '三体',
    subtitle: '',
    author: '刘慈欣',
    narrator: '王明军',
    year: 2020,
    genre: '科幻',
    language: 'zh',
    description: '',
    series: '',
    seriesSeq: '',
    coverArtId: '',
    relDir: '王明军/三体',
    originalRelDir: '',
    trashedAt: 0,
    episodeCount: 2,
    totalDuration: 600,
    totalSize: 1000,
    skipIntroSec: 12,
    skipOutroSec: 10,
    scrapeSource: '',
    scrapeConfidence: 0,
    scrapeStatus: '',
    status: 'active',
    createdAt: 0,
    updatedAt: 0,
    ...overrides,
  }
}

function makeEp(id: string, indexNum: number, startOffset: number, duration = 300): Episode {
  return {
    id,
    bookId: 'book-1',
    indexNum,
    title: `第${indexNum}集`,
    fileName: `0${indexNum}.mp3`,
    relPath: `0${indexNum}.mp3`,
    duration,
    startOffset,
    bitRate: 128,
    sampleRate: 44100,
    channels: 2,
    size: 500,
    suffix: 'mp3',
    contentType: 'audio/mpeg',
  }
}

function makePodcast(id = 'pod-1'): Podcast {
  return {
    id,
    feedUrl: 'https://example.com/feed.xml',
    title: '测试播客',
    author: '主播',
    description: '',
    link: '',
    language: '',
    category: '',
    explicit: false,
    imageUrl: '',
    coverArtId: '',
    relDir: '',
    autoDownload: true,
    autoDownloadLimit: 0,
    retentionCount: 0,
    skipIntroSec: 0,
    skipOutroSec: 0,
    lastFetchedAt: 0,
    lastEpisodeAt: 0,
    lastError: '',
    episodeCount: 1,
    downloadedCount: 0,
    totalSize: 0,
    createdAt: 0,
    updatedAt: 0,
  }
}

function makePodEp(id = 'pep-1', podcastId = 'pod-1'): PodcastEpisode {
  return {
    id,
    podcastId,
    guid: id,
    title: `单集 ${id}`,
    subtitle: '',
    summary: '',
    descriptionHtml: '',
    audioUrl: 'https://example.com/a.mp3',
    imageUrl: '',
    link: '',
    publishedAt: 1700000000,
    duration: 300,
    season: 0,
    episodeNum: 1,
    episodeType: 'full',
    explicit: false,
    enclosureType: 'audio/mpeg',
    enclosureLength: 0,
    bitRate: 0,
    sampleRate: 0,
    channels: 0,
    size: 0,
    suffix: 'mp3',
    contentType: 'audio/mpeg',
    relPath: '',
    fileName: '',
    downloadStatus: 'downloaded',
    downloadError: '',
    downloadedAt: 0,
    createdAt: 0,
    updatedAt: 0,
  }
}

function makeFakeApi(initialQueue: PodcastEpisode[] = []) {
  const sampleProgress: PlaybackProgress = {
    username: 'alice',
    bookId: 'book-1',
    currentEpisodeId: 'ep-1',
    episodePositionSec: 0,
    totalPositionSec: 0,
    progressRatio: 0,
    playbackSpeed: 1,
    isFinished: false,
    lastPlayedAt: 100,
    updatedAt: 100,
    updatedAtMs: 100000,
  }
  const samplePodProgress: PodcastProgress = {
    username: 'alice',
    podcastId: 'pod-1',
    episodeId: 'pep-1',
    positionSec: 0,
    durationSec: 300,
    progressRatio: 0,
    playbackSpeed: 1,
    isFinished: false,
    lastPlayedAt: 100,
    updatedAt: 100,
    updatedAtMs: 100000,
  }
  const api: PlaybackApiPort = {
    listEpisodes: vi.fn(async () => ({ items: [makeEp('ep-1', 1, 0), makeEp('ep-2', 2, 300)], total: 2 })),
    getBookProgress: vi.fn(async () => ({ progress: sampleProgress })),
    updateProgress: vi.fn(async (_bookId, payload) => ({
      progress: {
        ...sampleProgress,
        currentEpisodeId: payload.episodeId ?? 'ep-1',
        episodePositionSec: payload.episodePositionSec ?? 0,
        isFinished: payload.isFinished ?? false,
      },
      applied: true,
      stale: false,
    })),
    syncBookProgressKeepalive: vi.fn(),
    relistenBook: vi.fn(async () => ({ progress: sampleProgress, playedEpisodeIds: [] })),
    updatePlayedEpisodes: vi.fn(async () => ({ playedEpisodeIds: ['ep-2'] })),
    getPodcast: vi.fn(async (id) => ({ podcast: makePodcast(id) })),
    getPodcastEpisodeProgress: vi.fn(async () => ({ progress: samplePodProgress })),
    updatePodcastEpisodeProgress: vi.fn(async (_id, payload) => ({
      progress: { ...samplePodProgress, positionSec: payload.positionSec, isFinished: payload.isFinished ?? false },
      applied: true,
      stale: false,
    })),
    syncPodcastProgressKeepalive: vi.fn(),
    latestPodcastEpisodes: vi.fn(async () => ({ items: [makePodEp('pep-1'), makePodEp('pep-2')], total: 2 })),
    getPodcastQueue: vi.fn(async () => ({
      username: 'alice',
      items: [...queueItems],
      updatedAt: queueUpdatedAt,
    })),
    savePodcastQueue: vi.fn(async (episodeIds: string[]) => {
      queueItems = episodeIds.map((id) => knownPodEps.get(id)).filter((e): e is PodcastEpisode => Boolean(e))
      queueUpdatedAt += 1
      return { username: 'alice', items: [...queueItems], updatedAt: queueUpdatedAt }
    }),
    enqueuePodcastQueueItem: vi.fn(async (episodeId: string, position: 'next' | 'last' = 'last') => {
      const target = knownPodEps.get(episodeId) ?? makePodEp(episodeId)
      knownPodEps.set(episodeId, target)
      const filtered = queueItems.filter((e) => e.id !== episodeId)
      queueItems = position === 'next' ? [target, ...filtered] : [...filtered, target]
      queueUpdatedAt += 1
      return { username: 'alice', items: [...queueItems], updatedAt: queueUpdatedAt }
    }),
    removePodcastQueueItem: vi.fn(async (episodeId: string) => {
      queueItems = queueItems.filter((e) => e.id !== episodeId)
      queueUpdatedAt += 1
      return { username: 'alice', items: [...queueItems], updatedAt: queueUpdatedAt }
    }),
    clearPodcastQueue: vi.fn(async () => {
      queueItems = []
      queueUpdatedAt += 1
      return { username: 'alice', items: [], updatedAt: queueUpdatedAt }
    }),
  }
  let queueItems = [...initialQueue]
  let queueUpdatedAt = 1
  const knownPodEps = new Map<string, PodcastEpisode>(initialQueue.map((e) => [e.id, e]))
  return api
}

afterEach(() => {
  vi.useRealTimers()
})

describe('createPlaybackEngine', () => {
  it('skips intro, normalizes speed, and writes optimistic progress on playBookEpisode', async () => {
    const api = makeFakeApi()
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1', clock: { now: () => 50000 } })
    const book = makeBook({ progress: { username: 'a', bookId: 'book-1', currentEpisodeId: 'ep-1', episodePositionSec: 0, totalPositionSec: 0, progressRatio: 0, playbackSpeed: 1.5, isFinished: false, lastPlayedAt: 1, updatedAt: 1 } })
    const eps = [makeEp('ep-1', 1, 0), makeEp('ep-2', 2, 300)]

    await engine.playBookEpisode(book, eps[0], 0, eps)
    const snap = engine.getSnapshot()
    expect(snap.active?.kind).toBe('book')
    expect(snap.currentTime).toBe(12)
    expect(snap.pendingSeekSec).toBe(12)
    expect(snap.speed).toBe(1.5)
    expect(api.updateProgress).toHaveBeenCalledWith(
      'book-1',
      expect.objectContaining({ episodeId: 'ep-1', episodePositionSec: 12, playbackSpeed: 1.5, force: true }),
    )
  })

  it('distinguishes manual nextEpisode from natural onAudioEnded on the last audiobook episode (defect #3 regression)', async () => {
    const api = makeFakeApi()
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1' })
    const eps = [makeEp('ep-1', 1, 0), makeEp('ep-2', 2, 300)]
    await engine.playBookEpisode(makeBook(), eps[1], 10, eps, true)

    // Manual next on final episode marks book finished WITHOUT marking final episode played.
    await engine.nextEpisode()
    expect(api.updatePlayedEpisodes).not.toHaveBeenCalled()
    expect(api.updateProgress).toHaveBeenCalledWith(
      'book-1',
      expect.objectContaining({ episodeId: 'ep-2', isFinished: true, force: true }),
    )
    expect(engine.getSnapshot().playing).toBe(false)

    // Natural audio completion marks final episode played AND finishes the book.
    await engine.onAudioEnded()
    expect(api.updatePlayedEpisodes).toHaveBeenCalledWith('book-1', { action: 'mark', episodeId: 'ep-2' })
    expect(api.updateProgress).toHaveBeenCalledTimes(2)
  })

  it('debounces seek sync by 800ms and cancels pending sync & cache on reset (defect #2 regression)', async () => {
    vi.useFakeTimers()
    let now = 10000
    const api = makeFakeApi()
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1', clock: { now: () => now } })

    const ep = makePodEp('pep-1', 'pod-1')
    await engine.playPodcastEpisode(makePodcast('pod-1'), ep, 5)
    vi.mocked(api.updatePodcastEpisodeProgress).mockClear()

    // Schedule debounced seek sync, then reset (simulating logout) -> must NOT fire after 800ms.
    engine.seekTo(120)
    vi.advanceTimersByTime(SEEK_SYNC_DEBOUNCE_MS - 1)
    expect(api.updatePodcastEpisodeProgress).not.toHaveBeenCalled()

    engine.reset()
    vi.advanceTimersByTime(2000)
    expect(api.updatePodcastEpisodeProgress).not.toHaveBeenCalled()
    expect(engine.getSnapshot().active).toBeNull()

    // podcastCache was cleared by reset(), so playing again re-fetches podcast metadata.
    await engine.playPodcastEpisode(null, ep, 0)
    expect(api.getPodcast).toHaveBeenCalledWith('pod-1')
  })

  it('cancels in-flight unplayed queue hydration when reset is called', async () => {
    let resolveLatest!: (v: { items: PodcastEpisode[]; total: number }) => void
    let startedLatest!: () => void
    const latestStarted = new Promise<void>((resolve) => {
      startedLatest = resolve
    })
    const api = makeFakeApi()
    api.latestPodcastEpisodes = vi.fn(() => {
      startedLatest()
      return new Promise<{ items: PodcastEpisode[]; total: number }>((resolve) => {
        resolveLatest = resolve
      })
    })
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1' })

    const promise = engine.playPodcastEpisodeWithAllUnplayed(makePodEp('pep-1'), [makePodEp('pep-1')])
    await latestStarted
    engine.reset()
    resolveLatest({ items: [makePodEp('pep-1'), makePodEp('pep-2')], total: 2 })
    await promise

    expect(engine.getSnapshot().active).toBeNull()
  })

  it('handles timeupdate near-end mark played, outro skip, and periodic sync', async () => {
    let now = 20000
    const api = makeFakeApi()
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1', clock: { now: () => now } })
    const eps = [makeEp('ep-1', 1, 0), makeEp('ep-2', 2, 300)]
    await engine.playBookEpisode(makeBook({ skipOutroSec: 10 }), eps[0], 50, eps, true)

    // Periodic sync triggers at 10s intervals
    engine.handleAudioTimeUpdate(60, 300)
    expect(api.updateProgress).toHaveBeenCalledTimes(1)

    now += PERIODIC_SYNC_INTERVAL_MS - 1000
    engine.handleAudioTimeUpdate(69, 300)
    expect(api.updateProgress).toHaveBeenCalledTimes(1)

    // Reaching near-end + outro window marks episode played and triggers advance to ep-2
    now += 2000
    engine.handleAudioTimeUpdate(291, 300)
    await Promise.resolve()
    await Promise.resolve()
    expect(api.updatePlayedEpisodes).toHaveBeenCalledWith('book-1', { action: 'mark', episodeId: 'ep-1' })
    const activeAfter = engine.getSnapshot().active
    expect(activeAfter?.kind === 'book' && activeAfter.currentEpisode.id).toBe('ep-2')
  })

  it('checks remote progress before resuming after >=5s idle and reconciles stale writes', async () => {
    let now = 100000
    const api = makeFakeApi()
    vi.mocked(api.getBookProgress).mockResolvedValue({
      progress: {
        username: 'alice',
        bookId: 'book-1',
        currentEpisodeId: 'ep-1',
        episodePositionSec: 180,
        totalPositionSec: 180,
        progressRatio: 0.3,
        playbackSpeed: 1,
        isFinished: false,
        lastPlayedAt: 200,
        updatedAt: 200,
        updatedAtMs: 200000,
        deviceId: 'ios-1',
      },
    })
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1', clock: { now: () => now } })
    const eps = [makeEp('ep-1', 1, 0)]
    await engine.playBookEpisode(makeBook(), eps[0], 20, eps, true)
    engine.setPlaying(false)

    // Advance past 5s idle window -> togglePlay fetches remote progress and aligns silently while paused.
    now += IDLE_REMOTE_CHECK_MS + 100
    await engine.togglePlay()
    expect(api.getBookProgress).toHaveBeenCalledWith('book-1')
    expect(engine.getSnapshot().currentTime).toBe(180)
    expect(engine.getSnapshot().playing).toBe(true)

    // Stale server response feeds back conflict while playing.
    vi.mocked(api.updateProgress).mockResolvedValueOnce({
      applied: false,
      stale: true,
      progress: {
        username: 'alice',
        bookId: 'book-1',
        currentEpisodeId: 'ep-1',
        episodePositionSec: 250,
        totalPositionSec: 250,
        progressRatio: 0.4,
        playbackSpeed: 1,
        isFinished: false,
        lastPlayedAt: 300,
        updatedAt: 300,
        updatedAtMs: 300000,
        deviceId: 'ios-2',
      },
    })
    await engine.syncProgressNow()
    expect(engine.getSnapshot().syncConflict?.remotePositionSec).toBe(250)
  })

  it('setPodcastEpisodeFinished advances to next queued episode and emits scoped invalidation', async () => {
    const api = makeFakeApi()
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1', clock: { now: () => 50000 } })
    const pep1 = makePodEp('pep-1', 'pod-1')
    const pep2 = makePodEp('pep-2', 'pod-1')
    await engine.playPodcastEpisode(makePodcast('pod-1'), pep1, 30, [pep1, pep2], {
      kind: 'context',
      label: '待听队列',
    })

    await engine.setPodcastEpisodeFinished(pep1, true)
    const snap = engine.getSnapshot()
    expect(snap.active?.kind).toBe('podcast')
    if (snap.active?.kind === 'podcast') {
      expect(snap.active.episodes.map((e) => e.id)).toEqual(['pep-2'])
      expect(snap.active.currentEpisode.id).toBe('pep-2')
    }
    expect(snap.lastSyncInvalidation).toEqual({
      seq: 1,
      scope: 'podcast',
      podcastId: 'pod-1',
      episodeId: 'pep-1',
    })
  })

  it('setPodcastEpisodeFinished stops only when finishing the final queued episode', async () => {
    const api = makeFakeApi()
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1', clock: { now: () => 50000 } })
    const pep1 = makePodEp('pep-1', 'pod-1')
    const pep2 = makePodEp('pep-2', 'pod-1')
    await engine.playPodcastEpisode(makePodcast('pod-1'), pep2, 30, [pep1, pep2], {
      kind: 'context',
      label: '待听队列',
    })

    await engine.setPodcastEpisodeFinished(pep2, true)
    const snap = engine.getSnapshot()
    expect(snap.active).toBeNull()
    expect(snap.playing).toBe(false)
    expect(snap.lastSyncInvalidation).toEqual({
      seq: 1,
      scope: 'podcast',
      podcastId: 'pod-1',
      episodeId: 'pep-2',
    })
  })

  it('setPodcastEpisodeFinished updates non-current queued item in place without interrupting playback', async () => {
    const api = makeFakeApi()
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1', clock: { now: () => 50000 } })
    const pep1 = makePodEp('pep-1', 'pod-1')
    const pep2 = makePodEp('pep-2', 'pod-1')
    await engine.playPodcastEpisode(makePodcast('pod-1'), pep1, 30, [pep1, pep2], {
      kind: 'context',
      label: '待听队列',
    })

    await engine.setPodcastEpisodeFinished(pep2, true)
    const snap = engine.getSnapshot()
    expect(snap.playing).toBe(true)
    expect(snap.active?.kind).toBe('podcast')
    if (snap.active?.kind === 'podcast') {
      expect(snap.active.currentEpisode.id).toBe('pep-1')
      expect(snap.active.episodes.find((e) => e.id === 'pep-2')?.progress?.isFinished).toBe(true)
    }

    await engine.setPodcastEpisodeFinished(pep2, false)
    const snap2 = engine.getSnapshot()
    if (snap2.active?.kind === 'podcast') {
      expect(snap2.active.episodes.find((e) => e.id === 'pep-2')?.progress?.isFinished).toBe(false)
    }
  })

  it('setPodcastEpisodeFinished guards against concurrent duplicate calls for the same episode', async () => {
    let resolveReq!: (v: { progress: PodcastProgress; applied: boolean; stale: boolean }) => void
    const api = makeFakeApi()
    api.updatePodcastEpisodeProgress = vi.fn(
      () =>
        new Promise<{ progress: PodcastProgress; applied: boolean; stale: boolean }>((resolve) => {
          resolveReq = resolve
        }),
    )
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1' })
    const pep1 = makePodEp('pep-1', 'pod-1')

    const p1 = engine.setPodcastEpisodeFinished(pep1, true)
    const p2 = engine.setPodcastEpisodeFinished(pep1, true)
    expect(await p2).toEqual({ progress: null, skipped: true })
    expect(api.updatePodcastEpisodeProgress).toHaveBeenCalledTimes(1)

    resolveReq({
      progress: {
        username: 'alice',
        podcastId: 'pod-1',
        episodeId: 'pep-1',
        positionSec: 300,
        durationSec: 300,
        progressRatio: 1,
        playbackSpeed: 1,
        isFinished: true,
        lastPlayedAt: 100,
        updatedAt: 100,
        updatedAtMs: 100000,
      },
      applied: true,
      stale: false,
    })
    const res1 = await p1
    expect(res1.skipped).toBeUndefined()
    expect(res1.progress?.isFinished).toBe(true)
  })

  it('setBookFinished pauses active book, updates progress, and sends undoFinish when unmarking', async () => {
    const api = makeFakeApi()
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1' })
    const book = makeBook()
    const eps = [makeEp('ep-1', 1, 0), makeEp('ep-2', 2, 300)]
    await engine.playBookEpisode(book, eps[0], 20, eps, true)

    const markRes = await engine.setBookFinished(book, true)
    expect(markRes.progress?.isFinished).toBe(true)
    expect(engine.getSnapshot().playing).toBe(false)
    const markActive = engine.getSnapshot().active
    expect(markActive?.kind === 'book' && markActive.book.progress?.isFinished).toBe(true)
    expect(engine.getSnapshot().lastSyncInvalidation).toEqual({
      seq: 1,
      scope: 'book',
      bookId: 'book-1',
    })

    const finishedBook = makeBook({ progress: markRes.progress! })
    await engine.setBookFinished(finishedBook, false)
    expect(api.updateProgress).toHaveBeenLastCalledWith('book-1', {
      isFinished: false,
      undoFinish: true,
      force: true,
    })
    const unmarkActive = engine.getSnapshot().active
    expect(unmarkActive?.kind === 'book' && unmarkActive.book.progress?.isFinished).toBe(false)
  })

  it('persists Up-Next queue mutations and rolls back moveItem failure', async () => {
    const pep1 = makePodEp('pep-1', 'pod-1')
    const pep2 = makePodEp('pep-2', 'pod-1')
    const pep3 = makePodEp('pep-3', 'pod-1')
    const api = makeFakeApi([pep1, pep2])
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1' })

    await engine.loadUpNextQueue()
    expect(engine.getSnapshot().upNextQueue.items.map((e) => e.id)).toEqual(['pep-1', 'pep-2'])
    expect(engine.getSnapshot().upNextQueue.loaded).toBe(true)

    await engine.enqueueUpNextItem(pep3.id, 'next')
    expect(engine.getSnapshot().upNextQueue.items.map((e) => e.id)).toEqual(['pep-3', 'pep-1', 'pep-2'])

    await engine.moveUpNextItem('pep-1', 'up')
    expect(engine.getSnapshot().upNextQueue.items.map((e) => e.id)).toEqual(['pep-1', 'pep-3', 'pep-2'])

    // Simulate server failure on move -> reloads authoritative queue
    vi.mocked(api.savePodcastQueue).mockRejectedValueOnce(new Error('network'))
    await engine.moveUpNextItem('pep-2', 'up')
    await Promise.resolve()
    await Promise.resolve()
    expect(api.getPodcastQueue).toHaveBeenCalledTimes(2)
    expect(engine.getSnapshot().upNextQueue.items.map((e) => e.id)).toEqual(['pep-1', 'pep-3', 'pep-2'])
  })

  it('syncs PlayerBar remove/clear to persisted backend ONLY when queueSource is up-next (split-brain regression)', async () => {
    const pep1 = makePodEp('pep-1', 'pod-1')
    const pep2 = makePodEp('pep-2', 'pod-1')
    const ctxEp = makePodEp('ctx-1', 'pod-2')
    const api = makeFakeApi([pep1, pep2])
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1' })

    await engine.loadUpNextQueue()

    // Playing a temporary context queue must NOT mutate persisted Up-Next queue.
    await engine.playPodcastEpisode(makePodcast('pod-2'), ctxEp, 0, [ctxEp, pep1], {
      kind: 'context',
      label: '搜索：测试',
    })
    await engine.removeFromPodcastQueue(ctxEp.id)
    expect(api.removePodcastQueueItem).not.toHaveBeenCalled()
    await engine.clearPodcastQueue()
    expect(api.clearPodcastQueue).not.toHaveBeenCalled()
    expect(engine.getSnapshot().upNextQueue.items.map((e) => e.id)).toEqual(['pep-1', 'pep-2'])

    // Playing persisted Up-Next queue routes PlayerBar remove/clear directly to backend.
    await engine.playFromUpNextQueue(pep1.id)
    await engine.removeFromPodcastQueue(pep1.id)
    expect(api.removePodcastQueueItem).toHaveBeenCalledWith('pep-1')
    expect(engine.getSnapshot().upNextQueue.items.map((e) => e.id)).toEqual(['pep-2'])
    const afterRemoveActive = engine.getSnapshot().active
    expect(afterRemoveActive?.kind === 'podcast' && afterRemoveActive.currentEpisode.id).toBe('pep-2')

    await engine.clearPodcastQueue()
    expect(api.clearPodcastQueue).toHaveBeenCalledTimes(1)
    expect(engine.getSnapshot().upNextQueue.items).toEqual([])
    expect(engine.getSnapshot().active).toBeNull()
  })

  it('keeps Up-Next episodes in queue on onAudioEnded and setPodcastEpisodeFinished while advancing playback', async () => {
    const pep1 = makePodEp('pep-1', 'pod-1')
    const pep2 = makePodEp('pep-2', 'pod-1')
    const pep3 = makePodEp('pep-3', 'pod-1')
    const api = makeFakeApi([pep1, pep2, pep3])
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1' })

    await engine.loadUpNextQueue()
    await engine.playFromUpNextQueue(pep1.id)

    await engine.onAudioEnded()
    let snap = engine.getSnapshot()
    expect(snap.upNextQueue.items.map((e) => e.id)).toEqual(['pep-1', 'pep-2', 'pep-3'])
    expect(snap.upNextQueue.items[0].progress?.isFinished).toBe(true)
    expect(snap.active?.kind === 'podcast' && snap.active.currentEpisode.id).toBe('pep-2')
    expect(snap.active?.kind === 'podcast' && snap.active.episodes.map((e) => e.id)).toEqual([
      'pep-1',
      'pep-2',
      'pep-3',
    ])

    await engine.setPodcastEpisodeFinished(pep2, true)
    snap = engine.getSnapshot()
    expect(snap.upNextQueue.items.map((e) => e.id)).toEqual(['pep-1', 'pep-2', 'pep-3'])
    expect(snap.upNextQueue.items[1].progress?.isFinished).toBe(true)
    expect(snap.active?.kind === 'podcast' && snap.active.currentEpisode.id).toBe('pep-3')

    // Clearing finished removes pep-1 and pep-2, keeping active pep-3 playing.
    await engine.removeFinishedFromUpNextQueue()
    snap = engine.getSnapshot()
    expect(snap.upNextQueue.items.map((e) => e.id)).toEqual(['pep-3'])
    expect(snap.active?.kind === 'podcast' && snap.active.episodes.map((e) => e.id)).toEqual(['pep-3'])
  })

  it('drops stale in-flight loadUpNextQueue response after reset and updates queue on remote SSE event', async () => {
    let resolveQueue!: (v: { username: string; items: PodcastEpisode[]; updatedAt: number }) => void
    const api = makeFakeApi()
    api.getPodcastQueue = vi.fn(
      () =>
        new Promise<{ username: string; items: PodcastEpisode[]; updatedAt: number }>((resolve) => {
          resolveQueue = resolve
        }),
    )
    const engine = createPlaybackEngine({ api, getDeviceId: () => 'web-1' })

    const p = engine.loadUpNextQueue(true)
    engine.reset()
    resolveQueue({ username: 'alice', items: [makePodEp('stale-1')], updatedAt: 99 })
    await p
    expect(engine.getSnapshot().upNextQueue.items).toEqual([])
    expect(engine.getSnapshot().upNextQueue.loaded).toBe(false)

    // Now test SSE remote progress update on loaded queue item.
    const ep = makePodEp('pep-sse', 'pod-1')
    api.getPodcastQueue = vi.fn(async () => ({ username: 'alice', items: [ep], updatedAt: 10 }))
    await engine.loadUpNextQueue(true)
    engine.applyRemoteProgressEvent({
      mediaType: 'podcast',
      podcastId: 'pod-1',
      episodeId: 'pep-sse',
      positionSec: 250,
      durationSec: 300,
      progressRatio: 0.83,
      isFinished: true,
      lastPlayedAt: 500,
      updatedAt: 500,
      updatedAtMs: 500000,
      deviceId: 'ios-1',
    })
    expect(engine.getSnapshot().upNextQueue.items[0].progress?.isFinished).toBe(true)
    expect(engine.getSnapshot().upNextQueue.items[0].progress?.positionSec).toBe(250)
  })
})
