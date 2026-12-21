import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, Languages, Menu, Monitor, Moon, Sun, UserRound } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate, matchPath } from 'react-router-dom'
import { toast } from 'sonner'
import { z } from 'zod'
import { ApiError } from '@/api/client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { Form, TextField, useFormStatus } from '@/components/forms/form'
import { setCheatsheetOpen } from '@/hooks/shortcuts'
import { useCurrentNavLabel } from '@/components/app/sidebar'
import { changePassword, logout } from '@/features/auth/api'
import { cn } from '@/lib/utils'
import { passwordSchema } from '@/lib/validation'
import { useAuthStore } from '@/stores/auth'
import { useUiStore, type Theme } from '@/stores/ui'
import type { LucideIcon } from 'lucide-react'

/** Breadcrumb trail from the URL; the last segment is current. */
function Breadcrumbs() {
  const { pathname } = useLocation()
  const sectionLabel = useCurrentNavLabel()
  const segments = pathname.split('/').filter(Boolean)
  const crumbs = segments.map((seg, i) => ({
    label: i === 0 ? sectionLabel : seg.replaceAll('-', ' '),
    to: `/${segments.slice(0, i + 1).join('/')}`,
  }))
  const isHome = matchPath('/', pathname) !== null && segments.length === 0
  if (isHome) return <span className="text-xs font-medium text-fg-muted">{sectionLabel}</span>
  return (
    <nav aria-label="Breadcrumb" className="flex items-center gap-1 text-xs">
      {crumbs.map((crumb, i) => {
        const last = i === crumbs.length - 1
        return (
          <span key={crumb.to} className="flex items-center gap-1">
            {i > 0 && <ChevronRight className="size-3 text-fg-subtle rtl:-scale-x-100" aria-hidden />}
            {last ? (
              <span className="font-medium capitalize text-fg">{crumb.label}</span>
            ) : (
              <Link to={crumb.to} className="capitalize text-fg-muted transition-colors hover:text-fg">
                {crumb.label}
              </Link>
            )}
          </span>
        )
      })}
    </nav>
  )
}

const themeIcon: Record<Theme, LucideIcon> = { light: Sun, dark: Moon, system: Monitor }

function ThemeMenu() {
  const { t } = useTranslation()
  const theme = useUiStore((s) => s.theme)
  const setTheme = useUiStore((s) => s.setTheme)
  const ActiveIcon = themeIcon[theme]
  const options: Array<{ value: Theme; label: string; icon: LucideIcon }> = [
    { value: 'light', label: t('topbar.themeLight'), icon: Sun },
    { value: 'dark', label: t('topbar.themeDark'), icon: Moon },
    { value: 'system', label: t('topbar.themeSystem'), icon: Monitor },
  ]
  return (
    <DropdownMenu>
      <Tooltip>
        <TooltipTrigger asChild>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" aria-label={t('topbar.theme')}>
              <ActiveIcon className="size-4" />
            </Button>
          </DropdownMenuTrigger>
        </TooltipTrigger>
        <TooltipContent>{t('topbar.theme')}</TooltipContent>
      </Tooltip>
      <DropdownMenuContent>
        <DropdownMenuLabel>{t('topbar.theme')}</DropdownMenuLabel>
        {options.map((opt) => (
          <DropdownMenuItem
            key={opt.value}
            onClick={() => setTheme(opt.value)}
            className={cn(theme === opt.value && 'bg-primary-subtle text-primary')}
          >
            <opt.icon aria-hidden />
            {opt.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function LocaleMenu() {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)
  const setLocale = useUiStore((s) => s.setLocale)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={t('topbar.language')}>
          <Languages className="size-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuLabel>{t('topbar.language')}</DropdownMenuLabel>
        <DropdownMenuItem
          onClick={() => setLocale('en')}
          className={cn(locale === 'en' && 'bg-primary-subtle text-primary')}
        >
          <Badge variant="outline" className="font-mono">EN</Badge> English
        </DropdownMenuItem>
        <DropdownMenuItem
          onClick={() => setLocale('fa')}
          className={cn(locale === 'fa' && 'bg-primary-subtle text-primary')}
        >
          <Badge variant="outline" className="font-mono">FA</Badge> فارسی
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

const changePasswordSchema = z.object({
  current: z.string().min(1, 'validation.required'),
  password: passwordSchema,
})

function ChangePasswordSubmitButton({ label }: { label: string }) {
  const { isSubmitting } = useFormStatus()
  return (
    <Button type="submit" disabled={isSubmitting}>
      {label}
    </Button>
  )
}

/** Inline error: generic i18n message plus raw server details (policy 400s). */
function ChangePasswordError({ error }: { error: { key: string; details: string[] } | null }) {
  const { t } = useTranslation()
  if (!error) return null
  return (
    <div role="alert" className="flex flex-col gap-0.5 text-2xs text-danger">
      <p>{t(error.key)}</p>
      {error.details.map((detail, i) => (
        <p key={`${i}-${detail}`}>{detail}</p>
      ))}
    </div>
  )
}

function ChangePasswordDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { t } = useTranslation()
  const [error, setError] = useState<{ key: string; details: string[] } | null>(null)

  const mutation = useMutation({
    // The form uses UI-friendly names; map them to the API contract.
    mutationFn: (input: { current: string; password: string }) =>
      changePassword({ current_password: input.current, new_password: input.password }),
    onSuccess: () => {
      toast.success(t('auth.changePasswordSuccess'))
      onOpenChange(false)
    },
    onError: (err) => {
      if (err instanceof ApiError && err.status === 400) {
        setError({ key: 'auth.errorPasswordPolicy', details: err.details.map((d) => d.msg) })
      } else if (err instanceof ApiError && err.status === 401) {
        setError({ key: 'auth.errorWrongPassword', details: [] })
      } else {
        setError({ key: 'common.errorGeneric', details: [] })
      }
    },
  })

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setError(null)
        onOpenChange(next)
      }}
    >
      <DialogContent aria-describedby="change-password-desc" className="max-w-sm">
        <DialogHeader>
          <DialogTitle>{t('auth.changePasswordTitle')}</DialogTitle>
          <DialogDescription id="change-password-desc">{t('auth.passwordPolicyHint')}</DialogDescription>
        </DialogHeader>
        <Form
          schema={changePasswordSchema}
          defaultValues={{ current: '', password: '' }}
          onSubmit={(values) => {
            setError(null)
            mutation.mutate(values)
          }}
          className="flex flex-col gap-3"
        >
          <TextField name="current" type="password" label={t('auth.currentPassword')} />
          <TextField
            name="password"
            type="password"
            label={t('auth.newPassword')}
            hint={t('auth.passwordPolicyHint')}
          />
          <ChangePasswordError error={error} />
          <ChangePasswordSubmitButton label={t('auth.changePasswordSubmit')} />
        </Form>
      </DialogContent>
    </Dialog>
  )
}

function UserMenu() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const user = useAuthStore((s) => s.user)
  const clear = useAuthStore((s) => s.clear)
  const [passwordOpen, setPasswordOpen] = useState(false)

  const handleLogout = async (): Promise<void> => {
    try {
      await logout()
    } catch {
      // Cookie may already be gone or the network flaked — sign out locally anyway.
    }
    // Drop cached user-scoped queries before handing the app to the next session.
    queryClient.clear()
    clear()
    navigate('/login')
  }

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon" aria-label={t('topbar.userMenu')}>
            <UserRound className="size-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuLabel>{user?.email ?? t('topbar.userMenu')}</DropdownMenuLabel>
          <DropdownMenuSeparator />
          <DropdownMenuItem onClick={() => setCheatsheetOpen(true)}>
            {t('topbar.shortcuts')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => setPasswordOpen(true)}>
            {t('topbar.changePassword')}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem destructive onClick={() => void handleLogout()}>
            {t('topbar.logout')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <ChangePasswordDialog open={passwordOpen} onOpenChange={setPasswordOpen} />
    </>
  )
}

export function Topbar({ onOpenMobileNav }: { onOpenMobileNav: () => void }) {
  const { t } = useTranslation()
  return (
    <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border bg-surface px-3">
      <Button
        variant="ghost"
        size="icon"
        className="md:hidden"
        aria-label={t('nav.openMenu')}
        onClick={onOpenMobileNav}
      >
        <Menu className="size-4" />
      </Button>
      <Breadcrumbs />
      <div className="ms-auto flex items-center gap-1">
        <ThemeMenu />
        <LocaleMenu />
        <UserMenu />
      </div>
    </header>
  )
}
