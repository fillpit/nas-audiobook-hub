import { useState } from 'react'
import { ListChecks, ListPlus } from 'lucide-react'
import { usePodcastQueueStore } from '../stores/usePodcastQueueStore'

export function QueueToggleButton({
  episodeId,
  compact = false,
}: {
  episodeId: string
  compact?: boolean
}) {
  const inQueue = usePodcastQueueStore((s) => s.items.some((item) => item.id === episodeId))
  const enqueue = usePodcastQueueStore((s) => s.enqueue)
  const remove = usePodcastQueueStore((s) => s.remove)
  const [busy, setBusy] = useState(false)

  const handleClick = async () => {
    if (busy) return
    setBusy(true)
    try {
      if (inQueue) {
        await remove(episodeId)
      } else {
        await enqueue(episodeId, 'last')
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <button
      type="button"
      disabled={busy}
      onClick={() => void handleClick()}
      title={inQueue ? '从待播队列移除' : '加入待播队列'}
      aria-label={inQueue ? '从待播队列移除' : '加入待播队列'}
      className={`inline-flex cursor-pointer items-center gap-1 rounded-xl border text-xs transition disabled:opacity-50 ${
        compact ? 'px-2 py-1.5' : 'px-2.5 py-1.5'
      } ${
        inQueue
          ? 'border-sh-accent-border bg-sh-accent-soft text-sh-accent-text hover:opacity-90'
          : 'border-sh-border bg-sh-tint text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading'
      }`}
    >
      {inQueue ? <ListChecks className="h-3.5 w-3.5" /> : <ListPlus className="h-3.5 w-3.5" />}
      {!compact && <span>{inQueue ? '已待播' : '待播'}</span>}
    </button>
  )
}
