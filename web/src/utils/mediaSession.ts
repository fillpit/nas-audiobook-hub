import { coverUrl, podcastCoverUrl } from '../api/urls'
import type { Book, Episode, Podcast, PodcastEpisode } from '../api/types'

const ARTWORK_SIZES = [96, 192, 256, 384, 512] as const

export interface MediaMetadataDescriptor {
  title: string
  artist: string
  album: string
  artwork: MediaImage[]
}

export function buildMediaArtwork(
  urlBuilder: (size: number) => string,
  origin: string,
): MediaImage[] {
  return ARTWORK_SIZES.map((size) => {
    const rel = urlBuilder(size)
    let src = rel
    if (origin) {
      try {
        src = new URL(rel, origin).href
      } catch {
        src = rel
      }
    }
    return {
      src,
      sizes: `${size}x${size}`,
    }
  })
}

export function buildBookMediaMetadata(
  book: Book,
  episode: Episode | null,
  origin: string,
): MediaMetadataDescriptor {
  const artistParts: string[] = []
  if (book.author) artistParts.push(book.author)
  if (book.narrator) artistParts.push(`演播：${book.narrator}`)
  const cacheBust = book.coverArtId || book.updatedAt || undefined
  return {
    title: episode?.title || book.title,
    artist: artistParts.join(' · ') || '未知作者',
    album: book.title,
    artwork: buildMediaArtwork((size) => coverUrl(book.id, size, cacheBust), origin),
  }
}

export function buildPodcastMediaMetadata(
  podcast: Podcast | null,
  episode: PodcastEpisode,
  origin: string,
): MediaMetadataDescriptor {
  const podcastId = podcast?.id || episode.podcastId
  const cacheBust = podcast?.coverArtId || episode.podcastCoverArtId || undefined
  return {
    title: episode.title,
    artist: podcast?.author || episode.podcastTitle || podcast?.title || '播客',
    album: podcast?.title || episode.podcastTitle || '',
    artwork: podcastId
      ? buildMediaArtwork((size) => podcastCoverUrl(podcastId, size, cacheBust), origin)
      : [],
  }
}

export function computeMediaPositionState(input: {
  duration: number
  currentTime: number
  playbackRate: number
}): MediaPositionState | null {
  const { duration, currentTime, playbackRate } = input
  if (!Number.isFinite(duration) || duration <= 0) {
    return null
  }
  const safeTime = Number.isFinite(currentTime) ? currentTime : 0
  const position = Math.min(duration, Math.max(0, safeTime))
  const rate = Number.isFinite(playbackRate) && playbackRate > 0 ? playbackRate : 1
  return {
    duration,
    playbackRate: rate,
    position,
  }
}
