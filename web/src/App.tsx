import { useEffect, useState } from 'react'
import {
  BookOpen,
  Compass,
  Headphones,
  Library,
  LogOut,
  Menu,
  Mic2,
  Radio,
  Rss,
  Settings,
  Smartphone,
  Sparkles,
  Trash2,
  Users,
  X,
} from 'lucide-react'
import { AudioController } from './components/AudioController'
import { LoginPage } from './components/LoginPage'
import { PlayerBar } from './components/PlayerBar'
import { ProgressSyncManager } from './components/ProgressSyncManager'
import { AdminConnectPage } from './pages/admin/AdminConnectPage'
import { AdminLibraryPage } from './pages/admin/AdminLibraryPage'
import { AdminScraperPage } from './pages/admin/AdminScraperPage'
import { AdminSettingsPage } from './pages/admin/AdminSettingsPage'
import { AdminTrashPage } from './pages/admin/AdminTrashPage'
import { BookDetailPage } from './pages/user/BookDetailPage'
import { DiscoverPage } from './pages/user/DiscoverPage'
import { FacetsPage } from './pages/user/FacetsPage'
import { LibraryPage } from './pages/user/LibraryPage'
import { PodcastDetailPage } from './pages/user/PodcastDetailPage'
import { PodcastEpisodePage } from './pages/user/PodcastEpisodePage'
import { PodcastInboxPage } from './pages/user/PodcastInboxPage'
import { PodcastsPage } from './pages/user/PodcastsPage'
import { useAuthStore } from './stores/useAuthStore'

type PageKey =
  | 'discover'
  | 'library'
  | 'authors'
  | 'narrators'
  | 'podcasts'
  | 'podcast-inbox'
  | 'admin-scraper'
  | 'admin-library'
  | 'admin-connect'
  | 'admin-trash'
  | 'admin-settings'

export default function App() {
  const user = useAuthStore((s) => s.user)
  const checked = useAuthStore((s) => s.checked)
  const init = useAuthStore((s) => s.init)
  const logout = useAuthStore((s) => s.logout)

  const [page, setPage] = useState<PageKey>('discover')
  const [selectedBookId, setSelectedBookId] = useState<string | null>(null)
  const [selectedPodcastId, setSelectedPodcastId] = useState<string | null>(null)
  const [selectedPodcastEpisodeId, setSelectedPodcastEpisodeId] = useState<string | null>(null)
  const [facetFilter, setFacetFilter] = useState<{ author?: string; narrator?: string }>({})
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false)

  useEffect(() => {
    void init()
    const onUnauth = () => logout()
    window.addEventListener('storyhub:unauthorized', onUnauth)
    return () => window.removeEventListener('storyhub:unauthorized', onUnauth)
  }, [])

  if (!checked) {
    return (
      <div className="flex h-full w-full items-center justify-center bg-[#0b0d12] text-sm text-slate-400">
        正在初始化 StoryHub...
      </div>
    )
  }

  if (!user) {
    return <LoginPage />
  }

  const navigate = (next: PageKey) => {
    setPage(next)
    setSelectedBookId(null)
    setSelectedPodcastId(null)
    setSelectedPodcastEpisodeId(null)
    setMobileMenuOpen(false)
    if (next !== 'library') {
      setFacetFilter({})
    }
  }

  const openBook = (bookId: string) => {
    setSelectedPodcastId(null)
    setSelectedPodcastEpisodeId(null)
    setSelectedBookId(bookId)
    setMobileMenuOpen(false)
  }

  const openPodcast = (podcastId: string) => {
    setSelectedBookId(null)
    setSelectedPodcastEpisodeId(null)
    setSelectedPodcastId(podcastId)
    setMobileMenuOpen(false)
  }

  const openPodcastEpisode = (episodeId: string) => {
    setSelectedBookId(null)
    setSelectedPodcastEpisodeId(episodeId)
    setMobileMenuOpen(false)
  }

  const navItem = (key: PageKey, label: string, Icon: typeof BookOpen) => {
    const active = page === key && !selectedBookId && !selectedPodcastId && !selectedPodcastEpisodeId
    return (
      <button
        key={key}
        type="button"
        onClick={() => navigate(key)}
        className={`flex w-full cursor-pointer items-center gap-2.5 rounded-xl px-3 py-2 text-xs font-medium transition ${
          active
            ? 'bg-amber-500/15 text-amber-300'
            : 'text-slate-400 hover:bg-white/5 hover:text-slate-200'
        }`}
      >
        <Icon className="h-4 w-4 shrink-0" />
        <span>{label}</span>
      </button>
    )
  }

  const sidebarContent = (
    <div className="flex h-full flex-col justify-between p-4">
      <div className="space-y-6">
        <div className="flex items-center gap-2.5 px-2">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-amber-500/15 text-amber-400">
            <Headphones className="h-5 w-5" />
          </div>
          <div>
            <div className="text-sm font-bold text-white">StoryHub</div>
            <div className="text-[11px] text-slate-500">私人有声书房</div>
          </div>
        </div>

        <div className="space-y-1">
          <div className="px-3 pb-1 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
            听书空间
          </div>
          {navItem('discover', '首页 · 继续收听', Compass)}
          {navItem('library', '全部书架', Library)}
          {navItem('authors', '原著作者', Users)}
          {navItem('narrators', '演播主播', Mic2)}
          {navItem('podcasts', '播客订阅', Radio)}
          {navItem('podcast-inbox', '最新单集', Rss)}
        </div>

        {user.isAdmin && (
          <div className="space-y-1">
            <div className="px-3 pb-1 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
              管理控制台
            </div>
            {navItem('admin-scraper', '整理刮削中心', Sparkles)}
            {navItem('admin-library', '书库管理', BookOpen)}
            {navItem('admin-connect', '客户端接入', Smartphone)}
            {navItem('admin-trash', '回收站', Trash2)}
            {navItem('admin-settings', '系统设置', Settings)}
          </div>
        )}
      </div>

      <div className="border-t border-white/8 pt-3">
        <div className="flex items-center justify-between px-2 text-xs text-slate-400">
          <span className="truncate font-medium text-slate-200">{user.username}</span>
          <button
            type="button"
            onClick={logout}
            title="退出登录"
            className="cursor-pointer rounded-lg p-1.5 text-slate-500 hover:bg-white/5 hover:text-red-400"
          >
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </div>
    </div>
  )

  return (
    <div className="flex h-full w-full flex-col bg-[#0b0d12]">
      <AudioController />

      <div className="flex min-h-0 flex-1 overflow-hidden">
        <aside className="hidden w-60 shrink-0 border-r border-white/8 bg-[#0e1219] md:block">
          {sidebarContent}
        </aside>

        {mobileMenuOpen && (
          <div className="fixed inset-0 z-40 flex md:hidden">
            <div className="w-64 border-r border-white/10 bg-[#0e1219] shadow-2xl">{sidebarContent}</div>
            <button
              type="button"
              onClick={() => setMobileMenuOpen(false)}
              className="flex-1 bg-black/60"
            />
          </div>
        )}

        <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
          <header className="flex items-center justify-between border-b border-white/8 bg-[#0e1219]/80 px-4 py-3 md:hidden">
            <div className="flex items-center gap-2">
              <Headphones className="h-5 w-5 text-amber-400" />
              <span className="text-sm font-bold text-white">StoryHub</span>
            </div>
            <button
              type="button"
              onClick={() => setMobileMenuOpen((v) => !v)}
              className="cursor-pointer rounded-lg p-1.5 text-slate-300 hover:bg-white/5"
            >
              {mobileMenuOpen ? <X className="h-5 w-5" /> : <Menu className="h-5 w-5" />}
            </button>
          </header>

          <main className="sh-ambient-bg sh-scroll flex-1 p-5 sm:p-7">
            <div className="mx-auto max-w-7xl">
              {selectedBookId ? (
                <BookDetailPage
                  bookId={selectedBookId}
                  onBack={() => setSelectedBookId(null)}
                />
              ) : selectedPodcastEpisodeId ? (
                <PodcastEpisodePage
                  episodeId={selectedPodcastEpisodeId}
                  onBack={() => setSelectedPodcastEpisodeId(null)}
                  onOpenPodcast={openPodcast}
                  onOpenSettings={() => navigate('admin-settings')}
                />
              ) : selectedPodcastId ? (
                <PodcastDetailPage
                  podcastId={selectedPodcastId}
                  onBack={() => setSelectedPodcastId(null)}
                  onOpenEpisode={openPodcastEpisode}
                />
              ) : page === 'discover' ? (
                <DiscoverPage
                  onOpenBook={openBook}
                  onOpenPodcast={openPodcast}
                  onOpenPodcastEpisode={openPodcastEpisode}
                  onGoLibrary={() => navigate('library')}
                  onGoPodcastInbox={() => navigate('podcast-inbox')}
                />
              ) : page === 'library' ? (
                <LibraryPage
                  initialAuthor={facetFilter.author}
                  initialNarrator={facetFilter.narrator}
                  onClearFacet={() => setFacetFilter({})}
                  onOpenBook={openBook}
                />
              ) : page === 'authors' ? (
                <FacetsPage
                  field="author"
                  onSelectFacet={(_, value) => {
                    setFacetFilter({ author: value })
                    setPage('library')
                  }}
                />
              ) : page === 'narrators' ? (
                <FacetsPage
                  field="narrator"
                  onSelectFacet={(_, value) => {
                    setFacetFilter({ narrator: value })
                    setPage('library')
                  }}
                />
              ) : page === 'podcasts' ? (
                <PodcastsPage onOpenPodcast={openPodcast} />
              ) : page === 'podcast-inbox' ? (
                <PodcastInboxPage
                  onOpenPodcast={openPodcast}
                  onOpenEpisode={openPodcastEpisode}
                />
              ) : page === 'admin-scraper' ? (
                <AdminScraperPage />
              ) : page === 'admin-library' ? (
                <AdminLibraryPage onOpenBook={openBook} />
              ) : page === 'admin-connect' ? (
                <AdminConnectPage />
              ) : page === 'admin-trash' ? (
                <AdminTrashPage />
              ) : (
                <AdminSettingsPage />
              )}
            </div>
          </main>
        </div>
      </div>

      <ProgressSyncManager />
      <PlayerBar
        onOpenBook={openBook}
        onOpenPodcast={openPodcast}
        onOpenPodcastEpisode={openPodcastEpisode}
      />
    </div>
  )
}
