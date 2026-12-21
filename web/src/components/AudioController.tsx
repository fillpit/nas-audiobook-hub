import { useEffect, useRef } from 'react'
import { podcastEpisodeStreamUrl, streamUrl } from '../api/client'
import { playbackEngine } from '../playback'
import { usePlayerStore } from '../stores/usePlayerStore'

/**
 * Thin <audio> DOM adapter connected to the headless playbackEngine.
 * All completion thresholds, skip-outro rules, and sync timers live in playbackEngine.
 */
export function AudioController() {
  const audioRef = useRef<HTMLAudioElement | null>(null)

  const mode = usePlayerStore((s) => s.mode)
  const currentEpisodeId = usePlayerStore((s) => s.currentEpisode?.id || '')
  const currentPodcastEpisodeId = usePlayerStore((s) => s.currentPodcastEpisode?.id || '')
  const playing = usePlayerStore((s) => s.playing)
  const speed = usePlayerStore((s) => s.speed)
  const pendingSeekSec = usePlayerStore((s) => s.pendingSeekSec)

  const activeId = mode === 'podcast' ? currentPodcastEpisodeId : currentEpisodeId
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
    }
  }, [speed])

  // Apply seek requests
  useEffect(() => {
    const audio = audioRef.current
    if (!audio || pendingSeekSec === null) return
    if (audio.readyState >= 1) {
      audio.currentTime = pendingSeekSec
      playbackEngine.clearPendingSeek()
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
          playbackEngine.setDuration(audio.duration)
        }
        const seek = playbackEngine.getSnapshot().pendingSeekSec
        if (seek !== null) {
          audio.currentTime = seek
          playbackEngine.clearPendingSeek()
        }
        audio.playbackRate = playbackEngine.getSnapshot().speed
      }}
      onWaiting={() => playbackEngine.setBuffering(true)}
      onCanPlay={() => playbackEngine.setBuffering(false)}
      onPlaying={() => {
        playbackEngine.setBuffering(false)
        playbackEngine.setPlaying(true)
      }}
      onPause={() => {
        if (playbackEngine.getSnapshot().playing && !audioRef.current?.ended) {
          playbackEngine.setPlaying(false)
        }
      }}
      onTimeUpdate={() => {
        const audio = audioRef.current
        if (!audio || !activeId) return
        playbackEngine.handleAudioTimeUpdate(audio.currentTime || 0, audio.duration)
      }}
      onEnded={() => {
        void playbackEngine.onAudioEnded()
      }}
    />
  )
}
