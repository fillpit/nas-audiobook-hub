import { useEffect, useRef, useState } from 'react'
import { ArrowLeft, Check, ChevronRight, ExternalLink, Loader2, Plus, Radio, RefreshCw, Rss, Search, X } from 'lucide-react'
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
  const [selectedSearchItem, setSelectedSearchItem] = useState<PodcastSearchResult | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [detailPreview, setDetailPreview] = useState<PodcastFeedPreview | null>(null)
  const [detailErr, setDetailErr] = useState('')
  const [descExpanded, setDescExpanded] = useState(false)
  const previewCacheRef = useRef<Record<string, PodcastFeedPreview>>({})
  const detailReqIdRef = useRef(0)

  // RSS tab state
  const [feedUrl, setFeedUrl] = useState('')
  const [previewing, setPreviewing] = useState(false)
  const [preview, setPreview] = useState<PodcastFeedPreview | null>(null)
  const [previewErr, setPreviewErr] = useState('')

  // Shared archive strategy
  const [initialDownloadCount, setInitialDownloadCount] = useState<number>(5)
  const [initialUnplayedCount, setInitialUnplayedCount] = useState<number>(5)
  const [autoDownload, setAutoDownload] = useState(true)
  const [submitting, setSubmitting] = useState(false)
  const [capabilities, setCapabilities] = useState<PodcastCapabilities | null>(null)

  useEffect(() => {
    if (!open) {
      detailReqIdRef.current += 1
      setSelectedSearchItem(null)
      setDetailLoading(false)
      setDetailPreview(null)
      setDetailErr('')
      setDescExpanded(false)
      return
    }
    previewCacheRef.current = {}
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

  const closeSearchDetail = () => {
    detailReqIdRef.current += 1
    setSelectedSearchItem(null)
    setDetailLoading(false)
    setDetailPreview(null)
    setDetailErr('')
    setDescExpanded(false)
  }

  const openSearchDetail = async (item: PodcastSearchResult, forceRefresh = false) => {
    setSelectedSearchItem(item)
    setDetailErr('')
    setDescExpanded(false)
    setSearchErr('')

    const cached = !forceRefresh ? previewCacheRef.current[item.feedUrl] : undefined
    if (cached) {
      setDetailPreview(cached)
      setDetailLoading(false)
      if (cached.alreadyAdded) {
        setSubscribedUrls((prev) => ({
          ...prev,
          [item.feedUrl]: true,
          [cached.feedUrl]: true,
        }))
      }
      return
    }

    const reqId = ++detailReqIdRef.current
    setDetailPreview(null)
    setDetailLoading(true)
    try {
      const res = await api.previewPodcastFeed(item.feedUrl)
      if (detailReqIdRef.current !== reqId) return
      previewCacheRef.current[item.feedUrl] = res.preview
      setDetailPreview(res.preview)
      if (res.preview.alreadyAdded) {
        setSubscribedUrls((prev) => ({
          ...prev,
          [item.feedUrl]: true,
          [res.preview.feedUrl]: true,
        }))
      }
    } catch (err) {
      if (detailReqIdRef.current !== reqId) return
      setDetailErr(err instanceof Error ? err.message : '加载播客详情失败')
    } finally {
      if (detailReqIdRef.current === reqId) {
        setDetailLoading(false)
      }
    }
  }

  const runSearch = async (e?: React.FormEvent) => {
    e?.preventDefault()
    if (!query.trim()) return
    closeSearchDetail()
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

  const subscribeDirect = async (url: string, originalSearchUrl?: string) => {
    setSubscribingUrl(url)
    setSearchErr('')
    try {
      const res = await api.subscribePodcast({
        feedUrl: url,
        autoDownload,
        initialDownloadCount,
        initialUnplayedCount,
      })
      setSubscribedUrls((prev) => {
        const next = { ...prev, [url]: true }
        if (originalSearchUrl && originalSearchUrl !== url) {
          next[originalSearchUrl] = true
        }
        return next
      })
      if (originalSearchUrl && previewCacheRef.current[originalSearchUrl]) {
        previewCacheRef.current[originalSearchUrl] = {
          ...previewCacheRef.current[originalSearchUrl],
          alreadyAdded: true,
        }
      }
      if (previewCacheRef.current[url]) {
        previewCacheRef.current[url] = {
          ...previewCacheRef.current[url],
          alreadyAdded: true,
        }
      }
      setDetailPreview((prev) =>
        prev && (prev.feedUrl === url || (originalSearchUrl && selectedSearchItem?.feedUrl === originalSearchUrl))
          ? { ...prev, alreadyAdded: true }
          : prev,
      )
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
        initialUnplayedCount,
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
    <div role="dialog" aria-modal="true" className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4">
      <div className="flex max-h-[90vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-sh-border bg-sh-surface shadow-2xl">
        {/* Header */}
        <div className="flex items-center justify-between border-b border-sh-border px-5 py-4">
          <div className="flex items-center gap-2 text-base font-bold text-sh-heading">
            <Radio className="h-5 w-5 text-sh-accent" />
            <span>添加播客订阅</span>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="cursor-pointer rounded-lg p-1 text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        {/* Tabs */}
        <div className="flex gap-2 border-b border-sh-border px-5 pt-3 text-xs">
          <button
            type="button"
            onClick={() => {
              setTab('search')
            }}
            className={`cursor-pointer border-b-2 px-3 pb-2.5 font-semibold transition ${
              tab === 'search'
                ? 'border-amber-400 text-sh-accent-text'
                : 'border-transparent text-sh-secondary hover:text-sh-fg'
            }`}
          >
            <span className="inline-flex items-center gap-1.5">
              <Search className="h-3.5 w-3.5" />
              在线搜索播客
            </span>
          </button>
          <button
            type="button"
            onClick={() => {
              closeSearchDetail()
              setTab('rss')
            }}
            className={`cursor-pointer border-b-2 px-3 pb-2.5 font-semibold transition ${
              tab === 'rss'
                ? 'border-amber-400 text-sh-accent-text'
                : 'border-transparent text-sh-secondary hover:text-sh-fg'
            }`}
          >
            <span className="inline-flex items-center gap-1.5">
              <Rss className="h-3.5 w-3.5" />
              多平台链接 / RSS
            </span>
          </button>
        </div>

        {/* Archive policy bar */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-sh-border bg-sh-recessed px-5 py-2.5 text-xs">
          <div className="flex flex-wrap items-center gap-3">
            <div className="flex items-center gap-2">
              <span className="text-sh-secondary">首次归档策略</span>
              <select
                value={initialDownloadCount}
                onChange={(e) => setInitialDownloadCount(Number(e.target.value))}
                className="rounded-lg border border-sh-border bg-sh-sidebar px-2.5 py-1 text-sh-fg"
              >
                <option value={5}>下载最新 5 期</option>
                <option value={20}>下载最新 20 期</option>
                <option value={-1}>归档全部历史单集</option>
                <option value={0}>仅订阅，暂不下载</option>
              </select>
            </div>
            <div className="flex items-center gap-2">
              <span className="text-sh-secondary">初始未听</span>
              <select
                value={initialUnplayedCount}
                onChange={(e) => setInitialUnplayedCount(Number(e.target.value))}
                className="rounded-lg border border-sh-border bg-sh-sidebar px-2.5 py-1 text-sh-fg"
              >
                <option value={3}>保留最新 3 期</option>
                <option value={5}>保留最新 5 期</option>
                <option value={10}>保留最新 10 期</option>
                <option value={-1}>全部保留未听</option>
                <option value={0}>全部标为已听</option>
              </select>
            </div>
          </div>
          <label className="flex cursor-pointer items-center gap-2 text-sh-fg">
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
            selectedSearchItem ? (
              (() => {
                const effectiveFeedUrl = detailPreview?.feedUrl || selectedSearchItem.feedUrl
                const detailImageUrl = detailPreview?.imageUrl || selectedSearchItem.imageUrl
                const detailTitle = detailPreview?.title || selectedSearchItem.title
                const detailSourceLabel = detailPreview?.sourceLabel || selectedSearchItem.sourceLabel
                const detailAuthor = detailPreview?.author || selectedSearchItem.author || '未知主播'
                const detailGenre = detailPreview?.category || selectedSearchItem.genre
                const detailEpisodeCount = detailPreview?.episodeCount ?? selectedSearchItem.episodeCount
                const detailLanguage = detailPreview?.language
                const latestEpAt = detailPreview?.episodes?.[0]?.publishedAt || 0
                const externalLink = selectedSearchItem.collectionViewUrl || detailPreview?.link
                const isDetailBusy =
                  subscribingUrl === effectiveFeedUrl || subscribingUrl === selectedSearchItem.feedUrl
                const isDetailDone = Boolean(
                  selectedSearchItem.alreadyAdded ||
                    detailPreview?.alreadyAdded ||
                    subscribedUrls[selectedSearchItem.feedUrl] ||
                    subscribedUrls[effectiveFeedUrl],
                )
                const descText = detailPreview?.description?.trim() || ''
                const canToggleDesc = descText.length > 140

                return (
                  <div className="space-y-4">
                    {/* Detail top bar */}
                    <div className="flex items-center justify-between gap-3">
                      <button
                        type="button"
                        onClick={closeSearchDetail}
                        className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1.5 text-xs font-medium text-sh-fg transition hover:bg-sh-tint-hover hover:text-sh-heading"
                      >
                        <ArrowLeft className="h-3.5 w-3.5" />
                        <span>返回搜索结果</span>
                      </button>
                      {externalLink && (
                        <a
                          href={externalLink}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-xs text-sh-secondary transition hover:bg-sh-tint hover:text-sh-accent-text"
                        >
                          <span>查看原页面</span>
                          <ExternalLink className="h-3.5 w-3.5" />
                        </a>
                      )}
                    </div>

                    {/* Podcast header card */}
                    <div className="space-y-3 rounded-2xl border border-sh-border bg-sh-recessed p-4">
                      <div className="flex gap-4">
                        {detailImageUrl ? (
                          <img
                            src={detailImageUrl}
                            alt={detailTitle}
                            className="h-20 w-20 shrink-0 rounded-xl border border-sh-border object-cover"
                          />
                        ) : (
                          <div className="flex h-20 w-20 shrink-0 items-center justify-center rounded-xl bg-sh-tint text-sh-tertiary">
                            <Radio className="h-8 w-8" />
                          </div>
                        )}
                        <div className="min-w-0 flex-1 space-y-1">
                          <div className="flex items-center gap-2">
                            <div className="truncate text-base font-bold text-sh-heading">{detailTitle}</div>
                            {detailSourceLabel && (
                              <span className="shrink-0 rounded-md border border-sh-accent-border bg-sh-accent-soft px-2 py-0.5 text-[10px] font-medium text-sh-accent-text">
                                {detailSourceLabel}
                              </span>
                            )}
                          </div>
                          <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-sh-secondary">
                            <span>{detailAuthor}</span>
                            {detailGenre && <span>· {detailGenre}</span>}
                            {detailEpisodeCount > 0 && <span>· 共 {detailEpisodeCount} 期</span>}
                            {detailLanguage && <span>· {detailLanguage}</span>}
                            {latestEpAt > 0 && (
                              <span className="text-sh-accent-text">
                                · 最近更新 {new Date(latestEpAt * 1000).toLocaleDateString('zh-CN')}
                              </span>
                            )}
                          </div>
                          <div
                            title={effectiveFeedUrl}
                            className="truncate pt-0.5 font-mono text-[11px] text-sh-tertiary"
                          >
                            {effectiveFeedUrl}
                          </div>
                        </div>
                      </div>

                      {descText && (
                        <div className="border-t border-sh-border pt-3">
                          <p
                            className={`whitespace-pre-line text-xs leading-relaxed text-sh-fg ${
                              descExpanded ? '' : 'line-clamp-4'
                            }`}
                          >
                            {descText}
                          </p>
                          {canToggleDesc && (
                            <button
                              type="button"
                              onClick={() => setDescExpanded((v) => !v)}
                              className="mt-1 cursor-pointer text-[11px] font-medium text-sh-accent hover:text-sh-accent-text"
                            >
                              {descExpanded ? '收起简介' : '展开全部'}
                            </button>
                          )}
                        </div>
                      )}
                    </div>

                    {/* Episodes preview / loading / error */}
                    {detailLoading ? (
                      <div className="flex flex-col items-center justify-center gap-2 rounded-2xl border border-sh-border bg-sh-recessed py-10 text-xs text-sh-secondary">
                        <Loader2 className="h-5 w-5 animate-spin text-sh-accent" />
                        <span>正在解析 RSS 获取简介与最新单集…</span>
                      </div>
                    ) : detailErr ? (
                      <div className="flex items-center justify-between gap-3 rounded-xl border border-sh-danger-border bg-sh-danger-soft px-3.5 py-2.5 text-xs text-sh-danger-text">
                        <span>{detailErr}</span>
                        <button
                          type="button"
                          onClick={() => void openSearchDetail(selectedSearchItem, true)}
                          className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-lg border border-sh-danger-border bg-sh-danger-soft px-2.5 py-1 text-[11px] font-medium text-sh-danger-text hover:bg-sh-danger-soft"
                        >
                          <RefreshCw className="h-3 w-3" />
                          <span>重试</span>
                        </button>
                      </div>
                    ) : detailPreview ? (
                      <div className="space-y-2 rounded-2xl border border-sh-border bg-sh-recessed p-4">
                        <div className="flex items-center justify-between">
                          <span className="text-xs font-semibold text-sh-fg">最新单集预览</span>
                          <span className="text-[11px] text-sh-tertiary">
                            展示最近 {detailPreview.episodes.length} 期 / 共 {detailPreview.episodeCount} 期
                          </span>
                        </div>
                        {detailPreview.episodes.length === 0 ? (
                          <div className="py-6 text-center text-xs text-sh-tertiary">
                            该 RSS 暂未解析到可播放单集
                          </div>
                        ) : (
                          <div className="space-y-1.5">
                            {detailPreview.episodes.map((ep) => (
                              <div
                                key={ep.guid}
                                className="space-y-1 rounded-xl bg-sh-tint px-3 py-2 text-xs"
                              >
                                <div className="flex items-start justify-between gap-3">
                                  <span className="font-medium text-sh-fg">{ep.title}</span>
                                  <span className="shrink-0 text-[11px] text-sh-tertiary">
                                    {ep.publishedAt > 0
                                      ? new Date(ep.publishedAt * 1000).toLocaleDateString('zh-CN')
                                      : ''}
                                    {ep.duration > 0 ? ` · ${formatDuration(ep.duration)}` : ''}
                                  </span>
                                </div>
                                {ep.summary && (
                                  <p className="line-clamp-2 text-[11px] leading-relaxed text-sh-secondary">
                                    {ep.summary}
                                  </p>
                                )}
                              </div>
                            ))}
                          </div>
                        )}
                      </div>
                    ) : null}

                    {searchErr && (
                      <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-3.5 py-2 text-xs text-sh-danger-text">
                        {searchErr}
                      </div>
                    )}

                    {/* Bottom action bar */}
                    <div className="flex flex-wrap items-center justify-between gap-3 border-t border-sh-border pt-3">
                      <span className="text-[11px] text-sh-tertiary">
                        {isDetailDone
                          ? '该播客已在你的订阅列表中'
                          : '确认简介与最近更新单集无误后点击右侧订阅'}
                      </span>
                      {isDetailDone ? (
                        <span className="inline-flex items-center gap-1 rounded-xl bg-sh-success-soft px-3.5 py-2 text-xs font-semibold text-sh-success-text">
                          <Check className="h-3.5 w-3.5" />
                          <span>已订阅</span>
                        </span>
                      ) : (
                        <button
                          type="button"
                          disabled={isDetailBusy}
                          onClick={() => void subscribeDirect(effectiveFeedUrl, selectedSearchItem.feedUrl)}
                          className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 text-xs font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
                        >
                          {isDetailBusy ? (
                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <Plus className="h-3.5 w-3.5" />
                          )}
                          <span>订阅此播客</span>
                        </button>
                      )}
                    </div>
                  </div>
                )
              })()
            ) : (
              <>
                <form onSubmit={(e) => void runSearch(e)} className="flex flex-wrap gap-2">
                  <select
                    value={country}
                    onChange={(e) => setCountry(e.target.value)}
                    className="rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-xs text-sh-fg"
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
                    className="min-w-0 flex-1 rounded-xl border border-sh-border bg-sh-recessed px-3.5 py-2 text-xs text-sh-heading placeholder:text-sh-tertiary focus:border-sh-accent focus:outline-none"
                  />
                  <button
                    type="submit"
                    disabled={searching || !query.trim()}
                    className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 text-xs font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
                  >
                    {searching ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Search className="h-3.5 w-3.5" />}
                    <span>搜索</span>
                  </button>
                </form>

                {searchErr && (
                  <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-3.5 py-2 text-xs text-sh-danger-text">
                    {searchErr}
                  </div>
                )}

                <div className="space-y-2.5">
                  {searchResults.length === 0 && !searching && (
                    <div className="py-10 text-center text-xs text-sh-tertiary">
                      输入节目名称搜索公开目录，或直接粘贴小宇宙、Apple Podcasts、Spotify、Overcast、Pocket Casts、Castro、Substack、Podbean、Castbox、Transistor、Buzzsprout、Snipd、YouTube 等链接与分享文案自动解析
                    </div>
                  )}
                  {searchResults.map((item) => {
                    const isBusy = subscribingUrl === item.feedUrl
                    const isDone = Boolean(item.alreadyAdded || subscribedUrls[item.feedUrl])
                    return (
                      <div
                        key={`${item.trackId}-${item.feedUrl}`}
                        className="flex items-center gap-3 rounded-xl border border-sh-border bg-sh-recessed p-3 transition hover:border-sh-accent-border hover:bg-sh-recessed"
                      >
                        <button
                          type="button"
                          onClick={() => void openSearchDetail(item)}
                          title="点击查看节目简介与最新单集"
                          className="group flex min-w-0 flex-1 cursor-pointer items-center gap-3 text-left"
                        >
                          {item.imageUrl ? (
                            <img
                              src={item.imageUrl}
                              alt={item.title}
                              className="h-14 w-14 shrink-0 rounded-lg border border-sh-border object-cover"
                            />
                          ) : (
                            <div className="flex h-14 w-14 shrink-0 items-center justify-center rounded-lg bg-sh-tint text-sh-tertiary">
                              <Radio className="h-6 w-6" />
                            </div>
                          )}
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-2">
                              <div className="truncate text-sm font-semibold text-sh-heading group-hover:text-sh-accent-text">
                                {item.title}
                              </div>
                              {item.sourceLabel && (
                                <span className="shrink-0 rounded-md border border-sh-accent-border bg-sh-accent-soft px-1.5 py-0.5 text-[10px] font-medium text-sh-accent-text">
                                  {item.sourceLabel}
                                </span>
                              )}
                            </div>
                            <div className="mt-0.5 truncate text-xs text-sh-secondary">
                              {item.author || '未知主播'}
                              {item.genre ? ` · ${item.genre}` : ''}
                              {item.episodeCount > 0 ? ` · ${item.episodeCount} 期` : ''}
                            </div>
                            <div className="mt-1 truncate font-mono text-[10px] text-sh-tertiary">{item.feedUrl}</div>
                          </div>
                          <ChevronRight className="h-4 w-4 shrink-0 text-sh-tertiary transition group-hover:translate-x-0.5 group-hover:text-sh-accent-text" />
                        </button>
                        <button
                          type="button"
                          disabled={isBusy || isDone}
                          onClick={() => void subscribeDirect(item.feedUrl)}
                          className={`flex shrink-0 cursor-pointer items-center gap-1 rounded-xl px-3 py-1.5 text-xs font-semibold transition ${
                            isDone
                              ? 'bg-sh-success-soft text-sh-success-text'
                              : 'bg-sh-accent text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50'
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
            )
          ) : (
            <>
              <form onSubmit={(e) => void runPreview(e)} className="space-y-2">
                <div className="flex gap-2">
                  <input
                    type="text"
                    value={feedUrl}
                    onChange={(e) => setFeedUrl(e.target.value)}
                    placeholder="粘贴 RSS 或小宇宙、Apple、Spotify、Overcast、Pocket Casts、Substack、YouTube 等链接/分享文案"
                    className="min-w-0 flex-1 rounded-xl border border-sh-border bg-sh-recessed px-3.5 py-2 text-xs text-sh-heading placeholder:text-sh-tertiary focus:border-sh-accent focus:outline-none"
                  />
                  <button
                    type="submit"
                    disabled={previewing || !feedUrl.trim()}
                    className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-tint px-4 py-2 text-xs font-semibold text-sh-heading hover:bg-sh-tint-hover disabled:opacity-50"
                  >
                    {previewing && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                    <span>解析预览</span>
                  </button>
                </div>
                <p className="text-[11px] text-sh-tertiary">
                  支持标准 RSS 2.0 / Atom、Patreon / Substack 私密 Feed，以及以下平台链接或整段分享文案自动解析：
                </p>
                <div className="flex flex-wrap gap-1.5 pt-0.5">
                  {platforms.map((p) => (
                    <span
                      key={p.id}
                      title={p.hint || p.name}
                      className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[10px] ${
                        p.available
                          ? 'border-sh-border bg-sh-tint text-sh-fg'
                          : 'border-sh-accent-border bg-sh-accent-soft text-sh-accent-text'
                      }`}
                    >
                      <span>{p.name}</span>
                      {!p.available && <span className="text-[9px] text-sh-accent">({p.hint || '需安装 yt-dlp'})</span>}
                    </span>
                  ))}
                </div>
              </form>

              {previewErr && (
                <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-3.5 py-2 text-xs text-sh-danger-text">
                  {previewErr}
                </div>
              )}

              {preview && (
                <div className="space-y-4 rounded-2xl border border-sh-border bg-sh-recessed p-4">
                  <div className="flex gap-4">
                    {preview.imageUrl ? (
                      <img
                        src={preview.imageUrl}
                        alt={preview.title}
                        className="h-20 w-20 shrink-0 rounded-xl border border-sh-border object-cover"
                      />
                    ) : (
                      <div className="flex h-20 w-20 shrink-0 items-center justify-center rounded-xl bg-sh-tint text-sh-tertiary">
                        <Radio className="h-8 w-8" />
                      </div>
                    )}
                    <div className="min-w-0 flex-1 space-y-1">
                      <div className="flex items-center gap-2">
                        <div className="truncate text-base font-bold text-sh-heading">{preview.title}</div>
                        {preview.sourceLabel && (
                          <span className="shrink-0 rounded-md border border-sh-accent-border bg-sh-accent-soft px-2 py-0.5 text-[10px] font-medium text-sh-accent-text">
                            {preview.sourceLabel}
                          </span>
                        )}
                      </div>
                      <div className="text-xs text-sh-secondary">
                        {preview.author || '未知主播'} · 共检测到 {preview.episodeCount} 期单集
                      </div>
                      {preview.description && (
                        <p className="line-clamp-2 text-xs text-sh-secondary">{preview.description}</p>
                      )}
                    </div>
                  </div>

                  {preview.episodes.length > 0 && (
                    <div className="space-y-1.5 border-t border-sh-border pt-3">
                      <div className="text-[11px] font-semibold text-sh-secondary">最新单集预览</div>
                      {preview.episodes.map((ep) => (
                        <div
                          key={ep.guid}
                          className="flex items-center justify-between gap-3 rounded-lg bg-sh-tint px-3 py-1.5 text-xs"
                        >
                          <span className="truncate text-sh-fg">{ep.title}</span>
                          <span className="shrink-0 text-[11px] text-sh-tertiary">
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
                      <span className="rounded-xl bg-sh-success-soft px-3 py-1.5 text-xs text-sh-success-text">
                        该播客已在订阅列表中
                      </span>
                    ) : (
                      <button
                        type="button"
                        disabled={submitting}
                        onClick={() => void confirmSubscribePreview()}
                        className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 text-xs font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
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
