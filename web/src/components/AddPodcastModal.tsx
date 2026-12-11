import { useEffect, useState } from 'react'
import { Check, Loader2, Plus, Radio, Rss, Search, X } from 'lucide-react'
import {
  api,
  formatDuration,
  type Podcast,
  type PodcastCapabilities,
  type PodcastFeedPreview,
  type PodcastPlatformCapability,
  type PodcastSearchResult,
} from '../api/client'

interface AddPodcastModalProps {
  open: boolean
  onClose: () => void
  onSubscribed: (podcast: Podcast) => void
}

const COUNTRIES = [
  { code: 'cn', label: '中国区 (CN)' },
  { code: 'us', label: '美区 (US)' },
  { code: 'hk', label: '港区 (HK)' },
  { code: 'tw', label: '台区 (TW)' },
]

const FALLBACK_PLATFORMS: PodcastPlatformCapability[] = [
  { id: 'xiaoyuzhou', name: '小宇宙', available: true, supportsUrl: true },
  { id: 'apple_podcasts', name: 'Apple Podcasts', available: true, supportsUrl: true },
  { id: 'spotify', name: 'Spotify', available: true, supportsUrl: true },
  { id: 'overcast', name: 'Overcast', available: true, supportsUrl: true },
  { id: 'pocket_casts', name: 'Pocket Casts', available: true, supportsUrl: true },
  { id: 'castro', name: 'Castro', available: true, supportsUrl: true },
  { id: 'substack', name: 'Substack', available: true, supportsUrl: true },
  { id: 'podbean', name: 'Podbean', available: true, supportsUrl: true },
  { id: 'castbox', name: 'Castbox', available: true, supportsUrl: true },
  { id: 'transistor', name: 'Transistor', available: true, supportsUrl: true },
  { id: 'buzzsprout', name: 'Buzzsprout', available: true, supportsUrl: true },
  { id: 'snipd', name: 'Snipd', available: true, supportsUrl: true },
  { id: 'youtube', name: 'YouTube', available: true, supportsUrl: true },
  { id: 'rss', name: 'RSS / Atom', available: true, supportsUrl: true },
]

export function AddPodcastModal({ open, onClose, onSubscribed }: AddPodcastModalProps) {
  const [tab, setTab] = useState<'search' | 'rss'>('search')

  // Search tab state
  const [query, setQuery] = useState('')
  const [country, setCountry] = useState('cn')
  const [searching, setSearching] = useState(false)
  const [searchResults, setSearchResults] = useState<PodcastSearchResult[]>([])
  const [searchErr, setSearchErr] = useState('')
  const [subscribingUrl, setSubscribingUrl] = useState('')
  const [subscribedUrls, setSubscribedUrls] = useState<Record<string, boolean>>({})

  // RSS tab state
  const [feedUrl, setFeedUrl] = useState('')
  const [previewing, setPreviewing] = useState(false)
  const [preview, setPreview] = useState<PodcastFeedPreview | null>(null)
  const [previewErr, setPreviewErr] = useState('')

  // Shared archive strategy
  const [initialDownloadCount, setInitialDownloadCount] = useState<number>(5)
  const [autoDownload, setAutoDownload] = useState(true)
  const [submitting, setSubmitting] = useState(false)
  const [capabilities, setCapabilities] = useState<PodcastCapabilities | null>(null)

  useEffect(() => {
    if (!open) return
    let active = true
    api
      .podcastCapabilities()
      .then((cap) => {
        if (active) setCapabilities(cap)
      })
      .catch(() => {
        // Ignore capability probe error and keep fallback platform badges.
      })
    return () => {
      active = false
    }
  }, [open])

  if (!open) return null

  const platforms = capabilities?.platforms?.length ? capabilities.platforms : FALLBACK_PLATFORMS

  const runSearch = async (e?: React.FormEvent) => {
    e?.preventDefault()
    if (!query.trim()) return
    setSearching(true)
    setSearchErr('')
    try {
      const res = await api.searchPodcasts(query.trim(), country, 20)
      setSearchResults(res.items || [])
    } catch (err) {
      setSearchErr(err instanceof Error ? err.message : '搜索失败')
    } finally {
      setSearching(false)
    }
  }

  const subscribeDirect = async (url: string) => {
    setSubscribingUrl(url)
    setSearchErr('')
    try {
      const res = await api.subscribePodcast({
        feedUrl: url,
        autoDownload,
        initialDownloadCount,
      })
      setSubscribedUrls((prev) => ({ ...prev, [url]: true }))
      onSubscribed(res.podcast)
    } catch (err) {
      setSearchErr(err instanceof Error ? err.message : '订阅失败')
    } finally {
      setSubscribingUrl('')
    }
  }

  const runPreview = async (e?: React.FormEvent) => {
    e?.preventDefault()
    if (!feedUrl.trim()) return
    setPreviewing(true)
    setPreviewErr('')
    setPreview(null)
    try {
      const res = await api.previewPodcastFeed(feedUrl.trim())
      setPreview(res.preview)
    } catch (err) {
      setPreviewErr(err instanceof Error ? err.message : '解析 RSS 失败')
    } finally {
      setPreviewing(false)
    }
  }

  const confirmSubscribePreview = async () => {
    if (!preview) return
    setSubmitting(true)
    setPreviewErr('')
    try {
      const res = await api.subscribePodcast({
        feedUrl: preview.feedUrl,
        autoDownload,
        initialDownloadCount,
      })
      onSubscribed(res.podcast)
      onClose()
    } catch (err) {
      setPreviewErr(err instanceof Error ? err.message : '订阅失败')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm">
      <div className="flex max-h-[90vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-white/10 bg-[#141923] shadow-2xl">
        {/* Header */}
        <div className="flex items-center justify-between border-b border-white/8 px-5 py-4">
          <div className="flex items-center gap-2 text-base font-bold text-white">
            <Radio className="h-5 w-5 text-amber-400" />
            <span>添加播客订阅</span>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="cursor-pointer rounded-lg p-1 text-slate-400 hover:bg-white/8 hover:text-white"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        {/* Tabs */}
        <div className="flex gap-2 border-b border-white/8 px-5 pt-3 text-xs">
          <button
            type="button"
            onClick={() => setTab('search')}
            className={`cursor-pointer border-b-2 px-3 pb-2.5 font-semibold transition ${
              tab === 'search'
                ? 'border-amber-400 text-amber-300'
                : 'border-transparent text-slate-400 hover:text-slate-200'
            }`}
          >
            <span className="inline-flex items-center gap-1.5">
              <Search className="h-3.5 w-3.5" />
              在线搜索播客
            </span>
          </button>
          <button
            type="button"
            onClick={() => setTab('rss')}
            className={`cursor-pointer border-b-2 px-3 pb-2.5 font-semibold transition ${
              tab === 'rss'
                ? 'border-amber-400 text-amber-300'
                : 'border-transparent text-slate-400 hover:text-slate-200'
            }`}
          >
            <span className="inline-flex items-center gap-1.5">
              <Rss className="h-3.5 w-3.5" />
              多平台链接 / RSS
            </span>
          </button>
        </div>

        {/* Archive policy bar */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-white/8 bg-black/25 px-5 py-2.5 text-xs">
          <div className="flex items-center gap-2">
            <span className="text-slate-400">首次归档策略</span>
            <select
              value={initialDownloadCount}
              onChange={(e) => setInitialDownloadCount(Number(e.target.value))}
              className="rounded-lg border border-white/10 bg-[#0e1219] px-2.5 py-1 text-slate-200"
            >
              <option value={5}>下载最新 5 期</option>
              <option value={20}>下载最新 20 期</option>
              <option value={-1}>归档全部历史单集</option>
              <option value={0}>仅订阅，暂不下载</option>
            </select>
          </div>
          <label className="flex cursor-pointer items-center gap-2 text-slate-300">
            <input
              type="checkbox"
              checked={autoDownload}
              onChange={(e) => setAutoDownload(e.target.checked)}
              className="accent-amber-500"
            />
            <span>后续自动下载新单集</span>
          </label>
        </div>

        {/* Body */}
        <div className="sh-scroll flex-1 space-y-4 overflow-y-auto p-5">
          {tab === 'search' ? (
            <>
              <form onSubmit={(e) => void runSearch(e)} className="flex flex-wrap gap-2">
                <select
                  value={country}
                  onChange={(e) => setCountry(e.target.value)}
                  className="rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-xs text-slate-200"
                >
                  {COUNTRIES.map((c) => (
                    <option key={c.code} value={c.code}>
                      {c.label}
                    </option>
                  ))}
                </select>
                <input
                  type="text"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="搜索节目/主播，或直接粘贴小宇宙、Spotify、Apple、YouTube 等分享链接"
                  className="min-w-0 flex-1 rounded-xl border border-white/10 bg-black/30 px-3.5 py-2 text-xs text-white placeholder-slate-500 focus:border-amber-400 focus:outline-none"
                />
                <button
                  type="submit"
                  disabled={searching || !query.trim()}
                  className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400 disabled:opacity-50"
                >
                  {searching ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Search className="h-3.5 w-3.5" />}
                  <span>搜索</span>
                </button>
              </form>

              {searchErr && (
                <div className="rounded-xl border border-red-500/30 bg-red-500/10 px-3.5 py-2 text-xs text-red-300">
                  {searchErr}
                </div>
              )}

              <div className="space-y-2.5">
                {searchResults.length === 0 && !searching && (
                  <div className="py-10 text-center text-xs text-slate-500">
                    输入节目名称搜索公开目录，或直接粘贴小宇宙、Apple Podcasts、Spotify、Overcast、Pocket Casts、Castro、Substack、Podbean、Castbox、Transistor、Buzzsprout、Snipd、YouTube 等链接与分享文案自动解析
                  </div>
                )}
                {searchResults.map((item) => {
                  const isBusy = subscribingUrl === item.feedUrl
                  const isDone = subscribedUrls[item.feedUrl]
                  return (
                    <div
                      key={`${item.trackId}-${item.feedUrl}`}
                      className="flex items-center gap-3 rounded-xl border border-white/8 bg-black/25 p-3"
                    >
                      {item.imageUrl ? (
                        <img
                          src={item.imageUrl}
                          alt={item.title}
                          className="h-14 w-14 shrink-0 rounded-lg object-cover border border-white/10"
                        />
                      ) : (
                        <div className="flex h-14 w-14 shrink-0 items-center justify-center rounded-lg bg-slate-800 text-slate-500">
                          <Radio className="h-6 w-6" />
                        </div>
                      )}
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2">
                          <div className="truncate text-sm font-semibold text-white">{item.title}</div>
                          {item.sourceLabel && (
                            <span className="shrink-0 rounded-md border border-amber-500/25 bg-amber-500/10 px-1.5 py-0.5 text-[10px] font-medium text-amber-300">
                              {item.sourceLabel}
                            </span>
                          )}
                        </div>
                        <div className="mt-0.5 truncate text-xs text-slate-400">
                          {item.author || '未知主播'}
                          {item.genre ? ` · ${item.genre}` : ''}
                          {item.episodeCount > 0 ? ` · ${item.episodeCount} 期` : ''}
                        </div>
                        <div className="mt-1 truncate font-mono text-[10px] text-slate-500">{item.feedUrl}</div>
                      </div>
                      <button
                        type="button"
                        disabled={isBusy || isDone}
                        onClick={() => void subscribeDirect(item.feedUrl)}
                        className={`flex shrink-0 cursor-pointer items-center gap-1 rounded-xl px-3 py-1.5 text-xs font-semibold transition ${
                          isDone
                            ? 'bg-emerald-500/20 text-emerald-300'
                            : 'bg-amber-500 text-slate-950 hover:bg-amber-400 disabled:opacity-50'
                        }`}
                      >
                        {isBusy ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : isDone ? (
                          <Check className="h-3.5 w-3.5" />
                        ) : (
                          <Plus className="h-3.5 w-3.5" />
                        )}
                        <span>{isDone ? '已订阅' : '订阅'}</span>
                      </button>
                    </div>
                  )
                })}
              </div>
            </>
          ) : (
            <>
              <form onSubmit={(e) => void runPreview(e)} className="space-y-2">
                <div className="flex gap-2">
                  <input
                    type="text"
                    value={feedUrl}
                    onChange={(e) => setFeedUrl(e.target.value)}
                    placeholder="粘贴 RSS 或小宇宙、Apple、Spotify、Overcast、Pocket Casts、Substack、YouTube 等链接/分享文案"
                    className="min-w-0 flex-1 rounded-xl border border-white/10 bg-black/30 px-3.5 py-2 text-xs text-white placeholder-slate-500 focus:border-amber-400 focus:outline-none"
                  />
                  <button
                    type="submit"
                    disabled={previewing || !feedUrl.trim()}
                    className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-white/10 px-4 py-2 text-xs font-semibold text-white hover:bg-white/15 disabled:opacity-50"
                  >
                    {previewing && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                    <span>解析预览</span>
                  </button>
                </div>
                <p className="text-[11px] text-slate-500">
                  支持标准 RSS 2.0 / Atom、Patreon / Substack 私密 Feed，以及以下平台链接或整段分享文案自动解析：
                </p>
                <div className="flex flex-wrap gap-1.5 pt-0.5">
                  {platforms.map((p) => (
                    <span
                      key={p.id}
                      title={p.hint || p.name}
                      className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[10px] ${
                        p.available
                          ? 'border-white/10 bg-white/5 text-slate-300'
                          : 'border-amber-500/25 bg-amber-500/10 text-amber-300'
                      }`}
                    >
                      <span>{p.name}</span>
                      {!p.available && <span className="text-[9px] text-amber-400">({p.hint || '需安装 yt-dlp'})</span>}
                    </span>
                  ))}
                </div>
              </form>

              {previewErr && (
                <div className="rounded-xl border border-red-500/30 bg-red-500/10 px-3.5 py-2 text-xs text-red-300">
                  {previewErr}
                </div>
              )}

              {preview && (
                <div className="space-y-4 rounded-2xl border border-white/10 bg-black/30 p-4">
                  <div className="flex gap-4">
                    {preview.imageUrl ? (
                      <img
                        src={preview.imageUrl}
                        alt={preview.title}
                        className="h-20 w-20 shrink-0 rounded-xl border border-white/10 object-cover"
                      />
                    ) : (
                      <div className="flex h-20 w-20 shrink-0 items-center justify-center rounded-xl bg-slate-800 text-slate-500">
                        <Radio className="h-8 w-8" />
                      </div>
                    )}
                    <div className="min-w-0 flex-1 space-y-1">
                      <div className="flex items-center gap-2">
                        <div className="truncate text-base font-bold text-white">{preview.title}</div>
                        {preview.sourceLabel && (
                          <span className="shrink-0 rounded-md border border-amber-500/25 bg-amber-500/10 px-2 py-0.5 text-[10px] font-medium text-amber-300">
                            {preview.sourceLabel}
                          </span>
                        )}
                      </div>
                      <div className="text-xs text-slate-400">
                        {preview.author || '未知主播'} · 共检测到 {preview.episodeCount} 期单集
                      </div>
                      {preview.description && (
                        <p className="line-clamp-2 text-xs text-slate-400">{preview.description}</p>
                      )}
                    </div>
                  </div>

                  {preview.episodes.length > 0 && (
                    <div className="space-y-1.5 border-t border-white/8 pt-3">
                      <div className="text-[11px] font-semibold text-slate-400">最新单集预览</div>
                      {preview.episodes.map((ep) => (
                        <div
                          key={ep.guid}
                          className="flex items-center justify-between gap-3 rounded-lg bg-white/4 px-3 py-1.5 text-xs"
                        >
                          <span className="truncate text-slate-200">{ep.title}</span>
                          <span className="shrink-0 text-[11px] text-slate-500">
                            {ep.publishedAt > 0
                              ? new Date(ep.publishedAt * 1000).toLocaleDateString('zh-CN')
                              : ''}
                            {ep.duration > 0 ? ` · ${formatDuration(ep.duration)}` : ''}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}

                  <div className="flex justify-end pt-1">
                    {preview.alreadyAdded ? (
                      <span className="rounded-xl bg-emerald-500/15 px-3 py-1.5 text-xs text-emerald-300">
                        该播客已在订阅列表中
                      </span>
                    ) : (
                      <button
                        type="button"
                        disabled={submitting}
                        onClick={() => void confirmSubscribePreview()}
                        className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400 disabled:opacity-50"
                      >
                        {submitting ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Plus className="h-3.5 w-3.5" />}
                        <span>确认订阅并开始归档</span>
                      </button>
                    )}
                  </div>
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  )
}
