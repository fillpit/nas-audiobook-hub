import type { User, UserPolicy } from '../api/types'

export function defaultUserPolicy(isAdmin: boolean): UserPolicy {
  if (isAdmin) {
    return {
      allowAudiobooks: true,
      allowPodcasts: true,
      allowManagePodcast: true,
      allowAI: true,
      hideFromLogin: false,
    }
  }
  return {
    allowAudiobooks: true,
    allowPodcasts: true,
    allowManagePodcast: false,
    allowAI: false,
    hideFromLogin: false,
  }
}

export function canAccessAudiobooks(user: User | null | undefined): boolean {
  if (!user) return false
  if (user.isAdmin) return true
  return user.policy ? user.policy.allowAudiobooks : true
}

export function canAccessPodcasts(user: User | null | undefined): boolean {
  if (!user) return false
  if (user.isAdmin) return true
  return user.policy ? user.policy.allowPodcasts : true
}

export function canManagePodcasts(user: User | null | undefined): boolean {
  if (!user) return false
  if (user.isAdmin) return true
  return Boolean(user.policy && user.policy.allowPodcasts && user.policy.allowManagePodcast)
}

export function canUseAI(user: User | null | undefined): boolean {
  if (!user) return false
  if (user.isAdmin) return true
  return Boolean(user.policy && user.policy.allowPodcasts && user.policy.allowAI)
}

export function userDisplayLabel(user: { displayName?: string; username: string }): string {
  const dn = user.displayName?.trim()
  return dn || user.username
}

const AVATAR_PALETTES = [
  'bg-amber-500/20 text-amber-300 border-amber-400/30',
  'bg-sky-500/20 text-sky-300 border-sky-400/30',
  'bg-emerald-500/20 text-emerald-300 border-emerald-400/30',
  'bg-violet-500/20 text-violet-300 border-violet-400/30',
  'bg-rose-500/20 text-rose-300 border-rose-400/30',
  'bg-cyan-500/20 text-cyan-300 border-cyan-400/30',
]

export function avatarColorClass(seed: string): string {
  let hash = 0
  for (let i = 0; i < seed.length; i++) {
    hash = (hash * 31 + seed.charCodeAt(i)) >>> 0
  }
  return AVATAR_PALETTES[hash % AVATAR_PALETTES.length]
}
