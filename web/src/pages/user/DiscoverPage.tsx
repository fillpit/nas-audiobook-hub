import { useEffect, useState } from 'react'
import { CheckCircle2, ChevronRight, Clock, HardDrive, Headphones, Pause, Play, Radio, Rss, Sparkles } from 'lucide-react'
import { api, formatDuration, type Book, type PodcastEpisode } from '../../api/client'
import { BookCard } from '../../components/BookCard'
import { PodcastCover } from '../../components/PodcastCover'
import { useSyncInvalidation } from '../../hooks/useSyncInvalidation'
import { useAuthStore } from '../../stores/useAuthStore'
import { usePlayerStore } from '../../stores/usePlayerStore'
import { canAccessAudiobooks, canAccessPodcasts } from '../../utils/permissions'

function formatEpisodeDate(unixSec: number): string {
  if (!unixSec || unixSec <= 0) return ''
  const d = new Date(unixSec * 1000)
  const now = new Date()
  const startOfDay = (dt: Date) => new Date(dt.getFullYear(), dt.getMonth(), dt.getDate()).getTime()
  const diffDays = Math.round((startOfDay(now) - startOfDay(d)) / 86_400_000)
  if (diffDays === 0) return '今天'
  if (diffDays === 1) return '昨天'
  if (diffDays > 1 && diffDays < 7) return `${diffDays} 天前`
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return d.getFullYear() === now.getFullYear() ? `${mm}/${dd}` : `${d.getFullYear()}/${mm}/${dd}`
}

export function DiscoverPage({
  onOpenBook,
  onOpenPodcast,
  onOpenPodcastEpisode,
  onGoLibrary,
  onGoPodcastInbox,
}: {
  onOpenBook: (bookId: string) => void
  onOpenPodcast?: (podcastId: string) => void
  onOpenPodcastEpisode?: (episodeId: string) => void
  onGoLibrary: () => void
  onGoPodcastInbox?: () => void
}) {
  const user = useAuthStore((s) => s.user)
  const allowBooks = canAccessAudiobooks(user)
  const allowPodcasts = canAccessPodcasts(user)
  const resumeBook = usePlayerStore((s) => s.resumeBook)
  const mode = usePlayerStore((s) => s.mode)
  const currentPodcastEpisode = usePlayerStore((s) => s.currentPodcastEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const playPodcastEpisode = usePlayerStore((s) => s.playPodcastEpisode)
  const playPodcastEpisodeWithAllUnplayed = usePlayerStore((s) => s.playPodcastEpisodeWithAllUnplayed)
  const togglePlay = usePlayerStore((s) => s.togglePlay)
  const setPodcastEpisodeFinished = usePlayerStore((s) => s.setPodcastEpisodeFinished)
  const [inProgress, setInProgress] = useState<Book[]>([])
  const [inProgressPodcasts, setInProgressPodcasts] = useState<PodcastEpisode[]>([])
  const [latestPodcasts, setLatestPodcasts] = useState<PodcastEpisode[]>([])
  const [recent, setRecent] = useState<Book[]>([])
  const [loading, setLoading] = useState(true)
  const [busyEpisodeId, setBusyEpisodeId] = useState<string | null>(null)

  const loadDiscoverBooks = () => {
    if (!allowBooks) {
      setInProgress([])
      setRecent([])
      return Promise.resolve()
    }
    return Promise.all([api.inProgressBooks(8), api.listBooks({ limit: 12, sort: 'recent' })]).then(([pRes, rRes]) => {
      setInProgress(pRes.items || [])
      setRecent(rRes.items || [])
    })
  }

  const loadDiscoverPodcasts = () => {
    if (!allowPodcasts) {
      setInProgressPodcasts([])
      setLatestPodcasts([])
      return Promise.resolve()
    }
    return Promise.all([
      api.inProgressPodcastEpisodes(8).catch(() => ({ items: [] as PodcastEpisode[] })),
      api.latestPodcastEpisodes('unplayed', 0, 16).catch(() => ({ items: [] as PodcastEpisode[], total: 0 })),
    ]).then(([podRes, latestRes]) => {
      const podItems = podRes.items || []
      const inProgressIds = new Set(podItems.map((ep) => ep.id))
      const filteredLatest = (latestRes.items || [])
        .filter((ep) => !inProgressIds.has(ep.id))
        .slice(0, 8)
      setInProgressPodcasts(podItems)
      setLatestPodcasts(filteredLatest)
    })
  }

  const loadDiscover = (silent: boolean) => {
    if (!silent) setLoading(true)
    return Promise.all([loadDiscoverBooks(), loadDiscoverPodcasts()]).finally(() => {
      if (!silent) setLoading(false)
    })
  }

  useEffect(() => {
    void loadDiscover(false)
  }, [allowBooks, allowPodcasts])

  useSyncInvalidation({ scope: 'all' }, (inv) => {
    if (inv.scope === 'book') {
      void loadDiscoverBooks()
    } else if (inv.scope === 'podcast') {
      void loadDiscoverPodcasts()
    } else {
      void loadDiscover(true)
    }
  })

  const handleMarkPodcastFinished = async (ep: PodcastEpisode) => {
    if (busyEpisodeId === ep.id) return
    setBusyEpisodeId(ep.id)
    try {
      const res = await setPodcastEpisodeFinished(ep, true)
      if (!res.skipped) {
        setInProgressPodcasts((prev) => prev.filter((item) => item.id !== ep.id))
        setLatestPodcasts((prev) => prev.filter((item) => item.id !== ep.id))
      }
    } finally {
      setBusyEpisodeId((cur) => (cur === ep.id ? null : cur))
    }
  }

  const renderPodcastFinishButton = (ep: PodcastEpisode) => (
    <button
      type="button"
      disabled={busyEpisodeId === ep.id}
      onClick={() => void handleMarkPodcastFinished(ep)}
      title="标记为已听完"
      aria-label="标记为已听完"
      className="flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-full border border-sh-border bg-sh-tint text-sh-secondary transition hover:border-sh-success-border hover:bg-sh-success-soft hover:text-sh-success-text disabled:opacity-50"
    >
      <CheckCircle2 className="h-4 w-4" />
    </button>
  )

  const renderPodcastPlayButton = (
    isPlaying: boolean,
    isCurrent: boolean,
    onStartPlay: () => void,
  ) => (
    <button
      type="button"
      onClick={() => {
        if (isCurrent) {
          void togglePlay()
        } else {
          onStartPlay()
        }
      }}
      title={isPlaying ? '暂停' : '播放'}
      className="flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-full bg-sh-accent text-sh-on-accent shadow hover:bg-sh-accent-hover"
    >
      {isPlaying ? (
        <Pause className="h-4 w-4 fill-current" />
      ) : (
        <Play className="ml-0.5 h-4 w-4 fill-current" />
      )}
    </button>
  )

  return (
    <div className="space-y-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-sh-heading">有声书房</h2>
          <p className="mt-1 text-sm text-sh-secondary">自动整理喜马拉雅 / 蜻蜓FM / 懒人听书资源与播客归档，多端断点续听</p>
        </div>
        {allowBooks && (
          <button
            type="button"
            onClick={onGoLibrary}
            className="cursor-pointer rounded-xl border border-sh-border bg-sh-tint px-4 py-2 text-xs font-medium text-sh-fg hover:bg-sh-tint-hover"
          >
            查看全部书架
          </button>
        )}
      </div>

      {loading && <div className="py-12 text-center text-sm text-sh-tertiary">正在加载书架...</div>}

      {!loading && inProgress.length > 0 && (
        <section>
          <div className="mb-3 flex items-center gap-2 text-sm font-semibold text-sh-accent-text">
            <Clock className="h-4 w-4" />
            <span>继续收听 · 有声书</span>
          </div>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
            {inProgress.map((b) => (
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

      {!loading && inProgressPodcasts.length > 0 && (
        <section>
          <div className="mb-3 flex items-center gap-2 text-sm font-semibold text-sh-accent-text">
            <Radio className="h-4 w-4" />
            <span>继续收听 · 播客</span>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
            {inProgressPodcasts.map((ep) => {
              const pct = ep.progress ? Math.round((ep.progress.progressRatio || 0) * 100) : 0
              const isCurrent = mode === 'podcast' && currentPodcastEpisode?.id === ep.id
              const isPlaying = isCurrent && playing
              return (
                <div
                  key={ep.id}
                  className={`group flex items-center gap-3 rounded-2xl border p-3 transition ${
                    isCurrent
                      ? 'border-sh-accent-border bg-sh-accent-soft'
                      : 'border-sh-border bg-sh-surface hover:border-sh-accent-border hover:bg-sh-surface-hover'
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => onOpenPodcast?.(ep.podcastId)}
                    className="shrink-0 cursor-pointer"
                  >
                    <PodcastCover
                      podcastId={ep.podcastId}
                      title={ep.podcastTitle || ep.title}
                      coverArtId={ep.podcastCoverArtId}
                      size={128}
                      className="h-14 w-14 rounded-xl border border-sh-border object-cover"
                    />
                  </button>
                  <div className="min-w-0 flex-1">
                    <button
                      type="button"
                      onClick={() => onOpenPodcast?.(ep.podcastId)}
                      className="block max-w-full cursor-pointer truncate text-left text-[11px] font-medium text-sh-accent-text hover:underline"
                    >
                      {ep.podcastTitle || '播客节目'}
                    </button>
                    <button
                      type="button"
                      onClick={() => onOpenPodcastEpisode?.(ep.id)}
                      className="block max-w-full cursor-pointer truncate text-left text-xs font-semibold text-sh-heading hover:text-sh-accent-text"
                    >
                      {ep.title}
                    </button>
                    <div className="mt-1 flex items-center gap-2 text-[11px] text-sh-tertiary">
                      <span>已播 {formatDuration(ep.progress?.positionSec || 0)}</span>
                      {pct > 0 && <span>· {pct}%</span>}
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    {renderPodcastFinishButton(ep)}
                    {renderPodcastPlayButton(isPlaying, isCurrent, () =>
                      void playPodcastEpisode(null, ep, undefined, inProgressPodcasts, {
                        kind: 'context',
                        label: '继续收听 · 播客',
                      }),
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        </section>
      )}

      {!loading && latestPodcasts.length > 0 && (
        <section>
          <div className="mb-3 flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-sm font-semibold text-sh-fg">
              <Rss className="h-4 w-4 text-sh-accent" />
              <span>最新播客单集</span>
            </div>
            {onGoPodcastInbox && (
              <button
                type="button"
                onClick={onGoPodcastInbox}
                className="flex cursor-pointer items-center gap-0.5 text-xs text-sh-secondary transition hover:text-sh-accent-text"
              >
                <span>查看全部</span>
                <ChevronRight className="h-3.5 w-3.5" />
              </button>
            )}
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
            {latestPodcasts.map((ep) => {
              const isCurrent = mode === 'podcast' && currentPodcastEpisode?.id === ep.id
              const isPlaying = isCurrent && playing
              const dateText = formatEpisodeDate(ep.publishedAt)
              return (
                <div
                  key={ep.id}
                  className={`group flex flex-col justify-between gap-3 rounded-2xl border p-3 transition ${
                    isCurrent
                      ? 'border-sh-accent-border bg-sh-accent-soft'
                      : 'border-sh-border bg-sh-surface hover:border-sh-accent-border hover:bg-sh-surface-hover'
                  }`}
                >
                  <div className="flex items-start gap-3">
                    <button
                      type="button"
                      onClick={() => onOpenPodcast?.(ep.podcastId)}
                      className="shrink-0 cursor-pointer"
                    >
                      <PodcastCover
                        podcastId={ep.podcastId}
                        title={ep.podcastTitle || ep.title}
                        coverArtId={ep.podcastCoverArtId}
                        size={128}
                        className="h-14 w-14 rounded-xl border border-sh-border object-cover"
                      />
                    </button>
                    <div className="min-w-0 flex-1">
                      <button
                        type="button"
                        onClick={() => onOpenPodcast?.(ep.podcastId)}
                        className="block max-w-full cursor-pointer truncate text-left text-[11px] font-medium text-sh-accent-text hover:underline"
                      >
                        {ep.podcastTitle || '播客节目'}
                      </button>
                      <button
                        type="button"
                        onClick={() => onOpenPodcastEpisode?.(ep.id)}
                        className="mt-0.5 line-clamp-2 cursor-pointer text-left text-xs font-semibold leading-snug text-sh-heading hover:text-sh-accent-text"
                      >
                        {ep.title}
                      </button>
                    </div>
                  </div>

                  <div className="flex items-center justify-between gap-2">
                    <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-[11px] text-sh-tertiary">
                      {dateText && <span>{dateText}</span>}
                      {dateText && ep.duration > 0 && <span>·</span>}
                      {ep.duration > 0 && <span>{formatDuration(ep.duration)}</span>}
                      {ep.aiSummaryStatus === 'completed' ? (
                        <span className="inline-flex items-center rounded bg-sh-accent-soft px-1.5 py-0.5 text-[10px] font-medium text-sh-accent-text">
                          AI 摘要
                        </span>
                      ) : ep.aiTranscriptStatus === 'completed' ? (
                        <span className="inline-flex items-center rounded bg-sh-info-soft px-1.5 py-0.5 text-[10px] font-medium text-sh-info-text">
                          已转写
                        </span>
                      ) : null}
                      {ep.downloadStatus === 'downloaded' && (
                        <span
                          title="NAS已归档"
                          className="inline-flex items-center text-sh-success-text"
                        >
                          <HardDrive className="h-3 w-3" />
                        </span>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-1.5">
                      {renderPodcastFinishButton(ep)}
                      {renderPodcastPlayButton(isPlaying, isCurrent, () =>
                        void playPodcastEpisodeWithAllUnplayed(ep, latestPodcasts, '最新未听单集'),
                      )}
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
        </section>
      )}

      {!loading && allowBooks && (
        <section>
          <div className="mb-3 flex items-center gap-2 text-sm font-semibold text-sh-fg">
            <Sparkles className="h-4 w-4 text-sh-accent" />
            <span>最近入库</span>
          </div>
          {recent.length === 0 ? (
            <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-sh-border bg-sh-surface-soft py-16 text-center">
              <Headphones className="mb-3 h-10 w-10 text-sh-tertiary" />
              <div className="text-sm font-medium text-sh-fg">书库暂时为空</div>
              <p className="mt-1 text-xs text-sh-tertiary">
                把有声书文件夹放入下载监控目录，或前往「整理刮削中心」一键入库
              </p>
            </div>
          ) : (
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
              {recent.map((b) => (
                <BookCard
                  key={b.id}
                  book={b}
                  onOpen={(bk) => onOpenBook(bk.id)}
                  onResume={(bk) => void resumeBook(bk)}
                />
              ))}
            </div>
          )}
        </section>
      )}
    </div>
  )
}
