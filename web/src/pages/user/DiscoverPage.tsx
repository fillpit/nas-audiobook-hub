import { useEffect, useState } from 'react'
import { Clock, Headphones, Play, Radio, Sparkles } from 'lucide-react'
import { api, formatDuration, type Book, type PodcastEpisode } from '../../api/client'
import { BookCard } from '../../components/BookCard'
import { PodcastCover } from '../../components/PodcastCover'
import { usePlayerStore } from '../../stores/usePlayerStore'

export function DiscoverPage({
  onOpenBook,
  onOpenPodcast,
  onGoLibrary,
}: {
  onOpenBook: (bookId: string) => void
  onOpenPodcast?: (podcastId: string) => void
  onGoLibrary: () => void
}) {
  const resumeBook = usePlayerStore((s) => s.resumeBook)
  const playPodcastEpisode = usePlayerStore((s) => s.playPodcastEpisode)
  const progressSyncVersion = usePlayerStore((s) => s.progressSyncVersion)
  const [inProgress, setInProgress] = useState<Book[]>([])
  const [inProgressPodcasts, setInProgressPodcasts] = useState<PodcastEpisode[]>([])
  const [recent, setRecent] = useState<Book[]>([])
  const [loading, setLoading] = useState(true)

  const loadDiscover = (silent: boolean) => {
    if (!silent) setLoading(true)
    return Promise.all([
      api.inProgressBooks(8),
      api.listBooks({ limit: 12, sort: 'recent' }),
      api.inProgressPodcastEpisodes(8).catch(() => ({ items: [] as PodcastEpisode[] })),
    ])
      .then(([pRes, rRes, podRes]) => {
        setInProgress(pRes.items || [])
        setRecent(rRes.items || [])
        setInProgressPodcasts(podRes.items || [])
      })
      .finally(() => {
        if (!silent) setLoading(false)
      })
  }

  useEffect(() => {
    void loadDiscover(false)
  }, [])

  useEffect(() => {
    if (progressSyncVersion === 0) return
    void loadDiscover(true)
  }, [progressSyncVersion])

  return (
    <div className="space-y-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-white">有声书房</h2>
          <p className="mt-1 text-sm text-slate-400">自动整理喜马拉雅 / 蜻蜓FM / 懒人听书资源与播客归档，多端断点续听</p>
        </div>
        <button
          type="button"
          onClick={onGoLibrary}
          className="cursor-pointer rounded-xl border border-white/10 bg-white/5 px-4 py-2 text-xs font-medium text-slate-200 hover:bg-white/10"
        >
          查看全部书架
        </button>
      </div>

      {loading && <div className="py-12 text-center text-sm text-slate-500">正在加载书架...</div>}

      {!loading && inProgress.length > 0 && (
        <section>
          <div className="mb-3 flex items-center gap-2 text-sm font-semibold text-amber-300">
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
          <div className="mb-3 flex items-center gap-2 text-sm font-semibold text-amber-300">
            <Radio className="h-4 w-4" />
            <span>继续收听 · 播客</span>
          </div>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
            {inProgressPodcasts.map((ep) => {
              const pct = ep.progress ? Math.round((ep.progress.progressRatio || 0) * 100) : 0
              return (
                <div
                  key={ep.id}
                  className="group flex items-center gap-3 rounded-2xl border border-white/8 bg-[#141923] p-3 transition hover:border-amber-500/40 hover:bg-[#19202d]"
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
                      className="h-14 w-14 rounded-xl border border-white/10 object-cover"
                    />
                  </button>
                  <div className="min-w-0 flex-1">
                    <button
                      type="button"
                      onClick={() => onOpenPodcast?.(ep.podcastId)}
                      className="block max-w-full cursor-pointer truncate text-left text-[11px] font-medium text-amber-300 hover:underline"
                    >
                      {ep.podcastTitle || '播客节目'}
                    </button>
                    <div className="truncate text-xs font-semibold text-white">{ep.title}</div>
                    <div className="mt-1 flex items-center gap-2 text-[11px] text-slate-500">
                      <span>已播 {formatDuration(ep.progress?.positionSec || 0)}</span>
                      {pct > 0 && <span>· {pct}%</span>}
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={() => void playPodcastEpisode(null, ep)}
                    title="继续播放"
                    className="flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-full bg-amber-500 text-slate-950 shadow hover:bg-amber-400"
                  >
                    <Play className="ml-0.5 h-4 w-4 fill-current" />
                  </button>
                </div>
              )
            })}
          </div>
        </section>
      )}

      {!loading && (
        <section>
          <div className="mb-3 flex items-center gap-2 text-sm font-semibold text-slate-200">
            <Sparkles className="h-4 w-4 text-amber-400" />
            <span>最近入库</span>
          </div>
          {recent.length === 0 ? (
            <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-white/10 bg-[#141923]/60 py-16 text-center">
              <Headphones className="mb-3 h-10 w-10 text-slate-600" />
              <div className="text-sm font-medium text-slate-300">书库暂时为空</div>
              <p className="mt-1 text-xs text-slate-500">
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
