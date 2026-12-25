import { useEffect, useState, type FormEvent } from 'react'
import { KeyRound, Loader2, Shield, UserCheck, X } from 'lucide-react'
import { api, setToken } from '../api/client'
import { useAuthStore } from '../stores/useAuthStore'
import { avatarColorClass, userDisplayLabel } from '../utils/permissions'

export function AccountModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const user = useAuthStore((s) => s.user)
  const setUser = useAuthStore((s) => s.setUser)

  const [displayName, setDisplayName] = useState('')
  const [profileSaving, setProfileSaving] = useState(false)
  const [profileMsg, setProfileMsg] = useState('')
  const [profileErr, setProfileErr] = useState('')

  const [oldPass, setOldPass] = useState('')
  const [newPass, setNewPass] = useState('')
  const [passSaving, setPassSaving] = useState(false)
  const [passMsg, setPassMsg] = useState('')
  const [passErr, setPassErr] = useState('')

  useEffect(() => {
    if (open && user) {
      setDisplayName(user.displayName || user.username)
      setProfileMsg('')
      setProfileErr('')
      setOldPass('')
      setNewPass('')
      setPassMsg('')
      setPassErr('')
    }
  }, [open, user])

  if (!open || !user) return null

  const label = userDisplayLabel(user)

  const handleSaveProfile = async (e: FormEvent) => {
    e.preventDefault()
    setProfileSaving(true)
    setProfileMsg('')
    setProfileErr('')
    try {
      const res = await api.updateProfile(displayName.trim())
      setUser(res.user)
      setDisplayName(res.user.displayName || res.user.username)
      setProfileMsg('显示名称已更新')
    } catch (err) {
      setProfileErr(err instanceof Error ? err.message : '更新失败')
    } finally {
      setProfileSaving(false)
    }
  }

  const handleChangePassword = async (e: FormEvent) => {
    e.preventDefault()
    setPassSaving(true)
    setPassMsg('')
    setPassErr('')
    try {
      const res = await api.changePassword(oldPass, newPass)
      if (res.token) {
        setToken(res.token)
      }
      setOldPass('')
      setNewPass('')
      setPassMsg('密码已更新，其他设备需重新登录')
    } catch (err) {
      setPassErr(err instanceof Error ? err.message : '修改密码失败')
    } finally {
      setPassSaving(false)
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4 backdrop-blur-xs">
      <div className="w-full max-w-md rounded-2xl border border-sh-border bg-sh-surface shadow-2xl">
        <div className="flex items-center justify-between border-b border-sh-border px-5 py-4">
          <div className="flex items-center gap-3">
            <div
              className={`flex h-9 w-9 items-center justify-center rounded-xl border text-sm font-bold ${avatarColorClass(user.username)}`}
            >
              {label.slice(0, 1).toUpperCase()}
            </div>
            <div>
              <div className="flex items-center gap-1.5 text-sm font-semibold text-sh-heading">
                <span>{label}</span>
                {user.isAdmin && <Shield className="h-3.5 w-3.5 text-sh-accent" />}
              </div>
              <div className="text-xs text-sh-secondary">@{user.username}</div>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="cursor-pointer rounded-lg p-1.5 text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="space-y-5 p-5 text-xs">
          <form onSubmit={handleSaveProfile} className="space-y-2.5">
            <div className="flex items-center gap-1.5 text-xs font-semibold text-sh-fg">
              <UserCheck className="h-3.5 w-3.5 text-sh-accent" />
              <span>个人资料</span>
            </div>
            <div className="flex gap-2">
              <input
                type="text"
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
                placeholder="显示名称"
                className="min-w-0 flex-1 rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
              />
              <button
                type="submit"
                disabled={profileSaving}
                className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-3.5 py-2 font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
              >
                {profileSaving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                <span>保存</span>
              </button>
            </div>
            {profileMsg && <div className="text-sh-success-text">{profileMsg}</div>}
            {profileErr && <div className="text-sh-danger-text">{profileErr}</div>}
          </form>

          <form onSubmit={handleChangePassword} className="space-y-2.5 border-t border-sh-border pt-4">
            <div className="flex items-center gap-1.5 text-xs font-semibold text-sh-fg">
              <KeyRound className="h-3.5 w-3.5 text-sh-accent" />
              <span>修改登录密码</span>
            </div>
            <input
              type="password"
              value={oldPass}
              onChange={(e) => setOldPass(e.target.value)}
              required
              placeholder="当前密码"
              className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
            />
            <input
              type="password"
              value={newPass}
              onChange={(e) => setNewPass(e.target.value)}
              required
              placeholder="新密码（至少 4 位）"
              className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
            />
            <button
              type="submit"
              disabled={passSaving}
              className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-tint px-4 py-2 font-medium text-sh-heading hover:bg-sh-tint-hover disabled:opacity-50"
            >
              {passSaving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              <span>更新密码</span>
            </button>
            {passMsg && <div className="text-sh-success-text">{passMsg}</div>}
            {passErr && <div className="text-sh-danger-text">{passErr}</div>}
          </form>
        </div>
      </div>
    </div>
  )
}
