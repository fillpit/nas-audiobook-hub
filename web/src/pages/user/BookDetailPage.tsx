import { useEffect, useMemo, useState } from 'react'
import {
  ArrowLeft,
  ArrowUpDown,
  Bookmark as BookmarkIcon,
  CheckCircle2,
  Edit3,
  Play,
  Sparkles,
  Trash2,
  Volume2,
} from 'lucide-react'
import { api, formatDuration, formatTotalHours, type Book, type Bookmark, type Episode } from '../../api/client'
import { BookCover } from '../../components/BookCover'
import { BookEditModal } from '../../components/BookEditModal'
import { BookScrapeModal } from '../../components/BookScrapeModal'
import { usePlayerStore } from '../../stores/usePlayerStore'

const CHUNK_SIZE = 50

export function BookDetailPage({
  bookId,
  onBack,
}: {
  bookId: string
  onBack: () => void
}) {
  const playBookEpisode = usePlayerStore((s) => s.playBookEpisode)
  const resumeBook = usePlayerStore((s) => s.resumeBook)
  const playerMode = usePlayerStore((s) => s.mode)
  const playerBook = usePlayerStore((s) => s.book)
  const currentEpisode = usePlayerStore((s) => s.currentEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const updateBookLocally = usePlayerStore((s) => s.updateBookLocally)
  const updateBookPrefsLocally = usePlayerStore((s) => s.updateBookPrefsLocally)
  const progressSyncVersion = usePlayerStore((s) => s.progressSyncVersion)

  const [book, setBook] = useState<Book | null>(null)
  const [bookmarks, setBookmarks] = useState<Bookmark[]>([])
  const [episodes, setEpisodes] = useState<Episode[]>([])
  const [totalEpisodes, setTotalEpisodes] = useState(0)
  const [chunkIdx, setChunkIdx] = useState(0)
  const [order, setOrder] = useState<'asc' | 'desc'>('asc')
  const [loading, setLoading] = useState(true)
  const [skipIntro, setSkipIntro] = useState(0)
  const [skipOutro, setSkipOutro] = useState(0)
  const [prefsSaved, setPrefsSaved] = useState(false)
  const [showScrape, setShowScrape] = useState(false)
  const [showEdit, setShowEdit] = useState(false)

  const loadBook = async (silent = false) => {
    if (!silent) setLoading(true)
    try {
      const res = await api.getBook(bookId)
      setBook(res.book)
      setBookmarks(res.bookmarks || [])
      setSkipIntro(res.book.skipIntroSec || 0)
      setSkipOutro(res.book.skipOutroSec || 0)
    } finally {
      if (!silent) setLoading(false)
    }
  }

  const loadEpisodeChunk = async (idx: number, ord: 'asc' | 'desc') => {
    const res = await api.listEpisodes(bookId, idx * CHUNK_SIZE, CHUNK_SIZE, ord)
    setEpisodes(res.items || [])
    setTotalEpisodes(res.total || 0)
  }

  useEffect(() => {
    void loadBook(false)
    setChunkIdx(0)
  }, [bookId])

  useEffect(() => {
    if (progressSyncVersion === 0) return
    void loadBook(true)
  }, [progressSyncVersion, bookId])

  useEffect(() => {
    void loadEpisodeChunk(chunkIdx, order)
  }, [bookId, chunkIdx, order])

  const chunkTabs = useMemo(() => {
    const count = Math.max(1, Math.ceil(totalEpisodes / CHUNK_SIZE))
    return Array.from({ length: count }, (_, i) => {
      if (order === 'asc') {
        const start = i * CHUNK_SIZE + 1
        const end = Math.min(totalEpisodes, (i + 1) * CHUNK_SIZE)
        return { idx: i, label: `${start}-${end}`, minIndex: start, maxIndex: end }
      }
      const start = Math.max(1, totalEpisodes - i * CHUNK_SIZE)
      const end = Math.max(1, totalEpisodes - (i + 1) * CHUNK_SIZE + 1)
      return { idx: i, label: `${start}-${end}`, minIndex: end, maxIndex: start }
    })
  }, [totalEpisodes, order])

  const savePrefs = async () => {
    if (!book) return
    await api.updatePlaybackPrefs(book.id, skipIntro, skipOutro)
    setBook({ ...book, skipIntroSec: skipIntro, skipOutroSec: skipOutro })
    updateBookPrefsLocally(book.id, skipIntro, skipOutro)
    setPrefsSaved(true)
    setTimeout(() => setPrefsSaved(false), 1800)
  }

  const toggleFinished = async () => {
    if (!book) return
    const next = !book.progress?.isFinished
    const res = await api.updateProgress(book.id, { isFinished: next })
    setBook({ ...book, progress: res.progress })
  }

  const removeBookmark = async (bmId: string) => {
    await api.deleteBookmark(bmId)
    setBookmarks((prev) => prev.filter((x) => x.id !== bmId))
  }

  const jumpToBookmark = async (bm: Bookmark) => {
    if (!book) return
    const allRes = await api.listEpisodes(book.id, 0, 5000, 'asc')
    const target = allRes.items.find((e) => e.id === bm.episodeId) || allRes.items[0]
    if (target) {
      await playBookEpisode(book, target, bm.positionSec, allRes.items)
    }
  }

  const handleBookUpdated = (updated: Book) => {
    setBook((prev) => ({ ...updated, progress: updated.progress ?? prev?.progress }))
    setSkipIntro(updated.skipIntroSec || 0)
    setSkipOutro(updated.skipOutroSec || 0)
    updateBookLocally(updated)
  }

  if (loading || !book) {
    return <div className="py-16 text-center text-sm text-slate-400">正在加载书籍详情...</div>
  }

  const pct = book.progress ? Math.round((book.progress.progressRatio || 0) * 100) : 0

  const isThisBookActive =
    playerMode === 'book' && playerBook?.id === book.id && Boolean(currentEpisode)
  const isBookFinished = Boolean(book.progress?.isFinished) && !(isThisBookActive && playing)

  let activeIndexNum: number | null = null
  if (!isBookFinished) {
    if (isThisBookActive && currentEpisode) {
      activeIndexNum = currentEpisode.indexNum
    } else if (book.progress?.currentEpisodeIndex && book.progress.currentEpisodeIndex > 0) {
      activeIndexNum = book.progress.currentEpisodeIndex
    } else if (book.progress?.currentEpisodeId) {
      const matched = episodes.find((e) => e.id === book.progress?.currentEpisodeId)
      if (matched) activeIndexNum = matched.indexNum
    }
  }

  const playedCount = isBookFinished
    ? totalEpisodes
    : activeIndexNum !== null
      ? Math.max(0, Math.min(totalEpisodes, activeIndexNum - 1))
      : 0

  const getEpisodePlaybackState = (
    ep: Episode,
  ): 'current' | 'lastPlayed' | 'played' | 'unplayed' => {
    if (isThisBookActive && currentEpisode?.id === ep.id) {
      return isBookFinished ? 'played' : 'current'
    }
    if (isBookFinished) {
      return 'played'
    }
    if (!isThisBookActive && book.progress?.currentEpisodeId === ep.id) {
      return 'lastPlayed'
    }
    if (activeIndexNum !== null) {
      return ep.indexNum < activeIndexNum ? 'played' : 'unplayed'
    }
    if (
      book.progress &&
      book.progress.totalPositionSec > 0 &&
      ep.duration > 0 &&
      ep.startOffset + ep.duration <= book.progress.totalPositionSec
    ) {
      return 'played'
    }
    return 'unplayed'
  }

  return (
    <div className="space-y-6">
      <button
        type="button"
        onClick={onBack}
        className="flex cursor-pointer items-center gap-1.5 text-xs text-slate-400 hover:text-white"
      >
        <ArrowLeft className="h-4 w-4" />
        <span>返回</span>
      </button>

      {/* Hero */}
      <div className="flex flex-col gap-6 rounded-2xl border border-white/10 bg-[#141923] p-6 md:flex-row">
        <BookCover
          bookId={book.id}
          title={book.title}
          coverArtId={book.coverArtId}
          size={512}
          className="h-48 w-48 shrink-0 self-center rounded-2xl object-cover shadow-xl md:self-start"
        />

        <div className="flex flex-1 flex-col justify-between gap-4">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-2xl font-bold text-white">{book.title}</h2>
              {book.genre && (
                <span className="rounded-md bg-amber-500/15 px-2 py-0.5 text-xs text-amber-300">
                  {book.genre}
                </span>
              )}
              {book.progress?.isFinished && (
                <span className="rounded-md bg-emerald-500/15 px-2 py-0.5 text-xs text-emerald-300">
                  已听完
                </span>
              )}
            </div>

            <div className="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-xs text-slate-300">
              <span>作者：{book.author || '未知作者'}</span>
              {book.narrator && <span>演播：{book.narrator}</span>}
              {book.series && <span>系列：{book.series}</span>}
              <span>{book.episodeCount} 集</span>
              <span>总时长：{formatTotalHours(book.totalDuration)}</span>
              {pct > 0 && <span className="text-amber-400">当前进度：{pct}%</span>}
            </div>

            {book.description && (
              <p className="mt-3 line-clamp-4 text-xs leading-relaxed text-slate-400">
                {book.description}
              </p>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            <button
              type="button"
              onClick={() => void resumeBook(book)}
              className="flex cursor-pointer items-center gap-2 rounded-xl bg-amber-500 px-5 py-2.5 text-sm font-semibold text-slate-950 hover:bg-amber-400"
            >
              <Play className="h-4 w-4 fill-current" />
              <span>{pct > 0 ? '继续收听' : '从第 1 集播放'}</span>
            </button>

            <button
              type="button"
              onClick={() => void toggleFinished()}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-white/10 bg-white/5 px-3.5 py-2 text-xs text-slate-200 hover:bg-white/10"
            >
              <CheckCircle2 className="h-4 w-4 text-emerald-400" />
              <span>{book.progress?.isFinished ? '取消已听完' : '标记已听完'}</span>
            </button>

            <button
              type="button"
              onClick={() => setShowScrape(true)}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-white/10 bg-white/5 px-3.5 py-2 text-xs text-slate-200 hover:bg-white/10"
            >
              <Sparkles className="h-4 w-4 text-amber-400" />
              <span>在线刮削</span>
            </button>

            <button
              type="button"
              onClick={() => setShowEdit(true)}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-white/10 bg-white/5 px-3.5 py-2 text-xs text-slate-200 hover:bg-white/10"
            >
              <Edit3 className="h-4 w-4" />
              <span>编辑信息</span>
            </button>
          </div>
        </div>
      </div>

      {/* Skip Intro / Outro Preferences */}
      <div className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-white/8 bg-[#141923] px-5 py-3.5 text-xs">
        <div className="flex flex-wrap items-center gap-4">
          <span className="font-medium text-slate-200">专属跳过片头/片尾：</span>
          <label className="flex items-center gap-2 text-slate-400">
            <span>跳过片头</span>
            <input
              type="number"
              min={0}
              max={600}
              value={skipIntro}
              onChange={(e) => setSkipIntro(Number(e.target.value) || 0)}
              className="w-16 rounded-lg border border-white/10 bg-black/30 px-2 py-1 text-center text-white"
            />
            <span>秒</span>
          </label>
          <label className="flex items-center gap-2 text-slate-400">
            <span>跳过片尾</span>
            <input
              type="number"
              min={0}
              max={600}
              value={skipOutro}
              onChange={(e) => setSkipOutro(Number(e.target.value) || 0)}
              className="w-16 rounded-lg border border-white/10 bg-black/30 px-2 py-1 text-center text-white"
            />
            <span>秒</span>
          </label>
        </div>
        <button
          type="button"
          onClick={() => void savePrefs()}
          className="cursor-pointer rounded-lg bg-amber-500/20 px-3 py-1.5 font-medium text-amber-300 hover:bg-amber-500/30"
        >
          {prefsSaved ? '已保存并同步' : '保存跳过设置'}
        </button>
      </div>

      {/* Bookmarks */}
      {bookmarks.length > 0 && (
        <div className="rounded-2xl border border-white/8 bg-[#141923] p-4">
          <div className="mb-2.5 flex items-center gap-1.5 text-xs font-semibold text-slate-300">
            <BookmarkIcon className="h-4 w-4 text-amber-400" />
            <span>听书书签（{bookmarks.length}）</span>
          </div>
          <div className="flex flex-wrap gap-2">
            {bookmarks.map((bm) => (
              <div
                key={bm.id}
                className="flex items-center gap-2 rounded-xl border border-white/10 bg-black/25 px-3 py-1.5 text-xs"
              >
                <button
                  type="button"
                  onClick={() => void jumpToBookmark(bm)}
                  className="cursor-pointer text-slate-200 hover:text-amber-300"
                >
                  {bm.title || formatDuration(bm.totalPositionSec)}
                </button>
                <button
                  type="button"
                  onClick={() => void removeBookmark(bm.id)}
                  className="cursor-pointer text-slate-500 hover:text-red-400"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </button>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Episode List with 50-episode Chunk Tabs */}
      <div className="rounded-2xl border border-white/8 bg-[#141923] p-5">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2.5">
            <div className="text-sm font-semibold text-white">章节选集（共 {totalEpisodes} 集）</div>
            {playedCount > 0 && (
              <span className="inline-flex items-center gap-1 rounded-md bg-emerald-500/12 px-2 py-0.5 text-xs tabular-nums text-emerald-300">
                <CheckCircle2 className="h-3.5 w-3.5" />
                已播 {playedCount}/{totalEpisodes} 集
              </span>
            )}
          </div>
          <button
            type="button"
            onClick={() => {
              setOrder((o) => (o === 'asc' ? 'desc' : 'asc'))
              setChunkIdx(0)
            }}
            className="flex cursor-pointer items-center gap-1.5 rounded-lg border border-white/10 bg-white/5 px-3 py-1.5 text-xs text-slate-300 hover:bg-white/10"
          >
            <ArrowUpDown className="h-3.5 w-3.5" />
            <span>{order === 'asc' ? '正序' : '倒序'}</span>
          </button>
        </div>

        {chunkTabs.length > 1 && (
          <div className="mb-4 flex flex-wrap gap-1.5">
            {chunkTabs.map((tab) => {
              const tabAllPlayed =
                totalEpisodes > 0 &&
                (isBookFinished || (activeIndexNum !== null && tab.maxIndex < activeIndexNum))
              const tabHasActive =
                !isBookFinished &&
                activeIndexNum !== null &&
                activeIndexNum >= tab.minIndex &&
                activeIndexNum <= tab.maxIndex
              const isSelected = chunkIdx === tab.idx
              const tabColorClass = isSelected
                ? 'bg-amber-500 text-slate-950'
                : tabHasActive
                  ? 'border border-amber-500/40 bg-amber-500/10 text-amber-200 hover:bg-amber-500/20'
                  : tabAllPlayed
                    ? 'bg-emerald-500/10 text-emerald-300/85 hover:bg-emerald-500/15'
                    : 'bg-white/5 text-slate-300 hover:bg-white/10'
              return (
                <button
                  key={tab.idx}
                  type="button"
                  onClick={() => setChunkIdx(tab.idx)}
                  className={`inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-2.5 py-1 text-xs font-medium transition ${tabColorClass}`}
                >
                  {!isSelected && tabAllPlayed && <CheckCircle2 className="h-3 w-3" />}
                  {!isSelected && tabHasActive && (
                    <span className="h-1.5 w-1.5 rounded-full bg-amber-400" />
                  )}
                  <span>{tab.label}</span>
                </button>
              )
            })}
          </div>
        )}

        <div className="divide-y divide-white/5">
          {episodes.map((ep) => {
            const state = getEpisodePlaybackState(ep)
            const rowClass =
              state === 'current'
                ? 'bg-amber-500/15 text-amber-300'
                : state === 'lastPlayed'
                  ? 'bg-amber-500/8 text-amber-200 hover:bg-amber-500/15'
                  : state === 'played'
                    ? 'text-slate-400 hover:bg-white/5 hover:text-slate-200'
                    : 'text-slate-200 hover:bg-white/5'
            const indexClass =
              state === 'current' || state === 'lastPlayed'
                ? 'text-amber-400/80'
                : state === 'played'
                  ? 'text-slate-600'
                  : 'text-slate-500'
            return (
              <button
                key={ep.id}
                type="button"
                onClick={() => void playBookEpisode(book, ep)}
                className={`flex w-full cursor-pointer items-center justify-between gap-3 rounded-lg px-3 py-2.5 text-left text-sm transition ${rowClass}`}
              >
                <div className="flex min-w-0 items-center gap-3">
                  <span className="flex w-4 shrink-0 items-center justify-center">
                    {state === 'current' ? (
                      playing ? (
                        <Volume2 className="h-3.5 w-3.5 text-amber-400" />
                      ) : (
                        <Play className="h-3.5 w-3.5 fill-current text-amber-400" />
                      )
                    ) : state === 'lastPlayed' ? (
                      <Play className="h-3.5 w-3.5 fill-current text-amber-400" />
                    ) : state === 'played' ? (
                      <CheckCircle2 className="h-3.5 w-3.5 text-emerald-400/75" />
                    ) : (
                      <span className="h-1.5 w-1.5 rounded-full bg-white/15" />
                    )}
                  </span>
                  <span className={`w-10 shrink-0 text-xs tabular-nums ${indexClass}`}>
                    #{ep.indexNum}
                  </span>
                  <span className="truncate font-medium">{ep.title}</span>
                  {state === 'current' && (
                    <span className="shrink-0 rounded bg-amber-500/20 px-1.5 py-0.5 text-[10px] font-medium text-amber-200">
                      {playing ? '正在播放' : '已暂停'}
                    </span>
                  )}
                  {state === 'lastPlayed' && (
                    <span className="shrink-0 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-300">
                      上次听到
                      {book.progress && book.progress.episodePositionSec > 0
                        ? ` · ${formatDuration(book.progress.episodePositionSec)}`
                        : ''}
                    </span>
                  )}
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  {state === 'played' && (
                    <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-300/80">
                      已播
                    </span>
                  )}
                  <span className="text-xs tabular-nums text-slate-500">
                    {ep.duration > 0 ? formatDuration(ep.duration) : ep.suffix.toUpperCase()}
                  </span>
                </div>
              </button>
            )
          })}
        </div>
      </div>

      <BookScrapeModal
        book={showScrape ? book : null}
        onClose={() => setShowScrape(false)}
        onApplied={handleBookUpdated}
      />
      <BookEditModal
        book={showEdit ? book : null}
        onClose={() => setShowEdit(false)}
        onSaved={handleBookUpdated}
      />
    </div>
  )
}
