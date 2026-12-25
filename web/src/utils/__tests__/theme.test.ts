import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  COLOR_SCHEME_STORAGE_KEY,
  DARK_THEME_COLOR,
  LIGHT_THEME_COLOR,
  applyColorScheme,
  metaContentForPreference,
  normalizeColorSchemePreference,
  readStoredPreference,
  resolveEffectiveScheme,
  writeStoredPreference,
} from '../theme'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('theme helpers', () => {
  it('normalizes unknown values to system', () => {
    expect(normalizeColorSchemePreference('light')).toBe('light')
    expect(normalizeColorSchemePreference('dark')).toBe('dark')
    expect(normalizeColorSchemePreference('system')).toBe('system')
    expect(normalizeColorSchemePreference(null)).toBe('system')
    expect(normalizeColorSchemePreference('sepia')).toBe('system')
  })

  it('resolves effective scheme and meta content', () => {
    expect(resolveEffectiveScheme('system', true)).toBe('dark')
    expect(resolveEffectiveScheme('system', false)).toBe('light')
    expect(resolveEffectiveScheme('light', true)).toBe('light')
    expect(resolveEffectiveScheme('dark', false)).toBe('dark')

    expect(metaContentForPreference('system')).toBe('light dark')
    expect(metaContentForPreference('light')).toBe('light')
    expect(metaContentForPreference('dark')).toBe('dark')
  })

  it('reads and writes preference safely and removes key on system', () => {
    const map = new Map<string, string>()
    const storage = {
      getItem: (k: string) => map.get(k) ?? null,
      setItem: (k: string, v: string) => {
        map.set(k, v)
      },
      removeItem: (k: string) => {
        map.delete(k)
      },
    }

    expect(readStoredPreference(storage)).toBe('system')
    writeStoredPreference('light', storage)
    expect(map.get(COLOR_SCHEME_STORAGE_KEY)).toBe('light')
    expect(readStoredPreference(storage)).toBe('light')

    writeStoredPreference('system', storage)
    expect(map.has(COLOR_SCHEME_STORAGE_KEY)).toBe(false)
    expect(readStoredPreference(storage)).toBe('system')

    const broken = {
      getItem: () => {
        throw new Error('blocked')
      },
      setItem: () => {
        throw new Error('blocked')
      },
      removeItem: () => {
        throw new Error('blocked')
      },
    }
    expect(readStoredPreference(broken)).toBe('system')
    expect(() => writeStoredPreference('dark', broken)).not.toThrow()
  })

  it('applies meta color-scheme and theme-color', () => {
    const schemeMeta = { content: '' }
    const themeMeta = { content: '' }
    vi.stubGlobal('document', {
      querySelector: (selector: string) => {
        if (selector === 'meta[name="color-scheme"]') return schemeMeta
        if (selector === 'meta[name="theme-color"]') return themeMeta
        return null
      },
    })

    expect(applyColorScheme('light', true)).toBe('light')
    expect(schemeMeta.content).toBe('light')
    expect(themeMeta.content).toBe(LIGHT_THEME_COLOR)

    expect(applyColorScheme('system', true)).toBe('dark')
    expect(schemeMeta.content).toBe('light dark')
    expect(themeMeta.content).toBe(DARK_THEME_COLOR)
  })
})
