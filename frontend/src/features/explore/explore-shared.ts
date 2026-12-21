import { ApiError } from '@/api/client'
import { formatNumber } from '@/lib/format/numbers'
import {
  ChartCreateVizType,
  ChartCreateVisibility,
  QueryRunRequestSpecDimensionsItemGrain,
  QueryRunRequestSpecFiltersItemOp,
  QueryRunRequestSpecSortItemDir,
} from '@/api/generated/model'
import type {
  ChartFull,
  QueryRunRequestSpec,
  QueryRunRequestSpecDimensionsItem,
  QueryRunRequestSpecFiltersItem,
  QueryRunRequestSpecSortItem,
} from '@/api/generated/model'
import type { VizConfig, VizType } from '@/components/charts/chart-option'
import { DEFAULT_TOP_N } from '@/components/charts/chart-option'

/**
 * Shared, JSX-free helpers for the Explore builder: spec assembly from the
 * builder state, defensive hydration of a saved chart's QuerySpec/viz
 * config, viz-type mapping to the API enum (donut = pie + config flag, pivot
 * renders as table), filter op catalogs and the ApiError → message mapping.
 */

export type Grain = QueryRunRequestSpecDimensionsItemGrain
export type FilterOp = QueryRunRequestSpecFiltersItemOp
export type SortDir = QueryRunRequestSpecSortItemDir

export const GRAINS = ['hour', 'day', 'week', 'month', 'quarter', 'year'] as const satisfies readonly Grain[]

export const GRAIN_LABEL_KEYS: Record<Grain, string> = {
  hour: 'explore.grainHour',
  day: 'explore.grainDay',
  week: 'explore.grainWeek',
  month: 'explore.grainMonth',
  quarter: 'explore.grainQuarter',
  year: 'explore.grainYear',
}

/** Ops surfaced in the filter editor. */
export const FILTER_OPS = [
  'eq',
  'neq',
  'in',
  'not_in',
  'contains',
  'starts_with',
  'gt',
  'gte',
  'lt',
  'lte',
  'is_null',
  'not_null',
  'is_true',
  'is_false',
  'relative',
] as const satisfies readonly FilterOp[]

export const OP_LABEL_KEYS: Record<FilterOp, string> = {
  eq: 'explore.opEq',
  neq: 'explore.opNeq',
  in: 'explore.opIn',
  not_in: 'explore.opNotIn',
  contains: 'explore.opContains',
  starts_with: 'explore.opStartsWith',
  gt: 'explore.opGt',
  gte: 'explore.opGte',
  lt: 'explore.opLt',
  lte: 'explore.opLte',
  is_null: 'explore.opIsNull',
  not_null: 'explore.opNotNull',
  is_true: 'explore.opIsTrue',
  is_false: 'explore.opIsFalse',
  between: 'explore.opBetween',
  before: 'explore.opBefore',
  after: 'explore.opAfter',
  relative: 'explore.opRelative',
}

const VALUE_OPS: readonly FilterOp[] = [
  'eq',
  'neq',
  'in',
  'not_in',
  'contains',
  'starts_with',
  'gt',
  'gte',
  'lt',
  'lte',
]

export function opNeedsValue(op: FilterOp): boolean {
  return op === 'relative' || VALUE_OPS.includes(op)
}

/**
 * The relative ranges the API accepts (the contract's authority is the
 * server; this list mirrors it for the picker). The two rolling kinds take
 * a length N.
 */
export const RELATIVE_RANGES = [
  'today',
  'yesterday',
  'last_7_days',
  'last_30_days',
  'this_week',
  'this_month',
  'this_quarter',
  'last_quarter',
  'this_year',
  'month_to_date',
  'quarter_to_date',
  'year_to_date',
] as const

export const ROLLING_KINDS = ['last_n_days', 'last_n_months'] as const

export type RelativeRange = (typeof RELATIVE_RANGES)[number] | (typeof ROLLING_KINDS)[number]

export const RELATIVE_LABEL_KEYS: Record<RelativeRange, string> = {
  today: 'explore.rel.today',
  yesterday: 'explore.rel.yesterday',
  last_7_days: 'explore.rel.last7',
  last_30_days: 'explore.rel.last30',
  this_week: 'explore.rel.thisWeek',
  this_month: 'explore.rel.thisMonth',
  this_quarter: 'explore.rel.thisQuarter',
  last_quarter: 'explore.rel.lastQuarter',
  this_year: 'explore.rel.thisYear',
  month_to_date: 'explore.rel.mtd',
  quarter_to_date: 'explore.rel.qtd',
  year_to_date: 'explore.rel.ytd',
  last_n_days: 'explore.rel.lastNDays',
  last_n_months: 'explore.rel.lastNMonths',
}

/** Is this value text a well-formed rolling range ("last_n_days:30")? */
export function isRollingValue(text: string): boolean {
  const match = /^(last_n_days|last_n_months):(\d+)$/.exec(text.trim())
  if (!match) return false
  const n = Number(match[2])
  const max = match[1] === 'last_n_months' ? 120 : 3650
  return Number.isInteger(n) && n >= 1 && n <= max
}

export interface BuilderFilter {
  field: string
  op: FilterOp
  /** Raw input text; parsed when the spec is built. */
  value: string
}

export interface BuilderSort {
  field: string
  dir: SortDir
}

export interface BuilderState {
  model: string
  measures: string[]
  dimensions: QueryRunRequestSpecDimensionsItem[]
  filters: BuilderFilter[]
  sort: BuilderSort[]
  limit: number | null
  /** Period comparison (SEM-13): shown when the query has a time range. */
  compare?: CompareType | null
}

/** The comparison types the API supports, in picker order. */
export const COMPARE_TYPES = ['previous_period', 'previous_month', 'previous_quarter', 'previous_year'] as const

export type CompareType = (typeof COMPARE_TYPES)[number]

export const COMPARE_LABEL_KEYS: Record<CompareType, string> = {
  previous_period: 'explore.compare.previous_period',
  previous_month: 'explore.compare.previous_month',
  previous_quarter: 'explore.compare.previous_quarter',
  previous_year: 'explore.compare.previous_year',
}

/** Numeric-looking text is sent as a number, everything else as a string. */
function coerceScalar(text: string): string | number {
  const trimmed = text.trim()
  if (trimmed !== '' && Number.isFinite(Number(trimmed))) return Number(trimmed)
  return trimmed
}

function parseFilterValue(filter: BuilderFilter): unknown {
  const trimmed = filter.value.trim()
  if (filter.op === 'in' || filter.op === 'not_in') {
    return trimmed
      .split(',')
      .map((part) => coerceScalar(part))
      .filter((part) => part !== '')
  }
  // A rolling range is authored as "last_n_days:30" and sent in the
  // object form the API canonicalizes: {relative, n}.
  if (filter.op === 'relative' && isRollingValue(trimmed)) {
    const at = trimmed.indexOf(':')
    return { relative: trimmed.slice(0, at), n: Number(trimmed.slice(at + 1)) }
  }
  return coerceScalar(trimmed)
}

/** Assemble the QueryRunRequestSpec from the builder state (omits empties). */
export function buildSpec(state: BuilderState): QueryRunRequestSpec {
  const spec: QueryRunRequestSpec = { model: state.model }
  if (state.measures.length > 0) spec.measures = [...state.measures]
  if (state.dimensions.length > 0) {
    spec.dimensions = state.dimensions.map((dim) =>
      dim.grain !== undefined ? { name: dim.name, grain: dim.grain } : { name: dim.name },
    )
  }
  if (state.filters.length > 0) {
    spec.filters = state.filters.map((filter) => {
      const item: QueryRunRequestSpecFiltersItem = { field: filter.field, op: filter.op }
      if (opNeedsValue(filter.op)) item.value = parseFilterValue(filter)
      return item
    })
  }
  if (state.sort.length > 0) {
    spec.sort = state.sort.map((sortItem): QueryRunRequestSpecSortItem => {
      if (sortItem.dir === 'desc') return { field: sortItem.field, dir: 'desc' }
      return { field: sortItem.field, dir: 'asc' }
    })
  }
  if (state.limit !== null) spec.limit = state.limit
  // `compare` rides along as the API's QuerySpec defines it; the stale
  // QueryRunRequestSpec alias predates the field (see ADR-0018's note on
  // generated aliases).
  if (state.compare) {
    ;(spec as QueryRunRequestSpec & { compare?: { type: CompareType } }).compare = {
      type: state.compare,
    }
  }
  return spec
}

/** "model.field op value" / "model.field op" in plain language (no SQL). */
export function filterSummary(filter: BuilderFilter, t: (key: string) => string): string {
  const opText = t(OP_LABEL_KEYS[filter.op])
  if (!opNeedsValue(filter.op)) return `${filter.field} ${opText}`
  const raw = filter.value.trim()
  // Relative ranges read in plain language: a known name translates, and a
  // rolling range names its kind plus the length.
  if (filter.op === 'relative') {
    const labelKey = RELATIVE_LABEL_KEYS[raw as RelativeRange]
    if (labelKey) return `${filter.field} ${opText} ${t(labelKey)}`
    if (isRollingValue(raw)) {
      const at = raw.indexOf(':')
      const kind = raw.slice(0, at) as (typeof ROLLING_KINDS)[number]
      return `${filter.field} ${opText} ${t(RELATIVE_LABEL_KEYS[kind])} ${formatNumber(Number(raw.slice(at + 1)))}`
    }
  }
  return `${filter.field} ${opText} ${raw}`
}

export function sortSummary(sortItem: BuilderSort, t: (key: string) => string): string {
  const dirText = t(sortItem.dir === 'desc' ? 'explore.dirDesc' : 'explore.dirAsc')
  return `${sortItem.field} ${dirText}`
}


function isGrain(value: unknown): value is Grain {
  return typeof value === 'string' && GRAINS.includes(value as Grain)
}

function isFilterOp(value: unknown): value is FilterOp {
  return typeof value === 'string' && value in OP_LABEL_KEYS
}

function stringArray(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  return value.filter((item): item is string => typeof item === 'string' && item.trim() !== '')
}

/**
 * Hydrate the builder state from a saved chart's QuerySpec. The generated
 * type for query_spec is a loose record, so every field is re-validated —
 * malformed data falls back to defaults instead of crashing the page.
 */
export function parseQuerySpec(raw: ChartFull['query_spec']): BuilderState {
  const model = typeof raw.model === 'string' ? raw.model : ''
  const dimensions: QueryRunRequestSpecDimensionsItem[] = recordsOf(raw.dimensions)
    .map((item): QueryRunRequestSpecDimensionsItem | null => {
      const name = item.name
      if (typeof name !== 'string' || name === '') return null
      return isGrain(item.grain) ? { name, grain: item.grain } : { name }
    })
    .filter((dim): dim is QueryRunRequestSpecDimensionsItem => dim !== null)
  const filters: BuilderFilter[] = recordsOf(raw.filters)
    .map((item): BuilderFilter | null => {
      const field = item.field
      if (typeof field !== 'string' || !isFilterOp(item.op)) return null
      const rawValue = item.value
      const rolling =
        rawValue !== null && typeof rawValue === 'object' && !Array.isArray(rawValue)
          ? (rawValue as Record<string, unknown>)
          : null
      const value =
        typeof rawValue === 'string'
          ? rawValue
          : Array.isArray(rawValue)
            ? rawValue.map(String).join(', ')
            : rawValue === undefined || rawValue === null
              ? ''
              : // A rolling range round-trips as its canonical editor text.
                rolling !== null &&
                typeof rolling.relative === 'string' &&
                typeof rolling.n === 'number'
                ? `${rolling.relative}:${rolling.n}`
                : String(rawValue)
      return { field, op: item.op, value }
    })
    .filter((filter): filter is BuilderFilter => filter !== null)
  const sort: BuilderSort[] = recordsOf(raw.sort)
    .map((item): BuilderSort | null => {
      const field = item.field
      if (typeof field !== 'string' || field.trim() === '') return null
      return { field, dir: item.dir === 'desc' ? 'desc' : 'asc' }
    })
    .filter((sortItem): sortItem is BuilderSort => sortItem !== null)
  const rawLimit = raw.limit
  const limit =
    typeof rawLimit === 'number' && Number.isInteger(rawLimit) && rawLimit > 0 ? rawLimit : null
  return { model, measures: stringArray(raw.measures), dimensions, filters, sort, limit }
}

/** Array entries of an unknown value that are non-null objects. */
function recordsOf(value: unknown): Array<Record<string, unknown>> {
  if (!Array.isArray(value)) return []
  return value.filter(
    (item): item is Record<string, unknown> => typeof item === 'object' && item !== null,
  )
}

/** Viz settings stored in the chart's viz_config blob (defensive). */
export function parseVizConfig(raw: Record<string, unknown>): VizConfig {
  const config: VizConfig = {}
  if (raw.stacked === true) config.stacked = true
  if (raw.smooth === true) config.smooth = true
  if (raw.donut === true) config.donut = true
  if (typeof raw.topN === 'number' && Number.isInteger(raw.topN) && raw.topN >= 1 && raw.topN <= 50) {
    config.topN = raw.topN
  }
  return config
}

/**
 * UI viz type → API viz type + config extras. The API enum has no "donut";
 * it is persisted as pie with a donut flag in viz_config.
 */
export function vizToApi(viz: VizType): { vizType: ChartCreateVizType; config: VizConfig } {
  if (viz === 'donut') return { vizType: ChartCreateVizType.pie, config: { donut: true } }
  return {
    vizType: ChartCreateVizType[viz],
    config: {},
  }
}

/** Inverse of vizToApi, applied when loading a saved chart. */
export function vizFromApi(
  vizType: string,
  config: Record<string, unknown>,
): { viz: VizType; config: VizConfig } {
  const parsed = parseVizConfig(config)
  if (vizType === 'pie' && config.donut === true) return { viz: 'donut', config: parsed }
  if (vizType === 'pivot') return { viz: 'table', config: parsed }
  const known: string[] = ['bar', 'line', 'area', 'pie', 'scatter', 'kpi', 'table']
  if (known.includes(vizType)) return { viz: vizType as VizType, config: parsed }
  return { viz: 'bar', config: parsed }
}

export const VIZ_LABEL_KEYS: Record<VizType, string> = {
  bar: 'explore.vizBar',
  line: 'explore.vizLine',
  area: 'explore.vizArea',
  pie: 'explore.vizPie',
  donut: 'explore.vizDonut',
  scatter: 'explore.vizScatter',
  kpi: 'explore.vizKpi',
  table: 'explore.vizTable',
}

/**
 * Label key for any stored viz type, including "pivot" (rendered as a table
 * by the frontend) and unknown values from older clients.
 */
export function chartVizLabelKey(vizType: string): string {
  const known: string[] = ['bar', 'line', 'area', 'pie', 'donut', 'scatter', 'kpi', 'table']
  return known.includes(vizType) ? VIZ_LABEL_KEYS[vizType as VizType] : 'explore.vizTable'
}

/** Measure agg catalog for the "how this was calculated" sentence. */
const AGG_KEYS: Record<string, string> = {
  sum: 'explore.aggSum',
  avg: 'explore.aggAvg',
  min: 'explore.aggMin',
  max: 'explore.aggMax',
  count: 'explore.aggCount',
  count_distinct: 'explore.aggCountDistinct',
}

export function aggLabelKey(agg: string): string | null {
  return AGG_KEYS[agg] ?? null
}

export const VISIBILITIES = ['private', 'workspace'] as const satisfies readonly ChartCreateVisibility[]

export const VISIBILITY_LABEL_KEYS: Record<ChartCreateVisibility, string> = {
  private: 'explore.visibilityPrivate',
  workspace: 'explore.visibilityWorkspace',
}

export const DEFAULT_TOP_N_LIMIT = DEFAULT_TOP_N

/** Toast/inline text for a failed explore or chart action. */
export function describeExploreError(
  error: unknown,
  t: (key: string) => string,
  fallbackKey: string,
): string {
  if (error instanceof ApiError) {
    if (error.code === 'unauthorized' || error.status === 401) return t('explore.errorSessionExpired')
    // A restricted field is an authorization decision (403 RESTRICTED_FIELD):
    // say what to do about it, not only that the action was refused.
    if (error.code === 'RESTRICTED_FIELD') return t('explore.errorRestrictedField')
    if (error.code === 'forbidden' || error.status === 403) return t('explore.errorForbidden')
    if (error.code === 'validation_failed') return error.message
  }
  return t(fallbackKey)
}
