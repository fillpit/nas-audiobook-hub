import { useEffect, useState } from 'react'
import { Edit3, RefreshCw, Search, Sparkles, Trash2 } from 'lucide-react'
import { api, formatBytes, formatTotalHours, type Book } from '../../api/client'
import { BookCover } from '../../components/BookCover'
import { BookEditModal } from '../../components/BookEditModal'
import { BookScrapeModal } from '../../components/BookScrapeModal'
import { usePlayerStore } from '../../stores/usePlayerStore'

export function AdminLibraryPage({ onOpenBook }: { onOpenBook: (bookId: string) => void }) {
  const updateBookLocally = usePlayerStore((s) => s.updateBookLocally)
  const [books, setBooks] = useState<Book[]>([])
  const [query, setQuery] = useState('')
  const [loading, setLoading] = useState(true)
  const [scanning, setScanning] = useState(false)
  const [scanMsg, setScanMsg] = useState('')
  const [scrapeTarget, setScrapeTarget] = useState<Book | null>(null)
  const [editTarget, setEditTarget] = useState<Book | null>(null)

  const loadBooks = async () => {
    setLoading(true)
    try {
      const res = await api.listBooks({ q: query.trim(), limit: 200, sort: 'recent' })
      setBooks(res.items || [])
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    const t = setTimeout(() => void loadBooks(), 150)
    return () => clearTimeout(t)
  }, [query])

  const rescan = async () => {
    setScanning(true)
    setScanMsg('')
    try {
      const res = await api.rescanLibrary()
      setScanMsg(
        `扫描完成：新增 ${res.summary.added} 本，更新 ${res.summary.updated} 本，清理失效 ${res.summary.removed} 本`,
      )
      void loadBooks()
    } finally {
      setScanning(false)
    }
  }

  const moveToTrash = async (book: Book) => {
    if (!window.confirm(`确定将《${book.title}》整书移入回收站吗？`)) return
    await api.trashBooks([book.id])
    setBooks((prev) => prev.filter((b) => b.id !== book.id))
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
          <h2 className="text-2xl font-bold text-white">书库管理</h2>
          <p className="mt-1 text-xs text-slate-400">查看每本有声书的元数据、快速在线重刮或手工修改</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-500" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索书名 / 作者 / 演播..."
              className="w-56 rounded-xl border border-white/10 bg-[#141923] py-2 pl-9 pr-3 text-xs text-white"
            />
          </div>
          <button
            type="button"
            disabled={scanning}
            onClick={() => void rescan()}
            className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-white/10 bg-white/5 px-3.5 py-2 text-xs text-slate-200 hover:bg-white/10 disabled:opacity-50"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${scanning ? 'animate-spin' : ''}`} />
            <span>重扫正式书库</span>
          </button>
        </div>
      </div>

      {scanMsg && (
        <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-300">
          {scanMsg}
        </div>
      )}

      <div className="overflow-x-auto rounded-2xl border border-white/8 bg-[#141923]">
        <table className="w-full text-left text-xs">
          <thead className="border-b border-white/10 text-slate-400">
            <tr>
              <th className="px-4 py-3">书籍</th>
              <th className="px-4 py-3">作者 / 演播者</th>
              <th className="px-4 py-3">集数 / 时长</th>
              <th className="px-4 py-3">刮削状态</th>
              <th className="px-4 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-white/5">
            {loading && (
              <tr>
                <td colSpan={5} className="px-4 py-10 text-center text-slate-500">
                  正在加载书库...
                </td>
              </tr>
            )}
            {!loading && books.length === 0 && (
              <tr>
                <td colSpan={5} className="px-4 py-10 text-center text-slate-500">
                  暂无书籍记录
                </td>
              </tr>
            )}
            {books.map((b) => (
              <tr key={b.id} className="hover:bg-white/[0.02]">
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
                      <div className="font-semibold text-white hover:text-amber-300">{b.title}</div>
                      <div className="max-w-xs truncate font-mono text-[11px] text-slate-500">{b.relDir}</div>
                    </div>
                  </button>
                </td>
                <td className="px-4 py-3 text-slate-300">
                  <div>{b.author || '未知作者'}</div>
                  {b.narrator && <div className="text-[11px] text-slate-500">播讲：{b.narrator}</div>}
                </td>
                <td className="px-4 py-3 text-slate-300">
                  <div>{b.episodeCount} 集 · {formatTotalHours(b.totalDuration)}</div>
                  <div className="text-[11px] text-slate-500">{formatBytes(b.totalSize)}</div>
                </td>
                <td className="px-4 py-3">
                  <span
                    className={`rounded px-2 py-0.5 text-[10px] ${
                      b.scrapeStatus === 'matched'
                        ? 'bg-emerald-500/15 text-emerald-300'
                        : b.scrapeStatus === 'manual'
                          ? 'bg-sky-500/15 text-sky-300'
                          : 'bg-amber-500/15 text-amber-300'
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
                      className="cursor-pointer rounded-lg bg-white/5 p-1.5 text-amber-300 hover:bg-white/10"
                    >
                      <Sparkles className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={() => setEditTarget(b)}
                      title="编辑元数据"
                      className="cursor-pointer rounded-lg bg-white/5 p-1.5 text-slate-300 hover:bg-white/10"
                    >
                      <Edit3 className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={() => void moveToTrash(b)}
                      title="移入回收站"
                      className="cursor-pointer rounded-lg bg-white/5 p-1.5 text-red-400 hover:bg-red-500/15"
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
