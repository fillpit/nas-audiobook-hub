import { create } from 'zustand'
import { api, getToken, setToken, type User } from '../api/client'
import { playbackEngine } from '../playback'

interface AuthState {
  user: User | null
  loading: boolean
  checked: boolean
  init: () => Promise<void>
  checkAuth: () => Promise<void>
  refreshUser: () => Promise<void>
  setUser: (user: User | null) => void
  login: (username: string, password: string) => Promise<void>
  logout: () => void
}

export const useAuthStore = create<AuthState>((set, get) => ({
  user: null,
  loading: false,
  checked: false,

  init: async () => {
    const tok = getToken()
    if (!tok) {
      set({ user: null, checked: true })
      return
    }
    set({ loading: true })
    try {
      const res = await api.me()
      set({ user: res.user, checked: true, loading: false })
    } catch {
      setToken('')
      set({ user: null, checked: true, loading: false })
    }
  },

  checkAuth: async () => get().init(),

  refreshUser: async () => {
    const tok = getToken()
    if (!tok) return
    const res = await api.me()
    set({ user: res.user, checked: true })
  },

  setUser: (user: User | null) => set({ user }),

  login: async (username: string, password: string) => {
    const res = await api.login(username, password)
    setToken(res.token)
    set({ user: res.user, checked: true })
  },

  logout: () => {
    playbackEngine.reset()
    setToken('')
    set({ user: null, checked: true })
  },
}))
