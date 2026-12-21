import type {
  DashboardCardInput,
  DashboardCardPayload,
  PublicCard,
  QueryRunResponse,
} from '@/api/generated/model'
import type { Layout } from 'react-grid-layout'
import { buildSpec, type BuilderFilter, type BuilderState } from '@/features/explore/explore-shared'
import type { CrossFilterChip } from './cross-filter-store'

/**
 * JSX-free helpers for the dashboards feature: defensive parsing of stored
 * cards (position/overrides are loose server blobs), filter merging with the
 * same add/replace-by-field rule as Explore, RGL layout building and the
 * layout-PUT payload assembly. Both the authenticated dashboard view and the
 * public viewer go through these helpers.
 */

export const GRID_COLS = 12
export const GRID_ROW_HEIGHT = 60
export const GRID_MARGIN: readonly [number, number] = [12, 12]

export const DEFAULT_CARD_POSITION: CardPosition = { x: 0, y: 0, w: 6, h: 4 }

export interface CardPosition {
  x: number
  y: number
  w: number
  h: number
}

export interface DashboardCardRecord {
  id: string
  /** null for text cards (and for chart cards whose chart vanished). */
  chartId: string | null
  kind: 'chart' | 'text'
  position: CardPosition
  /** Cross-filtering opt-out stored in the card overrides blob. */
  ignoreCrossFilter: boolean
  /** Text cards only. */
  text: string
}

/** yyyy-mm-dd strings from the date inputs; empty string = unset. */
export interface DateRange {
  from: string
  to: string
}

/** Values typed into the global per-dimension filter inputs. */
export type DimensionValues = Record<string, string>

export interface GlobalFilters {
  dateRange: DateRange
  dimensionValues: DimensionValues
}

export const EMPTY_GLOBAL_FILTERS: GlobalFilters = { dateRange: { from: '', to: '' }, dimensionValues: {} }

function positiveInt(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) && value >= 0 ? Math.round(value) : fallback
}

/** Defensive position read: server blobs may hold anything. */
export function parseCardPosition(raw: unknown): CardPosition {
  if (typeof raw !== 'object' || raw === null) return { ...DEFAULT_CARD_POSITION }
  const record = raw as Record<string, unknown>
  return {
    x: positiveInt(record.x, DEFAULT_CARD_POSITION.x),
    y: positiveInt(record.y, DEFAULT_CARD_POSITION.y),
    w: positiveInt(record.w, DEFAULT_CARD_POSITION.w),
    h: positiveInt(record.h, DEFAULT_CARD_POSITION.h),
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

/**
 * Normalize the stored cards of a dashboard. Layout items are the fallback
 * source for positions (older payloads may lack card.position).
 */
export function parseDashboardCards(
  cards: DashboardCardPayload[],
  layout: unknown[],
): DashboardCardRecord[] {
  const layoutPositions = new Map<string, CardPosition>()
  for (const item of layout) {
    if (!isRecord(item)) continue
    const key = item.i
    if (typeof key !== 'string' || key === '') continue
    layoutPositions.set(key, parseCardPosition(item))
  }
  return cards.map((card, index) => {
    const fallbackKey = `card-${index}`
    const position = isRecord(card.position) && Object.keys(card.position).length > 0
      ? parseCardPosition(card.position)
      : (layoutPositions.get(card.id) ?? layoutPositions.get(fallbackKey) ?? { ...DEFAULT_CARD_POSITION })
    const overrides = isRecord(card.overrides) ? card.overrides : {}
    const kind = card.kind === 'text' ? 'text' : 'chart'
    return {
      id: card.id,
      chartId: kind === 'chart' && typeof card.chart_id === 'string' && card.chart_id !== '' ? card.chart_id : null,
      kind,
      position,
      ignoreCrossFilter: overrides.ignoreCrossFilter === true,
      text: kind === 'text' && typeof card.text === 'string' ? card.text : '',
    }
  })
}

/** Public viewer variant of parseDashboardCards (positions are optional). */
export function parsePublicCards(cards: PublicCard[], layout: unknown[]): DashboardCardRecord[] {
  const layoutPositions = new Map<string, CardPosition>()
  for (const item of layout) {
    if (!isRecord(item)) continue
    const key = item.i
    if (typeof key !== 'string' || key === '') continue
    layoutPositions.set(key, parseCardPosition(item))
  }
  return cards.map((card, index) => {
    const position =
      card.position !== undefined && isRecord(card.position) && Object.keys(card.position).length > 0
        ? parseCardPosition(card.position)
        : (layoutPositions.get(card.id) ?? { x: 0, y: index * 4, w: 6, h: 4 })
    const overrides = isRecord(card.overrides) ? card.overrides : {}
    const kind = card.kind === 'text' ? 'text' : 'chart'
    return {
      id: card.id,
      chartId: typeof card.chart_id === 'string' && card.chart_id !== '' ? card.chart_id : null,
      kind,
      position,
      ignoreCrossFilter: overrides.ignoreCrossFilter === true,
      text: typeof card.text === 'string' ? card.text : '',
    }
  })
}

/** RGL layout items from the current card records. */
export function buildRglLayout(cards: DashboardCardRecord[]): Layout {
  return cards.map((card) => ({
    i: card.id,
    x: card.position.x,
    y: card.position.y,
    w: card.position.w,
    h: card.position.h,
    minW: 2,
    minH: 2,
  }))
}

/**
 * Add/replace a scalar equality filter by field name — the same rule the
 * server applies for public filter_overrides and Explore uses for edits.
 */
export function mergeScalarFilter(filters: BuilderFilter[], field: string, value: string): BuilderFilter[] {
  const kept = filters.filter((filter) => filter.field !== field)
  const valueTrimmed = value.trim()
  if (valueTrimmed === '') return kept
  return [...kept, { field, op: 'eq', value: valueTrimmed }]
}

/**
 * Merge a date range onto the spec: gte/lte pair on the first time-grained
 * dimension (or an existing filter field when the spec already filters it).
 * Specs without any time field skip the range entirely.
 */
export function applyDateRange(filters: BuilderFilter[], spec: BuilderState, range: DateRange): BuilderFilter[] {
  const { from, to } = range
  if (from === '' && to === '') return filters
  const timeDim = spec.dimensions.find((dim) => dim.grain !== undefined)
  const field = timeDim?.name ?? spec.filters[0]?.field
  if (field === undefined) return filters
  const kept = filters.filter((filter) => filter.field !== field)
  const withFrom = from !== '' ? [...kept, { field, op: 'gte' as const, value: from }] : kept
  return to !== '' ? [...withFrom, { field, op: 'lte' as const, value: to }] : withFrom
}

/**
 * Effective filter list for one card: stored filters, then the global
 * dimension values and date range, then cross-filter chips (unless the card
 * opts out). Every step replaces by field name.
 */
export function computeCardFilters(input: {
  spec: BuilderState
  globalFilters: GlobalFilters
  chips: CrossFilterChip[]
  ignoreCrossFilter: boolean
}): BuilderFilter[] {
  let filters = input.spec.filters
  for (const [field, value] of Object.entries(input.globalFilters.dimensionValues)) {
    if (value.trim() !== '') filters = mergeScalarFilter(filters, field, value.trim())
  }
  filters = applyDateRange(filters, input.spec, input.globalFilters.dateRange)
  if (!input.ignoreCrossFilter) {
    for (const chip of input.chips) {
      filters = mergeScalarFilter(filters, chip.field, chip.value)
    }
  }
  return filters
}

/** Unique dimension names across card specs, in stable first-seen order. */
export function collectDimensionNames(specs: BuilderState[]): string[] {
  const seen = new Set<string>()
  for (const spec of specs) {
    for (const dim of spec.dimensions) {
      if (!seen.has(dim.name)) seen.add(dim.name)
    }
  }
  return [...seen]
}

/** First time-grained dimension name across specs (date range target hint). */
export function hasTimeDimension(specs: BuilderState[]): boolean {
  return specs.some((spec) => spec.dimensions.some((dim) => dim.grain !== undefined))
}

const MAX_DIMENSION_OPTIONS = 50

function cellToOption(value: unknown): string {
  if (value === null || value === undefined) return ''
  return String(value)
}

/**
 * Candidate values for the per-dimension global filters, harvested from the
 * card results already loaded (dimension columns are the first N cells of
 * each row). Fields without any loaded rows keep an empty option list.
 */
export function collectDimensionValueOptions(
  specs: BuilderState[],
  results: Array<QueryRunResponse | null>,
): Record<string, string[]> {
  const options: Record<string, Set<string>> = {}
  for (const spec of specs) {
    spec.dimensions.forEach((dim, index) => {
      if (options[dim.name] === undefined) options[dim.name] = new Set()
      const bucket = options[dim.name]
      if (bucket === undefined || bucket.size >= MAX_DIMENSION_OPTIONS) return
      for (const result of results) {
        if (result === null || !result.ok) continue
        for (const row of result.rows) {
          const option = cellToOption(row[index])
          if (option !== '') bucket.add(option)
          if (bucket.size >= MAX_DIMENSION_OPTIONS) break
        }
      }
    })
  }
  const out: Record<string, string[]> = {}
  for (const [field, bucket] of Object.entries(options)) out[field] = [...bucket].sort()
  return out
}

/**
 * Rebuild a runnable spec from a stored one with the effective filters.
 * Model/measures/dimensions/sort/limit pass through untouched.
 */
export function specWithFilters(spec: BuilderState, filters: BuilderFilter[]): ReturnType<typeof buildSpec> {
  return buildSpec({ ...spec, filters })
}

/** Layout PUT cards array: positions come from the final RGL coordinates. */
export function toCardInputs(cards: DashboardCardRecord[]): DashboardCardInput[] {
  return cards.map((card) => {
    const base: DashboardCardInput = {
      kind: card.kind,
      position: { x: card.position.x, y: card.position.y, w: card.position.w, h: card.position.h },
    }
    if (card.kind === 'chart' && card.chartId !== null) {
      return { ...base, chart_id: card.chartId, overrides: card.ignoreCrossFilter ? { ignoreCrossFilter: true } : {} }
    }
    return { ...base, text: card.text }
  })
}

/** Next free slot for a new card: first row with space in the first half. */
export function nextFreeSlot(cards: DashboardCardRecord[]): CardPosition {
  const maxY = cards.reduce((max, card) => Math.max(max, card.position.y + card.position.h), 0)
  return { x: 0, y: maxY, w: 6, h: 4 }
}

/** Client-side card id for cards that were never saved (server re-ids on PUT). */
export function newLocalCardId(): string {
  return typeof crypto !== 'undefined' && 'randomUUID' in crypto
    ? crypto.randomUUID()
    : `local-${Date.now()}-${Math.round(Math.random() * 1e9)}`
}
