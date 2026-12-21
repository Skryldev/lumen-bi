import { Table2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { QueryRunResponse, QueryRunRequestSpec } from '@/api/generated/model'
import { EChartsView } from '@/components/charts/echarts-wrapper'
import type { VizConfig, VizType } from '@/components/charts/chart-option'
import { EmptyState, ErrorState } from '@/components/states/state-components'
import { useChartResult } from '@/hooks/use-chart-result'

/**
 * Shared card interiors for the dashboard grid and the public viewer: the
 * chart body (pending / error / no-data / chart or compact table) and the
 * text body. Chrome (drag handle, edit buttons) is owned by the pages.
 */

export interface CardChartRun {
  status: 'idle' | 'pending' | 'ok' | 'error' | 'chart-error'
  result: QueryRunResponse | null
  error: string
  requestId: string
}

export const IDLE_CARD_RUN: CardChartRun = { status: 'idle', result: null, error: '', requestId: '' }

export function ChartCardBody({
  run,
  spec,
  viz,
  config,
  chartName,
  height,
  onCategoryClick,
}: {
  run: CardChartRun
  spec: QueryRunRequestSpec | null
  viz: VizType
  config: VizConfig
  chartName: string
  height: number | string
  onCategoryClick?: (category: string) => void
}) {
  const { t } = useTranslation()

  const { option, table } = useChartResult({
    result: run.result,
    spec,
    viz,
    config,
    otherLabel: t('explore.otherBucket'),
    vsPreviousLabel: t('explore.kpiVsPrevious'),
  })

  if (run.status === 'pending' || run.status === 'idle') {
    return (
      <div className="flex h-full flex-col justify-center gap-2 p-2" aria-busy="true">
        <div className="h-3 w-1/3 animate-pulse rounded bg-surface-2" />
        <div className="h-3 w-1/2 animate-pulse rounded bg-surface-2" />
        <div className="min-h-16 flex-1 animate-pulse rounded bg-surface-2" />
      </div>
    )
  }
  if (run.status === 'chart-error') {
    return (
      <div className="flex h-full items-center justify-center p-2">
        <p className="text-center text-2xs text-fg-muted">{t('dashboards.cardChartUnavailable')}</p>
      </div>
    )
  }
  if (run.status === 'error') {
    return (
      <div className="flex h-full items-center justify-center overflow-auto p-2">
        <ErrorState
          title={t('dashboards.cardQueryFailed')}
          message={run.error}
          {...(run.requestId !== '' ? { requestId: run.requestId } : {})}
        />
      </div>
    )
  }
  const result = run.result
  if (result === null) return null
  if (!result.ok) {
    return (
      <div className="flex h-full items-center justify-center overflow-auto p-2">
        <ErrorState title={t('dashboards.cardQueryFailed')} message={result.error ?? t('dashboards.cardQueryFallback')} />
      </div>
    )
  }
  if (result.row_count === 0) {
    return (
      <div className="flex h-full items-center justify-center p-2">
        <EmptyState icon={Table2} title={t('dashboards.cardNoData')} />
      </div>
    )
  }
  const ariaLabel = `${chartName} — ${t('dashboards.cardChartAria')}`
  return (
    <div className="flex h-full min-h-0 flex-col gap-1">
      {viz === 'table' && table !== null ? (
        <div className="min-h-0 flex-1 overflow-auto">
          <table className="w-full text-2xs">
            <caption className="sr-only">{ariaLabel}</caption>
            <thead className="sticky top-0 bg-surface">
              <tr className="border-b border-border text-fg-subtle">
                {table.columns.map((column) => (
                  <th key={column} scope="col" className="px-2 py-1 text-start font-medium">
                    {column}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {table.rows.map((row, i) => (
                <tr key={i} className="border-b border-border last:border-b-0">
                  {row.map((cell, j) => (
                    <td key={j} className="px-2 py-1 text-fg-muted">
                      {cell}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : option !== null ? (
        <EChartsView
          option={option}
          height={height}
          ariaLabel={ariaLabel}
          {...(onCategoryClick !== undefined
            ? {
                onItemClick: (info) => {
                  if (info.name === t('explore.otherBucket')) return
                  onCategoryClick(info.name)
                },
              }
            : {})}
        />
      ) : null}
    </div>
  )
}

export function TextCardBody({
  text,
  editing,
  onChange,
}: {
  text: string
  editing: boolean
  onChange?: (next: string) => void
}) {
  const { t } = useTranslation()
  if (editing && onChange !== undefined) {
    return (
      <textarea
        value={text}
        onChange={(event) => onChange(event.target.value)}
        aria-label={t('dashboards.cardEditText')}
        className="h-full w-full resize-none rounded-md border border-border bg-surface p-2 text-xs text-fg outline-none focus:border-primary"
        placeholder={t('dashboards.cardEditPlaceholder')}
      />
    )
  }
  if (text.trim() === '') {
    return <p className="p-2 text-2xs text-fg-subtle" dir="auto">{t('dashboards.cardEmpty')}</p>
  }
  return (
    <p className="h-full overflow-auto whitespace-pre-wrap p-2 text-xs text-fg" dir="auto">
      {text}
    </p>
  )
}
