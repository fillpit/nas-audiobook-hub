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
  if (!sec || sec <= 0) return '0 分钟'
  if (sec < 3600) return `${Math.max(1, Math.round(sec / 60))} 分钟`
  const h = (sec / 3600).toFixed(1)
  return `${h} 小时`
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let v = bytes
  let idx = 0
  while (v >= 1024 && idx < units.length - 1) {
    v /= 1024
    idx++
  }
  return `${v.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`
}

export function formatTimeAgo(unixSec: number): string {
  if (!unixSec) return '-'
  const d = new Date(unixSec * 1000)
  return d.toLocaleString('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}
