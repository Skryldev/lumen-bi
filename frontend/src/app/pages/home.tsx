import { useTranslation } from 'react-i18next'
import { Database, PenTool, BarChart3, CheckCircle2, Circle, Compass } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card'
import { EmptyState } from '@/components/states/state-components'

/**
 * Home: recent dashboards, favorites and the admin quick-start checklist.
 * Data arrives in later phases; every section shows its real empty state now.
 */
export default function Home() {
  const { t } = useTranslation()
  const steps = [
    { icon: Database, labelKey: 'home.checklistConnect', doneKey: 'home.checklistConnectDone', done: false },
    { icon: PenTool, labelKey: 'home.checklistModel', doneKey: 'home.checklistModelDone', done: false },
    { icon: BarChart3, labelKey: 'home.checklistChart', doneKey: 'home.checklistChartDone', done: false },
  ]
  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">{t('home.title')}</h1>
        <p className="text-xs text-fg-muted">{t('home.welcome', { name: t('app.name') })}</p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">{t('home.checklistTitle')}</CardTitle>
          <CardDescription>{t('home.checklistSubtitle')}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-2">
          {steps.map((step) => (
            <div key={step.labelKey} className="flex items-center gap-3 rounded-md border border-border px-3 py-2">
              {step.done ? (
                <CheckCircle2 className="size-4 text-success" aria-hidden />
              ) : (
                <Circle className="size-4 text-fg-subtle" aria-hidden />
              )}
              <span className={step.done ? 'text-xs text-fg-muted line-through' : 'text-xs text-fg'}>
                {step.done ? t(step.doneKey) : t(step.labelKey)}
              </span>
              <Badge variant={step.done ? 'success' : 'secondary'} className="ms-auto">
                {step.done ? '✓' : `${'>'}`}
              </Badge>
            </div>
          ))}
        </CardContent>
      </Card>

      <section aria-label={t('home.recentDashboards')} className="flex flex-col gap-2">
        <h2 className="text-sm font-semibold">{t('home.recentDashboards')}</h2>
        <EmptyState
          icon={Compass}
          title={t('home.emptyDashboards')}
        />
      </section>

      <section aria-label={t('home.favorites')} className="flex flex-col gap-2">
        <h2 className="text-sm font-semibold">{t('home.favorites')}</h2>
        <EmptyState title={t('home.emptyFavorites')} />
      </section>
    </div>
  )
}
