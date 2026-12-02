import { useState, type FormEvent } from 'react'
import { Headphones, Loader2, Lock, User } from 'lucide-react'
import { useAuthStore } from '../stores/useAuthStore'

export function LoginPage() {
  const login = useAuthStore((s) => s.login)
  const [username, setUsername] = useState('admin')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    setSubmitting(true)
    try {
      await login(username.trim(), password)
    } catch (err) {
      setError(err instanceof Error ? err.message : '登录失败')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="min-h-screen w-full flex items-center justify-center bg-[#0b0d12] sh-ambient-bg px-4">
      <div className="w-full max-w-md rounded-2xl border border-white/10 bg-[#141923]/90 p-8 shadow-2xl backdrop-blur">
        <div className="flex items-center gap-3 mb-6">
          <div className="flex h-12 w-12 items-center justify-center rounded-xl bg-amber-500/15 border border-amber-400/30 text-amber-400">
            <Headphones className="w-6 h-6" />
          </div>
          <div>
            <h1 className="text-xl font-bold tracking-tight text-white">StoryHub</h1>
            <p className="text-xs text-slate-400">NAS 有声书自动整理与听书中心</p>
          </div>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-300 mb-1.5">用户名</label>
            <div className="relative">
              <User className="w-4 h-4 text-slate-500 absolute left-3.5 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                required
                autoFocus
                className="w-full rounded-xl border border-white/10 bg-black/30 pl-10 pr-4 py-2.5 text-sm text-white placeholder:text-slate-500 focus:border-amber-400"
                placeholder="admin"
              />
            </div>
          </div>

          <div>
            <label className="block text-xs font-medium text-slate-300 mb-1.5">密码</label>
            <div className="relative">
              <Lock className="w-4 h-4 text-slate-500 absolute left-3.5 top-1/2 -translate-y-1/2" />
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                className="w-full rounded-xl border border-white/10 bg-black/30 pl-10 pr-4 py-2.5 text-sm text-white placeholder:text-slate-500 focus:border-amber-400"
                placeholder="默认 admin123"
              />
            </div>
          </div>

          {error && (
            <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-300">
              {error}
            </div>
          )}

          <button
            type="submit"
            disabled={submitting}
            className="w-full flex items-center justify-center gap-2 rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-60 text-slate-950 font-semibold py-2.5 text-sm transition cursor-pointer"
          >
            {submitting && <Loader2 className="w-4 h-4 animate-spin" />}
            登录书房
          </button>
        </form>
      </div>
    </div>
  )
}
