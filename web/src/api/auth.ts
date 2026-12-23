import { request } from './http'
import type { PublicUser, User } from './types'

export const authApi = {
  publicUsers: () =>
    request<{ enabled: boolean; users: PublicUser[] }>('/auth/public-users'),
  login: (username: string, password: string) =>
    request<{ token: string; user: User }>('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  me: () => request<{ user: User }>('/auth/me'),
  updateProfile: (displayName: string) =>
    request<{ user: User }>('/auth/profile', {
      method: 'PUT',
      body: JSON.stringify({ displayName }),
    }),
  changePassword: (oldPassword: string, newPassword: string) =>
    request<{ ok: boolean; token?: string }>('/auth/password', {
      method: 'POST',
      body: JSON.stringify({ oldPassword, newPassword }),
    }),
}
