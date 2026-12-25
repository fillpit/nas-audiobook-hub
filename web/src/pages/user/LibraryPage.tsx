import { useEffect, useState } from 'react'
import { Search, X } from 'lucide-react'
import { api, type Book } from '../../api/client'
import { BookCard } from '../../components/BookCard'
import { Pagination } from '../../components/Pagination'
import { useSyncInvalidation } from '../../hooks/useSyncInvalidation'
import type { LibraryProgressFilter, LibrarySort } from '../../hooks/useRoute'
import { usePlayerStore } from '../../stores/usePlayerStore'

const PAGE_SIZE_OPTIONS = [24, 48, 96, 120]

export function LibraryPage({
  initialAuthor = '',
  initialNarrator = '',
  initialQuery = '',
  initialProgress = 'all',
  initialSort = 'recent',
  initialPage = 1,
  initialPageSize = 24,
  onParamsChange,
  onPageChanged,
  onClearFacet,
  onOpenBook,
}: {
  initialAuthor?: string
  initialNarrator?: string
  initialQuery?: string
  initialProgress?: LibraryProgressFilter
  initialSort?: LibrarySort
  initialPage?: number
  initialPageSize?: number
  onParamsChange?: (params: {
    author?: string
    narrator?: string
    query?: string
    progress?: LibraryProgressFilter
    sort?: LibrarySort
    pageNum?: number
    pageSize?: number
  }) => void
  onPageChanged?: () => void
  onClearFacet: () => void
  onOpenBook: (bookId: string) => void
}) {
  const resumeBook = usePlayerStore((s) => s.resumeBook)
  const [query, setQuery] = useState(initialQuery)
  const [progressFilter, setProgressFilter] = useState<LibraryProgressFilter>(initialProgress)
  const [sort, setSort] = useState<LibrarySort>(initialSort)
  const [page, setPage] = useState(Math.max(1, initialPage))
  const [pageSize, setPageSize] = useState(
    PAGE_SIZE_OPTIONS.includes(initialPageSize) ? initialPageSize : 24,
  )
  const [books, setBooks] = useState<Book[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    setQuery(initialQuery)
  }, [initialQuery])
  useEffect(() => {
    setProgressFilter(initialProgress)
  }, [initialProgress])
  useEffect(() => {
    setSort(initialSort)
  }, [initialSort])
  useEffect(() => {
    setPage(Math.max(1, initialPage))
  }, [initialPage])
  useEffect(() => {
    if (PAGE_SIZE_OPTIONS.includes(initialPageSize)) {
      setPageSize(initialPageSize)
    }
  }, [initialPageSize])

  const syncRoute = (next: {
    query?: string
    progress?: LibraryProgressFilter
    sort?: LibrarySort
    pageNum?: number
    pageSize?: number
  }) => {
    onParamsChange?.({
      author: initialAuthor || undefined,
      narrator: initialNarrator || undefined,
      query: (next.query ?? query).trim() || undefined,
      progress: next.progress ?? progressFilter,
      sort: next.sort ?? sort,
      pageNum: next.pageNum ?? page,
      pageSize: next.pageSize ?? pageSize,
    })
  }

  const loadBooks = (silent = false) => {
    if (!silent) setLoading(true)
    const offset = (page - 1) * pageSize
    return api
      .listBooks({
        q: query.trim(),
        author: initialAuthor,
        narrator: initialNarrator,
        progress: progressFilter,
        sort,
        offset,
        limit: pageSize,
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
      const offset = (page - 1) * pageSize
      api
        .listBooks({
          q: query.trim(),
          author: initialAuthor,
          narrator: initialNarrator,
          progress: progressFilter,
          sort,
          offset,
          limit: pageSize,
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
  }, [query, progressFilter, sort, initialAuthor, initialNarrator, page, pageSize])

  useSyncInvalidation({ scope: 'book' }, () => {
    void loadBooks(true)
  })

  const handlePageChange = (nextPage: number) => {
    setPage(nextPage)
    syncRoute({ pageNum: nextPage })
    onPageChanged?.()
  }

  const handlePageSizeChange = (nextSize: number) => {
    setPageSize(nextSize)
    setPage(1)
    syncRoute({ pageNum: 1, pageSize: nextSize })
    onPageChanged?.()
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-sh-heading">全部书架</h2>
          <p className="mt-1 text-xs text-sh-secondary">共 {total} 本有声书</p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-sh-tertiary" />
            <input
              value={query}
              onChange={(e) => {
                const v = e.target.value
                setQuery(v)
                setPage(1)
                syncRoute({ query: v, pageNum: 1 })
              }}
              placeholder="搜书名 / 作者 / 演播者..."
              className="w-60 rounded-xl border border-sh-border bg-sh-surface py-2 pl-9 pr-3 text-xs text-sh-fg placeholder:text-sh-tertiary"
            />
          </div>

          <select
            value={progressFilter}
            onChange={(e) => {
              const v = e.target.value as LibraryProgressFilter
              setProgressFilter(v)
              setPage(1)
              syncRoute({ progress: v, pageNum: 1 })
            }}
            className="rounded-xl border border-sh-border bg-sh-surface px-3 py-2 text-xs text-sh-fg"
          >
            <option value="all" className="bg-sh-elevated text-sh-fg">全部状态</option>
            <option value="in_progress" className="bg-sh-elevated text-sh-fg">在听中</option>
            <option value="unstarted" className="bg-sh-elevated text-sh-fg">未收听</option>
            <option value="finished" className="bg-sh-elevated text-sh-fg">已听完</option>
          </select>

          <select
            value={sort}
            onChange={(e) => {
              const v = e.target.value as LibrarySort
              setSort(v)
              setPage(1)
              syncRoute({ sort: v, pageNum: 1 })
            }}
            className="rounded-xl border border-sh-border bg-sh-surface px-3 py-2 text-xs text-sh-fg"
          >
            <option value="recent" className="bg-sh-elevated text-sh-fg">最新入库</option>
            <option value="title" className="bg-sh-elevated text-sh-fg">按书名</option>
            <option value="episodes" className="bg-sh-elevated text-sh-fg">按集数</option>
            <option value="duration" className="bg-sh-elevated text-sh-fg">按总时长</option>
          </select>
        </div>
      </div>

      {(initialAuthor || initialNarrator) && (
        <div className="flex items-center gap-2 text-xs">
          <span className="rounded-lg border border-sh-accent-border bg-sh-accent-soft px-3 py-1.5 text-sh-accent-text">
            {initialAuthor ? `作者：${initialAuthor}` : `演播者：${initialNarrator}`}
          </span>
          <button
            type="button"
            onClick={() => {
              setPage(1)
              onClearFacet()
            }}
            className="flex cursor-pointer items-center gap-1 rounded-lg bg-sh-tint px-2.5 py-1.5 text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading"
          >
            <X className="h-3.5 w-3.5" />
            <span>清除筛选</span>
          </button>
        </div>
      )}

      {loading ? (
        <div className="py-12 text-center text-sm text-sh-tertiary">正在加载书架...</div>
      ) : books.length === 0 ? (
        <div className="rounded-2xl border border-sh-border bg-sh-surface-soft py-16 text-center text-sm text-sh-tertiary">
          没有符合条件的有声书
        </div>
      ) : (
        <>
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

          <Pagination
            page={page}
            pageSize={pageSize}
            total={total}
            unit="本"
            pageSizeOptions={PAGE_SIZE_OPTIONS}
            disabled={loading}
            onPageChange={handlePageChange}
            onPageSizeChange={handlePageSizeChange}
          />
        </>
      )}
    </div>
  )
}
