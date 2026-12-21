import { useEffect, type ReactNode } from 'react'
import { bootstrapSession, refetchMe } from '@/features/auth/api'
import { SessionContext } from '@/features/auth/session'
import { useAuthStore } from '@/stores/auth'

/**
 * Runs the session bootstrap exactly once on mount (refresh cookie →
 * access token → /auth/me) and publishes {user, status} from the auth
 * store. While the store is `loading`, route guards show a skeleton — no
 * routing decision happens before bootstrap has spoken.
 */
export function SessionProvider({ children }: { children: ReactNode }) {
  const user = useAuthStore((s) => s.user)
  const status = useAuthStore((s) => s.status)

  useEffect(() => {
    void bootstrapSession()
  }, [])

  // Defensive sync: authenticated but user record lost (e.g. HMR) → re-fetch.
  useEffect(() => {
    if (status === 'authenticated' && !user) void refetchMe()
  }, [status, user])

  return <SessionContext.Provider value={{ user, status }}>{children}</SessionContext.Provider>
}
