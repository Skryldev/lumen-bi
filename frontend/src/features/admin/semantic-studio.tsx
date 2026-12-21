import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  ArrowRight,
  Loader2,
  Network,
  Pencil,
  Plus,
  Sparkles,
  Table2,
  Trash2,
  Upload,
} from 'lucide-react'
import { useId, useState } from 'react'
import type { ReactNode } from 'react'
import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { ApiError } from '@/api/client'
import {
  createSemanticDimension,
  createSemanticJoin,
  createSemanticMeasure,
  deleteSemanticDimension,
  deleteSemanticJoin,
  deleteSemanticMeasure,
  deleteSemanticModel,
  generateSemanticDraft,
  getGetLatestSemanticVersionQueryKey,
  getGetSemanticWorkingSetQueryKey,
  publishSemanticSet,
  updateSemanticDimension,
  updateSemanticMeasure,
  updateSemanticModel,
  useGetLatestSemanticVersion,
  useGetSemanticWorkingSet,
} from '@/api/generated/semantic/semantic'
import { useListDataSources } from '@/api/generated/data-sources/data-sources'
import type {
  SemanticMeasurePatchAgg,
  SemanticDimensionCreate,
  SemanticDimensionPatch,
  SemanticDimensionPayload,
  SemanticJoinCreate,
  SemanticMeasureCreate,
  SemanticMeasurePatch,
  SemanticMeasurePayload,
  SemanticModelPatch,
  SemanticModelPayload,
} from '@/api/generated/model'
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
import { Textarea } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { Field, Form, TextField, useFormStatus } from '@/components/forms/form'
import { formatNumber } from '@/lib/format/numbers'
import { nameSchema } from '@/lib/validation'
import { cn } from '@/lib/utils'
import {
  AGG_LABEL_KEYS,
  AGGS,
  CARDINALITIES,
  CARDINALITY_LABEL_KEYS,
  CREATED_TOAST_KEYS,
  DELETED_TOAST_KEYS,
  DELETE_FOR_KEYS,
  DELETE_TITLE_KEYS,
  DIMENSION_TYPES,
  DIMENSION_TYPE_LABEL_KEYS,
  JOIN_TYPES,
  JOIN_TYPE_LABEL_KEYS,
  MEASURE_FORMATS,
  MEASURE_FORMAT_LABEL_KEYS,
  UPDATED_TOAST_KEYS,
  checkExpression,
  describeSemanticError,
  dimensionTypeBadge,
  formatBilingualLabel,
  formatJoinTarget,
  joinCardinalityBadge,
  joinTypeBadge,
  measureModeBadge,
  parseAgg,
  parseDimensionType,
  parseMeasureFormat,
  summarizeModelSet,
} from './semantic-shared'
import type { SemanticBadge, SemanticDeleteTarget, SemanticSavedKind } from './semantic-shared'

/**
 * Semantic Model Studio: one data source at a time, showing its working
 * (draft) model set — models with dimensions/measures/joins, draft
 * generation from the latest schema snapshot, and publishing immutable
 * versions. Every mutation invalidates the working-set + latest-version
 * queries; 401/403 surface as mapped toasts, 400 validation/DSL errors
 * inline in their dialog, 409 (duplicate model name) inline in the model
 * dialog.
 */

const SELECT_PAGE_SIZE = 200

const optionalText = z.string().max(200, 'validation.nameLength')

const modelEditSchema = z.object({
  name: nameSchema,
  label_en: optionalText,
  label_fa: optionalText,
  description: z.string().max(500, 'validation.nameLength'),
  hidden: z.boolean(),
})
type ModelEditValues = z.infer<typeof modelEditSchema>

const dimensionSchema = z.object({
  name: nameSchema,
  label_en: optionalText,
  label_fa: optionalText,
  type: z.enum(DIMENSION_TYPES),
  column: z.string().min(1, 'validation.required'),
  format: z.string().max(100, 'validation.nameLength'),
  hidden: z.boolean(),
})
type DimensionValues = z.infer<typeof dimensionSchema>

const MEASURE_FORMAT_OPTIONS = [...MEASURE_FORMATS, 'none'] as const

const measureSchema = z
  .object({
    name: nameSchema,
    label_en: optionalText,
    label_fa: optionalText,
    mode: z.enum(['aggregation', 'derived']),
    agg: z.enum(AGGS),
    column: z.string(),
    derived: z.string(),
    format: z.enum(MEASURE_FORMAT_OPTIONS),
    decimals: z.string(),
    hidden: z.boolean(),
  })
  .superRefine((values, ctx) => {
    if (values.mode === 'aggregation' && values.agg !== 'count' && values.column.trim() === '') {
      ctx.addIssue({ code: 'custom', path: ['column'], message: 'validation.required' })
    }
    if (values.mode === 'derived') {
      // Same surface rules as the server grammar; the authoritative check
      // happens on save and its message is shown inline under the field.
      const check = checkExpression(values.derived)
      if (!check.ok) ctx.addIssue({ code: 'custom', path: ['derived'], message: check.key })
    }
    if (values.decimals !== '') {
      const decimals = Number(values.decimals)
      if (!Number.isInteger(decimals) || decimals < 0 || decimals > 6) {
        ctx.addIssue({ code: 'custom', path: ['decimals'], message: 'semantic.decimalsInvalid' })
      }
    }
  })
type MeasureValues = z.infer<typeof measureSchema>

const joinSchema = z.object({
  to_model_id: z.string().min(1, 'validation.required'),
  type: z.enum(JOIN_TYPES),
  cardinality: z.enum(CARDINALITIES),
  from_column: z.string().min(1, 'validation.required'),
  to_column: z.string().min(1, 'validation.required'),
})
type JoinValues = z.infer<typeof joinSchema>

type MeasureSaveResponse =
  | Awaited<ReturnType<typeof createSemanticMeasure>>
  | Awaited<ReturnType<typeof updateSemanticMeasure>>

interface MeasureMutationInput {
  values: MeasureValues
  /** Present in edit mode, null when creating. */
  measureId: string | null
}

type MeasureMode = MeasureValues['mode']

interface EntityDialogBaseProps {
  onClose: () => void
  onSaved: (kind: SemanticSavedKind, createdName: string | null) => void
}

/** "schema.table" for display, omitting an empty schema part. */
function formatModelTable(model: SemanticModelPayload): string {
  return model.table_schema !== '' ? `${model.table_schema}.${model.table_name}` : model.table_name
}

/**
 * Admin semantic model studio. Source selector on top; model list on the
 * left; the selected model's dimensions, measures and joins on the right;
 * draft generation and publishing in the toolbar.
 */
export default function SemanticStudioPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const [selectedSourceId, setSelectedSourceId] = useState<string | null>(null)
  const [selectedModelId, setSelectedModelId] = useState<string | null>(null)
  const [modelDialogTarget, setModelDialogTarget] = useState<SemanticModelPayload | null>(null)
  const [dimensionDialog, setDimensionDialog] = useState<{
    modelId: string
    dimension: SemanticDimensionPayload | null
  } | null>(null)
  const [measureDialog, setMeasureDialog] = useState<{
    modelId: string
    measure: SemanticMeasurePayload | null
  } | null>(null)
  const [joinDialogModel, setJoinDialogModel] = useState<SemanticModelPayload | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<SemanticDeleteTarget | null>(null)
  const [draftConfirmOpen, setDraftConfirmOpen] = useState(false)
  const [publishConfirmOpen, setPublishConfirmOpen] = useState(false)

  const sourcesQuery = useListDataSources({ page: 1, page_size: SELECT_PAGE_SIZE })
  const sources = sourcesQuery.data?.status === 200 ? sourcesQuery.data.data.items : []

  const dsId = selectedSourceId ?? ''
  const workingQuery = useGetSemanticWorkingSet(dsId, { query: { enabled: selectedSourceId !== null } })
  const versionQuery = useGetLatestSemanticVersion(dsId, { query: { enabled: selectedSourceId !== null } })

  const workingSet = workingQuery.data?.status === 200 ? workingQuery.data.data : undefined
  const publishedVersion = versionQuery.data?.status === 200 ? versionQuery.data.data : undefined

  const models = workingSet?.models ?? []
  const modelNameById = new Map(models.map((model) => [model.id, model.name]))
  const selectedModel =
    selectedModelId !== null ? (models.find((model) => model.id === selectedModelId) ?? null) : null
  const modelDimensions = workingSet?.dimensions.filter((d) => d.model_id === selectedModelId) ?? []
  const modelMeasures = workingSet?.measures.filter((m) => m.model_id === selectedModelId) ?? []
  const modelJoins = workingSet?.joins.filter((j) => j.model_id === selectedModelId) ?? []

  const invalidateSemantic = () => {
    // These two keys cover every list/detail query for this source.
    void queryClient.invalidateQueries({ queryKey: getGetSemanticWorkingSetQueryKey(dsId) })
    void queryClient.invalidateQueries({ queryKey: getGetLatestSemanticVersionQueryKey(dsId) })
  }

  const draftMutation = useMutation({
    mutationFn: (id: string) => generateSemanticDraft(id),
    onSuccess: (res, id) => {
      if (res.status !== 200) return
      const summary = summarizeModelSet(res.data)
      void queryClient.invalidateQueries({ queryKey: getGetSemanticWorkingSetQueryKey(id) })
      void queryClient.invalidateQueries({ queryKey: getGetLatestSemanticVersionQueryKey(id) })
      setDraftConfirmOpen(false)
      setSelectedModelId(null) // the working set was replaced wholesale
      toast.success(
        t('semantic.draftDoneToast', {
          models: formatNumber(summary.models),
          dimensions: formatNumber(summary.dimensions),
          measures: formatNumber(summary.measures),
          joins: formatNumber(summary.joins),
        }),
      )
    },
    onError: (error) => {
      toast.error(describeSemanticError(error, t, 'semantic.errorDraft'))
    },
  })

  const publishMutation = useMutation({
    mutationFn: (id: string) => publishSemanticSet(id),
    onSuccess: (res, id) => {
      if (res.status !== 201) return
      void queryClient.invalidateQueries({ queryKey: getGetSemanticWorkingSetQueryKey(id) })
      void queryClient.invalidateQueries({ queryKey: getGetLatestSemanticVersionQueryKey(id) })
      setPublishConfirmOpen(false)
      toast.success(t('semantic.publishDoneToast', { version: formatNumber(res.data.number) }))
    },
    onError: (error) => {
      toast.error(describeSemanticError(error, t, 'semantic.errorPublish'))
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (target: SemanticDeleteTarget) => {
      switch (target.kind) {
        case 'model':
          return deleteSemanticModel(target.id)
        case 'dimension':
          return deleteSemanticDimension(target.id)
        case 'measure':
          return deleteSemanticMeasure(target.id)
        case 'join':
          return deleteSemanticJoin(target.id)
      }
    },
    onSuccess: (_res, target) => {
      invalidateSemantic()
      if (target.kind === 'model' && selectedModelId === target.id) setSelectedModelId(null)
      setDeleteTarget(null)
      toast.success(t(DELETED_TOAST_KEYS[target.kind]))
    },
    onError: (error) => {
      toast.error(describeSemanticError(error, t, 'semantic.errorDelete'))
    },
  })

  const handleSaved = (kind: SemanticSavedKind, createdName: string | null) => {
    invalidateSemantic()
    setModelDialogTarget(null)
    setDimensionDialog(null)
    setMeasureDialog(null)
    setJoinDialogModel(null)
    if (createdName !== null) {
      toast.success(t(CREATED_TOAST_KEYS[kind], { name: createdName }))
    } else {
      toast.success(t(UPDATED_TOAST_KEYS[kind]))
    }
  }

  const selectSource = (id: string) => {
    setSelectedSourceId(id)
    setSelectedModelId(null)
  }

  const sourceSelectId = useId()

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <div>
          <h1 className="text-lg font-semibold tracking-tight">{t('semantic.title')}</h1>
          <p className="text-xs text-fg-muted">{t('semantic.subtitle')}</p>
        </div>
        {selectedSourceId !== null && (
          <div className="ms-auto flex flex-wrap items-center gap-2">
            {publishedVersion && (
              <Badge variant="success">
                {t('semantic.publishedBadge', { version: formatNumber(publishedVersion.number) })}
              </Badge>
            )}
            <Button
              size="sm"
              variant="outline"
              disabled={draftMutation.isPending}
              onClick={() => setDraftConfirmOpen(true)}
            >
              {draftMutation.isPending ? (
                <Loader2 className="animate-spin" aria-hidden />
              ) : (
                <Sparkles aria-hidden />
              )}
              {t('semantic.generateDraft')}
            </Button>
            <Button
              size="sm"
              disabled={publishMutation.isPending}
              onClick={() => setPublishConfirmOpen(true)}
            >
              {publishMutation.isPending ? (
                <Loader2 className="animate-spin" aria-hidden />
              ) : (
                <Upload aria-hidden />
              )}
              {t('semantic.publish')}
            </Button>
          </div>
        )}
      </div>

      {/* Data source selector — the studio works on one source at a time */}
      <Card>
        <CardContent className="flex flex-wrap items-center gap-3 p-4">
          <Label htmlFor={sourceSelectId}>{t('semantic.selectSource')}</Label>
          <Select value={selectedSourceId ?? undefined} onValueChange={selectSource}>
            <SelectTrigger id={sourceSelectId} className="w-64">
              <SelectValue placeholder={t('semantic.selectSourcePlaceholder')} />
            </SelectTrigger>
            <SelectContent>
              {sources.map((source) => (
                <SelectItem key={source.id} value={source.id}>
                  {source.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {sourcesQuery.isPending && (
            <Loader2 className="size-4 animate-spin text-fg-subtle" aria-hidden />
          )}
        </CardContent>
      </Card>

      {selectedSourceId === null ? (
        <EmptyState
          icon={Network}
          title={t('semantic.emptyNoSource')}
          description={t('semantic.emptyNoSourceHint')}
        />
      ) : workingQuery.isError ? (
        <ErrorState
          title={t('states.errorTitle')}
          {...(workingQuery.error instanceof ApiError ? { requestId: workingQuery.error.requestId } : {})}
          onRetry={() => void workingQuery.refetch()}
        />
      ) : (
        <div className="flex flex-col gap-4 lg:flex-row lg:items-start">
          {/* Model list */}
          <Card className="w-full shrink-0 lg:w-80">
            <CardContent className="p-0">
              <div className="flex items-center gap-2 border-b border-border px-3 py-2.5">
                <Network className="size-4 text-fg-subtle" aria-hidden />
                <h2 className="text-sm font-semibold tracking-tight">{t('semantic.modelsTitle')}</h2>
                {models.length > 0 && (
                  <Badge variant="secondary">{formatNumber(models.length)}</Badge>
                )}
              </div>
              {workingQuery.isPending ? (
                <div className="flex flex-col gap-2 p-3" aria-busy="true">
                  {Array.from({ length: 4 }, (_, i) => (
                    <Skeleton key={i} className="h-14 w-full" />
                  ))}
                </div>
              ) : models.length === 0 ? (
                <div className="p-3">
                  <EmptyState
                    icon={Sparkles}
                    title={t('semantic.modelsEmpty')}
                    description={t('semantic.modelsEmptyHint')}
                    action={{ label: t('semantic.generateDraft'), onClick: () => setDraftConfirmOpen(true) }}
                    className="border-0 py-6"
                  />
                </div>
              ) : (
                <ul className="flex flex-col">
                  {models.map((model) => {
                    const isSelected = model.id === selectedModelId
                    return (
                      <li
                        key={model.id}
                        className={cn('border-b border-border last:border-b-0', isSelected && 'bg-surface-2/50')}
                      >
                        <div className="flex items-start gap-1 p-1.5">
                          <button
                            type="button"
                            className="flex min-w-0 flex-1 flex-col gap-0.5 rounded-md p-1.5 text-start hover:bg-surface-2"
                            aria-pressed={isSelected}
                            onClick={() => setSelectedModelId(isSelected ? null : model.id)}
                          >
                            <span className="flex items-center gap-1.5">
                              <span className="truncate text-xs font-medium text-fg">{model.name}</span>
                              {model.hidden === true && (
                                <Badge variant="warning">{t('semantic.hidden')}</Badge>
                              )}
                            </span>
                            <span className="truncate font-mono text-2xs text-fg-subtle">
                              {formatModelTable(model)}
                            </span>
                            <span className="truncate text-2xs text-fg-muted">
                              {formatBilingualLabel(model.label_en, model.label_fa)}
                            </span>
                            {model.default_time_dimension !== undefined &&
                              model.default_time_dimension !== '' && (
                                <span className="truncate text-2xs text-fg-subtle">
                                  {t('semantic.defaultTimeDimension')}:{' '}
                                  <span className="font-mono">{model.default_time_dimension}</span>
                                </span>
                              )}
                          </button>
                          <div className="flex items-center gap-0.5 pt-1.5">
                            <Button
                              variant="ghost"
                              size="icon"
                              aria-label={t('common.edit')}
                              onClick={() => setModelDialogTarget(model)}
                            >
                              <Pencil aria-hidden />
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon"
                              aria-label={t('common.delete')}
                              className="text-danger hover:bg-danger-subtle hover:text-danger"
                              onClick={() =>
                                setDeleteTarget({ kind: 'model', id: model.id, name: model.name })
                              }
                            >
                              <Trash2 aria-hidden />
                            </Button>
                          </div>
                        </div>
                      </li>
                    )
                  })}
                </ul>
              )}
            </CardContent>
          </Card>

          {/* Selected model detail */}
          <div className="flex min-w-0 flex-1 flex-col gap-4">
            {selectedModel === null ? (
              <EmptyState icon={Table2} title={t('semantic.detailEmpty')} />
            ) : (
              <>
                <DetailTableCard
                  title={t('semantic.dimensionsTitle')}
                  addActionLabel={t('semantic.addDimension')}
                  onAdd={() => setDimensionDialog({ modelId: selectedModel.id, dimension: null })}
                  emptyText={t('semantic.noDimensions')}
                  headCells={[
                    t('semantic.name'),
                    t('semantic.labels'),
                    t('semantic.type'),
                    t('semantic.column'),
                    t('semantic.hidden'),
                  ]}
                  rows={modelDimensions.map((dimension) => (
                    <tr key={dimension.id} className="border-b border-border last:border-b-0">
                      <td className="px-3 py-2 font-medium text-fg">{dimension.name}</td>
                      <td className="px-3 py-2 text-fg-muted">
                        {formatBilingualLabel(dimension.label_en, dimension.label_fa)}
                      </td>
                      <td className="px-3 py-2">
                        <div className="flex flex-wrap items-center gap-1">
                          <SemanticBadgeView badge={dimensionTypeBadge(dimension.type)} />
                          {dimension.format !== undefined && dimension.format !== '' && (
                            <Badge variant="outline">{dimension.format}</Badge>
                          )}
                        </div>
                      </td>
                      <td className="px-3 py-2 font-mono text-2xs text-fg-muted">{dimension.column}</td>
                      <td className="px-3 py-2">
                        {dimension.hidden === true ? (
                          <Badge variant="warning">{t('semantic.hidden')}</Badge>
                        ) : (
                          <span className="text-fg-subtle">—</span>
                        )}
                      </td>
                      <td className="px-3 py-2">
                        <div className="flex items-center gap-0.5">
                          <Button
                            variant="ghost"
                            size="icon"
                            aria-label={t('common.edit')}
                            onClick={() =>
                              setDimensionDialog({ modelId: selectedModel.id, dimension })
                            }
                          >
                            <Pencil aria-hidden />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon"
                            aria-label={t('common.delete')}
                            className="text-danger hover:bg-danger-subtle hover:text-danger"
                            onClick={() =>
                              setDeleteTarget({ kind: 'dimension', id: dimension.id, name: dimension.name })
                            }
                          >
                            <Trash2 aria-hidden />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  ))}
                />

                <DetailTableCard
                  title={t('semantic.measuresTitle')}
                  addActionLabel={t('semantic.addMeasure')}
                  onAdd={() => setMeasureDialog({ modelId: selectedModel.id, measure: null })}
                  emptyText={t('semantic.noMeasures')}
                  headCells={[
                    t('semantic.name'),
                    t('semantic.labels'),
                    t('semantic.type'),
                    t('semantic.column'),
                    t('semantic.hidden'),
                  ]}
                  rows={modelMeasures.map((measure) => (
                    <tr key={measure.id} className="border-b border-border last:border-b-0">
                      <td className="px-3 py-2 font-medium text-fg">{measure.name}</td>
                      <td className="px-3 py-2 text-fg-muted">
                        {formatBilingualLabel(measure.label_en, measure.label_fa)}
                      </td>
                      <td className="px-3 py-2">
                        <div className="flex flex-wrap items-center gap-1">
                          <SemanticBadgeView badge={measureModeBadge(measure)} />
                          {measure.format !== undefined && measure.format !== '' && (
                            <FormatBadge format={measure.format} />
                          )}
                        </div>
                      </td>
                      <td className="px-3 py-2 font-mono text-2xs text-fg-muted">
                        {measure.derived !== undefined && measure.derived !== ''
                          ? measure.derived
                          : (measure.column ?? '—')}
                      </td>
                      <td className="px-3 py-2">
                        {measure.hidden === true ? (
                          <Badge variant="warning">{t('semantic.hidden')}</Badge>
                        ) : (
                          <span className="text-fg-subtle">—</span>
                        )}
                      </td>
                      <td className="px-3 py-2">
                        <div className="flex items-center gap-0.5">
                          <Button
                            variant="ghost"
                            size="icon"
                            aria-label={t('common.edit')}
                            onClick={() => setMeasureDialog({ modelId: selectedModel.id, measure })}
                          >
                            <Pencil aria-hidden />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon"
                            aria-label={t('common.delete')}
                            className="text-danger hover:bg-danger-subtle hover:text-danger"
                            onClick={() =>
                              setDeleteTarget({ kind: 'measure', id: measure.id, name: measure.name })
                            }
                          >
                            <Trash2 aria-hidden />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  ))}
                />

                {/* Per-model join list */}
                <Card>
                  <CardContent className="p-0">
                    <div className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2.5">
                      <h2 className="text-sm font-semibold tracking-tight">{t('semantic.joinsTitle')}</h2>
                      {models.length >= 2 && (
                        <Button
                          size="sm"
                          variant="outline"
                          className="ms-auto"
                          onClick={() => setJoinDialogModel(selectedModel)}
                        >
                          <Plus aria-hidden /> {t('semantic.addJoin')}
                        </Button>
                      )}
                    </div>
                    {modelJoins.length === 0 ? (
                      <p className="px-3 py-4 text-2xs text-fg-muted">{t('semantic.noJoins')}</p>
                    ) : (
                      <ul className="flex flex-col">
                        {modelJoins.map((join) => {
                          const toName = modelNameById.get(join.to_model_id) ?? join.to_model_id
                          return (
                            <li
                              key={join.id}
                              className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2 last:border-b-0"
                            >
                              <ArrowRight className="size-3.5 shrink-0 text-fg-subtle rtl:-scale-x-100" aria-hidden />
                              <span className="font-mono text-2xs text-fg">
                                {formatJoinTarget(join, toName)}
                              </span>
                              <SemanticBadgeView badge={joinTypeBadge(join)} />
                              <SemanticBadgeView badge={joinCardinalityBadge(join)} />
                              <Button
                                variant="ghost"
                                size="icon"
                                className="ms-auto text-danger hover:bg-danger-subtle hover:text-danger"
                                aria-label={t('common.delete')}
                                onClick={() =>
                                  setDeleteTarget({ kind: 'join', id: join.id, name: formatJoinTarget(join, toName) })
                                }
                              >
                                <Trash2 aria-hidden />
                              </Button>
                            </li>
                          )
                        })}
                      </ul>
                    )}
                  </CardContent>
                </Card>
              </>
            )}
          </div>
        </div>
      )}

      {/* Dialogs mount only while open, so each target starts from a fresh form */}
      {modelDialogTarget && (
        <ModelEditDialog
          key={modelDialogTarget.id}
          model={modelDialogTarget}
          onClose={() => setModelDialogTarget(null)}
          onSaved={handleSaved}
        />
      )}
      {dimensionDialog && (
        <DimensionDialog
          key={dimensionDialog.dimension?.id ?? 'create'}
          modelId={dimensionDialog.modelId}
          dimension={dimensionDialog.dimension}
          onClose={() => setDimensionDialog(null)}
          onSaved={handleSaved}
        />
      )}
      {measureDialog && (
        <MeasureDialog
          key={measureDialog.measure?.id ?? 'create'}
          modelId={measureDialog.modelId}
          measure={measureDialog.measure}
          onClose={() => setMeasureDialog(null)}
          onSaved={handleSaved}
        />
      )}
      {joinDialogModel && (
        <JoinDialog
          key={joinDialogModel.id}
          model={joinDialogModel}
          models={models}
          onClose={() => setJoinDialogModel(null)}
          onSaved={handleSaved}
        />
      )}

      <ConfirmDeleteDialog
        target={deleteTarget}
        pending={deleteMutation.isPending}
        onClose={() => setDeleteTarget(null)}
        onSubmit={(target) => deleteMutation.mutate(target)}
      />
      <GenerateDraftDialog
        open={draftConfirmOpen}
        pending={draftMutation.isPending}
        onClose={() => setDraftConfirmOpen(false)}
        onSubmit={() => draftMutation.mutate(dsId)}
      />
      <PublishDialog
        open={publishConfirmOpen}
        pending={publishMutation.isPending}
        onClose={() => setPublishConfirmOpen(false)}
        onSubmit={() => publishMutation.mutate(dsId)}
      />
    </div>
  )
}

/** Detail card with a header row, an add action and a table from `rows`. */
function DetailTableCard({
  title,
  addActionLabel,
  onAdd,
  emptyText,
  headCells,
  rows,
}: {
  title: string
  addActionLabel: string
  onAdd: () => void
  emptyText: string
  headCells: string[]
  rows: ReactNode
}) {
  const { t } = useTranslation()
  const isEmpty = Array.isArray(rows) && rows.length === 0
  return (
    <Card>
      <CardContent className="p-0">
        <div className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2.5">
          <h2 className="text-sm font-semibold tracking-tight">{title}</h2>
          <Button size="sm" variant="outline" className="ms-auto" onClick={onAdd}>
            <Plus aria-hidden /> {addActionLabel}
          </Button>
        </div>
        {isEmpty ? (
          <p className="px-3 py-4 text-2xs text-fg-muted">{emptyText}</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-xs">
              <thead>
                <tr className="border-b border-border text-fg-subtle">
                  {headCells.map((cell) => (
                    <th key={cell} scope="col" className="px-3 py-2 text-start font-medium">
                      {cell}
                    </th>
                  ))}
                  <th scope="col" className="px-3 py-2 text-start font-medium">
                    {t('common.actions')}
                  </th>
                </tr>
              </thead>
              <tbody>{rows}</tbody>
            </table>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

/** Badge whose label is either an i18n key or a raw server string. */
function SemanticBadgeView({ badge }: { badge: SemanticBadge }) {
  const { t } = useTranslation()
  if (badge.kind === 'raw' && badge.text === '') return null
  return <Badge variant={badge.variant}>{badge.kind === 'key' ? t(badge.key) : badge.text}</Badge>
}

/** Format badge for a measure row (known enum → label, else the raw string). */
function FormatBadge({ format }: { format: string }) {
  const { t } = useTranslation()
  const parsed = parseMeasureFormat(format)
  return <Badge variant="outline">{parsed ? t(MEASURE_FORMAT_LABEL_KEYS[parsed]) : format}</Badge>
}

function SubmitButton({ label, pending }: { label: string; pending?: boolean }) {
  const { isSubmitting } = useFormStatus()
  return (
    <Button type="submit" disabled={isSubmitting || pending}>
      {(isSubmitting || pending === true) && <Loader2 className="animate-spin" aria-hidden />}
      {label}
    </Button>
  )
}

/** Hidden flag as a switch, shared by the model/dimension/measure dialogs. */
function HiddenField() {
  const { t } = useTranslation()
  return (
    <Field name="hidden" label={t('semantic.hidden')}>
      {({ id, value, onChange }) => (
        <div className="flex h-9 items-center">
          <Switch
            id={id}
            checked={value === true}
            onCheckedChange={(checked) => onChange(checked)}
            aria-label={t('semantic.hidden')}
          />
        </div>
      )}
    </Field>
  )
}

/**
 * Edit dialog for one model: identity, bilingual labels, description and the
 * hidden flag. 409 (duplicate name within the source) and 400 surface inline.
 */
function ModelEditDialog({ model, onClose, onSaved }: { model: SemanticModelPayload } & EntityDialogBaseProps) {
  const { t } = useTranslation()
  const [formError, setFormError] = useState<string | null>(null)

  const updateMutation = useMutation({
    mutationFn: (patch: SemanticModelPatch) => updateSemanticModel(model.id, patch),
    onSuccess: (res) => {
      if (res.status === 200) onSaved('model', null)
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) {
        setFormError(t('semantic.modelNameTaken'))
        return
      }
      if (error instanceof ApiError && error.status === 400) {
        setFormError(error.message)
        return
      }
      toast.error(describeSemanticError(error, t, 'semantic.errorSave'))
    },
  })

  const handleSubmit = (values: ModelEditValues) => {
    setFormError(null)
    // Labels/description are always sent so clearing them works via "".
    updateMutation.mutate({
      name: values.name.trim(),
      label_en: values.label_en.trim(),
      label_fa: values.label_fa.trim(),
      description: values.description.trim(),
      hidden: values.hidden,
    })
  }

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="semantic-model-desc" className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t('semantic.modelEditTitle')}</DialogTitle>
          <DialogDescription id="semantic-model-desc">
            {t('semantic.table')}: <span className="font-mono">{formatModelTable(model)}</span>
          </DialogDescription>
        </DialogHeader>
        <Form
          schema={modelEditSchema}
          defaultValues={{
            name: model.name,
            label_en: model.label_en ?? '',
            label_fa: model.label_fa ?? '',
            description: model.description ?? '',
            hidden: model.hidden === true,
          }}
          onSubmit={handleSubmit}
          className="flex flex-col gap-3"
        >
          <TextField name="name" label={t('semantic.name')} />
          <div className="grid grid-cols-2 gap-3">
            <TextField name="label_en" label={t('semantic.labelEn')} />
            <TextField name="label_fa" label={t('semantic.labelFa')} />
          </div>
          <TextField name="description" label={t('semantic.description')} />
          <HiddenField />
          {formError !== null && (
            <p role="alert" className="text-2xs text-danger">
              {formError}
            </p>
          )}
          <DialogFooter>
            <Button variant="outline" onClick={onClose}>
              {t('common.cancel')}
            </Button>
            <SubmitButton label={t('common.save')} pending={updateMutation.isPending} />
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  )
}

interface DimensionDialogProps {
  modelId: string
  dimension: SemanticDimensionPayload | null
}

/** Create/edit dialog for one dimension of the model. */
function DimensionDialog({ modelId, dimension, onClose, onSaved }: DimensionDialogProps & EntityDialogBaseProps) {
  const { t } = useTranslation()
  const editMode = dimension !== null
  const [formError, setFormError] = useState<string | null>(null)

  const handleMutationError = (error: unknown) => {
    if (error instanceof ApiError && error.status === 400) {
      setFormError(error.message)
      return
    }
    toast.error(describeSemanticError(error, t, 'semantic.errorSave'))
  }

  const createMutation = useMutation({
    mutationFn: (payload: SemanticDimensionCreate) => createSemanticDimension(payload),
    onSuccess: (res) => {
      if (res.status === 201) onSaved('dimension', res.data.name)
    },
    onError: handleMutationError,
  })

  const updateMutation = useMutation({
    mutationFn: (input: { id: string; patch: SemanticDimensionPatch }) =>
      updateSemanticDimension(input.id, input.patch),
    onSuccess: (res) => {
      if (res.status === 200) onSaved('dimension', null)
    },
    onError: handleMutationError,
  })

  const pending = createMutation.isPending || updateMutation.isPending

  const handleSubmit = (values: DimensionValues) => {
    setFormError(null)
    if (editMode && dimension !== null) {
      // Always-sent fields let edits clear labels/format via "".
      updateMutation.mutate({
        id: dimension.id,
        patch: {
          name: values.name.trim(),
          label_en: values.label_en.trim(),
          label_fa: values.label_fa.trim(),
          type: values.type,
          column: values.column.trim(),
          format: values.format.trim(),
          hidden: values.hidden,
        },
      })
    } else {
      const payload: SemanticDimensionCreate = {
        model_id: modelId,
        name: values.name.trim(),
        label_en: values.label_en.trim(),
        label_fa: values.label_fa.trim(),
        type: values.type,
        column: values.column.trim(),
        hidden: values.hidden,
      }
      if (values.format.trim() !== '') payload.format = values.format.trim()
      createMutation.mutate(payload)
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="semantic-dimension-desc" className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t(editMode ? 'semantic.dimensionEditTitle' : 'semantic.dimensionCreateTitle')}</DialogTitle>
          <DialogDescription id="semantic-dimension-desc">{t('semantic.dimensionsTitle')}</DialogDescription>
        </DialogHeader>
        <Form
          schema={dimensionSchema}
          defaultValues={
            editMode
              ? {
                  name: dimension.name,
                  label_en: dimension.label_en ?? '',
                  label_fa: dimension.label_fa ?? '',
                  type: parseDimensionType(dimension.type) ?? 'string',
                  column: dimension.column,
                  format: dimension.format ?? '',
                  hidden: dimension.hidden === true,
                }
              : { name: '', label_en: '', label_fa: '', type: 'string', column: '', format: '', hidden: false }
          }
          onSubmit={handleSubmit}
          className="flex flex-col gap-3"
        >
          <TextField name="name" label={t('semantic.name')} />
          <div className="grid grid-cols-2 gap-3">
            <TextField name="label_en" label={t('semantic.labelEn')} />
            <TextField name="label_fa" label={t('semantic.labelFa')} />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <EnumSelectField
              name="type"
              label={t('semantic.type')}
              options={DIMENSION_TYPES}
              labelFor={(option) => DIMENSION_TYPE_LABEL_KEYS[option]}
            />
            <TextField name="column" label={t('semantic.column')} />
          </div>
          <TextField name="format" label={t('semantic.format')} />
          <HiddenField />
          {formError !== null && (
            <p role="alert" className="text-2xs text-danger">
              {formError}
            </p>
          )}
          <DialogFooter>
            <Button variant="outline" onClick={onClose}>
              {t('common.cancel')}
            </Button>
            <SubmitButton label={t('common.save')} pending={pending} />
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  )
}

/** Enum select bound to a Field (label options resolved via labelFor). */
function EnumSelectField<T extends string>({
  name,
  label,
  options,
  labelFor,
}: {
  name: string
  label: string
  options: readonly T[]
  labelFor: (option: T) => string
}) {
  const { t } = useTranslation()
  return (
    <Field name={name} label={label}>
      {({ id, value, onChange, invalid, describedBy }) => (
        <Select
          value={typeof value === 'string' && value !== '' ? value : undefined}
          onValueChange={(next) => onChange(next)}
        >
          <SelectTrigger id={id} aria-invalid={invalid} aria-describedby={describedBy} className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {options.map((option) => (
              <SelectItem key={option} value={option}>
                {t(labelFor(option))}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    </Field>
  )
}

/** Aggregation-mode fields: agg select (count hides the column input). */
function AggregationFields() {
  const { t } = useTranslation()
  const form = useFormContext<Record<string, unknown>>()
  const agg = form.watch('agg')
  const isCount = agg === 'count'
  return (
    <>
      <EnumSelectField
        name="agg"
        label={t('semantic.agg')}
        options={AGGS}
        labelFor={(option) => AGG_LABEL_KEYS[option]}
      />
      {isCount && (
        <p role="status" className="text-2xs text-fg-muted">
          {t('semantic.countColumnHint')}
        </p>
      )}
      {!isCount && <TextField name="column" label={t('semantic.column')} />}
    </>
  )
}

/**
 * Derived-mode expression field: textarea with a live DSL hint; a server 400
 * (invalid DSL) is rendered inline in red right under the field.
 */
function ExpressionField({ serverError }: { serverError: string | null }) {
  const { t } = useTranslation()
  const form = useFormContext<Record<string, unknown>>()
  const derived = form.watch('derived')
  const check = checkExpression(derived)
  return (
    <Field name="derived" label={t('semantic.expression')} hint={t(check.key)}>
      {({ id, describedBy, value, onChange, onBlur, invalid }) => (
        <div className="flex flex-col gap-1">
          <Textarea
            id={id}
            rows={3}
            aria-describedby={describedBy}
            value={typeof value === 'string' ? value : ''}
            onChange={(e) => onChange(e.target.value)}
            onBlur={onBlur}
            aria-invalid={invalid}
            className="font-mono"
          />
          {serverError !== null && (
            <p role="alert" className="text-2xs text-danger">
              {serverError}
            </p>
          )}
        </div>
      )}
    </Field>
  )
}

/** Aggregation/derived mode toggle driving which fields render below. */
function MeasureModeFields({ serverError }: { serverError: string | null }) {
  const { t } = useTranslation()
  const form = useFormContext<Record<string, unknown>>()
  const mode = form.watch('mode')
  return (
    <>
      <Field name="mode" label={t('semantic.mode')}>
        {({ id, value, onChange }) => (
          <div
            id={id}
            role="group"
            aria-label={t('semantic.mode')}
            className="flex gap-1 rounded-md border border-border bg-surface p-1"
          >
            {(['aggregation', 'derived'] as const).map((option) => (
              <Button
                key={option}
                type="button"
                size="sm"
                variant={value === option ? 'default' : 'ghost'}
                className="flex-1"
                aria-pressed={value === option}
                onClick={() => onChange(option)}
              >
                {t(option === 'aggregation' ? 'semantic.modeAggregation' : 'semantic.modeDerived')}
              </Button>
            ))}
          </div>
        )}
      </Field>
      {mode === 'derived' ? <ExpressionField serverError={serverError} /> : <AggregationFields />}
    </>
  )
}

/** Measure format select including the "default" (unset) option. */
function MeasureFormatField() {
  const { t } = useTranslation()
  return (
    <EnumSelectField
      name="format"
      label={t('semantic.format')}
      options={MEASURE_FORMAT_OPTIONS}
      labelFor={(option) => (option === 'none' ? 'semantic.formatNone' : MEASURE_FORMAT_LABEL_KEYS[option])}
    />
  )
}

interface MeasureDialogProps {
  modelId: string
  measure: SemanticMeasurePayload | null
}

/**
 * Create/edit dialog for one measure. Aggregation mode sends agg+column
 * (count needs no column); derived mode sends the expression DSL. A server
 * 400 for a derived expression is shown inline under the expression field.
 */
function MeasureDialog({ modelId, measure, onClose, onSaved }: MeasureDialogProps & EntityDialogBaseProps) {
  const { t } = useTranslation()
  const editMode = measure !== null
  const [serverError, setServerError] = useState<string | null>(null)

  const mutation = useMutation({
    mutationFn: (input: MeasureMutationInput): Promise<{ res: MeasureSaveResponse; mode: MeasureMode }> => {
      const { mode, payload, patch } = buildMeasureParams(input.values, modelId)
      if (input.measureId !== null) {
        return updateSemanticMeasure(input.measureId, patch).then((res) => ({ res, mode }))
      }
      return createSemanticMeasure(payload).then((res) => ({ res, mode }))
    },
    onSuccess: ({ res }) => {
      if (res.status === 201 || res.status === 200) onSaved('measure', null)
    },
    onError: (error, input) => {
      if (error instanceof ApiError && error.status === 400 && input.values.mode === 'derived') {
        // Invalid DSL: the server message belongs under the expression field.
        setServerError(error.message)
        return
      }
      toast.error(describeSemanticError(error, t, 'semantic.errorSave'))
    },
  })

  const handleSubmit = (values: MeasureValues) => {
    setServerError(null)
    mutation.mutate({ values, measureId: measure !== null ? measure.id : null })
  }

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="semantic-measure-desc" className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t(editMode ? 'semantic.measureEditTitle' : 'semantic.measureCreateTitle')}</DialogTitle>
          <DialogDescription id="semantic-measure-desc">{t('semantic.measuresTitle')}</DialogDescription>
        </DialogHeader>
        <Form
          schema={measureSchema}
          defaultValues={
            editMode
              ? {
                  name: measure.name,
                  label_en: measure.label_en ?? '',
                  label_fa: measure.label_fa ?? '',
                  mode: measure.derived !== undefined && measure.derived !== '' ? 'derived' : 'aggregation',
                  agg: measure.agg !== undefined ? (parseAgg(measure.agg) ?? 'sum') : 'sum',
                  column: measure.column ?? '',
                  derived: measure.derived ?? '',
                  format: measure.format !== undefined ? (parseMeasureFormat(measure.format) ?? 'none') : 'none',
                  decimals: measure.decimals !== undefined ? String(measure.decimals) : '',
                  hidden: measure.hidden === true,
                }
              : {
                  name: '',
                  label_en: '',
                  label_fa: '',
                  mode: 'aggregation',
                  agg: 'sum',
                  column: '',
                  derived: '',
                  format: 'none',
                  decimals: '',
                  hidden: false,
                }
          }
          onSubmit={handleSubmit}
          className="flex flex-col gap-3"
        >
          <TextField name="name" label={t('semantic.name')} />
          <div className="grid grid-cols-2 gap-3">
            <TextField name="label_en" label={t('semantic.labelEn')} />
            <TextField name="label_fa" label={t('semantic.labelFa')} />
          </div>
          <MeasureModeFields serverError={serverError} />
          <div className="grid grid-cols-2 gap-3">
            <MeasureFormatField />
            <TextField name="decimals" type="number" label={t('semantic.decimals')} />
          </div>
          <HiddenField />
          <DialogFooter>
            <Button variant="outline" onClick={onClose}>
              {t('common.cancel')}
            </Button>
            <SubmitButton label={t('common.save')} pending={mutation.isPending} />
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  )
}

/**
 * CONTRACT MISMATCH: the generated patch type models `agg` as a closed enum,
 * but the backend patch semantics are "pointer possibly empty = cleared"
 * (ports.SemanticMeasurePatch.Agg). Switching a measure to derived mode must
 * clear the previous agg, so "" is sent through this documented cast.
 */
const CLEAR_AGG = '' as unknown as SemanticMeasurePatchAgg

/**
 * Maps form values to the create payload and edit patch. The patch clears
 * the inactive side (agg/column vs derived) so switching modes stays valid,
 * and resets format/columns sent as "" to clear stored values.
 */
function buildMeasureParams(
  values: MeasureValues,
  modelId: string,
): { mode: MeasureMode; payload: SemanticMeasureCreate; patch: SemanticMeasurePatch } {
  const payload: SemanticMeasureCreate = {
    model_id: modelId,
    name: values.name.trim(),
    label_en: values.label_en.trim(),
    label_fa: values.label_fa.trim(),
    hidden: values.hidden,
  }
  const patch: SemanticMeasurePatch = {
    name: values.name.trim(),
    label_en: values.label_en.trim(),
    label_fa: values.label_fa.trim(),
    hidden: values.hidden,
  }
  if (values.mode === 'aggregation') {
    payload.agg = values.agg
    patch.agg = values.agg
    patch.derived = ''
    patch.column = ''
    if (values.agg !== 'count' && values.column.trim() !== '') {
      payload.column = values.column.trim()
      patch.column = values.column.trim()
    }
  } else {
    payload.derived = values.derived.trim()
    patch.derived = values.derived.trim()
    patch.agg = CLEAR_AGG
    patch.column = ''
  }
  if (values.format !== 'none') {
    payload.format = values.format
    patch.format = values.format
  } else {
    patch.format = ''
  }
  if (values.decimals !== '') {
    const decimals = Number(values.decimals)
    payload.decimals = decimals
    patch.decimals = decimals
  }
  return { mode: values.mode, payload, patch }
}

/** Add-join dialog: from-model is fixed to the selected one. */
function JoinDialog({
  model,
  models,
  onClose,
  onSaved,
}: {
  model: SemanticModelPayload
  models: SemanticModelPayload[]
} & EntityDialogBaseProps) {
  const { t } = useTranslation()
  const [formError, setFormError] = useState<string | null>(null)
  const otherModels = models.filter((candidate) => candidate.id !== model.id)

  const createMutation = useMutation({
    mutationFn: (payload: SemanticJoinCreate) => createSemanticJoin(payload),
    onSuccess: (res) => {
      if (res.status === 201) onSaved('join', null)
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 400) {
        setFormError(error.message)
        return
      }
      toast.error(describeSemanticError(error, t, 'semantic.errorSave'))
    },
  })

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="semantic-join-desc" className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t('semantic.joinCreateTitle')}</DialogTitle>
          <DialogDescription id="semantic-join-desc">{t('semantic.joinsTitle')}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-1">
          <span className="text-2xs font-medium text-fg-muted">{t('semantic.fromModel')}</span>
          <span className="text-xs text-fg">
            {model.name} <span className="font-mono text-2xs text-fg-subtle">{formatModelTable(model)}</span>
          </span>
        </div>
        <Form
          schema={joinSchema}
          defaultValues={{
            to_model_id: otherModels[0]?.id ?? '',
            type: 'left',
            cardinality: 'many_to_one',
            from_column: '',
            to_column: '',
          }}
          onSubmit={(values: JoinValues) => {
            setFormError(null)
            createMutation.mutate({
              model_id: model.id,
              to_model_id: values.to_model_id,
              type: values.type,
              cardinality: values.cardinality,
              from_column: values.from_column.trim(),
              to_column: values.to_column.trim(),
            })
          }}
          className="flex flex-col gap-3"
        >
          <EnumSelectField
            name="to_model_id"
            label={t('semantic.joinToModel')}
            options={otherModels.map((candidate) => candidate.id)}
            labelFor={(id) => otherModels.find((candidate) => candidate.id === id)?.name ?? id}
          />
          <div className="grid grid-cols-2 gap-3">
            <EnumSelectField
              name="type"
              label={t('semantic.joinType')}
              options={JOIN_TYPES}
              labelFor={(option) => JOIN_TYPE_LABEL_KEYS[option]}
            />
            <EnumSelectField
              name="cardinality"
              label={t('semantic.cardinality')}
              options={CARDINALITIES}
              labelFor={(option) => CARDINALITY_LABEL_KEYS[option]}
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <TextField name="from_column" label={t('semantic.joinFromColumn')} />
            <TextField name="to_column" label={t('semantic.joinToColumn')} />
          </div>
          {formError !== null && (
            <p role="alert" className="text-2xs text-danger">
              {formError}
            </p>
          )}
          <DialogFooter>
            <Button variant="outline" onClick={onClose}>
              {t('common.cancel')}
            </Button>
            <SubmitButton label={t('common.create')} pending={createMutation.isPending} />
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  )
}

/** Shared delete confirmation for models/dimensions/measures/joins. */
function ConfirmDeleteDialog({
  target,
  pending,
  onClose,
  onSubmit,
}: {
  target: SemanticDeleteTarget | null
  pending: boolean
  onClose: () => void
  onSubmit: (target: SemanticDeleteTarget) => void
}) {
  const { t } = useTranslation()
  return (
    <Dialog
      open={target !== null}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="semantic-delete-desc" className="max-w-sm">
        {target && (
          <>
            <DialogHeader>
              <DialogTitle>{t(DELETE_TITLE_KEYS[target.kind])}</DialogTitle>
              <DialogDescription id="semantic-delete-desc">
                {t(DELETE_FOR_KEYS[target.kind], { name: target.name })}
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button variant="outline" onClick={onClose}>
                {t('common.cancel')}
              </Button>
              <Button variant="destructive" disabled={pending} onClick={() => onSubmit(target)}>
                {pending && <Loader2 className="animate-spin" aria-hidden />}
                {t('semantic.deleteSubmit')}
              </Button>
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}

/** Confirm dialog for draft generation (replaces the working set). */
function GenerateDraftDialog({
  open,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  pending: boolean
  onClose: () => void
  onSubmit: () => void
}) {
  const { t } = useTranslation()
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="semantic-draft-desc" className="max-w-sm">
        <DialogHeader>
          <DialogTitle>{t('semantic.generateDraftTitle')}</DialogTitle>
          <DialogDescription id="semantic-draft-desc">{t('semantic.generateDraftWarning')}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button disabled={pending} onClick={onSubmit}>
            {pending && <Loader2 className="animate-spin" aria-hidden />}
            {t('semantic.generateDraft')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** Confirm dialog for publishing an immutable version. */
function PublishDialog({
  open,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  pending: boolean
  onClose: () => void
  onSubmit: () => void
}) {
  const { t } = useTranslation()
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="semantic-publish-desc" className="max-w-sm">
        <DialogHeader>
          <DialogTitle>{t('semantic.publishTitle')}</DialogTitle>
          <DialogDescription id="semantic-publish-desc">{t('semantic.publishWarning')}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button disabled={pending} onClick={onSubmit}>
            {pending && <Loader2 className="animate-spin" aria-hidden />}
            {t('semantic.publishSubmit')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
