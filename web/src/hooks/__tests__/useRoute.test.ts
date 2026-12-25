import { describe, expect, it } from 'vitest'
import { parseRoute, routeToPath, type AppRoute } from '../useRoute'

describe('useRoute helpers', () => {
  it('parses and round-trips all core routes including Unicode queries', () => {
    const cases: AppRoute[] = [
      { page: 'discover' },
      { page: 'search', query: '三体', tab: 'books' },
      { page: 'search', query: '', tab: 'all' },
      {
        page: 'library',
        author: '刘慈欣',
        narrator: '王明军',
        query: '地球往事',
        progress: 'in_progress',
        sort: 'title',
        pageNum: 3,
        pageSize: 48,
      },
      { page: 'book-detail', id: 'bk-abc-123' },
      { page: 'authors' },
      { page: 'narrators' },
      { page: 'podcasts' },
      { page: 'podcast-queue' },
      { page: 'stats' },
      { page: 'stats', range: 'year' },
      { page: 'podcast-detail', id: 'pod-01' },
      { page: 'podcast-inbox', filter: 'unplayed', pageNum: 2, pageSize: 60 },
      { page: 'podcast-episode-detail', id: 'pe-99' },
      { page: 'admin-scraper' },
      { page: 'admin-library', query: '科幻', pageNum: 2, pageSize: 50 },
      { page: 'admin-users' },
      { page: 'admin-connect' },
      { page: 'admin-trash' },
      { page: 'admin-settings' },
    ]

    for (const r of cases) {
      const path = routeToPath(r)
      expect(parseRoute(path)).toEqual(r)
    }
  })

  it('handles invalid params and fallback paths gracefully', () => {
    expect(parseRoute('/unknown/path')).toEqual({ page: 'discover' })
    expect(parseRoute('/admin')).toEqual({ page: 'admin-library' })
    expect(parseRoute('/admin/nonexistent')).toEqual({ page: 'admin-library' })
    expect(parseRoute('/search?q=hello&tab=bogus')).toEqual({
      page: 'search',
      query: 'hello',
      tab: 'all',
    })
    expect(parseRoute('/library?progress=weird&sort=bad&page=-5&pageSize=0')).toEqual({
      page: 'library',
    })
    expect(parseRoute('/podcast-inbox?filter=invalid&page=1')).toEqual({
      page: 'podcast-inbox',
    })
    expect(parseRoute('/books/')).toEqual({ page: 'library' })
    expect(parseRoute('/podcasts/')).toEqual({ page: 'podcasts' })
    expect(parseRoute('/podcast-episodes/')).toEqual({ page: 'podcast-inbox' })
    expect(parseRoute('/stats?range=invalid')).toEqual({ page: 'stats' })
    expect(parseRoute('/stats?range=30d')).toEqual({ page: 'stats' })
  })
})
