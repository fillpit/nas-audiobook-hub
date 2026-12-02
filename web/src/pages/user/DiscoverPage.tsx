import { useEffect, useState } from 'react'
import { Clock, Headphones, Sparkles } from 'lucide-react'
import { api, type Book } from '../../api/client'
import { BookCard } from '../../components/BookCard'
import { usePlayerStore } from '../../stores/usePlayerStore'

export function DiscoverPage({
  onOpenBook,
  onGoLibrary,
}: {
  onOpenBook: (bookId: string) => void
  onGoLibrary: () => void
}) {
  const resumeBook = usePlayerStore((s) => s.resumeBook)
  const [inProgress, setInProgress] = useState<Book[]>([])
  const [recent, setRecent] = useState<Book[]>([])
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let alive = true
    setLoading(true)
    Promise.all([api.inProgressBooks(8), api.listBooks({ limit: 12, sort: 'recent' })])
      .then(([pRes, rRes]) => {
        if (!alive) return
        setInProgress(pRes.items || [])
        setRecent(rRes.items || [])
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [])

  return (
    <div className="space-y-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-white">有声书房</h2>
          <p className="mt-1 text-sm text-slate-400">自动整理喜马拉雅 / 蜻蜓FM / 懒人听书资源，多端断点续听</p>
        </div>
        <button
          type="button"
          onClick={onGoLibrary}
          className="cursor-pointer rounded-xl border border-white/10 bg-white/5 px-4 py-2 text-xs font-medium text-slate-200 hover:bg-white/10"
        >
          查看全部书架
        </button>
      </div>

      {loading && <div className="py-12 text-center text-sm text-slate-500">正在加载书架...</div>}

      {!loading && inProgress.length > 0 && (
        <section>
          <div className="mb-3 flex items-center gap-2 text-sm font-semibold text-amber-300">
            <Clock className="h-4 w-4" />
            <span>继续收听</span>
          </div>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
            {inProgress.map((b) => (
              <BookCard
                key={b.id}
                book={b}
                onOpen={(bk) => onOpenBook(bk.id)}
                onResume={(bk) => void resumeBook(bk)}
              />
            ))}
          </div>
        </section>
      )}

      {!loading && (
        <section>
          <div className="mb-3 flex items-center gap-2 text-sm font-semibold text-slate-200">
            <Sparkles className="h-4 w-4 text-amber-400" />
            <span>最近入库</span>
          </div>
          {recent.length === 0 ? (
            <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-white/10 bg-[#141923]/60 py-16 text-center">
              <Headphones className="mb-3 h-10 w-10 text-slate-600" />
              <div className="text-sm font-medium text-slate-300">书库暂时为空</div>
              <p className="mt-1 text-xs text-slate-500">
                把有声书文件夹放入下载监控目录，或前往「整理刮削中心」一键入库
              </p>
            </div>
          ) : (
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
              {recent.map((b) => (
                <BookCard
                  key={b.id}
                  book={b}
                  onOpen={(bk) => onOpenBook(bk.id)}
                  onResume={(bk) => void resumeBook(bk)}
                />
              ))}
            </div>
          )}
        </section>
      )}
    </div>
  )
}
