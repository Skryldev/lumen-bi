import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  ArrowUpDown,
  ChartColumn,
  ChartLine,
  ChartPie,
  ChartScatter,
  Layers,
  ListFilter,
  Loader2,
  Play,
  Plus,
  Rows3,
  Save,
  Sigma,
  Table2,
  TriangleAlert,
  X,
  type LucideIcon,
} from 'lucide-react'
import { type ReactNode, useEffect, useId, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'
import { ApiError } from '@/api/client'
import {
  createChart,
  getGetChartQueryKey,
  getListChartsQueryKey,
  updateChart,
  useGetChart,
} from '@/api/generated/charts/charts'
import { useListDataSources } from '@/api/generated/data-sources/data-sources'
import type {
  ChartCreate,
  ChartCreateVisibility,
  ChartPatch,
  QueryRunRequest,
  QueryRunRequestSpecDimensionsItem,
  QueryRunRequestSpecFiltersItemOp,
  QueryRunRequestSpecSortItemDir,
  QueryRunResponse,
  SemanticDimensionPayload,
  SemanticMeasurePayload,
  SemanticModelPayload,
} from '@/api/generated/model'
import { runQuery } from '@/api/generated/query/query'
import { useGetLatestSemanticVersion } from '@/api/generated/semantic/semantic'
import { VIZ_TYPES, recommendViz, type VizConfig, type VizType } from '@/components/charts/chart-option'
import { EChartsView } from '@/components/charts/echarts-wrapper'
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
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { useSession } from '@/features/auth/session'
import { useChartResult } from '@/hooks/use-chart-result'
import type { AppLocale } from '@/i18n'
import { formatDate } from '@/lib/format/dates'
import { formatNumber, type MeasureFormatOptions } from '@/lib/format/numbers'
import { cn } from '@/lib/utils'
import { useUiStore } from '@/stores/ui'
import {
  FILTER_OPS,
  GRAINS,
  GRAIN_LABEL_KEYS,
  OP_LABEL_KEYS,
  VISIBILITIES,
  VISIBILITY_LABEL_KEYS,
  VIZ_LABEL_KEYS,
  COMPARE_LABEL_KEYS,
  COMPARE_TYPES,
  aggLabelKey,
  buildSpec,
  describeExploreError,
  filterSummary,
  opNeedsValue,
  parseQuerySpec,
  RELATIVE_LABEL_KEYS,
  RELATIVE_RANGES,
  ROLLING_KINDS,
  sortSummary,
  vizFromApi,
  vizToApi,
  type BuilderFilter,
  type BuilderSort,
  type CompareType,
} from './explore-shared'

/**
 * Explore: the sentence-style query builder. Every role gets the clickable
 * field catalog from the latest PUBLISHED semantic version (ADR-0013); only
 * authoring the working set is admin-only. Editing a saved chart stays with
 * its owner and admins.
 */

const CHART_HEIGHT = 380
const SOURCE_PAGE_SIZE = 200

const VIZ_ICONS: Record<VizType, LucideIcon> = {
  bar: ChartColumn,
  line: ChartLine,
  area: Layers,
  pie: ChartPie,
  donut: ChartPie,
  scatter: ChartScatter,
  kpi: Sigma,
  table: Table2,
}

type SpecGrain = QueryRunRequestSpecDimensionsItem['grain']

export default function ExplorePage() {
  const { t } = useTranslation()
  const locale = useUiStore((s) => s.locale)
  const queryClient = useQueryClient()
  const { user } = useSession()
  const [searchParams] = useSearchParams()
  const isAdmin = user?.role === 'admin'
  const canCreateCharts = user?.role === 'admin' || user?.role === 'editor'

  const chartId = searchParams.get('chart')

  // ---- builder state --------------------------------------------------------
  const [sourceId, setSourceId] = useState<string | null>(null)
  const [model, setModel] = useState('')
  const [measures, setMeasures] = useState<string[]>([])
  const [dims, setDims] = useState<QueryRunRequestSpecDimensionsItem[]>([])
  const [filters, setFilters] = useState<BuilderFilter[]>([])
  const [sort, setSort] = useState<BuilderSort[]>([])
  const [limit, setLimit] = useState<number | null>(null)
  const [compare, setCompare] = useState<CompareType | null>(null)

  const [vizManual, setVizManual] = useState(false)
  const [viz, setViz] = useState<VizType>('bar')
  const [config, setConfig] = useState<VizConfig>({})

  const [result, setResult] = useState<QueryRunResponse | null>(null)
  const [runError, setRunError] = useState<ApiError | null>(null)
  const [hasRun, setHasRun] = useState(false)
  const [saveOpen, setSaveOpen] = useState(false)

  // ---- data -----------------------------------------------------------------
  const sourcesQuery = useListDataSources({ page: 1, page_size: SOURCE_PAGE_SIZE })
  const sources = sourcesQuery.data?.status === 200 ? sourcesQuery.data.data.items : []

  const fieldsQuery = useGetLatestSemanticVersion(sourceId ?? '', {
    query: { enabled: sourceId !== null },
  })
  const fields = fieldsQuery.data?.status === 200 ? fieldsQuery.data.data : undefined

  const chartQuery = useGetChart(chartId ?? '', {
    query: { enabled: chartId !== null && chartId !== '' },
  })
  const editingChart = chartQuery.data?.status === 200 ? chartQuery.data.data : null
  const canEditChart =
    editingChart !== null && (editingChart.owner_id === user?.id || isAdmin === true)

  // Field catalog scoped to the model chosen for the spec.
  const selectedModel = useMemo(
    () => fields?.models.find((candidate) => candidate.name === model) ?? null,
    [fields, model],
  )
  const modelDims = useMemo(
    () => fields?.dimensions.filter((dim) => dim.model_id === selectedModel?.id) ?? [],
    [fields, selectedModel],
  )
  const modelMeasures = useMemo(
    () => fields?.measures.filter((measure) => measure.model_id === selectedModel?.id) ?? [],
    [fields, selectedModel],
  )

  const measureAggs = useMemo(() => {
    const map = new Map<string, string>()
    for (const measure of fields?.measures ?? []) map.set(measure.name, measure.agg ?? '')
    return map
  }, [fields])

  const measureFormats = useMemo(() => {
    const map: Record<string, MeasureFormatOptions> = {}
    for (const measure of fields?.measures ?? []) {
      const format =
        measure.format === 'currency' || measure.format === 'percent' ? measure.format : 'number'
      map[measure.name] = {
        format,
        ...(measure.decimals !== undefined ? { decimals: measure.decimals } : {}),
      }
    }
    return map
  }, [fields])

  // Hydrate the builder when a chart is opened from the library (once per id).
  const hydratedRef = useRef<string | null>(null)
  useEffect(() => {
    if (chartId === null || chartQuery.data?.status !== 200) return
    if (hydratedRef.current === chartId) return
    const chart = chartQuery.data.data
    const state = parseQuerySpec(chart.query_spec)
    const fromApi = vizFromApi(chart.viz_type, chart.viz_config)
    setSourceId(chart.data_source_id)
    setModel(state.model)
    setMeasures(state.measures)
    setDims(state.dimensions)
    setFilters(state.filters)
    setSort(state.sort)
    setLimit(state.limit)
    setConfig(fromApi.config)
    setViz(fromApi.viz)
    setVizManual(true)
    setResult(null)
    setRunError(null)
    setHasRun(false)
    hydratedRef.current = chartId
  }, [chartId, chartQuery.data])

  // ---- derived spec + viz ---------------------------------------------------
  const spec = useMemo(
    () => buildSpec({ model, measures, dimensions: dims, filters, sort, limit, compare }),
    [model, measures, dims, filters, sort, limit, compare],
  )
  const recommended = useMemo(() => recommendViz(spec), [spec])
  const effectiveViz = vizManual ? viz : recommended

  const { option, table } = useChartResult({
    result,
    spec: model !== '' ? spec : null,
    viz: effectiveViz,
    config,
    otherLabel: t('explore.otherBucket'),
    vsPreviousLabel: t('explore.kpiVsPrevious'),
    measureFormats,
  })

  const specReady =
    model.trim() !== '' && (spec.measures?.length ?? 0) + (spec.dimensions?.length ?? 0) > 0

  // ---- run mutation ---------------------------------------------------------
  const runMutation = useMutation({
    mutationFn: (request: QueryRunRequest) => runQuery(request),
    onSuccess: (res) => {
      if (res.status !== 200) return
      setResult(res.data)
      setRunError(null)
      setHasRun(true)
    },
    onError: (error) => {
      setRunError(error instanceof ApiError ? error : null)
      setHasRun(true)
    },
  })

  const handleRun = () => {
    if (sourceId === null || !specReady || runMutation.isPending) return
    runMutation.mutate({ data_source_id: sourceId, spec })
  }

  const invalidateCharts = () => {
    void queryClient.invalidateQueries({ queryKey: getListChartsQueryKey() })
    if (editingChart !== null) {
      void queryClient.invalidateQueries({ queryKey: getGetChartQueryKey(editingChart.id) })
    }
  }

  const handleSaved = (savedName: string, created: boolean) => {
    invalidateCharts()
    setSaveOpen(false)
    toast.success(t(created ? 'explore.savedToast' : 'explore.updatedToast', { name: savedName }))
  }

  const selectSource = (id: string) => {
    setSourceId(id)
    setModel('')
    setResult(null)
    setRunError(null)
    setHasRun(false)
  }

  // ---- spec mutators --------------------------------------------------------
  const addMeasure = (name: string) => {
    setMeasures((prev) => (prev.includes(name) ? prev : [...prev, name]))
  }
  const addDim = (name: string, grain?: SpecGrain) => {
    setDims((prev) =>
      prev.some((dim) => dim.name === name)
        ? prev
        : [...prev, grain !== undefined ? { name, grain } : { name }],
    )
  }
  const removeMeasure = (name: string) => setMeasures((prev) => prev.filter((m) => m !== name))
  const removeDim = (name: string) => setDims((prev) => prev.filter((dim) => dim.name !== name))
  const removeFilter = (index: number) => setFilters((prev) => prev.filter((_, i) => i !== index))
  const removeSort = (index: number) => setSort((prev) => prev.filter((_, i) => i !== index))

  const sentenceEmpty =
    measures.length === 0 && dims.length === 0 && filters.length === 0 && sort.length === 0 && limit === null

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <div>
          <h1 className="text-lg font-semibold tracking-tight">{t('explore.title')}</h1>
          <p className="text-xs text-fg-muted">{t('explore.subtitle')}</p>
        </div>
        {editingChart !== null && (
          <div className="ms-auto flex items-center gap-2">
            <Badge variant="secondary">{editingChart.name}</Badge>
            <Badge variant={editingChart.visibility === 'workspace' ? 'info' : 'outline'}>
              {t(VISIBILITY_LABEL_KEYS[editingChart.visibility])}
            </Badge>
            {!canEditChart && <Badge variant="warning">{t('explore.readOnlyBadge')}</Badge>}
          </div>
        )}
      </div>

      <SourcesRow sources={sources} pending={sourcesQuery.isPending} value={sourceId} onChange={selectSource} />

      <div className="flex flex-col gap-4 lg:flex-row lg:items-start">
        {/* Left panel: the published field catalog (every role) */}
        <div className="flex w-full shrink-0 flex-col gap-4 lg:w-80">
          <FieldCatalogCard
            fieldsPending={fieldsQuery.isPending}
            fieldsError={fieldsQuery.isError ? fieldsQuery.error : null}
            onRetryFields={() => void fieldsQuery.refetch()}
            models={fields?.models ?? []}
            model={model}
            onSelectModel={setModel}
            modelDims={modelDims}
            modelMeasures={modelMeasures}
            onAddMeasure={addMeasure}
            onAddDim={addDim}
            filters={filters}
            sort={sort}
            onAddFilter={(filter) => setFilters((prev) => [...prev, filter])}
            onAddSort={(sortItem) => setSort((prev) => [...prev, sortItem])}
            limit={limit}
            onLimitChange={setLimit}
            fieldOptions={[...modelDims.map((dim) => dim.name), ...modelMeasures.map((m) => m.name)]}
          />
        </div>

        {/* Center: sentence chips, toolbar, result */}
        <div className="flex min-w-0 flex-1 flex-col gap-4">
          <Card>
            <CardContent className="flex flex-col gap-3 p-4">
              <SentenceStrip
                empty={sentenceEmpty}
                measures={measures}
                dims={dims}
                filters={filters}
                sort={sort}
                limit={limit}
                measureAggs={measureAggs}
                onRemoveMeasure={removeMeasure}
                onRemoveDim={removeDim}
                onRemoveFilter={removeFilter}
                onRemoveSort={removeSort}
                onRemoveLimit={() => setLimit(null)}
              />
              <div className="flex flex-wrap items-center gap-2">
                {filters.some((f) => f.op === 'relative' || f.op === 'between') && (
                  <div className="flex items-center gap-1.5">
                    <Label htmlFor="explore-compare" className="text-2xs text-fg-muted">
                      {t('explore.compareLabel')}
                    </Label>
                    <Select
                      value={compare ?? 'none'}
                      onValueChange={(next) => setCompare(next === 'none' ? null : (next as CompareType))}
                    >
                      <SelectTrigger id="explore-compare" className="h-8 w-44 text-xs" aria-label={t('explore.compareLabel')}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="none">{t('explore.compare.none')}</SelectItem>
                        {COMPARE_TYPES.map((candidate) => (
                          <SelectItem key={candidate} value={candidate}>
                            {t(COMPARE_LABEL_KEYS[candidate])}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                )}
                <Button size="sm" disabled={sourceId === null || !specReady || runMutation.isPending} onClick={handleRun}>
                  {runMutation.isPending ? (
                    <Loader2 className="animate-spin" aria-hidden />
                  ) : (
                    <Play aria-hidden />
                  )}
                  {t('explore.run')}
                </Button>
                <VizSwitcher
                  value={effectiveViz}
                  manual={vizManual}
                  onPick={(next) => {
                    setViz(next)
                    setVizManual(true)
                  }}
                  onAuto={() => setVizManual(false)}
                />
              </div>
              <VizConfigRow viz={effectiveViz} config={config} onChange={setConfig} />
            </CardContent>
          </Card>

          <ResultPanel
            hasRun={hasRun}
            pending={runMutation.isPending}
            runError={runError}
            onRetryRun={handleRun}
            result={result}
            viz={effectiveViz}
            option={option}
            table={table}
            cachedAt={result?.cached_at !== undefined ? result.cached_at : null}
            locale={locale}
          />

          <CalcCard
            model={model}
            measures={measures}
            dims={dims}
            filters={filters}
            sort={sort}
            limit={limit}
            measureAggs={measureAggs}
          />

          <div className="flex flex-wrap items-center gap-2">
            {canCreateCharts ? (
              <Button size="sm" disabled={sourceId === null || !specReady} onClick={() => setSaveOpen(true)}>
                <Save aria-hidden />{' '}
                {editingChart !== null && canEditChart ? t('explore.updateSubmit') : t('explore.saveChart')}
              </Button>
            ) : (
              <p className="text-2xs text-fg-muted">{t('explore.viewerNoSave')}</p>
            )}
          </div>
        </div>
      </div>

      {saveOpen && (
        <SaveChartDialog
          defaultName={editingChart !== null && canEditChart ? editingChart.name : ''}
          defaultVisibility={editingChart !== null && canEditChart ? editingChart.visibility : 'private'}
          editing={editingChart !== null && canEditChart}
          onClose={() => setSaveOpen(false)}
          onSaved={handleSaved}
          buildPayload={(name, visibility) => {
            const { vizType, config: vizConfig } = vizToApi(effectiveViz)
            if (editingChart !== null && canEditChart) {
              const patch: ChartPatch = {
                name,
                query_spec: { ...spec },
                viz_type: vizType,
                viz_config: { ...vizConfig },
                visibility,
              }
              return { kind: 'update', id: editingChart.id, payload: patch }
            }
            const create: ChartCreate = {
              name,
              data_source_id: sourceId ?? '',
              query_spec: { ...spec },
              viz_type: vizType,
              viz_config: { ...vizConfig },
              visibility,
            }
            return { kind: 'create', payload: create }
          }}
        />
      )}
    </div>
  )
}

/** Searchable source select — visible to every role (the list is not admin-only). */
function SourcesRow({
  sources,
  pending,
  value,
  onChange,
}: {
  sources: Array<{ id: string; name: string }>
  pending: boolean
  value: string | null
  onChange: (id: string) => void
}) {
  const { t } = useTranslation()
  const selectId = useId()
  return (
    <Card>
      <CardContent className="flex flex-wrap items-center gap-3 p-4">
        <Label htmlFor={selectId}>{t('explore.selectSource')}</Label>
        <Select value={value ?? undefined} onValueChange={onChange}>
          <SelectTrigger id={selectId} className="w-64">
            <SelectValue placeholder={t('explore.selectSourcePlaceholder')} />
          </SelectTrigger>
          <SelectContent>
            {sources.map((source) => (
              <SelectItem key={source.id} value={source.id}>
                {source.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {pending && <Loader2 className="size-4 animate-spin text-fg-subtle" aria-hidden />}
      </CardContent>
    </Card>
  )
}

/** Left panel: published model select + clickable measure/dimension lists. */
function FieldCatalogCard({
  fieldsPending,
  fieldsError,
  onRetryFields,
  models,
  model,
  onSelectModel,
  modelDims,
  modelMeasures,
  onAddMeasure,
  onAddDim,
  filters,
  sort,
  onAddFilter,
  onAddSort,
  limit,
  onLimitChange,
  fieldOptions,
}: {
  fieldsPending: boolean
  fieldsError: unknown
  onRetryFields: () => void
  models: SemanticModelPayload[]
  model: string
  onSelectModel: (name: string) => void
  modelDims: SemanticDimensionPayload[]
  modelMeasures: SemanticMeasurePayload[]
  onAddMeasure: (name: string) => void
  onAddDim: (name: string, grain?: SpecGrain) => void
  filters: BuilderFilter[]
  sort: BuilderSort[]
  onAddFilter: (filter: BuilderFilter) => void
  onAddSort: (sortItem: BuilderSort) => void
  limit: number | null
  onLimitChange: (limit: number | null) => void
  fieldOptions: string[]
}) {
  const { t } = useTranslation()
  return (
    <Card>
      <CardContent className="flex flex-col gap-3 p-4">
        <ModelSelect models={models} value={model} onChange={onSelectModel} />
        {fieldsPending ? (
          <div className="flex flex-col gap-2" aria-busy="true">
            <Skeleton className="h-6 w-full" />
            <Skeleton className="h-6 w-3/4" />
            <Skeleton className="h-6 w-2/3" />
          </div>
        ) : fieldsError !== undefined && fieldsError !== null ? (
          <ErrorState
            title={t('states.errorTitle')}
            {...(fieldsError instanceof ApiError ? { requestId: fieldsError.requestId } : {})}
            onRetry={onRetryFields}
          />
        ) : model === '' ? (
          <p className="text-2xs text-fg-muted">{t('explore.pickModelHint')}</p>
        ) : (
          <>
            <FieldGroup title={t('explore.measuresTitle')} icon={Sigma}>
              {modelMeasures.length === 0 ? (
                <p className="text-2xs text-fg-muted">{t('explore.noMeasuresInModel')}</p>
              ) : (
                modelMeasures.map((measure) => (
                  <FieldButton key={measure.id} label={measure.name} onClick={() => onAddMeasure(measure.name)}>
                    {measure.agg !== undefined && measure.agg !== '' && (
                      <Badge variant="outline">{t(aggLabelKey(measure.agg) ?? 'explore.aggOther')}</Badge>
                    )}
                  </FieldButton>
                ))
              )}
            </FieldGroup>
            <FieldGroup title={t('explore.dimsTitle')} icon={Rows3}>
              {modelDims.length === 0 ? (
                <p className="text-2xs text-fg-muted">{t('explore.noDimsInModel')}</p>
              ) : (
                modelDims.map((dim) =>
                  dim.type === 'time' ? (
                    <TimeDimButton key={dim.id} label={dim.name} onAdd={(grain) => onAddDim(dim.name, grain)} />
                  ) : (
                    <FieldButton key={dim.id} label={dim.name} onClick={() => onAddDim(dim.name)} />
                  ),
                )
              )}
            </FieldGroup>
            <FilterEditor options={fieldOptions} existing={filters.length} onAdd={onAddFilter} />
            <SortEditor options={fieldOptions} existing={sort.length} onAdd={onAddSort} />
            <LimitField value={limit} onChange={onLimitChange} />
          </>
        )}
      </CardContent>
    </Card>
  )
}

function ModelSelect({
  models,
  value,
  onChange,
}: {
  models: SemanticModelPayload[]
  value: string
  onChange: (name: string) => void
}) {
  const { t } = useTranslation()
  const selectId = useId()
  return (
    <div className="flex flex-col gap-1">
      <Label htmlFor={selectId}>{t('explore.model')}</Label>
      <Select value={value !== '' ? value : undefined} onValueChange={onChange}>
        <SelectTrigger id={selectId} className="w-full">
          <SelectValue placeholder={t('explore.modelPlaceholder')} />
        </SelectTrigger>
        <SelectContent>
          {models.map((candidate) => (
            <SelectItem key={candidate.id} value={candidate.name}>
              {candidate.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

function FieldGroup({ title, icon, children }: { title: string; icon: LucideIcon; children: ReactNode }) {
  const Icon = icon
  return (
    <section className="flex flex-col gap-1">
      <h3 className="flex items-center gap-1.5 text-2xs font-semibold uppercase tracking-wide text-fg-subtle">
        <Icon className="size-3.5" aria-hidden />
        {title}
      </h3>
      <ul className="flex flex-col gap-1">{children}</ul>
    </section>
  )
}

/** One clickable field row (keyboard accessible — it is a real button). */
function FieldButton({
  label,
  onClick,
  children,
}: {
  label: string
  onClick: () => void
  children?: ReactNode
}) {
  return (
    <li className="flex items-center gap-1">
      <button
        type="button"
        className="flex min-w-0 flex-1 items-center gap-1.5 rounded-md px-1.5 py-1 text-start font-mono text-2xs text-fg hover:bg-surface-2"
        onClick={onClick}
      >
        <Plus className="size-3 shrink-0 text-fg-subtle" aria-hidden />
        <span className="truncate">{label}</span>
      </button>
      {children}
    </li>
  )
}

/** Time dimension row with a grain picker applied when the field is added. */
function TimeDimButton({ label, onAdd }: { label: string; onAdd: (grain: SpecGrain) => void }) {
  const { t } = useTranslation()
  const [grain, setGrain] = useState<SpecGrain>('month')
  const selectId = useId()
  return (
    <li className="flex items-center gap-1">
      <button
        type="button"
        className="flex min-w-0 flex-1 items-center gap-1.5 rounded-md px-1.5 py-1 text-start font-mono text-2xs text-fg hover:bg-surface-2"
        onClick={() => onAdd(grain)}
      >
        <Plus className="size-3 shrink-0 text-fg-subtle" aria-hidden />
        <span className="truncate">{label}</span>
      </button>
      <Select value={grain} onValueChange={(next) => setGrain(next as SpecGrain)}>
        <SelectTrigger id={selectId} className="h-7 w-24 px-2 text-2xs" aria-label={t('explore.grainLabel')}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {GRAINS.map((option) => (
            <SelectItem key={option} value={option}>
              {t(GRAIN_LABEL_KEYS[option])}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </li>
  )
}

/** Compact filter add row; the chips themselves live in the sentence strip. */
function FilterEditor({
  options,
  existing,
  onAdd,
}: {
  options: string[]
  existing: number
  onAdd: (filter: BuilderFilter) => void
}) {
  const { t } = useTranslation()
  const listId = useId()
  const [field, setField] = useState('')
  const [op, setOp] = useState<QueryRunRequestSpecFiltersItemOp>('eq')
  const [value, setValue] = useState('')
  // Relative ranges are picked, not typed: a fixed range goes straight
  // into the value, a rolling kind composes with its length N.
  const [range, setRange] = useState<string>('last_7_days')
  const [rangeN, setRangeN] = useState('30')
  const rolling = (ROLLING_KINDS as readonly string[]).includes(range)
  const nValid = /^\d+$/.test(rangeN.trim()) && Number(rangeN) >= 1
  const relativeValue =
    rolling ? `${range}:${rangeN.trim() || '0'}` : range
  const valueReady = op !== 'relative' || nValid

  const submit = () => {
    if (field.trim() === '' || !valueReady) return
    onAdd({ field: field.trim(), op, value: op === 'relative' ? relativeValue : value })
    setField('')
    setValue('')
  }

  return (
    <section className="flex flex-col gap-1.5 border-t border-border pt-2">
      <h3 className="flex items-center gap-1.5 text-2xs font-semibold uppercase tracking-wide text-fg-subtle">
        <ListFilter className="size-3.5" aria-hidden />
        {t('explore.filtersTitle')}
        {existing > 0 && <Badge variant="secondary">{formatNumber(existing)}</Badge>}
      </h3>
      <Input
        list={listId}
        value={field}
        onChange={(event) => setField(event.target.value)}
        placeholder={t('explore.filterFieldPlaceholder')}
        aria-label={t('explore.filterField')}
        className="h-7 font-mono text-2xs"
      />
      <datalist id={listId}>
        {options.map((option) => (
          <option key={option} value={option} />
        ))}
      </datalist>
      <div className="grid grid-cols-2 gap-1">
        <Select value={op} onValueChange={(next) => setOp(next as QueryRunRequestSpecFiltersItemOp)}>
          <SelectTrigger className="h-7 px-2 text-2xs" aria-label={t('explore.filterOp')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {FILTER_OPS.map((option) => (
              <SelectItem key={option} value={option}>
                {t(OP_LABEL_KEYS[option])}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {op === 'relative' ? (
          <Select value={range} onValueChange={(next) => setRange(next)}>
            <SelectTrigger className="h-7 px-2 text-2xs" aria-label={t('explore.filterValue')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {RELATIVE_RANGES.map((option) => (
                <SelectItem key={option} value={option}>
                  {t(RELATIVE_LABEL_KEYS[option])}
                </SelectItem>
              ))}
              {ROLLING_KINDS.map((option) => (
                <SelectItem key={option} value={option}>
                  {t(RELATIVE_LABEL_KEYS[option])}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : opNeedsValue(op) ? (
          <Input
            value={value}
            onChange={(event) => setValue(event.target.value)}
            placeholder={t('explore.filterValue')}
            aria-label={t('explore.filterValue')}
            className="h-7 text-2xs"
          />
        ) : (
          <div aria-hidden className="h-7" />
        )}
      </div>
      {op === 'relative' && rolling && (
        <div className="flex items-center gap-1.5">
          <label htmlFor="rolling-n" className="text-2xs text-fg-subtle">
            {t('explore.rel.length')}
          </label>
          <Input
            id="rolling-n"
            inputMode="numeric"
            value={rangeN}
            onChange={(event) => setRangeN(event.target.value)}
            aria-label={t('explore.rel.length')}
            aria-invalid={!nValid}
            className="h-7 w-20 text-2xs"
          />
          <span className="text-2xs text-fg-subtle">{t('explore.rel.lengthHint')}</span>
        </div>
      )}
      <Button size="sm" variant="outline" disabled={field.trim() === '' || !valueReady} onClick={submit}>
        <Plus aria-hidden /> {t('explore.addFilter')}
      </Button>
    </section>
  )
}

function SortEditor({
  options,
  existing,
  onAdd,
}: {
  options: string[]
  existing: number
  onAdd: (sortItem: BuilderSort) => void
}) {
  const { t } = useTranslation()
  const listId = useId()
  const [field, setField] = useState('')
  const [dir, setDir] = useState<QueryRunRequestSpecSortItemDir>('desc')

  const submit = () => {
    if (field.trim() === '') return
    onAdd({ field: field.trim(), dir })
    setField('')
  }

  return (
    <section className="flex flex-col gap-1.5 border-t border-border pt-2">
      <h3 className="flex items-center gap-1.5 text-2xs font-semibold uppercase tracking-wide text-fg-subtle">
        <ArrowUpDown className="size-3.5" aria-hidden />
        {t('explore.sortTitle')}
        {existing > 0 && <Badge variant="secondary">{formatNumber(existing)}</Badge>}
      </h3>
      <div className="grid grid-cols-2 gap-1">
        <Input
          list={listId}
          value={field}
          onChange={(event) => setField(event.target.value)}
          placeholder={t('explore.sortFieldPlaceholder')}
          aria-label={t('explore.sortField')}
          className="h-7 font-mono text-2xs"
        />
        <Select value={dir} onValueChange={(next) => setDir(next as QueryRunRequestSpecSortItemDir)}>
          <SelectTrigger className="h-7 px-2 text-2xs" aria-label={t('explore.sortDir')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="asc">{t('explore.dirAsc')}</SelectItem>
            <SelectItem value="desc">{t('explore.dirDesc')}</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <datalist id={listId}>
        {options.map((option) => (
          <option key={option} value={option} />
        ))}
      </datalist>
      <Button size="sm" variant="outline" disabled={field.trim() === ''} onClick={submit}>
        <Plus aria-hidden /> {t('explore.addSort')}
      </Button>
    </section>
  )
}

function LimitField({
  value,
  onChange,
}: {
  value: number | null
  onChange: (limit: number | null) => void
}) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col gap-1 border-t border-border pt-2">
      <Label htmlFor="explore-limit" className="text-2xs">
        {t('explore.limitTitle')}
      </Label>
      <Input
        id="explore-limit"
        type="number"
        min={1}
        value={value === null ? '' : String(value)}
        onChange={(event) => {
          const parsed = Number(event.target.value)
          onChange(Number.isInteger(parsed) && parsed > 0 ? parsed : null)
        }}
        className="h-7 text-2xs"
      />
    </div>
  )
}

/** One removable chip in the sentence strip. */
function Chip({
  children,
  onRemove,
  tone = 'neutral',
}: {
  children: ReactNode
  onRemove?: () => void
  tone?: 'neutral' | 'primary'
}) {
  const { t } = useTranslation()
  return (
    <span
      className={cn(
        'inline-flex max-w-72 items-center gap-1 rounded-full px-2 py-0.5 font-mono text-2xs',
        tone === 'primary' ? 'bg-primary-subtle text-primary' : 'bg-surface-2 text-fg',
      )}
    >
      <span className="truncate">{children}</span>
      {onRemove && (
        <button
          type="button"
          className="rounded-full p-0.5 text-fg-subtle hover:bg-danger-subtle hover:text-danger"
          aria-label={t('explore.removeChip')}
          onClick={onRemove}
        >
          <X className="size-3" aria-hidden />
        </button>
      )}
    </span>
  )
}

/** Sentence-style chips from the current spec: measures by dims where filters sort limit N. */
function SentenceStrip({
  empty,
  measures,
  dims,
  filters,
  sort,
  limit,
  measureAggs,
  onRemoveMeasure,
  onRemoveDim,
  onRemoveFilter,
  onRemoveSort,
  onRemoveLimit,
}: {
  empty: boolean
  measures: string[]
  dims: QueryRunRequestSpecDimensionsItem[]
  filters: BuilderFilter[]
  sort: BuilderSort[]
  limit: number | null
  measureAggs: Map<string, string>
  onRemoveMeasure: (name: string) => void
  onRemoveDim: (name: string) => void
  onRemoveFilter: (index: number) => void
  onRemoveSort: (index: number) => void
  onRemoveLimit: () => void
}) {
  const { t } = useTranslation()
  return (
    <div
      className="flex min-h-8 flex-wrap items-center gap-x-1.5 gap-y-1.5"
      aria-label={t('explore.sentenceLabel')}
    >
      {empty ? (
        <p className="text-2xs text-fg-subtle">{t('explore.sentenceEmpty')}</p>
      ) : (
        <>
          {measures.map((name) => (
            <Chip key={`m-${name}`} tone="primary" onRemove={() => onRemoveMeasure(name)}>
              {measureChipText(name, measureAggs, t)}
            </Chip>
          ))}
          {dims.length > 0 && <Connector label={t('explore.byConnector')} />}
          {dims.map((dim) => (
            <Chip key={`d-${dim.name}`} onRemove={() => onRemoveDim(dim.name)}>
              {dim.grain !== undefined ? `${dim.name} (${t(GRAIN_LABEL_KEYS[dim.grain])})` : dim.name}
            </Chip>
          ))}
          {filters.length > 0 && <Connector label={t('explore.whereConnector')} />}
          {filters.map((filter, index) => (
            <Chip key={`f-${filter.field}-${filter.op}-${index}`} onRemove={() => onRemoveFilter(index)}>
              {filterSummary(filter, t)}
            </Chip>
          ))}
          {sort.length > 0 && <Connector label={t('explore.sortConnector')} />}
          {sort.map((sortItem, index) => (
            <Chip key={`s-${sortItem.field}-${index}`} onRemove={() => onRemoveSort(index)}>
              {sortSummary(sortItem, t)}
            </Chip>
          ))}
          {limit !== null && (
            <>
              <Connector label={t('explore.limitConnector')} />
              <Chip onRemove={onRemoveLimit}>{formatNumber(limit)}</Chip>
            </>
          )}
        </>
      )}
    </div>
  )
}

function measureChipText(
  name: string,
  measureAggs: Map<string, string> | undefined,
  t: (key: string) => string,
): string {
  const agg = measureAggs?.get(name) ?? ''
  const key = agg !== '' ? aggLabelKey(agg) : null
  return key !== null ? `${name} (${t(key)})` : name
}

function Connector({ label }: { label: string }) {
  return <span className="text-2xs text-fg-subtle">{label}</span>
}

/** Manual viz type switcher (8 types) + reset-to-auto button. */
function VizSwitcher({
  value,
  manual,
  onPick,
  onAuto,
}: {
  value: VizType
  manual: boolean
  onPick: (viz: VizType) => void
  onAuto: () => void
}) {
  const { t } = useTranslation()
  return (
    <div
      role="group"
      aria-label={t('explore.vizTitle')}
      className="ms-auto flex flex-wrap items-center gap-1 rounded-md border border-border bg-surface p-1"
    >
      {VIZ_TYPES.map((option) => {
        const Icon = VIZ_ICONS[option]
        const active = value === option
        return (
          <Button
            key={option}
            type="button"
            size="icon"
            variant={active ? 'default' : 'ghost'}
            aria-pressed={active}
            aria-label={t(VIZ_LABEL_KEYS[option])}
            title={t(VIZ_LABEL_KEYS[option])}
            onClick={() => onPick(option)}
          >
            <Icon aria-hidden />
          </Button>
        )
      })}
      {manual && (
        <Button type="button" size="sm" variant="outline" onClick={onAuto}>
          {t('explore.vizAuto')}
        </Button>
      )}
    </div>
  )
}

/** Per-type extra config (stacked / smooth / top-N). */
function VizConfigRow({
  viz,
  config,
  onChange,
}: {
  viz: VizType
  config: VizConfig
  onChange: (config: VizConfig) => void
}) {
  const { t } = useTranslation()
  if (viz !== 'bar' && viz !== 'line' && viz !== 'area' && viz !== 'pie' && viz !== 'donut') {
    return null
  }
  const stacked = config.stacked === true
  const smooth = config.smooth === true
  const setFlag = (flag: 'stacked' | 'smooth', on: boolean) => {
    const next: VizConfig = { ...config }
    if (on) {
      next[flag] = true
    } else {
      delete next[flag]
    }
    onChange(next)
  }
  const setTopN = (topN: number | null) => {
    const next: VizConfig = { ...config }
    if (topN === null) {
      delete next.topN
    } else {
      next.topN = topN
    }
    onChange(next)
  }
  return (
    <div className="flex flex-wrap items-center gap-3">
      {viz === 'bar' && (
        <label className="flex items-center gap-1.5 text-2xs text-fg-muted">
          <input
            type="checkbox"
            className="size-3.5 accent-[var(--lumen-primary)]"
            checked={stacked}
            onChange={(event) => setFlag('stacked', event.target.checked)}
          />
          {t('explore.configStacked')}
        </label>
      )}
      {(viz === 'line' || viz === 'area') && (
        <label className="flex items-center gap-1.5 text-2xs text-fg-muted">
          <input
            type="checkbox"
            className="size-3.5 accent-[var(--lumen-primary)]"
            checked={smooth}
            onChange={(event) => setFlag('smooth', event.target.checked)}
          />
          {t('explore.configSmooth')}
        </label>
      )}
      {(viz === 'pie' || viz === 'donut') && (
        <label className="flex items-center gap-1.5 text-2xs text-fg-muted">
          {t('explore.configTopN')}
          <input
            type="number"
            min={1}
            max={50}
            value={String(config.topN ?? 12)}
            onChange={(event) => {
              const parsed = Number(event.target.value)
              setTopN(Number.isInteger(parsed) && parsed >= 1 && parsed <= 50 ? parsed : null)
            }}
            className="h-7 w-16 rounded-md border border-border-strong bg-surface px-2 text-2xs text-fg"
            aria-label={t('explore.configTopN')}
          />
        </label>
      )}
    </div>
  )
}

/** Run states: empty → skeleton → error/no-data → chart or table + meta banner. */
function ResultPanel({
  hasRun,
  pending,
  runError,
  onRetryRun,
  result,
  viz,
  option,
  table,
  cachedAt,
  locale,
}: {
  hasRun: boolean
  pending: boolean
  runError: ApiError | null
  onRetryRun: () => void
  result: QueryRunResponse | null
  viz: VizType
  option: EChartsOptionOrNull
  table: TableModelOrNull
  cachedAt: string | null
  locale: AppLocale
}) {
  const { t } = useTranslation()
  if (!hasRun && result === null) {
    return <EmptyState icon={ChartColumn} title={t('explore.emptyTitle')} description={t('explore.emptyHint')} />
  }
  if (pending) {
    return (
      <Card>
        <CardContent className="flex flex-col gap-3 p-4" aria-busy="true">
          <Skeleton className="h-4 w-40" />
          <Skeleton className="h-72 w-full" />
        </CardContent>
      </Card>
    )
  }
  if (runError !== null) {
    return (
      <ErrorState
        title={t('explore.errorRunTitle')}
        message={runError.message}
        {...(runError.requestId !== '' ? { requestId: runError.requestId } : {})}
        onRetry={onRetryRun}
      />
    )
  }
  if (result === null) return null
  if (result.ok === false) {
    return (
      <ErrorState
        title={t('explore.errorRunTitle')}
        message={result.error ?? t('explore.errorRunFallback')}
      />
    )
  }
  if (result.row_count === 0) {
    return <EmptyState icon={Table2} title={t('explore.noDataTitle')} description={t('explore.noDataHint')} />
  }
  return (
    <Card>
      <CardContent className="flex flex-col gap-3 p-4">
        <div className="flex flex-wrap items-center gap-2 text-2xs text-fg-muted">
          <span>
            {t('explore.rowsMeta', {
              rows: formatNumber(result.row_count),
              ms: formatNumber(result.duration_ms),
            })}
          </span>
          {result.cached && <Badge variant="success">{t('explore.cachedBadge')}</Badge>}
          {cachedAt !== null && <span>{formatDate(cachedAt, locale, 'dateTime')}</span>}
        </div>
        {result.truncated && (
          <div
            role="status"
            className="flex items-center gap-1.5 rounded-md border border-warning/30 bg-warning-subtle px-3 py-2 text-2xs text-warning"
          >
            <TriangleAlert className="size-3.5 shrink-0" aria-hidden />
            {t('explore.truncated')}
          </div>
        )}
        {viz === 'table' && table !== null ? (
          <div className="overflow-x-auto">
            <table className="w-full text-xs">
              <caption className="sr-only">{t('explore.tableCaption')}</caption>
              <thead>
                <tr className="border-b border-border text-fg-subtle">
                  {table.columns.map((column) => (
                    <th key={column} scope="col" className="px-3 py-2 text-start font-medium">
                      {column}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {table.rows.map((row, i) => (
                  <tr key={i} className="border-b border-border last:border-b-0">
                    {row.map((cell, j) => (
                      <td key={j} className="px-3 py-1.5 text-fg-muted">
                        {cell}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : option !== null ? (
          <EChartsView option={option} height={CHART_HEIGHT} ariaLabel={t('explore.chartAria')} />
        ) : null}
      </CardContent>
    </Card>
  )
}

type EChartsOptionOrNull = ReturnType<typeof useChartResult>['option']
type TableModelOrNull = ReturnType<typeof useChartResult>['table']

/** "How this was calculated" — plain language, never SQL. */
function CalcCard({
  model,
  measures,
  dims,
  filters,
  sort,
  limit,
  measureAggs,
}: {
  model: string
  measures: string[]
  dims: QueryRunRequestSpecDimensionsItem[]
  filters: BuilderFilter[]
  sort: BuilderSort[]
  limit: number | null
  measureAggs: Map<string, string>
}) {
  const { t } = useTranslation()
  const none = t('explore.calcNone')
  return (
    <Card>
      <CardContent className="flex flex-col gap-1.5 p-4">
        <h2 className="text-sm font-semibold tracking-tight">{t('explore.calcTitle')}</h2>
        <CalcRow label={t('explore.calcModel')}>
          <span className="font-mono text-2xs text-fg">{model !== '' ? model : none}</span>
        </CalcRow>
        <CalcRow label={t('explore.calcMeasures')}>
          {measures.length === 0 ? (
            <span className="text-2xs text-fg-muted">{none}</span>
          ) : (
            <span className="font-mono text-2xs text-fg">
              {measures.map((name) => measureChipText(name, measureAggs, t)).join(' · ')}
            </span>
          )}
        </CalcRow>
        <CalcRow label={t('explore.calcDims')}>
          {dims.length === 0 ? (
            <span className="text-2xs text-fg-muted">{none}</span>
          ) : (
            <span className="font-mono text-2xs text-fg">
              {dims
                .map((dim) =>
                  dim.grain !== undefined ? `${dim.name} (${t(GRAIN_LABEL_KEYS[dim.grain])})` : dim.name,
                )
                .join(' · ')}
            </span>
          )}
        </CalcRow>
        <CalcRow label={t('explore.calcFilters')}>
          <span className="font-mono text-2xs text-fg">
            {filters.length === 0 ? none : filters.map((filter) => filterSummary(filter, t)).join('; ')}
          </span>
        </CalcRow>
        <CalcRow label={t('explore.calcSort')}>
          <span className="font-mono text-2xs text-fg">
            {sort.length === 0 ? none : sort.map((sortItem) => sortSummary(sortItem, t)).join('; ')}
          </span>
        </CalcRow>
        <CalcRow label={t('explore.calcLimit')}>
          <span className="font-mono text-2xs text-fg">{limit === null ? none : formatNumber(limit)}</span>
        </CalcRow>
      </CardContent>
    </Card>
  )
}

function CalcRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-baseline gap-2">
      <span className="min-w-24 text-2xs font-medium text-fg-subtle">{label}</span>
      {children}
    </div>
  )
}

/** Save/update dialog: name + visibility; 400s surface inline. */
function SaveChartDialog({
  defaultName,
  defaultVisibility,
  editing,
  onClose,
  onSaved,
  buildPayload,
}: {
  defaultName: string
  defaultVisibility: ChartCreateVisibility
  editing: boolean
  onClose: () => void
  onSaved: (savedName: string, created: boolean) => void
  buildPayload: (
    name: string,
    visibility: ChartCreateVisibility,
  ) => { kind: 'create'; payload: ChartCreate } | { kind: 'update'; id: string; payload: ChartPatch }
}) {
  const { t } = useTranslation()
  const [name, setName] = useState(defaultName)
  const [visibility, setVisibility] = useState<ChartCreateVisibility>(defaultVisibility)
  const [formError, setFormError] = useState<string | null>(null)

  const handleSaveError = (error: unknown) => {
    if (error instanceof ApiError && error.status === 400) {
      setFormError(error.message)
      return
    }
    toast.error(describeExploreError(error, t, 'explore.errorSave'))
  }

  const createMutation = useMutation({
    mutationFn: (payload: ChartCreate) => createChart(payload),
    onSuccess: (res) => {
      if (res.status !== 201) return
      onSaved(res.data.name, true)
    },
    onError: handleSaveError,
  })

  const updateMutation = useMutation({
    mutationFn: (input: { id: string; patch: ChartPatch }) => updateChart(input.id, input.patch),
    onSuccess: (res) => {
      if (res.status !== 200) return
      onSaved(res.data.name, false)
    },
    onError: handleSaveError,
  })

  const pending = createMutation.isPending || updateMutation.isPending

  const submit = () => {
    setFormError(null)
    const finalName = name.trim()
    if (finalName === '') {
      setFormError(t('validation.required'))
      return
    }
    const payload = buildPayload(finalName, visibility)
    if (payload.kind === 'update') {
      updateMutation.mutate({ id: payload.id, patch: payload.payload })
    } else {
      createMutation.mutate(payload.payload)
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent aria-describedby="explore-save-desc" className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t(editing ? 'explore.saveEditTitle' : 'explore.saveTitle')}</DialogTitle>
          <DialogDescription id="explore-save-desc">{t('explore.saveDescription')}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-3">
          <div className="flex flex-col gap-1">
            <Label htmlFor="explore-chart-name">{t('explore.chartName')}</Label>
            <Input
              id="explore-chart-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              maxLength={120}
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="explore-chart-visibility">{t('explore.chartVisibility')}</Label>
            <Select value={visibility} onValueChange={(next) => setVisibility(next as ChartCreateVisibility)}>
              <SelectTrigger id="explore-chart-visibility" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {VISIBILITIES.map((option) => (
                  <SelectItem key={option} value={option}>
                    {t(VISIBILITY_LABEL_KEYS[option])}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {formError !== null && (
            <p role="alert" className="text-2xs text-danger">
              {formError}
            </p>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button disabled={pending} onClick={submit}>
            {pending && <Loader2 className="animate-spin" aria-hidden />}
            {t(editing ? 'explore.updateSubmit' : 'explore.saveSubmit')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
