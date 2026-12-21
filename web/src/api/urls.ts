import { getToken } from './http'

export function progressEventsUrl(): string {
  const tok = encodeURIComponent(getToken())
  return `/api/v1/events/progress?token=${tok}`
}

export function coverUrl(bookId: string, size = 320, cacheBust?: string | number): string {
  const tok = encodeURIComponent(getToken())
  const bust = cacheBust ? `&cid=${encodeURIComponent(String(cacheBust))}` : ''
  return `/api/v1/books/${encodeURIComponent(bookId)}/cover?size=${size}&token=${tok}${bust}`
}

export function streamUrl(episodeId: string, quality = 'original'): string {
  const tok = encodeURIComponent(getToken())
  const q = quality && quality !== 'original' ? `&quality=${encodeURIComponent(quality)}` : ''
  return `/api/v1/episodes/${encodeURIComponent(episodeId)}/stream?token=${tok}${q}`
}

export function podcastCoverUrl(podcastId: string, size = 320, cacheBust?: string | number): string {
  const tok = encodeURIComponent(getToken())
  const bust = cacheBust ? `&cid=${encodeURIComponent(String(cacheBust))}` : ''
  return `/api/v1/podcasts/${encodeURIComponent(podcastId)}/cover?size=${size}&token=${tok}${bust}`
}

export function podcastEpisodeStreamUrl(episodeId: string, quality = 'original'): string {
  const tok = encodeURIComponent(getToken())
  const q = quality && quality !== 'original' ? `&quality=${encodeURIComponent(quality)}` : ''
  return `/api/v1/podcast-episodes/${encodeURIComponent(episodeId)}/stream?token=${tok}${q}`
}

export function podcastExportOpmlUrl(): string {
  const tok = encodeURIComponent(getToken())
  return `/api/v1/podcasts/export-opml?token=${tok}`
}
