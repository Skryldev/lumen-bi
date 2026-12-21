import { ChevronDown, ChevronRight, Database, Loader2, RefreshCw, X } from 'lucide-react'
import { Fragment, useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '@/api/client'
import { useGetDataSourceSnapshot } from '@/api/generated/data-sources/data-sources'
import type { ColumnDef, DataSource, TableDefKind } from '@/api/generated/model'
import { EmptyState, ErrorState } from '@/components/states/state-components'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDate } from '@/lib/format/dates'
import { formatNumber } from '@/lib/format/numbers'
import { cn } from '@/lib/utils'
import { useUiStore } from '@/stores/ui'
import { formatForeignKey } from './data-source-shared'

/**
 * Inline schema detail for one data source: latest stored snapshot as an
 * expandable table-of-tables. 404 ⇒ never introspected ⇒ empty state with a
 * "run first introspection" CTA. Re-introspection is owned by the parent
 * page (one single-flight mutation) and reported via `introspectionPending`.
 */

const KIND_BADGE_VARIANTS: Record<TableDefKind, 'default' | 'info'> = {
  table: 'default',
  view: 'info',
}

const KIND_LABEL_KEYS: Record<TableDefKind, string> = {
  table: 'datasources.kindTable',
  view: 'datasources.kindView',
}

interface DataSourceSchemaViewProps {
  source: DataSource
  introspectionPending: boolean
  onIntrospect: (id: string) => void
  onClose: () => void
}

export function DataSourceSchemaView({
  source,
  introspectionPending,
  onIntrospect,
  onClose,
}: DataSourceSchemaViewProps) {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set())

  const snapshotQuery = useGetDataSourceSnapshot(source.id)
  const snapshot = snapshotQuery.data?.status === 200 ? snapshotQuery.data.data : undefined
  const tables = snapshot?.schema?.tables ?? []

  const toggle = useCallback((key: string) => {
    setExpanded((prev) => {
      const next = new Set(prev)
      if (next.has(key)) {
        next.delete(key)
      } else {
        next.add(key)
      }
      return next
    })
  }, [])

  return (
    <Card className="overflow-hidden">
      <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-3">
        <div className="flex flex-col gap-0.5">
          <h2 className="flex items-center gap-2 text-sm font-semibold tracking-tight text-fg">
            {t('datasources.schemaTitle', { name: source.name })}
            <Badge variant="secondary">{formatNumber(tables.length)} {t('datasources.schemaTables')}</Badge>
          </h2>
          {snapshot && (
            <p className="text-2xs text-fg-subtle">
              {t('datasources.schemaCaptured', { at: formatDate(snapshot.captured_at, locale, 'dateTime') })}
            </p>
          )}
        </div>
        <div className="ms-auto flex items-center gap-2">
          <Button
            size="sm"
            variant="outline"
            disabled={introspectionPending}
            onClick={() => onIntrospect(source.id)}
          >
            {introspectionPending ? <Loader2 className="animate-spin" aria-hidden /> : <RefreshCw aria-hidden />}
            {introspectionPending ? t('datasources.introspecting') : t('datasources.introspect')}
          </Button>
          <Button size="icon" variant="ghost" aria-label={t('datasources.closeSchema')} onClick={onClose}>
            <X aria-hidden />
          </Button>
        </div>
      </div>
      <CardContent className="p-0">
        {snapshotQuery.isPending ? (
          <div className="flex flex-col gap-3 p-4" aria-busy="true">
            <Skeleton className="h-4 w-40" />
            {Array.from({ length: 4 }, (_, i) => (
              <Skeleton key={i} className="h-8 w-full" />
            ))}
          </div>
        ) : snapshotQuery.isError && snapshotQuery.error instanceof ApiError && snapshotQuery.error.status === 404 ? (
          <EmptyState
            icon={Database}
            title={t('datasources.schemaEmpty')}
            description={t('datasources.schemaEmptyHint')}
            action={{ label: t('datasources.schemaEmptyCta'), onClick: () => onIntrospect(source.id) }}
            className="border-0"
          />
        ) : snapshotQuery.isError ? (
          <ErrorState
            title={t('datasources.schemaLoadError')}
            {...(snapshotQuery.error instanceof ApiError ? { requestId: snapshotQuery.error.requestId } : {})}
            onRetry={() => void snapshotQuery.refetch()}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-xs">
              <thead>
                <tr className="border-b border-border text-fg-subtle">
                  <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.name')}</th>
                  <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.schemaKind')}</th>
                  <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.schemaRows')}</th>
                  <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.schemaColumns')}</th>
                  <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.schemaPrimaryKey')}</th>
                  <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.schemaForeignKeys')}</th>
                </tr>
              </thead>
              <tbody>
                {tables.map((table) => {
                  const key = `${table.schema}.${table.name}`
                  const isOpen = expanded.has(key)
                  const fkSummary =
                    table.foreign_keys && table.foreign_keys.length > 0
                      ? table.foreign_keys.map(formatForeignKey).join(', ')
                      : null
                  return (
                    <Fragment key={key}>
                      <tr
                        className={cn(
                          'cursor-pointer border-b border-border hover:bg-surface-2',
                          isOpen && 'bg-surface-2',
                        )}
                        onClick={() => toggle(key)}
                      >
                        <td className="px-3 py-2.5 font-medium text-fg">
                          <span className="flex items-center gap-1.5">
                            <button
                              type="button"
                              aria-expanded={isOpen}
                              aria-label={`${table.name} — ${t('datasources.schemaColumns')}`}
                              className="rounded-sm text-fg-subtle transition-colors hover:text-fg focus-visible:outline-none"
                              onClick={(event) => {
                                event.stopPropagation()
                                toggle(key)
                              }}
                            >
                              {isOpen ? (
                                <ChevronDown className="size-4" aria-hidden />
                              ) : (
                                <ChevronRight className="size-4 rtl:-scale-x-100" aria-hidden />
                              )}
                            </button>
                            {table.name}
                          </span>
                        </td>
                        <td className="px-3 py-2.5">
                          <Badge variant={KIND_BADGE_VARIANTS[table.kind]}>{t(KIND_LABEL_KEYS[table.kind])}</Badge>
                        </td>
                        <td className="tabular px-3 py-2.5 text-fg-muted">{formatNumber(table.row_estimate ?? 0)}</td>
                        <td className="tabular px-3 py-2.5 text-fg-muted">{formatNumber(table.columns.length)}</td>
                        <td className="px-3 py-2.5 font-mono text-2xs text-fg-muted">
                          {table.primary_key && table.primary_key.length > 0 ? table.primary_key.join(', ') : '—'}
                        </td>
                        <td className="px-3 py-2.5 font-mono text-2xs text-fg-muted">{fkSummary ?? '—'}</td>
                      </tr>
                      {isOpen && (
                        <ColumnsRow
                          tableKey={key}
                          columns={table.columns}
                          comment={table.comment ?? null}
                        />
                      )}
                    </Fragment>
                  )
                })}
                {tables.length === 0 && (
                  <tr>
                    <td colSpan={6} className="p-4">
                      <EmptyState title={t('states.emptyTitle')} className="border-0" />
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

/** Expanded row body: the table's columns with type, nullability and default. */
function ColumnsRow({
  tableKey,
  columns,
  comment,
}: {
  tableKey: string
  columns: ColumnDef[]
  comment: string | null
}) {
  const { t } = useTranslation()
  return (
    <tr className="border-b border-border bg-surface-2/50">
      <td colSpan={6} className="px-3 py-3">
        {comment && <p className="mb-2 text-2xs text-fg-subtle">{comment}</p>}
        <table className="w-full text-2xs">
          <thead>
            <tr className="border-b border-border text-fg-subtle">
              <th scope="col" className="px-2 py-1.5 text-start font-medium">{t('datasources.columnName')}</th>
              <th scope="col" className="px-2 py-1.5 text-start font-medium">{t('datasources.columnType')}</th>
              <th scope="col" className="px-2 py-1.5 text-start font-medium">{t('datasources.columnNullable')}</th>
              <th scope="col" className="px-2 py-1.5 text-start font-medium">{t('datasources.columnDefault')}</th>
            </tr>
          </thead>
          <tbody>
            {columns.map((column) => (
              <tr key={`${tableKey}-${column.name}`} className="border-b border-border last:border-b-0">
                <td className="px-2 py-1.5 font-medium text-fg">{column.name}</td>
                <td className="px-2 py-1.5 font-mono text-fg-muted">{column.data_type}</td>
                <td className="px-2 py-1.5">
                  <Badge variant={column.is_nullable ? 'secondary' : 'outline'}>
                    {t(column.is_nullable ? 'datasources.columnNullable' : 'datasources.columnNotNull')}
                  </Badge>
                </td>
                <td className="px-2 py-1.5 font-mono text-fg-muted">{column.column_default ?? '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </td>
    </tr>
  )
}
