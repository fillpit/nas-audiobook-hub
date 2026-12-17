import { useEffect, useRef } from 'react'
import { podcastEpisodeStreamUrl, streamUrl } from '../api/client'
import { usePlayerStore } from '../stores/usePlayerStore'

export function AudioController() {
  const audioRef = useRef<HTMLAudioElement | null>(null)
  const lastSyncRef = useRef(0)
  const outroTriggeredRef = useRef<string>('')
  const markedPlayedRef = useRef<string>('')

  const mode = usePlayerStore((s) => s.mode)
  const book = usePlayerStore((s) => s.book)
  const currentEpisode = usePlayerStore((s) => s.currentEpisode)
  const podcast = usePlayerStore((s) => s.podcast)
  const currentPodcastEpisode = usePlayerStore((s) => s.currentPodcastEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const speed = usePlayerStore((s) => s.speed)
  const pendingSeekSec = usePlayerStore((s) => s.pendingSeekSec)
  const setPlaying = usePlayerStore((s) => s.setPlaying)
  const setCurrentTime = usePlayerStore((s) => s.setCurrentTime)
  const setDuration = usePlayerStore((s) => s.setDuration)
  const setBuffering = usePlayerStore((s) => s.setBuffering)
  const clearPendingSeek = usePlayerStore((s) => s.clearPendingSeek)
  const onAudioEnded = usePlayerStore((s) => s.onAudioEnded)
  const syncProgressNow = usePlayerStore((s) => s.syncProgressNow)

  const activeId = mode === 'podcast' ? currentPodcastEpisode?.id || '' : currentEpisode?.id || ''
  const activeKey = activeId ? `${mode}:${activeId}` : ''

  // Load new episode source
  useEffect(() => {
    const audio = audioRef.current
    if (!audio) return
    if (!activeId) {
      audio.pause()
      audio.removeAttribute('src')
      return
    }
    outroTriggeredRef.current = ''
    markedPlayedRef.current = ''
    audio.src = mode === 'podcast' ? podcastEpisodeStreamUrl(activeId) : streamUrl(activeId)
    audio.playbackRate = speed
    if (playing) {
      void audio.play().catch(() => setPlaying(false))
    }
  }, [activeKey])

  // Sync play/pause
  useEffect(() => {
    const audio = audioRef.current
    if (!audio || !activeId) return
    if (playing) {
      if (audio.paused) {
        void audio.play().catch(() => setPlaying(false))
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
    }
  }, [speed])

  // Flush progress with keepalive when hiding tab or leaving page
  useEffect(() => {
    const flushIfActive = () => {
      const st = usePlayerStore.getState()
      const hasMedia = st.mode === 'podcast' ? Boolean(st.currentPodcastEpisode) : Boolean(st.book && st.currentEpisode)
      if (!hasMedia) return
      if (st.playing || Date.now() - st.lastLocalActivityAt < 15000) {
        void st.syncProgressNow({ keepalive: true })
      }
    }
    const onVisibility = () => {
      if (document.visibilityState === 'hidden') {
        flushIfActive()
      }
    }
    document.addEventListener('visibilitychange', onVisibility)
    window.addEventListener('pagehide', flushIfActive)
    return () => {
      document.removeEventListener('visibilitychange', onVisibility)
      window.removeEventListener('pagehide', flushIfActive)
    }
  }, [])

  // Apply seek requests
  useEffect(() => {
    const audio = audioRef.current
    if (!audio || pendingSeekSec === null) return
    if (audio.readyState >= 1) {
      audio.currentTime = pendingSeekSec
      clearPendingSeek()
    }
  }, [pendingSeekSec])

  return (
    <audio
      ref={audioRef}
      preload="metadata"
      onLoadedMetadata={() => {
        const audio = audioRef.current
        if (!audio) return
        if (Number.isFinite(audio.duration) && audio.duration > 0) {
          setDuration(audio.duration)
        }
        const seek = usePlayerStore.getState().pendingSeekSec
        if (seek !== null) {
          audio.currentTime = seek
          clearPendingSeek()
        }
        audio.playbackRate = usePlayerStore.getState().speed
      }}
      onWaiting={() => setBuffering(true)}
      onCanPlay={() => setBuffering(false)}
      onPlaying={() => {
        setBuffering(false)
        setPlaying(true)
      }}
      onPause={() => {
        if (usePlayerStore.getState().playing && !audioRef.current?.ended) {
          setPlaying(false)
        }
      }}
      onTimeUpdate={() => {
        const audio = audioRef.current
        if (!audio || !activeId) return
        const cur = audio.currentTime || 0
        const fallbackDur =
          mode === 'podcast' ? currentPodcastEpisode?.duration || 0 : currentEpisode?.duration || 0
        const dur = Number.isFinite(audio.duration) && audio.duration > 0 ? audio.duration : fallbackDur
        setCurrentTime(cur)

        // Mark book episode played naturally when nearing the end
        if (mode === 'book' && playing && dur > 0 && markedPlayedRef.current !== activeKey) {
          const nearEndThreshold = dur >= 30 ? Math.min(10, dur * 0.05) : Math.min(3, dur * 0.1)
          if (cur >= dur - nearEndThreshold) {
            markedPlayedRef.current = activeKey
            void usePlayerStore.getState().markCurrentBookEpisodePlayed()
          }
        }

        // Auto skip outro when configured
        const outro = mode === 'podcast' ? podcast?.skipOutroSec || 0 : book?.skipOutroSec || 0
        if (outro > 0 && dur > outro + 5 && dur - cur <= outro && outroTriggeredRef.current !== activeKey) {
          outroTriggeredRef.current = activeKey
          void onAudioEnded()
          return
        }

        // Periodic progress sync every 10s
        const now = Date.now()
        if (now - lastSyncRef.current >= 10000) {
          lastSyncRef.current = now
          void syncProgressNow()
        }
      }}
      onEnded={() => {
        void onAudioEnded()
      }}
    />
  )
}
