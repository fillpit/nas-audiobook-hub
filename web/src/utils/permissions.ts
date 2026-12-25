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
  'bg-sh-accent-soft text-sh-accent-text border-sh-accent-border',
  'bg-sh-info-soft text-sh-info-text border-sh-info-border',
  'bg-sh-success-soft text-sh-success-text border-sh-success-border',
  'bg-violet-500/15 text-[light-dark(#6d28d9,#c4b5fd)] border-violet-500/30',
  'bg-sh-danger-soft text-sh-danger-text border-sh-danger-border',
  'bg-cyan-500/15 text-[light-dark(#0e7490,#67e8f9)] border-cyan-500/30',
]

export function avatarColorClass(seed: string): string {
  let hash = 0
  for (let i = 0; i < seed.length; i++) {
    hash = (hash * 31 + seed.charCodeAt(i)) >>> 0
  }
  return AVATAR_PALETTES[hash % AVATAR_PALETTES.length]
}
