import { useState } from 'react'
import { BookOpen } from 'lucide-react'
import { coverUrl } from '../api/client'

interface BookCoverProps {
  bookId: string
  title: string
  coverArtId?: string
  size?: number
  className?: string
}

export function BookCover({ bookId, title, coverArtId, size = 320, className = '' }: BookCoverProps) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null)

  const src = bookId
    ? `${coverUrl(bookId, size)}${coverArtId ? `&cid=${encodeURIComponent(coverArtId)}` : ''}`
    : ''
  const failed = !bookId || failedSrc === src

  if (failed) {
    return (
      <div
        className={`flex select-none flex-col items-center justify-center bg-gradient-to-br from-amber-900/35 via-slate-800 to-slate-900 text-amber-200/80 ${className}`}
      >
        <BookOpen className="mb-1.5 h-8 w-8 opacity-75" />
        <span className="line-clamp-2 px-2 text-center text-xs font-medium opacity-85">{title}</span>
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
