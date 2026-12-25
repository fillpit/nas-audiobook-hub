import { useEffect, useMemo, useState } from 'react'
import {
  ArrowLeft,
  ArrowUpDown,
  Bookmark as BookmarkIcon,
  CheckCircle2,
  Edit3,
  Play,
  RotateCcw,
  Sparkles,
  Trash2,
  Volume2,
} from 'lucide-react'
import {
  api,
  formatBookListenBadge,
  formatDuration,
  formatTotalHours,
  type Book,
  type Bookmark,
  type Episode,
} from '../../api/client'
import { BookCover } from '../../components/BookCover'
import { BookEditModal } from '../../components/BookEditModal'
import { BookScrapeModal } from '../../components/BookScrapeModal'
import { useSyncInvalidation } from '../../hooks/useSyncInvalidation'
import { useAuthStore } from '../../stores/useAuthStore'
import { usePlayerStore } from '../../stores/usePlayerStore'

const CHUNK_SIZE = 50

export function BookDetailPage({
  bookId,
  onBack,
}: {
  bookId: string
  onBack: () => void
}) {
  const user = useAuthStore((s) => s.user)
  const isAdmin = Boolean(user?.isAdmin)
  const playBookEpisode = usePlayerStore((s) => s.playBookEpisode)
  const resumeBook = usePlayerStore((s) => s.resumeBook)
  const relistenBook = usePlayerStore((s) => s.relistenBook)
  const setBookFinished = usePlayerStore((s) => s.setBookFinished)
  const bumpProgressSyncVersion = usePlayerStore((s) => s.bumpProgressSyncVersion)
  const playerMode = usePlayerStore((s) => s.mode)
  const playerBook = usePlayerStore((s) => s.book)
  const currentEpisode = usePlayerStore((s) => s.currentEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const updateBookLocally = usePlayerStore((s) => s.updateBookLocally)
  const updateBookPrefsLocally = usePlayerStore((s) => s.updateBookPrefsLocally)

  const [book, setBook] = useState<Book | null>(null)
  const [bookmarks, setBookmarks] = useState<Bookmark[]>([])
  const [playedEpisodeIds, setPlayedEpisodeIds] = useState<string[]>([])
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
      setPlayedEpisodeIds(res.playedEpisodeIds || [])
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

  useSyncInvalidation({ scope: 'book', bookId }, () => {
    void loadBook(true)
  })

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
    const wasFinished = Boolean(book.progress?.isFinished)
    const res = await setBookFinished(book, !wasFinished)
    if (res.progress) {
      setBook((prev) => (prev ? { ...prev, progress: res.progress! } : prev))
    }
  }

  const toggleEpisodePlayed = async (ep: Episode) => {
    if (!book) return
    const isPlayed = playedSet.has(ep.id)
    const res = await api.updatePlayedEpisodes(book.id, {
      action: isPlayed ? 'unmark' : 'mark',
      episodeId: ep.id,
    })
    setPlayedEpisodeIds(res.playedEpisodeIds || [])
    bumpProgressSyncVersion({ scope: 'book', bookId: book.id })
  }

  const markUpToEpisodePlayed = async (ep: Episode) => {
    if (!book) return
    const res = await api.updatePlayedEpisodes(book.id, {
      action: 'mark_up_to',
      episodeId: ep.id,
      includeTarget: false,
    })
    setPlayedEpisodeIds(res.playedEpisodeIds || [])
    bumpProgressSyncVersion({ scope: 'book', bookId: book.id })
  }

  const resetPlayedEpisodes = async () => {
    if (!book) return
    const res = await api.updatePlayedEpisodes(book.id, { action: 'reset' })
    setPlayedEpisodeIds(res.playedEpisodeIds || [])
    bumpProgressSyncVersion({ scope: 'book', bookId: book.id })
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

  const playedSet = useMemo(() => new Set(playedEpisodeIds), [playedEpisodeIds])

  if (loading || !book) {
    return <div className="py-16 text-center text-sm text-sh-secondary">正在加载书籍详情...</div>
  }

  const pct = book.progress ? Math.round((book.progress.progressRatio || 0) * 100) : 0
  const listenBadge = formatBookListenBadge(book.progress)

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

  const playedCount = Math.min(totalEpisodes, playedSet.size)

  const getEpisodePlaybackState = (
    ep: Episode,
  ): 'current' | 'lastPlayed' | 'played' | 'unplayed' => {
    if (isThisBookActive && currentEpisode?.id === ep.id) {
      return 'current'
    }
    if (!isThisBookActive && !book.progress?.isFinished && book.progress?.currentEpisodeId === ep.id) {
      return 'lastPlayed'
    }
    if (playedSet.has(ep.id)) {
      return 'played'
    }
    return 'unplayed'
  }

  return (
    <div className="space-y-6">
      <button
        type="button"
        onClick={onBack}
        className="flex cursor-pointer items-center gap-1.5 text-xs text-sh-secondary hover:text-sh-heading"
      >
        <ArrowLeft className="h-4 w-4" />
        <span>返回</span>
      </button>

      {/* Hero */}
      <div className="flex flex-col gap-6 rounded-2xl border border-sh-border bg-sh-surface p-6 md:flex-row">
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
              <h2 className="text-2xl font-bold text-sh-heading">{book.title}</h2>
              {book.genre && (
                <span className="rounded-md bg-sh-accent-soft px-2 py-0.5 text-xs text-sh-accent-text">
                  {book.genre}
                </span>
              )}
              {listenBadge && (
                <span
                  className={`rounded-md px-2 py-0.5 text-xs ${
                    listenBadge.variant === 'finished'
                      ? 'bg-sh-success-soft text-sh-success-text'
                      : 'bg-sh-accent-soft text-sh-accent-text'
                  }`}
                >
                  {listenBadge.text}
                </span>
              )}
              {listenBadge?.variant === 'relistening' && (book.progress?.finishCount || 0) > 0 && (
                <span className="rounded-md bg-sh-success-soft px-2 py-0.5 text-xs text-sh-success-text">
                  已听完 {book.progress?.finishCount} 遍
                </span>
              )}
            </div>

            <div className="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-xs text-sh-fg">
              <span>作者：{book.author || '未知作者'}</span>
              {book.narrator && <span>演播：{book.narrator}</span>}
              {book.series && <span>系列：{book.series}</span>}
              <span>{book.episodeCount} 集</span>
              <span>总时长：{formatTotalHours(book.totalDuration)}</span>
              {pct > 0 && <span className="text-sh-accent">当前进度：{pct}%</span>}
            </div>

            {book.description && (
              <p className="mt-3 line-clamp-4 text-xs leading-relaxed text-sh-secondary">
                {book.description}
              </p>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            {book.progress?.isFinished ? (
              <button
                type="button"
                onClick={() => void relistenBook(book)}
                className="flex cursor-pointer items-center gap-2 rounded-xl bg-sh-accent px-5 py-2.5 text-sm font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
              >
                <RotateCcw className="h-4 w-4" />
                <span>再听一遍（第 {(book.progress.finishCount || 1) + 1} 遍）</span>
              </button>
            ) : (
              <button
                type="button"
                onClick={() => void resumeBook(book)}
                className="flex cursor-pointer items-center gap-2 rounded-xl bg-sh-accent px-5 py-2.5 text-sm font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
              >
                <Play className="h-4 w-4 fill-current" />
                <span>{pct > 0 ? '继续收听' : '从第 1 集播放'}</span>
              </button>
            )}

            <button
              type="button"
              onClick={() => void toggleFinished()}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 text-xs text-sh-fg hover:bg-sh-tint-hover"
            >
              <CheckCircle2 className="h-4 w-4 text-sh-success-text" />
              <span>{book.progress?.isFinished ? '取消已听完' : '标记已听完'}</span>
            </button>

            {playedCount > 0 && (
              <button
                type="button"
                onClick={() => void resetPlayedEpisodes()}
                className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 text-xs text-sh-fg hover:bg-sh-tint-hover"
              >
                <RotateCcw className="h-3.5 w-3.5 text-sh-secondary" />
                <span>重置已播</span>
              </button>
            )}

            {isAdmin && (
              <>
                <button
                  type="button"
                  onClick={() => setShowScrape(true)}
                  className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 text-xs text-sh-fg hover:bg-sh-tint-hover"
                >
                  <Sparkles className="h-4 w-4 text-sh-accent" />
                  <span>在线刮削</span>
                </button>

                <button
                  type="button"
                  onClick={() => setShowEdit(true)}
                  className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 text-xs text-sh-fg hover:bg-sh-tint-hover"
                >
                  <Edit3 className="h-4 w-4" />
                  <span>编辑信息</span>
                </button>
              </>
            )}
          </div>
        </div>
      </div>

      {/* Skip Intro / Outro Preferences */}
      {isAdmin && (
        <div className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-sh-border bg-sh-surface px-5 py-3.5 text-xs">
          <div className="flex flex-wrap items-center gap-4">
            <span className="font-medium text-sh-fg">专属跳过片头/片尾：</span>
            <label className="flex items-center gap-2 text-sh-secondary">
              <span>跳过片头</span>
              <input
                type="number"
                min={0}
                max={600}
                value={skipIntro}
                onChange={(e) => setSkipIntro(Number(e.target.value) || 0)}
                className="w-16 rounded-lg border border-sh-border bg-sh-recessed px-2 py-1 text-center text-sh-heading"
              />
              <span>秒</span>
            </label>
            <label className="flex items-center gap-2 text-sh-secondary">
              <span>跳过片尾</span>
              <input
                type="number"
                min={0}
                max={600}
                value={skipOutro}
                onChange={(e) => setSkipOutro(Number(e.target.value) || 0)}
                className="w-16 rounded-lg border border-sh-border bg-sh-recessed px-2 py-1 text-center text-sh-heading"
              />
              <span>秒</span>
            </label>
          </div>
          <button
            type="button"
            onClick={() => void savePrefs()}
            className="cursor-pointer rounded-lg bg-sh-accent-soft px-3 py-1.5 font-medium text-sh-accent-text hover:bg-sh-accent-soft"
          >
            {prefsSaved ? '已保存并同步' : '保存跳过设置'}
          </button>
        </div>
      )}

      {/* Bookmarks */}
      {bookmarks.length > 0 && (
        <div className="rounded-2xl border border-sh-border bg-sh-surface p-4">
          <div className="mb-2.5 flex items-center gap-1.5 text-xs font-semibold text-sh-fg">
            <BookmarkIcon className="h-4 w-4 text-sh-accent" />
            <span>听书书签（{bookmarks.length}）</span>
          </div>
          <div className="flex flex-wrap gap-2">
            {bookmarks.map((bm) => (
              <div
                key={bm.id}
                className="flex items-center gap-2 rounded-xl border border-sh-border bg-sh-recessed px-3 py-1.5 text-xs"
              >
                <button
                  type="button"
                  onClick={() => void jumpToBookmark(bm)}
                  className="cursor-pointer text-sh-fg hover:text-sh-accent-text"
                >
                  {bm.title || formatDuration(bm.totalPositionSec)}
                </button>
                <button
                  type="button"
                  onClick={() => void removeBookmark(bm.id)}
                  className="cursor-pointer text-sh-tertiary hover:text-sh-danger-text"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </button>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Episode List with 50-episode Chunk Tabs */}
      <div className="rounded-2xl border border-sh-border bg-sh-surface p-5">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2.5">
            <div className="text-sm font-semibold text-sh-heading">章节选集（共 {totalEpisodes} 集）</div>
            {playedCount > 0 && (
              <span className="inline-flex items-center gap-1 rounded-md bg-emerald-500/12 px-2 py-0.5 text-xs tabular-nums text-sh-success-text">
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
            className="flex cursor-pointer items-center gap-1.5 rounded-lg border border-sh-border bg-sh-tint px-3 py-1.5 text-xs text-sh-fg hover:bg-sh-tint-hover"
          >
            <ArrowUpDown className="h-3.5 w-3.5" />
            <span>{order === 'asc' ? '正序' : '倒序'}</span>
          </button>
        </div>

        {chunkTabs.length > 1 && (
          <div className="mb-4 flex flex-wrap gap-1.5">
            {chunkTabs.map((tab) => {
              const tabHasActive =
                !isBookFinished &&
                activeIndexNum !== null &&
                activeIndexNum >= tab.minIndex &&
                activeIndexNum <= tab.maxIndex
              const isSelected = chunkIdx === tab.idx
              const tabColorClass = isSelected
                ? 'bg-sh-accent text-sh-on-accent'
                : tabHasActive
                  ? 'border border-sh-accent-border bg-sh-accent-soft text-sh-accent-text hover:bg-sh-accent-soft'
                  : 'bg-sh-tint text-sh-fg hover:bg-sh-tint-hover'
              return (
                <button
                  key={tab.idx}
                  type="button"
                  onClick={() => setChunkIdx(tab.idx)}
                  className={`inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-2.5 py-1 text-xs font-medium transition ${tabColorClass}`}
                >
                  {!isSelected && tabHasActive && (
                    <span className="h-1.5 w-1.5 rounded-full bg-amber-400" />
                  )}
                  <span>{tab.label}</span>
                </button>
              )
            })}
          </div>
        )}

        <div className="divide-y divide-sh-border-subtle">
          {episodes.map((ep) => {
            const state = getEpisodePlaybackState(ep)
            const rowClass =
              state === 'current'
                ? 'bg-sh-accent-soft text-sh-accent-text'
                : state === 'lastPlayed'
                  ? 'bg-sh-accent-soft text-sh-accent-text hover:bg-sh-accent-soft'
                  : state === 'played'
                    ? 'text-sh-secondary hover:bg-sh-tint hover:text-sh-fg'
                    : 'text-sh-fg hover:bg-sh-tint'
            const indexClass =
              state === 'current' || state === 'lastPlayed'
                ? 'text-sh-accent'
                : state === 'played'
                  ? 'text-sh-tertiary'
                  : 'text-sh-tertiary'
            const isManualPlayed = playedSet.has(ep.id)
            return (
              <div
                key={ep.id}
                className={`group flex w-full items-center justify-between gap-2 rounded-lg px-3 py-2.5 text-left text-sm transition ${rowClass}`}
              >
                <button
                  type="button"
                  onClick={() => void playBookEpisode(book, ep)}
                  className="flex min-w-0 flex-1 cursor-pointer items-center gap-3 text-left"
                >
                  <span className="flex w-4 shrink-0 items-center justify-center">
                    {state === 'current' ? (
                      playing ? (
                        <Volume2 className="h-3.5 w-3.5 text-sh-accent" />
                      ) : (
                        <Play className="h-3.5 w-3.5 fill-current text-sh-accent" />
                      )
                    ) : state === 'lastPlayed' ? (
                      <Play className="h-3.5 w-3.5 fill-current text-sh-accent" />
                    ) : state === 'played' ? (
                      <CheckCircle2 className="h-3.5 w-3.5 text-sh-success-text/75" />
                    ) : (
                      <span className="h-1.5 w-1.5 rounded-full bg-sh-tint" />
                    )}
                  </span>
                  <span className={`w-10 shrink-0 text-xs tabular-nums ${indexClass}`}>
                    #{ep.indexNum}
                  </span>
                  <span className="truncate font-medium">{ep.title}</span>
                  {state === 'current' && (
                    <span className="shrink-0 rounded bg-sh-accent-soft px-1.5 py-0.5 text-[10px] font-medium text-sh-accent-text">
                      {playing ? '正在播放' : '已暂停'}
                    </span>
                  )}
                  {state === 'lastPlayed' && (
                    <span className="shrink-0 rounded bg-sh-accent-soft px-1.5 py-0.5 text-[10px] text-sh-accent-text">
                      上次听到
                      {book.progress && book.progress.episodePositionSec > 0
                        ? ` · ${formatDuration(book.progress.episodePositionSec)}`
                        : ''}
                    </span>
                  )}
                </button>
                <div className="flex shrink-0 items-center gap-1.5">
                  {ep.indexNum > 1 && (
                    <button
                      type="button"
                      title="将此集之前全部标为已播"
                      onClick={(e) => {
                        e.stopPropagation()
                        void markUpToEpisodePlayed(ep)
                      }}
                      className="cursor-pointer rounded bg-sh-tint px-1.5 py-0.5 text-[10px] text-sh-secondary opacity-0 transition hover:bg-sh-tint-hover hover:text-sh-fg group-hover:opacity-100 focus:opacity-100"
                    >
                      此前已播
                    </button>
                  )}
                  <button
                    type="button"
                    title={isManualPlayed ? '取消已播标记' : '标记此集已播'}
                    onClick={(e) => {
                      e.stopPropagation()
                      void toggleEpisodePlayed(ep)
                    }}
                    className={`cursor-pointer rounded px-1.5 py-0.5 text-[10px] transition ${
                      isManualPlayed
                        ? 'bg-sh-success-soft text-sh-success-text hover:opacity-90'
                        : 'bg-sh-tint text-sh-secondary opacity-0 hover:bg-sh-tint-hover hover:text-sh-fg group-hover:opacity-100 focus:opacity-100'
                    }`}
                  >
                    {isManualPlayed ? '已播' : '标已播'}
                  </button>
                  <span className="ml-1 text-xs tabular-nums text-sh-tertiary">
                    {ep.duration > 0 ? formatDuration(ep.duration) : ep.suffix.toUpperCase()}
                  </span>
                </div>
              </div>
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
