import { ChevronLeft, ChevronRight } from 'lucide-react'

interface PaginationProps {
  page: number
  pageSize: number
  total: number
  unit?: string
  pageSizeOptions?: number[]
  disabled?: boolean
  onPageChange: (page: number) => void
  onPageSizeChange?: (pageSize: number) => void
}

type PageItem = number | 'ellipsis-left' | 'ellipsis-right'

export function buildPageItems(current: number, totalPages: number): PageItem[] {
  if (totalPages <= 7) {
    return Array.from({ length: totalPages }, (_, i) => i + 1)
  }

  const items: PageItem[] = [1]
  const windowStart = Math.max(2, current - 1)
  const windowEnd = Math.min(totalPages - 1, current + 1)

  if (windowStart > 2) {
    items.push('ellipsis-left')
  }
  for (let p = windowStart; p <= windowEnd; p++) {
    items.push(p)
  }
  if (windowEnd < totalPages - 1) {
    items.push('ellipsis-right')
  }
  items.push(totalPages)
  return items
}

export function Pagination({
  page,
  pageSize,
  total,
  unit = '项',
  pageSizeOptions = [20, 40, 80, 120],
  disabled = false,
  onPageChange,
  onPageSizeChange,
}: PaginationProps) {
  if (total <= 0) return null

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const safePage = Math.min(Math.max(1, page), totalPages)
  const start = (safePage - 1) * pageSize + 1
  const end = Math.min(total, safePage * pageSize)
  const pageItems = buildPageItems(safePage, totalPages)

  return (
    <nav
      aria-label="分页导航"
      className="flex flex-col justify-between gap-3 rounded-2xl border border-sh-border-subtle bg-sh-surface-soft px-4 py-3 text-xs text-sh-secondary sm:flex-row sm:items-center"
    >
      <div className="flex flex-wrap items-center gap-3">
        <span>
          显示第 <span className="font-medium text-sh-heading tabular-nums">{start}–{end}</span> {unit}，共{' '}
          <span className="font-medium text-sh-heading tabular-nums">{total}</span> {unit}
        </span>

        {onPageSizeChange && (
          <label className="inline-flex items-center gap-1.5 text-sh-secondary">
            <span>每页</span>
            <select
              aria-label="每页显示数量"
              value={pageSize}
              disabled={disabled}
              onChange={(e) => onPageSizeChange(Number(e.target.value))}
              className="cursor-pointer rounded-lg border border-sh-border bg-sh-elevated px-2 py-1 text-xs text-sh-fg tabular-nums disabled:opacity-40"
            >
              {pageSizeOptions.map((opt) => (
                <option key={opt} value={opt} className="bg-sh-elevated text-sh-fg">
                  {opt}
                </option>
              ))}
            </select>
            <span>{unit}</span>
          </label>
        )}
      </div>

      {totalPages > 1 && (
        <div className="flex items-center justify-between gap-1.5 sm:justify-end">
          <button
            type="button"
            disabled={disabled || safePage <= 1}
            onClick={() => onPageChange(safePage - 1)}
            aria-label="上一页"
            className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1.5 text-xs font-medium text-sh-secondary transition hover:bg-sh-tint-hover hover:text-sh-heading disabled:pointer-events-none disabled:opacity-40"
          >
            <ChevronLeft className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">上一页</span>
          </button>

          <div className="hidden items-center gap-1 sm:inline-flex">
            {pageItems.map((item) =>
              typeof item === 'number' ? (
                <button
                  key={item}
                  type="button"
                  disabled={disabled}
                  onClick={() => onPageChange(item)}
                  aria-label={`第 ${item} 页`}
                  aria-current={item === safePage ? 'page' : undefined}
                  className={`min-w-8 cursor-pointer rounded-lg px-2.5 py-1.5 text-xs font-medium tabular-nums transition disabled:pointer-events-none disabled:opacity-40 ${
                    item === safePage
                      ? 'border border-sh-accent-border bg-sh-accent-soft text-sh-accent-text'
                      : 'border border-transparent text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading'
                  }`}
                >
                  {item}
                </button>
              ) : (
                <span key={item} className="select-none px-1.5 text-sh-tertiary" aria-hidden="true">
                  …
                </span>
              ),
            )}
          </div>

          <span className="text-xs font-medium text-sh-heading tabular-nums sm:hidden">
            第 {safePage} / {totalPages} 页
          </span>

          <button
            type="button"
            disabled={disabled || safePage >= totalPages}
            onClick={() => onPageChange(safePage + 1)}
            aria-label="下一页"
            className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1.5 text-xs font-medium text-sh-secondary transition hover:bg-sh-tint-hover hover:text-sh-heading disabled:pointer-events-none disabled:opacity-40"
          >
            <span className="hidden sm:inline">下一页</span>
            <ChevronRight className="h-3.5 w-3.5" />
          </button>
        </div>
      )}
    </nav>
  )
}
