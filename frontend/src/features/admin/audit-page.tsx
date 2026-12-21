import { ChevronLeft, ChevronRight, Download } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ApiError, getAccessToken } from '@/api/client'
import { getExportAuditEventsUrl, useListAuditEvents } from '@/api/generated/audit/audit'
import type { AuditEvent, ExportAuditEventsParams, ListAuditEventsParams } from '@/api/generated/model'
import { EmptyState, ErrorState } from '@/components/states/state-components'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { formatDate } from '@/lib/format/dates'
import { formatNumber } from '@/lib/format/numbers'
import { useUiStore } from '@/stores/ui'

const PAGE_SIZE = 50

/**
 * Audit log viewer (admin): filterable, paginated event table plus CSV
 * export. The export endpoint needs the bearer header, so it is fetched as
 * a blob with the in-memory access token instead of a plain <a href>.
 */
export default function AuditPage() {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)

  const [page, setPage] = useState(1)
  const [action, setAction] = useState('')
  const [entity, setEntity] = useState('')
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const debouncedAction = useDebouncedValue(action)
  const debouncedEntity = useDebouncedValue(entity)
  const [exporting, setExporting] = useState(false)

  const params: ListAuditEventsParams = {
    page,
    page_size: PAGE_SIZE,
    ...(debouncedAction ? { action: debouncedAction } : {}),
    ...(debouncedEntity ? { entity: debouncedEntity } : {}),
    ...(from ? { from } : {}),
    ...(to ? { to } : {}),
  }
  const eventsQuery = useListAuditEvents(params)
  const list = eventsQuery.data?.status === 200 ? eventsQuery.data.data : undefined
  const total = list?.total ?? 0
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE))

  const exportParams: ExportAuditEventsParams = {
    ...(debouncedAction ? { action: debouncedAction } : {}),
    ...(debouncedEntity ? { entity: debouncedEntity } : {}),
    ...(from ? { from } : {}),
    ...(to ? { to } : {}),
  }

  const exportCsv = async (): Promise<void> => {
    setExporting(true)
    try {
      const token = getAccessToken()
      const res = await fetch(getExportAuditEventsUrl(exportParams), {
        ...(token ? { headers: { Authorization: `Bearer ${token}` } } : {}),
      })
      if (!res.ok) {
        let body: { code?: string; message?: string; request_id?: string } = {}
        try {
          body = (await res.json()) as typeof body
        } catch {
          // Non-JSON error (proxy, network) — keep the empty envelope.
        }
        throw new ApiError(res.status, body)
      }
      const blob = await res.blob()
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = `lumen-audit-${new Date().toISOString().slice(0, 10)}.csv`
      document.body.append(link)
      link.click()
      link.remove()
      URL.revokeObjectURL(url)
    } catch {
      toast.error(t('audit.exportError'))
    } finally {
      setExporting(false)
    }
  }

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-4">
      <div>
        <h1 className="text-lg font-semibold tracking-tight">{t('audit.title')}</h1>
        <p className="text-xs text-fg-muted">{t('audit.subtitle')}</p>
      </div>

      {/* Filter bar */}
      <Card>
        <CardContent className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5 lg:items-end">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="audit-action">{t('audit.action')}</Label>
            <Input
              id="audit-action"
              value={action}
              onChange={(e) => {
                setAction(e.target.value)
                setPage(1)
              }}
              className="font-mono"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="audit-entity">{t('audit.entity')}</Label>
            <Input
              id="audit-entity"
              value={entity}
              onChange={(e) => {
                setEntity(e.target.value)
                setPage(1)
              }}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="audit-from">{t('audit.from')}</Label>
            <Input
              id="audit-from"
              type="date"
              value={from}
              onChange={(e) => {
                setFrom(e.target.value)
                setPage(1)
              }}
              className="tabular"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="audit-to">{t('audit.to')}</Label>
            <Input
              id="audit-to"
              type="date"
              value={to}
              onChange={(e) => {
                setTo(e.target.value)
                setPage(1)
              }}
              className="tabular"
            />
          </div>
          <Button className="justify-self-start lg:justify-self-end" disabled={exporting} onClick={() => void exportCsv()}>
            <Download aria-hidden /> {exporting ? t('audit.exportPreparing') : t('audit.exportCsv')}
          </Button>
        </CardContent>
      </Card>

      {eventsQuery.isError ? (
        <ErrorState
          title={t('states.errorTitle')}
          {...(eventsQuery.error instanceof ApiError ? { requestId: eventsQuery.error.requestId } : {})}
          onRetry={() => void eventsQuery.refetch()}
        />
      ) : (
        <Card className="overflow-hidden">
          <CardContent className="p-0">
            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  <tr className="border-b border-border text-fg-subtle">
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('audit.time')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('audit.actor')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('audit.action')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('audit.entity')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('audit.entityId')}</th>
                    <th scope="col" className="px-3 py-2.5 text-start font-medium">{t('audit.ip')}</th>
                  </tr>
                </thead>
                {eventsQuery.isPending ? (
                  <tbody aria-busy="true">
                    {Array.from({ length: 8 }, (_, i) => (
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
                    {(list?.items ?? []).map((event: AuditEvent) => (
                      <tr key={event.id} className="border-b border-border last:border-b-0">
                        <td className="tabular whitespace-nowrap px-3 py-2.5 text-fg-muted">
                          {formatDate(event.at, locale, 'dateTime')}
                        </td>
                        <td className="px-3 py-2.5 text-fg">{event.actor_email ?? '—'}</td>
                        <td className="px-3 py-2.5">
                          <Badge variant="secondary" className="font-mono">
                            {event.action}
                          </Badge>
                        </td>
                        <td className="px-3 py-2.5 text-fg-muted">{event.entity}</td>
                        <td className="px-3 py-2.5 font-mono text-fg-muted">{event.entity_id ?? '—'}</td>
                        <td className="px-3 py-2.5 font-mono text-fg-muted">{event.ip ?? '—'}</td>
                      </tr>
                    ))}
                    {list && list.items.length === 0 && (
                      <tr>
                        <td colSpan={6} className="p-4">
                          <EmptyState title={t('audit.empty')} />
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
          {t('audit.pageOf', { page: formatNumber(page), total: formatNumber(pageCount) })}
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
    </div>
  )
}
