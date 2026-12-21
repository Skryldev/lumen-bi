import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Button } from '@/components/ui/button'

export default function NotFound() {
  const { t } = useTranslation()
  return (
    <div className="flex h-full flex-col items-center justify-center gap-3 text-center">
      <p className="text-2xl font-semibold">404</p>
      <h1 className="text-base font-medium">{t('notFound.title')}</h1>
      <p className="text-xs text-fg-muted">{t('notFound.hint')}</p>
      <Button asChild size="sm">
        <Link to="/">{t('notFound.goHome')}</Link>
      </Button>
    </div>
  )
}
