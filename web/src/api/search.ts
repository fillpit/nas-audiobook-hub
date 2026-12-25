import { buildQuery, request } from './http'
import type { GlobalSearchResult } from './types'

export const searchApi = {
  globalSearch: (
    q: string,
    opts?: { booksLimit?: number; podcastsLimit?: number; episodesLimit?: number },
  ) =>
    request<GlobalSearchResult>(
      `/search?${buildQuery({
        q: q.trim(),
        booksLimit: opts?.booksLimit,
        podcastsLimit: opts?.podcastsLimit,
        episodesLimit: opts?.episodesLimit,
      })}`,
    ),
}
