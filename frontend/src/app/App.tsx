import { lazy, Suspense, useCallback, useEffect } from 'react'
import { Route, Routes, useNavigate } from 'react-router-dom'
import { AppLayout } from '@/components/app/app-layout'
import { registerShortcuts, ShortcutCheatSheet, setCheatsheetOpen, useShortcuts } from '@/hooks/shortcuts'
import { useApplyPreferences } from '@/app/use-apply-preferences'
import { FullPageSkeleton, RequireAdmin, RequireAuth } from '@/features/auth/require-auth'
import { SessionProvider } from '@/features/auth/session-context'
import { useSession } from '@/features/auth/session'
import { Skeleton } from '@/components/ui/skeleton'
import { TooltipProvider } from '@/components/ui/tooltip'

const Home = lazy(() => import('@/app/pages/home'))
const Styleguide = lazy(() => import('@/app/pages/styleguide'))
const NotFound = lazy(() => import('@/app/pages/not-found'))
const Placeholder = lazy(() => import('@/app/pages/placeholder'))
const PublicViewer = lazy(() => import('@/features/public/public-viewer'))
const DashboardsList = lazy(() => import('@/features/dashboards/dashboards-list'))
const DashboardView = lazy(() => import('@/features/dashboards/dashboard-view'))

const Login = lazy(() => import('@/features/auth/login'))
const SetupWizard = lazy(() => import('@/features/auth/setup-wizard'))
const UsersPage = lazy(() => import('@/features/admin/users-page'))
const AuditPage = lazy(() => import('@/features/admin/audit-page'))
const QueryHistoryPage = lazy(() => import('@/features/history/query-history-page'))
const SavedViewsPage = lazy(() => import('@/features/saved-views/saved-views-page'))
const GovernancePage = lazy(() => import('@/features/admin/governance-page'))
const DataSourcesPage = lazy(() => import('@/features/admin/data-sources-page'))
const SemanticStudioPage = lazy(() => import('@/features/admin/semantic-studio'))
const ExplorePage = lazy(() => import('@/features/explore/explore-page'))
const ChartsLibraryPage = lazy(() => import('@/features/charts/charts-library'))
const LineagePage = lazy(() => import('@/features/lineage/lineage-page'))
const MetricsPage = lazy(() => import('@/features/metrics/metrics-page'))

function RouteFallback() {
  return (
    <div className="flex flex-col gap-3" aria-busy>
      <Skeleton className="h-6 w-48" />
      <Skeleton className="h-32 w-full" />
      <Skeleton className="h-32 w-full" />
    </div>
  )
}

/**
 * Routing decisions wait for the session bootstrap: /login and /setup are
 * public (outside the shell); everything else is RequireAuth'd, /admin/*
 * additionally RequireAdmin. While the session is `loading` no route
 * renders at all — just a full-page skeleton.
 */
function AppRoutes() {
  const { status } = useSession()

  if (status === 'loading') return <FullPageSkeleton />

  return (
    <Suspense fallback={<RouteFallback />}>
      <Routes>
        {/* Public, shell-less */}
        <Route path="login" element={<Login />} />
        <Route path="setup" element={<SetupWizard />} />
        <Route path="public/:token" element={<PublicViewer />} />

        {/* Authenticated app shell */}
        <Route element={<RequireAuth />}>
          <Route element={<AppLayout />}>
            <Route index element={<Home />} />
            <Route path="styleguide" element={<Styleguide />} />
            <Route path="dashboards" element={<DashboardsList />} />
            <Route path="dashboards/:id" element={<DashboardView />} />
            <Route path="charts" element={<ChartsLibraryPage />} />
            <Route path="explore" element={<ExplorePage />} />
            <Route path="history" element={<QueryHistoryPage />} />
            <Route path="saved-views" element={<SavedViewsPage />} />
            <Route path="data-sources" element={<DataSourcesPage />} />
            <Route path="semantic-models" element={<SemanticStudioPage />} />
            <Route path="lineage" element={<LineagePage />} />
            <Route path="metrics" element={<MetricsPage />} />
            <Route path="admin" element={<RequireAdmin />}>
              <Route path="users" element={<UsersPage />} />
              <Route path="audit" element={<AuditPage />} />
              <Route path="governance" element={<GovernancePage />} />
              <Route
                path="settings"
                element={<Placeholder titleKey="nav.admin.settings" />}
              />
            </Route>
            <Route path="*" element={<NotFound />} />
          </Route>
        </Route>
      </Routes>
    </Suspense>
  )
}

export default function App() {
  const navigate = useNavigate()
  useApplyPreferences()

  useEffect(() => {
    registerShortcuts([
      { id: 'go-dashboards', keys: 'g d' },
      { id: 'go-charts', keys: 'g c' },
      { id: 'go-home', keys: 'g h' },
      { id: 'new', keys: 'n' },
      { id: 'cheatsheet', keys: '?' },
    ])
  }, [])

  const execute = useCallback(
    (id: string) => {
      switch (id) {
        case 'go-dashboards':
          navigate('/dashboards')
          break
        case 'go-charts':
          navigate('/charts')
          break
        case 'go-home':
          navigate('/')
          break
        case 'cheatsheet':
          setCheatsheetOpen(true)
          break
        case 'new':
          // Contextual "new" lands per route (Phase 6+); home has nothing to create yet.
          break
      }
    },
    [navigate],
  )
  useShortcuts(execute)

  return (
    <SessionProvider>
      <TooltipProvider delayDuration={200}>
        <AppRoutes />
        <ShortcutCheatSheet />
      </TooltipProvider>
    </SessionProvider>
  )
}
