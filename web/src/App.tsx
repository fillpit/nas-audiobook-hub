import { useEffect, useRef, useState } from 'react'
import {
  BarChart3,
  BookOpen,
  Compass,
  Headphones,
  Library,
  ListMusic,
  LogOut,
  Mic2,
  Radio,
  Rss,
  Settings,
  Smartphone,
  Sparkles,
  Trash2,
  Users,
} from 'lucide-react'
import { AccountModal } from './components/AccountModal'
import { AudioController } from './components/AudioController'
import { LoginPage } from './components/LoginPage'
import { PlayerBar } from './components/PlayerBar'
import { ProgressSyncManager } from './components/ProgressSyncManager'
import { ThemeSelector } from './components/ThemeSelector'
import { TopBar } from './components/TopBar'
import {
  getScrollPosition,
  setScrollPosition,
  useRoute,
  type AdminPageKey,
  type AppRoute,
} from './hooks/useRoute'
import { AdminConnectPage } from './pages/admin/AdminConnectPage'
import { AdminLibraryPage } from './pages/admin/AdminLibraryPage'
import { AdminScraperPage } from './pages/admin/AdminScraperPage'
import { AdminSettingsPage } from './pages/admin/AdminSettingsPage'
import { AdminTrashPage } from './pages/admin/AdminTrashPage'
import { AdminUsersPage } from './pages/admin/AdminUsersPage'
import { BookDetailPage } from './pages/user/BookDetailPage'
import { DiscoverPage } from './pages/user/DiscoverPage'
import { FacetsPage } from './pages/user/FacetsPage'
import { LibraryPage } from './pages/user/LibraryPage'
import { PodcastDetailPage } from './pages/user/PodcastDetailPage'
import { PodcastEpisodePage } from './pages/user/PodcastEpisodePage'
import { PodcastInboxPage } from './pages/user/PodcastInboxPage'
import { PodcastQueuePage } from './pages/user/PodcastQueuePage'
import { PodcastsPage } from './pages/user/PodcastsPage'
import { SearchPage } from './pages/user/SearchPage'
import { StatsPage } from './pages/user/StatsPage'
import { useAuthStore } from './stores/useAuthStore'
import { usePodcastQueueStore } from './stores/usePodcastQueueStore'
import {
  avatarColorClass,
  canAccessAudiobooks,
  canAccessPodcasts,
  userDisplayLabel,
} from './utils/permissions'

type SidebarPageKey =
  | 'discover'
  | 'library'
  | 'authors'
  | 'narrators'
  | 'podcasts'
  | 'podcast-inbox'
  | 'podcast-queue'
  | 'stats'
  | AdminPageKey

export default function App() {
  const user = useAuthStore((s) => s.user)
  const checked = useAuthStore((s) => s.checked)
  const init = useAuthStore((s) => s.init)
  const logout = useAuthStore((s) => s.logout)

  const mainRef = useRef<HTMLElement | null>(null)
  const prevUserIdRef = useRef<string | null>(null)

  const { route, routeKey, navType, canGoBack, navigate, goBack } = useRoute({
    onBeforeRouteChange: (prevPath) => {
      if (mainRef.current) {
        setScrollPosition(prevPath, mainRef.current.scrollTop)
      }
    },
  })

  const [mobileMenuOpen, setMobileMenuOpen] = useState(false)
  const [showAccount, setShowAccount] = useState(false)

  useEffect(() => {
    void init()
    const onUnauth = () => logout()
    window.addEventListener('storyhub:unauthorized', onUnauth)
    return () => window.removeEventListener('storyhub:unauthorized', onUnauth)
  }, [])

  // Only reset route when switching between different logged-in user accounts
  useEffect(() => {
    if (!user?.id) {
      prevUserIdRef.current = null
      return
    }
    if (prevUserIdRef.current && prevUserIdRef.current !== user.id) {
      navigate({ page: 'discover' }, { replace: true })
    }
    prevUserIdRef.current = user.id
  }, [user?.id, navigate])

  // Restore scroll position on pop, reset to top on push
  useEffect(() => {
    const el = mainRef.current
    if (!el) return
    if (navType === 'pop') {
      const targetTop = getScrollPosition(routeKey)
      requestAnimationFrame(() => {
        if (mainRef.current) mainRef.current.scrollTop = targetTop
      })
    } else if (navType === 'push') {
      el.scrollTop = 0
    }
  }, [routeKey, navType])

  const allowBooks = canAccessAudiobooks(user)
  const allowPodcasts = canAccessPodcasts(user)
  const queueCount = usePodcastQueueStore((s) => s.items.length)
  const loadPodcastQueue = usePodcastQueueStore((s) => s.loadQueue)
  const resetPodcastQueue = usePodcastQueueStore((s) => s.reset)

  useEffect(() => {
    if (user?.id && allowPodcasts) {
      void loadPodcastQueue(false)
    } else {
      resetPodcastQueue()
    }
  }, [user?.id, allowPodcasts, loadPodcastQueue, resetPodcastQueue])

  useEffect(() => {
    if (!user) return
    const needsBooks =
      route.page === 'library' ||
      route.page === 'book-detail' ||
      route.page === 'authors' ||
      route.page === 'narrators'
    const needsPodcasts =
      route.page === 'podcasts' ||
      route.page === 'podcast-detail' ||
      route.page === 'podcast-inbox' ||
      route.page === 'podcast-queue' ||
      route.page === 'podcast-episode-detail'
    const needsAdmin = route.page.startsWith('admin-')
    if (
      (needsBooks && !allowBooks) ||
      (needsPodcasts && !allowPodcasts) ||
      ((route.page === 'search' || route.page === 'stats') && !allowBooks && !allowPodcasts) ||
      (needsAdmin && !user.isAdmin)
    ) {
      navigate({ page: 'discover' }, { replace: true })
    }
  }, [user, route.page, allowBooks, allowPodcasts, navigate])

  if (!checked) {
    return (
      <div className="flex h-full w-full items-center justify-center bg-sh-canvas text-sm text-sh-secondary">
        正在初始化 StoryHub...
      </div>
    )
  }

  if (!user) {
    return <LoginPage />
  }

  const scrollMainToTop = () => {
    if (mainRef.current) mainRef.current.scrollTop = 0
  }

  const go = (next: AppRoute, opts?: { replace?: boolean }) => {
    setMobileMenuOpen(false)
    navigate(next, opts)
  }

  const openBook = (bookId: string) => go({ page: 'book-detail', id: bookId })
  const openPodcast = (podcastId: string) => go({ page: 'podcast-detail', id: podcastId })
  const openPodcastEpisode = (episodeId: string) =>
    go({ page: 'podcast-episode-detail', id: episodeId })

  const navItem = (key: SidebarPageKey, label: string, Icon: typeof BookOpen, badge?: number) => {
    const active = route.page === key
    return (
      <button
        key={key}
        type="button"
        onClick={() => go({ page: key } as AppRoute)}
        className={`flex w-full cursor-pointer items-center gap-2.5 rounded-xl px-3 py-2 text-xs font-medium transition ${
          active
            ? 'bg-sh-accent-soft text-sh-accent-text'
            : 'text-sh-secondary hover:bg-sh-tint hover:text-sh-heading'
        }`}
      >
        <Icon className="h-4 w-4 shrink-0" />
        <span className="flex-1 text-left">{label}</span>
        {typeof badge === 'number' && badge > 0 && (
          <span className="rounded-full bg-sh-accent-soft px-1.5 py-0.5 text-[10px] font-semibold text-sh-accent-text tabular-nums">
            {badge}
          </span>
        )}
      </button>
    )
  }

  const sidebarContent = (
    <div className="flex h-full flex-col justify-between p-4">
      <div className="space-y-6">
        <button
          type="button"
          onClick={() => go({ page: 'discover' })}
          className="flex cursor-pointer items-center gap-2.5 px-2 text-left"
        >
          <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-sh-accent-soft text-sh-accent">
            <Headphones className="h-5 w-5" />
          </div>
          <div>
            <div className="text-sm font-bold text-sh-heading">StoryHub</div>
            <div className="text-[11px] text-sh-tertiary">私人有声书房</div>
          </div>
        </button>

        <div className="space-y-1">
          <div className="px-3 pb-1 text-[10px] font-semibold uppercase tracking-wider text-sh-tertiary">
            听书空间
          </div>
          {navItem('discover', '首页 · 继续收听', Compass)}
          {allowBooks && (
            <>
              {navItem('library', '全部书架', Library)}
              {navItem('authors', '原著作者', Users)}
              {navItem('narrators', '演播主播', Mic2)}
            </>
          )}
          {allowPodcasts && (
            <>
              {navItem('podcasts', '播客订阅', Radio)}
              {navItem('podcast-inbox', '最新单集', Rss)}
              {navItem('podcast-queue', '待播队列', ListMusic, queueCount)}
            </>
          )}
          {(allowBooks || allowPodcasts) && navItem('stats', '收听统计', BarChart3)}
        </div>

        {user.isAdmin && (
          <div className="space-y-1">
            <div className="px-3 pb-1 text-[10px] font-semibold uppercase tracking-wider text-sh-tertiary">
              管理控制台
            </div>
            {navItem('admin-scraper', '整理刮削中心', Sparkles)}
            {navItem('admin-library', '书库管理', BookOpen)}
            {navItem('admin-users', '用户管理', Users)}
            {navItem('admin-connect', '客户端接入', Smartphone)}
            {navItem('admin-trash', '回收站', Trash2)}
            {navItem('admin-settings', '系统设置', Settings)}
          </div>
        )}
      </div>

      <div className="space-y-3 border-t border-sh-border pt-3">
        <ThemeSelector />
        <div className="flex items-center justify-between gap-2 px-1 text-xs text-sh-secondary">
          <button
            type="button"
            onClick={() => setShowAccount(true)}
            title="个人账号与密码"
            className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-lg px-1.5 py-1 text-left transition hover:bg-sh-tint"
          >
            <div
              className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-md border text-[11px] font-bold ${avatarColorClass(user.username)}`}
            >
              {userDisplayLabel(user).slice(0, 1).toUpperCase()}
            </div>
            <span className="truncate font-medium text-sh-fg">{userDisplayLabel(user)}</span>
          </button>
          <button
            type="button"
            onClick={logout}
            title="退出登录"
            className="cursor-pointer rounded-lg p-1.5 text-sh-tertiary hover:bg-sh-tint hover:text-sh-danger-text"
          >
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </div>
    </div>
  )

  return (
    <div className="flex h-full w-full flex-col bg-sh-canvas text-sh-fg">
      <AudioController />

      <div className="flex min-h-0 flex-1 overflow-hidden">
        <aside className="hidden w-60 shrink-0 border-r border-sh-border bg-sh-sidebar md:block">
          {sidebarContent}
        </aside>

        {mobileMenuOpen && (
          <div className="fixed inset-0 z-40 flex md:hidden">
            <div className="w-64 border-r border-sh-border-strong bg-sh-sidebar shadow-2xl">
              {sidebarContent}
            </div>
            <button
              type="button"
              onClick={() => setMobileMenuOpen(false)}
              aria-label="关闭导航菜单"
              className="flex-1 bg-black/50"
            />
          </div>
        )}

        <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
          <TopBar
            showSearch={allowBooks || allowPodcasts}
            searchQuery={route.page === 'search' ? route.query : ''}
            canGoBack={
              canGoBack ||
              route.page === 'book-detail' ||
              route.page === 'podcast-detail' ||
              route.page === 'podcast-episode-detail'
            }
            mobileMenuOpen={mobileMenuOpen}
            onToggleMobileMenu={() => setMobileMenuOpen((v) => !v)}
            onGoBack={() => {
              const fallback: AppRoute =
                route.page === 'book-detail'
                  ? { page: 'library' }
                  : route.page === 'podcast-detail'
                    ? { page: 'podcasts' }
                    : route.page === 'podcast-episode-detail'
                      ? { page: 'podcast-inbox' }
                      : { page: 'discover' }
              goBack(fallback)
            }}
            onSearchSubmit={(q) => {
              go({
                page: 'search',
                query: q,
                tab: route.page === 'search' ? route.tab : 'all',
              })
            }}
            onGoHome={() => go({ page: 'discover' })}
          />

          <main ref={mainRef} className="sh-ambient-bg sh-scroll flex-1 p-5 sm:p-7">
            <div className="mx-auto max-w-7xl">
              {route.page === 'book-detail' ? (
                <BookDetailPage
                  bookId={route.id}
                  onBack={() => goBack({ page: 'library' })}
                />
              ) : route.page === 'podcast-episode-detail' ? (
                <PodcastEpisodePage
                  episodeId={route.id}
                  onBack={() => goBack({ page: 'podcast-inbox' })}
                  onOpenPodcast={openPodcast}
                  onOpenSettings={() => go({ page: 'admin-settings' })}
                />
              ) : route.page === 'podcast-detail' ? (
                <PodcastDetailPage
                  podcastId={route.id}
                  onBack={() => goBack({ page: 'podcasts' })}
                  onOpenEpisode={openPodcastEpisode}
                />
              ) : route.page === 'search' ? (
                <SearchPage
                  query={route.query}
                  tab={route.tab}
                  allowBooks={allowBooks}
                  allowPodcasts={allowPodcasts}
                  onTabChange={(tab) => go({ page: 'search', query: route.query, tab }, { replace: true })}
                  onSearch={(q) => go({ page: 'search', query: q, tab: route.tab })}
                  onOpenBook={openBook}
                  onOpenPodcast={openPodcast}
                  onOpenPodcastEpisode={openPodcastEpisode}
                  onSelectAuthor={(author) => go({ page: 'library', author })}
                  onSelectNarrator={(narrator) => go({ page: 'library', narrator })}
                />
              ) : route.page === 'discover' ? (
                <DiscoverPage
                  onOpenBook={openBook}
                  onOpenPodcast={openPodcast}
                  onOpenPodcastEpisode={openPodcastEpisode}
                  onGoLibrary={() => go({ page: 'library' })}
                  onGoPodcastInbox={() => go({ page: 'podcast-inbox' })}
                />
              ) : route.page === 'library' ? (
                <LibraryPage
                  initialAuthor={route.author}
                  initialNarrator={route.narrator}
                  initialQuery={route.query}
                  initialProgress={route.progress}
                  initialSort={route.sort}
                  initialPage={route.pageNum}
                  initialPageSize={route.pageSize}
                  onParamsChange={(params) => {
                    navigate({ page: 'library', ...params }, { replace: true })
                  }}
                  onPageChanged={scrollMainToTop}
                  onClearFacet={() =>
                    go(
                      {
                        page: 'library',
                        query: route.query,
                        progress: route.progress,
                        sort: route.sort,
                        pageSize: route.pageSize,
                      },
                      { replace: true },
                    )
                  }
                  onOpenBook={openBook}
                />
              ) : route.page === 'authors' ? (
                <FacetsPage
                  field="author"
                  onSelectFacet={(_, value) => go({ page: 'library', author: value })}
                />
              ) : route.page === 'narrators' ? (
                <FacetsPage
                  field="narrator"
                  onSelectFacet={(_, value) => go({ page: 'library', narrator: value })}
                />
              ) : route.page === 'podcasts' ? (
                <PodcastsPage onOpenPodcast={openPodcast} />
              ) : route.page === 'podcast-queue' ? (
                <PodcastQueuePage
                  onOpenPodcast={openPodcast}
                  onOpenEpisode={openPodcastEpisode}
                  onGoInbox={() => go({ page: 'podcast-inbox' })}
                  onGoPodcasts={() => go({ page: 'podcasts' })}
                />
              ) : route.page === 'stats' ? (
                <StatsPage
                  range={route.range || '30d'}
                  allowBooks={allowBooks}
                  allowPodcasts={allowPodcasts}
                  onRangeChange={(range) => go({ page: 'stats', range }, { replace: true })}
                  onOpenBook={openBook}
                  onOpenPodcast={openPodcast}
                  onOpenPodcastEpisode={openPodcastEpisode}
                  onSelectAuthor={(author) => go({ page: 'library', author })}
                  onSelectNarrator={(narrator) => go({ page: 'library', narrator })}
                />
              ) : route.page === 'podcast-inbox' ? (
                <PodcastInboxPage
                  initialFilter={route.filter}
                  initialPage={route.pageNum}
                  initialPageSize={route.pageSize}
                  onParamsChange={(params) => {
                    navigate({ page: 'podcast-inbox', ...params }, { replace: true })
                  }}
                  onPageChanged={scrollMainToTop}
                  onOpenPodcast={openPodcast}
                  onOpenEpisode={openPodcastEpisode}
                />
              ) : route.page === 'admin-scraper' ? (
                <AdminScraperPage />
              ) : route.page === 'admin-library' ? (
                <AdminLibraryPage
                  initialQuery={route.query}
                  initialPage={route.pageNum}
                  initialPageSize={route.pageSize}
                  onParamsChange={(params) => {
                    navigate({ page: 'admin-library', ...params }, { replace: true })
                  }}
                  onPageChanged={scrollMainToTop}
                  onOpenBook={openBook}
                />
              ) : route.page === 'admin-users' ? (
                <AdminUsersPage />
              ) : route.page === 'admin-connect' ? (
                <AdminConnectPage />
              ) : route.page === 'admin-trash' ? (
                <AdminTrashPage />
              ) : (
                <AdminSettingsPage />
              )}
            </div>
          </main>
        </div>
      </div>

      <ProgressSyncManager key={user.id} />
      <AccountModal open={showAccount} onClose={() => setShowAccount(false)} />
      <PlayerBar
        onOpenBook={openBook}
        onOpenPodcast={openPodcast}
        onOpenPodcastEpisode={openPodcastEpisode}
      />
    </div>
  )
}
