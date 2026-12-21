import { create } from 'zustand'
import { clearAccessToken, setAccessToken } from '@/api/client'
import type { User } from '@/api/generated/model'

/**
 * Session state, memory-only (the refresh token lives in an HttpOnly cookie,
 * so a reload re-authenticates via bootstrapSession in features/auth/api).
 */
export type SafeUser = User
export type AuthStatus = 'loading' | 'authenticated' | 'anonymous'

interface AuthState {
  user: SafeUser | null
  status: AuthStatus
  /** Store a fresh session (login/setup/bootstrap); also primes the bearer token. */
  setSession: (user: SafeUser, accessToken: string) => void
  /** Drop the session and the in-memory access token. */
  clear: () => void
}

export const useAuthStore = create<AuthState>()((set) => ({
  user: null,
  status: 'loading',
  setSession: (user, accessToken) => {
    setAccessToken(accessToken)
    set({ user, status: 'authenticated' })
  },
  clear: () => {
    clearAccessToken()
    set({ user: null, status: 'anonymous' })
  },
}))
