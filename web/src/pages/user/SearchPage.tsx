import { useEffect, useRef, useState } from 'react'
import { CheckCircle2, Headphones, Mic2, Pause, Play, Radio, Search, Sparkles, User } from 'lucide-react'
import { api, formatDuration, type GlobalSearchResult, type PodcastEpisode } from '../../api/client'
import { BookCard } from '../../components/BookCard'
import { PodcastCover } from '../../components/PodcastCover'
import { QueueToggleButton } from '../../components/QueueToggleButton'
import type { SearchTab } from '../../hooks/useRoute'
import { usePlayerStore } from '../../stores/usePlayerStore'

interface SearchPageProps {
  query: string
  tab: SearchTab
  allowBooks: boolean
  allowPodcasts: boolean
  onTabChange: (tab: SearchTab) => void
  onSearch: (query: string) => void
  onOpenBook: (bookId: string) => void
  onOpenPodcast: (podcastId: string) => void
  onOpenPodcastEpisode: (episodeId: string) => void
  onSelectAuthor: (author: string) => void
  onSelectNarrator: (narrator: string) => void
}

export function SearchPage({
  query,
  tab,
  allowBooks,
  allowPodcasts,
  onTabChange,
  onSearch,
  onOpenBook,
  onOpenPodcast,
  onOpenPodcastEpisode,
  onSelectAuthor,
  onSelectNarrator,
}: SearchPageProps) {
  const resumeBook = usePlayerStore((s) => s.resumeBook)
  const mode = usePlayerStore((s) => s.mode)
  const currentPodcastEpisode = usePlayerStore((s) => s.currentPodcastEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const playPodcastEpisode = usePlayerStore((s) => s.playPodcastEpisode)
  const togglePlay = usePlayerStore((s) => s.togglePlay)

  const [inputDraft, setInputDraft] = useState(query)
  const [data, setData] = useState<GlobalSearchResult | null>(null)
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState('')
  const reqSeqRef = useRef(0)

  useEffect(() => {
    setInputDraft(query)
  }, [query])

  useEffect(() => {
    const trimmed = query.trim()
    if (!trimmed) {
      setData(null)
      setLoading(false)
      setErr('')
      return
    }

    const seq = ++reqSeqRef.current
    setLoading(true)
    setErr('')

    const opts =
      tab === 'books'
        ? { booksLimit: 50, podcastsLimit: 1, episodesLimit: 1 }
        : tab === 'podcasts'
          ? { booksLimit: 1, podcastsLimit: 50, episodesLimit: 1 }
          : tab === 'episodes'
            ? { booksLimit: 1, podcastsLimit: 1, episodesLimit: 50 }
            : { booksLimit: 12, podcastsLimit: 12, episodesLimit: 20 }

    api
      .globalSearch(trimmed, opts)
      .then((res) => {
        if (seq !== reqSeqRef.current) return
        setData(res)
      })
      .catch((e) => {
        if (seq !== reqSeqRef.current) return
        setErr(e instanceof Error ? e.message : '搜索失败')
      })
      .finally(() => {
        if (seq === reqSeqRef.current) setLoading(false)
      })
  }, [query, tab])

  const tabs: { id: SearchTab; label: string; count?: number }[] = [{ id: 'all', label: '全部' }]
  if (allowBooks) tabs.push({ id: 'books', label: '有声书', count: data?.booksTotal })
  if (allowPodcasts) {
    tabs.push({ id: 'podcasts', label: '播客节目', count: data?.podcastsTotal })
    tabs.push({ id: 'episodes', label: '播客单集', count: data?.podcastEpisodesTotal })
  }

  const trimmedQuery = query.trim()
  const totalHits =
    (data?.booksTotal ?? 0) +
    (data?.podcastsTotal ?? 0) +
    (data?.podcastEpisodesTotal ?? 0) +
    (data?.authors?.length ?? 0) +
    (data?.narrators?.length ?? 0)

  const handlePlayEpisode = (ep: PodcastEpisode) => {
    if (mode === 'podcast' && currentPodcastEpisode?.id === ep.id) {
      void togglePlay()
      return
    }
    void playPodcastEpisode(null, ep, undefined, data?.podcastEpisodes || [ep], {
      kind: 'context',
      label: `搜索：${trimmedQuery}`,
    })
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-sh-heading">全局搜索</h2>
          <p className="mt-1 text-xs text-sh-secondary">
            {trimmedQuery
              ? `关键词「${trimmedQuery}」${data ? ` · 共找到 ${totalHits} 项相关结果` : ''}`
              : '一次搜索有声书、作者、演播主播、播客节目与单集摘要'}
          </p>
        </div>

        <form
          onSubmit={(e) => {
            e.preventDefault()
            onSearch(inputDraft.trim())
          }}
          className="flex items-center gap-2"
        >
          <div className="relative">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-sh-tertiary" />
            <input
              value={inputDraft}
              onChange={(e) => setInputDraft(e.target.value)}
              placeholder="输入关键词..."
              className="w-56 rounded-xl border border-sh-border bg-sh-surface py-2 pl-9 pr-3 text-xs text-sh-fg placeholder:text-sh-tertiary sm:w-72"
            />
          </div>
          <button
            type="submit"
            className="cursor-pointer rounded-xl bg-sh-accent px-4 py-2 text-xs font-semibold text-sh-on-accent transition hover:bg-sh-accent-hover"
          >
            搜索
          </button>
        </form>
      </div>

      {trimmedQuery && (
        <div className="flex flex-wrap gap-2 text-xs">
          {tabs.map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => onTabChange(t.id)}
              className={`cursor-pointer rounded-xl px-3.5 py-1.5 font-medium transition ${
                tab === t.id
                  ? 'border border-sh-accent-border bg-sh-accent-soft text-sh-accent-text'
                  : 'border border-transparent bg-sh-tint text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading'
              }`}
            >
              {t.label}
              {typeof t.count === 'number' && (
                <span className="ml-1.5 opacity-80 tabular-nums">{t.count}</span>
              )}
            </button>
          ))}
        </div>
      )}

      {err && (
        <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-4 py-3 text-xs text-sh-danger-text">
          {err}
        </div>
      )}

      {!trimmedQuery ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-sh-border bg-sh-surface-soft py-20 text-center">
          <Search className="mb-3 h-10 w-10 text-sh-tertiary" />
          <div className="text-sm font-medium text-sh-heading">输入关键词开始搜索</div>
          <div className="mt-1 text-xs text-sh-secondary">支持按 <kbd className="rounded border border-sh-border bg-sh-surface px-1.5 py-0.5 font-mono text-[10px]">⌘K</kbd> 或 <kbd className="rounded border border-sh-border bg-sh-surface px-1.5 py-0.5 font-mono text-[10px]">/</kbd> 快速聚焦顶部搜索框</div>
        </div>
      ) : loading ? (
        <div className="py-16 text-center text-xs text-sh-secondary">正在搜索...</div>
      ) : data && totalHits === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-sh-border bg-sh-surface-soft py-20 text-center">
          <Headphones className="mb-3 h-10 w-10 text-sh-tertiary" />
          <div className="text-sm font-medium text-sh-heading">未找到与「{trimmedQuery}」匹配的内容</div>
          <div className="mt-1 text-xs text-sh-secondary">试试更短的关键词，或切换不同分类</div>
        </div>
      ) : data ? (
        <div className="space-y-8">
          {/* Authors & Narrators */}
          {tab === 'all' && allowBooks && (data.authors.length > 0 || data.narrators.length > 0) && (
            <section className="space-y-3">
              <h3 className="text-sm font-semibold text-sh-heading">作者与演播主播</h3>
              <div className="flex flex-wrap gap-2">
                {data.authors.map((a) => (
                  <button
                    key={`author:${a.name}`}
                    type="button"
                    onClick={() => onSelectAuthor(a.name)}
                    className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-sh-border bg-sh-surface px-3 py-1.5 text-xs text-sh-fg transition hover:border-sh-accent-border hover:bg-sh-surface-hover"
                  >
                    <User className="h-3.5 w-3.5 text-sh-accent" />
                    <span>{a.name}</span>
                    <span className="text-[11px] text-sh-tertiary">{a.bookCount} 本</span>
                  </button>
                ))}
                {data.narrators.map((n) => (
                  <button
                    key={`narrator:${n.name}`}
                    type="button"
                    onClick={() => onSelectNarrator(n.name)}
                    className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-sh-border bg-sh-surface px-3 py-1.5 text-xs text-sh-fg transition hover:border-sh-accent-border hover:bg-sh-surface-hover"
                  >
                    <Mic2 className="h-3.5 w-3.5 text-sh-info-text" />
                    <span>{n.name}</span>
                    <span className="text-[11px] text-sh-tertiary">{n.bookCount} 本</span>
                  </button>
                ))}
              </div>
            </section>
          )}

          {/* Books */}
          {allowBooks && (tab === 'all' || tab === 'books') && data.books.length > 0 && (
            <section className="space-y-3">
              <div className="flex items-center justify-between">
                <h3 className="text-sm font-semibold text-sh-heading">
                  有声书 <span className="ml-1 text-xs font-normal text-sh-secondary">{data.booksTotal}</span>
                </h3>
                {tab === 'all' && data.booksTotal > data.books.length && (
                  <button
                    type="button"
                    onClick={() => onTabChange('books')}
                    className="cursor-pointer text-xs text-sh-accent-text hover:underline"
                  >
                    查看全部 {data.booksTotal} 本
                  </button>
                )}
              </div>
              <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
                {data.books.map((b) => (
                  <BookCard
                    key={b.id}
                    book={b}
                    onOpen={(bk) => onOpenBook(bk.id)}
                    onResume={(bk) => void resumeBook(bk)}
                  />
                ))}
              </div>
            </section>
          )}

          {/* Podcasts */}
          {allowPodcasts && (tab === 'all' || tab === 'podcasts') && data.podcasts.length > 0 && (
            <section className="space-y-3">
              <div className="flex items-center justify-between">
                <h3 className="text-sm font-semibold text-sh-heading">
                  播客节目 <span className="ml-1 text-xs font-normal text-sh-secondary">{data.podcastsTotal}</span>
                </h3>
                {tab === 'all' && data.podcastsTotal > data.podcasts.length && (
                  <button
                    type="button"
                    onClick={() => onTabChange('podcasts')}
                    className="cursor-pointer text-xs text-sh-accent-text hover:underline"
                  >
                    查看全部 {data.podcastsTotal} 档
                  </button>
                )}
              </div>
              <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
                {data.podcasts.map((pod) => (
                  <button
                    key={pod.id}
                    type="button"
                    onClick={() => onOpenPodcast(pod.id)}
                    className="group flex cursor-pointer flex-col overflow-hidden rounded-2xl border border-sh-border bg-sh-surface text-left transition hover:border-sh-accent-border hover:bg-sh-surface-hover"
                  >
                    <PodcastCover
                      podcastId={pod.id}
                      title={pod.title}
                      coverArtId={pod.coverArtId}
                      size={320}
                      className="aspect-square w-full object-cover"
                    />
                    <div className="p-3">
                      <div className="truncate text-sm font-semibold text-sh-heading group-hover:text-sh-accent-text">
                        {pod.title}
                      </div>
                      <div className="mt-1 truncate text-xs text-sh-secondary">
                        {pod.author || '未知主播'} · {pod.episodeCount} 期
                      </div>
                    </div>
                  </button>
                ))}
              </div>
            </section>
          )}

          {/* Podcast Episodes */}
          {allowPodcasts && (tab === 'all' || tab === 'episodes') && data.podcastEpisodes.length > 0 && (
            <section className="space-y-3">
              <div className="flex items-center justify-between">
                <h3 className="text-sm font-semibold text-sh-heading">
                  播客单集 <span className="ml-1 text-xs font-normal text-sh-secondary">{data.podcastEpisodesTotal}</span>
                </h3>
                {tab === 'all' && data.podcastEpisodesTotal > data.podcastEpisodes.length && (
                  <button
                    type="button"
                    onClick={() => onTabChange('episodes')}
                    className="cursor-pointer text-xs text-sh-accent-text hover:underline"
                  >
                    查看更多单集
                  </button>
                )}
              </div>
              <div className="divide-y divide-sh-border-subtle overflow-hidden rounded-2xl border border-sh-border bg-sh-surface">
                {data.podcastEpisodes.map((ep) => {
                  const isActive = mode === 'podcast' && currentPodcastEpisode?.id === ep.id
                  const isFin = ep.progress?.isFinished ?? false
                  return (
                    <div
                      key={ep.id}
                      className="flex items-center gap-3 px-4 py-3 transition hover:bg-sh-surface-hover"
                    >
                      <button
                        type="button"
                        onClick={() => handlePlayEpisode(ep)}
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

                      <PodcastCover
                        podcastId={ep.podcastId}
                        title={ep.podcastTitle || ep.title}
                        coverArtId={ep.podcastCoverArtId}
                        size={128}
                        className="h-11 w-11 shrink-0 rounded-lg border border-sh-border object-cover"
                      />

                      <div className="min-w-0 flex-1">
                        <button
                          type="button"
                          onClick={() => onOpenPodcastEpisode(ep.id)}
                          className="block max-w-full cursor-pointer truncate text-left text-sm font-medium text-sh-heading hover:text-sh-accent-text"
                        >
                          {ep.title}
                        </button>
                        <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-sh-secondary">
                          <button
                            type="button"
                            onClick={() => onOpenPodcast(ep.podcastId)}
                            className="inline-flex cursor-pointer items-center gap-1 hover:text-sh-accent-text"
                          >
                            <Radio className="h-3 w-3" />
                            <span>{ep.podcastTitle || '播客节目'}</span>
                          </button>
                          {ep.duration > 0 && <span className="tabular-nums">· {formatDuration(ep.duration)}</span>}
                          {isFin && (
                            <span className="inline-flex items-center gap-0.5 text-sh-success-text">
                              <CheckCircle2 className="h-3 w-3" /> 已听完
                            </span>
                          )}
                          {(ep.aiSummaryStatus === 'completed' || ep.aiTranscriptStatus === 'completed') && (
                            <span className="inline-flex items-center gap-0.5 rounded border border-sh-accent-border bg-sh-accent-soft px-1.5 py-0.5 text-[10px] text-sh-accent-text">
                              <Sparkles className="h-2.5 w-2.5" /> AI
                            </span>
                          )}
                        </div>
                      </div>

                      <QueueToggleButton episodeId={ep.id} compact />
                    </div>
                  )
                })}
              </div>
            </section>
          )}
        </div>
      ) : null}
    </div>
  )
}
