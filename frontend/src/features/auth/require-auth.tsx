import { ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Navigate, Outlet, useLocation } from 'react-router-dom'
import { EmptyState } from '@/components/states/state-components'
import { Skeleton } from '@/components/ui/skeleton'
import { useSession } from '@/features/auth/session'

/** Full-page loading placeholder shown while the session bootstraps. */
export function FullPageSkeleton() {
  return (
    <div className="flex h-screen w-full items-center justify-center bg-bg p-6" aria-busy="true">
      <div className="flex w-full max-w-sm flex-col gap-3">
        <Skeleton className="h-8 w-40" />
        <Skeleton className="h-4 w-64" />
        <Skeleton className="mt-6 h-32 w-full" />
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-9 w-full" />
      </div>
    </div>
  )
}

/** Gate for the app shell: skeleton while loading, redirect when anonymous. */
export function RequireAuth() {
  const { status } = useSession()
  const location = useLocation()
  if (status === 'loading') return <FullPageSkeleton />
  if (status === 'anonymous') {
    // `from` lets /login send the user back to the deep-linked page.
    return <Navigate to="/login" state={{ from: location.pathname }} replace />
  }
  return <Outlet />
}

/** Admin-only gate: authenticated non-admins get a forbidden empty state. */
export function RequireAdmin() {
  const { t } = useTranslation()
  const { status, user } = useSession()
  const location = useLocation()
  if (status === 'loading') return <FullPageSkeleton />
  if (status === 'anonymous') {
    return <Navigate to="/login" state={{ from: location.pathname }} replace />
  }
  if (user?.role !== 'admin') {
    return (
      <div className="flex h-full items-center justify-center p-6">
        <EmptyState
          icon={ShieldAlert}
          title={t('auth.forbiddenTitle')}
          description={t('auth.forbiddenDescription')}
        />
      </div>
    )
  }
  return <Outlet />
}
