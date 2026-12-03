import { useEffect, useState } from 'react'
import { FolderPlus, KeyRound, Save, Trash2 } from 'lucide-react'
import { api, type DownloadDirStatus, type RuntimeSettings } from '../../api/client'
import { DirectoryBrowserModal } from '../../components/DirectoryBrowserModal'

export function AdminSettingsPage() {
  const [settings, setSettings] = useState<RuntimeSettings | null>(null)
  const [statuses, setStatuses] = useState<DownloadDirStatus[]>([])
  const [bookDir, setBookDir] = useState('')
  const [dataDir, setDataDir] = useState('')
  const [saving, setSaving] = useState(false)
  const [msg, setMsg] = useState('')
  const [err, setErr] = useState('')
  const [showDirModal, setShowDirModal] = useState(false)

  const [oldPass, setOldPass] = useState('')
  const [newPass, setNewPass] = useState('')
  const [passMsg, setPassMsg] = useState('')

  useEffect(() => {
    api.getSettings().then((res) => {
      setSettings(res.settings)
      setStatuses(res.downloadDirStatuses || [])
      setBookDir(res.bookDir)
      setDataDir(res.dataDir)
    })
  }, [])

  const save = async () => {
    if (!settings) return
    setSaving(true)
    setMsg('')
    setErr('')
    try {
      const res = await api.saveSettings(settings)
      setSettings(res.settings)
      setStatuses(res.downloadDirStatuses || [])
      setMsg('系统设置已保存')
    } catch (e) {
      setErr(e instanceof Error ? e.message : '保存失败')
    } finally {
      setSaving(false)
    }
  }

  const changePass = async () => {
    setPassMsg('')
    try {
      await api.changePassword(oldPass, newPass)
      setOldPass('')
      setNewPass('')
      setPassMsg('密码已更新')
    } catch (e) {
      setPassMsg(e instanceof Error ? e.message : '修改失败')
    }
  }

  if (!settings) {
    return <div className="py-12 text-center text-xs text-slate-500">正在加载设置...</div>
  }

  const statusByPath = new Map(statuses.map((s) => [s.path, s]))

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-2xl font-bold text-white">系统设置</h2>
          <p className="mt-1 text-xs text-slate-400">配置下载监控目录、文件转移模式、整书防抖与客户端兼容协议</p>
        </div>
        <button
          type="button"
          disabled={saving}
          onClick={() => void save()}
          className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400 disabled:opacity-50"
        >
          <Save className="h-3.5 w-3.5" />
          <span>{saving ? '保存中...' : '保存设置'}</span>
        </button>
      </div>

      {msg && <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-300">{msg}</div>}
      {err && <div className="rounded-xl border border-red-500/30 bg-red-500/10 px-4 py-2.5 text-xs text-red-300">{err}</div>}

      {/* Storage paths */}
      <div className="rounded-2xl border border-white/8 bg-[#141923] p-5 space-y-4">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-semibold text-white">下载监控目录（支持多目录）</h3>
          <button
            type="button"
            onClick={() => setShowDirModal(true)}
            className="flex cursor-pointer items-center gap-1.5 rounded-lg bg-white/10 px-3 py-1.5 text-xs text-white hover:bg-white/15"
          >
            <FolderPlus className="h-3.5 w-3.5 text-amber-400" />
            <span>浏览添加目录</span>
          </button>
        </div>

        <div className="space-y-2">
          {settings.downloadDirs.map((dir) => {
            const st = statusByPath.get(dir)
            return (
              <div
                key={dir}
                className="flex items-center justify-between gap-3 rounded-xl border border-white/8 bg-black/25 px-3.5 py-2.5 text-xs"
              >
                <div className="min-w-0">
                  <div className="truncate font-mono text-slate-200">{dir}</div>
                  {st?.error ? (
                    <div className="mt-0.5 text-[11px] text-amber-400">{st.error}</div>
                  ) : (
                    <div className="mt-0.5 text-[11px] text-emerald-400">
                      {st?.writable ? '可读可写' : st?.readable ? '只读可访问' : '已配置'}
                    </div>
                  )}
                </div>
                <button
                  type="button"
                  onClick={() =>
                    setSettings({
                      ...settings,
                      downloadDirs: settings.downloadDirs.filter((d) => d !== dir),
                    })
                  }
                  className="cursor-pointer text-slate-400 hover:text-red-400"
                >
                  <Trash2 className="h-4 w-4" />
                </button>
              </div>
            )
          })}
        </div>

        <div className="grid grid-cols-1 gap-3 pt-2 text-xs text-slate-400 sm:grid-cols-2">
          <div className="rounded-xl border border-white/5 bg-black/20 p-3">
            <div>正式有声书库目录 (BOOK_DIR)</div>
            <div className="mt-1 truncate font-mono text-slate-200">{bookDir}</div>
          </div>
          <div className="rounded-xl border border-white/5 bg-black/20 p-3">
            <div>数据库与封面缓存目录 (DATA_DIR)</div>
            <div className="mt-1 truncate font-mono text-slate-200">{dataDir}</div>
          </div>
        </div>
      </div>

      {/* Automation & Protocol */}
      <div className="rounded-2xl border border-white/8 bg-[#141923] p-5 space-y-4 text-xs">
        <h3 className="text-sm font-semibold text-white">整理策略与兼容协议</h3>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <label className="block">
            <span className="mb-1 block text-slate-400">下载文件转移模式</span>
            <select
              value={settings.transferMode}
              onChange={(e) =>
                setSettings({ ...settings, transferMode: e.target.value as 'move' | 'copy' })
              }
              className="w-full rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-white"
            >
              <option value="move">移动归档（整理后清理下载目录）</option>
              <option value="copy">复制归档（保留下载目录源文件并自动去重）</option>
            </select>
          </label>

          <label className="block">
            <span className="mb-1 block text-slate-400">整书目录写入防抖时间（秒）</span>
            <input
              type="number"
              min={0}
              value={settings.dirSettleSec}
              onChange={(e) => setSettings({ ...settings, dirSettleSec: Number(e.target.value) || 0 })}
              className="w-full rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-white"
            />
          </label>

          <label className="block">
            <span className="mb-1 block text-slate-400">自动扫描间隔（秒，最小 5）</span>
            <input
              type="number"
              min={5}
              value={settings.autoScrapeIntervalSec}
              onChange={(e) =>
                setSettings({ ...settings, autoScrapeIntervalSec: Number(e.target.value) || 30 })
              }
              className="w-full rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-white"
            />
          </label>

          <label className="block">
            <span className="mb-1 block text-slate-400">回收站自动清理保留天数（0=不清理）</span>
            <input
              type="number"
              min={0}
              value={settings.trashRetentionDays}
              onChange={(e) =>
                setSettings({ ...settings, trashRetentionDays: Number(e.target.value) || 0 })
              }
              className="w-full rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-white"
            />
          </label>
        </div>

        <div className="flex flex-wrap gap-6 pt-2">
          <label className="flex cursor-pointer items-center gap-2 text-slate-200">
            <input
              type="checkbox"
              checked={settings.autoScrapeEnabled}
              onChange={(e) => setSettings({ ...settings, autoScrapeEnabled: e.target.checked })}
              className="accent-amber-500"
            />
            <span>启用后台自动整理刮削</span>
          </label>

          <label className="flex cursor-pointer items-center gap-2 text-slate-200">
            <input
              type="checkbox"
              checked={settings.pauseUnmatchedScrape}
              onChange={(e) => setSettings({ ...settings, pauseUnmatchedScrape: e.target.checked })}
              className="accent-amber-500"
            />
            <span>刮削未匹配时暂停归档，等待人工确认（避免脏目录直接入库）</span>
          </label>

          <label className="flex cursor-pointer items-center gap-2 text-slate-200">
            <input
              type="checkbox"
              checked={settings.absCompatEnabled}
              onChange={(e) => setSettings({ ...settings, absCompatEnabled: e.target.checked })}
              className="accent-amber-500"
            />
            <span>开启 Audiobookshelf 兼容接口（支持 Plappa / ShelfPlayer 直连）</span>
          </label>
        </div>
      </div>

      {/* Password */}
      <div className="rounded-2xl border border-white/8 bg-[#141923] p-5 space-y-3 text-xs">
        <div className="flex items-center gap-2 text-sm font-semibold text-white">
          <KeyRound className="h-4 w-4 text-amber-400" />
          <span>修改管理员密码</span>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <input
            type="password"
            value={oldPass}
            onChange={(e) => setOldPass(e.target.value)}
            placeholder="原密码"
            className="rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-white"
          />
          <input
            type="password"
            value={newPass}
            onChange={(e) => setNewPass(e.target.value)}
            placeholder="新密码（至少 4 位）"
            className="rounded-xl border border-white/10 bg-black/30 px-3 py-2 text-white"
          />
          <button
            type="button"
            onClick={() => void changePass()}
            className="cursor-pointer rounded-xl bg-white/10 px-4 py-2 font-medium text-white hover:bg-white/15"
          >
            更新密码
          </button>
          {passMsg && <span className="text-amber-300">{passMsg}</span>}
        </div>
      </div>

      <DirectoryBrowserModal
        open={showDirModal}
        onClose={() => setShowDirModal(false)}
        onSelect={(path) => {
          if (!settings.downloadDirs.includes(path)) {
            setSettings({
              ...settings,
              downloadDirs: [...settings.downloadDirs, path],
            })
          }
        }}
      />
    </div>
  )
}
