import { useEffect, useState } from 'react'
import { Loader2, Save, Trash2, X } from 'lucide-react'
import { api, type Podcast } from '../api/client'

interface PodcastSettingsModalProps {
  open: boolean
  podcast: Podcast
  onClose: () => void
  onUpdated: (podcast: Podcast) => void
  onUnsubscribed: () => void
}

export function PodcastSettingsModal({
  open,
  podcast,
  onClose,
  onUpdated,
  onUnsubscribed,
}: PodcastSettingsModalProps) {
  const [autoDownload, setAutoDownload] = useState(podcast.autoDownload)
  const [autoDownloadLimit, setAutoDownloadLimit] = useState(podcast.autoDownloadLimit)
  const [retentionCount, setRetentionCount] = useState(podcast.retentionCount)
  const [skipIntroSec, setSkipIntroSec] = useState(podcast.skipIntroSec)
  const [skipOutroSec, setSkipOutroSec] = useState(podcast.skipOutroSec)
  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [confirmUnsub, setConfirmUnsub] = useState(false)
  const [deleteFiles, setDeleteFiles] = useState(false)
  const [err, setErr] = useState('')

  useEffect(() => {
    setAutoDownload(podcast.autoDownload)
    setAutoDownloadLimit(podcast.autoDownloadLimit)
    setRetentionCount(podcast.retentionCount)
    setSkipIntroSec(podcast.skipIntroSec)
    setSkipOutroSec(podcast.skipOutroSec)
    setConfirmUnsub(false)
    setDeleteFiles(false)
    setErr('')
  }, [podcast, open])

  if (!open) return null

  const save = async () => {
    setSaving(true)
    setErr('')
    try {
      const res = await api.updatePodcast(podcast.id, {
        autoDownload,
        autoDownloadLimit,
        retentionCount,
        skipIntroSec,
        skipOutroSec,
      })
      onUpdated(res.podcast)
      onClose()
    } catch (e) {
      setErr(e instanceof Error ? e.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  const unsubscribe = async () => {
    setDeleting(true)
    setErr('')
    try {
      await api.unsubscribePodcast(podcast.id, deleteFiles)
      onUnsubscribed()
    } catch (e) {
      setErr(e instanceof Error ? e.message : '取消订阅失败')
      setDeleting(false)
    }
  }

  return (
    <div role="dialog" aria-modal="true" className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4">
      <div className="w-full max-w-lg rounded-2xl border border-white/10 bg-[#141923] shadow-2xl">
        <div className="flex items-center justify-between border-b border-white/8 px-5 py-4">
          <h3 className="text-base font-bold text-white">播客订阅与归档设置</h3>
          <button
            type="button"
            onClick={onClose}
            className="cursor-pointer rounded-lg p-1 text-slate-400 hover:bg-white/8 hover:text-white"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="space-y-4 p-5 text-xs">
          {err && (
            <div className="rounded-xl border border-red-500/30 bg-red-500/10 px-3 py-2 text-red-300">{err}</div>
          )}

          <label className="flex cursor-pointer items-center justify-between rounded-xl border border-white/8 bg-black/25 px-3.5 py-2.5 text-slate-200">
            <span>RSS 刷新发现新单集时自动归档下载</span>
            <input
              type="checkbox"
              checked={autoDownload}
              onChange={(e) => setAutoDownload(e.target.checked)}
              className="accent-amber-500"
            />
          </label>

          <div className="grid grid-cols-2 gap-3">
            <label className="block">
              <span className="mb-1 block text-slate-400">单次刷新最大自动下载数（0=不限）</span>
              <input
                type="number"
                min={0}
                value={autoDownloadLimit}
                onChange={(e) => setAutoDownloadLimit(Math.max(0, Number(e.target.value) || 0))}
                className="w-full rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>

            <label className="block">
              <span className="mb-1 block text-slate-400">本地保留最新期数（0=永久防下架）</span>
              <input
                type="number"
                min={0}
                value={retentionCount}
                onChange={(e) => setRetentionCount(Math.max(0, Number(e.target.value) || 0))}
                className="w-full rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>

            <label className="block">
              <span className="mb-1 block text-slate-400">跳过片头（秒）</span>
              <input
                type="number"
                min={0}
                value={skipIntroSec}
                onChange={(e) => setSkipIntroSec(Math.max(0, Number(e.target.value) || 0))}
                className="w-full rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>

            <label className="block">
              <span className="mb-1 block text-slate-400">跳过片尾（秒）</span>
              <input
                type="number"
                min={0}
                value={skipOutroSec}
                onChange={(e) => setSkipOutroSec(Math.max(0, Number(e.target.value) || 0))}
                className="w-full rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-white"
              />
            </label>
          </div>

          <div className="rounded-xl border border-white/6 bg-black/20 p-3 text-[11px] text-slate-400">
            <div>订阅地址：<span className="font-mono text-slate-300 break-all">{podcast.feedUrl}</span></div>
            <div className="mt-1">本地归档子目录：<span className="font-mono text-slate-300">{podcast.relDir || '-'}</span></div>
          </div>

          {/* Danger zone: unsubscribe */}
          <div className="rounded-xl border border-red-500/20 bg-red-500/5 p-3.5 space-y-2.5">
            {!confirmUnsub ? (
              <div className="flex items-center justify-between">
                <span className="text-slate-300">不再订阅该播客？</span>
                <button
                  type="button"
                  onClick={() => setConfirmUnsub(true)}
                  className="flex cursor-pointer items-center gap-1 rounded-lg border border-red-500/30 px-3 py-1.5 text-red-300 hover:bg-red-500/15"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  <span>取消订阅</span>
                </button>
              </div>
            ) : (
              <div className="space-y-2.5">
                <label className="flex cursor-pointer items-center gap-2 text-red-200">
                  <input
                    type="checkbox"
                    checked={deleteFiles}
                    onChange={(e) => setDeleteFiles(e.target.checked)}
                    className="accent-red-500"
                  />
                  <span>同时删除 NAS 本地已归档音频文件（不可恢复，默认保留文件）</span>
                </label>
                <div className="flex justify-end gap-2">
                  <button
                    type="button"
                    onClick={() => setConfirmUnsub(false)}
                    className="cursor-pointer rounded-lg bg-white/10 px-3 py-1.5 text-slate-300 hover:bg-white/15"
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    disabled={deleting}
                    onClick={() => void unsubscribe()}
                    className="flex cursor-pointer items-center gap-1 rounded-lg bg-red-600 px-3 py-1.5 font-semibold text-white hover:bg-red-500 disabled:opacity-50"
                  >
                    {deleting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                    <span>确认取消订阅</span>
                  </button>
                </div>
              </div>
            )}
          </div>
        </div>

        <div className="flex justify-end gap-2 border-t border-white/8 px-5 py-3.5 text-xs">
          <button
            type="button"
            onClick={onClose}
            className="cursor-pointer rounded-xl bg-white/8 px-4 py-2 text-slate-300 hover:bg-white/12"
          >
            关闭
          </button>
          <button
            type="button"
            disabled={saving}
            onClick={() => void save()}
            className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-amber-500 px-4 py-2 font-semibold text-slate-950 hover:bg-amber-400 disabled:opacity-50"
          >
            {saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Save className="h-3.5 w-3.5" />}
            <span>保存设置</span>
          </button>
        </div>
      </div>
    </div>
  )
}
