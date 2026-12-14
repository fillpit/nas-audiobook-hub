import { useEffect } from 'react'
import { RefreshCw, X } from 'lucide-react'
import { formatDuration, progressEventsUrl } from '../api/client'
import { usePlayerStore, type ProgressSyncEvent } from '../stores/usePlayerStore'

export function ProgressSyncManager() {
  const syncConflict = usePlayerStore((s) => s.syncConflict)
  const resolveSyncConflict = usePlayerStore((s) => s.resolveSyncConflict)
  const dismissSyncConflict = usePlayerStore((s) => s.dismissSyncConflict)

  useEffect(() => {
    let es: EventSource | null = null
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null
    let disposed = false
    let retryDelayMs = 2000
    let hasConnectedOnce = false

    const connect = () => {
      if (disposed) return
      const url = progressEventsUrl()
      es = new EventSource(url)

      es.onopen = () => {
        retryDelayMs = 2000
        if (hasConnectedOnce) {
          usePlayerStore.getState().bumpProgressSyncVersion()
          void usePlayerStore.getState().checkActiveMediaRemoteProgress()
        }
        hasConnectedOnce = true
      }

      es.addEventListener('progress', (ev) => {
        try {
          const parsed = JSON.parse((ev as MessageEvent).data) as ProgressSyncEvent
          usePlayerStore.getState().applyRemoteProgressEvent(parsed)
        } catch {
          // ignore malformed SSE payload
        }
      })

      es.onerror = () => {
        if (es) {
          es.close()
          es = null
        }
        if (disposed) return
        if (reconnectTimer) clearTimeout(reconnectTimer)
        const wait = retryDelayMs
        retryDelayMs = Math.min(10000, retryDelayMs * 2)
        reconnectTimer = setTimeout(connect, wait)
      }
    }

    connect()

    let lastFocusRefreshAt = 0
    const onForeground = () => {
      if (document.visibilityState === 'hidden') return
      const now = Date.now()
      if (now - lastFocusRefreshAt < 3000) return
      lastFocusRefreshAt = now
      usePlayerStore.getState().bumpProgressSyncVersion()
      void usePlayerStore.getState().checkActiveMediaRemoteProgress()
    }

    document.addEventListener('visibilitychange', onForeground)
    window.addEventListener('focus', onForeground)

    return () => {
      disposed = true
      if (reconnectTimer) clearTimeout(reconnectTimer)
      if (es) es.close()
      document.removeEventListener('visibilitychange', onForeground)
      window.removeEventListener('focus', onForeground)
    }
  }, [])

  if (!syncConflict) return null

  const targetText = syncConflict.episodeLabel
    ? `${syncConflict.episodeLabel} · ${formatDuration(syncConflict.remotePositionSec)}`
    : formatDuration(syncConflict.remotePositionSec)

  return (
    <div className="border-t border-amber-500/30 bg-amber-500/12 px-4 py-2 text-xs text-amber-100 shrink-0">
      <div className="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <RefreshCw className="h-3.5 w-3.5 shrink-0 text-amber-400" />
          <span>
            其他设备已更新播放进度至 <strong className="font-semibold text-amber-300">{targetText}</strong>
          </span>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void resolveSyncConflict('acceptRemote')}
            className="cursor-pointer rounded-lg bg-amber-500 px-2.5 py-1 text-[11px] font-semibold text-slate-950 hover:bg-amber-400"
          >
            同步至此位置
          </button>
          <button
            type="button"
            onClick={() => void resolveSyncConflict('keepLocal')}
            className="cursor-pointer rounded-lg border border-white/15 bg-white/5 px-2.5 py-1 text-[11px] font-medium text-slate-200 hover:bg-white/10"
          >
            保持当前
          </button>
          <button
            type="button"
            onClick={dismissSyncConflict}
            aria-label="关闭提示"
            className="cursor-pointer rounded-lg p-1 text-slate-400 hover:bg-white/10 hover:text-white"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </div>
  )
}
