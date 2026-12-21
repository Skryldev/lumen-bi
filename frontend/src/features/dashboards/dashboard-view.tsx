import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams, useNavigate } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { Copy, Maximize2, Pencil, Plus, Save, Share2, Trash2, Type, Link2, Link2Off } from 'lucide-react'
import type { Layout } from 'react-grid-layout'
import type {
  DashboardFull,
  QueryRunRequestSpec,
} from '@/api/generated/model'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { ErrorState, EmptyState } from '@/components/states/state-components'
import { ChartCardBody, TextCardBody, type CardChartRun } from './card-view'
import { ShareDialog } from './share-dialog'
import { GlobalFilterBar } from './filter-bar'
import { useCrossFilterStore } from './cross-filter-store'
import {
  EMPTY_GLOBAL_FILTERS,
  buildRglLayout,
  collectDimensionNames,
  collectDimensionValueOptions,
  computeCardFilters,
  hasTimeDimension,
  newLocalCardId,
  nextFreeSlot,
  parseDashboardCards,
  specWithFilters,
  toCardInputs,
  type DashboardCardRecord,
  type GlobalFilters,
} from './dashboard-shared'
import { parseQuerySpec, parseVizConfig } from '@/features/explore/explore-shared'
import {
  duplicateDashboard,
  getChart,
  getDashboard,
  getGetDashboardQueryKey,
  listCharts,
  runQuery,
  updateDashboardLayout,
} from '@/api/generated'
import type { VizConfig, VizType } from '@/components/charts/chart-option'
import { toast } from 'sonner'

/**
 * Dashboard view: VIEW mode renders cards read-only with global filters and
 * cross-filtering (chips); EDIT mode enables drag/resize, add/remove cards
 * and layout save with If-Match optimistic locking. Card queries fire
 * together (batched) whenever the effective filters change.
 */

type CardVizInfo = { viz: VizType; config: VizConfig; spec: QueryRunRequestSpec; dataSourceId: string }
type VizMap = Map<string, CardVizInfo>
type SpecMap = Map<string, ReturnType<typeof parseQuerySpec>>

const IDLE: CardChartRun = { status: 'idle', result: null, error: '', requestId: '' }

export default function DashboardView() {
  const { t } = useTranslation()
  const { id = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const queryClient = useQueryClient()

  const [payload, setPayload] = useState<DashboardFull | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [cards, setCards] = useState<DashboardCardRecord[]>([])
  const [layout, setLayout] = useState<Layout>([])
  const meta = useRef<{ etag: string; layout: unknown[]; filters: unknown[]; settings: Record<string, unknown> }>({
    etag: '', layout: [], filters: [], settings: {},
  })
  const [chartInfo, setChartInfo] = useState<VizMap>(new Map())
  const [specs, setSpecs] = useState<SpecMap>(new Map())
  const [results, setResults] = useState<Record<string, CardChartRun>>({})
  const [globalFilters, setGlobalFilters] = useState<GlobalFilters>(EMPTY_GLOBAL_FILTERS)
  const [editMode, setEditMode] = useState(false)
  const [savingLayout, setSavingLayout] = useState(false)
  const [shareOpen, setShareOpen] = useState(false)
  const [addOpen, setAddOpen] = useState<'chart' | 'text' | null>(null)
  const [fullscreenCard, setFullscreenCard] = useState<string | null>(null)
  const [texts, setTexts] = useState<Record<string, string>>({})
  const chips = useCrossFilterStore((s) => s.chips)
  const applyChip = useCrossFilterStore((s) => s.applyChip)
  const removeChip = useCrossFilterStore((s) => s.removeChip)
  const clearChips = useCrossFilterStore((s) => s.clearChips)

  // ---- load dashboard + per-card charts ---------------------------------------
  useEffect(() => {
    let alive = true
    async function load(): Promise<void> {
      try {
        const res = await getDashboard(id)
        if (!alive || res.status !== 200) return
        const data = res.data
        const parsed = parseDashboardCards(data.cards, data.layout)
        setPayload(data)
        setCards(parsed)
        setLayout(buildRglLayout(parsed))
        meta.current = {
          etag: data.etag, layout: data.layout, filters: data.filters, settings: data.settings,
        }
        setTexts(Object.fromEntries(parsed.filter((c) => c.kind === 'text').map((c) => [c.id, c.text])))
        setResults(Object.fromEntries(parsed.map((c) => [c.id, IDLE])))

        const info: VizMap = new Map()
        const parsedSpecs: SpecMap = new Map()
        await Promise.all(
          parsed
            .filter((card) => card.kind === 'chart' && card.chartId !== null)
            .map(async (card) => {
              const chartId = card.chartId
              if (chartId === null) return
              try {
                const chartRes = await getChart(chartId)
                if (!alive || chartRes.status !== 200) return
                const chart = chartRes.data
                info.set(card.id, {
                  viz: chart.viz_type as VizType,
                  config: parseVizConfig(chart.viz_config),
                  spec: chart.query_spec as QueryRunRequestSpec,
                  dataSourceId: chart.data_source_id,
                })
                parsedSpecs.set(card.id, parseQuerySpec(chart.query_spec))
              } catch {
                // Renders as chart-unavailable.
              }
            }),
        )
        if (!alive) return
        setChartInfo(info)
        setSpecs(parsedSpecs)
      } catch (error) {
        if (alive) setLoadError(error instanceof Error ? error.message : 'load failed')
      }
    }
    void load()
    return () => {
      alive = false
    }
  }, [id])

  // ---- effective filters ------------------------------------------------------
  const specList = useMemo(() => cards.map((c) => specs.get(c.id)).filter((s) => s !== undefined), [cards, specs])
  const dimensionNames = useMemo(() => collectDimensionNames(specList), [specList])
  const dateSupported = useMemo(() => hasTimeDimension(specList), [specList])
  const dimensionOptions = useMemo(
    () => collectDimensionValueOptions(specList, cards.map((c) => results[c.id]?.result ?? null)),
    [cards, results, specList],
  )

  const effectiveFilters = useCallback(
    (cardId: string) => {
      const spec = specs.get(cardId)
      const card = cards.find((c) => c.id === cardId)
      if (spec === undefined || card === undefined) return []
      return computeCardFilters({ spec, globalFilters, chips, ignoreCrossFilter: card.ignoreCrossFilter })
    },
    [specs, cards, globalFilters, chips],
  )

  // ---- run all card queries (batched) ------------------------------------------
  const filterSignature = useMemo(
    () =>
      JSON.stringify(
        cards.map((c) => ({ id: c.id, filters: effectiveFilters(c.id) })),
      ),
    [cards, effectiveFilters],
  )
  const lastSignature = useRef('')
  const specsRef = useRef(specs)
  const chartInfoRef = useRef(chartInfo)
  const filtersFnRef = useRef(effectiveFilters)
  useEffect(() => {
    specsRef.current = specs
    chartInfoRef.current = chartInfo
    filtersFnRef.current = effectiveFilters
  })

  useEffect(() => {
    if (payload === null || cards.length === 0) return
    if (lastSignature.current === filterSignature) return
    lastSignature.current = filterSignature
    for (const card of cards) {
      if (card.kind !== 'chart' || !specsRef.current.has(card.id)) continue
      setResults((prev) => ({ ...prev, [card.id]: { ...IDLE, status: 'pending' } }))
      const spec = specsRef.current.get(card.id)
      const chart = chartInfoRef.current.get(card.id)
      if (spec === undefined || chart === undefined) {
        setResults((prev) => ({ ...prev, [card.id]: { ...IDLE, status: 'chart-error' } }))
        continue
      }
      const withFilters = specWithFilters(spec, filtersFnRef.current(card.id))
      void runQuery({ data_source_id: chart.dataSourceId, spec: withFilters })
        .then((res) => {
          if (res.status === 200) {
            setResults((prev) => ({
              ...prev,
              [card.id]: { status: 'ok', result: res.data, error: '', requestId: '' },
            }))
          } else {
            setResults((prev) => ({ ...prev, [card.id]: { ...IDLE, status: 'error' } }))
          }
        })
        .catch((error: unknown) => {
          setResults((prev) => ({
            ...prev,
            [card.id]: {
              status: 'error',
              result: null,
              error: error instanceof Error ? error.message : 'failed',
              requestId: '',
            },
          }))
        })
    }
  }, [filterSignature, payload, cards])

  // ---- layout editing ------------------------------------------------------------
  const onLayoutChange = (next: Layout): void => {
    if (!editMode) return
    setLayout(next)
    setCards((prev) =>
      prev.map((card) => {
        const item = next.find((entry) => entry.i === card.id)
        if (item === undefined) return card
        return { ...card, position: { x: item.x, y: item.y, w: item.w, h: item.h } }
      }),
    )
  }

  const nudge = useCallback((cardId: string, dx: number, dy: number, dw: number, dh: number): void => {
    setCards((prev) =>
      prev.map((card) => {
        if (card.id !== cardId) return card
        return {
          ...card,
          position: {
            x: Math.max(0, card.position.x + dx),
            y: Math.max(0, card.position.y + dy),
            w: Math.max(2, card.position.w + dw),
            h: Math.max(2, card.position.h + dh),
          },
        }
      }),
    )
    setLayout((prev) =>
      prev.map((item) => {
        if (item.i !== cardId) return item
        return {
          ...item,
          x: Math.max(0, item.x + dx),
          y: Math.max(0, item.y + dy),
          w: Math.max(2, item.w + dw),
          h: Math.max(2, item.h + dh),
        }
      }),
    )
  }, [])

  const saveLayout = async (): Promise<void> => {
    setSavingLayout(true)
    try {
      const res = await updateDashboardLayout(
        id,
        {
          layout: meta.current.layout,
          filters: meta.current.filters,
          settings: meta.current.settings,
          cards: toCardInputs(cards),
        },
        { headers: { 'If-Match': meta.current.etag } },
      )
      if (res.status === 200) {
        meta.current = { ...meta.current, etag: res.data.etag }
        toast.success(t('dashboards.layoutSaved'))
      } else if (res.status === 409) {
        toast.error(t('dashboards.layoutConflict'))
        void queryClient.invalidateQueries({ queryKey: getGetDashboardQueryKey(id) })
      } else {
        toast.error(t('common.errorGeneric'))
      }
    } catch {
      toast.error(t('common.errorGeneric'))
    } finally {
      setSavingLayout(false)
    }
  }

  // ---- card operations -------------------------------------------------------------
  const removeCard = (cardId: string): void => {
    setCards((prev) => prev.filter((card) => card.id !== cardId))
    setLayout((prev) => prev.filter((item) => item.i !== cardId))
  }
  const toggleUnlink = (cardId: string): void => {
    setCards((prev) => prev.map((c) => (c.id === cardId ? { ...c, ignoreCrossFilter: !c.ignoreCrossFilter } : c)))
  }
  const addChartCard = (chartId: string): void => {
    const localId = newLocalCardId()
    setCards((prev) => [
      ...prev,
      { id: localId, chartId, kind: 'chart', position: nextFreeSlot(prev), ignoreCrossFilter: false, text: '' },
    ])
    setAddOpen(null)
  }
  const addTextCard = (): void => {
    const localId = newLocalCardId()
    setCards((prev) => [
      ...prev,
      { id: localId, chartId: null, kind: 'text', position: nextFreeSlot(prev), ignoreCrossFilter: false, text: '' },
    ])
    setTexts((prev) => ({ ...prev, [localId]: '' }))
    setAddOpen(null)
  }

  const duplicateDashboardAction = async (): Promise<void> => {
    try {
      const res = await duplicateDashboard(id)
      if (res.status === 201) {
        toast.success(t('dashboards.duplicatedToast'))
        void navigate(`/dashboards/${res.data.id}`)
      } else {
        toast.error(t('common.errorGeneric'))
      }
    } catch {
      toast.error(t('common.errorGeneric'))
    }
  }

  // ---- render -----------------------------------------------------------------------
  if (loadError !== null) {
    return (
      <div className="mx-auto max-w-2xl pt-8">
        <ErrorState onRetry={() => window.location.reload()} />
      </div>
    )
  }
  if (payload === null) {
    return (
      <div className="mx-auto flex max-w-5xl flex-col gap-4" aria-busy="true">
        <Skeleton className="h-8 w-64" />
        <Skeleton className="h-12 w-full" />
        <div className="grid grid-cols-2 gap-3">
          <Skeleton className="h-48 w-full" />
          <Skeleton className="h-48 w-full" />
        </div>
      </div>
    )
  }

  const fullscreen = fullscreenCard !== null ? cards.find((c) => c.id === fullscreenCard) : undefined
  const fullscreenChart = fullscreen !== undefined ? chartInfo.get(fullscreen.id) : undefined
  const fullscreenRun = fullscreen !== undefined ? (results[fullscreen.id] ?? IDLE) : IDLE
  const fullscreenSpec = fullscreen !== undefined ? (specs.get(fullscreen.id) ?? null) : null
  const fullscreenVizConfig: VizConfig = fullscreenChart !== undefined ? fullscreenChart.config : {}
  const fullscreenViz: VizType = fullscreenChart !== undefined ? fullscreenChart.viz : 'table'

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="text-lg font-semibold tracking-tight">{payload.name}</h1>
        <Badge variant={payload.visibility === 'workspace' ? 'info' : 'secondary'}>
          {t(`dashboards.visibility${payload.visibility === 'workspace' ? 'Workspace' : 'Private'}`)}
        </Badge>
        <div className="ms-auto flex items-center gap-1.5">
          <Button size="sm" variant={editMode ? 'default' : 'outline'} onClick={() => setEditMode((v) => !v)}>
            <Pencil aria-hidden /> {editMode ? t('dashboards.viewMode') : t('dashboards.editMode')}
          </Button>
          {editMode && (
            <>
              <Button size="sm" variant="outline" onClick={() => setAddOpen('chart')}>
                <Plus aria-hidden /> {t('dashboards.addChart')}
              </Button>
              <Button size="sm" variant="outline" onClick={() => setAddOpen('text')}>
                <Type aria-hidden /> {t('dashboards.addText')}
              </Button>
              <Button size="sm" onClick={() => void saveLayout()} disabled={savingLayout}>
                <Save aria-hidden /> {savingLayout ? t('common.loading') : t('dashboards.saveLayout')}
              </Button>
            </>
          )}
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                size="icon"
                variant="ghost"
                aria-label={t('dashboards.duplicateAction')}
                onClick={() => void duplicateDashboardAction()}
              >
                <Copy aria-hidden />
              </Button>
            </TooltipTrigger>
            <TooltipContent>{t('dashboards.duplicateAction')}</TooltipContent>
          </Tooltip>
          <Button size="sm" variant="outline" onClick={() => setShareOpen(true)}>
            <Share2 aria-hidden /> {t('dashboards.shareAction')}
          </Button>
        </div>
      </div>

      <GlobalFilterBar
        dimensionNames={dimensionNames}
        dimensionOptions={dimensionOptions}
        filters={globalFilters}
        onChange={setGlobalFilters}
        dateSupported={dateSupported}
        chips={chips}
        onRemoveChip={removeChip}
        onClearChips={clearChips}
      />

      {cards.length === 0 ? (
        <EmptyState
          title={t('dashboards.empty')}
          {...(editMode ? {} : { description: t('dashboards.emptyHint') })}
        />
      ) : (
        <RglGridWrapperLazy layout={layout} editMode={editMode} onLayoutChange={onLayoutChange}>
          {cards.map((card) => {
            const chart = chartInfo.get(card.id)
            const run = results[card.id] ?? IDLE
            const spec = specs.get(card.id) ?? null
            const viz: VizType = chart?.viz ?? 'table'
            const config: VizConfig = chart?.config ?? {}
            const dimName = specs.get(card.id)?.dimensions[0]?.name ?? ''
            return (
              <div
                key={card.id}
                className="flex h-full flex-col overflow-hidden rounded-lg border border-border bg-surface shadow-card"
                dir="auto"
                tabIndex={editMode ? 0 : -1}
                onKeyDown={(event) => {
                  if (!editMode) return
                  const moves: Record<string, [number, number, number, number]> = {
                    ArrowUp: [0, -1, 0, 0],
                    ArrowDown: [0, 1, 0, 0],
                    ArrowLeft: [-1, 0, 0, 0],
                    ArrowRight: [1, 0, 0, 0],
                  }
                  const d = moves[event.key]
                  if (d === undefined) return
                  event.preventDefault()
                  const grow = event.shiftKey
                  nudge(card.id, d[0], d[1], grow ? d[0] : 0, grow ? d[1] : 0)
                }}
              >
                <div className="flex h-8 shrink-0 items-center gap-1 border-b border-border px-2">
                  {editMode && (
                    <span className="dash-card-drag cursor-grab text-fg-subtle" aria-hidden>
                      ⠿
                    </span>
                  )}
                  <span className="truncate text-2xs font-medium text-fg-muted" dir="auto">
                    {card.kind === 'text' ? t('dashboards.textCard') : (chart?.spec.model ?? '')}
                  </span>
                  {editMode && (
                    <span className="ms-auto flex items-center gap-0.5">
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <button
                            type="button"
                            aria-label={card.ignoreCrossFilter ? t('dashboards.relinkCard') : t('dashboards.unlinkCard')}
                            aria-pressed={card.ignoreCrossFilter}
                            className="rounded p-1 text-fg-subtle hover:text-fg"
                            onClick={() => toggleUnlink(card.id)}
                          >
                            {card.ignoreCrossFilter ? <Link2Off className="size-3.5" /> : <Link2 className="size-3.5" />}
                          </button>
                        </TooltipTrigger>
                        <TooltipContent>
                          {card.ignoreCrossFilter ? t('dashboards.relinkCard') : t('dashboards.unlinkCard')}
                        </TooltipContent>
                      </Tooltip>
                      <button
                        type="button"
                        aria-label={t('dashboards.removeCard')}
                        className="rounded p-1 text-fg-subtle hover:text-danger"
                        onClick={() => removeCard(card.id)}
                      >
                        <Trash2 className="size-3.5" />
                      </button>
                    </span>
                  )}
                  {!editMode && card.kind === 'chart' && (
                    <button
                      type="button"
                      className="ms-auto rounded p-1 text-fg-subtle hover:text-fg"
                      aria-label={t('dashboards.fullScreen')}
                      onClick={() => setFullscreenCard(card.id)}
                    >
                      <Maximize2 className="size-3.5" />
                    </button>
                  )}
                </div>
                <div className="min-h-0 flex-1 p-1">
                  {card.kind === 'text' ? (
                    <TextCardBody
                      text={texts[card.id] ?? ''}
                      editing={editMode}
                      onChange={(next) => setTexts((prev) => ({ ...prev, [card.id]: next }))}
                    />
                  ) : (
                    <ChartCardBody
                      run={run}
                      spec={spec === null ? null : (spec as unknown as QueryRunRequestSpec)}
                      viz={viz}
                      config={config}
                      chartName={dimName !== '' ? dimName : card.id}
                      height="100%"
                      {...(dimName !== ''
                        ? {
                            onCategoryClick: (category: string) => applyChip({ field: dimName, value: category }),
                          }
                        : {})}
                    />
                  )}
                </div>
              </div>
            )
          })}
        </RglGridWrapperLazy>
      )}

      <AddCardDialog mode={addOpen} onClose={() => setAddOpen(null)} onPickChart={addChartCard} onAddText={addTextCard} />

      {shareOpen && <ShareDialog dashboardId={id} onClose={() => setShareOpen(false)} />}

      <Dialog open={fullscreenCard !== null} onOpenChange={(open) => !open && setFullscreenCard(null)}>
        <DialogContent className="max-w-4xl" aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>{t('dashboards.fullScreenTitle')}</DialogTitle>
          </DialogHeader>
          <div className="h-[60vh]">
            {fullscreen !== undefined && (
              <ChartCardBody
                run={fullscreenRun}
                spec={fullscreenSpec === null ? null : (fullscreenSpec as unknown as QueryRunRequestSpec)}
                viz={fullscreenViz}
                config={fullscreenVizConfig}
                chartName={fullscreen.id}
                height="100%"
              />
            )}
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}

// ---- lazy RGL wrapper (RGL + CSS stay out of the main bundle) --------------------
const RglGridLazy = lazy(async () => {
  const module = await import('./rgl-grid')
  return { default: module.default }
})

function RglGridWrapperLazy({
  layout,
  editMode,
  onLayoutChange,
  children,
}: {
  layout: Layout
  editMode: boolean
  onLayoutChange: (layout: Layout) => void
  children: ReactNode
}) {
  return (
    <Suspense fallback={<Skeleton className="h-64 w-full" />}>
      <RglGridLazy layout={layout} editMode={editMode} onLayoutChange={onLayoutChange}>
        {children}
      </RglGridLazy>
    </Suspense>
  )
}

// ---- add-card picker -----------------------------------------------------------

function AddCardDialog({
  mode,
  onClose,
  onPickChart,
  onAddText,
}: {
  mode: 'chart' | 'text' | null
  onClose: () => void
  onPickChart: (chartId: string) => void
  onAddText: () => void
}) {
  const { t } = useTranslation()
  const open = mode !== null
  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="max-w-md" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{mode === 'text' ? t('dashboards.addText') : t('dashboards.addChart')}</DialogTitle>
        </DialogHeader>
        {mode === 'chart' && <AddChartPicker onPick={onPickChart} />}
        {mode === 'text' && (
          <Button
            onClick={() => {
              onAddText()
              onClose()
            }}
          >
            {t('dashboards.addTextConfirm')}
          </Button>
        )}
      </DialogContent>
    </Dialog>
  )
}

function AddChartPicker({ onPick }: { onPick: (chartId: string) => void }) {
  const { t } = useTranslation()
  const [charts, setCharts] = useState<Array<{ id: string; name: string }> | null>(null)
  useEffect(() => {
    let alive = true
    async function load(): Promise<void> {
      const res = await listCharts({ page: 1, page_size: 100 })
      if (!alive || res.status !== 200) return
      setCharts(res.data.items.map((c) => ({ id: c.id, name: c.name })))
    }
    void load()
    return () => {
      alive = false
    }
  }, [])
  if (charts === null) {
    return (
      <div className="flex flex-col gap-2" aria-busy="true">
        <Skeleton className="h-8 w-full" />
        <Skeleton className="h-8 w-full" />
      </div>
    )
  }
  if (charts.length === 0) {
    return <p className="text-xs text-fg-muted">{t('dashboards.addChartNone')}</p>
  }
  return (
    <ul className="flex max-h-72 flex-col gap-1 overflow-auto">
      {charts.map((chart) => (
        <li key={chart.id}>
          <button
            type="button"
            className="w-full rounded-md px-2 py-1.5 text-start text-xs text-fg hover:bg-surface-2"
            onClick={() => onPick(chart.id)}
          >
            {chart.name}
          </button>
        </li>
      ))}
    </ul>
  )
}
