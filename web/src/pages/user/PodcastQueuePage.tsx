import { useEffect, useMemo } from 'react'
import {
  ArrowDown,
  ArrowUp,
  CheckCircle2,
  ListMusic,
  Pause,
  Play,
  Radio,
  Rss,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react'
import { formatDuration, formatTotalHours } from '../../api/client'
import { PodcastCover } from '../../components/PodcastCover'
import { usePlayerStore } from '../../stores/usePlayerStore'
import { PODCAST_UP_NEXT_TITLE, usePodcastQueueStore } from '../../stores/usePodcastQueueStore'

export function PodcastQueuePage({
  onOpenPodcast,
  onOpenEpisode,
  onGoInbox,
  onGoPodcasts,
}: {
  onOpenPodcast: (podcastId: string) => void
  onOpenEpisode: (episodeId: string) => void
  onGoInbox: () => void
  onGoPodcasts: () => void
}) {
  const items = usePodcastQueueStore((s) => s.items)
  const loading = usePodcastQueueStore((s) => s.loading)
  const loaded = usePodcastQueueStore((s) => s.loaded)
  const loadQueue = usePodcastQueueStore((s) => s.loadQueue)
  const moveItem = usePodcastQueueStore((s) => s.moveItem)
  const remove = usePodcastQueueStore((s) => s.remove)
  const removeFinished = usePodcastQueueStore((s) => s.removeFinished)
  const clear = usePodcastQueueStore((s) => s.clear)
  const playFromQueue = usePodcastQueueStore((s) => s.playFromQueue)

  const mode = usePlayerStore((s) => s.mode)
  const currentPodcastEpisode = usePlayerStore((s) => s.currentPodcastEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const togglePlay = usePlayerStore((s) => s.togglePlay)

  useEffect(() => {
    void loadQueue(true)
  }, [loadQueue])

  const totalDuration = useMemo(
    () => items.reduce((sum, ep) => sum + (ep.duration || 0), 0),
    [items],
  )
  const finishedCount = useMemo(
    () => items.filter((ep) => ep.progress?.isFinished).length,
    [items],
  )

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-sh-heading">{PODCAST_UP_NEXT_TITLE}</h2>
          <p className="mt-1 text-xs text-sh-secondary">
            跨设备同步的「稍后收听」播客列表 · 共 {items.length} 期
            {totalDuration > 0 ? ` · 预计 ${formatTotalHours(totalDuration)}` : ''}
          </p>
        </div>

        {items.length > 0 && (
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <button
              type="button"
              onClick={() => void playFromQueue()}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
            >
              <Play className="h-3.5 w-3.5 fill-current" />
              <span>全部播放</span>
            </button>
            {finishedCount > 0 && (
              <button
                type="button"
                onClick={() => void removeFinished()}
                className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-3 py-2 text-sh-fg hover:bg-sh-tint-hover"
              >
                <CheckCircle2 className="h-3.5 w-3.5 text-sh-success-text" />
                <span>清理已听完 ({finishedCount})</span>
              </button>
            )}
            <button
              type="button"
              onClick={() => {
                if (window.confirm(`确定要清空待播队列中的全部 ${items.length} 期单集吗？`)) {
                  void clear()
                }
              }}
              className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-danger-border bg-sh-danger-soft px-3 py-2 text-sh-danger-text hover:opacity-90"
            >
              <Trash2 className="h-3.5 w-3.5" />
              <span>清空</span>
            </button>
          </div>
        )}
      </div>

      {loading && !loaded ? (
        <div className="py-12 text-center text-xs text-sh-tertiary">正在加载待播队列...</div>
      ) : items.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-sh-border bg-sh-surface-soft py-20 text-center">
          <ListMusic className="mb-3 h-10 w-10 text-sh-tertiary" />
          <div className="text-sm font-medium text-sh-heading">待播队列为空</div>
          <p className="mt-1 text-xs text-sh-secondary">在最新单集、节目详情或搜索结果中点击「待播」即可加入</p>
          <div className="mt-4 flex items-center gap-2 text-xs">
            <button
              type="button"
              onClick={onGoInbox}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
            >
              <Rss className="h-3.5 w-3.5" />
              <span>去最新单集挑几期</span>
            </button>
            <button
              type="button"
              onClick={onGoPodcasts}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-4 py-2 text-sh-fg hover:bg-sh-tint-hover"
            >
              <Radio className="h-3.5 w-3.5" />
              <span>浏览订阅节目</span>
            </button>
          </div>
        </div>
      ) : (
        <div className="divide-y divide-sh-border-subtle overflow-hidden rounded-2xl border border-sh-border bg-sh-surface">
          {items.map((ep, idx) => {
            const isActive = mode === 'podcast' && currentPodcastEpisode?.id === ep.id
            const isFin = ep.progress?.isFinished ?? false
            const pct = ep.progress ? Math.round((ep.progress.progressRatio || 0) * 100) : 0
            return (
              <div
                key={ep.id}
                className={`flex flex-wrap items-center gap-3 px-4 py-3 transition sm:flex-nowrap ${
                  isActive ? 'bg-sh-accent-soft' : 'hover:bg-sh-surface-hover'
                }`}
              >
                <span className="w-5 shrink-0 text-center text-xs font-semibold text-sh-tertiary tabular-nums">
                  {idx + 1}
                </span>

                <button
                  type="button"
                  onClick={() => {
                    if (isActive) void togglePlay()
                    else void playFromQueue(ep.id)
                  }}
                  aria-label={isActive && playing ? '暂停' : '播放'}
                  className={`flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-full transition ${
                    isActive
                      ? 'bg-sh-accent text-sh-on-accent'
                      : 'bg-sh-tint text-sh-heading hover:bg-sh-accent hover:text-sh-on-accent'
                  }`}
                >
                  {isActive && playing ? (
                    <Pause className="h-4 w-4 fill-current" />
                  ) : (
                    <Play className="ml-0.5 h-4 w-4 fill-current" />
                  )}
                </button>

                <button
                  type="button"
                  onClick={() => onOpenPodcast(ep.podcastId)}
                  className="shrink-0 cursor-pointer"
                >
                  <PodcastCover
                    podcastId={ep.podcastId}
                    title={ep.podcastTitle || ep.title}
                    coverArtId={ep.podcastCoverArtId}
                    size={96}
                    className="h-12 w-12 rounded-lg border border-sh-border object-cover"
                  />
                </button>

                <div className="min-w-0 flex-1">
                  <button
                    type="button"
                    onClick={() => onOpenEpisode(ep.id)}
                    className="block max-w-full cursor-pointer truncate text-left text-sm font-semibold text-sh-heading hover:text-sh-accent-text"
                  >
                    {ep.title}
                  </button>
                  <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-sh-secondary">
                    <button
                      type="button"
                      onClick={() => onOpenPodcast(ep.podcastId)}
                      className="cursor-pointer hover:text-sh-accent-text"
                    >
                      {ep.podcastTitle || '播客节目'}
                    </button>
                    {ep.duration > 0 && <span className="tabular-nums">· {formatDuration(ep.duration)}</span>}
                    {isFin ? (
                      <span className="inline-flex items-center gap-0.5 text-sh-success-text">
                        <CheckCircle2 className="h-3 w-3" /> 已听完
                      </span>
                    ) : (
                      pct > 0 && <span className="text-sh-accent-text">· 已听 {pct}%</span>
                    )}
                    {(ep.aiSummaryStatus === 'completed' || ep.aiTranscriptStatus === 'completed') && (
                      <span className="inline-flex items-center gap-0.5 rounded bg-sh-accent-soft px-1.5 py-0.5 text-[10px] text-sh-accent-text">
                        <Sparkles className="h-2.5 w-2.5" /> AI
                      </span>
                    )}
                  </div>
                </div>

                <div className="ml-auto flex shrink-0 items-center gap-1">
                  <button
                    type="button"
                    disabled={idx === 0}
                    onClick={() => void moveItem(ep.id, 'up')}
                    title="上移"
                    aria-label="上移"
                    className="cursor-pointer rounded-lg p-1.5 text-sh-secondary hover:bg-sh-tint hover:text-sh-heading disabled:opacity-30"
                  >
                    <ArrowUp className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    disabled={idx === items.length - 1}
                    onClick={() => void moveItem(ep.id, 'down')}
                    title="下移"
                    aria-label="下移"
                    className="cursor-pointer rounded-lg p-1.5 text-sh-secondary hover:bg-sh-tint hover:text-sh-heading disabled:opacity-30"
                  >
                    <ArrowDown className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={() => void remove(ep.id)}
                    title="移出待播队列"
                    aria-label="移出待播队列"
                    className="cursor-pointer rounded-lg p-1.5 text-sh-secondary hover:bg-sh-danger-soft hover:text-sh-danger-text"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
