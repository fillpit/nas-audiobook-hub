import { useEffect, useState } from 'react'
import { CheckCircle2, Download, HardDrive, Loader2, Pause, Play, Radio, RefreshCw, Sparkles } from 'lucide-react'
import { api, formatBytes, formatDuration, type PodcastEpisode } from '../../api/client'
import { Pagination } from '../../components/Pagination'
import { PodcastCover } from '../../components/PodcastCover'
import { QueueToggleButton } from '../../components/QueueToggleButton'
import { useSyncInvalidation } from '../../hooks/useSyncInvalidation'
import type { PodcastInboxFilter } from '../../hooks/useRoute'
import { usePlayerStore } from '../../stores/usePlayerStore'

const PAGE_SIZE_OPTIONS = [20, 30, 60, 100]

export function PodcastInboxPage({
  initialFilter = 'all',
  initialPage = 1,
  initialPageSize = 30,
  onParamsChange,
  onPageChanged,
  onOpenPodcast,
  onOpenEpisode,
}: {
  initialFilter?: PodcastInboxFilter
  initialPage?: number
  initialPageSize?: number
  onParamsChange?: (params: { filter?: PodcastInboxFilter; pageNum?: number; pageSize?: number }) => void
  onPageChanged?: () => void
  onOpenPodcast: (podcastId: string) => void
  onOpenEpisode: (episodeId: string) => void
}) {
  const [filter, setFilter] = useState<PodcastInboxFilter>(initialFilter)
  const [page, setPage] = useState(Math.max(1, initialPage))
  const [pageSize, setPageSize] = useState(
    PAGE_SIZE_OPTIONS.includes(initialPageSize) ? initialPageSize : 30,
  )
  const [episodes, setEpisodes] = useState<PodcastEpisode[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [busyId, setBusyId] = useState<string | null>(null)

  const mode = usePlayerStore((s) => s.mode)
  const currentPodcastEpisode = usePlayerStore((s) => s.currentPodcastEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const playPodcastEpisode = usePlayerStore((s) => s.playPodcastEpisode)
  const playPodcastEpisodeWithAllUnplayed = usePlayerStore((s) => s.playPodcastEpisodeWithAllUnplayed)
  const togglePlay = usePlayerStore((s) => s.togglePlay)
  const setPodcastEpisodeFinished = usePlayerStore((s) => s.setPodcastEpisodeFinished)

  useEffect(() => {
    setFilter(initialFilter)
  }, [initialFilter])
  useEffect(() => {
    setPage(Math.max(1, initialPage))
  }, [initialPage])
  useEffect(() => {
    if (PAGE_SIZE_OPTIONS.includes(initialPageSize)) {
      setPageSize(initialPageSize)
    }
  }, [initialPageSize])

  const syncRoute = (next: { filter?: PodcastInboxFilter; pageNum?: number; pageSize?: number }) => {
    onParamsChange?.({
      filter: next.filter ?? filter,
      pageNum: next.pageNum ?? page,
      pageSize: next.pageSize ?? pageSize,
    })
  }

  const load = async (f = filter, p = page, ps = pageSize, silent = false) => {
    if (!silent) setLoading(true)
    try {
      const res = await api.latestPodcastEpisodes(f, (p - 1) * ps, ps)
      setEpisodes(res.items || [])
      setTotal(res.total || 0)
    } finally {
      if (!silent) setLoading(false)
    }
  }

  useEffect(() => {
    void load(filter, page, pageSize)
  }, [filter, page, pageSize])

  useSyncInvalidation({ scope: 'podcast' }, () => {
    void load(filter, page, pageSize, true)
  })

  const handleRefreshAll = async () => {
    setRefreshing(true)
    try {
      await api.refreshAllPodcasts()
      await load(filter, page, pageSize)
    } finally {
      setRefreshing(false)
    }
  }

  const handleDownload = async (epId: string) => {
    await api.downloadPodcastEpisode(epId)
    await load(filter, page, pageSize, true)
  }

  const handleToggleFinished = async (ep: PodcastEpisode) => {
    if (busyId === ep.id) return
    const nextFin = !(ep.progress?.isFinished ?? false)
    setBusyId(ep.id)
    try {
      await setPodcastEpisodeFinished(ep, nextFin)
    } finally {
      setBusyId((cur) => (cur === ep.id ? null : cur))
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-sh-heading">最新播客单集</h2>
          <p className="mt-1 text-xs text-sh-secondary">汇总所有已订阅播客的最新更新（共 {total} 期）</p>
        </div>

        <button
          type="button"
          disabled={refreshing}
          onClick={() => void handleRefreshAll()}
          className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 text-xs text-sh-fg hover:bg-sh-tint-hover disabled:opacity-50"
        >
          <RefreshCw className={`h-3.5 w-3.5 ${refreshing ? 'animate-spin text-sh-accent' : ''}`} />
          <span>刷新全部订阅</span>
        </button>
      </div>

      <div className="flex gap-2 text-xs">
        {[
          { id: 'all', label: '全部最新' },
          { id: 'unplayed', label: '未听完' },
          { id: 'downloaded', label: '仅看已归档' },
        ].map((tab) => (
          <button
            key={tab.id}
            type="button"
            onClick={() => {
              const nextFilter = tab.id as PodcastInboxFilter
              setFilter(nextFilter)
              setPage(1)
              syncRoute({ filter: nextFilter, pageNum: 1 })
            }}
            className={`cursor-pointer rounded-xl px-3.5 py-1.5 font-medium transition ${
              filter === tab.id
                ? 'border border-sh-accent-border bg-sh-accent-soft text-sh-accent-text'
                : 'border border-transparent bg-sh-tint text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading'
            }`}
          >
            {tab.label}
          </button>
        ))}
      </div>

      {loading ? (
        <div className="py-12 text-center text-xs text-sh-tertiary">正在加载最新单集...</div>
      ) : episodes.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-sh-border bg-sh-surface-soft py-16 text-center">
          <Radio className="mb-3 h-10 w-10 text-sh-tertiary" />
          <div className="text-sm font-medium text-sh-fg">暂无符合条件的单集</div>
        </div>
      ) : (
        <>
          <div className="space-y-3">
            {episodes.map((ep) => {
              const isCurrent = mode === 'podcast' && currentPodcastEpisode?.id === ep.id
              const isPlaying = isCurrent && playing
              const pct = ep.progress ? Math.round((ep.progress.progressRatio || 0) * 100) : 0
              return (
                <div
                  key={ep.id}
                  className={`flex flex-col gap-3 rounded-2xl border p-4 sm:flex-row sm:items-center ${
                    isCurrent
                      ? 'border-sh-accent-border bg-sh-accent-soft'
                      : 'border-sh-border bg-sh-surface hover:border-sh-border-strong'
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => onOpenPodcast(ep.podcastId)}
                    className="shrink-0 cursor-pointer"
                  >
                    <PodcastCover
                      podcastId={ep.podcastId}
                      title={ep.podcastTitle || ep.title}
                      coverArtId={ep.podcastCoverArtId}
                      size={128}
                      className="h-16 w-16 rounded-xl border border-sh-border object-cover"
                    />
                  </button>

                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <button
                        type="button"
                        onClick={() => onOpenPodcast(ep.podcastId)}
                        className="cursor-pointer text-xs font-medium text-sh-accent-text hover:underline"
                      >
                        {ep.podcastTitle || '播客节目'}
                      </button>
                      {ep.downloadStatus === 'downloaded' && (
                        <span className="inline-flex items-center gap-1 rounded bg-sh-success-soft px-1.5 py-0.5 text-[10px] text-sh-success-text">
                          <HardDrive className="h-2.5 w-2.5" />
                          NAS已归档 {ep.size > 0 ? formatBytes(ep.size) : ''}
                        </span>
                      )}
                      {ep.progress?.isFinished && (
                        <span className="inline-flex items-center gap-1 rounded bg-sh-tint px-1.5 py-0.5 text-[10px] text-sh-secondary">
                          <CheckCircle2 className="h-2.5 w-2.5 text-sh-success-text" />
                          已听完
                        </span>
                      )}
                      {ep.aiSummaryStatus === 'completed' ? (
                        <span className="inline-flex items-center gap-1 rounded bg-sh-accent-soft px-1.5 py-0.5 text-[10px] font-medium text-sh-accent-text">
                          <Sparkles className="h-2.5 w-2.5" />
                          AI 摘要
                        </span>
                      ) : ep.aiTranscriptStatus === 'completed' ? (
                        <span className="inline-flex items-center gap-1 rounded bg-sh-info-soft px-1.5 py-0.5 text-[10px] font-medium text-sh-info-text">
                          <Sparkles className="h-2.5 w-2.5" />
                          已转写
                        </span>
                      ) : (ep.aiTranscriptStatus === 'queued' ||
                          ep.aiTranscriptStatus === 'processing' ||
                          ep.aiSummaryStatus === 'queued' ||
                          ep.aiSummaryStatus === 'processing' ||
                          ep.aiTranslationStatus === 'queued' ||
                          ep.aiTranslationStatus === 'processing') && (
                        <span className="inline-flex items-center gap-1 rounded bg-sh-info-soft px-1.5 py-0.5 text-[10px] text-sh-info-text">
                          <Loader2 className="h-2.5 w-2.5 animate-spin" />
                          AI 处理中
                        </span>
                      )}
                      {ep.aiTranslationStatus === 'completed' && (
                        <span className="rounded bg-sh-accent-soft px-1.5 py-0.5 text-[10px] font-medium text-sh-accent-text">
                          双语
                        </span>
                      )}
                    </div>

                    <div className="text-sm font-semibold text-sh-heading">{ep.title}</div>
                    {ep.summary && <p className="line-clamp-1 text-xs text-sh-secondary">{ep.summary}</p>}
                    <div className="flex flex-wrap items-center gap-3 text-[11px] text-sh-tertiary">
                      {ep.publishedAt > 0 && (
                        <span>{new Date(ep.publishedAt * 1000).toLocaleDateString('zh-CN')}</span>
                      )}
                      {ep.duration > 0 && <span>{formatDuration(ep.duration)}</span>}
                      {!ep.progress?.isFinished && pct > 0 && (
                        <span className="text-sh-accent-text">已听 {pct}%</span>
                      )}
                    </div>
                  </div>

                  <div className="flex shrink-0 flex-wrap items-center gap-2 text-xs">
                    <button
                      type="button"
                      onClick={() => {
                        if (isCurrent) {
                          void togglePlay()
                        } else if (filter === 'unplayed') {
                          void playPodcastEpisodeWithAllUnplayed(ep, episodes, '最新未听单集')
                        } else {
                          const label = filter === 'downloaded' ? '最新已归档单集' : '全部最新单集'
                          void playPodcastEpisode(null, ep, undefined, episodes, { kind: 'context', label })
                        }
                      }}
                      className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-3 py-1.5 font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
                    >
                      {isPlaying ? (
                        <Pause className="h-3.5 w-3.5 fill-current" />
                      ) : (
                        <Play className="h-3.5 w-3.5 fill-current" />
                      )}
                      <span>{isPlaying ? '暂停' : pct > 0 && !ep.progress?.isFinished ? '续播' : '播放'}</span>
                    </button>

                    <button
                      type="button"
                      disabled={busyId === ep.id}
                      onClick={() => void handleToggleFinished(ep)}
                      title={ep.progress?.isFinished ? '标记为未听' : '标记为已听完'}
                      className={`flex cursor-pointer items-center gap-1 rounded-xl border px-2.5 py-1.5 disabled:opacity-50 ${
                        ep.progress?.isFinished
                          ? 'border-sh-success-border bg-sh-success-soft text-sh-success-text'
                          : 'border-sh-border bg-sh-tint text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading'
                      }`}
                    >
                      <CheckCircle2 className="h-3.5 w-3.5" />
                      <span>{ep.progress?.isFinished ? '标记为未听' : '标记为已听完'}</span>
                    </button>

                    <QueueToggleButton episodeId={ep.id} />

                    <button
                      type="button"
                      onClick={() => onOpenEpisode(ep.id)}
                      className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-accent-border bg-sh-accent-soft px-2.5 py-1.5 text-sh-accent-text hover:opacity-90"
                    >
                      <Sparkles className="h-3.5 w-3.5" />
                      <span>AI 精读</span>
                    </button>

                    {(ep.downloadStatus === 'none' || ep.downloadStatus === 'failed') && (
                      <button
                        type="button"
                        onClick={() => void handleDownload(ep.id)}
                        className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-fg hover:bg-sh-tint-hover"
                      >
                        <Download className="h-3.5 w-3.5" />
                        <span>归档</span>
                      </button>
                    )}
                  </div>
                </div>
              )
            })}
          </div>

          <Pagination
            page={page}
            pageSize={pageSize}
            total={total}
            unit="期"
            pageSizeOptions={PAGE_SIZE_OPTIONS}
            disabled={loading}
            onPageChange={(nextPage) => {
              setPage(nextPage)
              syncRoute({ pageNum: nextPage })
              onPageChanged?.()
            }}
            onPageSizeChange={(nextSize) => {
              setPageSize(nextSize)
              setPage(1)
              syncRoute({ pageNum: 1, pageSize: nextSize })
              onPageChanged?.()
            }}
          />
        </>
      )}
    </div>
  )
}
