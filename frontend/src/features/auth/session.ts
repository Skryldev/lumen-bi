import { createContext, useContext } from 'react'
import type { AuthStatus, SafeUser } from '@/stores/auth'

/**
 * Session context plumbing, split from the provider component so this file
 * stays free of JSX (keeps react-refresh happy about exports).
 */

export interface SessionValue {
  user: SafeUser | null
  status: AuthStatus
}

export const SessionContext = createContext<SessionValue | null>(null)

/** Read the session provided by SessionProvider. */
export function useSession(): SessionValue {
  const ctx = useContext(SessionContext)
  if (!ctx) throw new Error('useSession must be used within SessionProvider')
  return ctx
}
