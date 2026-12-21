import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router-dom'
import { Skeleton } from '@/components/ui/skeleton'
import { EmptyState } from '@/components/states/state-components'
import { ChartCardBody, TextCardBody, type CardChartRun } from '@/features/dashboards/card-view'
import { GlobalFilterBar } from '@/features/dashboards/filter-bar'
import {
  EMPTY_GLOBAL_FILTERS,
  buildRglLayout,
  collectDimensionNames,
  collectDimensionValueOptions,
  computeCardFilters,
  hasTimeDimension,
  parsePublicCards,
  specWithFilters,
  type DashboardCardRecord,
  type GlobalFilters,
} from '@/features/dashboards/dashboard-shared'
import { useCrossFilterStore } from '@/features/dashboards/cross-filter-store'
import { parseQuerySpec, parseVizConfig } from '@/features/explore/explore-shared'
import { getPublicDashboard, runPublicCardQuery } from '@/api/generated'
import type { PublicCard, QueryRunRequestSpec } from '@/api/generated/model'
import type { VizConfig, VizType } from '@/components/charts/chart-option'

/**
 * Read-only public viewer for share tokens: same grid and filter bar as the
 * authenticated dashboard view, zero chrome. Card queries run through
 * /public/query — the server executes only the dashboard's own stored specs;
 * the caller passes filter overrides for dimensions the cards already use.
 */

type CardVizInfo = { viz: VizType; config: VizConfig; spec: QueryRunRequestSpec }

const IDLE: CardChartRun = { status: 'idle', result: null, error: '', requestId: '' }

const RglGridLazy = lazy(async () => {
  const module = await import('@/features/dashboards/rgl-grid')
  return { default: module.default }
})

function RglGridFrame({ layout, children }: { layout: Array<{ i: string; x: number; y: number; w: number; h: number }>; children: ReactNode }) {
  return (
    <Suspense fallback={<Skeleton className="h-64 w-full" />}>
      <RglGridLazy layout={layout} editMode={false} onLayoutChange={() => undefined}>
        {children}
      </RglGridLazy>
    </Suspense>
  )
}

export default function PublicViewer() {
  const { t } = useTranslation()
  const { token = '' } = useParams<{ token: string }>()

  const [payload, setPayload] = useState<{
    id: string
    name: string
    layout: unknown[]
    filters: unknown[]
    settings: Record<string, unknown>
    cards: PublicCard[]
  } | null>(null)
  const [notFound, setNotFound] = useState(false)
  const [cards, setCards] = useState<DashboardCardRecord[]>([])
  const [layout, setLayout] = useState<Array<{ i: string; x: number; y: number; w: number; h: number }>>([])
  const [chartInfo, setChartInfo] = useState<Map<string, CardVizInfo>>(new Map())
  const [specs, setSpecs] = useState<Map<string, ReturnType<typeof parseQuerySpec>>>(new Map())
  const [results, setResults] = useState<Record<string, CardChartRun>>({})
  const [globalFilters, setGlobalFilters] = useState<GlobalFilters>(EMPTY_GLOBAL_FILTERS)
  const chips = useCrossFilterStore((s) => s.chips)
  const applyChip = useCrossFilterStore((s) => s.applyChip)
  const removeChip = useCrossFilterStore((s) => s.removeChip)
  const clearChips = useCrossFilterStore((s) => s.clearChips)

  // ---- load ---------------------------------------------------------------
  useEffect(() => {
    let alive = true
    async function load(): Promise<void> {
      try {
        const res = await getPublicDashboard(token)
        if (!alive || res.status !== 200) {
          setNotFound(true)
          return
        }
        const data = res.data
        const parsed = parsePublicCards(data.cards, data.layout)
        setPayload({
          id: data.id,
          name: data.name,
          layout: data.layout,
          filters: data.filters,
          settings: data.settings,
          cards: data.cards,
        })
        setCards(parsed)
        setLayout(
          buildRglLayout(parsed).map((item) => ({
            i: item.i, x: item.x, y: item.y, w: item.w, h: item.h,
          })),
        )
        setResults(Object.fromEntries(parsed.map((c) => [c.id, IDLE])))

        const info = new Map<string, CardVizInfo>()
        const parsedSpecs = new Map<string, ReturnType<typeof parseQuerySpec>>()
        for (const [index, card] of data.cards.entries()) {
          const record = parsed[index]
          if (record === undefined || record.kind !== 'chart') continue
          const vizType = typeof card.viz_type === 'string' ? card.viz_type : 'table'
          const rawSpec = card.query_spec ?? {}
          info.set(record.id, {
            viz: vizType as VizType,
            config: parseVizConfig(rawSpec),
            spec: rawSpec as QueryRunRequestSpec,
          })
          parsedSpecs.set(record.id, parseQuerySpec(rawSpec))
        }
        setChartInfo(info)
        setSpecs(parsedSpecs)
      } catch {
        if (alive) setNotFound(true)
      }
    }
    void load()
    return () => {
      alive = false
    }
  }, [token])

  // ---- filters ------------------------------------------------------------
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

  // ---- batched card queries -----------------------------------------------
  const filterSignature = useMemo(
    () => JSON.stringify(cards.map((c) => ({ id: c.id, filters: effectiveFilters(c.id) }))),
    [cards, effectiveFilters],
  )
  const lastSignature = useRef('')
  const specsRef = useRef(specs)
  const filtersFnRef = useRef(effectiveFilters)
  useEffect(() => {
    specsRef.current = specs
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
      if (spec === undefined) continue
      const withFilters = specWithFilters(spec, filtersFnRef.current(card.id))
      const filterOverrides: Record<string, unknown> = {}
      for (const filter of withFilters.filters ?? []) filterOverrides[filter.field] = filter.value
      void runPublicCardQuery({ token, card_id: card.id, filter_overrides: filterOverrides })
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
        .catch(() => {
          setResults((prev) => ({ ...prev, [card.id]: { ...IDLE, status: 'error' } }))
        })
    }
  }, [filterSignature, payload, cards, token])

  // ---- render ---------------------------------------------------------------
  if (notFound) {
    return (
      <main className="flex min-h-screen items-center justify-center bg-bg p-6">
        <EmptyState title={t('public.notFound')} description={t('public.notFoundHint')} />
      </main>
    )
  }
  if (payload === null) {
    return (
      <main className="mx-auto max-w-5xl p-6" aria-busy="true">
        <Skeleton className="mb-4 h-8 w-64" />
        <div className="grid grid-cols-2 gap-3">
          <Skeleton className="h-48" />
          <Skeleton className="h-48" />
        </div>
      </main>
    )
  }

  return (
    <main className="mx-auto max-w-6xl p-4">
      <div className="mb-3 flex flex-col gap-2">
        <h1 className="text-lg font-semibold tracking-tight">{payload.name}</h1>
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
      </div>
      {cards.length === 0 ? (
        <EmptyState title={t('public.empty')} />
      ) : (
        <RglGridFrame layout={layout}>
          {cards.map((card) => {
            const viz = chartInfo.get(card.id)
            const run = results[card.id] ?? IDLE
            const spec = specs.get(card.id) ?? null
            const vizType: VizType = viz?.viz ?? 'table'
            const config: VizConfig = viz?.config ?? {}
            const dimName = specs.get(card.id)?.dimensions[0]?.name ?? ''
            return (
              <div
                key={card.id}
                className="flex h-full flex-col overflow-hidden rounded-lg border border-border bg-surface shadow-card"
                dir="auto"
              >
                <div className="min-h-0 flex-1 p-1">
                  {card.kind === 'text' ? (
                    <TextCardBody text={card.text} editing={false} />
                  ) : (
                    <ChartCardBody
                      run={run}
                      spec={spec === null ? null : (spec as unknown as QueryRunRequestSpec)}
                      viz={vizType}
                      config={config}
                      chartName={dimName !== '' ? dimName : card.id}
                      height="100%"
                      {...(dimName !== ''
                        ? { onCategoryClick: (category: string) => applyChip({ field: dimName, value: category }) }
                        : {})}
                    />
                  )}
                </div>
              </div>
            )
          })}
        </RglGridFrame>
      )}
    </main>
  )
}
