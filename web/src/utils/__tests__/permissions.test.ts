import { describe, expect, it } from 'vitest'
import type { User } from '../../api/types'
import {
  canAccessAudiobooks,
  canAccessPodcasts,
  canManagePodcasts,
  canUseAI,
  defaultUserPolicy,
  userDisplayLabel,
} from '../permissions'

function makeUser(overrides: Partial<User>): User {
  return {
    id: 'u-1',
    username: 'alice',
    isAdmin: false,
    createdAt: 1700000000,
    ...overrides,
  }
}

describe('permissions helpers', () => {
  it('grants all effective permissions to admins regardless of policy', () => {
    const admin = makeUser({
      isAdmin: true,
      policy: {
        allowAudiobooks: false,
        allowPodcasts: false,
        allowManagePodcast: false,
        allowAI: false,
        hideFromLogin: true,
      },
    })
    expect(canAccessAudiobooks(admin)).toBe(true)
    expect(canAccessPodcasts(admin)).toBe(true)
    expect(canManagePodcasts(admin)).toBe(true)
    expect(canUseAI(admin)).toBe(true)
  })

  it('denies podcast manage & AI when podcast access is disabled', () => {
    const u = makeUser({
      policy: {
        allowAudiobooks: true,
        allowPodcasts: false,
        allowManagePodcast: true,
        allowAI: true,
        hideFromLogin: false,
      },
    })
    expect(canAccessAudiobooks(u)).toBe(true)
    expect(canAccessPodcasts(u)).toBe(false)
    expect(canManagePodcasts(u)).toBe(false)
    expect(canUseAI(u)).toBe(false)
  })

  it('honors granular regular-user policy flags', () => {
    const u = makeUser({
      policy: {
        allowAudiobooks: false,
        allowPodcasts: true,
        allowManagePodcast: true,
        allowAI: false,
        hideFromLogin: false,
      },
    })
    expect(canAccessAudiobooks(u)).toBe(false)
    expect(canAccessPodcasts(u)).toBe(true)
    expect(canManagePodcasts(u)).toBe(true)
    expect(canUseAI(u)).toBe(false)
  })

  it('falls back cleanly when legacy user payload omits policy', () => {
    const legacy = makeUser({ policy: undefined })
    expect(canAccessAudiobooks(legacy)).toBe(true)
    expect(canAccessPodcasts(legacy)).toBe(true)
    expect(canManagePodcasts(legacy)).toBe(false)
    expect(canUseAI(legacy)).toBe(false)
  })

  it('provides expected defaults and display label fallback', () => {
    expect(defaultUserPolicy(false)).toEqual({
      allowAudiobooks: true,
      allowPodcasts: true,
      allowManagePodcast: false,
      allowAI: false,
      hideFromLogin: false,
    })
    expect(userDisplayLabel({ username: 'bob', displayName: '  ' })).toBe('bob')
    expect(userDisplayLabel({ username: 'bob', displayName: '爸爸' })).toBe('爸爸')
  })
})
