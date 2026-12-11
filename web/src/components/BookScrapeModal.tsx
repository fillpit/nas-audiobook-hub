import { useEffect, useState } from 'react'
import { Search, X } from 'lucide-react'
import { api, scraperSourceLabel, type Book, type BookCandidate } from '../api/client'

export function BookScrapeModal({
  book,
  onClose,
  onApplied,
}: {
  book: Book | null
  onClose: () => void
  onApplied: (updated: Book) => void
}) {
  const [title, setTitle] = useState('')
  const [author, setAuthor] = useState('')
  const [narrator, setNarrator] = useState('')
  const [loading, setLoading] = useState(false)
  const [applying, setApplying] = useState(false)
  const [renameDir, setRenameDir] = useState(true)
  const [items, setItems] = useState<BookCandidate[]>([])
  const [queriedSources, setQueriedSources] = useState<string[] | null>(null)
  const [sourceErrors, setSourceErrors] = useState<Record<string, string>>({})
  const [error, setError] = useState('')

  const runSearch = async (t: string, a: string, n: string) => {
    if (!t.trim()) return
    setLoading(true)
    setError('')
    setSourceErrors({})
    try {
      const res = await api.scraperSearch(t, a, n)
      setItems(res.items || [])
      setQueriedSources(res.queriedSources ?? null)
      setSourceErrors(res.sourceErrors || {})
    } catch (e) {
      setError(e instanceof Error ? e.message : '搜索失败')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (!book) return
    const t = book.title
    const a = book.author === '未知作者' ? '' : book.author
    const n = book.narrator
    setTitle(t)
    setAuthor(a)
    setNarrator(n)
    void runSearch(t, a, n)
  }, [book?.id])

  if (!book) return null

  const apply = async (cand: BookCandidate) => {
    setApplying(true)
    try {
      const res = await api.applyBookScrape(book.id, cand, renameDir)
      onApplied(res.book)
      onClose()
    } catch (e) {
      setError(e instanceof Error ? e.message : '应用失败')
    } finally {
      setApplying(false)
    }
  }

  return (
    <div role="dialog" aria-modal="true" className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4">
      <div className="flex max-h-[85vh] w-full max-w-2xl flex-col rounded-2xl border border-white/10 bg-[#141923] shadow-2xl">
        <div className="flex items-center justify-between border-b border-white/10 px-5 py-4">
          <h3 className="text-base font-semibold text-white">在线刮削匹配 · {book.title}</h3>
          <button type="button" onClick={onClose} className="cursor-pointer text-slate-400 hover:text-white">
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="grid grid-cols-1 gap-2 border-b border-white/10 p-4 sm:grid-cols-4">
          <input
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder="书名"
            className="rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-sm text-white"
          />
          <input
            value={author}
            onChange={(e) => setAuthor(e.target.value)}
            placeholder="原著作者（可选）"
            className="rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-sm text-white"
          />
          <input
            value={narrator}
            onChange={(e) => setNarrator(e.target.value)}
            placeholder="演播者（可选）"
            className="rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-sm text-white"
          />
          <button
            type="button"
            onClick={() => void runSearch(title, author, narrator)}
            disabled={loading}
            className="flex cursor-pointer items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3 py-2 text-sm font-medium text-slate-950 hover:bg-amber-400 disabled:opacity-60"
          >
            <Search className="h-4 w-4" />
            <span>{loading ? '搜索中...' : '搜索'}</span>
          </button>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-white/10 bg-black/20 px-4 py-2 text-xs">
          <label className="flex cursor-pointer items-center gap-2 text-slate-300">
            <input
              type="checkbox"
              checked={renameDir}
              onChange={(e) => setRenameDir(e.target.checked)}
              className="accent-amber-500"
            />
            <span>应用后同步重命名书库磁盘目录（按 演播者/书名 整理）</span>
          </label>
          <span className="max-w-xs truncate font-mono text-[11px] text-slate-500" title={book.relDir}>
            当前：{book.relDir}
          </span>
        </div>

        {error && <div className="px-4 pt-3 text-xs text-red-400">{error}</div>}
        {Object.keys(sourceErrors).length > 0 && !loading && (
          <div className="mx-4 mt-3 rounded-lg border border-amber-500/25 bg-amber-500/10 px-3 py-2 text-[11px] text-amber-200">
            部分刮削源请求异常：{Object.entries(sourceErrors).map(([k, v]) => `${scraperSourceLabel(k)}（${v}）`).join('；')}
          </div>
        )}

        <div className="sh-scroll flex-1 space-y-2.5 p-4">
          {items.length === 0 && !loading && (
            <div className="py-10 text-center text-sm text-slate-500">
              {queriedSources !== null && queriedSources.length === 0
                ? '当前未启用任何在线刮削源，请前往「系统设置」开启'
                : '未找到在线结果，可调整关键词重试或使用「编辑信息」手工填写'}
            </div>
          )}
          {items.map((c, i) => (
            <div
              key={`${c.source}-${c.sourceId}-${i}`}
              className="flex items-start justify-between gap-3 rounded-xl border border-white/8 bg-black/25 p-3"
            >
              <div className="flex min-w-0 gap-3">
                {c.coverUrl ? (
                  <img src={c.coverUrl} alt={c.title} className="h-16 w-16 shrink-0 rounded-lg object-cover" />
                ) : (
                  <div className="h-16 w-16 shrink-0 rounded-lg bg-slate-800" />
                )}
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className="truncate text-sm font-semibold text-white">{c.title}</span>
                    <span className="shrink-0 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-300">
                      {scraperSourceLabel(c.source)} · {c.confidence}%
                    </span>
                  </div>
                  <div className="mt-0.5 text-xs text-slate-400">
                    {c.author ? `作者：${c.author}` : ''} {c.narrator ? `· 演播：${c.narrator}` : ''}{' '}
                    {c.year > 0 ? `· ${c.year}` : ''}
                  </div>
                  {c.description && (
                    <div className="mt-1 line-clamp-2 text-xs text-slate-500">{c.description}</div>
                  )}
                </div>
              </div>
              <button
                type="button"
                disabled={applying}
                onClick={() => void apply(c)}
                className="shrink-0 cursor-pointer rounded-lg bg-amber-500/90 px-3 py-1.5 text-xs font-semibold text-slate-950 hover:bg-amber-400"
              >
                应用
              </button>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
