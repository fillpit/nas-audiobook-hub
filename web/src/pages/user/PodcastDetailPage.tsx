import { Fragment, useEffect, useState } from 'react'
import {
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  Download,
  FileText,
  HardDrive,
  Loader2,
  Pause,
  Play,
  RefreshCw,
  Search,
  Settings,
  Sparkles,
  Trash2,
} from 'lucide-react'
import {
  api,
  formatBytes,
  formatDuration,
  type Podcast,
  type PodcastDownloadStatus,
  type PodcastEpisode,
} from '../../api/client'
import { PodcastCover } from '../../components/PodcastCover'
import { PodcastSettingsModal } from '../../components/PodcastSettingsModal'
import { QueueToggleButton } from '../../components/QueueToggleButton'
import { useConditionalPoller } from '../../hooks/useConditionalPoller'
import { useSyncInvalidation } from '../../hooks/useSyncInvalidation'
import { useAuthStore } from '../../stores/useAuthStore'
import { usePlayerStore } from '../../stores/usePlayerStore'
import { canManagePodcasts } from '../../utils/permissions'

function renderSafeShowNotes(text: string) {
  const urlRe = /(https?:\/\/[^\s<>"']+)/g
  const parts = text.split(urlRe)
  return parts.map((part, idx) => {
    if (part.startsWith('http://') || part.startsWith('https://')) {
      return (
        <a
          key={idx}
          href={part}
          target="_blank"
          rel="noopener noreferrer"
          className="text-sh-accent-text underline decoration-amber-500/40 hover:text-sh-accent-text break-all"
        >
          {part}
        </a>
      )
    }
    return <Fragment key={idx}>{part}</Fragment>
  })
}

export function PodcastDetailPage({
  podcastId,
  onBack,
  onOpenEpisode,
}: {
  podcastId: string
  onBack: () => void
  onOpenEpisode: (episodeId: string) => void
}) {
  const user = useAuthStore((s) => s.user)
  const allowManage = canManagePodcasts(user)
  const [podcast, setPodcast] = useState<Podcast | null>(null)
  const [episodes, setEpisodes] = useState<PodcastEpisode[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(0)
  const pageSize = 30
  const [statusFilter, setStatusFilter] = useState('all')
  const [order, setOrder] = useState<'desc' | 'asc'>('desc')
  const [query, setQuery] = useState('')
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [queuingAll, setQueuingAll] = useState(false)
  const [showSettings, setShowSettings] = useState(false)
  const [expandedNotes, setExpandedNotes] = useState<Record<string, boolean>>({})
  const [dlStatus, setDlStatus] = useState<PodcastDownloadStatus | null>(null)
  const [busyEpisodeId, setBusyEpisodeId] = useState<string | null>(null)
  const [msg, setMsg] = useState('')
  const [err, setErr] = useState('')

  const mode = usePlayerStore((s) => s.mode)
  const currentPodcastEpisode = usePlayerStore((s) => s.currentPodcastEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const playPodcastEpisode = usePlayerStore((s) => s.playPodcastEpisode)
  const togglePlay = usePlayerStore((s) => s.togglePlay)
  const setPodcastEpisodeFinished = usePlayerStore((s) => s.setPodcastEpisodeFinished)
  const updatePodcastPrefsLocally = usePlayerStore((s) => s.updatePodcastPrefsLocally)

  const loadPodcast = async () => {
    const res = await api.getPodcast(podcastId)
    setPodcast(res.podcast)
  }

  const loadEpisodes = async (targetPage = page) => {
    const res = await api.listPodcastEpisodes(podcastId, {
      q: query.trim(),
      status: statusFilter,
      order,
      offset: targetPage * pageSize,
      limit: pageSize,
    })
    setEpisodes(res.items || [])
    setTotal(res.total || 0)
  }

  const loadAll = async (targetPage = 0) => {
    setLoading(true)
    setErr('')
    try {
      await Promise.all([loadPodcast(), loadEpisodes(targetPage)])
      const st = await api.podcastDownloadStatus()
      setDlStatus(st)
    } catch (e) {
      setErr(e instanceof Error ? e.message : '加载播客详情失败')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    setPage(0)
    void loadAll(0)
  }, [podcastId])

  useEffect(() => {
    if (!podcast) return
    void loadEpisodes(page)
  }, [page, statusFilter, order])

  useSyncInvalidation({ scope: 'podcast', podcastId, enabled: Boolean(podcast) }, () => {
    void loadEpisodes(page)
  })

  const hasPendingDownloads =
    episodes.some((ep) => ep.downloadStatus === 'queued' || ep.downloadStatus === 'downloading') ||
    Boolean(dlStatus && (dlStatus.activeDownloads.length > 0 || dlStatus.queuedCount > 0))

  useConditionalPoller(hasPendingDownloads, 2000, async () => {
    const st = await api.podcastDownloadStatus()
    setDlStatus(st)
    await Promise.all([loadPodcast(), loadEpisodes(page)])
  })

  const handleRefresh = async () => {
    setRefreshing(true)
    setMsg('')
    setErr('')
    try {
      const res = await api.refreshPodcast(podcastId)
      if (res.result.notModified) {
        setMsg('远端 RSS 无更新（304 Not Modified）')
      } else {
        setMsg(`刷新完成：新增 ${res.result.newEpisodes} 期，入队下载 ${res.result.queuedCount} 期`)
      }
      if (res.podcast) setPodcast(res.podcast)
      await loadEpisodes(0)
      setPage(0)
      setDlStatus(await api.podcastDownloadStatus())
    } catch (e) {
      setErr(e instanceof Error ? e.message : '刷新失败')
    } finally {
      setRefreshing(false)
    }
  }

  const handleDownloadAll = async () => {
    setQueuingAll(true)
    setMsg('')
    try {
      const res = await api.downloadAllPodcastEpisodes(podcastId)
      setMsg(`已将 ${res.queued} 期未归档单集加入本地下载队列`)
      await loadEpisodes(page)
      setDlStatus(await api.podcastDownloadStatus())
    } catch (e) {
      setErr(e instanceof Error ? e.message : '入队下载失败')
    } finally {
      setQueuingAll(false)
    }
  }

  const handleDownloadOne = async (epId: string) => {
    try {
      await api.downloadPodcastEpisode(epId)
      await loadEpisodes(page)
      setDlStatus(await api.podcastDownloadStatus())
    } catch (e) {
      setErr(e instanceof Error ? e.message : '加入下载队列失败')
    }
  }

  const handleDeleteLocalFile = async (epId: string) => {
    try {
      await api.deletePodcastEpisodeFile(epId)
      await Promise.all([loadPodcast(), loadEpisodes(page)])
    } catch (e) {
      setErr(e instanceof Error ? e.message : '删除本地音频失败')
    }
  }

  const handleToggleFinished = async (ep: PodcastEpisode) => {
    if (busyEpisodeId === ep.id) return
    const nextFin = !(ep.progress?.isFinished ?? false)
    setBusyEpisodeId(ep.id)
    try {
      await setPodcastEpisodeFinished(ep, nextFin)
    } catch (e) {
      setErr(e instanceof Error ? e.message : '更新收听状态失败')
    } finally {
      setBusyEpisodeId((cur) => (cur === ep.id ? null : cur))
    }
  }

  if (loading && !podcast) {
    return <div className="py-16 text-center text-xs text-sh-tertiary">正在加载播客详情...</div>
  }

  if (!podcast) {
    return (
      <div className="space-y-4">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-sh-secondary hover:text-sh-heading"
        >
          <ArrowLeft className="h-4 w-4" />
          <span>返回播客列表</span>
        </button>
        <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft p-4 text-xs text-sh-danger-text">
          {err || '播客不存在'}
        </div>
      </div>
    )
  }

  const activeMap = new Map((dlStatus?.activeDownloads || []).map((ad) => [ad.episodeId, ad]))
  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  return (
    <div className="space-y-6">
      <button
        type="button"
        onClick={onBack}
        className="inline-flex cursor-pointer items-center gap-1.5 text-xs font-medium text-sh-secondary hover:text-sh-heading"
      >
        <ArrowLeft className="h-4 w-4" />
        <span>返回播客订阅</span>
      </button>

      {/* Show Header */}
      <div className="flex flex-col gap-5 rounded-2xl border border-sh-border bg-sh-surface p-5 sm:flex-row">
        <PodcastCover
          podcastId={podcast.id}
          title={podcast.title}
          coverArtId={podcast.coverArtId}
          size={512}
          className="h-40 w-40 shrink-0 rounded-2xl border border-sh-border object-cover shadow-xl"
        />

        <div className="min-w-0 flex-1 flex flex-col justify-between gap-4">
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-xl font-bold text-sh-heading sm:text-2xl">{podcast.title}</h1>
              {podcast.autoDownload && (
                <span className="rounded-md bg-sh-success-soft px-2 py-0.5 text-[11px] font-medium text-sh-success-text">
                  自动归档
                </span>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-3 text-xs text-sh-secondary">
              {podcast.author && <span>主播：{podcast.author}</span>}
              {podcast.category && <span>分类：{podcast.category}</span>}
              <span>共 {podcast.episodeCount} 期</span>
              <span>已归档 {podcast.downloadedCount} 期</span>
              {podcast.totalSize > 0 && <span>占用 {formatBytes(podcast.totalSize)}</span>}
            </div>
            {podcast.description && (
              <p className="line-clamp-3 text-xs leading-relaxed text-sh-fg">{podcast.description}</p>
            )}
            {podcast.lastError && (
              <div className="flex items-start gap-2 rounded-lg border border-sh-danger-border bg-sh-danger-soft px-3 py-2 text-[11px] text-sh-danger-text">
                <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-sh-danger-text" />
                <span className="break-all">订阅刷新失败：{podcast.lastError}</span>
              </div>
            )}
            {(podcast.failedCount ?? 0) > 0 && (
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-sh-danger-border bg-sh-danger-soft px-3 py-2 text-[11px] text-sh-danger-text">
                <span className="flex items-center gap-2">
                  <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-sh-danger-text" />
                  <span>有 {podcast.failedCount} 期单集归档失败</span>
                </span>
                {statusFilter !== 'failed' && (
                  <button
                    type="button"
                    onClick={() => {
                      setStatusFilter('failed')
                      setPage(0)
                    }}
                    className="cursor-pointer rounded-md bg-sh-danger-soft px-2 py-0.5 font-medium text-sh-danger-text hover:bg-red-500/30"
                  >
                    查看失败单集
                  </button>
                )}
              </div>
            )}
          </div>

          {allowManage && (
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <button
                type="button"
                disabled={refreshing}
                onClick={() => void handleRefresh()}
                className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-3.5 py-2 font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`} />
                <span>{refreshing ? '刷新中...' : '立即刷新'}</span>
              </button>

              <button
                type="button"
                disabled={queuingAll}
                onClick={() => void handleDownloadAll()}
                className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 font-medium text-sh-heading hover:bg-sh-tint-hover disabled:opacity-50"
              >
                {queuingAll ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Download className="h-3.5 w-3.5" />}
                <span>一键归档全部未下载</span>
              </button>

              <button
                type="button"
                onClick={() => setShowSettings(true)}
                className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 text-sh-fg hover:bg-sh-tint-hover"
              >
                <Settings className="h-3.5 w-3.5" />
                <span>节目设置</span>
              </button>
            </div>
          )}
        </div>
      </div>

      {msg && (
        <div className="rounded-xl border border-sh-success-border bg-sh-success-soft px-4 py-2.5 text-xs text-sh-success-text">
          {msg}
        </div>
      )}
      {err && (
        <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-4 py-2.5 text-xs text-sh-danger-text">
          {err}
        </div>
      )}

      {/* Episode Filter Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap gap-1.5 text-xs">
          {[
            { id: 'all', label: '全部' },
            { id: 'downloaded', label: '已归档' },
            { id: 'unplayed', label: '未听' },
            { id: 'in_progress', label: '收听中' },
            { id: 'finished', label: '已听完' },
            ...((podcast.failedCount ?? 0) > 0 || statusFilter === 'failed'
              ? [{ id: 'failed', label: `归档失败 (${podcast.failedCount ?? 0})` }]
              : []),
          ].map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => {
                setStatusFilter(tab.id)
                setPage(0)
              }}
              className={`cursor-pointer rounded-xl px-3 py-1.5 font-medium transition ${
                statusFilter === tab.id
                  ? tab.id === 'failed'
                    ? 'bg-sh-danger-soft text-sh-danger-text'
                    : 'bg-sh-accent-soft text-sh-accent-text'
                  : 'bg-sh-tint text-sh-secondary hover:text-sh-fg'
              }`}
            >
              {tab.label}
            </button>
          ))}
        </div>

        <form
          onSubmit={(e) => {
            e.preventDefault()
            setPage(0)
            void loadEpisodes(0)
          }}
          className="flex items-center gap-2 text-xs"
        >
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-sh-tertiary" />
            <input
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索单集标题/简介..."
              className="w-48 rounded-xl border border-sh-border bg-sh-surface py-1.5 pl-8 pr-3 text-sh-heading placeholder:text-sh-tertiary focus:border-sh-accent focus:outline-none"
            />
          </div>
          <select
            value={order}
            onChange={(e) => {
              setOrder(e.target.value as 'desc' | 'asc')
              setPage(0)
            }}
            className="rounded-xl border border-sh-border bg-sh-surface px-2.5 py-1.5 text-sh-fg"
          >
            <option value="desc">最新优先</option>
            <option value="asc">最早优先</option>
          </select>
        </form>
      </div>

      {/* Episode List */}
      <div className="space-y-3">
        {episodes.length === 0 ? (
          <div className="rounded-2xl border border-dashed border-sh-border bg-sh-surface-soft py-12 text-center text-xs text-sh-tertiary">
            没有符合条件的单集
          </div>
        ) : (
          episodes.map((ep) => {
            const isCurrent = mode === 'podcast' && currentPodcastEpisode?.id === ep.id
            const isPlaying = isCurrent && playing
            const activeDl = activeMap.get(ep.id)
            const dlPct =
              activeDl && activeDl.bytesTotal > 0
                ? Math.min(100, Math.round((activeDl.bytesDownloaded / activeDl.bytesTotal) * 100))
                : 0
            const pct = ep.progress ? Math.round((ep.progress.progressRatio || 0) * 100) : 0
            const notesOpen = !!expandedNotes[ep.id]

            return (
              <div
                key={ep.id}
                className={`rounded-2xl border p-4 transition ${
                  isCurrent
                    ? 'border-sh-accent-border bg-sh-accent-soft'
                    : 'border-sh-border bg-sh-surface hover:border-sh-border-strong'
                }`}
              >
                <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                  <div className="min-w-0 flex-1 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-semibold text-sh-heading">{ep.title}</span>
                      {ep.downloadStatus === 'downloaded' && (
                        <span className="inline-flex items-center gap-1 rounded bg-sh-success-soft px-1.5 py-0.5 text-[10px] font-medium text-sh-success-text">
                          <HardDrive className="h-2.5 w-2.5" />
                          NAS已归档 {ep.size > 0 ? formatBytes(ep.size) : ''}
                        </span>
                      )}
                      {ep.downloadStatus === 'queued' && (
                        <span className="rounded bg-sh-accent-soft px-1.5 py-0.5 text-[10px] text-sh-accent-text">
                          排队下载中
                        </span>
                      )}
                      {ep.downloadStatus === 'downloading' && (
                        <span className="inline-flex items-center gap-1 rounded bg-sh-info-soft px-1.5 py-0.5 text-[10px] text-sh-info-text">
                          <Loader2 className="h-2.5 w-2.5 animate-spin" />
                          归档中 {activeDl && activeDl.bytesTotal > 0 ? `${dlPct}%` : ''}
                        </span>
                      )}
                      {ep.downloadStatus === 'failed' && (
                        <span
                          title={ep.downloadError}
                          className="inline-flex items-center gap-1 rounded bg-sh-danger-soft px-1.5 py-0.5 text-[10px] text-sh-danger-text"
                        >
                          <AlertTriangle className="h-2.5 w-2.5" />
                          下载失败
                        </span>
                      )}
                      {ep.progress?.isFinished && (
                        <span className="inline-flex items-center gap-1 rounded bg-sh-tint px-1.5 py-0.5 text-[10px] text-sh-fg">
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

                    <div className="flex flex-wrap items-center gap-3 text-[11px] text-sh-secondary">
                      {ep.publishedAt > 0 && (
                        <span>{new Date(ep.publishedAt * 1000).toLocaleDateString('zh-CN')}</span>
                      )}
                      {ep.duration > 0 && <span>时长 {formatDuration(ep.duration)}</span>}
                      {!ep.progress?.isFinished && pct > 0 && (
                        <span className="text-sh-accent-text">
                          已播 {formatDuration(ep.progress?.positionSec || 0)} ({pct}%)
                        </span>
                      )}
                    </div>

                    {ep.downloadStatus === 'failed' && (
                      <div className="rounded-lg border border-sh-danger-border bg-sh-danger-soft px-2.5 py-1.5 text-[11px] text-sh-danger-text break-all">
                        失败原因：{ep.downloadError || '音频下载失败，请稍后重试'}
                      </div>
                    )}

                    {ep.summary && !notesOpen && (
                      <p className="line-clamp-2 text-xs text-sh-secondary">{ep.summary}</p>
                    )}
                  </div>

                  {/* Actions */}
                  <div className="flex shrink-0 flex-wrap items-center gap-2 text-xs">
                    <button
                      type="button"
                      onClick={() => {
                        if (isCurrent) {
                          togglePlay()
                        } else {
                          void playPodcastEpisode(podcast, ep, undefined, episodes, {
                            kind: 'context',
                            label: podcast.title,
                          })
                        }
                      }}
                      className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-3 py-1.5 font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
                    >
                      {isPlaying ? (
                        <Pause className="h-3.5 w-3.5 fill-current" />
                      ) : (
                        <Play className="h-3.5 w-3.5 fill-current" />
                      )}
                      <span>
                        {isPlaying
                          ? '暂停'
                          : ep.progress && !ep.progress.isFinished && ep.progress.positionSec > 0
                            ? '续播'
                            : '播放'}
                      </span>
                    </button>

                    {allowManage && (ep.downloadStatus === 'none' || ep.downloadStatus === 'failed') && (
                      <button
                        type="button"
                        onClick={() => void handleDownloadOne(ep.id)}
                        title={ep.downloadStatus === 'failed' ? '重新下载归档到 NAS' : '下载归档到 NAS'}
                        className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-fg hover:bg-sh-tint-hover"
                      >
                        <Download className="h-3.5 w-3.5" />
                        <span>{ep.downloadStatus === 'failed' ? '重试' : '归档'}</span>
                      </button>
                    )}

                    {allowManage && ep.downloadStatus === 'downloaded' && (
                      <button
                        type="button"
                        onClick={() => void handleDeleteLocalFile(ep.id)}
                        title="仅删除本地音频文件（保留订阅单集记录）"
                        className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-secondary hover:border-sh-danger-border hover:text-sh-danger-text"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    )}

                    <QueueToggleButton episodeId={ep.id} />

                    <button
                      type="button"
                      disabled={busyEpisodeId === ep.id}
                      onClick={() => void handleToggleFinished(ep)}
                      title={ep.progress?.isFinished ? '标记为未听' : '标记为已听完'}
                      className={`flex cursor-pointer items-center gap-1 rounded-xl border px-2.5 py-1.5 disabled:opacity-50 ${
                        ep.progress?.isFinished
                          ? 'border-sh-success-border bg-sh-success-soft text-sh-success-text'
                          : 'border-sh-border bg-sh-tint text-sh-fg hover:bg-sh-tint-hover'
                      }`}
                    >
                      <CheckCircle2 className="h-3.5 w-3.5" />
                      <span>{ep.progress?.isFinished ? '标记为未听' : '标记为已听完'}</span>
                    </button>

                    <button
                      type="button"
                      onClick={() => onOpenEpisode(ep.id)}
                      className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-accent-border bg-sh-accent-soft px-2.5 py-1.5 text-sh-accent-text hover:bg-sh-accent-soft"
                    >
                      <Sparkles className="h-3.5 w-3.5" />
                      <span>AI 精读</span>
                    </button>

                    {ep.summary && (
                      <button
                        type="button"
                        onClick={() =>
                          setExpandedNotes((prev) => ({ ...prev, [ep.id]: !prev[ep.id] }))
                        }
                        className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-fg hover:bg-sh-tint-hover"
                      >
                        <FileText className="h-3.5 w-3.5" />
                        <span>{notesOpen ? '收起简介' : 'Show Notes'}</span>
                      </button>
                    )}
                  </div>
                </div>

                {notesOpen && ep.summary && (
                  <div className="mt-3 border-t border-sh-border pt-3 text-xs leading-relaxed text-sh-fg whitespace-pre-line">
                    {renderSafeShowNotes(ep.summary)}
                  </div>
                )}
              </div>
            )
          })
        )}
      </div>

      {/* Pagination */}
      {total > pageSize && (
        <div className="flex items-center justify-between text-xs text-sh-secondary">
          <span>
            共 {total} 期 · 第 {page + 1} / {totalPages} 页
          </span>
          <div className="flex gap-2">
            <button
              type="button"
              disabled={page <= 0}
              onClick={() => setPage((p) => Math.max(0, p - 1))}
              className="cursor-pointer rounded-xl border border-sh-border bg-sh-tint px-3 py-1.5 text-sh-fg hover:bg-sh-tint-hover disabled:opacity-40"
            >
              上一页
            </button>
            <button
              type="button"
              disabled={page + 1 >= totalPages}
              onClick={() => setPage((p) => p + 1)}
              className="cursor-pointer rounded-xl border border-sh-border bg-sh-tint px-3 py-1.5 text-sh-fg hover:bg-sh-tint-hover disabled:opacity-40"
            >
              下一页
            </button>
          </div>
        </div>
      )}

      <PodcastSettingsModal
        open={showSettings}
        podcast={podcast}
        onClose={() => setShowSettings(false)}
        onUpdated={(updated) => {
          setPodcast(updated)
          updatePodcastPrefsLocally(updated.id, updated.skipIntroSec, updated.skipOutroSec)
        }}
        onUnsubscribed={onBack}
      />
    </div>
  )
}
