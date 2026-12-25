import { useEffect, useState } from 'react'
import { AlertTriangle, ChevronDown, ChevronRight, EyeOff, FolderSearch, Play, RefreshCw, RotateCcw, Sparkles } from 'lucide-react'
import {
  api,
  formatBytes,
  type Book,
  type DownloadPreviewResult,
  type DownloadProcessProgress,
  type ScrapeLog,
} from '../../api/client'
import { DownloadResolveModal, type DownloadResolveTarget } from '../../components/DownloadResolveModal'
import { useConditionalPoller } from '../../hooks/useConditionalPoller'

export function AdminScraperPage() {
  const [preview, setPreview] = useState<DownloadPreviewResult | null>(null)
  const [progress, setProgress] = useState<DownloadProcessProgress | null>(null)
  const [logs, setLogs] = useState<ScrapeLog[]>([])
  const [loading, setLoading] = useState(true)
  const [msg, setMsg] = useState('')
  const [resolveTarget, setResolveTarget] = useState<DownloadResolveTarget | null>(null)
  const [showIgnored, setShowIgnored] = useState(false)

  const loadAll = async () => {
    setLoading(true)
    try {
      const [pRes, lRes] = await Promise.all([api.downloadsPreview(), api.scrapeLogs(80)])
      setPreview(pRes)
      setProgress(pRes.progress)
      setLogs(lRes.items || [])
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void loadAll()
  }, [])

  useConditionalPoller(Boolean(progress?.running), 1200, async () => {
    const st = await api.scraperStatus()
    setProgress(st)
    if (!st.running) {
      await loadAll()
    }
  })

  const triggerOrganize = async () => {
    setMsg('')
    try {
      const res = await api.triggerDownloads(false)
      setProgress(res.progress)
    } catch (e) {
      setMsg(e instanceof Error ? e.message : '触发失败')
    }
  }

  const retryPendingReviews = async () => {
    setMsg('')
    try {
      const res = await api.retryDownloadReviews()
      const trig = await api.triggerDownloads(false)
      setProgress(trig.progress)
      setMsg(`已重置 ${res.cleared} 条待确认目录并开始重新刮削`)
      void loadAll()
    } catch (e) {
      setMsg(e instanceof Error ? e.message : '重试失败')
    }
  }

  const toggleIgnore = async (srcDir: string, ignored: boolean) => {
    setMsg('')
    try {
      await api.setDownloadIgnored(srcDir, ignored)
      setMsg(ignored ? '已忽略该目录（可在下方已忽略列表中恢复）' : '已恢复到待入库列表')
      void loadAll()
    } catch (e) {
      setMsg(e instanceof Error ? e.message : '操作失败')
    }
  }

  const resetProcessed = async () => {
    const res = await api.resetProcessedDownloads()
    setMsg(`已清除 ${res.cleared} 条复制模式去重记录`)
    void loadAll()
  }

  const onResolvedBook = (book: Book) => {
    setMsg(`《${book.title}》已归档至 ${book.relDir}`)
    void loadAll()
  }

  const pct =
    progress && progress.total > 0 ? Math.min(100, Math.round((progress.processed / progress.total) * 100)) : 0
  const reviewItems = preview?.reviewItems || []
  const ignoredItems = preview?.ignoredItems || []

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-sh-heading">整理刮削中心</h2>
          <p className="mt-1 text-xs text-sh-secondary">
            整书目录防抖检测 · 中文集数自然排序 · 多源并发刮削（可在系统设置中按需开关）
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => void loadAll()}
            className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 text-xs text-sh-fg hover:bg-sh-tint-hover"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            <span>刷新</span>
          </button>

          {preview?.transferMode === 'copy' && (
            <button
              type="button"
              onClick={() => void resetProcessed()}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-sh-border bg-sh-tint px-3.5 py-2 text-xs text-sh-fg hover:bg-sh-tint-hover"
            >
              <RotateCcw className="h-3.5 w-3.5" />
              <span>重置去重指纹</span>
            </button>
          )}

          <button
            type="button"
            disabled={progress?.running}
            onClick={() => void triggerOrganize()}
            className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 text-xs font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
          >
            <Play className="h-3.5 w-3.5 fill-current" />
            <span>{progress?.running ? '整理刮削中...' : '立即整理入库'}</span>
          </button>
        </div>
      </div>

      {msg && (
        <div className="rounded-xl border border-sh-accent-border bg-sh-accent-soft px-4 py-2.5 text-xs text-sh-accent-text">
          {msg}
        </div>
      )}

      {progress?.running && (
        <div className="rounded-2xl border border-sh-accent-border bg-sh-surface p-4">
          <div className="mb-2 flex items-center justify-between text-xs">
            <span className="font-medium text-sh-accent-text">
              正在整理：{progress.currentBook || '扫描待入库目录...'}
            </span>
            <span className="text-sh-secondary">
              {progress.processed} / {progress.total} ({pct}%)
              {progress.paused > 0 ? ` · 暂停待确认 ${progress.paused}` : ''}
            </span>
          </div>
          <div className="h-2 overflow-hidden rounded-full bg-sh-tint">
            <div className="h-full bg-amber-500 transition-all" style={{ width: `${pct}%` }} />
          </div>
        </div>
      )}

      {/* Pending Manual Review Queue */}
      {reviewItems.length > 0 && (
        <div className="rounded-2xl border border-sh-accent-border bg-sh-surface p-5">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-sm font-semibold text-sh-accent-text">
              <AlertTriangle className="h-4 w-4 text-sh-accent" />
              <span>待人工确认（{reviewItems.length}）</span>
              <span className="text-xs font-normal text-sh-secondary">
                以下目录未能自动匹配元数据，文件已安全保留在原下载目录
              </span>
            </div>
            <button
              type="button"
              disabled={progress?.running}
              onClick={() => void retryPendingReviews()}
              className="flex cursor-pointer items-center gap-1.5 rounded-lg border border-sh-accent-border bg-sh-accent-soft px-3 py-1.5 text-xs font-medium text-sh-accent-text hover:bg-sh-accent-soft disabled:opacity-50"
            >
              <RotateCcw className="h-3.5 w-3.5" />
              <span>全部重刮</span>
            </button>
          </div>

          <div className="space-y-2">
            {reviewItems.map((it) => (
              <div
                key={it.srcDir}
                className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-sh-accent-border bg-sh-recessed px-4 py-3 text-xs"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="truncate font-semibold text-sh-heading">
                      {it.guessTitle || it.displayName || it.dirName}
                    </span>
                    {it.guessAuthor && (
                      <span className="rounded bg-sh-tint px-1.5 py-0.5 text-[10px] text-sh-fg">
                        作者：{it.guessAuthor}
                      </span>
                    )}
                    {it.guessNarrator && (
                      <span className="rounded bg-sh-tint px-1.5 py-0.5 text-[10px] text-sh-fg">
                        播讲：{it.guessNarrator}
                      </span>
                    )}
                    <span className="rounded bg-sh-accent-soft px-1.5 py-0.5 text-[10px] text-sh-accent-text">
                      {it.episodeCount} 集 · {formatBytes(it.totalSize)}
                    </span>
                  </div>
                  <div className="mt-1 text-[11px] text-sh-accent-text">{it.reason}</div>
                  <div className="mt-0.5 truncate font-mono text-[11px] text-sh-tertiary">{it.srcDir}</div>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  <button
                    type="button"
                    onClick={() =>
                      setResolveTarget({
                        srcDir: it.srcDir,
                        dirName: it.dirName,
                        displayName: it.displayName,
                        guessTitle: it.guessTitle,
                        guessAuthor: it.guessAuthor,
                        guessNarrator: it.guessNarrator,
                        reason: it.reason,
                      })
                    }
                    className="flex cursor-pointer items-center gap-1 rounded-lg bg-sh-accent px-3 py-1.5 font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
                  >
                    <Sparkles className="h-3.5 w-3.5" />
                    <span>匹配 / 手工归档</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => void toggleIgnore(it.srcDir, true)}
                    className="flex cursor-pointer items-center gap-1 rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-fg hover:bg-sh-tint-hover"
                  >
                    <EyeOff className="h-3.5 w-3.5" />
                    <span>忽略</span>
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Pending Preview */}
      <div className="rounded-2xl border border-sh-border bg-sh-surface p-5">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-sh-heading">
            <FolderSearch className="h-4 w-4 text-sh-accent" />
            <span>待入库有声书目录（{preview?.items.length || 0}）</span>
          </div>
          <div className="text-xs text-sh-secondary">
            转移模式：{preview?.transferMode === 'copy' ? '复制保留源文件' : '移动归档'} · 防抖窗口：
            {preview?.dirSettleSec ?? 15} 秒 ·{' '}
            {preview?.pauseUnmatchedScrape ? '未匹配暂停待确认' : '未匹配按本地名归档'}
            {(preview?.skippedProcessedCount || 0) > 0 && ` · 已跳过重复 ${preview?.skippedProcessedCount} 本`}
          </div>
        </div>

        {loading ? (
          <div className="py-8 text-center text-xs text-sh-tertiary">正在扫描下载目录...</div>
        ) : !preview?.items.length ? (
          <div className="py-8 text-center text-xs text-sh-tertiary">
            下载监控目录暂无待整理的新书目录
          </div>
        ) : (
          <div className="space-y-2">
            {preview.items.map((it) => (
              <div
                key={it.srcDir}
                className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-sh-border bg-sh-recessed px-4 py-3 text-xs"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="truncate font-semibold text-sh-heading">
                      {it.guessTitle || it.displayName || it.dirName}
                    </span>
                    {it.guessAuthor && (
                      <span className="rounded bg-sh-tint px-1.5 py-0.5 text-[10px] text-sh-fg">
                        作者：{it.guessAuthor}
                      </span>
                    )}
                    {it.guessNarrator && (
                      <span className="rounded bg-sh-tint px-1.5 py-0.5 text-[10px] text-sh-fg">
                        播讲：{it.guessNarrator}
                      </span>
                    )}
                    {it.settling && (
                      <span className="rounded bg-sh-accent-soft px-1.5 py-0.5 text-[10px] text-sh-accent-text">
                        写入防抖中
                      </span>
                    )}
                  </div>
                  <div className="mt-1 truncate font-mono text-[11px] text-sh-tertiary">{it.srcDir}</div>
                </div>
                <div className="flex shrink-0 items-center gap-3">
                  <div className="text-right text-sh-secondary">
                    <div>{it.episodeCount} 集</div>
                    <div className="text-[11px] text-sh-tertiary">{formatBytes(it.totalSize)}</div>
                  </div>
                  <button
                    type="button"
                    onClick={() =>
                      setResolveTarget({
                        srcDir: it.srcDir,
                        dirName: it.dirName,
                        displayName: it.displayName,
                        guessTitle: it.guessTitle,
                        guessAuthor: it.guessAuthor,
                        guessNarrator: it.guessNarrator,
                      })
                    }
                    className="cursor-pointer rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-fg hover:bg-sh-tint-hover"
                  >
                    手动归档
                  </button>
                  <button
                    type="button"
                    onClick={() => void toggleIgnore(it.srcDir, true)}
                    className="cursor-pointer rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-fg"
                  >
                    忽略
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Ignored Directories */}
      {ignoredItems.length > 0 && (
        <div className="rounded-2xl border border-sh-border bg-sh-surface p-5">
          <button
            type="button"
            onClick={() => setShowIgnored((v) => !v)}
            className="flex w-full cursor-pointer items-center justify-between text-left text-sm font-semibold text-sh-fg hover:text-sh-heading"
          >
            <span className="flex items-center gap-2">
              {showIgnored ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
              <span>已忽略目录（{ignoredItems.length}）</span>
            </span>
            <span className="text-xs font-normal text-sh-tertiary">点击展开或恢复自动整理</span>
          </button>

          {showIgnored && (
            <div className="mt-3 space-y-2">
              {ignoredItems.map((it) => (
                <div
                  key={it.srcDir}
                  className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-sh-border bg-sh-recessed px-4 py-2.5 text-xs"
                >
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-medium text-sh-fg">{it.displayName || it.dirName}</div>
                    <div className="mt-0.5 truncate font-mono text-[11px] text-sh-tertiary">{it.srcDir}</div>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    <span className="text-sh-tertiary">{it.episodeCount} 集</span>
                    <button
                      type="button"
                      onClick={() => void toggleIgnore(it.srcDir, false)}
                      className="cursor-pointer rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1 text-sh-fg hover:bg-sh-tint-hover"
                    >
                      恢复
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Scrape Logs */}
      <div className="rounded-2xl border border-sh-border bg-sh-surface p-5">
        <div className="mb-3 text-sm font-semibold text-sh-heading">最近整理刮削日志</div>
        {logs.length === 0 ? (
          <div className="py-8 text-center text-xs text-sh-tertiary">暂无整理记录</div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-sh-border text-sh-secondary">
                <tr>
                  <th className="py-2 pr-3">原目录</th>
                  <th className="py-2 pr-3">识别书名</th>
                  <th className="py-2 pr-3">作者 / 演播</th>
                  <th className="py-2 pr-3">集数</th>
                  <th className="py-2 pr-3">状态</th>
                  <th className="py-2">说明</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-sh-border-subtle text-sh-fg">
                {logs.map((l) => (
                  <tr key={l.id}>
                    <td className="max-w-44 truncate py-2.5 pr-3 text-sh-secondary">{l.dirName}</td>
                    <td className="py-2.5 pr-3 font-medium text-sh-heading">{l.title || '-'}</td>
                    <td className="py-2.5 pr-3 text-sh-secondary">
                      {l.author || '-'} {l.narrator ? `/ ${l.narrator}` : ''}
                    </td>
                    <td className="py-2.5 pr-3">{l.episodeCount}</td>
                    <td className="py-2.5 pr-3">
                      <span
                        className={`rounded px-1.5 py-0.5 text-[10px] ${
                          l.status === 'matched'
                            ? 'bg-sh-success-soft text-sh-success-text'
                            : l.status === 'manual'
                              ? 'bg-sh-info-soft text-sh-info-text'
                              : l.status === 'needs_review'
                                ? 'bg-orange-500/20 text-orange-300'
                                : l.status === 'failed'
                                  ? 'bg-sh-danger-soft text-sh-danger-text'
                                  : 'bg-sh-accent-soft text-sh-accent-text'
                        }`}
                      >
                        {l.status === 'needs_review'
                          ? '待人工确认'
                          : `${l.status}${l.source ? ` (${l.source})` : ''}`}
                      </span>
                    </td>
                    <td className="py-2.5 text-sh-secondary">{l.message}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <DownloadResolveModal
        target={resolveTarget}
        onClose={() => setResolveTarget(null)}
        onResolved={onResolvedBook}
      />
    </div>
  )
}
