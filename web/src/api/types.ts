export interface UserPolicy {
  allowAudiobooks: boolean
  allowPodcasts: boolean
  allowManagePodcast: boolean
  allowAI: boolean
  hideFromLogin: boolean
}

export interface PublicUser {
  id: string
  username: string
  displayName: string
  isAdmin: boolean
}

export interface User {
  id: string
  username: string
  displayName?: string
  isAdmin: boolean
  isDisabled?: boolean
  policy?: UserPolicy
  lastLoginAt?: number
  lastActiveAt?: number
  createdAt: number
  updatedAt?: number
}

export interface CreateUserPayload {
  username: string
  displayName?: string
  password: string
  isAdmin: boolean
  isDisabled?: boolean
  policy?: UserPolicy
}

export interface UpdateUserPayload {
  displayName?: string
  isAdmin?: boolean
  isDisabled?: boolean
  policy?: UserPolicy
}

export interface PlaybackProgress {
  username: string
  bookId: string
  currentEpisodeId: string
  currentEpisodeIndex?: number
  episodePositionSec: number
  totalPositionSec: number
  progressRatio: number
  playbackSpeed: number
  isFinished: boolean
  finishCount?: number
  lastPlayedAt: number
  updatedAt: number
  updatedAtMs?: number
  deviceId?: string
}

export interface ProgressSyncResponse<T> {
  progress: T
  applied?: boolean
  stale?: boolean
}

export interface Book {
  id: string
  title: string
  subtitle: string
  author: string
  narrator: string
  series: string
  seriesSeq: string
  year: number
  genre: string
  description: string
  language: string
  relDir: string
  originalRelDir: string
  episodeCount: number
  totalDuration: number
  totalSize: number
  coverArtId: string
  scrapeStatus: string
  scrapeSource: string
  scrapeConfidence: number
  skipIntroSec: number
  skipOutroSec: number
  status: string
  trashedAt: number
  createdAt: number
  updatedAt: number
  progress?: PlaybackProgress
}

export interface Episode {
  id: string
  bookId: string
  indexNum: number
  title: string
  fileName: string
  relPath: string
  duration: number
  startOffset: number
  bitRate: number
  sampleRate: number
  channels: number
  size: number
  suffix: string
  contentType: string
}

export interface Bookmark {
  id: string
  username: string
  bookId: string
  episodeId: string
  positionSec: number
  totalPositionSec: number
  title: string
  createdAt: number
}

export interface FacetItem {
  name: string
  bookCount: number
  episodeCount: number
  coverBookId: string
}

export interface LibraryStats {
  bookCount: number
  episodeCount: number
  totalDuration: number
  totalSize: number
  matchedCount: number
  unmatchedCount: number
  trashedCount: number
  inProgressCount: number
}

export interface DownloadBookPreview {
  srcDir: string
  dirName: string
  displayName: string
  downloadRoot: string
  episodeCount: number
  totalSize: number
  guessTitle: string
  guessAuthor: string
  guessNarrator: string
  settling: boolean
}

export interface DownloadReviewItem {
  srcDir: string
  dirName: string
  displayName: string
  downloadRoot: string
  episodeCount: number
  totalSize: number
  guessTitle: string
  guessAuthor: string
  guessNarrator: string
  status: 'pending' | 'ignored' | string
  reason: string
  isSingleFile: boolean
  settling: boolean
  updatedAt: number
}

export interface DownloadProcessProgress {
  running: boolean
  phase: 'idle' | 'scanning' | 'processing' | 'finalizing'
  trigger: 'auto' | 'manual' | ''
  total: number
  processed: number
  matched: number
  unmatched: number
  paused: number
  failed: number
  skipped: number
  currentBook: string
  currentPath: string
  startedAt: number
  finishedAt: number
  updatedAt: number
  lastError?: string
}

export interface DownloadPreviewResult {
  items: DownloadBookPreview[]
  reviewItems: DownloadReviewItem[]
  ignoredItems: DownloadReviewItem[]
  skippedProcessedCount: number
  transferMode: 'move' | 'copy'
  dirSettleSec: number
  pauseUnmatchedScrape: boolean
  progress: DownloadProcessProgress
}

export interface ScrapeLog {
  id: number
  dirName: string
  status: string
  source: string
  confidence: number
  title: string
  author: string
  narrator: string
  episodeCount: number
  srcPath: string
  dstPath: string
  message: string
  createdAt: number
}

export interface BookCandidate {
  source: string
  sourceId: string
  title: string
  subtitle: string
  author: string
  narrator: string
  series: string
  year: number
  genre: string
  description: string
  coverUrl: string
  confidence: number
}

export interface ScraperSourceInfo {
  id: string
  name: string
  description: string
  category: string
}

const SCRAPER_SOURCE_LABELS: Record<string, string> = {
  ximalaya: '喜马拉雅',
  dedao: '得到',
  qingting: '蜻蜓 FM',
  fandeng: '樊登读书',
  maoer: '猫耳 FM',
  lanren: '懒人听书',
  douban: '豆瓣读书',
  applebooks: 'Apple Books',
}

export function scraperSourceLabel(source: string): string {
  return SCRAPER_SOURCE_LABELS[source] || source
}

export interface RuntimeSettings {
  autoScrapeEnabled: boolean
  autoScrapeIntervalSec: number
  dirSettleSec: number
  trashRetentionDays: number
  downloadDirs: string[]
  transferMode: 'move' | 'copy'
  absCompatEnabled: boolean
  publicLoginUsersEnabled?: boolean
  pauseUnmatchedScrape: boolean
  scraperSources: string[]
  podcastAutoRefreshEnabled: boolean
  podcastRefreshIntervalMin: number
  podcastAutoDownload: boolean
  podcastMaxConcurrentDownloads: number
  podcastProxyUrl: string
}

export interface PodcastProgress {
  username: string
  podcastId: string
  episodeId: string
  positionSec: number
  durationSec: number
  progressRatio: number
  playbackSpeed: number
  isFinished: boolean
  finishCount?: number
  lastPlayedAt: number
  updatedAt: number
  updatedAtMs?: number
  deviceId?: string
}

export interface Podcast {
  id: string
  feedUrl: string
  title: string
  author: string
  description: string
  link: string
  language: string
  category: string
  explicit: boolean
  imageUrl: string
  coverArtId: string
  relDir: string
  autoDownload: boolean
  autoDownloadLimit: number
  retentionCount: number
  skipIntroSec: number
  skipOutroSec: number
  lastFetchedAt: number
  lastEpisodeAt: number
  lastError: string
  episodeCount: number
  downloadedCount: number
  downloadingCount?: number
  queuedCount?: number
  failedCount?: number
  totalSize: number
  createdAt: number
  updatedAt: number
}

export interface PodcastEpisode {
  id: string
  podcastId: string
  guid: string
  title: string
  subtitle: string
  summary: string
  descriptionHtml: string
  link: string
  audioUrl: string
  imageUrl: string
  publishedAt: number
  duration: number
  season: number
  episodeNum: number
  episodeType: string
  explicit: boolean
  enclosureType: string
  enclosureLength: number
  downloadStatus: 'none' | 'queued' | 'downloading' | 'downloaded' | 'failed' | string
  downloadError: string
  downloadedAt: number
  fileName: string
  relPath: string
  size: number
  bitRate: number
  sampleRate: number
  channels: number
  suffix: string
  contentType: string
  createdAt: number
  updatedAt: number
  progress?: PodcastProgress
  podcastTitle?: string
  podcastAuthor?: string
  podcastCoverArtId?: string
  aiTranscriptStatus?: string
  aiSummaryStatus?: string
  aiTranslationStatus?: string
}

export interface AISettingsView {
  enabled: boolean
  useProxy: boolean
  podcastProxyUrl: string
  asrProvider: 'deepgram' | 'openai' | string
  asrBaseUrl: string
  hasAsrApiKey: boolean
  asrApiKeyMask: string
  asrModel: string
  asrLanguage: string
  asrDiarize: boolean
  llmBaseUrl: string
  hasLlmApiKey: boolean
  llmApiKeyMask: string
  llmModel: string
  summaryLanguage: string
}

export interface AISettingsUpdate {
  enabled?: boolean
  useProxy?: boolean
  asrProvider?: string
  asrBaseUrl?: string
  asrApiKey?: string
  clearAsrApiKey?: boolean
  asrModel?: string
  asrLanguage?: string
  asrDiarize?: boolean
  llmBaseUrl?: string
  llmApiKey?: string
  clearLlmApiKey?: boolean
  llmModel?: string
  summaryLanguage?: string
}

export interface AICapabilities {
  enabled: boolean
  asrConfigured: boolean
  llmConfigured: boolean
  asrProvider: string
  asrModel: string
  llmModel: string
}

export interface TranscriptSegment {
  id: number
  startSec: number
  endSec: number
  speaker?: string
  text: string
  translatedText?: string
}

export interface AIChapter {
  title: string
  startSec: number
  endSec: number
  summary: string
}

export interface PodcastEpisodeAI {
  episodeId: string
  podcastId: string
  transcriptStatus: 'none' | 'queued' | 'processing' | 'completed' | 'failed' | string
  transcriptStage: string
  transcriptError: string
  transcriptProvider: string
  transcriptModel: string
  transcriptLanguage: string
  transcriptDurationSec: number
  hasDiarization: boolean
  speakerCount: number
  speakerNames: Record<string, string>
  segments: TranscriptSegment[]
  transcriptText: string
  transcribedAt: number
  summaryStatus: 'none' | 'queued' | 'processing' | 'completed' | 'failed' | string
  summaryError: string
  summaryModel: string
  overview: string
  keyPoints: string[]
  chapters: AIChapter[]
  summarizedAt: number
  translationStatus: 'none' | 'queued' | 'processing' | 'completed' | 'failed' | string
  translationError: string
  translationModel: string
  translationTargetLang: string
  translatedAt: number
  createdAt: number
  updatedAt: number
}

export interface AITestResult {
  ok: boolean
  message: string
  latencyMs: number
}

export interface PodcastSearchResult {
  trackId: number
  title: string
  author: string
  feedUrl: string
  imageUrl: string
  genre: string
  episodeCount: number
  country: string
  collectionViewUrl: string
  source?: string
  sourceLabel?: string
  resolvedFrom?: string
  alreadyAdded?: boolean
  existingId?: string
}

export interface PodcastPlatformCapability {
  id: string
  name: string
  available: boolean
  hint?: string
  supportsUrl: boolean
}

export interface PodcastCapabilities {
  searchProviders: string[]
  platforms: PodcastPlatformCapability[]
  youtubeEnabled: boolean
}

export interface PodcastFeedPreview {
  feedUrl: string
  title: string
  author: string
  description: string
  link?: string
  language: string
  category: string
  imageUrl: string
  episodeCount: number
  alreadyAdded: boolean
  existingId?: string
  source?: string
  sourceLabel?: string
  episodes: {
    guid: string
    title: string
    summary: string
    publishedAt: number
    duration: number
    audioUrl: string
  }[]
}

export interface PodcastDownloadStatus {
  refreshing: boolean
  lastRefreshAt: number
  queuedCount: number
  queuedByPodcast?: Record<string, number>
  activeDownloads: {
    episodeId: string
    podcastId: string
    podcastTitle: string
    episodeTitle: string
    bytesDownloaded: number
    bytesTotal: number
    startedAt: number
  }[]
}

export interface TranscodeCacheStats {
  fileCount: number
  totalBytes: number
  maxBytes: number
  cacheDir: string
}

export interface GlobalSearchResult {
  query: string
  books: Book[]
  booksTotal: number
  podcasts: Podcast[]
  podcastsTotal: number
  podcastEpisodes: PodcastEpisode[]
  podcastEpisodesTotal: number
  authors: FacetItem[]
  narrators: FacetItem[]
}

export type ListeningRangeKey = '7d' | '30d' | '90d' | 'year' | 'all'

export interface ListeningSummary {
  totalSec: number
  bookSec: number
  podcastSec: number
  sessionCount: number
  activeDays: number
  avgDailySec: number
  currentStreakDays: number
  longestStreakDays: number
  booksFinishedTotal: number
  podcastEpisodesFinishedTotal: number
}

export interface DailyListeningPoint {
  date: string
  bookSec: number
  podcastSec: number
  totalSec: number
  sessions: number
}

export interface HourlyListeningBucket {
  hour: number
  totalSec: number
  sessions: number
}

export interface TopBookStat {
  bookId: string
  title: string
  author: string
  narrator: string
  coverArtId: string
  listenedSec: number
  sessions: number
  progressRatio: number
  isFinished: boolean
}

export interface TopFacetStat {
  name: string
  listenedSec: number
  sessions: number
  itemCount: number
}

export interface TopPodcastStat {
  podcastId: string
  title: string
  author: string
  coverArtId: string
  listenedSec: number
  sessions: number
}

export interface ListeningStatsOverview {
  range: ListeningRangeKey
  rangeStart: number
  rangeEnd: number
  summary: ListeningSummary
  dailyTrend: DailyListeningPoint[]
  hourlyDistribution: HourlyListeningBucket[]
  topBooks: TopBookStat[]
  topAuthors: TopFacetStat[]
  topNarrators: TopFacetStat[]
  topPodcasts: TopPodcastStat[]
}

export interface ListeningHistoryItem {
  id: number
  mediaType: 'book' | 'podcast'
  bookId: string
  podcastId: string
  episodeId: string
  title: string
  subtitle: string
  coverId: string
  coverArtId: string
  listenedSec: number
  completed: boolean
  source: string
  startedAt: number
  endedAt: number
}

export interface PodcastQueueResponse {
  username: string
  items: PodcastEpisode[]
  updatedAt: number
}

export interface OPMLImportResult {
  total: number
  added: number
  skipped: number
  failed: number
  items: {
    title: string
    feedUrl: string
    status: string
    error?: string
  }[]
}

export interface DownloadDirStatus {
  path: string
  exists: boolean
  readable: boolean
  writable: boolean
  error: string
}

export interface BrowseDirsResult {
  current: {
    path: string
    parent: string
    canSelect: boolean
    selectBlockedReason: string
    readable: boolean
    writable: boolean
  }
  quickPaths: { label: string; path: string }[]
  entries: {
    name: string
    path: string
    canSelect: boolean
    selectBlockedReason: string
  }[]
}
