import { useEffect, useRef, useState } from 'react'
import { Download, Loader2, Plus, Radio, RefreshCw, Search, Upload } from 'lucide-react'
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

export function PodcastsPage({
  onOpenPodcast,
}: {
  onOpenPodcast: (podcastId: string) => void
}) {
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

  const loadList = async () => {
    setLoading(true)
    try {
      const res = await api.listPodcasts(query.trim(), sort)
      setPodcasts(res.items || [])
    } catch (e) {
      setErr(e instanceof Error ? e.message : '加载播客列表失败')
    } finally {
      setLoading(false)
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

  useEffect(() => {
    const active =
      dlStatus && (dlStatus.refreshing || dlStatus.queuedCount > 0 || dlStatus.activeDownloads.length > 0)
    if (!active) return
    const timer = setInterval(() => {
      void fetchDownloadStatus().then((st) => {
        if (st && !st.refreshing && st.queuedCount === 0 && st.activeDownloads.length === 0) {
          void loadList()
        }
      })
    }, 2000)
    return () => clearInterval(timer)
  }, [dlStatus?.refreshing, dlStatus?.queuedCount, dlStatus?.activeDownloads.length])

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

  const hasActiveQueue =
    dlStatus && (dlStatus.refreshing || dlStatus.queuedCount > 0 || dlStatus.activeDownloads.length > 0)

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-white">播客订阅</h2>
          <p className="mt-1 text-xs text-slate-400">
            订阅 RSS / 小宇宙 / Apple Podcasts / Spotify / YouTube 等多平台播客并归档到本地 NAS，远端下架也能永久收听
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2 text-xs">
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
            className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-white/10 bg-white/5 px-3 py-2 text-slate-200 hover:bg-white/10 disabled:opacity-50"
          >
            {importing ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Upload className="h-3.5 w-3.5" />}
            <span>导入 OPML</span>
          </button>

          <a
            href={podcastExportOpmlUrl()}
            download="storyhub-podcasts.opml"
            className="flex items-center gap-1.5 rounded-xl border border-white/10 bg-white/5 px-3 py-2 text-slate-200 hover:bg-white/10"
          >
            <Download className="h-3.5 w-3.5" />
            <span>导出 OPML</span>
          </a>

          <button
            type="button"
            disabled={refreshingAll}
            onClick={() => void onRefreshAll()}
            className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-white/10 bg-white/5 px-3 py-2 text-slate-200 hover:bg-white/10 disabled:opacity-50"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${refreshingAll ? 'animate-spin text-amber-400' : ''}`} />
            <span>全部刷新</span>
          </button>

          <button
            type="button"
            onClick={() => setShowAdd(true)}
            className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-amber-500 px-3.5 py-2 font-semibold text-slate-950 hover:bg-amber-400"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>添加播客</span>
          </button>
        </div>
      </div>

      {/* Feedback banners */}
      {msg && (
        <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-300">
          {msg}
        </div>
      )}
      {err && (
        <div className="rounded-xl border border-red-500/30 bg-red-500/10 px-4 py-2.5 text-xs text-red-300">
          {err}
        </div>
      )}
      {importRes && (
        <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-xs text-amber-200">
          OPML 导入完成：共 {importRes.total} 项，新增 {importRes.added}，跳过已存在 {importRes.skipped}，失败 {importRes.failed}
        </div>
      )}

      {/* Active download queue bar */}
      {hasActiveQueue && dlStatus && (
        <div className="rounded-2xl border border-amber-500/25 bg-amber-500/8 p-4 text-xs space-y-2">
          <div className="flex items-center justify-between font-semibold text-amber-300">
            <span className="flex items-center gap-2">
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
              {dlStatus.refreshing ? '正在刷新播客订阅源...' : '正在后台归档播客单集'}
            </span>
            <span>
              下载中 {dlStatus.activeDownloads.length} · 排队 {dlStatus.queuedCount}
            </span>
          </div>
          {dlStatus.activeDownloads.map((ad) => {
            const pct =
              ad.bytesTotal > 0 ? Math.min(100, Math.round((ad.bytesDownloaded / ad.bytesTotal) * 100)) : 0
            return (
              <div key={ad.episodeId} className="space-y-1">
                <div className="flex items-center justify-between text-[11px] text-slate-300">
                  <span className="truncate">
                    {ad.podcastTitle} — {ad.episodeTitle}
                  </span>
                  <span className="shrink-0 tabular-nums text-slate-400">
                    {formatBytes(ad.bytesDownloaded)}
                    {ad.bytesTotal > 0 ? ` / ${formatBytes(ad.bytesTotal)} (${pct}%)` : ''}
                  </span>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full bg-black/40">
                  <div
                    className="h-full bg-amber-500 transition-all"
                    style={{ width: ad.bytesTotal > 0 ? `${pct}%` : '45%' }}
                  />
                </div>
              </div>
            )
          })}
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
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-500" />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="搜索已订阅播客名称、主播、分类..."
            className="w-full rounded-xl border border-white/10 bg-[#141923] py-2 pl-9 pr-3 text-xs text-white placeholder-slate-500 focus:border-amber-400 focus:outline-none"
          />
        </div>
        <select
          value={sort}
          onChange={(e) => setSort(e.target.value as 'recent' | 'title' | 'added')}
          className="rounded-xl border border-white/10 bg-[#141923] px-3 py-2 text-xs text-slate-200"
        >
          <option value="recent">按最新更新</option>
          <option value="added">按订阅时间</option>
          <option value="title">按节目标题</option>
        </select>
        <button
          type="submit"
          className="cursor-pointer rounded-xl border border-white/10 bg-white/8 px-3.5 py-2 text-xs text-white hover:bg-white/15"
        >
          筛选
        </button>
      </form>

      {/* Grid */}
      {loading ? (
        <div className="py-12 text-center text-xs text-slate-500">正在加载播客订阅...</div>
      ) : podcasts.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-white/10 bg-[#141923]/60 py-16 text-center">
          <Radio className="mb-3 h-10 w-10 text-slate-600" />
          <div className="text-sm font-medium text-slate-300">尚未订阅任何播客</div>
          <p className="mt-1 text-xs text-slate-500">
            点击右上角「添加播客」搜索节目、粘贴小宇宙/Apple/Spotify/Overcast/YouTube 等多平台链接，或导入 OPML
          </p>
          <button
            type="button"
            onClick={() => setShowAdd(true)}
            className="mt-4 flex cursor-pointer items-center gap-1.5 rounded-xl bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>立即添加播客</span>
          </button>
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
          {podcasts.map((pod) => (
            <button
              key={pod.id}
              type="button"
              onClick={() => onOpenPodcast(pod.id)}
              className="group flex cursor-pointer flex-col overflow-hidden rounded-2xl border border-white/8 bg-[#141923] text-left transition hover:border-amber-500/40 hover:bg-[#19202d]"
            >
              <div className="relative aspect-square w-full overflow-hidden bg-slate-900">
                <PodcastCover
                  podcastId={pod.id}
                  title={pod.title}
                  coverArtId={pod.coverArtId}
                  size={320}
                  className="h-full w-full object-cover transition duration-300 group-hover:scale-105"
                />
                {pod.downloadedCount > 0 && (
                  <span className="absolute right-2 top-2 rounded-md bg-black/70 px-1.5 py-0.5 text-[10px] font-medium text-emerald-300 backdrop-blur">
                    已归档 {pod.downloadedCount}
                  </span>
                )}
              </div>
              <div className="flex flex-1 flex-col justify-between p-3">
                <div>
                  <div className="line-clamp-1 text-sm font-semibold text-white">{pod.title}</div>
                  <div className="mt-0.5 line-clamp-1 text-xs text-slate-400">
                    {pod.author || pod.category || '独立播客'}
                  </div>
                </div>
                <div className="mt-2 flex items-center justify-between text-[11px] text-slate-500">
                  <span>共 {pod.episodeCount} 期</span>
                  <span>
                    {pod.lastEpisodeAt > 0
                      ? new Date(pod.lastEpisodeAt * 1000).toLocaleDateString('zh-CN')
                      : formatBytes(pod.totalSize)}
                  </span>
                </div>
              </div>
            </button>
          ))}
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
