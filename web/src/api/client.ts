import { adminApi } from './admin'
import { aiApi } from './ai'
import { authApi } from './auth'
import { booksApi } from './books'
import { podcastsApi } from './podcasts'
import { searchApi } from './search'

export * from './types'
export { getToken, getWebDeviceId, setToken } from './http'
export {
  coverUrl,
  podcastCoverUrl,
  podcastEpisodeStreamUrl,
  podcastExportOpmlUrl,
  progressEventsUrl,
  streamUrl,
} from './urls'
export {
  formatBookListenBadge,
  formatBytes,
  formatDuration,
  formatTotalHours,
} from '../utils/format'

export const api = {
  ...authApi,
  ...booksApi,
  ...podcastsApi,
  ...searchApi,
  ...aiApi,
  ...adminApi,
}
