import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Book, Episode, Podcast, PodcastEpisode } from '../../api/types'
import {
  buildBookMediaMetadata,
  buildPodcastMediaMetadata,
  computeMediaPositionState,
} from '../../utils/mediaSession'

describe('mediaSession helpers', () => {
  beforeEach(() => {
    const store = new Map<string, string>()
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => store.set(k, v),
      removeItem: (k: string) => store.delete(k),
    })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })
  it('builds book metadata with author, narrator, and absolute artwork URLs', () => {
    const book = {
      id: 'b-1',
      title: '三体',
      author: '刘慈欣',
      narrator: '王明军',
      coverArtId: 'cid-abc',
      updatedAt: 100,
    } as Book
    const episode = {
      id: 'ep-1',
      title: '第 1 集 科学边界',
    } as Episode

    const meta = buildBookMediaMetadata(book, episode, 'https://story.example.com')
    expect(meta.title).toBe('第 1 集 科学边界')
    expect(meta.artist).toBe('刘慈欣 · 演播：王明军')
    expect(meta.album).toBe('三体')
    expect(meta.artwork).toHaveLength(5)
    expect(meta.artwork[0].sizes).toBe('96x96')
    expect(meta.artwork[0].src).toContain('https://story.example.com/api/v1/books/b-1/cover?size=96')
    expect(meta.artwork[0].src).toContain('cid=cid-abc')
    expect(meta.artwork[4].sizes).toBe('512x512')
  })

  it('falls back to book title and unknown artist when optional book fields are empty', () => {
    const book = { id: 'b-2', title: '无名书' } as Book
    const meta = buildBookMediaMetadata(book, null, '')
    expect(meta.title).toBe('无名书')
    expect(meta.artist).toBe('未知作者')
    expect(meta.album).toBe('无名书')
    expect(meta.artwork[0].src).toMatch(/^\/api\/v1\/books\/b-2\/cover\?size=96/)
  })

  it('builds podcast metadata with fallback to episode podcastTitle', () => {
    const podcast = {
      id: 'p-1',
      title: '故事FM',
      author: '爱哲',
      coverArtId: 'pod-cid',
    } as Podcast
    const episode = {
      id: 'pe-1',
      podcastId: 'p-1',
      title: 'EP.100 声音档案',
      podcastTitle: '故事FM',
    } as PodcastEpisode

    const meta = buildPodcastMediaMetadata(podcast, episode, 'http://localhost:4534')
    expect(meta.title).toBe('EP.100 声音档案')
    expect(meta.artist).toBe('爱哲')
    expect(meta.album).toBe('故事FM')
    expect(meta.artwork).toHaveLength(5)
    expect(meta.artwork[2].src).toContain('http://localhost:4534/api/v1/podcasts/p-1/cover?size=256')
    expect(meta.artwork[2].src).toContain('cid=pod-cid')

    const metaNoPod = buildPodcastMediaMetadata(null, {
      id: 'pe-2',
      podcastId: 'p-2',
      title: 'Single Ep',
      podcastTitle: 'Fallback Show',
      podcastCoverArtId: 'ep-cid',
    } as PodcastEpisode, 'http://localhost:4534')
    expect(metaNoPod.artist).toBe('Fallback Show')
    expect(metaNoPod.album).toBe('Fallback Show')
    expect(metaNoPod.artwork[0].src).toContain('cid=ep-cid')
  })

  it('computes and clamps MediaPositionState safely', () => {
    expect(computeMediaPositionState({ duration: 0, currentTime: 10, playbackRate: 1 })).toBeNull()
    expect(computeMediaPositionState({ duration: NaN, currentTime: 10, playbackRate: 1 })).toBeNull()
    expect(computeMediaPositionState({ duration: -5, currentTime: 10, playbackRate: 1 })).toBeNull()

    expect(computeMediaPositionState({ duration: 120, currentTime: -10, playbackRate: 0 })).toEqual({
      duration: 120,
      playbackRate: 1,
      position: 0,
    })
    expect(computeMediaPositionState({ duration: 120, currentTime: 250, playbackRate: 1.5 })).toEqual({
      duration: 120,
      playbackRate: 1.5,
      position: 120,
    })
    expect(computeMediaPositionState({ duration: 120, currentTime: NaN, playbackRate: -1 })).toEqual({
      duration: 120,
      playbackRate: 1,
      position: 0,
    })
  })
})
