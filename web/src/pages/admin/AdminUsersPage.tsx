import { useEffect, useState, type FormEvent } from 'react'
import {
  Ban,
  CheckCircle2,
  Edit3,
  EyeOff,
  KeyRound,
  Loader2,
  LogOut,
  Plus,
  Shield,
  Trash2,
  Users,
  X,
} from 'lucide-react'
import { api, setToken, type User, type UserPolicy } from '../../api/client'
import { useAuthStore } from '../../stores/useAuthStore'
import { avatarColorClass, defaultUserPolicy, userDisplayLabel } from '../../utils/permissions'

function formatRelativeTime(unixSec?: number): string {
  if (!unixSec || unixSec <= 0) return '从未'
  const diff = Math.floor(Date.now() / 1000) - unixSec
  if (diff < 60) return '刚刚'
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`
  const d = new Date(unixSec * 1000)
  return `${d.getFullYear()}/${String(d.getMonth() + 1).padStart(2, '0')}/${String(d.getDate()).padStart(2, '0')}`
}

interface PolicySwitchProps {
  label: string
  desc: string
  checked: boolean
  disabled?: boolean
  onChange: (checked: boolean) => void
}

function PolicySwitch({ label, desc, checked, disabled, onChange }: PolicySwitchProps) {
  return (
    <label
      className={`flex items-start gap-2.5 rounded-xl border p-3 transition ${
        disabled
          ? 'cursor-not-allowed border-sh-border-subtle bg-sh-recessed opacity-60'
          : 'cursor-pointer border-sh-border bg-sh-recessed hover:border-sh-border-strong'
      }`}
    >
      <input
        type="checkbox"
        checked={checked}
        disabled={disabled}
        onChange={(e) => onChange(e.target.checked)}
        className="mt-0.5 accent-amber-500"
      />
      <div className="min-w-0 flex-1">
        <div className="text-xs font-medium text-sh-heading">{label}</div>
        <div className="mt-0.5 text-[11px] text-sh-secondary">{desc}</div>
      </div>
    </label>
  )
}

export function AdminUsersPage() {
  const currentUser = useAuthStore((s) => s.user)
  const setCurrentUser = useAuthStore((s) => s.setUser)

  const [users, setUsers] = useState<User[]>([])
  const [loading, setLoading] = useState(true)
  const [err, setErr] = useState('')
  const [msg, setMsg] = useState('')

  // Create / Edit modal state
  const [editing, setEditing] = useState<User | null>(null)
  const [showCreate, setShowCreate] = useState(false)
  const [formUsername, setFormUsername] = useState('')
  const [formDisplayName, setFormDisplayName] = useState('')
  const [formPassword, setFormPassword] = useState('')
  const [formIsAdmin, setFormIsAdmin] = useState(false)
  const [formIsDisabled, setFormIsDisabled] = useState(false)
  const [formPolicy, setFormPolicy] = useState<UserPolicy>(defaultUserPolicy(false))
  const [formSaving, setFormSaving] = useState(false)
  const [formErr, setFormErr] = useState('')

  // Reset password modal state
  const [resetTarget, setResetTarget] = useState<User | null>(null)
  const [resetPass, setResetPass] = useState('')
  const [resetSaving, setResetSaving] = useState(false)
  const [resetErr, setResetErr] = useState('')

  const loadUsers = async () => {
    setLoading(true)
    setErr('')
    try {
      const res = await api.listUsers()
      setUsers(res.items || [])
    } catch (e) {
      setErr(e instanceof Error ? e.message : '加载用户列表失败')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void loadUsers()
  }, [])

  const openCreateModal = () => {
    setEditing(null)
    setShowCreate(true)
    setFormUsername('')
    setFormDisplayName('')
    setFormPassword('')
    setFormIsAdmin(false)
    setFormIsDisabled(false)
    setFormPolicy(defaultUserPolicy(false))
    setFormErr('')
  }

  const openEditModal = (u: User) => {
    setShowCreate(false)
    setEditing(u)
    setFormUsername(u.username)
    setFormDisplayName(u.displayName || u.username)
    setFormPassword('')
    setFormIsAdmin(u.isAdmin)
    setFormIsDisabled(Boolean(u.isDisabled))
    setFormPolicy(u.policy ? { ...u.policy } : defaultUserPolicy(u.isAdmin))
    setFormErr('')
  }

  const closeFormModal = () => {
    setShowCreate(false)
    setEditing(null)
    setFormErr('')
  }

  const handleSubmitForm = async (e: FormEvent) => {
    e.preventDefault()
    setFormSaving(true)
    setFormErr('')
    setMsg('')
    try {
      if (showCreate) {
        await api.createUser({
          username: formUsername.trim(),
          displayName: formDisplayName.trim(),
          password: formPassword,
          isAdmin: formIsAdmin,
          isDisabled: formIsDisabled,
          policy: formPolicy,
        })
        setMsg(`已创建用户 @${formUsername.trim()}`)
      } else if (editing) {
        const res = await api.updateUser(editing.id, {
          displayName: formDisplayName.trim(),
          isAdmin: formIsAdmin,
          isDisabled: formIsDisabled,
          policy: formPolicy,
        })
        if (currentUser && res.user.id === currentUser.id) {
          setCurrentUser(res.user)
        }
        setMsg(`已更新用户 @${res.user.username}`)
      }
      closeFormModal()
      await loadUsers()
    } catch (e2) {
      setFormErr(e2 instanceof Error ? e2.message : '操作失败')
    } finally {
      setFormSaving(false)
    }
  }

  const handleToggleDisabled = async (u: User) => {
    setErr('')
    setMsg('')
    try {
      const nextDisabled = !u.isDisabled
      await api.updateUser(u.id, { isDisabled: nextDisabled })
      setMsg(nextDisabled ? `已禁用 @${u.username}，旧会话已失效` : `已重新启用 @${u.username}`)
      await loadUsers()
    } catch (e) {
      setErr(e instanceof Error ? e.message : '操作失败')
    }
  }

  const handleRevoke = async (u: User) => {
    if (!window.confirm(`确定强制下线 @${u.username} 的所有已登录设备吗？`)) return
    setErr('')
    setMsg('')
    try {
      await api.revokeUserTokens(u.id)
      setMsg(`已强制下线 @${u.username} 的所有会话`)
      await loadUsers()
    } catch (e) {
      setErr(e instanceof Error ? e.message : '操作失败')
    }
  }

  const handleDelete = async (u: User) => {
    if (
      !window.confirm(
        `确定删除用户 @${u.username} 吗？\n删除后将同时清理该用户的收听进度、已听集数和书签记录，且无法恢复。`,
      )
    ) {
      return
    }
    setErr('')
    setMsg('')
    try {
      await api.deleteUser(u.id)
      setMsg(`已删除用户 @${u.username}`)
      await loadUsers()
    } catch (e) {
      setErr(e instanceof Error ? e.message : '删除失败')
    }
  }

  const handleResetPassword = async (e: FormEvent) => {
    e.preventDefault()
    if (!resetTarget) return
    setResetSaving(true)
    setResetErr('')
    try {
      const res = await api.resetUserPassword(resetTarget.id, resetPass)
      if (res.token && currentUser && resetTarget.id === currentUser.id) {
        setToken(res.token)
      }
      setMsg(`已重置 @${resetTarget.username} 的密码并使旧会话失效`)
      setResetTarget(null)
      setResetPass('')
    } catch (e2) {
      setResetErr(e2 instanceof Error ? e2.message : '重置密码失败')
    } finally {
      setResetSaving(false)
    }
  }

  const isEditingSelf = Boolean(editing && currentUser && editing.id === currentUser.id)

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-2 text-xl font-bold text-sh-heading">
            <Users className="h-5 w-5 text-sh-accent" />
            <span>用户管理</span>
          </h2>
          <p className="mt-1 text-xs text-sh-secondary">
            参考 Emby 多成员策略：共享有声书与播客媒体库，按成员隔离收听进度、书签与功能权限
          </p>
        </div>

        <button
          type="button"
          onClick={openCreateModal}
          className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 text-xs font-semibold text-sh-on-accent hover:bg-sh-accent-hover"
        >
          <Plus className="h-4 w-4" />
          <span>添加用户</span>
        </button>
      </div>

      {msg && (
        <div className="rounded-xl border border-sh-success-border bg-sh-success-soft px-4 py-2.5 text-xs text-sh-success-text">
          {msg}
        </div>
      )}
      {err && (
        <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-4 py-2.5 text-xs text-sh-danger-text">
          {err}
        </div>
      )}

      {loading ? (
        <div className="py-12 text-center text-xs text-sh-tertiary">正在加载用户列表...</div>
      ) : (
        <div className="grid grid-cols-1 gap-3">
          {users.map((u) => {
            const label = userDisplayLabel(u)
            const isSelf = currentUser?.id === u.id
            const policy = u.policy || defaultUserPolicy(u.isAdmin)
            return (
              <div
                key={u.id}
                className={`flex flex-col gap-4 rounded-2xl border p-4 sm:flex-row sm:items-center sm:justify-between ${
                  u.isDisabled
                    ? 'border-sh-danger-border bg-sh-surface-soft opacity-75'
                    : 'border-sh-border bg-sh-surface'
                }`}
              >
                <div className="flex min-w-0 items-start gap-3.5">
                  <div
                    className={`flex h-11 w-11 shrink-0 items-center justify-center rounded-xl border text-base font-bold ${avatarColorClass(u.username)}`}
                  >
                    {label.slice(0, 1).toUpperCase()}
                  </div>

                  <div className="min-w-0 flex-1 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="truncate text-sm font-semibold text-sh-heading">{label}</span>
                      <span className="text-xs text-sh-secondary">@{u.username}</span>
                      {u.isAdmin ? (
                        <span className="inline-flex items-center gap-1 rounded-md bg-sh-accent-soft px-1.5 py-0.5 text-[10px] font-medium text-sh-accent-text">
                          <Shield className="h-3 w-3" />
                          管理员
                        </span>
                      ) : (
                        <span className="rounded-md bg-sh-tint px-1.5 py-0.5 text-[10px] text-sh-fg">
                          普通成员
                        </span>
                      )}
                      {isSelf && (
                        <span className="rounded-md bg-sh-info-soft px-1.5 py-0.5 text-[10px] text-sh-info-text">
                          当前账号
                        </span>
                      )}
                      {u.isDisabled && (
                        <span className="rounded-md bg-sh-danger-soft px-1.5 py-0.5 text-[10px] text-sh-danger-text">
                          已禁用
                        </span>
                      )}
                      {policy.hideFromLogin && (
                        <span className="inline-flex items-center gap-1 rounded-md bg-sh-tint px-1.5 py-0.5 text-[10px] text-sh-secondary">
                          <EyeOff className="h-3 w-3" />
                          登录页隐藏
                        </span>
                      )}
                    </div>

                    <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                      <span
                        className={`rounded-md px-2 py-0.5 ${
                          u.isAdmin || policy.allowAudiobooks
                            ? 'bg-emerald-500/12 text-sh-success-text'
                            : 'bg-sh-tint text-sh-tertiary line-through'
                        }`}
                      >
                        有声书
                      </span>
                      <span
                        className={`rounded-md px-2 py-0.5 ${
                          u.isAdmin || policy.allowPodcasts
                            ? 'bg-emerald-500/12 text-sh-success-text'
                            : 'bg-sh-tint text-sh-tertiary line-through'
                        }`}
                      >
                        播客
                      </span>
                      <span
                        className={`rounded-md px-2 py-0.5 ${
                          u.isAdmin || (policy.allowPodcasts && policy.allowManagePodcast)
                            ? 'bg-sky-500/12 text-sh-info-text'
                            : 'bg-sh-tint text-sh-tertiary line-through'
                        }`}
                      >
                        播客管理
                      </span>
                      <span
                        className={`rounded-md px-2 py-0.5 ${
                          u.isAdmin || (policy.allowPodcasts && policy.allowAI)
                            ? 'bg-violet-500/12 text-violet-300'
                            : 'bg-sh-tint text-sh-tertiary line-through'
                        }`}
                      >
                        AI 转写总结
                      </span>
                    </div>

                    <div className="flex flex-wrap gap-x-4 gap-y-0.5 text-[11px] text-sh-tertiary">
                      <span>最近登录：{formatRelativeTime(u.lastLoginAt)}</span>
                      <span>最近活跃：{formatRelativeTime(u.lastActiveAt)}</span>
                    </div>
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-1.5 text-xs sm:shrink-0">
                  <button
                    type="button"
                    onClick={() => openEditModal(u)}
                    className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-fg hover:bg-sh-tint-hover"
                  >
                    <Edit3 className="h-3.5 w-3.5" />
                    <span>编辑</span>
                  </button>

                  <button
                    type="button"
                    onClick={() => {
                      setResetTarget(u)
                      setResetPass('')
                      setResetErr('')
                    }}
                    className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-fg hover:bg-sh-tint-hover"
                  >
                    <KeyRound className="h-3.5 w-3.5" />
                    <span>改密</span>
                  </button>

                  {!isSelf && (
                    <>
                      <button
                        type="button"
                        onClick={() => void handleToggleDisabled(u)}
                        className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-fg hover:bg-sh-tint-hover"
                      >
                        {u.isDisabled ? (
                          <>
                            <CheckCircle2 className="h-3.5 w-3.5 text-sh-success-text" />
                            <span>启用</span>
                          </>
                        ) : (
                          <>
                            <Ban className="h-3.5 w-3.5 text-sh-accent" />
                            <span>禁用</span>
                          </>
                        )}
                      </button>

                      <button
                        type="button"
                        onClick={() => void handleRevoke(u)}
                        title="强制下线该用户所有设备"
                        className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-fg hover:bg-sh-tint-hover"
                      >
                        <LogOut className="h-3.5 w-3.5" />
                        <span>下线</span>
                      </button>

                      <button
                        type="button"
                        onClick={() => void handleDelete(u)}
                        title="删除用户"
                        className="flex cursor-pointer items-center gap-1 rounded-xl border border-sh-border bg-sh-tint px-2.5 py-1.5 text-sh-secondary hover:border-sh-danger-border hover:text-sh-danger-text"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </>
                  )}
                </div>
              </div>
            )
          })}
        </div>
      )}

      {/* Create / Edit Modal */}
      {(showCreate || editing) && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4 backdrop-blur-xs">
          <form
            onSubmit={handleSubmitForm}
            className="max-h-[90vh] w-full max-w-lg overflow-y-auto rounded-2xl border border-sh-border bg-sh-surface shadow-2xl"
          >
            <div className="flex items-center justify-between border-b border-sh-border px-5 py-4">
              <div className="text-sm font-semibold text-sh-heading">
                {showCreate ? '添加家庭成员' : `编辑用户 · @${editing?.username}`}
              </div>
              <button
                type="button"
                onClick={closeFormModal}
                className="cursor-pointer rounded-lg p-1.5 text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="space-y-4 p-5 text-xs">
              {showCreate && (
                <label className="block">
                  <span className="mb-1 block text-sh-fg">用户名（登录用，2-32 位字母数字 . _ -）</span>
                  <input
                    type="text"
                    value={formUsername}
                    onChange={(e) => setFormUsername(e.target.value)}
                    required
                    placeholder="例如 alice"
                    className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                  />
                </label>
              )}

              <label className="block">
                <span className="mb-1 block text-sh-fg">显示名称</span>
                <input
                  type="text"
                  value={formDisplayName}
                  onChange={(e) => setFormDisplayName(e.target.value)}
                  placeholder="例如 小明 / 爸爸"
                  className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                />
              </label>

              {showCreate && (
                <label className="block">
                  <span className="mb-1 block text-sh-fg">初始密码（至少 4 位）</span>
                  <input
                    type="password"
                    value={formPassword}
                    onChange={(e) => setFormPassword(e.target.value)}
                    required
                    placeholder="请输入初始密码"
                    className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
                  />
                </label>
              )}

              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <PolicySwitch
                  label="管理员角色"
                  desc="拥有全部库、系统设置与用户管理权限"
                  checked={formIsAdmin}
                  disabled={isEditingSelf}
                  onChange={(v) => {
                    setFormIsAdmin(v)
                    if (v) {
                      setFormPolicy((prev) => ({
                        ...prev,
                        allowAudiobooks: true,
                        allowPodcasts: true,
                        allowManagePodcast: true,
                        allowAI: true,
                      }))
                    }
                  }}
                />
                <PolicySwitch
                  label="禁用此账号"
                  desc="禁止登录并立即踢出已有会话"
                  checked={formIsDisabled}
                  disabled={isEditingSelf}
                  onChange={setFormIsDisabled}
                />
              </div>

              <div className="space-y-2 border-t border-sh-border pt-3">
                <div className="font-semibold text-sh-fg">
                  访问与功能策略 {formIsAdmin && <span className="text-sh-accent-text">（管理员默认全部开启）</span>}
                </div>
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  <PolicySwitch
                    label="访问有声书库"
                    desc="浏览、播放有声书与维护个人进度"
                    checked={formIsAdmin || formPolicy.allowAudiobooks}
                    disabled={formIsAdmin}
                    onChange={(v) => setFormPolicy((prev) => ({ ...prev, allowAudiobooks: v }))}
                  />
                  <PolicySwitch
                    label="访问播客库"
                    desc="浏览、播放播客与查看已有 AI 笔记"
                    checked={formIsAdmin || formPolicy.allowPodcasts}
                    disabled={formIsAdmin}
                    onChange={(v) => setFormPolicy((prev) => ({ ...prev, allowPodcasts: v }))}
                  />
                  <PolicySwitch
                    label="管理播客订阅与下载"
                    desc="添加/删除订阅、OPML 导入、刷新与下载"
                    checked={formIsAdmin || (formPolicy.allowPodcasts && formPolicy.allowManagePodcast)}
                    disabled={formIsAdmin || !formPolicy.allowPodcasts}
                    onChange={(v) => setFormPolicy((prev) => ({ ...prev, allowManagePodcast: v }))}
                  />
                  <PolicySwitch
                    label="允许使用 AI 转写总结"
                    desc="触发云端 ASR/LLM 转写、翻译与摘要"
                    checked={formIsAdmin || (formPolicy.allowPodcasts && formPolicy.allowAI)}
                    disabled={formIsAdmin || !formPolicy.allowPodcasts}
                    onChange={(v) => setFormPolicy((prev) => ({ ...prev, allowAI: v }))}
                  />
                </div>
                <PolicySwitch
                  label="在登录页头像列表中隐藏"
                  desc="隐藏后仍可通过手动输入用户名和密码登录"
                  checked={formPolicy.hideFromLogin}
                  onChange={(v) => setFormPolicy((prev) => ({ ...prev, hideFromLogin: v }))}
                />
              </div>

              {formErr && (
                <div className="rounded-xl border border-sh-danger-border bg-sh-danger-soft px-3 py-2 text-sh-danger-text">
                  {formErr}
                </div>
              )}

              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={closeFormModal}
                  className="cursor-pointer rounded-xl border border-sh-border bg-sh-tint px-4 py-2 text-sh-fg hover:bg-sh-tint-hover"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={formSaving}
                  className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
                >
                  {formSaving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                  <span>{showCreate ? '创建用户' : '保存更改'}</span>
                </button>
              </div>
            </div>
          </form>
        </div>
      )}

      {/* Reset Password Modal */}
      {resetTarget && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4 backdrop-blur-xs">
          <form
            onSubmit={handleResetPassword}
            className="w-full max-w-sm rounded-2xl border border-sh-border bg-sh-surface shadow-2xl"
          >
            <div className="flex items-center justify-between border-b border-sh-border px-5 py-4">
              <div className="text-sm font-semibold text-sh-heading">
                重置密码 · @{resetTarget.username}
              </div>
              <button
                type="button"
                onClick={() => setResetTarget(null)}
                className="cursor-pointer rounded-lg p-1.5 text-sh-secondary hover:bg-sh-tint-hover hover:text-sh-heading"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="space-y-3 p-5 text-xs">
              <input
                type="password"
                value={resetPass}
                onChange={(e) => setResetPass(e.target.value)}
                required
                autoFocus
                placeholder="新密码（至少 4 位）"
                className="w-full rounded-xl border border-sh-border bg-sh-recessed px-3 py-2 text-sh-heading"
              />
              <div className="text-[11px] text-sh-secondary">
                重置后该用户所有已登录设备的旧令牌将立即失效。
              </div>
              {resetErr && <div className="text-sh-danger-text">{resetErr}</div>}
              <div className="flex justify-end gap-2 pt-1">
                <button
                  type="button"
                  onClick={() => setResetTarget(null)}
                  className="cursor-pointer rounded-xl border border-sh-border bg-sh-tint px-4 py-2 text-sh-fg hover:bg-sh-tint-hover"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={resetSaving}
                  className="flex cursor-pointer items-center gap-1.5 rounded-xl bg-sh-accent px-4 py-2 font-semibold text-sh-on-accent hover:bg-sh-accent-hover disabled:opacity-50"
                >
                  {resetSaving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                  <span>确认重置</span>
                </button>
              </div>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
