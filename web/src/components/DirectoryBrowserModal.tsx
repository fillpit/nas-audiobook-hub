import { useEffect, useState } from 'react'
import { Check, Folder, X } from 'lucide-react'
import { api, type BrowseDirsResult } from '../api/client'

export function DirectoryBrowserModal({
  open,
  onSelect,
  onClose,
}: {
  open: boolean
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
    if (open) {
      void load()
    }
  }, [open])

  if (!open) return null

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
              {!ent.canSelect && <span className="text-[11px] text-slate-500">不可选</span>}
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
