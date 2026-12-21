import { afterEach, describe, expect, it, vi } from 'vitest'
import type { PlaybackEngine } from '../engine'
import { FOREGROUND_REFRESH_THROTTLE_MS } from '../policy'
import { startPlaybackSyncRuntime } from '../syncRuntime'
import type { BrowserLifecyclePort, EventSourceLike } from '../types'

class FakeEventSource implements EventSourceLike {
  onopen: ((ev: Event) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  closed = false
  private listeners = new Map<string, Array<(ev: MessageEvent) => void>>()

  constructor(public url: string) {}

  addEventListener(type: string, listener: (ev: MessageEvent) => void) {
    const list = this.listeners.get(type) ?? []
    list.push(listener)
    this.listeners.set(type, list)
  }

  emitOpen() {
    this.onopen?.(new Event('open'))
  }

  emitError() {
    this.onerror?.(new Event('error'))
  }

  emitMessage(type: string, data: string) {
    const ev = { data } as MessageEvent
    for (const fn of this.listeners.get(type) ?? []) {
      fn(ev)
    }
  }

  close() {
    this.closed = true
  }
}

function makeFakeLifecycle() {
  let hidden = false
  const visListeners = new Set<() => void>()
  const focusListeners = new Set<() => void>()
  const pageHideListeners = new Set<() => void>()

  const lifecycle: BrowserLifecyclePort = {
    isHidden: () => hidden,
    onVisibilityChange: (cb) => {
      visListeners.add(cb)
      return () => visListeners.delete(cb)
    },
    onFocus: (cb) => {
      focusListeners.add(cb)
      return () => focusListeners.delete(cb)
    },
    onPageHide: (cb) => {
      pageHideListeners.add(cb)
      return () => pageHideListeners.delete(cb)
    },
  }

  return {
    lifecycle,
    setHidden: (val: boolean) => {
      hidden = val
      for (const cb of visListeners) cb()
    },
    emitFocus: () => {
      for (const cb of focusListeners) cb()
    },
    emitPageHide: () => {
      for (const cb of pageHideListeners) cb()
    },
    counts: () => ({ vis: visListeners.size, focus: focusListeners.size, pageHide: pageHideListeners.size }),
  }
}

function makeStubEngine() {
  return {
    bumpProgressSyncVersion: vi.fn(),
    checkActiveMediaRemoteProgress: vi.fn(async () => {}),
    applyRemoteProgressEvent: vi.fn(),
    flushKeepaliveIfActive: vi.fn(),
  } as unknown as PlaybackEngine
}

afterEach(() => {
  vi.useRealTimers()
})

describe('startPlaybackSyncRuntime', () => {
  it('reconnects SSE with exponential backoff capped at 10s and refreshes after reconnect', () => {
    vi.useFakeTimers()
    const sources: FakeEventSource[] = []
    const engine = makeStubEngine()
    const lc = makeFakeLifecycle()

    const dispose = startPlaybackSyncRuntime(engine, {
      getEventsUrl: () => '/api/v1/events/progress?token=t',
      createEventSource: (url) => {
        const es = new FakeEventSource(url)
        sources.push(es)
        return es
      },
      lifecycle: lc.lifecycle,
    })

    expect(sources).toHaveLength(1)
    sources[0].emitOpen()
    // First connect does not trigger reconnect refresh
    expect(engine.bumpProgressSyncVersion).not.toHaveBeenCalled()

    // Error 1 -> retry in 2000ms
    sources[0].emitError()
    expect(sources[0].closed).toBe(true)
    vi.advanceTimersByTime(1999)
    expect(sources).toHaveLength(1)
    vi.advanceTimersByTime(1)
    expect(sources).toHaveLength(2)

    // Error 2 -> retry in 4000ms
    sources[1].emitError()
    vi.advanceTimersByTime(3999)
    expect(sources).toHaveLength(2)
    vi.advanceTimersByTime(1)
    expect(sources).toHaveLength(3)

    // Error 3 -> retry in 8000ms
    sources[2].emitError()
    vi.advanceTimersByTime(8000)
    expect(sources).toHaveLength(4)

    // Error 4 -> capped at 10000ms
    sources[3].emitError()
    vi.advanceTimersByTime(9999)
    expect(sources).toHaveLength(4)
    vi.advanceTimersByTime(1)
    expect(sources).toHaveLength(5)

    // Reconnect succeeds -> resets backoff & triggers refresh
    sources[4].emitOpen()
    expect(engine.bumpProgressSyncVersion).toHaveBeenCalledTimes(1)
    expect(engine.checkActiveMediaRemoteProgress).toHaveBeenCalledTimes(1)

    // Valid progress SSE message is parsed and forwarded; malformed JSON is ignored
    sources[4].emitMessage('progress', '{bad json')
    expect(engine.applyRemoteProgressEvent).not.toHaveBeenCalled()
    sources[4].emitMessage(
      'progress',
      JSON.stringify({ mediaType: 'book', bookId: 'b1', progressRatio: 0.5, isFinished: false, lastPlayedAt: 1, updatedAt: 1, updatedAtMs: 1000 }),
    )
    expect(engine.applyRemoteProgressEvent).toHaveBeenCalledTimes(1)

    dispose()
    expect(sources[4].closed).toBe(true)
  })

  it('handles single visibility/focus/pagehide lifecycle with 3s foreground throttle and clean dispose', () => {
    let now = 50000
    const engine = makeStubEngine()
    const lc = makeFakeLifecycle()
    const es = new FakeEventSource('/events')

    const dispose = startPlaybackSyncRuntime(engine, {
      getEventsUrl: () => '/events',
      createEventSource: () => es,
      lifecycle: lc.lifecycle,
      clock: { now: () => now },
    })

    expect(lc.counts()).toEqual({ vis: 1, focus: 1, pageHide: 1 })

    // Going hidden or pagehide flushes keepalive
    lc.setHidden(true)
    expect(engine.flushKeepaliveIfActive).toHaveBeenCalledTimes(1)
    lc.emitPageHide()
    expect(engine.flushKeepaliveIfActive).toHaveBeenCalledTimes(2)

    // Returning visible triggers refresh
    lc.setHidden(false)
    expect(engine.bumpProgressSyncVersion).toHaveBeenCalledTimes(1)
    expect(engine.checkActiveMediaRemoteProgress).toHaveBeenCalledTimes(1)

    // Focus within 3s throttle is ignored
    now += FOREGROUND_REFRESH_THROTTLE_MS - 1
    lc.emitFocus()
    expect(engine.bumpProgressSyncVersion).toHaveBeenCalledTimes(1)

    // Focus after 3s triggers refresh
    now += 1
    lc.emitFocus()
    expect(engine.bumpProgressSyncVersion).toHaveBeenCalledTimes(2)

    dispose()
    expect(es.closed).toBe(true)
    expect(lc.counts()).toEqual({ vis: 0, focus: 0, pageHide: 0 })
  })
})
