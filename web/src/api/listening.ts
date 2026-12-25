import { buildQuery, request } from './http'
import type { ListeningHistoryItem, ListeningRangeKey, ListeningStatsOverview } from './types'

export const listeningApi = {
  getListeningStats: (range: ListeningRangeKey = '30d', tzOffsetMin = -new Date().getTimezoneOffset()) =>
    request<ListeningStatsOverview>(
      `/listening/stats?${buildQuery({ range, tzOffsetMin })}`,
    ),

  listListeningHistory: (params: {
    mediaType?: 'all' | 'book' | 'podcast'
    offset?: number
    limit?: number
  } = {}) =>
    request<{ items: ListeningHistoryItem[]; total: number; offset: number; limit: number }>(
      `/listening/history?${buildQuery({
        mediaType: params.mediaType || 'all',
        offset: params.offset ?? 0,
        limit: params.limit ?? 20,
      })}`,
    ),
}
