import { BookOpen, Play } from 'lucide-react'
import { coverUrl, formatBookListenBadge, type Book } from '../api/client'
import { formatTotalHours } from '../utils/format'

export function BookCard({
  book,
  onOpen,
  onResume,
}: {
  book: Book
  onOpen: (book: Book) => void
  onResume?: (book: Book) => void
}) {
  const pct = book.progress ? Math.round((book.progress.progressRatio || 0) * 100) : 0
  const listenBadge = formatBookListenBadge(book.progress)

  return (
    <div className="group flex flex-col overflow-hidden rounded-2xl border border-white/8 bg-[#141923] transition hover:border-amber-500/40 hover:bg-[#19202d]">
      <div className="relative aspect-square w-full overflow-hidden bg-slate-900">
        <button
          type="button"
          onClick={() => onOpen(book)}
          className="block h-full w-full cursor-pointer text-left"
        >
          {book.coverArtId ? (
            <img
              src={`${coverUrl(book.id, 300)}&v=${encodeURIComponent(String(book.coverArtId || book.updatedAt))}`}
              alt={book.title}
              loading="lazy"
              className="h-full w-full object-cover transition duration-300 group-hover:scale-105"
            />
          ) : (
            <div className="flex h-full w-full flex-col items-center justify-center gap-2 bg-gradient-to-br from-slate-800 to-slate-950 p-4 text-center">
              <BookOpen className="h-9 w-9 text-amber-500/50" />
              <span className="line-clamp-2 text-xs font-medium text-slate-300">{book.title}</span>
            </div>
          )}
        </button>

        {listenBadge && (
          <span
            className={`pointer-events-none absolute top-2 right-2 rounded-full px-2 py-0.5 text-[10px] font-medium backdrop-blur-md ${
              listenBadge.variant === 'finished'
                ? 'bg-emerald-500/85 text-slate-950'
                : 'bg-amber-500/90 text-slate-950'
            }`}
          >
            {listenBadge.text}
          </span>
        )}

        {onResume && (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation()
              onResume(book)
            }}
            title="立即播放 / 续听"
            className="absolute bottom-2.5 right-2.5 flex h-10 w-10 cursor-pointer items-center justify-center rounded-full bg-amber-500 text-slate-950 opacity-0 shadow-lg transition group-hover:opacity-100 hover:bg-amber-400"
          >
            <Play className="h-4 w-4 fill-current ml-0.5" />
          </button>
        )}

        {book.progress && (
          <div className="absolute inset-x-0 bottom-0 h-1 bg-black/50">
            <div
              className={`h-full ${book.progress.isFinished ? 'bg-emerald-500' : 'bg-amber-500'}`}
              style={{ width: `${Math.min(100, Math.max(3, pct))}%` }}
            />
          </div>
        )}
      </div>

      <button
        type="button"
        onClick={() => onOpen(book)}
        className="flex flex-1 cursor-pointer flex-col justify-between p-3 text-left"
      >
        <div>
          <div className="line-clamp-1 text-sm font-semibold text-white">{book.title}</div>
          <div className="mt-0.5 line-clamp-1 text-xs text-slate-400">
            {book.narrator ? `播讲：${book.narrator}` : book.author || '未知演播者'}
          </div>
        </div>
        <div className="mt-2 flex items-center justify-between text-[11px] text-slate-500">
          <span>{book.episodeCount} 集</span>
          <span>
            {book.progress?.isFinished
              ? listenBadge?.text || '已听完'
              : listenBadge?.variant === 'relistening'
                ? `${listenBadge.text} · ${pct}%`
                : pct > 0
                  ? `已听 ${pct}%`
                  : formatTotalHours(book.totalDuration)}
          </span>
        </div>
      </button>
    </div>
  )
}
