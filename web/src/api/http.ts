const TOKEN_KEY = 'storyhub_token'
const WEB_DEVICE_ID_KEY = 'storyhub_web_device_id'

let fallbackWebDeviceId = ''

export function getWebDeviceId(): string {
  try {
    const existing = sessionStorage.getItem(WEB_DEVICE_ID_KEY)
    if (existing) return existing
    const rand =
      typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
        ? crypto.randomUUID()
        : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
    const created = `web-${rand}`
    sessionStorage.setItem(WEB_DEVICE_ID_KEY, created)
    return created
  } catch {
    if (!fallbackWebDeviceId) {
      fallbackWebDeviceId = `web-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`
    }
    return fallbackWebDeviceId
  }
}

export function getToken(): string {
  return localStorage.getItem(TOKEN_KEY) || ''
}

export function setToken(token: string) {
  if (token) {
    localStorage.setItem(TOKEN_KEY, token)
  } else {
    localStorage.removeItem(TOKEN_KEY)
  }
}

export function buildQuery(params: Record<string, string | number | undefined>): string {
  const sp = new URLSearchParams()
  Object.entries(params).forEach(([k, v]) => {
    if (v !== undefined && v !== '') sp.set(k, String(v))
  })
  return sp.toString()
}

export interface HttpClientDeps {
  fetchFn?: typeof fetch
  getToken?: () => string
  setToken?: (token: string) => void
  onUnauthorized?: () => void
  baseUrl?: string
}

export function createHttpClient(deps: HttpClientDeps = {}) {
  const fetchFn = deps.fetchFn ?? ((input: RequestInfo | URL, init?: RequestInit) => fetch(input, init))
  const readToken = deps.getToken ?? getToken
  const writeToken = deps.setToken ?? setToken
  const baseUrl = deps.baseUrl ?? '/api/v1'
  const onUnauthorized =
    deps.onUnauthorized ??
    (() => {
      if (typeof window !== 'undefined') {
        window.dispatchEvent(new CustomEvent('storyhub:unauthorized'))
      }
    })

  async function request<T>(path: string, init?: RequestInit): Promise<T> {
    const headers = new Headers(init?.headers || {})
    const tok = readToken()
    if (tok && !headers.has('Authorization')) {
      headers.set('Authorization', `Bearer ${tok}`)
    }
    if (init?.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
      headers.set('Content-Type', 'application/json')
    }

    const res = await fetchFn(`${baseUrl}${path}`, { ...init, headers })
    if (res.status === 401) {
      writeToken('')
      onUnauthorized()
    }
    const data = await res.json().catch(() => ({}))
    if (!res.ok) {
      throw new Error(data?.error || `请求失败 (${res.status})`)
    }
    return data as T
  }

  function sendKeepalive(path: string, body: unknown): void {
    const tok = readToken()
    if (!tok) return
    void fetchFn(`${baseUrl}${path}`, {
      method: 'PUT',
      keepalive: true,
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${tok}`,
      },
      body: JSON.stringify(body),
    }).catch(() => {})
  }

  return { request, sendKeepalive }
}

const defaultHttp = createHttpClient()

export const request = defaultHttp.request
export const sendKeepalive = defaultHttp.sendKeepalive
