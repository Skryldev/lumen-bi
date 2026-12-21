import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  ChevronLeft,
  ChevronRight,
  Eye,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  Trash2,
  X,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ApiError } from '@/api/client'
import { deleteDataSource, introspectDataSource, useListDataSources } from '@/api/generated/data-sources/data-sources'
import type { DataSource, SnapshotDiff } from '@/api/generated/model'
import { EmptyState, ErrorState } from '@/components/states/state-components'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { formatDate } from '@/lib/format/dates'
import { formatNumber } from '@/lib/format/numbers'
import { cn } from '@/lib/utils'
import { useUiStore } from '@/stores/ui'
import { DataSourceConnectionDialog } from './data-source-connection-dialog'
import { DataSourceSchemaView } from './data-source-schema-view'
import {
  describeDatasourceError,
  formatConfigTarget,
  isDiffEmpty,
  STATUS_BADGE_VARIANTS,
  STATUS_LABEL_KEYS,
} from './data-source-shared'

const PAGE_SIZE = 20

type ConnectionDialogState = { mode: 'create' } | { mode: 'edit'; source: DataSource }

interface LastIntrospection {
  id: string
  name: string
  capturedAt: string
  diff: SnapshotDiff
  warnings: string[]
}

const TONE_TEXT_CLASSES: Record<'success' | 'danger' | 'warning', string> = {
  success: 'text-success',
  danger: 'text-danger',
  warning: 'text-warning',
}

/**
 * Admin data sources: list + connection create/edit dialog, per-row
 * introspection with a diff summary panel, and an inline schema detail view
 * for the selected data source. All endpoints are admin-only; API failures
 * surface as mapped toasts (session expired / forbidden / validation).
 */
export default function DataSourcesPage() {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)
  const queryClient = useQueryClient()

  const [page, setPage] = useState(1)
  const [connectionDialog, setConnectionDialog] = useState<ConnectionDialogState | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<DataSource | null>(null)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [lastIntrospection, setLastIntrospection] = useState<LastIntrospection | null>(null)

  const sourcesQuery = useListDataSources({ page, page_size: PAGE_SIZE })
  const list = sourcesQuery.data?.status === 200 ? sourcesQuery.data.data : undefined
  const total = list?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))

  const invalidateDataSources = () => {
    // Prefix match covers [' /api/datasources', params]; the snapshot key is
    // a different first segment and is invalidated explicitly per source.
    void queryClient.invalidateQueries({ queryKey: ['/api/datasources'] })
  }

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteDataSource(id),
    onSuccess: (_res, id) => {
      invalidateDataSources()
      if (selectedId === id) setSelectedId(null)
      if (lastIntrospection?.id === id) setLastIntrospection(null)
      setDeleteTarget(null)
      toast.success(t('datasources.deletedToast'))
    },
    onError: (error) => {
      toast.error(describeDatasourceError(error, t, 'datasources.errorDelete'))
    },
  })

  const introspectMutation = useMutation({
    mutationFn: (id: string) => introspectDataSource(id),
    onSuccess: (res, id) => {
      if (res.status !== 200) return
      const result = res.data
      const name = list?.items.find((source) => source.id === id)?.name ?? ''
      invalidateDataSources()
      void queryClient.invalidateQueries({ queryKey: [`/api/datasources/${id}/snapshot`] })
      if (isDiffEmpty(result.diff)) {
        setLastIntrospection(null)
        toast.info(t('datasources.diffNoneToast'))
      } else {
        toast.success(t('datasources.introspectDoneToast', { name }))
        setLastIntrospection({
          id,
          name,
          capturedAt: result.snapshot.captured_at,
          diff: result.diff,
          warnings: result.warnings ?? [],
        })
      }
    },
    onError: (error) => {
      toast.error(describeDatasourceError(error, t, 'datasources.errorIntrospect'))
    },
  })

  const handleIntrospect = (id: string) => {
    // Single flight: the diff panel + snapshot invalidation assume one run.
    if (!introspectMutation.isPending) introspectMutation.mutate(id)
  }

  const introspectionPendingFor = (id: string): boolean =>
    introspectMutation.isPending && introspectMutation.variables === id

  const handleSaved = (saved: DataSource) => {
    const mode = connectionDialog?.mode
    invalidateDataSources()
    setConnectionDialog(null)
    if (mode === 'create') {
      toast.success(t('datasources.createdToast', { name: saved.name }))
    } else {
      toast.success(t('datasources.updatedToast'))
    }
  }

  const selectedSource = selectedId !== null ? (list?.items.find((source) => source.id === selectedId) ?? null) : null

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <div>
          <h1 className="text-lg font-semibold tracking-tight">{t('datasources.title')}</h1>
          <p className="text-xs text-fg-muted">{t('datasources.subtitle')}</p>
        </div>
        <Button size="sm" className="ms-auto" onClick={() => setConnectionDialog({ mode: 'create' })}>
          <Plus aria-hidden /> {t('datasources.add')}
        </Button>
      </div>

      {lastIntrospection && (
        <IntrospectionDiffPanel result={lastIntrospection} onClose={() => setLastIntrospection(null)} />
      )}

      {sourcesQuery.isError ? (
        <ErrorState
          title={t('states.errorTitle')}
          {...(sourcesQuery.error instanceof ApiError ? { requestId: sourcesQuery.error.requestId } : {})}
          onRetry={() => void sourcesQuery.refetch()}
        />
      ) : (
        <Card className="overflow-hidden">
          <CardContent className="p-0">
            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  <tr className="border-b border-border text-fg-subtle">
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.name')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.connection')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.status')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.lastIntrospected')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('datasources.created')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('common.actions')}</th>
                  </tr>
                </thead>
                {sourcesQuery.isPending ? (
                  <tbody aria-busy="true">
                    {Array.from({ length: 4 }, (_, i) => (
                      <tr key={i} className="border-b border-border">
                        {Array.from({ length: 6 }, (_, j) => (
                          <td key={j} className="px-3 py-3">
                            <Skeleton className="h-4 w-24" />
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                ) : (
                  <tbody>
                    {(list?.items ?? []).map((source) => {
                      const isSelected = source.id === selectedId
                      return (
                        <tr
                          key={source.id}
                          className={cn('border-b border-border last:border-b-0', isSelected && 'bg-surface-2/50')}
                        >
                          <td className="px-3 py-2.5 font-medium text-fg">{source.name}</td>
                          <td className="px-3 py-2.5">
                            <div className="flex flex-col">
                              <span className="font-mono text-2xs text-fg">{formatConfigTarget(source.config)}</span>
                              <span className="text-2xs text-fg-subtle">{source.config.user}</span>
                            </div>
                          </td>
                          <td className="px-3 py-2.5">
                            <Tooltip>
                              <TooltipTrigger asChild>
                                <Badge variant={STATUS_BADGE_VARIANTS[source.status]}>
                                  {t(STATUS_LABEL_KEYS[source.status])}
                                </Badge>
                              </TooltipTrigger>
                              {source.status === 'error' && source.last_error && (
                                <TooltipContent className="max-w-72">{source.last_error}</TooltipContent>
                              )}
                            </Tooltip>
                          </td>
                          <td className="tabular whitespace-nowrap px-3 py-2.5 text-fg-muted">
                            {source.last_introspected_at
                              ? formatDate(source.last_introspected_at, locale, 'dateTime')
                              : '—'}
                          </td>
                          <td className="tabular whitespace-nowrap px-3 py-2.5 text-fg-muted">
                            {formatDate(source.created_at, locale, 'medium')}
                          </td>
                          <td className="px-3 py-2.5">
                            <div className="flex items-center gap-1">
                              <Button
                                variant="ghost"
                                size="sm"
                                aria-label={t('datasources.viewSchema')}
                                aria-pressed={isSelected}
                                onClick={() => setSelectedId(isSelected ? null : source.id)}
                              >
                                <Eye aria-hidden /> {t('datasources.viewSchema')}
                              </Button>
                              <Button
                                variant="ghost"
                                size="icon"
                                aria-label={t('datasources.introspect')}
                                disabled={introspectMutation.isPending}
                                onClick={() => handleIntrospect(source.id)}
                              >
                                {introspectionPendingFor(source.id) ? (
                                  <Loader2 className="animate-spin" aria-hidden />
                                ) : (
                                  <RefreshCw aria-hidden />
                                )}
                              </Button>
                              <Button
                                variant="ghost"
                                size="icon"
                                aria-label={t('common.edit')}
                                onClick={() => setConnectionDialog({ mode: 'edit', source })}
                              >
                                <Pencil aria-hidden />
                              </Button>
                              <Button
                                variant="ghost"
                                size="icon"
                                aria-label={t('common.delete')}
                                className="text-danger hover:bg-danger-subtle hover:text-danger"
                                onClick={() => setDeleteTarget(source)}
                              >
                                <Trash2 aria-hidden />
                              </Button>
                            </div>
                          </td>
                        </tr>
                      )
                    })}
                    {list && list.items.length === 0 && (
                      <tr>
                        <td colSpan={6} className="p-4">
                          <EmptyState
                            title={t('datasources.empty')}
                            action={{ label: t('datasources.emptyCta'), onClick: () => setConnectionDialog({ mode: 'create' }) }}
                          />
                        </td>
                      </tr>
                    )}
                  </tbody>
                )}
              </table>
            </div>
          </CardContent>
        </Card>
      )}

      {/* Pagination */}
      <div className="flex items-center justify-between gap-2">
        <span className="text-2xs text-fg-muted">
          {t('datasources.pageOf', { page: formatNumber(page), total: formatNumber(pageCount) })}
        </span>
        <div className="flex gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={page <= 1}
            onClick={() => setPage((p) => p - 1)}
          >
            <ChevronLeft className="rtl:-scale-x-100" aria-hidden /> {t('common.prev')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={page >= pageCount}
            onClick={() => setPage((p) => p + 1)}
          >
            {t('common.next')} <ChevronRight className="rtl:-scale-x-100" aria-hidden />
          </Button>
        </div>
      </div>

      {/* Inline schema detail for the selected data source */}
      {selectedSource && (
        <section aria-label={t('datasources.viewSchema')}>
          <DataSourceSchemaView
            source={selectedSource}
            introspectionPending={introspectionPendingFor(selectedSource.id)}
            onIntrospect={handleIntrospect}
            onClose={() => setSelectedId(null)}
          />
        </section>
      )}

      {/* Dialogs mount only while open, so each target starts from a fresh form */}
      {connectionDialog && (
        <DataSourceConnectionDialog
          key={connectionDialog.mode === 'edit' ? connectionDialog.source.id : 'create'}
          mode={connectionDialog.mode}
          source={connectionDialog.mode === 'edit' ? connectionDialog.source : null}
          onClose={() => setConnectionDialog(null)}
          onSaved={handleSaved}
        />
      )}

      <DeleteDataSourceDialog
        target={deleteTarget}
        pending={deleteMutation.isPending}
        onClose={() => setDeleteTarget(null)}
        onSubmit={(id) => deleteMutation.mutate(id)}
      />
    </div>
  )
}

/** Diff summary from the last successful introspection (added/removed/type changes). */
function IntrospectionDiffPanel({ result, onClose }: { result: LastIntrospection; onClose: () => void }) {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)
  return (
    <Card>
      <CardContent className="flex flex-col gap-3 p-4">
        <div className="flex items-center gap-2">
          <h2 className="text-sm font-semibold tracking-tight text-fg">
            {t('datasources.diffTitle', { name: result.name })}
          </h2>
          <span className="text-2xs text-fg-subtle">
            {t('datasources.schemaCaptured', { at: formatDate(result.capturedAt, locale, 'dateTime') })}
          </span>
          <Button size="icon" variant="ghost" className="ms-auto" aria-label={t('common.close')} onClick={onClose}>
            <X aria-hidden />
          </Button>
        </div>
        <DiffList labelKey="datasources.diffAddedTables" tone="success" items={result.diff.added_tables} />
        <DiffList labelKey="datasources.diffRemovedTables" tone="danger" items={result.diff.removed_tables} />
        <DiffList labelKey="datasources.diffAddedColumns" tone="success" items={result.diff.added_columns} />
        <DiffList labelKey="datasources.diffRemovedColumns" tone="danger" items={result.diff.removed_columns} />
        <DiffList
          labelKey="datasources.diffTypeChanges"
          tone="warning"
          items={result.diff.type_changes.map(
            (change) => `${change.table}.${change.column}: ${change.from} → ${change.to}`,
          )}
        />
        {result.warnings.length > 0 && (
          <div
            role="status"
            className="rounded-md border border-warning/30 bg-warning-subtle px-3 py-2 text-2xs text-warning"
          >
            <ul className="list-disc ps-4">
              {result.warnings.map((warning) => (
                <li key={warning}>{warning}</li>
              ))}
            </ul>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function DiffList({
  labelKey,
  tone,
  items,
}: {
  labelKey: string
  tone: 'success' | 'danger' | 'warning'
  items: string[]
}) {
  const { t } = useTranslation()
  if (items.length === 0) return null
  return (
    <div className="flex flex-col gap-1">
      <p className={cn('text-2xs font-semibold', TONE_TEXT_CLASSES[tone])}>{t(labelKey)}</p>
      <ul className="flex flex-wrap gap-1.5">
        {items.map((item) => (
          <li key={item} className="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-2xs text-fg-muted">
            {item}
          </li>
        ))}
      </ul>
    </div>
  )
}

interface DeleteDataSourceDialogProps {
  target: DataSource | null
  pending: boolean
  onClose: () => void
  onSubmit: (id: string) => void
}

function DeleteDataSourceDialog({ target, pending, onClose, onSubmit }: DeleteDataSourceDialogProps) {
  const { t } = useTranslation()
  return (
    <Dialog
      open={target !== null}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="ds-delete-desc" className="max-w-sm">
        {target && (
          <>
            <DialogHeader>
              <DialogTitle>{t('datasources.deleteTitle')}</DialogTitle>
              <DialogDescription id="ds-delete-desc">
                {t('datasources.deleteFor', { name: target.name })}
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button variant="outline" onClick={onClose}>
                {t('common.cancel')}
              </Button>
              <Button variant="destructive" disabled={pending} onClick={() => onSubmit(target.id)}>
                {pending && <Loader2 className="animate-spin" aria-hidden />}
                {t('datasources.deleteSubmit')}
              </Button>
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
