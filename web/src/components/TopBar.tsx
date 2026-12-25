import { useEffect, useRef, useState } from 'react'
import { ArrowLeft, Headphones, Menu, Search, X } from 'lucide-react'

interface TopBarProps {
  showSearch: boolean
  searchQuery: string
  canGoBack: boolean
  mobileMenuOpen: boolean
  onToggleMobileMenu: () => void
  onGoBack: () => void
  onSearchSubmit: (query: string) => void
  onGoHome: () => void
}

export function TopBar({
  showSearch,
  searchQuery,
  canGoBack,
  mobileMenuOpen,
  onToggleMobileMenu,
  onGoBack,
  onSearchSubmit,
  onGoHome,
}: TopBarProps) {
  const inputRef = useRef<HTMLInputElement | null>(null)
  const [draft, setDraft] = useState(searchQuery)

  useEffect(() => {
    setDraft(searchQuery)
  }, [searchQuery])

  useEffect(() => {
    if (!showSearch) return
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        inputRef.current?.focus()
        inputRef.current?.select()
        return
      }
      if (e.key === '/' && !e.metaKey && !e.ctrlKey && !e.altKey) {
        const target = e.target as HTMLElement | null
        const tag = target?.tagName?.toLowerCase()
        if (tag === 'input' || tag === 'textarea' || tag === 'select' || target?.isContentEditable) {
          return
        }
        e.preventDefault()
        inputRef.current?.focus()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [showSearch])

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    onSearchSubmit(draft.trim())
  }

  return (
    <header className="sticky top-0 z-20 flex shrink-0 items-center justify-between gap-3 border-b border-sh-border bg-sh-sidebar-glass px-4 py-2.5 backdrop-blur-md md:px-6">
      <div className="flex shrink-0 items-center gap-2">
        <button
          type="button"
          onClick={onToggleMobileMenu}
          aria-label={mobileMenuOpen ? '关闭菜单' : '打开菜单'}
          className="cursor-pointer rounded-lg p-1.5 text-sh-secondary transition hover:bg-sh-tint hover:text-sh-heading md:hidden"
        >
          {mobileMenuOpen ? <X className="h-5 w-5" /> : <Menu className="h-5 w-5" />}
        </button>

        <button
          type="button"
          onClick={onGoHome}
          className="flex cursor-pointer items-center gap-2 md:hidden"
        >
          <Headphones className="h-5 w-5 text-sh-accent" />
          <span className="text-sm font-bold text-sh-heading">StoryHub</span>
        </button>

        <button
          type="button"
          onClick={onGoBack}
          disabled={!canGoBack}
          aria-label="返回上一页"
          title="返回上一页"
          className="hidden cursor-pointer items-center justify-center rounded-lg border border-sh-border bg-sh-tint p-1.5 text-sh-secondary transition hover:bg-sh-tint-hover hover:text-sh-heading disabled:pointer-events-none disabled:opacity-35 md:inline-flex"
        >
          <ArrowLeft className="h-4 w-4" />
        </button>
      </div>

      {showSearch && (
        <form onSubmit={handleSubmit} className="relative flex min-w-0 flex-1 max-w-md items-center">
          <Search className="pointer-events-none absolute left-3 h-4 w-4 text-sh-tertiary" />
          <input
            ref={inputRef}
            type="search"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder="搜索有声书、作者、播客或单集..."
            aria-label="全局搜索"
            className="w-full rounded-xl border border-sh-border bg-sh-recessed py-1.5 pl-9 pr-14 text-xs text-sh-fg placeholder:text-sh-tertiary focus:border-sh-accent focus:outline-none"
          />
          {draft ? (
            <button
              type="button"
              onClick={() => {
                setDraft('')
                inputRef.current?.focus()
              }}
              aria-label="清空搜索"
              className="absolute right-2.5 cursor-pointer rounded p-0.5 text-sh-tertiary hover:bg-sh-tint hover:text-sh-heading"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          ) : (
            <kbd className="pointer-events-none absolute right-2.5 hidden rounded border border-sh-border bg-sh-surface px-1.5 py-0.5 font-mono text-[10px] text-sh-tertiary sm:inline-block">
              ⌘K
            </kbd>
          )}
        </form>
      )}
    </header>
  )
}
