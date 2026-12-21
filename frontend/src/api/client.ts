/**
 * Single fetch entry point for the generated API client (orval mutator).
 * - injects the bearer access token
 * - parses the standard error envelope into ApiError
 * - performs exactly one transparent refresh-token retry on 401
 * Access token lives in memory only; the refresh token stays in its
 * HttpOnly cookie, so a full page load re-authenticates via /auth/refresh.
 */

export interface ErrorDetailDTO {
  loc?: string[]
  msg: string
  type?: string
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly requestId: string
  readonly details: ErrorDetailDTO[]

  constructor(status: number, body: { code?: string; message?: string; request_id?: string; details?: ErrorDetailDTO[] }) {
    super(body.message ?? 'Request failed')
    this.name = 'ApiError'
    this.status = status
    this.code = body.code ?? 'unknown'
    this.requestId = body.request_id ?? ''
    this.details = body.details ?? []
  }
}

let accessToken: string | null = null

export function setAccessToken(token: string | null): void {
  accessToken = token
}

export function getAccessToken(): string | null {
  return accessToken
}

export function clearAccessToken(): void {
  accessToken = null
}

interface RetryState {
  refreshing: Promise<boolean> | null
}

const retryState: RetryState = { refreshing: null }

async function tryRefresh(): Promise<boolean> {
  const res = await fetch('/api/auth/refresh', { method: 'POST' })
  if (!res.ok) return false
  const body = (await res.json()) as { access_token: string }
  accessToken = body.access_token
  return true
}

export const apiFetch = async <T>(url: string, options: RequestInit = {}): Promise<T> => {
  const doFetch = async (): Promise<Response> => {
    const headers = new Headers(options.headers)
    if (accessToken) headers.set('Authorization', `Bearer ${accessToken}`)
    if (options.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
    return fetch(url, { ...options, headers })
  }

  let res = await doFetch()

  // One transparent refresh+retry on 401, never for the refresh call itself.
  if (res.status === 401 && !url.includes('/auth/refresh')) {
    retryState.refreshing ??= tryRefresh().finally(() => (retryState.refreshing = null))
    const refreshed = await retryState.refreshing
    if (refreshed) {
      res = await doFetch()
    }
  }

  if (!res.ok) {
    let body: Record<string, unknown> = {}
    try {
      body = (await res.json()) as Record<string, unknown>
    } catch {
      // non-JSON error (proxy, network) — keep empty envelope
    }
    throw new ApiError(res.status, body)
  }

  // Orval's fetch client models every response as {data, status, headers};
  // the mutator must produce the same shape so generated call sites can
  // narrow on status. Non-2xx never reach here (thrown as ApiError above).
  if (res.status === 204) {
    return { data: undefined, status: 204, headers: res.headers } as T
  }
  const data = (await res.json()) as unknown
  return { data, status: res.status, headers: res.headers } as T
}
