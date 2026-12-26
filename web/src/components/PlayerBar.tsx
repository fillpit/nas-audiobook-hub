import { useEffect, useId, useRef, useState } from 'react'
import {
  Airplay,
  BookOpenText,
  ListMusic,
  Loader2,
  Pause,
  Play,
  RotateCcw,
  RotateCw,
  SkipBack,
  SkipForward,
  Trash2,
  X,
} from 'lucide-react'
import { useShallow } from 'zustand/react/shallow'
import { formatDuration } from '../api/client'
import { derivePlayerBarView, PLAYBACK_SPEEDS, playbackEngine, type PlaybackSpeed } from '../playback'
import { usePlayerStore } from '../stores/usePlayerStore'
import { BookCover } from './BookCover'
import { PodcastCover } from './PodcastCover'

const SPEEDS: PlaybackSpeed[] = PLAYBACK_SPEEDS

interface PlayerBarProps {
  onOpenBook: (bookId: string) => void
  onOpenPodcast: (podcastId: string) => void
  onOpenPodcastEpisode: (episodeId: string) => void
}

export function PlayerBar({ onOpenBook, onOpenPodcast, onOpenPodcastEpisode }: PlayerBarProps) {
  const {
    book,
    episodes,
    currentEpisode,
    podcast,
    podcastEpisodes,
    podcastQueueLoading,
    currentPodcastEpisode,
    playing,
    currentTime,
    duration,
    speed,
    buffering,
    airplayAvailable,
    airplayActive,
    showAirPlayPicker,
  } = usePlayerStore(
    useShallow((s) => ({
      book: s.book,
      episodes: s.episodes,
      currentEpisode: s.currentEpisode,
      podcast: s.podcast,
      podcastEpisodes: s.podcastEpisodes,
      podcastQueueLoading: s.podcastQueueLoading,
      currentPodcastEpisode: s.currentPodcastEpisode,
      playing: s.playing,
      currentTime: s.currentTime,
      duration: s.duration,
      speed: s.speed,
      buffering: s.buffering,
      airplayAvailable: s.airplayAvailable,
      airplayActive: s.airplayActive,
      showAirPlayPicker: s.showAirPlayPicker,
    })),
  )
  void duration
  const {
    togglePlay,
    seekTo,
    skipBy,
    setSpeed,
    nextEpisode,
    prevEpisode,
    playBookEpisode,
    playFromPodcastQueue,
    removeFromPodcastQueue,
    clearPodcastQueue,
  } = playbackEngine

  const queuePopoverId = useId()
  const popoverRef = useRef<HTMLDivElement | null>(null)
  const activeItemRef = useRef<HTMLDivElement | null>(null)
  const [queueOpen, setQueueOpen] = useState(false)

  const supportsNativePopover =
    typeof HTMLElement !== 'undefined' && Object.hasOwn(HTMLElement.prototype, 'popover')

  useEffect(() => {
    if (!queueOpen) return
    const timer = requestAnimationFrame(() => {
      activeItemRef.current?.scrollIntoView({ behavior: 'auto', block: 'nearest' })
    })
    return () => cancelAnimationFrame(timer)
  }, [queueOpen])

  const closeQueuePopover = () => {
    if (supportsNativePopover) {
      popoverRef.current?.hidePopover?.()
    } else {
      setQueueOpen(false)
    }
  }

  const snapshot = playbackEngine.getSnapshot()
  const isUpNextQueue = snapshot.active?.kind === 'podcast' && snapshot.active.queueSource.kind === 'up-next'
  const view = derivePlayerBarView(snapshot)
  if (!view) return null
  const { isPodcast, totalCount, currentIdx, hasPrev, hasNext, maxDur, epTitle, pubDateLabel, queueLabel } = view
  if (isPodcast ? !podcast || !currentPodcastEpisode : !book || !currentEpisode) return null

  return (
    <footer className="border-t border-sh-border bg-sh-sidebar px-4 py-2.5 shrink-0">
      <div className="mx-auto max-w-7xl flex flex-col gap-2 md:flex-row md:items-center md:justify-between">
        {/* Left: Cover & Title */}
        <button
          type="button"
          onClick={() => {
            if (isPodcast && podcast) {
              onOpenPodcast(podcast.id)
            } else if (book) {
              onOpenBook(book.id)
            }
          }}
          className="flex items-center gap-3 min-w-0 text-left group cursor-pointer md:w-72"
        >
          {isPodcast && podcast ? (
            <PodcastCover
              podcastId={podcast.id}
              title={podcast.title}
              coverArtId={podcast.coverArtId}
              size={128}
              className="w-11 h-11 rounded-lg shrink-0 border border-sh-border object-cover"
            />
          ) : (
            <BookCover
              bookId={book!.id}
              title={book!.title}
              coverArtId={book!.coverArtId}
              size={128}
              className="w-11 h-11 rounded-lg shrink-0 border border-sh-border"
            />
          )}
          <div className="min-w-0">
            <div className="text-sm font-medium text-sh-heading truncate group-hover:text-sh-accent-text transition">
              {epTitle}
            </div>
            <div className="flex items-center gap-1.5 text-xs text-sh-secondary truncate">
              {isPodcast && podcast ? (
                <>
                  <span className="truncate">{podcast.title}</span>
                  {pubDateLabel && <span className="shrink-0">· {pubDateLabel}</span>}
                  <span
                    className={`shrink-0 rounded px-1 py-0.5 text-[10px] ${
                      currentPodcastEpisode?.downloadStatus === 'downloaded'
                        ? 'bg-sh-success-soft text-sh-success-text'
                        : 'bg-sh-info-soft text-sh-info-text'
                    }`}
                  >
                    {currentPodcastEpisode?.downloadStatus === 'downloaded' ? 'NAS已归档' : '在线流'}
                  </span>
                </>
              ) : (
                <span>
                  {book!.title} · 第 {currentEpisode!.indexNum}/{book!.episodeCount} 集
                </span>
              )}
            </div>
          </div>
        </button>

        {/* Center: Transport & Seek */}
        <div className="flex-1 max-w-2xl flex flex-col gap-1.5">
          <div className="flex items-center justify-center gap-3">
            <button
              type="button"
              disabled={!hasPrev}
              onClick={() => void prevEpisode()}
              title="上一集"
              className="p-1.5 text-sh-secondary hover:text-sh-heading transition cursor-pointer disabled:opacity-35 disabled:cursor-default disabled:hover:text-sh-secondary"
            >
              <SkipBack className="w-4 h-4" />
            </button>
            <button
              type="button"
              onClick={() => skipBy(-15)}
              title="快退 15 秒"
              className="flex items-center gap-0.5 px-2 py-1 rounded-lg text-xs text-sh-fg hover:bg-sh-tint-hover hover:text-sh-heading transition cursor-pointer"
            >
              <RotateCcw className="w-3.5 h-3.5" />
              <span>15</span>
            </button>

            <button
              type="button"
              onClick={togglePlay}
              className="flex h-9 w-9 items-center justify-center rounded-full bg-sh-accent hover:bg-sh-accent-hover text-sh-on-accent transition shadow-lg cursor-pointer"
            >
              {buffering ? (
                <Loader2 className="w-4 h-4 animate-spin" />
              ) : playing ? (
                <Pause className="w-4 h-4 fill-current" />
              ) : (
                <Play className="w-4 h-4 fill-current ml-0.5" />
              )}
            </button>

            <button
              type="button"
              onClick={() => skipBy(30)}
              title="快进 30 秒"
              className="flex items-center gap-0.5 px-2 py-1 rounded-lg text-xs text-sh-fg hover:bg-sh-tint-hover hover:text-sh-heading transition cursor-pointer"
            >
              <span>30</span>
              <RotateCw className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              disabled={!hasNext}
              onClick={() => void nextEpisode()}
              title="下一集"
              className="p-1.5 text-sh-secondary hover:text-sh-heading transition cursor-pointer disabled:opacity-35 disabled:cursor-default disabled:hover:text-sh-secondary"
            >
              <SkipForward className="w-4 h-4" />
            </button>
          </div>

          <div className="flex items-center gap-2.5 text-[11px] tabular-nums text-sh-secondary">
            <span className="w-12 text-right">{formatDuration(currentTime)}</span>
            <input
              type="range"
              min={0}
              max={maxDur}
              step={1}
              value={Math.min(currentTime, maxDur)}
              onChange={(e) => seekTo(Number(e.target.value))}
              className="sh-range flex-1"
            />
            <span className="w-12">{formatDuration(maxDur)}</span>
          </div>
        </div>

        {/* Right: AI Workspace shortcut, Queue trigger & Speed selector */}
        <div className="flex items-center justify-end gap-2 md:w-auto md:min-w-64 shrink-0">
          {isPodcast && currentPodcastEpisode && (
            <button
              type="button"
              onClick={() => onOpenPodcastEpisode(currentPodcastEpisode.id)}
              title="打开 AI 逐字稿与章节摘要"
              className="flex cursor-pointer items-center gap-1 rounded-lg border border-sh-accent-border bg-sh-accent-soft px-2 py-1 text-[11px] font-medium text-sh-accent-text hover:bg-sh-accent-soft"
            >
              <BookOpenText className="h-3.5 w-3.5" />
              <span>逐字稿/摘要</span>
            </button>
          )}

          {airplayAvailable && (
            <button
              type="button"
              onClick={() => {
                closeQueuePopover()
                showAirPlayPicker()
              }}
              title={airplayActive ? '已通过隔空播放投射（点击切换设备）' : '隔空播放（AirPlay）'}
              aria-label={airplayActive ? '已通过隔空播放投射，点击切换设备' : '隔空播放'}
              aria-pressed={airplayActive}
              className={`flex cursor-pointer items-center gap-1 rounded-lg border px-2 py-1 text-[11px] font-medium transition ${
                airplayActive
                  ? 'border-sh-accent-border bg-sh-accent-soft text-sh-accent-text'
                  : 'border-sh-border bg-sh-tint text-sh-fg hover:bg-sh-tint-hover hover:text-sh-heading'
              }`}
            >
              <Airplay className="h-3.5 w-3.5" />
              <span className="hidden xl:inline">{airplayActive ? '已投射' : '隔空播放'}</span>
            </button>
          )}

          <button
            type="button"
            popoverTarget={supportsNativePopover ? queuePopoverId : undefined}
            onClick={() => {
              if (!supportsNativePopover) {
                setQueueOpen((v) => !v)
              }
            }}
            aria-expanded={queueOpen}
            aria-controls={queuePopoverId}
            title="播放列表"
            className={`sh-queue-trigger flex cursor-pointer items-center gap-1 rounded-lg border px-2 py-1 text-[11px] font-medium transition ${
              queueOpen
                ? 'border-sh-accent-border bg-sh-accent-soft text-sh-accent-text'
                : 'border-sh-border bg-sh-tint text-sh-fg hover:bg-sh-tint-hover hover:text-sh-heading'
            }`}
          >
            <ListMusic className="h-3.5 w-3.5" />
            <span className="tabular-nums">
              {totalCount > 1 && currentIdx >= 0 ? `${currentIdx + 1}/${totalCount}` : totalCount}
            </span>
          </button>

          <select
            value={speed}
            onChange={(e) => setSpeed(Number(e.target.value) as PlaybackSpeed)}
            aria-label="播放倍速"
            className="rounded-lg border border-sh-border bg-sh-tint px-2.5 py-1 text-xs font-medium text-sh-accent-text focus:border-sh-accent cursor-pointer"
          >
            {SPEEDS.map((sp) => (
              <option key={sp} value={sp} className="bg-sh-elevated text-sh-fg">
                {sp}x 倍速
              </option>
            ))}
          </select>
        </div>
      </div>

      {/* Playlist Queue Popover */}
      <div
        id={queuePopoverId}
        ref={popoverRef}
        popover={supportsNativePopover ? 'auto' : undefined}
        onToggle={(e) => {
          const nextState = (e.nativeEvent as ToggleEvent).newState
          setQueueOpen(nextState === 'open')
        }}
        className={`sh-queue-popover ${!supportsNativePopover && !queueOpen ? 'hidden' : ''}`}
      >
        <div className="flex max-h-[min(65vh,520px)] w-[min(24rem,calc(100vw-2rem))] flex-col overflow-hidden rounded-2xl border border-sh-border bg-sh-elevated shadow-2xl backdrop-blur-xl">
          <div className="flex items-center justify-between gap-2 border-b border-sh-border px-4 py-3">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2">
                <span className="text-xs font-semibold text-sh-heading">播放列表</span>
                <span className="rounded bg-sh-tint px-1.5 py-0.5 text-[10px] tabular-nums text-sh-fg">
                  {currentIdx >= 0 ? `${currentIdx + 1}/${totalCount}` : `${totalCount} 集`}
                </span>
                {isPodcast && podcastQueueLoading && (
                  <span className="inline-flex items-center gap-1 text-[10px] text-sh-accent-text">
                    <Loader2 className="h-3 w-3 animate-spin" />
                    <span>加载中...</span>
                  </span>
                )}
              </div>
              <div className="mt-0.5 truncate text-[11px] text-sh-secondary">{queueLabel}</div>
            </div>

            <div className="flex shrink-0 items-center gap-1">
              {isPodcast && totalCount > 0 && (
                <button
                  type="button"
                  onClick={() => {
                    closeQueuePopover()
                    void clearPodcastQueue()
                  }}
                  title={isUpNextQueue ? '清空待播队列' : '清空播放列表'}
                  className="flex cursor-pointer items-center gap-1 rounded-lg px-2 py-1 text-[11px] text-sh-secondary transition hover:bg-sh-tint-hover hover:text-sh-danger-text"
                >
                  <Trash2 className="h-3 w-3" />
                  <span>清空</span>
                </button>
              )}
              <button
                type="button"
                onClick={closeQueuePopover}
                aria-label="关闭播放列表"
                className="cursor-pointer rounded-lg p-1 text-sh-secondary transition hover:bg-sh-tint-hover hover:text-sh-heading"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
          </div>

          <div className="sh-scroll flex-1 divide-y divide-sh-border-subtle overflow-y-auto p-1.5">
            {isPodcast ? (
              podcastEpisodes.length === 0 ? (
                <div className="py-10 text-center text-xs text-sh-tertiary">播放列表为空</div>
              ) : (
                podcastEpisodes.map((ep) => {
                  const isActive = ep.id === currentPodcastEpisode?.id
                  const pct = ep.progress ? Math.round((ep.progress.progressRatio || 0) * 100) : 0
                  const isFin = ep.progress?.isFinished ?? false
                  return (
                    <div
                      key={ep.id}
                      ref={isActive ? activeItemRef : undefined}
                      className={`group flex items-center gap-2.5 rounded-xl px-2.5 py-2 transition ${
                        isActive ? 'bg-sh-accent-soft' : 'hover:bg-sh-tint'
                      }`}
                    >
                      <button
                        type="button"
                        onClick={() => void playFromPodcastQueue(ep.id)}
                        className="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5 text-left"
                      >
                        <PodcastCover
                          podcastId={ep.podcastId}
                          title={ep.podcastTitle || ep.title}
                          coverArtId={ep.podcastCoverArtId}
                          size={96}
                          className="h-9 w-9 shrink-0 rounded-lg border border-sh-border object-cover"
                        />
                        <div className="min-w-0 flex-1">
                          <div
                            className={`truncate text-xs font-medium ${
                              isActive ? 'text-sh-accent-text' : 'text-sh-fg'
                            }`}
                          >
                            {ep.title}
                          </div>
                          <div className="mt-0.5 flex items-center gap-1.5 text-[10px] text-sh-secondary">
                            <span className="truncate">{ep.podcastTitle || '播客节目'}</span>
                            {ep.duration > 0 && <span className="shrink-0">· {formatDuration(ep.duration)}</span>}
                            {isFin ? (
                              <span className="shrink-0 text-sh-success-text">· 已听完</span>
                            ) : (
                              pct > 0 && <span className="shrink-0 text-sh-accent-text">· {pct}%</span>
                            )}
                          </div>
                        </div>
                      </button>

                      <div className="flex shrink-0 items-center gap-1">
                        {isActive && (
                          <span className="flex h-6 w-6 items-center justify-center text-sh-accent">
                            {playing ? (
                              <Pause className="h-3.5 w-3.5 fill-current" />
                            ) : (
                              <Play className="h-3.5 w-3.5 fill-current" />
                            )}
                          </span>
                        )}
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation()
                            void removeFromPodcastQueue(ep.id)
                          }}
                          title="从队列移除"
                          aria-label={`从队列移除 ${ep.title}`}
                          className="cursor-pointer rounded-md p-1 text-sh-tertiary transition hover:bg-sh-tint-hover hover:text-sh-danger-text"
                        >
                          <X className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>
                  )
                })
              )
            ) : episodes.length === 0 ? (
              <div className="py-10 text-center text-xs text-sh-tertiary">暂无章节</div>
            ) : (
              episodes.map((ep) => {
                const isActive = ep.id === currentEpisode?.id
                return (
                  <div
                    key={ep.id}
                    ref={isActive ? activeItemRef : undefined}
                    className={`rounded-xl transition ${isActive ? 'bg-sh-accent-soft' : 'hover:bg-sh-tint'}`}
                  >
                    <button
                      type="button"
                      onClick={() => {
                        if (isActive) {
                          void togglePlay()
                        } else if (book) {
                          void playBookEpisode(book, ep, undefined, episodes)
                        }
                      }}
                      className="flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left"
                    >
                      <div className="min-w-0 flex-1">
                        <div
                          className={`truncate text-xs font-medium ${
                            isActive ? 'text-sh-accent-text' : 'text-sh-fg'
                          }`}
                        >
                          {ep.indexNum}. {ep.title}
                        </div>
                      </div>
                      <div className="flex shrink-0 items-center gap-2 text-[10px] text-sh-secondary tabular-nums">
                        {ep.duration > 0 && <span>{formatDuration(ep.duration)}</span>}
                        {isActive && (
                          <span className="text-sh-accent">
                            {playing ? (
                              <Pause className="h-3.5 w-3.5 fill-current" />
                            ) : (
                              <Play className="h-3.5 w-3.5 fill-current" />
                            )}
                          </span>
                        )}
                      </div>
                    </button>
                  </div>
                )
              })
            )}
          </div>
        </div>
      </div>
    </footer>
  )
}
