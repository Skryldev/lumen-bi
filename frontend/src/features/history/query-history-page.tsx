import { ChevronLeft, ChevronRight, History } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useListQueryHistory } from '@/api/generated/query/query'
import type { ListQueryHistoryParams } from '@/api/generated/model'
import { EmptyState, ErrorState } from '@/components/states/state-components'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDate } from '@/lib/format/dates'
import { formatNumber } from '@/lib/format/numbers'
import { useUiStore } from '@/stores/ui'

const PAGE_SIZE = 25

const STATUS_FILTERS = ['ok', 'cache_hit', 'rejected', 'error'] as const

/** A history row's outcome class for the badge. */
function statusVariant(status: string): 'default' | 'secondary' | 'danger' | 'outline' {
  if (status === 'ok') return 'default'
  if (status === 'cache_hit') return 'secondary'
  if (status.startsWith('rejected') || status === 'error') return 'danger'
  return 'outline'
}

/**
 * Query history (V2 §10.9): one row per execution outcome — the caller's
 * own runs, or everyone's for administrators. Display metadata only; the
 * spec's values never appear here.
 */
export default function QueryHistoryPage() {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)

  const [page, setPage] = useState(1)
  const [status, setStatus] = useState<ListQueryHistoryParams['status']>()

  const params: ListQueryHistoryParams = {
    page,
    page_size: PAGE_SIZE,
    ...(status ? { status } : {}),
  }
  const historyQuery = useListQueryHistory(params)
  const list = historyQuery.data?.status === 200 ? historyQuery.data.data : undefined
  const total = list?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-4">
      <div>
        <h1 className="text-lg font-semibold tracking-tight">{t('history.title')}</h1>
        <p className="text-xs text-fg-muted">{t('history.subtitle')}</p>
      </div>

      {/* Outcome filter */}
      <div role="group" aria-label={t('history.filterLabel')} className="flex flex-wrap items-center gap-1.5">
        <Button size="sm" variant={status === undefined ? 'default' : 'outline'} onClick={() => { setStatus(undefined); setPage(1) }}>
          {t('history.filterAll')}
        </Button>
        {STATUS_FILTERS.map((option) => (
          <Button
            key={option}
            size="sm"
            variant={status === option ? 'default' : 'outline'}
            onClick={() => {
              setStatus(option)
              setPage(1)
            }}
          >
            {t(`history.status.${option}`)}
          </Button>
        ))}
      </div>

      <Card>
        <CardContent className="p-0">
          {historyQuery.isPending ? (
            <div className="flex flex-col gap-2 p-4" aria-hidden>
              {Array.from({ length: 6 }, (_, i) => (
                <Skeleton key={i} className="h-9 w-full" />
              ))}
            </div>
          ) : historyQuery.isError ? (
            <ErrorState
              title={t('history.errorTitle')}
              message={t('history.errorDescription')}
              onRetry={() => { void historyQuery.refetch() }}
            />
          ) : !list || list.items.length === 0 ? (
            <EmptyState icon={History} title={t('history.emptyTitle')} description={t('history.emptyDescription')} />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <caption className="sr-only">{t('history.title')}</caption>
                <thead>
                  <tr className="border-b border-border text-start text-2xs uppercase tracking-wide text-fg-subtle">
                    <th scope="col" className="px-3 py-2 text-start">{t('history.time')}</th>
                    <th scope="col" className="px-3 py-2 text-start">{t('history.user')}</th>
                    <th scope="col" className="px-3 py-2 text-start">{t('history.dataSource')}</th>
                    <th scope="col" className="px-3 py-2 text-start">{t('history.model')}</th>
                    <th scope="col" className="px-3 py-2 text-start">{t('history.statusLabel')}</th>
                    <th scope="col" className="px-3 py-2 text-end">{t('history.duration')}</th>
                    <th scope="col" className="px-3 py-2 text-end">{t('history.rows')}</th>
                    <th scope="col" className="px-3 py-2 text-start">{t('history.cache')}</th>
                  </tr>
                </thead>
                <tbody>
                  {list.items.map((item) => (
                    <tr key={item.id} className="border-b border-border/60 last:border-0 hover:bg-surface-2/40">
                      <td className="whitespace-nowrap px-3 py-2 font-mono text-2xs">{formatDate(item.created_at, locale)}</td>
                      <td className="px-3 py-2 text-xs">{item.user_email}</td>
                      <td className="px-3 py-2 text-xs">{item.data_source_name}</td>
                      <td className="px-3 py-2 font-mono text-2xs">{item.model_name}</td>
                      <td className="px-3 py-2">
                        <Badge variant={statusVariant(item.status)}>{t(`history.status.${item.status.startsWith('rejected') ? 'rejected' : item.status}`, { defaultValue: item.status })}</Badge>
                      </td>
                      <td className="px-3 py-2 text-end font-mono text-2xs tabular-nums">{formatNumber(item.duration_ms)} ms</td>
                      <td className="px-3 py-2 text-end font-mono text-2xs tabular-nums">{formatNumber(item.rows)}</td>
                      <td className="px-3 py-2 text-2xs">{item.cached ? t('history.cacheHit') : t('history.cacheMiss')}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Pagination */}
      <div className="flex items-center justify-between text-xs text-fg-muted">
        <span>
          {t('history.pageOf', { page: formatNumber(page), total: formatNumber(pageCount) })} · {formatNumber(total)} {t('history.rowsTotal')}
        </span>
        <div className="flex gap-1">
          <Button size="icon" variant="outline" disabled={page <= 1} onClick={() => setPage((p) => p - 1)} aria-label={t('common.previousPage')}>
            <ChevronLeft className="size-4" aria-hidden />
          </Button>
          <Button size="icon" variant="outline" disabled={page >= pageCount} onClick={() => setPage((p) => p + 1)} aria-label={t('common.nextPage')}>
            <ChevronRight className="size-4" aria-hidden />
          </Button>
        </div>
      </div>
    </div>
  )
}
