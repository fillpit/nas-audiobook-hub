import { BookOpenText, Loader2, Pause, Play, RotateCcw, RotateCw, SkipBack, SkipForward } from 'lucide-react'
import { formatDuration } from '../api/client'
import { usePlayerStore, type PlaybackSpeed } from '../stores/usePlayerStore'
import { BookCover } from './BookCover'
import { PodcastCover } from './PodcastCover'

const SPEEDS: PlaybackSpeed[] = [0.75, 1, 1.25, 1.5, 1.75, 2, 2.5]

interface PlayerBarProps {
  onOpenBook: (bookId: string) => void
  onOpenPodcast: (podcastId: string) => void
  onOpenPodcastEpisode: (episodeId: string) => void
}

export function PlayerBar({ onOpenBook, onOpenPodcast, onOpenPodcastEpisode }: PlayerBarProps) {
  const mode = usePlayerStore((s) => s.mode)
  const book = usePlayerStore((s) => s.book)
  const currentEpisode = usePlayerStore((s) => s.currentEpisode)
  const podcast = usePlayerStore((s) => s.podcast)
  const currentPodcastEpisode = usePlayerStore((s) => s.currentPodcastEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const currentTime = usePlayerStore((s) => s.currentTime)
  const duration = usePlayerStore((s) => s.duration)
  const speed = usePlayerStore((s) => s.speed)
  const buffering = usePlayerStore((s) => s.buffering)
  const togglePlay = usePlayerStore((s) => s.togglePlay)
  const seekTo = usePlayerStore((s) => s.seekTo)
  const skipBy = usePlayerStore((s) => s.skipBy)
  const setSpeed = usePlayerStore((s) => s.setSpeed)
  const nextEpisode = usePlayerStore((s) => s.nextEpisode)
  const prevEpisode = usePlayerStore((s) => s.prevEpisode)

  const isPodcast = mode === 'podcast'
  if (isPodcast) {
    if (!podcast || !currentPodcastEpisode) return null
  } else {
    if (!book || !currentEpisode) return null
  }

  const epDuration = isPodcast ? currentPodcastEpisode?.duration || 0 : currentEpisode?.duration || 0
  const maxDur = duration > 0 ? duration : Math.max(1, epDuration)

  const epTitle = isPodcast ? currentPodcastEpisode!.title : currentEpisode!.title
  const pubDateLabel =
    isPodcast && currentPodcastEpisode!.publishedAt > 0
      ? new Date(currentPodcastEpisode!.publishedAt * 1000).toLocaleDateString('zh-CN')
      : ''

  return (
    <footer className="border-t border-white/10 bg-[#0e121a]/95 backdrop-blur-xl px-4 py-2.5 shrink-0">
      <div className="mx-auto max-w-7xl flex flex-col gap-2 md:flex-row md:items-center md:justify-between">
        {/* Left: Cover & Title */}
        <button
          type="button"
          onClick={() => {
            if (isPodcast && podcast) {
              onOpenPodcast(podcast.id)
            } else if (book) {
              onOpenBook(book.id)
            }
          }}
          className="flex items-center gap-3 min-w-0 text-left group cursor-pointer md:w-72"
        >
          {isPodcast && podcast ? (
            <PodcastCover
              podcastId={podcast.id}
              title={podcast.title}
              coverArtId={podcast.coverArtId}
              size={128}
              className="w-11 h-11 rounded-lg shrink-0 border border-white/10 object-cover"
            />
          ) : (
            <BookCover
              bookId={book!.id}
              title={book!.title}
              coverArtId={book!.coverArtId}
              size={128}
              className="w-11 h-11 rounded-lg shrink-0 border border-white/10"
            />
          )}
          <div className="min-w-0">
            <div className="text-sm font-medium text-white truncate group-hover:text-amber-300 transition">
              {epTitle}
            </div>
            <div className="flex items-center gap-1.5 text-xs text-slate-400 truncate">
              {isPodcast && podcast ? (
                <>
                  <span className="truncate">{podcast.title}</span>
                  {pubDateLabel && <span className="shrink-0">· {pubDateLabel}</span>}
                  <span
                    className={`shrink-0 rounded px-1 py-0.5 text-[10px] ${
                      currentPodcastEpisode?.downloadStatus === 'downloaded'
                        ? 'bg-emerald-500/15 text-emerald-300'
                        : 'bg-sky-500/15 text-sky-300'
                    }`}
                  >
                    {currentPodcastEpisode?.downloadStatus === 'downloaded' ? 'NAS已归档' : '在线流'}
                  </span>
                </>
              ) : (
                <span>
                  {book!.title} · 第 {currentEpisode!.indexNum}/{book!.episodeCount} 集
                </span>
              )}
            </div>
          </div>
        </button>

        {/* Center: Transport & Seek */}
        <div className="flex-1 max-w-2xl flex flex-col gap-1.5">
          <div className="flex items-center justify-center gap-3">
            <button
              type="button"
              onClick={() => void prevEpisode()}
              title="上一集"
              className="p-1.5 text-slate-400 hover:text-white transition cursor-pointer"
            >
              <SkipBack className="w-4 h-4" />
            </button>
            <button
              type="button"
              onClick={() => skipBy(-15)}
              title="快退 15 秒"
              className="flex items-center gap-0.5 px-2 py-1 rounded-lg text-xs text-slate-300 hover:bg-white/10 hover:text-white transition cursor-pointer"
            >
              <RotateCcw className="w-3.5 h-3.5" />
              <span>15</span>
            </button>

            <button
              type="button"
              onClick={togglePlay}
              className="flex h-9 w-9 items-center justify-center rounded-full bg-amber-500 hover:bg-amber-400 text-slate-950 transition shadow-lg cursor-pointer"
            >
              {buffering ? (
                <Loader2 className="w-4 h-4 animate-spin" />
              ) : playing ? (
                <Pause className="w-4 h-4 fill-current" />
              ) : (
                <Play className="w-4 h-4 fill-current ml-0.5" />
              )}
            </button>

            <button
              type="button"
              onClick={() => skipBy(30)}
              title="快进 30 秒"
              className="flex items-center gap-0.5 px-2 py-1 rounded-lg text-xs text-slate-300 hover:bg-white/10 hover:text-white transition cursor-pointer"
            >
              <span>30</span>
              <RotateCw className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              onClick={() => void nextEpisode()}
              title="下一集"
              className="p-1.5 text-slate-400 hover:text-white transition cursor-pointer"
            >
              <SkipForward className="w-4 h-4" />
            </button>
          </div>

          <div className="flex items-center gap-2.5 text-[11px] tabular-nums text-slate-400">
            <span className="w-12 text-right">{formatDuration(currentTime)}</span>
            <input
              type="range"
              min={0}
              max={maxDur}
              step={1}
              value={Math.min(currentTime, maxDur)}
              onChange={(e) => seekTo(Number(e.target.value))}
              className="sh-range flex-1"
            />
            <span className="w-12">{formatDuration(maxDur)}</span>
          </div>
        </div>

        {/* Right: AI Workspace shortcut & Speed selector */}
        <div className="flex items-center justify-end gap-2 md:w-56">
          {isPodcast && currentPodcastEpisode && (
            <button
              type="button"
              onClick={() => onOpenPodcastEpisode(currentPodcastEpisode.id)}
              title="打开 AI 逐字稿与章节摘要"
              className="flex cursor-pointer items-center gap-1 rounded-lg border border-amber-500/30 bg-amber-500/10 px-2 py-1 text-[11px] font-medium text-amber-300 hover:bg-amber-500/20"
            >
              <BookOpenText className="h-3.5 w-3.5" />
              <span>逐字稿/摘要</span>
            </button>
          )}
          <select
            value={speed}
            onChange={(e) => setSpeed(Number(e.target.value) as PlaybackSpeed)}
            aria-label="播放倍速"
            className="rounded-lg border border-white/10 bg-white/5 px-2.5 py-1 text-xs font-medium text-amber-300 focus:border-amber-400 cursor-pointer"
          >
            {SPEEDS.map((sp) => (
              <option key={sp} value={sp} className="bg-slate-900 text-slate-100">
                {sp}x 倍速
              </option>
            ))}
          </select>
        </div>
      </div>
    </footer>
  )
}
