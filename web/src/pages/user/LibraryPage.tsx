import { useEffect, useState } from 'react'
import { Search, X } from 'lucide-react'
import { api, type Book } from '../../api/client'
import { BookCard } from '../../components/BookCard'
import { useSyncInvalidation } from '../../hooks/useSyncInvalidation'
import { usePlayerStore } from '../../stores/usePlayerStore'

export function LibraryPage({
  initialAuthor = '',
  initialNarrator = '',
  onClearFacet,
  onOpenBook,
}: {
  initialAuthor?: string
  initialNarrator?: string
  onClearFacet: () => void
  onOpenBook: (bookId: string) => void
}) {
  const resumeBook = usePlayerStore((s) => s.resumeBook)
  const [query, setQuery] = useState('')
  const [progressFilter, setProgressFilter] = useState<'all' | 'in_progress' | 'unstarted' | 'finished'>('all')
  const [sort, setSort] = useState<'recent' | 'title' | 'duration' | 'episodes'>('recent')
  const [books, setBooks] = useState<Book[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)

  const loadBooks = (silent = false) => {
    if (!silent) setLoading(true)
    return api
      .listBooks({
        q: query.trim(),
        author: initialAuthor,
        narrator: initialNarrator,
        progress: progressFilter,
        sort,
        limit: 120,
      })
      .then((res) => {
        setBooks(res.items || [])
        setTotal(res.total || 0)
      })
      .finally(() => {
        if (!silent) setLoading(false)
      })
  }

  useEffect(() => {
    let alive = true
    setLoading(true)
    const timer = setTimeout(() => {
      api
        .listBooks({
          q: query.trim(),
          author: initialAuthor,
          narrator: initialNarrator,
          progress: progressFilter,
          sort,
          limit: 120,
        })
        .then((res) => {
          if (!alive) return
          setBooks(res.items || [])
          setTotal(res.total || 0)
        })
        .finally(() => {
          if (alive) setLoading(false)
        })
    }, 150)
    return () => {
      alive = false
      clearTimeout(timer)
    }
  }, [query, progressFilter, sort, initialAuthor, initialNarrator])

  useSyncInvalidation({ scope: 'book' }, () => {
    void loadBooks(true)
  })

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-white">全部书架</h2>
          <p className="mt-1 text-xs text-slate-400">共 {total} 本有声书</p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-500" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜书名 / 作者 / 演播者..."
              className="w-60 rounded-xl border border-white/10 bg-[#141923] py-2 pl-9 pr-3 text-xs text-white placeholder-slate-500"
            />
          </div>

          <select
            value={progressFilter}
            onChange={(e) => setProgressFilter(e.target.value as typeof progressFilter)}
            className="rounded-xl border border-white/10 bg-[#141923] px-3 py-2 text-xs text-slate-200"
          >
            <option value="all">全部状态</option>
            <option value="in_progress">在听中</option>
            <option value="unstarted">未收听</option>
            <option value="finished">已听完</option>
          </select>

          <select
            value={sort}
            onChange={(e) => setSort(e.target.value as typeof sort)}
            className="rounded-xl border border-white/10 bg-[#141923] px-3 py-2 text-xs text-slate-200"
          >
            <option value="recent">最新入库</option>
            <option value="title">按书名</option>
            <option value="episodes">按集数</option>
            <option value="duration">按总时长</option>
          </select>
        </div>
      </div>

      {(initialAuthor || initialNarrator) && (
        <div className="flex items-center gap-2 text-xs">
          <span className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-1.5 text-amber-300">
            {initialAuthor ? `作者：${initialAuthor}` : `演播者：${initialNarrator}`}
          </span>
          <button
            type="button"
            onClick={onClearFacet}
            className="flex cursor-pointer items-center gap-1 rounded-lg bg-white/5 px-2.5 py-1.5 text-slate-400 hover:text-white"
          >
            <X className="h-3.5 w-3.5" />
            <span>清除筛选</span>
          </button>
        </div>
      )}

      {loading ? (
        <div className="py-12 text-center text-sm text-slate-500">正在加载书架...</div>
      ) : books.length === 0 ? (
        <div className="rounded-2xl border border-white/8 bg-[#141923]/60 py-16 text-center text-sm text-slate-500">
          没有符合条件的有声书
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
          {books.map((b) => (
            <BookCard
              key={b.id}
              book={b}
              onOpen={(bk) => onOpenBook(bk.id)}
              onResume={(bk) => void resumeBook(bk)}
            />
          ))}
        </div>
      )}
    </div>
  )
}
