import type { PlaybackEngine } from './engine'
import { FOREGROUND_REFRESH_THROTTLE_MS } from './policy'
import type {
  BrowserLifecyclePort,
  EventSourceFactory,
  EventSourceLike,
  PlaybackClock,
  PlaybackScheduler,
  ProgressSyncEvent,
  TimerHandle,
} from './types'

const INITIAL_RETRY_DELAY_MS = 2000
const MAX_RETRY_DELAY_MS = 10000

export interface PlaybackSyncRuntimePorts {
  getEventsUrl: () => string
  createEventSource: EventSourceFactory
  lifecycle: BrowserLifecyclePort
  clock?: PlaybackClock
  scheduler?: PlaybackScheduler
}

export function startPlaybackSyncRuntime(engine: PlaybackEngine, ports: PlaybackSyncRuntimePorts): () => void {
  const clock = ports.clock ?? { now: () => Date.now() }
  const scheduler = ports.scheduler ?? {
    setTimeout: (fn, delayMs) => setTimeout(fn, delayMs),
    clearTimeout: (handle) => clearTimeout(handle as ReturnType<typeof setTimeout>),
  }

  let es: EventSourceLike | null = null
  let reconnectTimer: TimerHandle | null = null
  let disposed = false
  let retryDelayMs = INITIAL_RETRY_DELAY_MS
  let hasConnectedOnce = false
  let lastFocusRefreshAt = 0

  const refreshForeground = () => {
    const now = clock.now()
    if (now - lastFocusRefreshAt < FOREGROUND_REFRESH_THROTTLE_MS) return
    lastFocusRefreshAt = now
    engine.bumpProgressSyncVersion()
    void engine.checkActiveMediaRemoteProgress()
  }

  const connect = () => {
    if (disposed) return
    const current = ports.createEventSource(ports.getEventsUrl())
    es = current

    current.onopen = () => {
      retryDelayMs = INITIAL_RETRY_DELAY_MS
      if (hasConnectedOnce) {
        engine.bumpProgressSyncVersion()
        void engine.checkActiveMediaRemoteProgress()
      }
      hasConnectedOnce = true
    }

    current.addEventListener('progress', (ev) => {
      try {
        const parsed = JSON.parse(String(ev.data)) as ProgressSyncEvent
        engine.applyRemoteProgressEvent(parsed)
      } catch {
        // ignore malformed SSE payload
      }
    })

    current.onerror = () => {
      if (es) {
        es.close()
        es = null
      }
      if (disposed) return
      if (reconnectTimer !== null) {
        scheduler.clearTimeout(reconnectTimer)
      }
      const wait = retryDelayMs
      retryDelayMs = Math.min(MAX_RETRY_DELAY_MS, retryDelayMs * 2)
      reconnectTimer = scheduler.setTimeout(() => {
        reconnectTimer = null
        connect()
      }, wait)
    }
  }

  connect()

  const offVisibility = ports.lifecycle.onVisibilityChange(() => {
    if (ports.lifecycle.isHidden()) {
      engine.flushKeepaliveIfActive()
    } else {
      refreshForeground()
    }
  })

  const offFocus = ports.lifecycle.onFocus(() => {
    if (!ports.lifecycle.isHidden()) {
      refreshForeground()
    }
  })

  const offPageHide = ports.lifecycle.onPageHide(() => {
    engine.flushKeepaliveIfActive()
  })

  return () => {
    disposed = true
    if (reconnectTimer !== null) {
      scheduler.clearTimeout(reconnectTimer)
      reconnectTimer = null
    }
    if (es) {
      es.close()
      es = null
    }
    offVisibility()
    offFocus()
    offPageHide()
  }
}

export function createBrowserSyncPorts(getEventsUrl: () => string): PlaybackSyncRuntimePorts {
  return {
    getEventsUrl,
    createEventSource: (url) => new EventSource(url),
    lifecycle: {
      isHidden: () => document.visibilityState === 'hidden',
      onVisibilityChange: (cb) => {
        document.addEventListener('visibilitychange', cb)
        return () => document.removeEventListener('visibilitychange', cb)
      },
      onFocus: (cb) => {
        window.addEventListener('focus', cb)
        return () => window.removeEventListener('focus', cb)
      },
      onPageHide: (cb) => {
        window.addEventListener('pagehide', cb)
        return () => window.removeEventListener('pagehide', cb)
      },
    },
  }
}
