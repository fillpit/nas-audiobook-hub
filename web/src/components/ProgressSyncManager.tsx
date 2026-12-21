import { useEffect } from 'react'
import { RefreshCw, X } from 'lucide-react'
import { formatDuration, progressEventsUrl } from '../api/client'
import { createBrowserSyncPorts, playbackEngine, startPlaybackSyncRuntime } from '../playback'
import { usePlayerStore } from '../stores/usePlayerStore'

export function ProgressSyncManager() {
  const syncConflict = usePlayerStore((s) => s.syncConflict)

  useEffect(() => {
    return startPlaybackSyncRuntime(playbackEngine, createBrowserSyncPorts(progressEventsUrl))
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
            onClick={() => void playbackEngine.resolveSyncConflict('acceptRemote')}
            className="cursor-pointer rounded-lg bg-amber-500 px-2.5 py-1 text-[11px] font-semibold text-slate-950 hover:bg-amber-400"
          >
            同步至此位置
          </button>
          <button
            type="button"
            onClick={() => void playbackEngine.resolveSyncConflict('keepLocal')}
            className="cursor-pointer rounded-lg border border-white/15 bg-white/5 px-2.5 py-1 text-[11px] font-medium text-slate-200 hover:bg-white/10"
          >
            保持当前
          </button>
          <button
            type="button"
            onClick={playbackEngine.dismissSyncConflict}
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
