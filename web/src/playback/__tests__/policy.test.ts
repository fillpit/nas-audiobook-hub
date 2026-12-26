import { describe, expect, it } from 'vitest'
import type { Book, Episode, Podcast, PodcastEpisode } from '../../api/client'
import {
  derivePlayerBarView,
  evaluateTimeUpdate,
  KEEPALIVE_ACTIVITY_WINDOW_MS,
  matchesSyncInvalidation,
  PERIODIC_SYNC_INTERVAL_MS,
  reconcileRemoteProgressEvent,
  resolveSyncConflictTransition,
  shouldFlushKeepalive,
} from '../policy'
import type { PlaybackSnapshot, ProgressSyncEvent } from '../types'

const sampleBook: Book = {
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
  skipIntroSec: 0,
  skipOutroSec: 0,
  scrapeSource: '',
  scrapeConfidence: 0,
  scrapeStatus: '',
  status: 'active',
  createdAt: 0,
  updatedAt: 0,
}

const ep1: Episode = {
  id: 'ep-1',
  bookId: 'book-1',
  indexNum: 1,
  title: '第1集',
  fileName: '01.mp3',
  relPath: '01.mp3',
  duration: 300,
  startOffset: 0,
  bitRate: 128,
  sampleRate: 44100,
  channels: 2,
  size: 500,
  suffix: 'mp3',
  contentType: 'audio/mpeg',
}

const ep2: Episode = { ...ep1, id: 'ep-2', indexNum: 2, title: '第2集', startOffset: 300 }

const samplePod: Podcast = {
  id: 'pod-1',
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
  skipOutroSec: 15,
  lastFetchedAt: 0,
  lastEpisodeAt: 0,
  lastError: '',
  episodeCount: 2,
  downloadedCount: 0,
  totalSize: 0,
  createdAt: 0,
  updatedAt: 0,
}

const pep1: PodcastEpisode = {
  id: 'pep-1',
  podcastId: 'pod-1',
  guid: 'g1',
  title: '单集 1',
  subtitle: '',
  summary: '',
  descriptionHtml: '',
  audioUrl: 'https://example.com/1.mp3',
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

const pep2: PodcastEpisode = { ...pep1, id: 'pep-2', guid: 'g2', title: '单集 2' }

function bookSnapshot(overrides: Partial<PlaybackSnapshot> = {}): PlaybackSnapshot {
  return {
    active: { kind: 'book', book: sampleBook, episodes: [ep1, ep2], currentEpisode: ep1 },
    upNextQueue: { items: [], loaded: false, loading: false, updatedAt: 0 },
    playing: true,
    currentTime: 20,
    duration: 300,
    speed: 1,
    buffering: false,
    pendingSeekSec: null,
    progressSyncVersion: 0,
    lastSyncInvalidation: null,
    syncConflict: null,
    lastLocalActivityAt: 1000,
    ...overrides,
  }
}

function podcastSnapshot(overrides: Partial<PlaybackSnapshot> = {}): PlaybackSnapshot {
  return {
    active: {
      kind: 'podcast',
      podcast: samplePod,
      episodes: [pep1, pep2],
      currentEpisode: pep1,
      queueSource: { kind: 'context', label: '订阅队列' },
      queueLoading: false,
    },
    upNextQueue: { items: [], loaded: false, loading: false, updatedAt: 0 },
    playing: true,
    currentTime: 20,
    duration: 300,
    speed: 1,
    buffering: false,
    pendingSeekSec: null,
    progressSyncVersion: 0,
    lastSyncInvalidation: null,
    syncConflict: null,
    lastLocalActivityAt: 1000,
    ...overrides,
  }
}

describe('evaluateTimeUpdate', () => {
  it('marks long audiobook episode played within min(10s, 5%) near end once', () => {
    const active = { kind: 'book' as const, book: sampleBook, episodes: [ep1, ep2], currentEpisode: ep1 }
    const d1 = evaluateTimeUpdate({
      active,
      playing: true,
      currentTime: 290, // 10s left on 300s episode
      reportedDuration: 300,
      nowMs: 5000,
      lastSyncAtMs: 0,
      markedPlayedKey: '',
      outroTriggeredKey: '',
    })
    expect(d1.shouldMarkBookEpisodePlayed).toBe(true)

    const d2 = evaluateTimeUpdate({
      active,
      playing: true,
      currentTime: 295,
      reportedDuration: 300,
      nowMs: 5000,
      lastSyncAtMs: 0,
      markedPlayedKey: 'book:ep-1',
      outroTriggeredKey: '',
    })
    expect(d2.shouldMarkBookEpisodePlayed).toBe(false)
  })

  it('uses min(3s, 10%) threshold for short (<30s) audiobook episodes', () => {
    const shortEp: Episode = { ...ep1, duration: 20 }
    const active = { kind: 'book' as const, book: sampleBook, episodes: [shortEp], currentEpisode: shortEp }
    const before = evaluateTimeUpdate({
      active,
      playing: true,
      currentTime: 17.5, // threshold is 2s -> triggers at 18s
      reportedDuration: 20,
      nowMs: 1000,
      lastSyncAtMs: 1000,
      markedPlayedKey: '',
      outroTriggeredKey: '',
    })
    expect(before.shouldMarkBookEpisodePlayed).toBe(false)

    const atThreshold = evaluateTimeUpdate({
      active,
      playing: true,
      currentTime: 18,
      reportedDuration: 20,
      nowMs: 1000,
      lastSyncAtMs: 1000,
      markedPlayedKey: '',
      outroTriggeredKey: '',
    })
    expect(atThreshold.shouldMarkBookEpisodePlayed).toBe(true)
  })

  it('triggers skip-outro and suppresses periodic sync on the same tick', () => {
    const active = {
      kind: 'podcast' as const,
      podcast: samplePod, // skipOutroSec = 15
      episodes: [pep1],
      currentEpisode: pep1,
      queueSource: { kind: 'context' as const, label: 'q' },
      queueLoading: false,
    }
    const decision = evaluateTimeUpdate({
      active,
      playing: true,
      currentTime: 286, // 14s remaining <= 15s outro
      reportedDuration: 300,
      nowMs: PERIODIC_SYNC_INTERVAL_MS + 5000,
      lastSyncAtMs: 0,
      markedPlayedKey: '',
      outroTriggeredKey: '',
    })
    expect(decision.shouldMarkBookEpisodePlayed).toBe(false)
    expect(decision.shouldTriggerOutroEnd).toBe(true)
    expect(decision.shouldPeriodicSync).toBe(false)
  })

  it('triggers periodic sync every 10s when not ending', () => {
    const active = { kind: 'book' as const, book: sampleBook, episodes: [ep1], currentEpisode: ep1 }
    const tooSoon = evaluateTimeUpdate({
      active,
      playing: true,
      currentTime: 30,
      reportedDuration: 300,
      nowMs: PERIODIC_SYNC_INTERVAL_MS - 1,
      lastSyncAtMs: 0,
      markedPlayedKey: '',
      outroTriggeredKey: '',
    })
    expect(tooSoon.shouldPeriodicSync).toBe(false)

    const due = evaluateTimeUpdate({
      active,
      playing: true,
      currentTime: 30,
      reportedDuration: 300,
      nowMs: PERIODIC_SYNC_INTERVAL_MS,
      lastSyncAtMs: 0,
      markedPlayedKey: '',
      outroTriggeredKey: '',
    })
    expect(due.shouldPeriodicSync).toBe(true)
  })
})

describe('reconcileRemoteProgressEvent', () => {
  it('ignores echo events from the current device', () => {
    const snap = bookSnapshot()
    const evt: ProgressSyncEvent = {
      mediaType: 'book',
      bookId: 'book-1',
      episodeId: 'ep-1',
      episodePositionSec: 120,
      totalPositionSec: 120,
      progressRatio: 0.2,
      isFinished: false,
      lastPlayedAt: 100,
      updatedAt: 100,
      updatedAtMs: 100000,
      deviceId: 'web-me',
    }
    expect(reconcileRemoteProgressEvent(snap, evt, 'web-me')).toBe(snap)
  })

  it('syncs both currentPodcastEpisode and queue item progress (defect #1 regression)', () => {
    const snap = podcastSnapshot({ playing: false, currentTime: 10 })
    const evt: ProgressSyncEvent = {
      mediaType: 'podcast',
      podcastId: 'pod-1',
      episodeId: 'pep-1',
      positionSec: 180,
      durationSec: 300,
      progressRatio: 0.6,
      isFinished: false,
      lastPlayedAt: 200,
      updatedAt: 200,
      updatedAtMs: 200000,
      deviceId: 'ios-1',
    }
    const next = reconcileRemoteProgressEvent(snap, evt, 'web-me')
    expect(next.progressSyncVersion).toBe(1)
    expect(next.currentTime).toBe(180)
    expect(next.pendingSeekSec).toBe(180)
    expect(next.syncConflict).toBeNull()
    expect(next.active?.kind).toBe('podcast')
    if (next.active?.kind === 'podcast') {
      expect(next.active.currentEpisode.progress?.positionSec).toBe(180)
      expect(next.active.episodes[0].progress?.positionSec).toBe(180)
      expect(next.active.episodes[1].progress).toBeUndefined()
    }
  })

  it('creates a conflict notice when playing and remote book event jumps episode', () => {
    const snap = bookSnapshot({ playing: true, currentTime: 25 })
    const evt: ProgressSyncEvent = {
      mediaType: 'book',
      bookId: 'book-1',
      episodeId: 'ep-2',
      episodePositionSec: 60,
      totalPositionSec: 360,
      progressRatio: 0.6,
      isFinished: false,
      lastPlayedAt: 300,
      updatedAt: 300,
      updatedAtMs: 300000,
      deviceId: 'ios-1',
    }
    const next = reconcileRemoteProgressEvent(snap, evt, 'web-me')
    expect(next.syncConflict).toEqual({
      mediaType: 'book',
      bookId: 'book-1',
      episodeId: 'ep-2',
      episodeLabel: '第 2 集',
      remotePositionSec: 60,
      remoteTotalPositionSec: 360,
      localPositionSec: 25,
      isFinished: false,
      updatedAtMs: 300000,
    })

    const accepted = resolveSyncConflictTransition(next, 'acceptRemote', 9999)
    expect(accepted.shouldForceSync).toBe(false)
    expect(accepted.nextSnapshot.currentTime).toBe(60)
    expect(accepted.nextSnapshot.pendingSeekSec).toBe(60)
    expect(accepted.nextSnapshot.active?.kind === 'book' && accepted.nextSnapshot.active.currentEpisode.id).toBe('ep-2')

    const kept = resolveSyncConflictTransition(next, 'keepLocal', 9999)
    expect(kept.shouldForceSync).toBe(true)
    expect(kept.nextSnapshot.syncConflict).toBeNull()
  })

  it('ignores tiny drift (<=5s) without finished state change', () => {
    const snap = bookSnapshot({ playing: true, currentTime: 100 })
    const evt: ProgressSyncEvent = {
      mediaType: 'book',
      bookId: 'book-1',
      episodeId: 'ep-1',
      episodePositionSec: 104,
      totalPositionSec: 104,
      progressRatio: 0.17,
      isFinished: false,
      lastPlayedAt: 100,
      updatedAt: 100,
      updatedAtMs: 100000,
      deviceId: 'ios-1',
    }
    const next = reconcileRemoteProgressEvent(snap, evt, 'web-me')
    expect(next.syncConflict).toBeNull()
    expect(next.pendingSeekSec).toBeNull()
    expect(next.progressSyncVersion).toBe(1)
    expect(next.lastSyncInvalidation).toEqual({
      seq: 1,
      scope: 'book',
      bookId: 'book-1',
      episodeId: 'ep-1',
    })
  })
})

describe('matchesSyncInvalidation', () => {
  it('filters scoped invalidation signals accurately', () => {
    expect(matchesSyncInvalidation(null, { scope: 'all' })).toBe(false)
    expect(matchesSyncInvalidation({ seq: 0, scope: 'all' }, { scope: 'book' })).toBe(false)
    expect(matchesSyncInvalidation({ seq: 1, scope: 'all' }, { scope: 'podcast', episodeId: 'pep-1' })).toBe(true)
    expect(matchesSyncInvalidation({ seq: 1, scope: 'book', bookId: 'b1' }, { scope: 'all' })).toBe(true)

    expect(matchesSyncInvalidation({ seq: 1, scope: 'book', bookId: 'b1' }, { scope: 'podcast' })).toBe(false)
    expect(matchesSyncInvalidation({ seq: 1, scope: 'book', bookId: 'b1' }, { scope: 'book', bookId: 'b1' })).toBe(true)
    expect(matchesSyncInvalidation({ seq: 1, scope: 'book', bookId: 'b1' }, { scope: 'book', bookId: 'b2' })).toBe(false)
    expect(matchesSyncInvalidation({ seq: 1, scope: 'book', bookId: 'b1' }, { scope: 'book' })).toBe(true)

    expect(
      matchesSyncInvalidation(
        { seq: 2, scope: 'podcast', podcastId: 'p1', episodeId: 'e1' },
        { scope: 'podcast', episodeId: 'e1' },
      ),
    ).toBe(true)
    expect(
      matchesSyncInvalidation(
        { seq: 2, scope: 'podcast', podcastId: 'p1', episodeId: 'e1' },
        { scope: 'podcast', episodeId: 'e2' },
      ),
    ).toBe(false)
    expect(
      matchesSyncInvalidation(
        { seq: 2, scope: 'podcast', podcastId: 'p1', episodeId: 'e1' },
        { scope: 'podcast', podcastId: 'p2' },
      ),
    ).toBe(false)
    expect(
      matchesSyncInvalidation(
        { seq: 2, scope: 'podcast', podcastId: 'p1', episodeId: 'e1' },
        { scope: 'podcast', podcastId: 'p1' },
      ),
    ).toBe(true)
    expect(matchesSyncInvalidation({ seq: 2, scope: 'podcast', podcastId: 'p1' }, { scope: 'podcast' })).toBe(true)
  })
})

describe('shouldFlushKeepalive & derivePlayerBarView', () => {
  it('flushes keepalive when playing or recently active within 15s', () => {
    expect(shouldFlushKeepalive(bookSnapshot({ playing: true, lastLocalActivityAt: 0 }), 999999)).toBe(true)
    expect(
      shouldFlushKeepalive(
        bookSnapshot({ playing: false, lastLocalActivityAt: 10000 }),
        10000 + KEEPALIVE_ACTIVITY_WINDOW_MS - 1,
      ),
    ).toBe(true)
    expect(
      shouldFlushKeepalive(
        bookSnapshot({ playing: false, lastLocalActivityAt: 10000 }),
        10000 + KEEPALIVE_ACTIVITY_WINDOW_MS,
      ),
    ).toBe(false)
    expect(shouldFlushKeepalive(bookSnapshot({ active: null }), 1000)).toBe(false)
  })

  it('derives player bar navigation flags uniformly for books and podcasts', () => {
    expect(derivePlayerBarView(bookSnapshot({ active: null }))).toBeNull()
    const bView = derivePlayerBarView(bookSnapshot())
    expect(bView).toMatchObject({
      isPodcast: false,
      totalCount: 2,
      currentIdx: 0,
      hasPrev: false,
      hasNext: true,
      maxDur: 300,
      epTitle: '第1集',
      queueLabel: '三体',
    })
    const pView = derivePlayerBarView(podcastSnapshot({ duration: 0 }))
    expect(pView).toMatchObject({
      isPodcast: true,
      totalCount: 2,
      currentIdx: 0,
      hasPrev: false,
      hasNext: true,
      maxDur: 300,
      epTitle: '单集 1',
      queueLabel: '订阅队列',
    })

    const upNextView = derivePlayerBarView(
      podcastSnapshot({
        active: {
          kind: 'podcast',
          podcast: samplePod,
          episodes: [pep1, pep2],
          currentEpisode: pep1,
          queueSource: { kind: 'up-next' },
          queueLoading: false,
        },
      }),
    )
    expect(upNextView?.queueLabel).toBe('待播队列')
  })

  it('updates upNextQueue item progress on remote podcast event even when inactive or playing a book', () => {
    const evt: ProgressSyncEvent = {
      mediaType: 'podcast',
      podcastId: 'pod-1',
      episodeId: 'pep-2',
      positionSec: 300,
      durationSec: 300,
      progressRatio: 1,
      isFinished: true,
      lastPlayedAt: 500,
      updatedAt: 500,
      updatedAtMs: 500000,
      deviceId: 'ios-1',
    }

    const inactiveSnap = bookSnapshot({
      active: null,
      upNextQueue: { items: [pep1, pep2], loaded: true, loading: false, updatedAt: 10 },
    })
    const nextInactive = reconcileRemoteProgressEvent(inactiveSnap, evt, 'web-me')
    expect(nextInactive.upNextQueue.items[0].progress).toBeUndefined()
    expect(nextInactive.upNextQueue.items[1].progress?.isFinished).toBe(true)
    expect(nextInactive.upNextQueue.items[1].progress?.positionSec).toBe(300)

    const bookSnap = bookSnapshot({
      upNextQueue: { items: [pep1, pep2], loaded: true, loading: false, updatedAt: 10 },
    })
    const nextBook = reconcileRemoteProgressEvent(bookSnap, evt, 'web-me')
    expect(nextBook.active?.kind).toBe('book')
    expect(nextBook.upNextQueue.items[1].progress?.isFinished).toBe(true)
    expect(nextBook.lastSyncInvalidation).toEqual({
      seq: 1,
      scope: 'podcast',
      podcastId: 'pod-1',
      episodeId: 'pep-2',
    })
  })
})
