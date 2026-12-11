import { useEffect, useState } from 'react'
import { Check, Folder, Search, Upload, X } from 'lucide-react'
import { api, scraperSourceLabel, type Book, type BookCandidate, type BrowseDirsResult } from '../api/client'

export function ScrapeModal({
  book,
  onClose,
  onApplied,
}: {
  book: Book
  onClose: () => void
  onApplied: (updated: Book) => void
}) {
  const [title, setTitle] = useState(book.title)
  const [author, setAuthor] = useState(book.author === '未知作者' ? '' : book.author)
  const [narrator, setNarrator] = useState(book.narrator)
  const [loading, setLoading] = useState(false)
  const [applying, setApplying] = useState(false)
  const [items, setItems] = useState<BookCandidate[]>([])
  const [queriedSources, setQueriedSources] = useState<string[] | null>(null)
  const [sourceErrors, setSourceErrors] = useState<Record<string, string>>({})
  const [error, setError] = useState('')

  const runSearch = async () => {
    setLoading(true)
    setError('')
    setSourceErrors({})
    try {
      const res = await api.scraperSearch(title, author, narrator)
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
    void runSearch()
  }, [])

  const apply = async (cand: BookCandidate) => {
    setApplying(true)
    try {
      const res = await api.applyBookScrape(book.id, cand)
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
            onClick={() => void runSearch()}
            disabled={loading}
            className="flex cursor-pointer items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3 py-2 text-sm font-medium text-slate-950 hover:bg-amber-400 disabled:opacity-60"
          >
            <Search className="h-4 w-4" />
            <span>{loading ? '搜索中...' : '搜索'}</span>
          </button>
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
                : '未找到在线结果，可调整关键词重试或使用「编辑元数据」手工填写'}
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

export function EditBookModal({
  book,
  onClose,
  onSaved,
}: {
  book: Book
  onClose: () => void
  onSaved: (updated: Book) => void
}) {
  const [form, setForm] = useState({
    title: book.title,
    author: book.author,
    narrator: book.narrator,
    series: book.series,
    seriesSeq: book.seriesSeq,
    year: book.year || 0,
    genre: book.genre,
    description: book.description,
    skipIntroSec: book.skipIntroSec || 0,
    skipOutroSec: book.skipOutroSec || 0,
  })
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState('')

  const save = async () => {
    setSaving(true)
    setErr('')
    try {
      const res = await api.updateBookMetadata(book.id, form)
      onSaved(res.book)
      onClose()
    } catch (e) {
      setErr(e instanceof Error ? e.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  const handleCoverUpload = async (file: File | undefined) => {
    if (!file) return
    setSaving(true)
    try {
      const res = await api.uploadBookCover(book.id, file)
      onSaved(res.book)
    } catch (e) {
      setErr(e instanceof Error ? e.message : '封面上传失败')
    } finally {
      setSaving(false)
    }
  }

  return (
    <div role="dialog" aria-modal="true" className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4">
      <div className="flex max-h-[90vh] w-full max-w-xl flex-col rounded-2xl border border-white/10 bg-[#141923] shadow-2xl">
        <div className="flex items-center justify-between border-b border-white/10 px-5 py-4">
          <h3 className="text-base font-semibold text-white">编辑书籍元数据与封面</h3>
          <button type="button" onClick={onClose} className="cursor-pointer text-slate-400 hover:text-white">
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="sh-scroll space-y-3 p-5 text-sm">
          <div className="grid grid-cols-2 gap-3">
            <label className="block">
              <span className="mb-1 block text-xs text-slate-400">书名</span>
              <input
                value={form.title}
                onChange={(e) => setForm({ ...form, title: e.target.value })}
                className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-slate-400">作者</span>
              <input
                value={form.author}
                onChange={(e) => setForm({ ...form, author: e.target.value })}
                className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-slate-400">演播者 / 主播</span>
              <input
                value={form.narrator}
                onChange={(e) => setForm({ ...form, narrator: e.target.value })}
                className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-slate-400">分类 / 题材</span>
              <input
                value={form.genre}
                onChange={(e) => setForm({ ...form, genre: e.target.value })}
                className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-slate-400">系列</span>
              <input
                value={form.series}
                onChange={(e) => setForm({ ...form, series: e.target.value })}
                className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-slate-400">年份</span>
              <input
                type="number"
                value={form.year || ''}
                onChange={(e) => setForm({ ...form, year: Number(e.target.value) || 0 })}
                className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-slate-400">跳过片头（秒）</span>
              <input
                type="number"
                min={0}
                value={form.skipIntroSec}
                onChange={(e) => setForm({ ...form, skipIntroSec: Number(e.target.value) || 0 })}
                className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>
            <label className="block">
              <span className="mb-1 block text-xs text-slate-400">跳过片尾（秒）</span>
              <input
                type="number"
                min={0}
                value={form.skipOutroSec}
                onChange={(e) => setForm({ ...form, skipOutroSec: Number(e.target.value) || 0 })}
                className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>
          </div>

          <label className="block">
            <span className="mb-1 block text-xs text-slate-400">简介</span>
            <textarea
              rows={3}
              value={form.description}
              onChange={(e) => setForm({ ...form, description: e.target.value })}
              className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-white"
            />
          </label>

          <div className="flex items-center justify-between rounded-xl border border-white/10 bg-black/20 p-3">
            <span className="text-xs text-slate-400">上传自定义封面（JPG / PNG / WebP）</span>
            <label className="flex cursor-pointer items-center gap-1.5 rounded-lg bg-white/10 px-3 py-1.5 text-xs text-white hover:bg-white/15">
              <Upload className="h-3.5 w-3.5" />
              <span>选择图片</span>
              <input
                type="file"
                accept="image/*"
                className="hidden"
                onChange={(e) => void handleCoverUpload(e.target.files?.[0])}
              />
            </label>
          </div>

          {err && <div className="text-xs text-red-400">{err}</div>}
        </div>

        <div className="flex justify-end gap-2 border-t border-white/10 px-5 py-3">
          <button
            type="button"
            onClick={onClose}
            className="cursor-pointer rounded-lg border border-white/10 px-4 py-2 text-xs text-slate-300 hover:bg-white/5"
          >
            取消
          </button>
          <button
            type="button"
            disabled={saving}
            onClick={() => void save()}
            className="cursor-pointer rounded-lg bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400 disabled:opacity-60"
          >
            {saving ? '保存中...' : '保存修改'}
          </button>
        </div>
      </div>
    </div>
  )
}

export function DirectoryBrowserModal({
  onSelect,
  onClose,
}: {
  onSelect: (path: string) => void
  onClose: () => void
}) {
  const [data, setData] = useState<BrowseDirsResult | null>(null)
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState('')

  const load = async (p = '') => {
    setLoading(true)
    setErr('')
    try {
      const res = await api.browseDirs(p)
      setData(res)
    } catch (e) {
      setErr(e instanceof Error ? e.message : '读取目录失败')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void load()
  }, [])

  return (
    <div role="dialog" aria-modal="true" className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4">
      <div className="flex max-h-[82vh] w-full max-w-xl flex-col rounded-2xl border border-white/10 bg-[#141923] shadow-2xl">
        <div className="flex items-center justify-between border-b border-white/10 px-5 py-4">
          <h3 className="text-base font-semibold text-white">选择下载监控目录</h3>
          <button type="button" onClick={onClose} className="cursor-pointer text-slate-400 hover:text-white">
            <X className="h-5 w-5" />
          </button>
        </div>

        {data && (
          <div className="border-b border-white/10 px-4 py-2.5 text-xs">
            <div className="flex flex-wrap gap-1.5 pb-2">
              {data.quickPaths.map((q) => (
                <button
                  key={q.path}
                  type="button"
                  onClick={() => void load(q.path)}
                  className="cursor-pointer rounded-md bg-white/5 px-2 py-1 text-slate-300 hover:bg-white/10"
                >
                  {q.label}
                </button>
              ))}
            </div>
            <div className="flex items-center justify-between gap-2 rounded-lg bg-black/30 px-3 py-2 text-slate-200">
              <span className="truncate font-mono">{data.current.path}</span>
              {data.current.parent && (
                <button
                  type="button"
                  onClick={() => void load(data.current.parent)}
                  className="shrink-0 cursor-pointer text-amber-400 hover:underline"
                >
                  上级目录
                </button>
              )}
            </div>
            {!data.current.canSelect && data.current.selectBlockedReason && (
              <div className="mt-1.5 text-amber-400">{data.current.selectBlockedReason}</div>
            )}
          </div>
        )}

        {err && <div className="px-4 py-2 text-xs text-red-400">{err}</div>}

        <div className="sh-scroll flex-1 space-y-1 p-3">
          {loading && <div className="py-8 text-center text-xs text-slate-400">正在读取...</div>}
          {data?.entries.map((ent) => (
            <button
              key={ent.path}
              type="button"
              onClick={() => void load(ent.path)}
              className="flex w-full cursor-pointer items-center justify-between rounded-lg px-3 py-2 text-left text-sm text-slate-200 hover:bg-white/5"
            >
              <span className="flex items-center gap-2 truncate">
                <Folder className="h-4 w-4 shrink-0 text-amber-400/80" />
                <span className="truncate">{ent.name}</span>
              </span>
              {!ent.canSelect && (
                <span className="text-[11px] text-slate-500">不可选</span>
              )}
            </button>
          ))}
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-white/10 px-5 py-3">
          <button
            type="button"
            onClick={onClose}
            className="cursor-pointer rounded-lg border border-white/10 px-4 py-2 text-xs text-slate-300 hover:bg-white/5"
          >
            取消
          </button>
          <button
            type="button"
            disabled={!data?.current.canSelect}
            onClick={() => {
              if (data?.current.canSelect) {
                onSelect(data.current.path)
                onClose()
              }
            }}
            className="flex cursor-pointer items-center gap-1 rounded-lg bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400 disabled:opacity-40"
          >
            <Check className="h-3.5 w-3.5" />
            <span>选择当前目录</span>
          </button>
        </div>
      </div>
    </div>
  )
}
