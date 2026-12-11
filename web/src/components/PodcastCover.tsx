import { useState } from 'react'
import { Radio } from 'lucide-react'
import { podcastCoverUrl } from '../api/client'

interface PodcastCoverProps {
  podcastId: string
  title: string
  coverArtId?: string
  size?: number
  className?: string
}

export function PodcastCover({
  podcastId,
  title,
  coverArtId,
  size = 320,
  className = '',
}: PodcastCoverProps) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null)

  const src = podcastId ? podcastCoverUrl(podcastId, size, coverArtId) : ''
  const failed = !podcastId || failedSrc === src

  if (failed) {
    return (
      <div
        className={`flex select-none flex-col items-center justify-center bg-gradient-to-br from-amber-900/30 via-slate-800 to-slate-900 text-amber-200/80 ${className}`}
      >
        <Radio className="mb-1 h-7 w-7 opacity-75" />
        <span className="line-clamp-2 px-2 text-center text-[11px] font-medium opacity-85">{title}</span>
      </div>
    )
  }

  return (
    <img
      key={src}
      src={src}
      alt={title}
      loading="lazy"
      onError={() => setFailedSrc(src)}
      className={className}
    />
  )
}
