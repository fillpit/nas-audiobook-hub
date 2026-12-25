import { useCallback, useEffect, useRef, useState } from 'react'

export type SearchTab = 'all' | 'books' | 'podcasts' | 'episodes'
export type LibraryProgressFilter = 'all' | 'in_progress' | 'unstarted' | 'finished'
export type LibrarySort = 'recent' | 'title' | 'duration' | 'episodes'
export type PodcastInboxFilter = 'all' | 'unplayed' | 'downloaded'
export type StatsRange = '7d' | '30d' | '90d' | 'year' | 'all'

export type AdminPageKey =
  | 'admin-scraper'
  | 'admin-library'
  | 'admin-users'
  | 'admin-connect'
  | 'admin-trash'
  | 'admin-settings'

export type AppRoute =
  | { page: 'discover' }
  | { page: 'search'; query: string; tab: SearchTab }
  | {
      page: 'library'
      author?: string
      narrator?: string
      query?: string
      progress?: LibraryProgressFilter
      sort?: LibrarySort
      pageNum?: number
      pageSize?: number
    }
  | { page: 'book-detail'; id: string }
  | { page: 'authors' }
  | { page: 'narrators' }
  | { page: 'podcasts' }
  | { page: 'podcast-detail'; id: string }
  | { page: 'podcast-queue' }
  | { page: 'stats'; range?: StatsRange }
  | {
      page: 'podcast-inbox'
      filter?: PodcastInboxFilter
      pageNum?: number
      pageSize?: number
    }
  | { page: 'podcast-episode-detail'; id: string }
  | {
      page: AdminPageKey
      query?: string
      pageNum?: number
      pageSize?: number
    }

export type NavigationType = 'init' | 'push' | 'replace' | 'pop'

const VALID_SEARCH_TABS: readonly SearchTab[] = ['all', 'books', 'podcasts', 'episodes']
const VALID_PROGRESS: readonly LibraryProgressFilter[] = ['all', 'in_progress', 'unstarted', 'finished']
const VALID_SORTS: readonly LibrarySort[] = ['recent', 'title', 'duration', 'episodes']
const VALID_INBOX_FILTERS: readonly PodcastInboxFilter[] = ['all', 'unplayed', 'downloaded']
const VALID_STATS_RANGES: readonly StatsRange[] = ['7d', '30d', '90d', 'year', 'all']
const ADMIN_SEG_TO_PAGE: Record<string, AdminPageKey> = {
  scraper: 'admin-scraper',
  library: 'admin-library',
  users: 'admin-users',
  connect: 'admin-connect',
  trash: 'admin-trash',
  settings: 'admin-settings',
}
const ADMIN_PAGE_TO_SEG: Record<AdminPageKey, string> = {
  'admin-scraper': 'scraper',
  'admin-library': 'library',
  'admin-users': 'users',
  'admin-connect': 'connect',
  'admin-trash': 'trash',
  'admin-settings': 'settings',
}

const scrollPositions = new Map<string, number>()

export function getScrollPosition(routeKey: string): number {
  return scrollPositions.get(routeKey) ?? 0
}

export function setScrollPosition(routeKey: string, top: number): void {
  scrollPositions.set(routeKey, Math.max(0, top))
}

export function clearScrollPositions(): void {
  scrollPositions.clear()
}

function parsePositiveInt(raw: string | null): number | undefined {
  if (!raw) return undefined
  const n = Number.parseInt(raw, 10)
  if (!Number.isFinite(n) || n < 1) return undefined
  return n
}

function safeDecode(seg: string): string {
  try {
    return decodeURIComponent(seg)
  } catch {
    return seg
  }
}

export function parseRoute(locationInput: string): AppRoute {
  let pathname = locationInput
  let sp = new URLSearchParams()
  try {
    const parsed = new URL(locationInput, 'http://localhost')
    pathname = parsed.pathname
    sp = parsed.searchParams
  } catch {
    pathname = locationInput.split('?')[0] || '/'
  }

  const clean = pathname.replace(/\/+$/, '') || '/'

  if (clean === '/search') {
    const query = (sp.get('q') || '').trim()
    const rawTab = sp.get('tab') || 'all'
    const tab: SearchTab = (VALID_SEARCH_TABS as readonly string[]).includes(rawTab)
      ? (rawTab as SearchTab)
      : 'all'
    return { page: 'search', query, tab }
  }

  if (clean === '/library') {
    const author = (sp.get('author') || '').trim() || undefined
    const narrator = (sp.get('narrator') || '').trim() || undefined
    const query = (sp.get('q') || '').trim() || undefined
    const rawProgress = sp.get('progress') || ''
    const progress: LibraryProgressFilter | undefined = (VALID_PROGRESS as readonly string[]).includes(rawProgress)
      ? (rawProgress as LibraryProgressFilter)
      : undefined
    const rawSort = sp.get('sort') || ''
    const sort: LibrarySort | undefined = (VALID_SORTS as readonly string[]).includes(rawSort)
      ? (rawSort as LibrarySort)
      : undefined
    const pageNum = parsePositiveInt(sp.get('page'))
    const pageSize = parsePositiveInt(sp.get('pageSize'))
    return {
      page: 'library',
      ...(author ? { author } : {}),
      ...(narrator ? { narrator } : {}),
      ...(query ? { query } : {}),
      ...(progress && progress !== 'all' ? { progress } : {}),
      ...(sort && sort !== 'recent' ? { sort } : {}),
      ...(pageNum && pageNum > 1 ? { pageNum } : {}),
      ...(pageSize ? { pageSize } : {}),
    }
  }

  if (clean === '/books' || clean.startsWith('/books/')) {
    const id = clean === '/books' ? '' : safeDecode(clean.slice('/books/'.length))
    if (id) return { page: 'book-detail', id }
    return { page: 'library' }
  }

  if (clean === '/authors') return { page: 'authors' }
  if (clean === '/narrators') return { page: 'narrators' }
  if (clean === '/podcasts') return { page: 'podcasts' }
  if (clean === '/podcast-queue') return { page: 'podcast-queue' }
  if (clean === '/stats') {
    const rawRange = sp.get('range') || ''
    const range: StatsRange | undefined = (VALID_STATS_RANGES as readonly string[]).includes(rawRange)
      ? (rawRange as StatsRange)
      : undefined
    return {
      page: 'stats',
      ...(range && range !== '30d' ? { range } : {}),
    }
  }

  if (clean.startsWith('/podcasts/')) {
    const id = safeDecode(clean.slice('/podcasts/'.length))
    if (id) return { page: 'podcast-detail', id }
    return { page: 'podcasts' }
  }

  if (clean === '/podcast-inbox') {
    const rawFilter = sp.get('filter') || ''
    const filter: PodcastInboxFilter | undefined = (VALID_INBOX_FILTERS as readonly string[]).includes(rawFilter)
      ? (rawFilter as PodcastInboxFilter)
      : undefined
    const pageNum = parsePositiveInt(sp.get('page'))
    const pageSize = parsePositiveInt(sp.get('pageSize'))
    return {
      page: 'podcast-inbox',
      ...(filter && filter !== 'all' ? { filter } : {}),
      ...(pageNum && pageNum > 1 ? { pageNum } : {}),
      ...(pageSize ? { pageSize } : {}),
    }
  }

  if (clean === '/podcast-episodes' || clean.startsWith('/podcast-episodes/')) {
    const id = clean === '/podcast-episodes' ? '' : safeDecode(clean.slice('/podcast-episodes/'.length))
    if (id) return { page: 'podcast-episode-detail', id }
    return { page: 'podcast-inbox' }
  }

  if (clean === '/admin') {
    return { page: 'admin-library' }
  }

  if (clean.startsWith('/admin/')) {
    const seg = safeDecode(clean.slice('/admin/'.length).split('/')[0] || '')
    const mapped = ADMIN_SEG_TO_PAGE[seg] || 'admin-library'
    if (mapped === 'admin-library') {
      const query = (sp.get('q') || '').trim() || undefined
      const pageNum = parsePositiveInt(sp.get('page'))
      const pageSize = parsePositiveInt(sp.get('pageSize'))
      return {
        page: mapped,
        ...(query ? { query } : {}),
        ...(pageNum && pageNum > 1 ? { pageNum } : {}),
        ...(pageSize ? { pageSize } : {}),
      }
    }
    return { page: mapped }
  }

  return { page: 'discover' }
}

export function routeToPath(route: AppRoute): string {
  switch (route.page) {
    case 'discover':
      return '/'
    case 'search': {
      const sp = new URLSearchParams()
      const q = route.query.trim()
      if (q) sp.set('q', q)
      if (route.tab && route.tab !== 'all') sp.set('tab', route.tab)
      const qs = sp.toString()
      return qs ? `/search?${qs}` : '/search'
    }
    case 'library': {
      const sp = new URLSearchParams()
      if (route.query?.trim()) sp.set('q', route.query.trim())
      if (route.author?.trim()) sp.set('author', route.author.trim())
      if (route.narrator?.trim()) sp.set('narrator', route.narrator.trim())
      if (route.progress && route.progress !== 'all') sp.set('progress', route.progress)
      if (route.sort && route.sort !== 'recent') sp.set('sort', route.sort)
      if (route.pageNum && route.pageNum > 1) sp.set('page', String(route.pageNum))
      if (route.pageSize) sp.set('pageSize', String(route.pageSize))
      const qs = sp.toString()
      return qs ? `/library?${qs}` : '/library'
    }
    case 'book-detail':
      return `/books/${encodeURIComponent(route.id)}`
    case 'authors':
      return '/authors'
    case 'narrators':
      return '/narrators'
    case 'podcasts':
      return '/podcasts'
    case 'podcast-queue':
      return '/podcast-queue'
    case 'stats': {
      const sp = new URLSearchParams()
      if (route.range && route.range !== '30d') sp.set('range', route.range)
      const qs = sp.toString()
      return qs ? `/stats?${qs}` : '/stats'
    }
    case 'podcast-detail':
      return `/podcasts/${encodeURIComponent(route.id)}`
    case 'podcast-inbox': {
      const sp = new URLSearchParams()
      if (route.filter && route.filter !== 'all') sp.set('filter', route.filter)
      if (route.pageNum && route.pageNum > 1) sp.set('page', String(route.pageNum))
      if (route.pageSize) sp.set('pageSize', String(route.pageSize))
      const qs = sp.toString()
      return qs ? `/podcast-inbox?${qs}` : '/podcast-inbox'
    }
    case 'podcast-episode-detail':
      return `/podcast-episodes/${encodeURIComponent(route.id)}`
    case 'admin-library': {
      const sp = new URLSearchParams()
      if (route.query?.trim()) sp.set('q', route.query.trim())
      if (route.pageNum && route.pageNum > 1) sp.set('page', String(route.pageNum))
      if (route.pageSize) sp.set('pageSize', String(route.pageSize))
      const qs = sp.toString()
      return qs ? `/admin/library?${qs}` : '/admin/library'
    }
    case 'admin-scraper':
    case 'admin-users':
    case 'admin-connect':
    case 'admin-trash':
    case 'admin-settings':
      return `/admin/${ADMIN_PAGE_TO_SEG[route.page]}`
  }
}

export function routeTitle(route: AppRoute): string {
  switch (route.page) {
    case 'discover':
      return 'StoryHub · 私人有声书房'
    case 'search':
      return route.query.trim() ? `搜索「${route.query.trim()}」 · StoryHub` : '全局搜索 · StoryHub'
    case 'library':
      return '全部书架 · StoryHub'
    case 'book-detail':
      return '书籍详情 · StoryHub'
    case 'authors':
      return '原著作者 · StoryHub'
    case 'narrators':
      return '演播主播 · StoryHub'
    case 'podcasts':
      return '播客订阅 · StoryHub'
    case 'podcast-queue':
      return '待播队列 · StoryHub'
    case 'stats':
      return '收听统计 · StoryHub'
    case 'podcast-detail':
      return '播客详情 · StoryHub'
    case 'podcast-inbox':
      return '最新单集 · StoryHub'
    case 'podcast-episode-detail':
      return '单集详情与 AI · StoryHub'
    case 'admin-scraper':
      return '整理刮削中心 · StoryHub'
    case 'admin-library':
      return '书库管理 · StoryHub'
    case 'admin-users':
      return '用户管理 · StoryHub'
    case 'admin-connect':
      return '客户端接入 · StoryHub'
    case 'admin-trash':
      return '回收站 · StoryHub'
    case 'admin-settings':
      return '系统设置 · StoryHub'
  }
}

function getCurrentLocationPath(): string {
  return `${window.location.pathname}${window.location.search}`
}

function getHistoryIndex(state: unknown): number | null {
  if (!state || typeof state !== 'object') return null
  const idx = (state as { shIdx?: unknown }).shIdx
  return typeof idx === 'number' && Number.isFinite(idx) && idx >= 0 ? idx : null
}

export function useRoute(opts?: { onBeforeRouteChange?: (prevPath: string) => void }) {
  const onBeforeRef = useRef(opts?.onBeforeRouteChange)
  onBeforeRef.current = opts?.onBeforeRouteChange

  const [state, setState] = useState<{
    route: AppRoute
    navType: NavigationType
    path: string
    historyIdx: number
  }>(() => {
    const path = typeof window !== 'undefined' ? getCurrentLocationPath() : '/'
    const route = parseRoute(path)
    const idx = typeof window !== 'undefined' ? getHistoryIndex(window.history.state) ?? 0 : 0
    return { route, navType: 'init', path, historyIdx: idx }
  })

  useEffect(() => {
    if (typeof window === 'undefined') return
    if (getHistoryIndex(window.history.state) === null) {
      window.history.replaceState({ ...(window.history.state || {}), shIdx: 0 }, '', getCurrentLocationPath())
    }
    const onPopState = () => {
      onBeforeRef.current?.(state.path)
      const nextPath = getCurrentLocationPath()
      const nextRoute = parseRoute(nextPath)
      const nextIdx = getHistoryIndex(window.history.state) ?? 0
      setState({ route: nextRoute, navType: 'pop', path: nextPath, historyIdx: nextIdx })
    }
    window.addEventListener('popstate', onPopState)
    return () => window.removeEventListener('popstate', onPopState)
  }, [state.path])

  useEffect(() => {
    if (typeof document !== 'undefined') {
      document.title = routeTitle(state.route)
    }
  }, [state.route])

  const navigate = useCallback((nextRoute: AppRoute, options?: { replace?: boolean }) => {
    const nextPath = routeToPath(nextRoute)
    setState((cur) => {
      if (cur.path === nextPath && !options?.replace) {
        return cur
      }
      onBeforeRef.current?.(cur.path)
      const replace = Boolean(options?.replace)
      const nextIdx = replace ? cur.historyIdx : cur.historyIdx + 1
      if (typeof window !== 'undefined') {
        if (replace) {
          window.history.replaceState({ shIdx: nextIdx }, '', nextPath)
        } else {
          window.history.pushState({ shIdx: nextIdx }, '', nextPath)
        }
      }
      return {
        route: parseRoute(nextPath),
        navType: replace ? 'replace' : 'push',
        path: nextPath,
        historyIdx: nextIdx,
      }
    })
  }, [])

  const goBack = useCallback(
    (fallbackRoute: AppRoute) => {
      if (typeof window !== 'undefined' && state.historyIdx > 0) {
        window.history.back()
        return
      }
      navigate(fallbackRoute, { replace: true })
    },
    [state.historyIdx, navigate],
  )

  return {
    route: state.route,
    routeKey: state.path,
    navType: state.navType,
    canGoBack: state.historyIdx > 0,
    navigate,
    goBack,
  }
}
