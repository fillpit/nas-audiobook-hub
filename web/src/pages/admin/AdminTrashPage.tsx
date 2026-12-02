import { useEffect, useState } from 'react'
import { RotateCcw, Trash2 } from 'lucide-react'
import { api, formatBytes, type Book } from '../../api/client'

export function AdminTrashPage() {
  const [items, setItems] = useState<Book[]>([])
  const [loading, setLoading] = useState(true)

  const load = async () => {
    setLoading(true)
    try {
      const res = await api.listTrash()
      setItems(res.items || [])
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void load()
  }, [])

  const restoreOne = async (id: string) => {
    await api.restoreTrash([id])
    setItems((prev) => prev.filter((b) => b.id !== id))
  }

  const purgeOne = async (b: Book) => {
    if (!window.confirm(`确定永久删除《${b.title}》？此操作不可恢复！`)) return
    await api.purgeTrash([b.id])
    setItems((prev) => prev.filter((x) => x.id !== b.id))
  }

  const emptyAll = async () => {
    if (!window.confirm('确定清空回收站中的所有有声书吗？磁盘文件将被永久删除！')) return
    await api.purgeTrash()
    setItems([])
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-white">有声书回收站</h2>
          <p className="mt-1 text-xs text-slate-400">
            删除的整书保留在书库目录 .trash 中，可随时原路径一键恢复
          </p>
        </div>
        {items.length > 0 && (
          <button
            type="button"
            onClick={() => void emptyAll()}
            className="flex cursor-pointer items-center gap-1.5 rounded-xl border border-red-500/30 bg-red-500/10 px-4 py-2 text-xs font-medium text-red-300 hover:bg-red-500/20"
          >
            <Trash2 className="h-3.5 w-3.5" />
            <span>清空回收站</span>
          </button>
        )}
      </div>

      {loading ? (
        <div className="py-12 text-center text-xs text-slate-500">正在加载回收站...</div>
      ) : items.length === 0 ? (
        <div className="rounded-2xl border border-white/8 bg-[#141923]/60 py-16 text-center text-sm text-slate-500">
          回收站为空
        </div>
      ) : (
        <div className="space-y-2.5">
          {items.map((b) => (
            <div
              key={b.id}
              className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-white/8 bg-[#141923] px-5 py-3.5"
            >
              <div className="min-w-0">
                <div className="text-sm font-semibold text-white">{b.title}</div>
                <div className="mt-0.5 text-xs text-slate-400">
                  {b.author || '未知作者'} {b.narrator ? `· ${b.narrator}` : ''} · {b.episodeCount} 集 ·{' '}
                  {formatBytes(b.totalSize)}
                </div>
                <div className="mt-0.5 truncate font-mono text-[11px] text-slate-500">
                  原路径：{b.originalRelDir}
                </div>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => void restoreOne(b.id)}
                  className="flex cursor-pointer items-center gap-1 rounded-lg bg-emerald-500/15 px-3 py-1.5 text-xs font-medium text-emerald-300 hover:bg-emerald-500/25"
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  <span>恢复</span>
                </button>
                <button
                  type="button"
                  onClick={() => void purgeOne(b)}
                  className="flex cursor-pointer items-center gap-1 rounded-lg bg-red-500/15 px-3 py-1.5 text-xs font-medium text-red-300 hover:bg-red-500/25"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  <span>彻底删除</span>
                </button>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
