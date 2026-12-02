import { useEffect, useRef } from 'react'
import { streamUrl } from '../api/client'
import { usePlayerStore } from '../stores/usePlayerStore'

export function AudioController() {
  const audioRef = useRef<HTMLAudioElement | null>(null)
  const lastSyncRef = useRef(0)
  const outroTriggeredRef = useRef<string>('')

  const book = usePlayerStore((s) => s.book)
  const currentEpisode = usePlayerStore((s) => s.currentEpisode)
  const playing = usePlayerStore((s) => s.playing)
  const speed = usePlayerStore((s) => s.speed)
  const pendingSeekSec = usePlayerStore((s) => s.pendingSeekSec)
  const setPlaying = usePlayerStore((s) => s.setPlaying)
  const setCurrentTime = usePlayerStore((s) => s.setCurrentTime)
  const setDuration = usePlayerStore((s) => s.setDuration)
  const setBuffering = usePlayerStore((s) => s.setBuffering)
  const clearPendingSeek = usePlayerStore((s) => s.clearPendingSeek)
  const nextEpisode = usePlayerStore((s) => s.nextEpisode)
  const syncProgressNow = usePlayerStore((s) => s.syncProgressNow)

  // Load new episode source
  useEffect(() => {
    const audio = audioRef.current
    if (!audio) return
    if (!currentEpisode) {
      audio.pause()
      audio.removeAttribute('src')
      return
    }
    outroTriggeredRef.current = ''
    audio.src = streamUrl(currentEpisode.id)
    audio.playbackRate = speed
    if (playing) {
      void audio.play().catch(() => setPlaying(false))
    }
  }, [currentEpisode?.id])

  // Sync play/pause
  useEffect(() => {
    const audio = audioRef.current
    if (!audio || !currentEpisode) return
    if (playing) {
      if (audio.paused) {
        void audio.play().catch(() => setPlaying(false))
      }
    } else if (!audio.paused) {
      audio.pause()
    }
  }, [playing, currentEpisode?.id])

  // Sync speed
  useEffect(() => {
    const audio = audioRef.current
    if (audio) {
      audio.playbackRate = speed
    }
  }, [speed])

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
        if (!audio || !currentEpisode) return
        const cur = audio.currentTime || 0
        const dur = Number.isFinite(audio.duration) && audio.duration > 0 ? audio.duration : currentEpisode.duration
        setCurrentTime(cur)

        // Auto skip outro when configured
        const outro = book?.skipOutroSec || 0
        if (outro > 0 && dur > outro + 5 && dur - cur <= outro && outroTriggeredRef.current !== currentEpisode.id) {
          outroTriggeredRef.current = currentEpisode.id
          void nextEpisode()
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
        void nextEpisode()
      }}
    />
  )
}
