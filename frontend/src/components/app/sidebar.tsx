import { PanelLeftClose, PanelLeftOpen, History, Bookmark } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { NavLink } from 'react-router-dom'
import {
  BarChart3,
  Database,
  GitBranch,
  Wand2,
  LayoutDashboard,
  Lock,
  PenTool,
  Settings,
  ShieldCheck,
  Users,
  Compass,
} from 'lucide-react'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { Separator } from '@/components/ui/separator'
import { cn } from '@/lib/utils'
import { useUiStore } from '@/stores/ui'
import type { LucideIcon } from 'lucide-react'
import { useLocation } from 'react-router-dom'

interface NavItem {
  to: string
  labelKey: string
  icon: LucideIcon
  end?: boolean
}

const mainNav: NavItem[] = [
  { to: '/', labelKey: 'nav.home', icon: Compass, end: true },
  { to: '/dashboards', labelKey: 'nav.dashboards', icon: LayoutDashboard },
  { to: '/charts', labelKey: 'nav.charts', icon: BarChart3 },
  { to: '/explore', labelKey: 'nav.explore', icon: PenTool },
  { to: '/history', labelKey: 'nav.history', icon: History },
  { to: '/saved-views', labelKey: 'nav.savedViews', icon: Bookmark },
]

const dataNav: NavItem[] = [
  { to: '/data-sources', labelKey: 'nav.dataSources', icon: Database },
  { to: '/semantic-models', labelKey: 'nav.semanticModels', icon: ShieldCheck },
  { to: '/lineage', labelKey: 'nav.lineage', icon: GitBranch },
  { to: '/metrics', labelKey: 'nav.metrics', icon: Wand2 },
]

const adminNav: NavItem[] = [
  { to: '/admin/users', labelKey: 'nav.admin.users', icon: Users },
  { to: '/admin/audit', labelKey: 'nav.admin.auditLog', icon: ShieldCheck },
  { to: '/admin/governance', labelKey: 'nav.admin.governance', icon: Lock },
  { to: '/admin/settings', labelKey: 'nav.admin.settings', icon: Settings },
]

function NavRow({ item, collapsed }: { item: NavItem; collapsed: boolean }) {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)
  const label = t(item.labelKey)
  const tooltipSide = locale === 'fa' ? 'left' : 'right'
  const link = (
    <NavLink
      to={item.to}
      {...(item.end ? { end: true } : {})}
      className={({ isActive }) =>
        cn(
          'flex items-center gap-3 rounded-md px-2.5 py-2 text-xs font-medium text-fg-muted transition-colors',
          'hover:bg-surface-2 hover:text-fg',
          isActive && 'bg-primary-subtle text-primary hover:bg-primary-subtle hover:text-primary',
          collapsed && 'justify-center px-0 py-2.5',
        )
      }
    >
      <item.icon className="size-4 shrink-0" aria-hidden />
      {!collapsed && <span className="truncate">{label}</span>}
    </NavLink>
  )
  if (!collapsed) return link
  return (
    <Tooltip>
      <TooltipTrigger asChild>{link}</TooltipTrigger>
      <TooltipContent side={tooltipSide}>{label}</TooltipContent>
    </Tooltip>
  )
}

function NavSection({
  items,
  collapsed,
  labelKey,
}: {
  items: NavItem[]
  collapsed: boolean
  labelKey?: string
}) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col gap-0.5">
      {labelKey && !collapsed && (
        <p className="px-2.5 pb-1 pt-3 text-2xs font-semibold uppercase tracking-wide text-fg-subtle">
          {t(labelKey)}
        </p>
      )}
      {items.map((item) => (
        <NavRow key={item.to} item={item} collapsed={collapsed} />
      ))}
    </div>
  )
}

export function Sidebar() {
  const { t } = useTranslation()
  const collapsed = useUiStore((s) => s.sidebarCollapsed)
  const toggleSidebar = useUiStore((s) => s.toggleSidebar)
  const locale = useUiStore((s) => s.locale)

  return (
    <aside
      data-testid="sidebar"
      className={cn(
        'flex h-full flex-col border-e border-border bg-surface transition-[width] duration-200',
        collapsed ? 'w-14' : 'w-56',
      )}
    >
      <div className={cn('flex h-12 items-center gap-2 border-b border-border px-3', collapsed && 'justify-center px-0')}>
        <img src="/favicon.svg" alt="" className="size-6" />
        {!collapsed && <span className="text-xs font-semibold text-fg">{t('app.name')}</span>}
      </div>

      <nav aria-label="Primary" className="flex-1 overflow-y-auto px-2 py-2">
        <NavSection items={mainNav} collapsed={collapsed} />
        <Separator className="my-2" />
        <NavSection items={dataNav} collapsed={collapsed} labelKey="nav.dataSources" />
        <Separator className="my-2" />
        <NavSection items={adminNav} collapsed={collapsed} labelKey="nav.admin.title" />
      </nav>

      <div className="border-t border-border p-2">
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button"
              onClick={toggleSidebar}
              aria-label={collapsed ? t('nav.expandSidebar') : t('nav.collapseSidebar')}
              className="flex w-full items-center justify-center gap-2 rounded-md px-2.5 py-2 text-xs text-fg-muted transition-colors hover:bg-surface-2 hover:text-fg"
            >
              {collapsed ? <PanelLeftOpen className="size-4 rtl:-scale-x-100" /> : <PanelLeftClose className="size-4 rtl:-scale-x-100" />}
              {!collapsed && <span>{t('nav.collapseSidebar')}</span>}
            </button>
          </TooltipTrigger>
          {collapsed && (
            <TooltipContent side={locale === 'fa' ? 'left' : 'right'}>{t('nav.expandSidebar')}</TooltipContent>
          )}
        </Tooltip>
      </div>
    </aside>
  )
}

/** Reads the current top-level segment for mobile page titles. */
export function useCurrentNavLabel(): string {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const all = [...mainNav, ...dataNav, ...adminNav]
  const match = [...all]
    .sort((a, b) => b.to.length - a.to.length)
    .find((item) => (item.end ? pathname === item.to : pathname.startsWith(item.to)))
  return match ? t(match.labelKey) : t('app.name')
}
