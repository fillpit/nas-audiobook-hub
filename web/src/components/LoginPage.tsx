import { useEffect, useState, type FormEvent } from 'react'
import { ArrowLeft, Headphones, Loader2, Lock, Shield, User as UserIcon } from 'lucide-react'
import { api, type PublicUser } from '../api/client'
import { useAuthStore } from '../stores/useAuthStore'
import { avatarColorClass, userDisplayLabel } from '../utils/permissions'
import { ThemeSelector } from './ThemeSelector'

export function LoginPage() {
  const login = useAuthStore((s) => s.login)
  const [publicUsers, setPublicUsers] = useState<PublicUser[]>([])
  const [showPicker, setShowPicker] = useState(false)
  const [manualMode, setManualMode] = useState(false)
  const [selectedUser, setSelectedUser] = useState<PublicUser | null>(null)
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [loadingUsers, setLoadingUsers] = useState(true)

  useEffect(() => {
    let active = true
    api
      .publicUsers()
      .then((res) => {
        if (!active) return
        if (res.enabled && res.users.length > 0) {
          setPublicUsers(res.users)
          setShowPicker(true)
        } else {
          setShowPicker(false)
        }
      })
      .catch(() => {
        if (active) setShowPicker(false)
      })
      .finally(() => {
        if (active) setLoadingUsers(false)
      })
    return () => {
      active = false
    }
  }, [])

  const pickUser = (u: PublicUser) => {
    setSelectedUser(u)
    setUsername(u.username)
    setPassword('')
    setError('')
    setManualMode(false)
  }

  const backToPicker = () => {
    setSelectedUser(null)
    setManualMode(false)
    setPassword('')
    setError('')
  }

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    setSubmitting(true)
    try {
      const targetUsername = selectedUser ? selectedUser.username : username.trim()
      await login(targetUsername, password)
    } catch (err) {
      setError(err instanceof Error ? err.message : '登录失败')
    } finally {
      setSubmitting(false)
    }
  }

  const inPickerGrid = showPicker && !selectedUser && !manualMode

  return (
    <div className="sh-ambient-bg relative flex min-h-screen w-full items-center justify-center bg-sh-canvas px-4 py-10">
      <div className="absolute right-4 top-4">
        <ThemeSelector compact />
      </div>

      <div
        className={`w-full rounded-2xl border border-sh-border bg-sh-surface p-8 shadow-2xl ${
          inPickerGrid ? 'max-w-2xl' : 'max-w-md'
        }`}
      >
        <div className="mb-6 flex items-center gap-3">
          <div className="flex h-12 w-12 items-center justify-center rounded-xl border border-sh-accent-border bg-sh-accent-soft text-sh-accent">
            <Headphones className="h-6 w-6" />
          </div>
          <div>
            <h1 className="text-xl font-bold tracking-tight text-sh-heading">StoryHub</h1>
            <p className="text-xs text-sh-secondary">NAS 有声书自动整理与听书中心</p>
          </div>
        </div>

        {loadingUsers ? (
          <div className="flex items-center justify-center gap-2 py-8 text-xs text-sh-secondary">
            <Loader2 className="h-4 w-4 animate-spin text-sh-accent" />
            <span>正在加载账号列表...</span>
          </div>
        ) : inPickerGrid ? (
          <div className="space-y-6">
            <div>
              <div className="text-sm font-semibold text-sh-heading">选择账号登录</div>
              <p className="mt-1 text-xs text-sh-secondary">点击成员头像并输入密码即可进入个人听书空间</p>
            </div>

            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
              {publicUsers.map((u) => {
                const label = userDisplayLabel(u)
                const initial = label.slice(0, 1).toUpperCase()
                return (
                  <button
                    key={u.id}
                    type="button"
                    onClick={() => pickUser(u)}
                    className="group flex cursor-pointer flex-col items-center gap-2.5 rounded-2xl border border-sh-border bg-sh-recessed px-4 py-5 transition hover:border-sh-accent-border hover:bg-sh-accent-soft"
                  >
                    <div
                      className={`flex h-14 w-14 items-center justify-center rounded-2xl border text-xl font-bold transition group-hover:scale-105 ${avatarColorClass(u.username)}`}
                    >
                      {initial}
                    </div>
                    <div className="min-w-0 max-w-full text-center">
                      <div className="truncate text-sm font-semibold text-sh-heading">{label}</div>
                      <div className="mt-0.5 flex items-center justify-center gap-1 text-[11px] text-sh-tertiary">
                        {u.isAdmin && <Shield className="h-3 w-3 text-sh-accent" />}
                        <span className="truncate">@{u.username}</span>
                      </div>
                    </div>
                  </button>
                )
              })}
            </div>

            <div className="flex justify-center pt-1">
              <button
                type="button"
                onClick={() => {
                  setManualMode(true)
                  setSelectedUser(null)
                  setUsername('')
                  setPassword('')
                  setError('')
                }}
                className="cursor-pointer text-xs text-sh-secondary transition hover:text-sh-accent-text"
              >
                手动输入账号登录（适用于隐藏账号）
              </button>
            </div>
          </div>
        ) : (
          <form onSubmit={handleSubmit} className="space-y-4">
            {showPicker && (
              <button
                type="button"
                onClick={backToPicker}
                className="flex cursor-pointer items-center gap-1 text-xs text-sh-secondary hover:text-sh-accent-text"
              >
                <ArrowLeft className="h-3.5 w-3.5" />
                <span>切换用户</span>
              </button>
            )}

            {selectedUser ? (
              <div className="flex items-center gap-3 rounded-xl border border-sh-border bg-sh-recessed px-3.5 py-3">
                <div
                  className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border text-base font-bold ${avatarColorClass(selectedUser.username)}`}
                >
                  {userDisplayLabel(selectedUser).slice(0, 1).toUpperCase()}
                </div>
                <div className="min-w-0 flex-1">
                  <div className="truncate text-sm font-semibold text-sh-heading">
                    {userDisplayLabel(selectedUser)}
                  </div>
                  <div className="truncate text-xs text-sh-secondary">@{selectedUser.username}</div>
                </div>
              </div>
            ) : (
              <div>
                <label className="mb-1.5 block text-xs font-medium text-sh-secondary">用户名</label>
                <div className="relative">
                  <UserIcon className="absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-sh-tertiary" />
                  <input
                    type="text"
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    required
                    autoFocus
                    className="w-full rounded-xl border border-sh-border bg-sh-recessed py-2.5 pl-10 pr-4 text-sm text-sh-fg placeholder:text-sh-tertiary focus:border-sh-accent"
                    placeholder="admin"
                  />
                </div>
              </div>
            )}

            <div>
              <label className="mb-1.5 block text-xs font-medium text-sh-secondary">密码</label>
              <div className="relative">
                <Lock className="absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-sh-tertiary" />
                <input
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  autoFocus={Boolean(selectedUser)}
                  className="w-full rounded-xl border border-sh-border bg-sh-recessed py-2.5 pl-10 pr-4 text-sm text-sh-fg placeholder:text-sh-tertiary focus:border-sh-accent"
                  placeholder="请输入密码"
                />
              </div>
            </div>

            {error && (
              <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-3.5 py-2.5 text-xs text-sh-danger-text">
                {error}
              </div>
            )}

            <button
              type="submit"
              disabled={submitting}
              className="flex w-full cursor-pointer items-center justify-center gap-2 rounded-xl bg-sh-accent py-2.5 text-sm font-semibold text-sh-on-accent transition hover:bg-sh-accent-hover disabled:opacity-60"
            >
              {submitting && <Loader2 className="h-4 w-4 animate-spin" />}
              登录书房
            </button>
          </form>
        )}
      </div>
    </div>
  )
}
