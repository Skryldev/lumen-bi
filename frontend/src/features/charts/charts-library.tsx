import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ChartColumn, Globe, Loader2, Lock, Pencil, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { ApiError } from '@/api/client'
import {
  deleteChart,
  getListChartsQueryKey,
  useListCharts,
} from '@/api/generated/charts/charts'
import type { ChartSummary } from '@/api/generated/model'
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
import { useSession } from '@/features/auth/session'
import { formatDate } from '@/lib/format/dates'
import { formatNumber } from '@/lib/format/numbers'
import { cn } from '@/lib/utils'
import { useUiStore } from '@/stores/ui'
import {
  chartVizLabelKey,
  describeExploreError,
  VISIBILITY_LABEL_KEYS,
} from '@/features/explore/explore-shared'

/**
 * Charts library: every chart visible to the caller (own + workspace) as a
 * card grid. Clicking a card opens it in the Explore builder
 * (/explore?chart=<id>); edit/delete actions appear only for owner or admin.
 */

const PAGE_SIZE = 60

export default function ChartsLibraryPage() {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)
  const navigate = useNavigate()
  const { user } = useSession()
  const isAdmin = user?.role === 'admin'
  const queryClient = useQueryClient()

  const [deleteTarget, setDeleteTarget] = useState<ChartSummary | null>(null)

  const chartsQuery = useListCharts({ page: 1, page_size: PAGE_SIZE })
  const list = chartsQuery.data?.status === 200 ? chartsQuery.data.data : undefined

  const canEdit = (chart: ChartSummary) => chart.owner_id === user?.id || isAdmin === true

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteChart(id),
    onSuccess: (_res, id) => {
      void queryClient.invalidateQueries({ queryKey: getListChartsQueryKey() })
      if (deleteTarget?.id === id) setDeleteTarget(null)
      toast.success(t('charts.deletedToast'))
    },
    onError: (error) => {
      toast.error(describeExploreError(error, t, 'charts.errorDelete'))
    },
  })

  const openChart = (id: string) => navigate(`/explore?chart=${id}`)

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <div>
          <h1 className="text-lg font-semibold tracking-tight">{t('charts.title')}</h1>
          <p className="text-xs text-fg-muted">{t('charts.subtitle')}</p>
        </div>
        {list !== undefined && (
          <Badge variant="secondary" className="ms-auto">
            {formatNumber(list.total)}
          </Badge>
        )}
      </div>

      {chartsQuery.isError ? (
        <ErrorState
          title={t('states.errorTitle')}
          {...(chartsQuery.error instanceof ApiError ? { requestId: chartsQuery.error.requestId } : {})}
          onRetry={() => void chartsQuery.refetch()}
        />
      ) : chartsQuery.isPending ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3" aria-busy="true">
          {Array.from({ length: 6 }, (_, i) => (
            <Card key={i}>
              <CardContent className="flex flex-col gap-2 p-4">
                <Skeleton className="h-4 w-2/3" />
                <Skeleton className="h-3 w-1/2" />
                <Skeleton className="h-3 w-1/3" />
              </CardContent>
            </Card>
          ))}
        </div>
      ) : list === undefined || list.items.length === 0 ? (
        <EmptyState
          icon={ChartColumn}
          title={t('charts.empty')}
          description={t('charts.emptyHint')}
          action={{ label: t('charts.emptyCta'), onClick: () => navigate('/explore') }}
        />
      ) : (
        <ul className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {list.items.map((chart) => (
            <li key={chart.id}>
              <Card
                className={cn(
                  'h-full transition-colors hover:border-primary/40',
                )}
              >
                <CardContent className="flex h-full flex-col gap-2 p-4">
                  <div className="flex items-start gap-2">
                    <button
                      type="button"
                      className="flex min-w-0 flex-1 flex-col items-start gap-1 rounded-md text-start"
                      onClick={() => openChart(chart.id)}
                    >
                      <span className="text-xs font-medium text-fg">{chart.name}</span>
                      <span className="text-2xs text-fg-subtle">
                        {t('charts.updated', { at: formatDate(chart.updated_at, locale, 'medium') })}
                      </span>
                    </button>
                    <span className="flex items-center gap-1">
                      <Badge variant="default">{t(chartVizLabelKey(chart.viz_type))}</Badge>
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <Badge variant="outline">
                            {chart.visibility === 'workspace' ? (
                              <Globe className="size-3" aria-hidden />
                            ) : (
                              <Lock className="size-3" aria-hidden />
                            )}
                            {t(VISIBILITY_LABEL_KEYS[chart.visibility])}
                          </Badge>
                        </TooltipTrigger>
                        <TooltipContent>{t(VISIBILITY_LABEL_KEYS[chart.visibility])}</TooltipContent>
                      </Tooltip>
                    </span>
                  </div>
                  {canEdit(chart) && (
                    <div className="mt-auto flex items-center gap-1 pt-1">
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => openChart(chart.id)}
                        aria-label={t('common.edit')}
                      >
                        <Pencil aria-hidden /> {t('charts.editCta')}
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon"
                        className="ms-auto text-danger hover:bg-danger-subtle hover:text-danger"
                        aria-label={t('common.delete')}
                        onClick={() => setDeleteTarget(chart)}
                      >
                        <Trash2 aria-hidden />
                      </Button>
                    </div>
                  )}
                </CardContent>
              </Card>
            </li>
          ))}
        </ul>
      )}

      <DeleteChartDialog
        target={deleteTarget}
        pending={deleteMutation.isPending}
        onClose={() => setDeleteTarget(null)}
        onSubmit={(id) => deleteMutation.mutate(id)}
      />
    </div>
  )
}

function DeleteChartDialog({
  target,
  pending,
  onClose,
  onSubmit,
}: {
  target: ChartSummary | null
  pending: boolean
  onClose: () => void
  onSubmit: (id: string) => void
}) {
  const { t } = useTranslation()
  return (
    <Dialog
      open={target !== null}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="chart-delete-desc" className="max-w-sm">
        {target && (
          <>
            <DialogHeader>
              <DialogTitle>{t('charts.deleteTitle')}</DialogTitle>
              <DialogDescription id="chart-delete-desc">
                {t('charts.deleteFor', { name: target.name })}
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button variant="outline" onClick={onClose}>
                {t('common.cancel')}
              </Button>
              <Button variant="destructive" disabled={pending} onClick={() => onSubmit(target.id)}>
                {pending && <Loader2 className="animate-spin" aria-hidden />}
                {t('charts.deleteSubmit')}
              </Button>
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
