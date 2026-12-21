import type { LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

interface EmptyStateProps {
  icon?: LucideIcon
  title: string
  description?: string
  action?: { label: string; onClick: () => void }
  className?: string
}

/** Professional empty state: icon, explanation, primary CTA. */
export function EmptyState({ icon: Icon, title, description, action, className }: EmptyStateProps) {
  return (
    <div
      className={cn(
        'flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed border-border px-6 py-12 text-center',
        className,
      )}
    >
      {Icon && (
        <div className="mb-1 flex size-10 items-center justify-center rounded-full bg-surface-2">
          <Icon className="size-5 text-fg-subtle" aria-hidden />
        </div>
      )}
      <p className="text-xs font-medium text-fg">{title}</p>
      {description && <p className="max-w-sm text-2xs text-fg-muted">{description}</p>}
      {action && (
        <Button size="sm" className="mt-2" onClick={action.onClick}>
          {action.label}
        </Button>
      )}
    </div>
  )
}

interface ErrorStateProps {
  title?: string
  message?: string
  requestId?: string
  onRetry?: () => void
  className?: string
}

/** Error state with retry and copyable request ID for support. */
export function ErrorState({ title, message, requestId, onRetry, className }: ErrorStateProps) {
  const { t } = useTranslation()
  return (
    <div
      role="alert"
      className={cn(
        'flex flex-col items-center justify-center gap-2 rounded-lg border border-danger/30 bg-danger-subtle px-6 py-12 text-center',
        className,
      )}
    >
      <p className="text-xs font-medium text-danger">{title ?? t('states.errorTitle')}</p>
      {message && <p className="max-w-sm text-2xs text-fg-muted">{message}</p>}
      {requestId && (
        <p className="text-2xs text-fg-subtle">
          {t('common.requestId')}: <code className="rounded bg-surface px-1 py-0.5">{requestId}</code>
        </p>
      )}
      {onRetry && (
        <Button size="sm" variant="outline" className="mt-2" onClick={onRetry}>
          {t('common.retry')}
        </Button>
      )}
    </div>
  )
}
