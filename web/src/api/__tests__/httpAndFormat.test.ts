import { afterEach, describe, expect, it, vi } from 'vitest'
import { createHttpClient, setToken } from '../http'
import { coverUrl, podcastCoverUrl, podcastEpisodeStreamUrl, streamUrl } from '../urls'
import { formatBookListenBadge, formatBytes, formatDuration, formatTotalHours } from '../../utils/format'
import type { PlaybackProgress } from '../types'

const storageMap = new Map<string, string>()

afterEach(() => {
  storageMap.clear()
  vi.unstubAllGlobals()
})

function stubLocalStorage() {
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => storageMap.get(k) ?? null,
    setItem: (k: string, v: string) => {
      storageMap.set(k, v)
    },
    removeItem: (k: string) => {
      storageMap.delete(k)
    },
  })
}

describe('createHttpClient', () => {
  it('attaches Bearer token and JSON Content-Type, and skips Content-Type for FormData', async () => {
    const fetchFn = vi.fn<typeof fetch>(async () => new Response(JSON.stringify({ ok: true }), { status: 200 }))
    const http = createHttpClient({ fetchFn, getToken: () => 'tok-123', setToken: vi.fn(), onUnauthorized: vi.fn() })

    await http.request('/books', { method: 'POST', body: JSON.stringify({ title: '三体' }) })
    const firstHeaders = fetchFn.mock.calls[0]?.[1]?.headers as Headers
    expect(firstHeaders.get('Authorization')).toBe('Bearer tok-123')
    expect(firstHeaders.get('Content-Type')).toBe('application/json')

    const fd = new FormData()
    fd.append('file', 'data')
    await http.request('/upload', { method: 'POST', body: fd })
    const secondHeaders = fetchFn.mock.calls[1]?.[1]?.headers as Headers
    expect(secondHeaders.get('Authorization')).toBe('Bearer tok-123')
    expect(secondHeaders.has('Content-Type')).toBe(false)
  })

  it('clears token and triggers onUnauthorized on 401, and extracts server error message', async () => {
    const setTok = vi.fn()
    const onUnauthorized = vi.fn()
    const fetchFn = vi.fn(async () => new Response(JSON.stringify({ error: '登录已过期' }), { status: 401 }))
    const http = createHttpClient({ fetchFn, getToken: () => 'tok-old', setToken: setTok, onUnauthorized })

    await expect(http.request('/auth/me')).rejects.toThrow('登录已过期')
    expect(setTok).toHaveBeenCalledWith('')
    expect(onUnauthorized).toHaveBeenCalledTimes(1)
  })

  it('sendKeepalive skips when unauthenticated and sends keepalive PUT when authenticated', () => {
    const fetchFn = vi.fn(async () => new Response('{}', { status: 200 }))
    let token = ''
    const http = createHttpClient({
      fetchFn,
      getToken: () => token,
      setToken: vi.fn(),
      onUnauthorized: vi.fn(),
    })

    http.sendKeepalive('/books/b1/progress', { positionSec: 12 })
    expect(fetchFn).not.toHaveBeenCalled()

    token = 'tok-live'
    http.sendKeepalive('/books/b1/progress', { positionSec: 12 })
    expect(fetchFn).toHaveBeenCalledWith(
      '/api/v1/books/b1/progress',
      expect.objectContaining({
        method: 'PUT',
        keepalive: true,
        headers: {
          'Content-Type': 'application/json',
          Authorization: 'Bearer tok-live',
        },
        body: JSON.stringify({ positionSec: 12 }),
      }),
    )
  })
})

describe('url builders', () => {
  it('uses unified cid parameter for versioned cover URLs and builds stream URLs', () => {
    stubLocalStorage()
    setToken('abc')
    expect(coverUrl('b1', 300)).toBe('/api/v1/books/b1/cover?size=300&token=abc')
    expect(coverUrl('b1', 300, 'hash-1')).toBe('/api/v1/books/b1/cover?size=300&token=abc&cid=hash-1')
    expect(podcastCoverUrl('p1', 200, 'v2')).toBe('/api/v1/podcasts/p1/cover?size=200&token=abc&cid=v2')
    expect(streamUrl('ep1')).toBe('/api/v1/episodes/ep1/stream?token=abc')
    expect(streamUrl('ep1', '64k')).toBe('/api/v1/episodes/ep1/stream?token=abc&quality=64k')
    expect(podcastEpisodeStreamUrl('pep1', '128k')).toBe(
      '/api/v1/podcast-episodes/pep1/stream?token=abc&quality=128k',
    )
  })
})

describe('format utilities', () => {
  it('formats durations, total hours, bytes, and book listen badges consistently', () => {
    expect(formatDuration(0)).toBe('00:00')
    expect(formatDuration(Number.NaN)).toBe('00:00')
    expect(formatDuration(65)).toBe('01:05')
    expect(formatDuration(3661)).toBe('1:01:01')

    expect(formatTotalHours(0)).toBe('0 分钟')
    expect(formatTotalHours(20)).toBe('1 分钟')
    expect(formatTotalHours(45 * 60)).toBe('45 分钟')
    expect(formatTotalHours(3600)).toBe('1 小时')
    expect(formatTotalHours(5400)).toBe('1 小时 30 分')

    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(1536)).toBe('1.5 KB')

    const base: PlaybackProgress = {
      username: 'a',
      bookId: 'b1',
      currentEpisodeId: 'ep1',
      episodePositionSec: 0,
      totalPositionSec: 0,
      progressRatio: 0.5,
      playbackSpeed: 1,
      isFinished: false,
      lastPlayedAt: 1,
      updatedAt: 1,
    }
    expect(formatBookListenBadge(null)).toBeNull()
    expect(formatBookListenBadge(base)).toBeNull()
    expect(formatBookListenBadge({ ...base, isFinished: true, finishCount: 2 })).toEqual({
      text: '已听完 2 遍',
      variant: 'finished',
    })
    expect(formatBookListenBadge({ ...base, isFinished: false, finishCount: 1 })).toEqual({
      text: '二刷中',
      variant: 'relistening',
    })
  })
})
