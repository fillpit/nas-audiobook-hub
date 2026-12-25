import { useCallback, useEffect, useRef } from 'react'
import { podcastEpisodeStreamUrl, streamUrl } from '../api/client'
import { playbackEngine } from '../playback'
import { registerAirPlayPicker, usePlayerStore } from '../stores/usePlayerStore'
import {
  buildBookMediaMetadata,
  buildPodcastMediaMetadata,
  computeMediaPositionState,
} from '../utils/mediaSession'

const MEDIA_SESSION_POSITION_THROTTLE_MS = 2000

interface WebKitAirPlayAudioElement extends HTMLAudioElement {
  webkitShowPlaybackTargetPicker?: () => void
  webkitCurrentPlaybackTargetIsWireless?: boolean
}

interface WebKitPlaybackTargetAvailabilityEvent extends Event {
  availability?: 'available' | 'not-available'
}

/**
 * Thin <audio> DOM adapter connected to the headless playbackEngine.
 * All completion thresholds, skip-outro rules, and sync timers live in playbackEngine.
 */
export function AudioController() {
  const audioRef = useRef<HTMLAudioElement | null>(null)
  const lastMediaSessionPosSyncRef = useRef<number>(0)

  const mode = usePlayerStore((s) => s.mode)
  const book = usePlayerStore((s) => s.book)
  const currentEpisode = usePlayerStore((s) => s.currentEpisode)
  const podcast = usePlayerStore((s) => s.podcast)
  const currentPodcastEpisode = usePlayerStore((s) => s.currentPodcastEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const speed = usePlayerStore((s) => s.speed)
  const pendingSeekSec = usePlayerStore((s) => s.pendingSeekSec)

  const activeId = mode === 'podcast' ? currentPodcastEpisode?.id || '' : currentEpisode?.id || ''
  const activeKey = activeId ? `${mode}:${activeId}` : ''

  const syncMediaSessionPosition = useCallback((fallbackDuration?: number) => {
    if (
      typeof navigator === 'undefined' ||
      !('mediaSession' in navigator) ||
      typeof navigator.mediaSession.setPositionState !== 'function'
    ) {
      return
    }
    const snap = playbackEngine.getSnapshot()
    if (!snap.active) {
      try {
        navigator.mediaSession.setPositionState()
      } catch {
        // ignore unsupported clear call
      }
      return
    }
    const audio = audioRef.current
    const dur =
      audio && Number.isFinite(audio.duration) && audio.duration > 0
        ? audio.duration
        : fallbackDuration && Number.isFinite(fallbackDuration) && fallbackDuration > 0
          ? fallbackDuration
          : snap.duration
    const rawTime =
      snap.pendingSeekSec !== null
        ? snap.pendingSeekSec
        : audio && Number.isFinite(audio.currentTime)
          ? audio.currentTime
          : snap.currentTime
    const posState = computeMediaPositionState({
      duration: dur,
      currentTime: rawTime,
      playbackRate: audio?.playbackRate || snap.speed || 1,
    })
    if (!posState) return
    try {
      navigator.mediaSession.setPositionState(posState)
    } catch {
      // ignore invalid position state errors on browsers with strict constraints
    }
  }, [])

  // Enable Safari AirPlay and listen for playback target availability & wireless state
  useEffect(() => {
    const webkitAudio = audioRef.current as WebKitAirPlayAudioElement | null
    if (!webkitAudio) return

    webkitAudio.setAttribute('x-webkit-airplay', 'allow')
    if ('disableRemotePlayback' in webkitAudio) {
      webkitAudio.disableRemotePlayback = false
    }

    registerAirPlayPicker(() => {
      const el = audioRef.current as WebKitAirPlayAudioElement | null
      if (typeof el?.webkitShowPlaybackTargetPicker !== 'function') return
      try {
        el.webkitShowPlaybackTargetPicker()
      } catch {
        // ignore if browser rejects non-gesture or unavailable picker
      }
    })

    const supportsAirPlay =
      typeof window !== 'undefined' &&
      'WebKitPlaybackTargetAvailabilityEvent' in window &&
      typeof webkitAudio.webkitShowPlaybackTargetPicker === 'function'

    if (!supportsAirPlay) {
      return () => {
        registerAirPlayPicker(null)
        usePlayerStore.getState().setAirPlayState({ airplayAvailable: false, airplayActive: false })
      }
    }

    const onAvailabilityChanged = (event: Event) => {
      const ev = event as WebKitPlaybackTargetAvailabilityEvent
      usePlayerStore.getState().setAirPlayState({
        airplayAvailable: ev.availability === 'available',
      })
    }

    const syncWirelessState = () => {
      usePlayerStore.getState().setAirPlayState({
        airplayActive: Boolean(webkitAudio.webkitCurrentPlaybackTargetIsWireless),
      })
    }

    syncWirelessState()
    webkitAudio.addEventListener('webkitplaybacktargetavailabilitychanged', onAvailabilityChanged)
    webkitAudio.addEventListener('webkitcurrentplaybacktargetiswirelesschanged', syncWirelessState)

    return () => {
      webkitAudio.removeEventListener('webkitplaybacktargetavailabilitychanged', onAvailabilityChanged)
      webkitAudio.removeEventListener('webkitcurrentplaybacktargetiswirelesschanged', syncWirelessState)
      registerAirPlayPicker(null)
      usePlayerStore.getState().setAirPlayState({ airplayAvailable: false, airplayActive: false })
    }
  }, [])

  // Sync Media Session metadata
  useEffect(() => {
    if (
      typeof navigator === 'undefined' ||
      !('mediaSession' in navigator) ||
      typeof MediaMetadata === 'undefined'
    ) {
      return
    }
    const origin = typeof window !== 'undefined' ? window.location.origin : ''
    if (mode === 'podcast' && currentPodcastEpisode) {
      const meta = buildPodcastMediaMetadata(podcast, currentPodcastEpisode, origin)
      navigator.mediaSession.metadata = new MediaMetadata(meta)
      return
    }
    if (mode === 'book' && book) {
      const meta = buildBookMediaMetadata(book, currentEpisode, origin)
      navigator.mediaSession.metadata = new MediaMetadata(meta)
      return
    }
    navigator.mediaSession.metadata = null
    syncMediaSessionPosition()
  }, [
    mode,
    book?.id,
    book?.title,
    book?.author,
    book?.narrator,
    book?.coverArtId,
    book?.updatedAt,
    currentEpisode?.id,
    currentEpisode?.title,
    podcast?.id,
    podcast?.title,
    podcast?.author,
    podcast?.coverArtId,
    currentPodcastEpisode?.id,
    currentPodcastEpisode?.podcastId,
    currentPodcastEpisode?.title,
    currentPodcastEpisode?.podcastTitle,
    currentPodcastEpisode?.podcastCoverArtId,
    syncMediaSessionPosition,
  ])

  // Sync Media Session playbackState
  useEffect(() => {
    if (typeof navigator === 'undefined' || !('mediaSession' in navigator)) return
    navigator.mediaSession.playbackState = !activeId ? 'none' : playing ? 'playing' : 'paused'
  }, [activeId, playing])

  // Register Media Session action handlers
  useEffect(() => {
    if (
      typeof navigator === 'undefined' ||
      !('mediaSession' in navigator) ||
      typeof navigator.mediaSession.setActionHandler !== 'function'
    ) {
      return
    }

    const mediaSession = navigator.mediaSession
    const setHandler = (
      action: MediaSessionAction,
      handler: MediaSessionActionHandler | null,
    ) => {
      try {
        mediaSession.setActionHandler(action, handler)
      } catch {
        // ignore unsupported media session actions
      }
    }

    setHandler('play', () => {
      if (!playbackEngine.getSnapshot().playing) {
        void playbackEngine.togglePlay()
      }
    })
    setHandler('pause', () => {
      if (playbackEngine.getSnapshot().playing) {
        void playbackEngine.togglePlay()
      }
    })
    setHandler('previoustrack', () => {
      void playbackEngine.prevEpisode()
    })
    setHandler('nexttrack', () => {
      void playbackEngine.nextEpisode()
    })
    setHandler('seekto', (details) => {
      if (typeof details.seekTime === 'number' && Number.isFinite(details.seekTime)) {
        playbackEngine.seekTo(details.seekTime)
        syncMediaSessionPosition()
      }
    })
    setHandler('seekbackward', (details) => {
      const offset =
        typeof details.seekOffset === 'number' && details.seekOffset > 0
          ? details.seekOffset
          : 15
      playbackEngine.skipBy(-offset)
      syncMediaSessionPosition()
    })
    setHandler('seekforward', (details) => {
      const offset =
        typeof details.seekOffset === 'number' && details.seekOffset > 0
          ? details.seekOffset
          : 30
      playbackEngine.skipBy(offset)
      syncMediaSessionPosition()
    })

    return () => {
      setHandler('play', null)
      setHandler('pause', null)
      setHandler('previoustrack', null)
      setHandler('nexttrack', null)
      setHandler('seekto', null)
      setHandler('seekbackward', null)
      setHandler('seekforward', null)
    }
  }, [syncMediaSessionPosition])

  // Load new episode source
  useEffect(() => {
    const audio = audioRef.current
    if (!audio) return
    if (!activeId) {
      audio.pause()
      audio.removeAttribute('src')
      return
    }
    audio.src = mode === 'podcast' ? podcastEpisodeStreamUrl(activeId) : streamUrl(activeId)
    audio.playbackRate = speed
    if (playing) {
      void audio.play().catch(() => playbackEngine.setPlaying(false))
    }
  }, [activeKey])

  // Sync play/pause
  useEffect(() => {
    const audio = audioRef.current
    if (!audio || !activeId) return
    if (playing) {
      if (audio.paused) {
        void audio.play().catch(() => playbackEngine.setPlaying(false))
      }
    } else if (!audio.paused) {
      audio.pause()
    }
  }, [playing, activeKey])

  // Sync speed
  useEffect(() => {
    const audio = audioRef.current
    if (audio) {
      audio.playbackRate = speed
      syncMediaSessionPosition()
    }
  }, [speed, syncMediaSessionPosition])

  // Apply seek requests
  useEffect(() => {
    const audio = audioRef.current
    if (!audio || pendingSeekSec === null) return
    if (audio.readyState >= 1) {
      audio.currentTime = pendingSeekSec
      playbackEngine.clearPendingSeek()
      syncMediaSessionPosition()
    }
  }, [pendingSeekSec, syncMediaSessionPosition])

  return (
    <audio
      ref={audioRef}
      preload="metadata"
      {...({ 'x-webkit-airplay': 'allow' } as Record<string, string>)}
      onLoadedMetadata={() => {
        const audio = audioRef.current
        if (!audio) return
        if (Number.isFinite(audio.duration) && audio.duration > 0) {
          playbackEngine.setDuration(audio.duration)
        }
        const seek = playbackEngine.getSnapshot().pendingSeekSec
        if (seek !== null) {
          audio.currentTime = seek
          playbackEngine.clearPendingSeek()
        }
        audio.playbackRate = playbackEngine.getSnapshot().speed
        syncMediaSessionPosition(audio.duration)
      }}
      onDurationChange={() => {
        const audio = audioRef.current
        if (!audio) return
        if (Number.isFinite(audio.duration) && audio.duration > 0) {
          playbackEngine.setDuration(audio.duration)
        }
        syncMediaSessionPosition(audio.duration)
      }}
      onWaiting={() => playbackEngine.setBuffering(true)}
      onCanPlay={() => playbackEngine.setBuffering(false)}
      onPlaying={() => {
        playbackEngine.setBuffering(false)
        playbackEngine.setPlaying(true)
        syncMediaSessionPosition()
      }}
      onPause={() => {
        if (playbackEngine.getSnapshot().playing && !audioRef.current?.ended) {
          playbackEngine.setPlaying(false)
        }
        syncMediaSessionPosition()
      }}
      onTimeUpdate={() => {
        const audio = audioRef.current
        if (!audio || !activeId) return
        playbackEngine.handleAudioTimeUpdate(audio.currentTime || 0, audio.duration)
        const now = Date.now()
        if (now - lastMediaSessionPosSyncRef.current >= MEDIA_SESSION_POSITION_THROTTLE_MS) {
          lastMediaSessionPosSyncRef.current = now
          syncMediaSessionPosition(audio.duration)
        }
      }}
      onEnded={() => {
        void playbackEngine.onAudioEnded()
      }}
    />
  )
}
