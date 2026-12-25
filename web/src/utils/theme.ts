import { useCallback, useEffect, useState } from 'react'

export type ColorSchemePreference = 'system' | 'light' | 'dark'
export type ResolvedColorScheme = 'light' | 'dark'

export const COLOR_SCHEME_STORAGE_KEY = 'storyhub_color_scheme'
export const LIGHT_THEME_COLOR = '#f6f5f2'
export const DARK_THEME_COLOR = '#0b0d12'

const THEME_CHANGE_EVENT = 'sh:color-scheme-change'

export function normalizeColorSchemePreference(raw: string | null | undefined): ColorSchemePreference {
  if (raw === 'light' || raw === 'dark') return raw
  return 'system'
}

export function resolveEffectiveScheme(
  preference: ColorSchemePreference,
  systemPrefersDark: boolean,
): ResolvedColorScheme {
  if (preference === 'light' || preference === 'dark') return preference
  return systemPrefersDark ? 'dark' : 'light'
}

export function metaContentForPreference(
  preference: ColorSchemePreference,
): 'light dark' | 'light' | 'dark' {
  if (preference === 'light' || preference === 'dark') return preference
  return 'light dark'
}

function getSafeLocalStorage(): Storage | null {
  try {
    if (typeof window !== 'undefined' && window.localStorage) {
      return window.localStorage
    }
  } catch {
    // ignore storage access errors
  }
  return null
}

export function readStoredPreference(
  storage?: Pick<Storage, 'getItem'> | null,
): ColorSchemePreference {
  const target = storage === undefined ? getSafeLocalStorage() : storage
  if (!target) return 'system'
  try {
    return normalizeColorSchemePreference(target.getItem(COLOR_SCHEME_STORAGE_KEY))
  } catch {
    return 'system'
  }
}

export function writeStoredPreference(
  preference: ColorSchemePreference,
  storage?: Pick<Storage, 'setItem' | 'removeItem'> | null,
): void {
  const target = storage === undefined ? getSafeLocalStorage() : storage
  if (!target) return
  try {
    if (preference === 'system') {
      target.removeItem(COLOR_SCHEME_STORAGE_KEY)
    } else {
      target.setItem(COLOR_SCHEME_STORAGE_KEY, preference)
    }
  } catch {
    // ignore storage errors
  }
}

function readSystemPrefersDark(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return true
  }
  return window.matchMedia('(prefers-color-scheme: dark)').matches
}

export function applyColorScheme(
  preference: ColorSchemePreference,
  systemPrefersDark?: boolean,
): ResolvedColorScheme {
  const prefersDark = systemPrefersDark ?? readSystemPrefersDark()
  const resolved = resolveEffectiveScheme(preference, prefersDark)

  if (typeof document !== 'undefined') {
    const schemeMeta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]')
    if (schemeMeta) {
      schemeMeta.content = metaContentForPreference(preference)
    }
    const themeMeta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
    if (themeMeta) {
      themeMeta.content = resolved === 'dark' ? DARK_THEME_COLOR : LIGHT_THEME_COLOR
    }
  }

  return resolved
}

export function setColorSchemePreference(preference: ColorSchemePreference): ResolvedColorScheme {
  writeStoredPreference(preference)
  const resolved = applyColorScheme(preference)
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent<ColorSchemePreference>(THEME_CHANGE_EVENT, { detail: preference }))
  }
  return resolved
}

export function useColorScheme(): {
  preference: ColorSchemePreference
  systemScheme: ResolvedColorScheme
  resolvedScheme: ResolvedColorScheme
  setPreference: (next: ColorSchemePreference) => void
} {
  const [preference, setPreferenceState] = useState<ColorSchemePreference>(() => readStoredPreference())
  const [systemPrefersDark, setSystemPrefersDark] = useState<boolean>(() => readSystemPrefersDark())

  useEffect(() => {
    applyColorScheme(preference, systemPrefersDark)
  }, [preference, systemPrefersDark])

  useEffect(() => {
    if (typeof window === 'undefined') return

    const onCustomChange = (event: Event) => {
      const detail = (event as CustomEvent<ColorSchemePreference>).detail
      setPreferenceState(normalizeColorSchemePreference(detail))
    }
    const onStorage = (event: StorageEvent) => {
      if (event.key === COLOR_SCHEME_STORAGE_KEY || event.key === null) {
        setPreferenceState(readStoredPreference())
      }
    }

    window.addEventListener(THEME_CHANGE_EVENT, onCustomChange)
    window.addEventListener('storage', onStorage)

    let mq: MediaQueryList | null = null
    const onSystemChange = (event: MediaQueryListEvent) => {
      setSystemPrefersDark(event.matches)
    }
    if (typeof window.matchMedia === 'function') {
      mq = window.matchMedia('(prefers-color-scheme: dark)')
      if (typeof mq.addEventListener === 'function') {
        mq.addEventListener('change', onSystemChange)
      }
    }

    return () => {
      window.removeEventListener(THEME_CHANGE_EVENT, onCustomChange)
      window.removeEventListener('storage', onStorage)
      if (mq && typeof mq.removeEventListener === 'function') {
        mq.removeEventListener('change', onSystemChange)
      }
    }
  }, [])

  const setPreference = useCallback((next: ColorSchemePreference) => {
    setPreferenceState(next)
    setColorSchemePreference(next)
  }, [])

  const systemScheme: ResolvedColorScheme = systemPrefersDark ? 'dark' : 'light'
  const resolvedScheme = resolveEffectiveScheme(preference, systemPrefersDark)
  return { preference, systemScheme, resolvedScheme, setPreference }
}
