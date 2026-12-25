import { useEffect, useRef, useState } from 'react'
import { AlertTriangle, Download, Loader2, Plus, Radio, RefreshCw, Search, Upload } from 'lucide-react'
import {
  api,
  formatBytes,
  podcastExportOpmlUrl,
  type OPMLImportResult,
  type Podcast,
  type PodcastDownloadStatus,
} from '../../api/client'
import { AddPodcastModal } from '../../components/AddPodcastModal'
import { PodcastCover } from '../../components/PodcastCover'
import { useConditionalPoller } from '../../hooks/useConditionalPoller'
import { useAuthStore } from '../../stores/useAuthStore'
import { canManagePodcasts } from '../../utils/permissions'

export function PodcastsPage({
  onOpenPodcast,
}: {
  onOpenPodcast: (podcastId: string) => void
}) {
  const user = useAuthStore((s) => s.user)
  const allowManage = canManagePodcasts(user)
  const [podcasts, setPodcasts] = useState<Podcast[]>([])
  const [query, setQuery] = useState('')
  const [sort, setSort] = useState<'recent' | 'title' | 'added'>('recent')
  const [loading, setLoading] = useState(true)
  const [refreshingAll, setRefreshingAll] = useState(false)
  const [showAdd, setShowAdd] = useState(false)
  const [dlStatus, setDlStatus] = useState<PodcastDownloadStatus | null>(null)
  const [importing, setImporting] = useState(false)
  const [importRes, setImportRes] = useState<OPMLImportResult | null>(null)
  const [msg, setMsg] = useState('')
  const [err, setErr] = useState('')
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const prevDlSigRef = useRef<string | null>(null)

  const loadList = async (silent = false) => {
    if (!silent) {
      setLoading(true)
    }
    try {
      const res = await api.listPodcasts(query.trim(), sort)
      setPodcasts(res.items || [])
    } catch (e) {
      if (!silent) {
        setErr(e instanceof Error ? e.message : '加载播客列表失败')
      }
    } finally {
      if (!silent) {
        setLoading(false)
      }
    }
  }

  const fetchDownloadStatus = async () => {
    try {
      const st = await api.podcastDownloadStatus()
      setDlStatus(st)
      return st
    } catch {
      return null
    }
  }

  useEffect(() => {
    void loadList()
    void fetchDownloadStatus()
  }, [sort])

  const hasPodcastPending = podcasts.some((p) => (p.downloadingCount ?? 0) > 0 || (p.queuedCount ?? 0) > 0)

  const hasActiveDownloads =
    Boolean(
      dlStatus && (dlStatus.refreshing || dlStatus.queuedCount > 0 || dlStatus.activeDownloads.length > 0),
    ) || hasPodcastPending

  useEffect(() => {
    const sig = dlStatus
      ? `${dlStatus.refreshing ? 1 : 0}:${dlStatus.queuedCount}:${dlStatus.activeDownloads
          .map((d) => d.episodeId)
          .sort()
          .join(',')}`
      : null
    if (sig !== null && prevDlSigRef.current !== null && prevDlSigRef.current !== sig) {
      void loadList(true)
    }
    if (sig !== null) {
      prevDlSigRef.current = sig
    }
  }, [dlStatus])

  useConditionalPoller(hasActiveDownloads, 2000, async () => {
    const st = await fetchDownloadStatus()
    if (st && !st.refreshing && st.queuedCount === 0 && st.activeDownloads.length === 0) {
      await loadList(true)
    }
  })

  const onRefreshAll = async () => {
    setRefreshingAll(true)
    setMsg('')
    setErr('')
    try {
      const res = await api.refreshAllPodcasts()
      setMsg(`已刷新 ${res.result.refreshed} 档播客，新增 ${res.result.newEpisodes} 期单集`)
      await Promise.all([loadList(), fetchDownloadStatus()])
    } catch (e) {
      setErr(e instanceof Error ? e.message : '刷新失败')
    } finally {
      setRefreshingAll(false)
    }
  }

  const handleImportFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    setImporting(true)
    setErr('')
    setImportRes(null)
    try {
      const res = await api.importOPML(file, true, 5)
      setImportRes(res)
      await Promise.all([loadList(), fetchDownloadStatus()])
    } catch (error) {
      setErr(error instanceof Error ? error.message : '导入 OPML 失败')
    } finally {
      setImporting(false)
    }
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-sh-heading">播客订阅</h2>
          <p className="mt-1 text-xs text-sh-secondary">
            订阅 RSS / 小宇宙 / Apple Podcasts / Spotify / YouTube 等多平台播客并归档到本地 NAS，远端下架也能永久收听
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2 text-xs">
          {allowManage && (
            <>
              <input
                ref={fileInputRef}
                type="file"
                accept=".opml,.xml"
                onChange={(e) => void handleImportFile(e)}
                className="hidden"
              />
              <button
                type="button"
                disabled={importing}
                onClick={() => fileInputRef.current?.click()}
                className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3 py-2 text-sh-fg hover:bg-sh-tint-hover disabled:opacity-50"
              >
                {importing ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Upload className="h-3.5 w-3.5" />}
                <span>导入 OPML</span>
              </button>
            </>
          )}

          <a
            href={podcastExportOpmlUrl()}
            download="storyhub-podcasts.opml"
            className="flex items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3 py-2 text-sh-fg hover:bg-sh-tint-hover"
          >
            <Download className="h-3.5 w-3.5" />
            <span>导出 OPML</span>
          </a>

          {allowManage && (
            <>
              <button
                type="button"
                disabled={refreshingAll}
                onClick={() => void onRefreshAll()}
                className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3 py-2 text-sh-fg hover:bg-sh-tint-hover disabled:opacity-50"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${refreshingAll ? 'animate-spin text-sh-accent' : ''}`} />
                <span>全部刷新</span>
              </button>

              <button
                type="button"
                onClick={() => setShowAdd(true)}
                className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-3.5 py-2 font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
              >
                <Plus className="h-3.5 w-3.5" />
                <span>添加播客</span>
              </button>
            </>
          )}
        </div>
      </div>

      {/* Feedback banners */}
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
      {importRes && (
        <div className="rounded-xl border border-sh-accent-border bg-sh-accent-soft px-4 py-3 text-xs text-sh-accent-text">
          OPML 导入完成：共 {importRes.total} 项，新增 {importRes.added}，跳过已存在 {importRes.skipped}，失败 {importRes.failed}
        </div>
      )}

      {/* Search & Sort */}
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void loadList()
        }}
        className="flex flex-wrap items-center gap-3"
      >
        <div className="relative min-w-[220px] flex-1">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-sh-tertiary" />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="搜索已订阅播客名称、主播、分类..."
            className="w-full rounded-xl border border-sh-border bg-sh-surface py-2 pl-9 pr-3 text-xs text-sh-heading placeholder:text-sh-tertiary focus:border-sh-accent focus:outline-none"
          />
        </div>
        <select
          value={sort}
          onChange={(e) => setSort(e.target.value as 'recent' | 'title' | 'added')}
          className="rounded-xl border border-sh-border bg-sh-surface px-3 py-2 text-xs text-sh-fg"
        >
          <option value="recent">按最新更新</option>
          <option value="added">按订阅时间</option>
          <option value="title">按节目标题</option>
        </select>
        <button
          type="submit"
          className="cursor-pointer rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 text-xs text-sh-heading hover:bg-sh-tint-hover"
        >
          筛选
        </button>
      </form>

      {/* Grid */}
      {loading ? (
        <div className="py-12 text-center text-xs text-sh-tertiary">正在加载播客订阅...</div>
      ) : podcasts.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-sh-border bg-sh-surface-soft py-16 text-center">
          <Radio className="mb-3 h-10 w-10 text-sh-tertiary" />
          <div className="text-sm font-medium text-sh-fg">尚未订阅任何播客</div>
          <p className="mt-1 text-xs text-sh-tertiary">
            点击右上角「添加播客」搜索节目、粘贴小宇宙/Apple/Spotify/Overcast/YouTube 等多平台链接，或导入 OPML
          </p>
          <button
            type="button"
            onClick={() => setShowAdd(true)}
            className="mt-4 flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 text-xs font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>立即添加播客</span>
          </button>
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
          {podcasts.map((pod) => {
            const activeCount = dlStatus
              ? dlStatus.activeDownloads.filter((ad) => ad.podcastId === pod.id).length
              : (pod.downloadingCount ?? 0)
            const queuedCount = dlStatus?.queuedByPodcast
              ? (dlStatus.queuedByPodcast[pod.id] ?? 0)
              : (pod.queuedCount ?? 0)
            const isDownloading = activeCount > 0 || queuedCount > 0
            const failedCount = pod.failedCount ?? 0
            const hasRefreshErr = Boolean(pod.lastError?.trim())
            const hasError = hasRefreshErr || failedCount > 0

            const dlTooltip =
              activeCount > 0 && queuedCount > 0
                ? `正在归档 ${activeCount} 期，排队 ${queuedCount} 期`
                : activeCount > 0
                  ? `正在归档 ${activeCount} 期`
                  : `排队等待归档 ${queuedCount} 期`

            const errParts: string[] = []
            if (hasRefreshErr) errParts.push(`订阅刷新失败：${pod.lastError.trim()}`)
            if (failedCount > 0) errParts.push(`${failedCount} 期单集下载失败（点击进入详情查看）`)
            const errTooltip = errParts.join('；')

            return (
              <button
                key={pod.id}
                type="button"
                onClick={() => onOpenPodcast(pod.id)}
                className="group flex cursor-pointer flex-col overflow-hidden rounded-2xl border border-sh-border bg-sh-surface text-left transition hover:border-sh-accent-border hover:bg-sh-surface-hover"
              >
                <div className="relative aspect-square w-full overflow-hidden bg-sh-elevated">
                  <PodcastCover
                    podcastId={pod.id}
                    title={pod.title}
                    coverArtId={pod.coverArtId}
                    size={320}
                    className="h-full w-full object-cover transition duration-300 group-hover:scale-105"
                  />
                  {(isDownloading || hasError) && (
                    <div className="absolute left-2 top-2 flex items-center gap-1.5">
                      {isDownloading && (
                        <span
                          title={dlTooltip}
                          aria-label={dlTooltip}
                          className={`flex h-7 w-7 items-center justify-center rounded-full bg-black/85 shadow-md ring-1 ${
                            activeCount > 0
                              ? 'text-sh-accent ring-amber-400/35'
                              : 'text-sh-accent-text ring-white/15'
                          }`}
                        >
                          <svg
                            viewBox="0 0 24 24"
                            fill="none"
                            stroke="currentColor"
                            strokeWidth="2.2"
                            strokeLinecap="round"
                            strokeLinejoin="round"
                            className={`h-4 w-4 ${activeCount > 0 ? '' : 'animate-pulse'}`}
                          >
                            <path d="M5 18.5h14" />
                            <g className={activeCount > 0 ? 'sh-download-arrow' : undefined}>
                              <path d="M12 4.5v10" />
                              <path d="m7.5 10.5 4.5 4.5 4.5-4.5" />
                            </g>
                          </svg>
                        </span>
                      )}
                      {hasError && (
                        <span
                          title={errTooltip}
                          aria-label={errTooltip}
                          className="flex h-7 w-7 items-center justify-center rounded-full bg-red-950/90 text-sh-danger-text ring-1 ring-red-400/50 shadow-md"
                        >
                          <AlertTriangle className="h-3.5 w-3.5" />
                        </span>
                      )}
                    </div>
                  )}
                  {pod.downloadedCount > 0 && (
                    <span className="absolute right-2 top-2 rounded-md bg-black/70 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300 backdrop-blur-sm">
                      已归档 {pod.downloadedCount}
                    </span>
                  )}
                </div>
                <div className="flex flex-1 flex-col justify-between p-3">
                  <div>
                    <div className="line-clamp-1 text-sm font-semibold text-sh-heading">{pod.title}</div>
                    <div className="mt-0.5 line-clamp-1 text-xs text-sh-secondary">
                      {pod.author || pod.category || '独立播客'}
                    </div>
                  </div>
                  <div className="mt-2 flex items-center justify-between text-[11px] text-sh-tertiary">
                    <span>共 {pod.episodeCount} 期</span>
                    <span>
                      {pod.lastEpisodeAt > 0
                        ? new Date(pod.lastEpisodeAt * 1000).toLocaleDateString('zh-CN')
                        : formatBytes(pod.totalSize)}
                    </span>
                  </div>
                </div>
              </button>
            )
          })}
        </div>
      )}

      <AddPodcastModal
        open={showAdd}
        onClose={() => setShowAdd(false)}
        onSubscribed={() => {
          void loadList()
          void fetchDownloadStatus()
        }}
      />
    </div>
  )
}
