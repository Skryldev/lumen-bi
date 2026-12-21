import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Pin, PinOff, Plus, Trash2, Wand2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { ApiError } from '@/api/client'
import { useListDataSources } from '@/api/generated/data-sources/data-sources'
import { useGetLatestSemanticVersion } from '@/api/generated/semantic/semantic'
import {
  createMetric,
  deleteMetric,
  publishMetric,
  updateMetric,
} from '@/api/generated/metrics/metrics'
import { useListMetrics } from '@/api/generated/metrics/metrics'
import type { CreateMetricRequest, Metric, MetricFormat } from '@/api/generated/model'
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
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { Field, Form, TextField, useFormStatus } from '@/components/forms/form'
import { useSession } from '@/features/auth/session'
import { formatDate } from '@/lib/format/dates'
import { formatMeasure } from '@/lib/format/numbers'

const FORMATS = ['number', 'currency', 'percent'] as const

const metricSchema = z.object({
  name: z.string().trim().min(1).max(120),
  formula: z.string().trim().min(1),
  format: z.enum(FORMATS),
  decimals: z.number().int().min(0).max(10),
})

type MetricFormValues = {
  name: string
  formula: string
  format: (typeof FORMATS)[number]
  decimals: number
}

function describeMetricError(error: unknown, t: (key: string) => string): string {
  if (error instanceof ApiError) {
    if (error.status === 400) return error.message
    if (error.status === 409) return t('metrics.errorDuplicate')
    if (error.status === 404) return t('metrics.errorNotFound')
  }
  return t('metrics.errorSave')
}

function SubmitButton({ label }: { label: string }) {
  const { isSubmitting } = useFormStatus()
  return (
    <Button type="submit" disabled={isSubmitting}>
      {label}
    </Button>
  )
}

type DialogState = { mode: 'create' } | { mode: 'edit'; metric: Metric }

function MetricDialog(props: {
  state: DialogState
  models: { id: string; name: string }[]
  dataSourceId: string
  onClose: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [formError, setFormError] = useState<string | null>(null)
  const [format, setFormat] = useState<MetricFormat>((props.state.mode === 'edit' ? props.state.metric.format : 'number') ?? 'number')
  const editing = props.state.mode === 'edit' ? props.state.metric : undefined

  const submit = async (raw: Record<string, unknown>) => {
    setFormError(null)
    const values = raw as unknown as MetricFormValues
    try {
      if (editing) {
        await updateMetric(editing.id, {
          name: values.name.trim(),
          formula: values.formula.trim(),
          format: values.format,
          decimals: values.decimals,
        })
        toast.success(t('metrics.updatedToast', { name: values.name.trim() }))
      } else {
        const request: CreateMetricRequest = {
          name: values.name.trim(),
          model_id: props.models[0]?.id ?? '',
          formula: values.formula.trim(),
          format: values.format,
          decimals: values.decimals,
        }
        await createMetric(props.dataSourceId, request)
        toast.success(t('metrics.createdToast', { name: values.name.trim() }))
      }
      void queryClient.invalidateQueries({ queryKey: ['listMetrics'] })
      props.onClose()
    } catch (error) {
      setFormError(describeMetricError(error, t))
    }
  }

  const defaultValues: MetricFormValues = {
    name: editing?.name ?? '',
    formula: editing?.formula ?? '',
    format: (editing?.format as MetricFormValues['format']) ?? 'number',
    decimals: editing?.decimals ?? 2,
  }

  return (
    <Dialog open onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{editing ? t('metrics.editTitle') : t('metrics.createTitle')}</DialogTitle>
          <DialogDescription>{t('metrics.dialogDescription')}</DialogDescription>
        </DialogHeader>
        <Form schema={metricSchema} defaultValues={defaultValues} onSubmit={submit}>
          <div className="flex flex-col gap-3">
            <TextField name="name" label={t('metrics.nameLabel')} />
            {!editing && props.models.length > 0 && (
              <p className="text-2xs text-fg-subtle">
                {t('metrics.modelHint', { model: props.models[0]?.name ?? '' })}
              </p>
            )}
            <Field name="formula" label={t('metrics.formulaLabel')} hint={t('metrics.formulaHint')}>
              {({ id, describedBy, value, onChange }) => (
                <input
                  id={id}
                  aria-describedby={describedBy}
                  value={value === undefined ? '' : String(value)}
                  onChange={(event) => onChange(event.target.value)}
                  placeholder="revenue / order_count"
                  className="w-full rounded-md border border-border bg-surface px-2.5 py-2 font-mono text-xs text-fg placeholder:text-fg-subtle focus-visible:outline-2 focus-visible:outline-primary"
                />
              )}
            </Field>
            <div className="grid grid-cols-2 gap-3">
              <Field name="format" label={t('metrics.formatLabel')}>
                {({ id, value, onChange }) => (
                  <Select
                    value={value as string}
                    onValueChange={(next) => {
                      onChange(next)
                      setFormat(next as MetricFormat)
                    }}
                  >
                    <SelectTrigger id={id} aria-label={t('metrics.formatLabel')}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {FORMATS.map((candidate) => (
                        <SelectItem key={candidate} value={candidate}>
                          {t(`metrics.format.${candidate}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              </Field>
              <Field name="decimals" label={t('metrics.decimalsLabel')}>
                {({ id, value, onChange }) => (
                  <input
                    id={id}
                    type="number"
                    min={0}
                    max={10}
                    value={typeof value === 'number' ? value : 2}
                    onChange={(event) => onChange(Number(event.target.value))}
                    className="w-full rounded-md border border-border bg-surface px-2.5 py-2 text-xs text-fg focus-visible:outline-2 focus-visible:outline-primary"
                  />
                )}
              </Field>
            </div>
            {format !== 'number' && (
              <p className="text-2xs text-fg-subtle">{t('metrics.formatPreview')}</p>
            )}
            {formError && (
              <p role="alert" className="text-2xs text-danger">
                {formError}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={props.onClose}>
              {t('common.cancel')}
            </Button>
            <SubmitButton label={editing ? t('metrics.saveSubmit') : t('metrics.createSubmit')} />
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  )
}

/**
 * The metric registry (ADR-0009): governed business calculations over the
 * published layer. Every role that may query may read them; administrators
 * author, publish and remove them. A published metric is queryable by name,
 * exactly like a semantic measure.
 */
export default function MetricsPage() {
  const { t } = useTranslation()
  const { user: me } = useSession()
  const isAdmin = me?.role === 'admin'
  const [dataSourceId, setDataSourceId] = useState('')
  const [dialog, setDialog] = useState<DialogState | null>(null)
  const [pendingDelete, setPendingDelete] = useState<Metric | null>(null)

  const sources = useListDataSources()
  const sourceItems = sources.data?.status === 200 ? sources.data.data.items : []
  const activeSource = dataSourceId || sourceItems[0]?.id || ''

  const layer = useGetLatestSemanticVersion(activeSource, { query: { enabled: activeSource !== '' } })
  const published = layer.data?.status === 200 ? layer.data.data : undefined
  const models = useMemoModels(published)

  const metrics = useListMetrics(activeSource, { query: { enabled: activeSource !== '' } })
  const items = metrics.data?.status === 200 ? metrics.data.data.items : []
  const modelName = (modelId: string): string =>
    published?.models.find((m) => m.id === modelId)?.name ?? ''

  const queryClient = useQueryClient()
  const invalidate = () => {
    if (activeSource) void queryClient.invalidateQueries({ queryKey: ['listMetrics', activeSource] })
  }
  const publish = useMutation({
    mutationFn: (id: string) => publishMetric(id),
    onSuccess: (res) => {
      if (res.status === 200) toast.success(t('metrics.publishedToast'))
      invalidate()
    },
    onError: (error) => toast.error(describeMetricError(error, t)),
  })
  const remove = useMutation({
    mutationFn: (id: string) => deleteMetric(id),
    onSuccess: () => {
      toast.success(t('metrics.deletedToast'))
      setPendingDelete(null)
      invalidate()
    },
    onError: (error) => {
      toast.error(describeMetricError(error, t))
      setPendingDelete(null)
    },
  })

  return (
    <div className="flex flex-col gap-4" data-testid="metrics-page">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="flex flex-col gap-1">
          <h1 className="text-sm font-semibold text-fg">{t('metrics.title')}</h1>
          <p className="text-xs text-fg-muted">{t('metrics.subtitle')}</p>
        </div>
        <div className="flex items-end gap-2">
          <div className="flex flex-col gap-1">
            <Label htmlFor="metrics-ds">{t('metrics.dataSourceLabel')}</Label>
            <Select value={activeSource} onValueChange={setDataSourceId}>
              <SelectTrigger id="metrics-ds" className="w-56" aria-label={t('metrics.dataSourceLabel')}>
                <SelectValue placeholder={t('metrics.pick')} />
              </SelectTrigger>
              <SelectContent>
                {sourceItems.map((source) => (
                  <SelectItem key={source.id} value={source.id}>
                    {source.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {isAdmin && (
            <Button type="button" className="mt-5" disabled={activeSource === ''} onClick={() => setDialog({ mode: 'create' })}>
              <Plus className="size-4" aria-hidden />
              {t('metrics.addButton')}
            </Button>
          )}
        </div>
      </div>

      {metrics.isPending && activeSource !== '' ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : sourceItems.length === 0 ? (
        <EmptyState icon={Wand2} title={t('metrics.noSourcesTitle')} description={t('metrics.noSourcesDescription')} />
      ) : items.length === 0 ? (
        <EmptyState
          icon={Wand2}
          title={t('metrics.emptyTitle')}
          description={isAdmin ? t('metrics.emptyDescriptionAdmin') : t('metrics.emptyDescription')}
        />
      ) : metrics.isError ? (
        <ErrorState title={t('metrics.loadError')} onRetry={() => void metrics.refetch()} />
      ) : (
        <Card>
          <CardContent className="p-4">
            <div className="overflow-x-auto">
              <table className="w-full text-xs">
                <thead>
                  <tr className="border-b border-border text-2xs uppercase tracking-wide text-fg-subtle">
                    <th scope="col" className="p-2 text-start font-medium">{t('metrics.tableName')}</th>
                    <th scope="col" className="p-2 text-start font-medium">{t('metrics.tableFormula')}</th>
                    <th scope="col" className="p-2 text-start font-medium">{t('metrics.tableStatus')}</th>
                    <th scope="col" className="p-2 text-start font-medium">{t('metrics.tableUpdated')}</th>
                    {isAdmin && (
                      <th scope="col" className="p-2 text-start font-medium">
                        <span className="sr-only">{t('metrics.tableActions')}</span>
                      </th>
                    )}
                  </tr>
                </thead>
                <tbody>
                  {items.map((metric) => (
                    <tr key={metric.id} className="border-b border-border last:border-0">
                      <td className="p-2">
                        <span className="font-medium text-fg">{metric.name}</span>
                        <span className="block text-2xs text-fg-subtle">
                          {modelName(metric.model_id)} · {t(`metrics.format.${metric.format}`)}
                        </span>
                      </td>
                      <td className="max-w-56 p-2">
                        <span className="block truncate font-mono text-2xs" title={metric.formula}>{metric.formula}</span>
                      </td>
                      <td className="p-2">
                        <Badge variant={metric.status === 'published' ? 'success' : 'secondary'}>
                          {t(`metrics.status.${metric.status}`)}
                        </Badge>
                        <span className="ms-1 text-2xs text-fg-subtle">v{metric.version}</span>
                      </td>
                      <td className="p-2 text-fg-muted">{formatDate(metric.updated_at, 'en', 'short')}</td>
                      {isAdmin && (
                        <td className="p-2">
                          <div className="flex items-center justify-end gap-1">
                            {metric.status === 'draft' && (
                              <Tooltip>
                                <TooltipTrigger asChild>
                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="sm"
                                    aria-label={t('metrics.publishAction')}
                                    disabled={publish.isPending}
                                    onClick={() => publish.mutate(metric.id)}
                                  >
                                    <Pin className="size-4" aria-hidden />
                                  </Button>
                                </TooltipTrigger>
                                <TooltipContent>{t('metrics.publishAction')}</TooltipContent>
                              </Tooltip>
                            )}
                            {metric.status === 'published' && (
                              <span className="inline-flex p-1 text-fg-subtle" title={t('metrics.publishedHint')}>
                                <PinOff className="size-4" aria-hidden />
                              </span>
                            )}
                            <Tooltip>
                              <TooltipTrigger asChild>
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="sm"
                                  aria-label={t('metrics.editAction')}
                                  onClick={() => setDialog({ mode: 'edit', metric })}
                                >
                                  <Wand2 className="size-4" aria-hidden />
                                </Button>
                              </TooltipTrigger>
                              <TooltipContent>{t('metrics.editAction')}</TooltipContent>
                            </Tooltip>
                            <Tooltip>
                              <TooltipTrigger asChild>
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="sm"
                                  aria-label={t('metrics.deleteAction')}
                                  className="text-danger"
                                  onClick={() => setPendingDelete(metric)}
                                >
                                  <Trash2 className="size-4" aria-hidden />
                                </Button>
                              </TooltipTrigger>
                              <TooltipContent>{t('metrics.deleteAction')}</TooltipContent>
                            </Tooltip>
                          </div>
                        </td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {items.some((m) => m.format === 'currency') && (
              <p className="mt-2 text-2xs text-fg-subtle">
                {formatMeasure(1234.5, { format: 'currency', decimals: 2 })} — {t('metrics.formatPreview')}
              </p>
            )}
          </CardContent>
        </Card>
      )}

      {dialog && (
        <MetricDialog
          state={dialog}
          models={models}
          dataSourceId={activeSource}
          onClose={() => setDialog(null)}
        />
      )}

      <Dialog open={pendingDelete !== null} onOpenChange={(open) => !open && setPendingDelete(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{t('metrics.deleteTitle')}</DialogTitle>
            <DialogDescription>{t('metrics.deleteDescription', { name: pendingDelete?.name ?? '' })}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setPendingDelete(null)}>
              {t('common.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={remove.isPending}
              onClick={() => pendingDelete && remove.mutate(pendingDelete.id)}
            >
              {t('metrics.deleteConfirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

function useMemoModels(published: { models: { id: string; name: string }[] } | undefined) {
  return (published?.models ?? []).map((m) => ({ id: m.id, name: m.name }))
}
