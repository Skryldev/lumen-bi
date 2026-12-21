import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Outlet } from 'react-router-dom'
import { Sidebar } from '@/components/app/sidebar'
import { Topbar } from '@/components/app/topbar'
import { Toaster } from 'sonner'
import { cn } from '@/lib/utils'

/**
 * App shell: fixed sidebar (off-canvas below md), topbar, routed content.
 * Sidebar collapse state is persisted in the UI store.
 */
export function AppLayout() {
  const { t } = useTranslation()
  const [mobileNavOpen, setMobileNavOpen] = useState(false)

  return (
    <div className="flex h-screen overflow-hidden bg-bg text-fg" dir="auto">
      {/* Desktop sidebar */}
      <div className="hidden md:block">
        <Sidebar />
      </div>

      {/* Mobile off-canvas sidebar */}
      {mobileNavOpen && (
        <div className="fixed inset-0 z-40 md:hidden" role="dialog" aria-modal="true">
          <div className="absolute inset-0 bg-black/50" onClick={() => setMobileNavOpen(false)} aria-hidden />
          <div className="absolute inset-y-0 start-0 w-56 shadow-pop">
            <Sidebar />
          </div>
        </div>
      )}

      <div className="flex min-w-0 flex-1 flex-col">
        <Topbar onOpenMobileNav={() => setMobileNavOpen(true)} />
        <main className={cn('flex-1 overflow-y-auto p-4')} aria-label={t('app.name')}>
          <Outlet />
        </main>
      </div>

      {/* Toasts: logical position flips with direction via data attr below. */}
      <Toaster position="bottom-right" dir="auto" />
    </div>
  )
}
