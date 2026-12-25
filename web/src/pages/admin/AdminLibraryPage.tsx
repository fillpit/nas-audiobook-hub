import { useEffect, useState } from 'react'
import { Edit3, RefreshCw, Search, Sparkles, Trash2 } from 'lucide-react'
import { api, formatBytes, formatTotalHours, type Book } from '../../api/client'
import { BookCover } from '../../components/BookCover'
import { BookEditModal } from '../../components/BookEditModal'
import { BookScrapeModal } from '../../components/BookScrapeModal'
import { Pagination } from '../../components/Pagination'
import { usePlayerStore } from '../../stores/usePlayerStore'

const PAGE_SIZE_OPTIONS = [20, 50, 100, 200]

export function AdminLibraryPage({
  initialQuery = '',
  initialPage = 1,
  initialPageSize = 20,
  onParamsChange,
  onPageChanged,
  onOpenBook,
}: {
  initialQuery?: string
  initialPage?: number
  initialPageSize?: number
  onParamsChange?: (params: { query?: string; pageNum?: number; pageSize?: number }) => void
  onPageChanged?: () => void
  onOpenBook: (bookId: string) => void
}) {
  const updateBookLocally = usePlayerStore((s) => s.updateBookLocally)
  const [books, setBooks] = useState<Book[]>([])
  const [total, setTotal] = useState(0)
  const [query, setQuery] = useState(initialQuery)
  const [page, setPage] = useState(Math.max(1, initialPage))
  const [pageSize, setPageSize] = useState(
    PAGE_SIZE_OPTIONS.includes(initialPageSize) ? initialPageSize : 20,
  )
  const [loading, setLoading] = useState(true)
  const [scanning, setScanning] = useState(false)
  const [scanMsg, setScanMsg] = useState('')
  const [scrapeTarget, setScrapeTarget] = useState<Book | null>(null)
  const [editTarget, setEditTarget] = useState<Book | null>(null)

  useEffect(() => {
    setQuery(initialQuery)
  }, [initialQuery])
  useEffect(() => {
    setPage(Math.max(1, initialPage))
  }, [initialPage])
  useEffect(() => {
    if (PAGE_SIZE_OPTIONS.includes(initialPageSize)) {
      setPageSize(initialPageSize)
    }
  }, [initialPageSize])

  const syncRoute = (next: { query?: string; pageNum?: number; pageSize?: number }) => {
    onParamsChange?.({
      query: (next.query ?? query).trim() || undefined,
      pageNum: next.pageNum ?? page,
      pageSize: next.pageSize ?? pageSize,
    })
  }

  const loadBooks = async (targetPage = page, targetPageSize = pageSize) => {
    setLoading(true)
    try {
      const res = await api.listBooks({
        q: query.trim(),
        offset: (targetPage - 1) * targetPageSize,
        limit: targetPageSize,
        sort: 'recent',
      })
      const items = res.items || []
      const nextTotal = res.total || 0
      setBooks(items)
      setTotal(nextTotal)
      return { items, total: nextTotal }
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    const t = setTimeout(() => void loadBooks(page, pageSize), 150)
    return () => clearTimeout(t)
  }, [query, page, pageSize])

  const rescan = async () => {
    setScanning(true)
    setScanMsg('')
    try {
      const res = await api.rescanLibrary()
      setScanMsg(
        `扫描完成：新增 ${res.summary.added} 本，更新 ${res.summary.updated} 本，清理失效 ${res.summary.removed} 本`,
      )
      void loadBooks(page, pageSize)
    } finally {
      setScanning(false)
    }
  }

  const moveToTrash = async (book: Book) => {
    if (!window.confirm(`确定将《${book.title}》整书移入回收站吗？`)) return
    await api.trashBooks([book.id])
    const res = await loadBooks(page, pageSize)
    if (res && res.items.length === 0 && page > 1) {
      const prevPage = page - 1
      setPage(prevPage)
      syncRoute({ pageNum: prevPage })
    }
  }

  const updateOne = (updated: Book) => {
    setBooks((prev) => prev.map((b) => (b.id === updated.id ? updated : b)))
    setEditTarget((prev) => (prev && prev.id === updated.id ? updated : prev))
    updateBookLocally(updated)
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-sh-heading">书库管理</h2>
          <p className="mt-1 text-xs text-sh-secondary">
            共 {total} 本有声书 · 查看每本有声书的元数据、快速在线重刮或手工修改
          </p>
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
              placeholder="搜索书名 / 作者 / 演播..."
              className="w-56 rounded-xl border border-sh-border bg-sh-surface py-2 pl-9 pr-3 text-xs text-sh-fg placeholder:text-sh-tertiary"
            />
          </div>
          <button
            type="button"
            disabled={scanning}
            onClick={() => void rescan()}
            className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 text-xs text-sh-fg hover:bg-sh-tint-hover disabled:opacity-50"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${scanning ? 'animate-spin' : ''}`} />
            <span>重扫正式书库</span>
          </button>
        </div>
      </div>

      {scanMsg && (
        <div className="rounded-xl border border-sh-success-border bg-sh-success-soft px-4 py-2.5 text-xs text-sh-success-text">
          {scanMsg}
        </div>
      )}

      <div className="overflow-x-auto rounded-2xl border border-sh-border bg-sh-surface">
        <table className="w-full text-left text-xs">
          <thead className="border-b border-sh-border text-sh-secondary">
            <tr>
              <th className="px-4 py-3">书籍</th>
              <th className="px-4 py-3">作者 / 演播者</th>
              <th className="px-4 py-3">集数 / 时长</th>
              <th className="px-4 py-3">刮削状态</th>
              <th className="px-4 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-sh-border-subtle">
            {loading && (
              <tr>
                <td colSpan={5} className="px-4 py-10 text-center text-sh-tertiary">
                  正在加载书库...
                </td>
              </tr>
            )}
            {!loading && books.length === 0 && (
              <tr>
                <td colSpan={5} className="px-4 py-10 text-center text-sh-tertiary">
                  暂无书籍记录
                </td>
              </tr>
            )}
            {books.map((b) => (
              <tr key={b.id} className="hover:bg-sh-surface-hover/60">
                <td className="px-4 py-3">
                  <button
                    type="button"
                    onClick={() => onOpenBook(b.id)}
                    className="flex cursor-pointer items-center gap-3 text-left"
                  >
                    <BookCover
                      bookId={b.id}
                      title={b.title}
                      coverArtId={b.coverArtId}
                      size={128}
                      className="h-10 w-10 shrink-0 rounded-lg object-cover"
                    />
                    <div className="min-w-0">
                      <div className="font-semibold text-sh-heading hover:text-sh-accent-text">{b.title}</div>
                      <div className="max-w-xs truncate font-mono text-[11px] text-sh-tertiary">{b.relDir}</div>
                    </div>
                  </button>
                </td>
                <td className="px-4 py-3 text-sh-fg">
                  <div>{b.author || '未知作者'}</div>
                  {b.narrator && <div className="text-[11px] text-sh-secondary">播讲：{b.narrator}</div>}
                </td>
                <td className="px-4 py-3 text-sh-fg">
                  <div>{b.episodeCount} 集 · {formatTotalHours(b.totalDuration)}</div>
                  <div className="text-[11px] text-sh-secondary">{formatBytes(b.totalSize)}</div>
                </td>
                <td className="px-4 py-3">
                  <span
                    className={`rounded px-2 py-0.5 text-[10px] ${
                      b.scrapeStatus === 'matched'
                        ? 'bg-sh-success-soft text-sh-success-text'
                        : b.scrapeStatus === 'manual'
                          ? 'bg-sh-info-soft text-sh-info-text'
                          : 'bg-sh-warning-soft text-sh-warning-text'
                    }`}
                  >
                    {b.scrapeStatus} {b.scrapeSource ? `(${b.scrapeSource})` : ''}
                  </span>
                </td>
                <td className="px-4 py-3 text-right">
                  <div className="inline-flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => setScrapeTarget(b)}
                      title="在线搜索重刮"
                      className="cursor-pointer rounded-lg bg-sh-tint p-1.5 text-sh-accent-text hover:bg-sh-tint-hover"
                    >
                      <Sparkles className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={() => setEditTarget(b)}
                      title="编辑元数据"
                      className="cursor-pointer rounded-lg bg-sh-tint p-1.5 text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading"
                    >
                      <Edit3 className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={() => void moveToTrash(b)}
                      title="移入回收站"
                      className="cursor-pointer rounded-lg bg-sh-tint p-1.5 text-sh-danger-text hover:bg-sh-danger-soft"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <Pagination
        page={page}
        pageSize={pageSize}
        total={total}
        unit="本"
        pageSizeOptions={PAGE_SIZE_OPTIONS}
        disabled={loading}
        onPageChange={(nextPage) => {
          setPage(nextPage)
          syncRoute({ pageNum: nextPage })
          onPageChanged?.()
        }}
        onPageSizeChange={(nextSize) => {
          setPageSize(nextSize)
          setPage(1)
          syncRoute({ pageNum: 1, pageSize: nextSize })
          onPageChanged?.()
        }}
      />

      <BookScrapeModal
        book={scrapeTarget}
        onClose={() => setScrapeTarget(null)}
        onApplied={updateOne}
      />
      <BookEditModal
        book={editTarget}
        onClose={() => setEditTarget(null)}
        onSaved={updateOne}
      />
    </div>
  )
}
