import { ApiError, getAccessToken, setAccessToken } from '@/api/client'
import {
  getAuthMe,
  postAuthChangePassword,
  postAuthLogin,
  postAuthLogout,
  postAuthRefresh,
  postAuthSetup,
} from '@/api/generated/auth/auth'
import type {
  AuthSession,
  ChangePasswordRequest,
  LoginRequest,
  SetupRequest,
} from '@/api/generated/model'
import { useAuthStore } from '@/stores/auth'

/*
 * Auth service layer. Orval wraps each success payload in
 * `{ data, status, headers }` and types the error statuses in the same
 * union, but the mutator (apiFetch) throws ApiError for non-2xx — so at
 * runtime only the success member is ever returned; narrowing on `status`
 * keeps TypeScript honest without dead branches.
 */

/** Email + password login. */
export async function login(input: LoginRequest): Promise<AuthSession> {
  const res = await postAuthLogin(input)
  if (res.status === 200) return res.data
  throw new ApiError(res.status, res.data)
}

/** First-run setup: creates the initial admin and returns a session. */
export async function setup(input: SetupRequest): Promise<AuthSession> {
  const res = await postAuthSetup(input)
  if (res.status === 201) return res.data
  throw new ApiError(res.status, res.data)
}

/** 204 on success (apiFetch resolves to undefined); errors throw ApiError. */
export async function changePassword(input: ChangePasswordRequest): Promise<void> {
  await postAuthChangePassword(input)
}

/** Revoke the current refresh token and clear the cookie. */
export async function logout(): Promise<void> {
  await postAuthLogout()
}

let bootstrapPromise: Promise<void> | null = null

/**
 * Restore the session once per page load: exchange the refresh cookie for
 * an access token, then fetch the current user. Resolves with the store
 * left `authenticated` or `anonymous` — never `loading`.
 * The promise is cached so React StrictMode's double-mount and provider
 * remounts only ever hit /auth/refresh once.
 */
export function bootstrapSession(): Promise<void> {
  bootstrapPromise ??= runBootstrap()
  return bootstrapPromise
}

async function runBootstrap(): Promise<void> {
  try {
    const refreshed = await postAuthRefresh()
    if (refreshed.status !== 200) throw new ApiError(refreshed.status, refreshed.data)
    setAccessToken(refreshed.data.access_token)
    const me = await getAuthMe()
    if (me.status !== 200) throw new ApiError(me.status, me.data)
    useAuthStore.getState().setSession(me.data, refreshed.data.access_token)
  } catch {
    // No/invalid refresh cookie or a failed /me — the session is gone.
    useAuthStore.getState().clear()
  }
}

/**
 * Self-heal for the rare `status === 'authenticated'` + `user === null`
 * combination (e.g. the token survived but the user record was lost):
 * re-fetch /auth/me with the in-memory token, or sign out if it is gone.
 */
export async function refetchMe(): Promise<void> {
  const token = getAccessToken()
  const store = useAuthStore.getState()
  if (!token) {
    store.clear()
    return
  }
  try {
    const me = await getAuthMe()
    if (me.status !== 200) throw new ApiError(me.status, me.data)
    store.setSession(me.data, token)
  } catch {
    useAuthStore.getState().clear()
  }
}
