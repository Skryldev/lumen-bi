import { useTranslation } from 'react-i18next'
import { EmptyState } from '@/components/states/state-components'
import { Button } from '@/components/ui/button'
import { Plus } from 'lucide-react'

/**
 * Screen-level placeholder for routes that land in later phases. Shows the
 * real empty state so the shell is never blank; content phases replace it.
 */
export default function Placeholder({ titleKey, newActionKey }: { titleKey: string; newActionKey?: string }) {
  const { t } = useTranslation()
  return (
    <div className="mx-auto flex h-full max-w-3xl flex-col gap-4">
      <h1 className="text-lg font-semibold tracking-tight">{t(titleKey)}</h1>
      <EmptyState title={t('states.emptyTitle')} />
      {newActionKey && (
        <Button size="sm" className="self-start opacity-60" disabled>
          <Plus aria-hidden /> {t(newActionKey)}
        </Button>
      )}
    </div>
  )
}
