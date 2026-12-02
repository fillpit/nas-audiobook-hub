import { Loader2, Pause, Play, RotateCcw, RotateCw, SkipBack, SkipForward } from 'lucide-react'
import { formatDuration } from '../api/client'
import { usePlayerStore, type PlaybackSpeed } from '../stores/usePlayerStore'
import { BookCover } from './BookCover'

const SPEEDS: PlaybackSpeed[] = [0.75, 1, 1.25, 1.5, 1.75, 2, 2.5]

interface PlayerBarProps {
  onOpenBook: (bookId: string) => void
}

export function PlayerBar({ onOpenBook }: PlayerBarProps) {
  const book = usePlayerStore((s) => s.book)
  const currentEpisode = usePlayerStore((s) => s.currentEpisode)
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

  if (!book || !currentEpisode) {
    return null
  }

  const maxDur = duration > 0 ? duration : Math.max(1, currentEpisode.duration)

  return (
    <footer className="border-t border-white/10 bg-[#0e121a]/95 backdrop-blur-xl px-4 py-2.5 shrink-0">
      <div className="mx-auto max-w-7xl flex flex-col gap-2 md:flex-row md:items-center md:justify-between">
        {/* Left: Cover & Book/Episode Title */}
        <button
          type="button"
          onClick={() => onOpenBook(book.id)}
          className="flex items-center gap-3 min-w-0 text-left group cursor-pointer md:w-72"
        >
          <BookCover
            bookId={book.id}
            title={book.title}
            coverArtId={book.coverArtId}
            size={128}
            className="w-11 h-11 rounded-lg shrink-0 border border-white/10"
          />
          <div className="min-w-0">
            <div className="text-sm font-medium text-white truncate group-hover:text-amber-300 transition">
              {currentEpisode.title}
            </div>
            <div className="text-xs text-slate-400 truncate">
              {book.title} · 第 {currentEpisode.indexNum}/{book.episodeCount} 集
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

        {/* Right: Speed selector */}
        <div className="flex items-center justify-end gap-2 md:w-44">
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
