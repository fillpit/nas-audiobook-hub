import { useEffect, useState } from 'react'
import { CheckCircle2, Download, HardDrive, Loader2, Pause, Play, Radio, RefreshCw, Sparkles } from 'lucide-react'
import { api, formatBytes, formatDuration, type PodcastEpisode } from '../../api/client'
import { PodcastCover } from '../../components/PodcastCover'
import { usePlayerStore } from '../../stores/usePlayerStore'

export function PodcastInboxPage({
  onOpenPodcast,
  onOpenEpisode,
}: {
  onOpenPodcast: (podcastId: string) => void
  onOpenEpisode: (episodeId: string) => void
}) {
  const [filter, setFilter] = useState<'all' | 'unplayed' | 'downloaded'>('all')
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
  const stop = usePlayerStore((s) => s.stop)
  const progressSyncVersion = usePlayerStore((s) => s.progressSyncVersion)

  const load = async (f = filter, silent = false) => {
    if (!silent) setLoading(true)
    try {
      const res = await api.latestPodcastEpisodes(f, 0, 60)
      setEpisodes(res.items || [])
      setTotal(res.total || 0)
    } finally {
      if (!silent) setLoading(false)
    }
  }

  useEffect(() => {
    void load(filter)
  }, [filter])

  useEffect(() => {
    if (progressSyncVersion === 0) return
    void load(filter, true)
  }, [progressSyncVersion])

  const handleRefreshAll = async () => {
    setRefreshing(true)
    try {
      await api.refreshAllPodcasts()
      await load(filter)
    } finally {
      setRefreshing(false)
    }
  }

  const handleDownload = async (epId: string) => {
    await api.downloadPodcastEpisode(epId)
    await load(filter, true)
  }

  const handleToggleFinished = async (ep: PodcastEpisode) => {
    if (busyId === ep.id) return
    const nextFin = !(ep.progress?.isFinished ?? false)
    setBusyId(ep.id)
    try {
      if (nextFin && mode === 'podcast' && currentPodcastEpisode?.id === ep.id) {
        stop()
      }
      await api.updatePodcastEpisodeProgress(ep.id, {
        positionSec: nextFin ? ep.duration || ep.progress?.positionSec || 0 : 0,
        durationSec: ep.duration || 0,
        isFinished: nextFin,
        force: true,
      })
      await load(filter, true)
    } finally {
      setBusyId((cur) => (cur === ep.id ? null : cur))
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-white">最新播客单集</h2>
          <p className="mt-1 text-xs text-slate-400">汇总所有已订阅播客的最新更新（共 {total} 期）</p>
        </div>

        <button
          type="button"
          disabled={refreshing}
          onClick={() => void handleRefreshAll()}
          className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-white/10 bg-white/5 px-3.5 py-2 text-xs text-slate-200 hover:bg-white/10 disabled:opacity-50"
        >
          <RefreshCw className={`h-3.5 w-3.5 ${refreshing ? 'animate-spin text-amber-400' : ''}`} />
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
            onClick={() => setFilter(tab.id as 'all' | 'unplayed' | 'downloaded')}
            className={`cursor-pointer rounded-xl px-3.5 py-1.5 font-medium transition ${
              filter === tab.id
                ? 'bg-amber-500/20 text-amber-300'
                : 'bg-white/5 text-slate-400 hover:text-slate-200'
            }`}
          >
            {tab.label}
          </button>
        ))}
      </div>

      {loading ? (
        <div className="py-12 text-center text-xs text-slate-500">正在加载最新单集...</div>
      ) : episodes.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-white/10 bg-[#141923]/60 py-16 text-center">
          <Radio className="mb-3 h-10 w-10 text-slate-600" />
          <div className="text-sm font-medium text-slate-300">暂无符合条件的单集</div>
        </div>
      ) : (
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
                    ? 'border-amber-500/40 bg-amber-500/8'
                    : 'border-white/8 bg-[#141923] hover:border-white/15'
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
                    className="h-16 w-16 rounded-xl border border-white/10 object-cover"
                  />
                </button>

                <div className="min-w-0 flex-1 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      onClick={() => onOpenPodcast(ep.podcastId)}
                      className="cursor-pointer text-xs font-medium text-amber-300 hover:underline"
                    >
                      {ep.podcastTitle || '播客节目'}
                    </button>
                    {ep.downloadStatus === 'downloaded' && (
                      <span className="inline-flex items-center gap-1 rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] text-emerald-300">
                        <HardDrive className="h-2.5 w-2.5" />
                        NAS已归档 {ep.size > 0 ? formatBytes(ep.size) : ''}
                      </span>
                    )}
                    {ep.progress?.isFinished && (
                      <span className="inline-flex items-center gap-1 rounded bg-white/8 px-1.5 py-0.5 text-[10px] text-slate-300">
                        <CheckCircle2 className="h-2.5 w-2.5 text-emerald-400" />
                        已听完
                      </span>
                    )}
                    {ep.aiSummaryStatus === 'completed' ? (
                      <span className="inline-flex items-center gap-1 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-300">
                        <Sparkles className="h-2.5 w-2.5" />
                        AI 摘要
                      </span>
                    ) : ep.aiTranscriptStatus === 'completed' ? (
                      <span className="inline-flex items-center gap-1 rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] font-medium text-sky-300">
                        <Sparkles className="h-2.5 w-2.5" />
                        已转写
                      </span>
                    ) : (ep.aiTranscriptStatus === 'queued' ||
                        ep.aiTranscriptStatus === 'processing' ||
                        ep.aiSummaryStatus === 'queued' ||
                        ep.aiSummaryStatus === 'processing' ||
                        ep.aiTranslationStatus === 'queued' ||
                        ep.aiTranslationStatus === 'processing') && (
                      <span className="inline-flex items-center gap-1 rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-300">
                        <Loader2 className="h-2.5 w-2.5 animate-spin" />
                        AI 处理中
                      </span>
                    )}
                    {ep.aiTranslationStatus === 'completed' && (
                      <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-300">
                        双语
                      </span>
                    )}
                  </div>

                  <div className="text-sm font-semibold text-white">{ep.title}</div>
                  {ep.summary && <p className="line-clamp-1 text-xs text-slate-400">{ep.summary}</p>}
                  <div className="flex flex-wrap items-center gap-3 text-[11px] text-slate-500">
                    {ep.publishedAt > 0 && (
                      <span>{new Date(ep.publishedAt * 1000).toLocaleDateString('zh-CN')}</span>
                    )}
                    {ep.duration > 0 && <span>{formatDuration(ep.duration)}</span>}
                    {!ep.progress?.isFinished && pct > 0 && (
                      <span className="text-amber-300">已听 {pct}%</span>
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
                        void playPodcastEpisode(null, ep, undefined, episodes, label)
                      }
                    }}
                    className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-amber-500 px-3 py-1.5 font-semibold text-slate-950 hover:bg-amber-400"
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
                        ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
                        : 'border-white/10 bg-white/5 text-slate-300 hover:bg-white/10'
                    }`}
                  >
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    <span>{ep.progress?.isFinished ? '标记为未听' : '标记为已听完'}</span>
                  </button>

                  <button
                    type="button"
                    onClick={() => onOpenEpisode(ep.id)}
                    className="flex cursor-pointer items-center gap-1 rounded-xl border border-amber-500/30 bg-amber-500/10 px-2.5 py-1.5 text-amber-300 hover:bg-amber-500/20"
                  >
                    <Sparkles className="h-3.5 w-3.5" />
                    <span>AI 精读</span>
                  </button>

                  {(ep.downloadStatus === 'none' || ep.downloadStatus === 'failed') && (
                    <button
                      type="button"
                      onClick={() => void handleDownload(ep.id)}
                      className="flex cursor-pointer items-center gap-1 rounded-xl border border-white/10 bg-white/5 px-2.5 py-1.5 text-slate-200 hover:bg-white/10"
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
      )}
    </div>
  )
}
