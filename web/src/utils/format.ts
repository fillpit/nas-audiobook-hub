import type { PlaybackProgress } from '../api/types'

export function formatDuration(sec: number): string {
  if (!sec || sec <= 0 || !Number.isFinite(sec)) return '00:00'
  const s = Math.floor(sec)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const rem = s % 60
  if (h > 0) {
    return `${h}:${String(m).padStart(2, '0')}:${String(rem).padStart(2, '0')}`
  }
  return `${String(m).padStart(2, '0')}:${String(rem).padStart(2, '0')}`
}

export function formatTotalHours(sec: number): string {
  if (!sec || sec <= 0 || !Number.isFinite(sec)) return '0 分钟'
  const mins = Math.max(1, Math.round(sec / 60))
  if (mins < 60) return `${mins} 分钟`
  const h = Math.floor(mins / 60)
  const m = mins % 60
  return m > 0 ? `${h} 小时 ${m} 分` : `${h} 小时`
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0 || !Number.isFinite(bytes)) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let v = bytes
  let idx = 0
  while (v >= 1024 && idx < units.length - 1) {
    v /= 1024
    idx++
  }
  return `${v.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`
}

export function formatBookListenBadge(
  progress?: PlaybackProgress | null,
): { text: string; variant: 'finished' | 'relistening' } | null {
  if (!progress) return null
  if (progress.isFinished) {
    const count = Math.max(1, progress.finishCount || 1)
    return { text: `已听完 ${count} 遍`, variant: 'finished' }
  }
  const count = progress.finishCount || 0
  if (count >= 1) {
    const round = count + 1
    const label = round === 2 ? '二刷中' : round === 3 ? '三刷中' : `第 ${round} 刷中`
    return { text: label, variant: 'relistening' }
  }
  return null
}
