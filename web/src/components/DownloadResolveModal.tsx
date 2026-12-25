import { useEffect, useState } from 'react'
import { Edit3, Search, Sparkles, X } from 'lucide-react'
import { api, scraperSourceLabel, type Book, type BookCandidate } from '../api/client'

export interface DownloadResolveTarget {
  srcDir: string
  dirName: string
  displayName?: string
  guessTitle: string
  guessAuthor: string
  guessNarrator: string
  reason?: string
}

export function DownloadResolveModal({
  target,
  onClose,
  onResolved,
}: {
  target: DownloadResolveTarget | null
  onClose: () => void
  onResolved: (book: Book) => void
}) {
  const [tab, setTab] = useState<'scrape' | 'manual'>('scrape')

  // Search form state
  const [searchTitle, setSearchTitle] = useState('')
  const [searchAuthor, setSearchAuthor] = useState('')
  const [searchNarrator, setSearchNarrator] = useState('')
  const [searching, setSearching] = useState(false)
  const [candidates, setCandidates] = useState<BookCandidate[]>([])
  const [queriedSources, setQueriedSources] = useState<string[] | null>(null)
  const [sourceErrors, setSourceErrors] = useState<Record<string, string>>({})

  // Manual form state
  const [title, setTitle] = useState('')
  const [author, setAuthor] = useState('')
  const [narrator, setNarrator] = useState('')
  const [series, setSeries] = useState('')
  const [genre, setGenre] = useState('')
  const [year, setYear] = useState(0)
  const [description, setDescription] = useState('')

  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')

  const runSearch = async (t: string, a: string, n: string) => {
    if (!t.trim()) {
      setCandidates([])
      return
    }
    setSearching(true)
    setError('')
    setSourceErrors({})
    try {
      const res = await api.scraperSearch(t.trim(), a.trim(), n.trim())
      setCandidates(res.items || [])
      setQueriedSources(res.queriedSources ?? null)
      setSourceErrors(res.sourceErrors || {})
    } catch (e) {
      setError(e instanceof Error ? e.message : '搜索失败')
    } finally {
      setSearching(false)
    }
  }

  useEffect(() => {
    if (!target) return
    const t = target.guessTitle || target.dirName
    const a = target.guessAuthor === '未知作者' ? '' : target.guessAuthor
    const n = target.guessNarrator
    setTab('scrape')
    setSearchTitle(t)
    setSearchAuthor(a)
    setSearchNarrator(n)
    setTitle(t)
    setAuthor(a)
    setNarrator(n)
    setSeries('')
    setGenre('')
    setYear(0)
    setDescription('')
    setCandidates([])
    setQueriedSources(null)
    setSourceErrors({})
    setError('')
    if (t.trim()) {
      void runSearch(t, a, n)
    }
  }, [target?.srcDir])

  if (!target) return null

  const applyCandidate = async (cand: BookCandidate) => {
    setSubmitting(true)
    setError('')
    try {
      const res = await api.resolveDownloadScrape(target.srcDir, cand)
      onResolved(res.book)
      onClose()
    } catch (e) {
      setError(e instanceof Error ? e.message : '匹配归档失败')
    } finally {
      setSubmitting(false)
    }
  }

  const submitManual = async () => {
    if (!title.trim()) {
      setError('请填写书名')
      return
    }
    setSubmitting(true)
    setError('')
    try {
      const res = await api.resolveDownloadManual({
        srcDir: target.srcDir,
        title: title.trim(),
        author: author.trim(),
        narrator: narrator.trim(),
        series: series.trim(),
        genre: genre.trim(),
        year: year || 0,
        description: description.trim(),
      })
      onResolved(res.book)
      onClose()
    } catch (e) {
      setError(e instanceof Error ? e.message : '手工归档失败')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div role="dialog" aria-modal="true" className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4">
      <div className="flex max-h-[88vh] w-full max-w-2xl flex-col rounded-2xl border border-sh-border bg-sh-surface shadow-2xl">
        <div className="flex items-start justify-between gap-3 border-b border-sh-border px-5 py-4">
          <div className="min-w-0">
            <h3 className="truncate text-base font-semibold text-sh-heading">
              人工匹配与归档 · {target.displayName || target.dirName}
            </h3>
            <div className="mt-1 truncate font-mono text-[11px] text-sh-secondary" title={target.srcDir}>
              {target.srcDir}
            </div>
            {target.reason && <div className="mt-1 text-xs text-sh-accent-text">{target.reason}</div>}
          </div>
          <button type="button" onClick={onClose} className="shrink-0 cursor-pointer text-sh-secondary hover:text-sh-heading">
            <X className="h-5 w-5" />
          </button>
        </div>

        {/* Tabs */}
        <div className="flex gap-2 border-b border-sh-border px-5 pt-3 text-xs">
          <button
            type="button"
            onClick={() => {
              setTab('scrape')
              setError('')
            }}
            className={`flex cursor-pointer items-center gap-1.5 border-b-2 px-3 pb-2.5 font-medium transition ${
              tab === 'scrape'
                ? 'border-amber-400 text-sh-accent-text'
                : 'border-transparent text-sh-secondary hover:text-sh-fg'
            }`}
          >
            <Sparkles className="h-3.5 w-3.5" />
            <span>在线搜索匹配</span>
          </button>
          <button
            type="button"
            onClick={() => {
              setTab('manual')
              setError('')
            }}
            className={`flex cursor-pointer items-center gap-1.5 border-b-2 px-3 pb-2.5 font-medium transition ${
              tab === 'manual'
                ? 'border-amber-400 text-sh-accent-text'
                : 'border-transparent text-sh-secondary hover:text-sh-fg'
            }`}
          >
            <Edit3 className="h-3.5 w-3.5" />
            <span>手工填写信息归档</span>
          </button>
        </div>

        {tab === 'scrape' ? (
          <>
            <div className="grid grid-cols-1 gap-2 border-b border-sh-border p-4 sm:grid-cols-4">
              <input
                value={searchTitle}
                onChange={(e) => setSearchTitle(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') void runSearch(searchTitle, searchAuthor, searchNarrator)
                }}
                placeholder="修正书名关键词"
                className="rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sm text-sh-heading"
              />
              <input
                value={searchAuthor}
                onChange={(e) => setSearchAuthor(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') void runSearch(searchTitle, searchAuthor, searchNarrator)
                }}
                placeholder="原著作者（可选）"
                className="rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sm text-sh-heading"
              />
              <input
                value={searchNarrator}
                onChange={(e) => setSearchNarrator(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') void runSearch(searchTitle, searchAuthor, searchNarrator)
                }}
                placeholder="演播者（可选）"
                className="rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sm text-sh-heading"
              />
              <button
                type="button"
                onClick={() => void runSearch(searchTitle, searchAuthor, searchNarrator)}
                disabled={searching}
                className="flex cursor-pointer items-center justify-center gap-1.5 rounded-lg bg-sh-accent px-3 py-2 text-sm font-medium text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-60"
              >
                <Search className="h-4 w-4" />
                <span>{searching ? '搜索中...' : '搜索'}</span>
              </button>
            </div>

            {error && <div className="px-4 pt-3 text-xs text-sh-danger-text">{error}</div>}
            {Object.keys(sourceErrors).length > 0 && !searching && (
              <div className="mx-4 mt-3 rounded-lg border border-sh-accent-border bg-sh-accent-soft px-3 py-2 text-[11px] text-sh-accent-text">
                部分刮削源请求异常：{Object.entries(sourceErrors).map(([k, v]) => `${scraperSourceLabel(k)}（${v}）`).join('；')}
              </div>
            )}

            <div className="sh-scroll flex-1 space-y-2.5 p-4">
              {candidates.length === 0 && !searching && (
                <div className="py-10 text-center text-sm text-sh-tertiary">
                  {queriedSources !== null && queriedSources.length === 0
                    ? '当前未启用任何在线刮削源，请前往「系统设置」开启'
                    : '未找到匹配结果，请精简书名关键词重新搜索，或切换到「手工填写信息归档」'}
                </div>
              )}
              {candidates.map((c, i) => (
                <div
                  key={`${c.source}-${c.sourceId}-${i}`}
                  className="flex items-start justify-between gap-3 rounded-xl border border-sh-border bg-sh-recessed p-3"
                >
                  <div className="flex min-w-0 gap-3">
                    {c.coverUrl ? (
                      <img src={c.coverUrl} alt={c.title} className="h-16 w-16 shrink-0 rounded-lg object-cover" />
                    ) : (
                      <div className="h-16 w-16 shrink-0 rounded-lg bg-sh-tint" />
                    )}
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="truncate text-sm font-semibold text-sh-heading">{c.title}</span>
                        <span className="shrink-0 rounded bg-sh-accent-soft px-1.5 py-0.5 text-[10px] text-sh-accent-text">
                          {scraperSourceLabel(c.source)} · {c.confidence}%
                        </span>
                      </div>
                      <div className="mt-0.5 text-xs text-sh-secondary">
                        {c.author ? `作者：${c.author}` : ''} {c.narrator ? `· 演播：${c.narrator}` : ''}{' '}
                        {c.year > 0 ? `· ${c.year}` : ''}
                      </div>
                      {c.description && (
                        <div className="mt-1 line-clamp-2 text-xs text-sh-tertiary">{c.description}</div>
                      )}
                    </div>
                  </div>
                  <button
                    type="button"
                    disabled={submitting}
                    onClick={() => void applyCandidate(c)}
                    className="shrink-0 cursor-pointer rounded-lg bg-amber-500/90 px-3 py-1.5 text-xs font-semibold text-sh-on-accent hover:bg-amber-400 disabled:opacity-50"
                  >
                    {submitting ? '归档中...' : '匹配并归档'}
                  </button>
                </div>
              ))}
            </div>
          </>
        ) : (
          <>
            <div className="sh-scroll flex-1 space-y-3 p-5 text-sm">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <label className="block">
                  <span className="mb-1 block text-xs text-sh-secondary">书名 *</span>
                  <input
                    value={title}
                    onChange={(e) => setTitle(e.target.value)}
                    placeholder="必填"
                    className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                  />
                </label>
                <label className="block">
                  <span className="mb-1 block text-xs text-sh-secondary">原著作者</span>
                  <input
                    value={author}
                    onChange={(e) => setAuthor(e.target.value)}
                    placeholder="选填（留空显示为「未知作者」）"
                    className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                  />
                </label>
                <label className="block">
                  <span className="mb-1 block text-xs text-sh-secondary">演播者 / 主播</span>
                  <input
                    value={narrator}
                    onChange={(e) => setNarrator(e.target.value)}
                    placeholder="用于一级目录分类，留空则回退作者或「未知演播者」"
                    className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                  />
                </label>
                <label className="block">
                  <span className="mb-1 block text-xs text-sh-secondary">分类 / 题材</span>
                  <input
                    value={genre}
                    onChange={(e) => setGenre(e.target.value)}
                    className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                  />
                </label>
                <label className="block">
                  <span className="mb-1 block text-xs text-sh-secondary">系列</span>
                  <input
                    value={series}
                    onChange={(e) => setSeries(e.target.value)}
                    className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                  />
                </label>
                <label className="block">
                  <span className="mb-1 block text-xs text-sh-secondary">年份</span>
                  <input
                    type="number"
                    value={year || ''}
                    onChange={(e) => setYear(Number(e.target.value) || 0)}
                    className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                  />
                </label>
              </div>
              <label className="block">
                <span className="mb-1 block text-xs text-sh-secondary">简介</span>
                <textarea
                  rows={3}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  className="w-full rounded-lg border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                />
              </label>
              {error && <div className="text-xs text-sh-danger-text">{error}</div>}
            </div>

            <div className="flex justify-end gap-2 border-t border-sh-border px-5 py-3">
              <button
                type="button"
                onClick={onClose}
                className="cursor-pointer rounded-lg border border-sh-border px-4 py-2 text-xs text-sh-fg hover:bg-sh-tint"
              >
                取消
              </button>
              <button
                type="button"
                disabled={submitting}
                onClick={() => void submitManual()}
                className="cursor-pointer rounded-lg bg-sh-accent px-4 py-2 text-xs font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-60"
              >
                {submitting ? '归档中...' : '按此信息归档'}
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  )
}
