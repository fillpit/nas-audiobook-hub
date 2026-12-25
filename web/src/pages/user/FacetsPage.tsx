import { useEffect, useState } from 'react'
import { Mic2, Users } from 'lucide-react'
import { api, coverUrl, type FacetItem } from '../../api/client'

export function FacetsPage({
  field,
  onSelectFacet,
}: {
  field: 'author' | 'narrator'
  onSelectFacet: (field: 'author' | 'narrator', value: string) => void
}) {
  const [items, setItems] = useState<FacetItem[]>([])
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    setLoading(true)
    api
      .listFacets(field)
      .then((res) => setItems(res.items || []))
      .finally(() => setLoading(false))
  }, [field])

  const title = field === 'author' ? '原著作者' : '演播者 / 主播'

  return (
    <div className="space-y-5">
      <div className="flex items-center gap-2.5">
        {field === 'author' ? (
          <Users className="h-5 w-5 text-sh-accent" />
        ) : (
          <Mic2 className="h-5 w-5 text-sh-accent" />
        )}
        <h2 className="text-2xl font-bold text-sh-heading">{title}</h2>
      </div>

      {loading ? (
        <div className="py-12 text-center text-sm text-sh-tertiary">正在加载...</div>
      ) : items.length === 0 ? (
        <div className="rounded-2xl border border-sh-border bg-sh-surface-soft py-14 text-center text-sm text-sh-tertiary">
          暂无分类记录
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
          {items.map((it) => (
            <button
              key={it.name}
              type="button"
              onClick={() => onSelectFacet(field, it.name)}
              className="flex cursor-pointer items-center gap-3 rounded-2xl border border-sh-border bg-sh-surface p-3.5 text-left transition hover:border-sh-accent-border hover:bg-sh-surface-hover"
            >
              <img
                src={coverUrl(it.coverBookId, 128)}
                alt={it.name}
                onError={(e) => {
                  e.currentTarget.style.display = 'none'
                }}
                className="h-12 w-12 shrink-0 rounded-xl bg-sh-tint object-cover"
              />
              <div className="min-w-0">
                <div className="truncate text-sm font-semibold text-sh-heading">{it.name}</div>
                <div className="mt-0.5 text-xs text-sh-secondary">
                  {it.bookCount} 部 · {it.episodeCount} 集
                </div>
              </div>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
