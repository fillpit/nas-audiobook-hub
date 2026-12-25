import { useEffect, useMemo, useState } from 'react'
import {
  BarChart3,
  BookOpen,
  Calendar,
  CheckCircle2,
  Clock,
  Flame,
  Mic2,
  Radio,
  User,
} from 'lucide-react'
import {
  api,
  formatTotalHours,
  type ListeningHistoryItem,
  type ListeningStatsOverview,
} from '../../api/client'
import { BookCover } from '../../components/BookCover'
import { Pagination } from '../../components/Pagination'
import { PodcastCover } from '../../components/PodcastCover'
import type { StatsRange } from '../../hooks/useRoute'

const RANGES: { id: StatsRange; label: string }[] = [
  { id: '7d', label: '近 7 天' },
  { id: '30d', label: '近 30 天' },
  { id: '90d', label: '近 90 天' },
  { id: 'year', label: '今年' },
  { id: 'all', label: '全部' },
]

function formatDurationCompact(sec: number): string {
  if (!sec || sec <= 0) return '0 分钟'
  if (sec < 60) return `${sec} 秒`
  const hours = Math.floor(sec / 3600)
  const mins = Math.round((sec % 3600) / 60)
  if (hours === 0) return `${mins} 分钟`
  if (mins === 0) return `${hours} 小时`
  return `${hours} 小时 ${mins} 分钟`
}

export function StatsPage({
  range,
  allowBooks,
  allowPodcasts,
  onRangeChange,
  onOpenBook,
  onOpenPodcast,
  onOpenPodcastEpisode,
  onSelectAuthor,
  onSelectNarrator,
}: {
  range: StatsRange
  allowBooks: boolean
  allowPodcasts: boolean
  onRangeChange: (next: StatsRange) => void
  onOpenBook: (bookId: string) => void
  onOpenPodcast: (podcastId: string) => void
  onOpenPodcastEpisode: (episodeId: string) => void
  onSelectAuthor: (author: string) => void
  onSelectNarrator: (narrator: string) => void
}) {
  const [stats, setStats] = useState<ListeningStatsOverview | null>(null)
  const [loading, setLoading] = useState(true)
  const [err, setErr] = useState('')

  const [historyFilter, setHistoryFilter] = useState<'all' | 'book' | 'podcast'>('all')
  const [historyPage, setHistoryPage] = useState(1)
  const historyPageSize = 15
  const [historyItems, setHistoryItems] = useState<ListeningHistoryItem[]>([])
  const [historyTotal, setHistoryTotal] = useState(0)
  const [historyLoading, setHistoryLoading] = useState(true)

  useEffect(() => {
    let alive = true
    setLoading(true)
    setErr('')
    api
      .getListeningStats(range)
      .then((res) => {
        if (alive) setStats(res)
      })
      .catch((e) => {
        if (alive) setErr(e instanceof Error ? e.message : '加载收听统计失败')
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [range])

  useEffect(() => {
    let alive = true
    setHistoryLoading(true)
    api
      .listListeningHistory({
        mediaType: historyFilter,
        offset: (historyPage - 1) * historyPageSize,
        limit: historyPageSize,
      })
      .then((res) => {
        if (!alive) return
        setHistoryItems(res.items || [])
        setHistoryTotal(res.total || 0)
      })
      .finally(() => {
        if (alive) setHistoryLoading(false)
      })
    return () => {
      alive = false
    }
  }, [historyFilter, historyPage])

  const maxDailySec = useMemo(() => {
    if (!stats?.dailyTrend.length) return 1
    return Math.max(1, ...stats.dailyTrend.map((d) => d.totalSec))
  }, [stats?.dailyTrend])

  const maxHourlySec = useMemo(() => {
    if (!stats?.hourlyDistribution.length) return 1
    return Math.max(1, ...stats.hourlyDistribution.map((h) => h.totalSec))
  }, [stats?.hourlyDistribution])

  const peakHour = useMemo(() => {
    if (!stats?.hourlyDistribution.length) return null
    let best = stats.hourlyDistribution[0]
    for (const h of stats.hourlyDistribution) {
      if (h.totalSec > best.totalSec) best = h
    }
    return best.totalSec > 0 ? best : null
  }, [stats?.hourlyDistribution])

  const bookRatio =
    stats && stats.summary.totalSec > 0
      ? Math.round((stats.summary.bookSec / stats.summary.totalSec) * 100)
      : 0
  const podRatio = stats && stats.summary.totalSec > 0 ? 100 - bookRatio : 0

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-sh-heading">收听统计</h2>
          <p className="mt-1 text-xs text-sh-secondary">
            自动汇总 Web 与 Audiobookshelf 客户端的有声书与播客收听记录
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-1.5 rounded-xl border border-sh-border bg-sh-recessed p-1">
          {RANGES.map((r) => (
            <button
              key={r.id}
              type="button"
              onClick={() => onRangeChange(r.id)}
              className={`cursor-pointer rounded-lg px-3 py-1.5 text-xs font-medium transition ${
                range === r.id
                  ? 'border border-sh-accent-border bg-sh-surface text-sh-accent-text shadow-xs'
                  : 'border border-transparent text-sh-secondary hover:bg-sh-tint hover:text-sh-heading'
              }`}
            >
              {r.label}
            </button>
          ))}
        </div>
      </div>

      {err && (
        <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-4 py-3 text-xs text-sh-danger-text">
          {err}
        </div>
      )}

      {loading ? (
        <div className="py-16 text-center text-xs text-sh-secondary">正在汇总收听数据...</div>
      ) : stats ? (
        <>
          {/* Summary KPI Cards */}
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-3">
              <div className="flex items-center justify-between text-xs text-sh-secondary">
                <span>总收听时长</span>
                <Clock className="h-4 w-4 text-sh-accent" />
              </div>
              <div className="text-2xl font-bold text-sh-heading tabular-nums">
                {formatDurationCompact(stats.summary.totalSec)}
              </div>
              {stats.summary.totalSec > 0 && allowBooks && allowPodcasts && (
                <div className="space-y-1.5">
                  <div className="flex h-2 w-full overflow-hidden rounded-full bg-sh-tint">
                    <div className="h-full bg-sh-accent" style={{ width: `${bookRatio}%` }} />
                    <div className="h-full bg-sky-500" style={{ width: `${podRatio}%` }} />
                  </div>
                  <div className="flex justify-between text-[11px] text-sh-secondary tabular-nums">
                    <span>有声书 {bookRatio}%</span>
                    <span>播客 {podRatio}%</span>
                  </div>
                </div>
              )}
            </div>

            <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-2">
              <div className="flex items-center justify-between text-xs text-sh-secondary">
                <span>活跃天数</span>
                <Calendar className="h-4 w-4 text-sh-info-text" />
              </div>
              <div className="text-2xl font-bold text-sh-heading tabular-nums">
                {stats.summary.activeDays} <span className="text-sm font-normal text-sh-secondary">天</span>
              </div>
              <div className="text-[11px] text-sh-secondary">
                活跃日均 {formatDurationCompact(stats.summary.avgDailySec)} · 共 {stats.summary.sessionCount} 次会话
              </div>
            </div>

            <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-2">
              <div className="flex items-center justify-between text-xs text-sh-secondary">
                <span>连续收听</span>
                <Flame className="h-4 w-4 text-sh-accent" />
              </div>
              <div className="text-2xl font-bold text-sh-heading tabular-nums">
                {stats.summary.currentStreakDays} <span className="text-sm font-normal text-sh-secondary">天</span>
              </div>
              <div className="text-[11px] text-sh-secondary">
                历史最长连续 {stats.summary.longestStreakDays} 天
              </div>
            </div>

            <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-2">
              <div className="flex items-center justify-between text-xs text-sh-secondary">
                <span>累计听完</span>
                <CheckCircle2 className="h-4 w-4 text-sh-success-text" />
              </div>
              <div className="flex items-baseline gap-4">
                {allowBooks && (
                  <div className="text-2xl font-bold text-sh-heading tabular-nums">
                    {stats.summary.booksFinishedTotal} <span className="text-xs font-normal text-sh-secondary">本书</span>
                  </div>
                )}
                {allowPodcasts && (
                  <div className="text-2xl font-bold text-sh-heading tabular-nums">
                    {stats.summary.podcastEpisodesFinishedTotal} <span className="text-xs font-normal text-sh-secondary">期播客</span>
                  </div>
                )}
              </div>
              <div className="text-[11px] text-sh-secondary">跨全部时间累计完播作品</div>
            </div>
          </div>

          {/* Charts */}
          <div className="grid grid-cols-1 gap-5 lg:grid-cols-3">
            {/* Daily stacked bar chart */}
            <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 lg:col-span-2">
              <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-sm font-semibold text-sh-heading">
                  <BarChart3 className="h-4 w-4 text-sh-accent" />
                  <span>每日收听趋势</span>
                </div>
                <div className="flex items-center gap-3 text-[11px] text-sh-secondary">
                  {allowBooks && (
                    <span className="inline-flex items-center gap-1">
                      <span className="h-2.5 w-2.5 rounded-sm bg-sh-accent" /> 有声书
                    </span>
                  )}
                  {allowPodcasts && (
                    <span className="inline-flex items-center gap-1">
                      <span className="h-2.5 w-2.5 rounded-sm bg-sky-500" /> 播客
                    </span>
                  )}
                </div>
              </div>

              {stats.dailyTrend.length === 0 ? (
                <div className="flex h-44 items-center justify-center text-xs text-sh-tertiary">
                  该时间段暂无收听记录
                </div>
              ) : (
                <div className="space-y-2">
                  <div className="flex h-44 items-end gap-1 border-b border-sh-border pb-1">
                    {stats.dailyTrend.map((d) => {
                      const pct = d.totalSec > 0 ? Math.max(4, Math.round((d.totalSec / maxDailySec) * 100)) : 0
                      const bookPart = d.totalSec > 0 ? (d.bookSec / d.totalSec) * 100 : 0
                      const podPart = d.totalSec > 0 ? 100 - bookPart : 0
                      return (
                        <div
                          key={d.date}
                          title={`${d.date}\n总计：${formatDurationCompact(d.totalSec)}\n有声书：${formatDurationCompact(d.bookSec)}\n播客：${formatDurationCompact(d.podcastSec)}`}
                          className="group flex h-full flex-1 flex-col justify-end"
                        >
                          {d.totalSec > 0 ? (
                            <div
                              className="flex w-full flex-col overflow-hidden rounded-t-sm transition group-hover:opacity-85"
                              style={{ height: `${pct}%` }}
                            >
                              {podPart > 0 && (
                                <div className="w-full bg-sky-500" style={{ height: `${podPart}%` }} />
                              )}
                              {bookPart > 0 && (
                                <div className="w-full bg-sh-accent" style={{ height: `${bookPart}%` }} />
                              )}
                            </div>
                          ) : (
                            <div className="h-0.5 w-full rounded bg-sh-tint" />
                          )}
                        </div>
                      )
                    })}
                  </div>
                  <div className="flex justify-between text-[10px] text-sh-tertiary tabular-nums">
                    <span>{stats.dailyTrend[0]?.date.slice(5)}</span>
                    {stats.dailyTrend.length > 2 && (
                      <span>{stats.dailyTrend[Math.floor(stats.dailyTrend.length / 2)]?.date.slice(5)}</span>
                    )}
                    <span>{stats.dailyTrend[stats.dailyTrend.length - 1]?.date.slice(5)}</span>
                  </div>
                </div>
              )}
            </div>

            {/* Hourly distribution */}
            <div className="rounded-2xl border border-sh-border bg-sh-surface p-5">
              <div className="mb-4 flex items-center justify-between">
                <span className="text-sm font-semibold text-sh-heading">24 小时活跃分布</span>
                {peakHour && (
                  <span className="text-[11px] text-sh-accent-text tabular-nums">
                    高峰 {String(peakHour.hour).padStart(2, '0')}:00
                  </span>
                )}
              </div>
              <div className="flex h-44 items-end gap-0.5 border-b border-sh-border pb-1">
                {stats.hourlyDistribution.map((h) => {
                  const pct = h.totalSec > 0 ? Math.max(5, Math.round((h.totalSec / maxHourlySec) * 100)) : 0
                  const isPeak = peakHour?.hour === h.hour
                  return (
                    <div
                      key={h.hour}
                      title={`${String(h.hour).padStart(2, '0')}:00 - ${String(h.hour).padStart(2, '0')}:59 · ${formatDurationCompact(h.totalSec)}`}
                      className="flex h-full flex-1 flex-col justify-end"
                    >
                      <div
                        className={`w-full rounded-t-xs ${
                          h.totalSec === 0
                            ? 'h-0.5 bg-sh-tint'
                            : isPeak
                              ? 'bg-sh-accent'
                              : 'bg-sh-accent-border'
                        }`}
                        style={h.totalSec > 0 ? { height: `${pct}%` } : undefined}
                      />
                    </div>
                  )
                })}
              </div>
              <div className="mt-2 flex justify-between text-[10px] text-sh-tertiary tabular-nums">
                <span>00时</span>
                <span>06时</span>
                <span>12时</span>
                <span>18时</span>
                <span>23时</span>
              </div>
            </div>
          </div>

          {/* Top Lists */}
          <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
            {allowBooks && (
              <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-4">
                <div className="flex items-center gap-2 text-sm font-semibold text-sh-heading">
                  <BookOpen className="h-4 w-4 text-sh-accent" />
                  <span>常听有声书</span>
                </div>
                {stats.topBooks.length === 0 ? (
                  <div className="py-6 text-center text-xs text-sh-tertiary">暂无有声书收听记录</div>
                ) : (
                  <div className="space-y-2.5">
                    {stats.topBooks.map((b, i) => (
                      <button
                        key={b.bookId}
                        type="button"
                        onClick={() => onOpenBook(b.bookId)}
                        className="flex w-full cursor-pointer items-center gap-3 rounded-xl p-2 text-left transition hover:bg-sh-surface-hover"
                      >
                        <span className="w-5 text-center text-xs font-bold text-sh-tertiary tabular-nums">
                          {i + 1}
                        </span>
                        <BookCover
                          bookId={b.bookId}
                          title={b.title}
                          coverArtId={b.coverArtId}
                          size={96}
                          className="h-10 w-10 shrink-0 rounded-lg object-cover"
                        />
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-xs font-semibold text-sh-heading">{b.title}</div>
                          <div className="truncate text-[11px] text-sh-secondary">
                            {b.narrator ? `播讲：${b.narrator}` : b.author || '未知作者'}
                          </div>
                        </div>
                        <span className="shrink-0 text-xs font-medium text-sh-accent-text tabular-nums">
                          {formatTotalHours(b.listenedSec)}
                        </span>
                      </button>
                    ))}
                  </div>
                )}

                {(stats.topAuthors.length > 0 || stats.topNarrators.length > 0) && (
                  <div className="space-y-2 border-t border-sh-border-subtle pt-3">
                    {stats.topNarrators.length > 0 && (
                      <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                        <span className="inline-flex items-center gap-1 text-sh-tertiary">
                          <Mic2 className="h-3 w-3" /> 主播：
                        </span>
                        {stats.topNarrators.map((n) => (
                          <button
                            key={n.name}
                            type="button"
                            onClick={() => onSelectNarrator(n.name)}
                            className="cursor-pointer rounded-full border border-sh-border bg-sh-tint px-2.5 py-0.5 text-sh-fg hover:border-sh-accent-border hover:text-sh-accent-text"
                          >
                            {n.name} · {formatDurationCompact(n.listenedSec)}
                          </button>
                        ))}
                      </div>
                    )}
                    {stats.topAuthors.length > 0 && (
                      <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                        <span className="inline-flex items-center gap-1 text-sh-tertiary">
                          <User className="h-3 w-3" /> 作者：
                        </span>
                        {stats.topAuthors.map((a) => (
                          <button
                            key={a.name}
                            type="button"
                            onClick={() => onSelectAuthor(a.name)}
                            className="cursor-pointer rounded-full border border-sh-border bg-sh-tint px-2.5 py-0.5 text-sh-fg hover:border-sh-accent-border hover:text-sh-accent-text"
                          >
                            {a.name} · {formatDurationCompact(a.listenedSec)}
                          </button>
                        ))}
                      </div>
                    )}
                  </div>
                )}
              </div>
            )}

            {allowPodcasts && (
              <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-4">
                <div className="flex items-center gap-2 text-sm font-semibold text-sh-heading">
                  <Radio className="h-4 w-4 text-sh-info-text" />
                  <span>常听播客节目</span>
                </div>
                {stats.topPodcasts.length === 0 ? (
                  <div className="py-6 text-center text-xs text-sh-tertiary">暂无播客收听记录</div>
                ) : (
                  <div className="space-y-2.5">
                    {stats.topPodcasts.map((p, i) => (
                      <button
                        key={p.podcastId}
                        type="button"
                        onClick={() => onOpenPodcast(p.podcastId)}
                        className="flex w-full cursor-pointer items-center gap-3 rounded-xl p-2 text-left transition hover:bg-sh-surface-hover"
                      >
                        <span className="w-5 text-center text-xs font-bold text-sh-tertiary tabular-nums">
                          {i + 1}
                        </span>
                        <PodcastCover
                          podcastId={p.podcastId}
                          title={p.title}
                          coverArtId={p.coverArtId}
                          size={96}
                          className="h-10 w-10 shrink-0 rounded-lg object-cover"
                        />
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-xs font-semibold text-sh-heading">{p.title}</div>
                          <div className="truncate text-[11px] text-sh-secondary">
                            {p.author || '未知主播'} · {p.sessions} 次收听
                          </div>
                        </div>
                        <span className="shrink-0 text-xs font-medium text-sh-info-text tabular-nums">
                          {formatDurationCompact(p.listenedSec)}
                        </span>
                      </button>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Listening History */}
          <div className="rounded-2xl border border-sh-border bg-sh-surface p-5 space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-sh-heading">最近收听历史</h3>
              <div className="flex gap-1.5 text-xs">
                {[
                  { id: 'all' as const, label: '全部', show: true },
                  { id: 'book' as const, label: '有声书', show: allowBooks },
                  { id: 'podcast' as const, label: '播客', show: allowPodcasts },
                ]
                  .filter((t) => t.show)
                  .map((t) => (
                    <button
                      key={t.id}
                      type="button"
                      onClick={() => {
                        setHistoryFilter(t.id)
                        setHistoryPage(1)
                      }}
                      className={`cursor-pointer rounded-lg px-2.5 py-1 font-medium transition ${
                        historyFilter === t.id
                          ? 'border border-sh-accent-border bg-sh-accent-soft text-sh-accent-text'
                          : 'border border-transparent bg-sh-tint text-sh-secondary hover:text-sh-heading'
                      }`}
                    >
                      {t.label}
                    </button>
                  ))}
              </div>
            </div>

            {historyLoading ? (
              <div className="py-8 text-center text-xs text-sh-tertiary">正在加载收听历史...</div>
            ) : historyItems.length === 0 ? (
              <div className="py-8 text-center text-xs text-sh-tertiary">暂无收听历史记录</div>
            ) : (
              <div className="divide-y divide-sh-border-subtle">
                {historyItems.map((it) => (
                  <button
                    key={it.id}
                    type="button"
                    onClick={() => {
                      if (it.mediaType === 'book' && it.bookId) {
                        onOpenBook(it.bookId)
                      } else if (it.mediaType === 'podcast' && it.episodeId) {
                        onOpenPodcastEpisode(it.episodeId)
                      }
                    }}
                    className="flex w-full cursor-pointer items-center gap-3 py-2.5 text-left transition hover:bg-sh-surface-hover/60 rounded-lg px-2"
                  >
                    {it.mediaType === 'book' ? (
                      <BookCover
                        bookId={it.coverId || it.bookId}
                        title={it.title}
                        coverArtId={it.coverArtId}
                        size={96}
                        className="h-10 w-10 shrink-0 rounded-lg object-cover"
                      />
                    ) : (
                      <PodcastCover
                        podcastId={it.coverId || it.podcastId}
                        title={it.title}
                        coverArtId={it.coverArtId}
                        size={96}
                        className="h-10 w-10 shrink-0 rounded-lg object-cover"
                      />
                    )}
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span className="truncate text-xs font-semibold text-sh-heading">{it.title}</span>
                        {it.completed && (
                          <span className="shrink-0 rounded bg-sh-success-soft px-1.5 py-0.5 text-[10px] text-sh-success-text">
                            已听完
                          </span>
                        )}
                      </div>
                      <div className="mt-0.5 truncate text-[11px] text-sh-secondary">{it.subtitle}</div>
                    </div>
                    <div className="shrink-0 text-right text-[11px] tabular-nums">
                      <div className="font-medium text-sh-fg">{formatDurationCompact(it.listenedSec)}</div>
                      <div className="text-sh-tertiary">
                        {it.source.toUpperCase()} · {new Date(it.endedAt * 1000).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })}
                      </div>
                    </div>
                  </button>
                ))}
              </div>
            )}

            <Pagination
              page={historyPage}
              pageSize={historyPageSize}
              total={historyTotal}
              unit="条"
              disabled={historyLoading}
              onPageChange={setHistoryPage}
            />
          </div>
        </>
      ) : null}
    </div>
  )
}
