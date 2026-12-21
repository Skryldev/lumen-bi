import type {
  QueryRunRequestSpec,
  QueryRunRequestSpecDimensionsItem,
  QueryRunRequestSpecDimensionsItemGrain,
  QueryRunResponse,
} from '@/api/generated/model'
import type { AppLocale } from '@/i18n'
import { formatGrainLabel } from '@/lib/format/dates'
import { formatCompact, formatMeasure, type MeasureFormatOptions } from '@/lib/format/numbers'
import type {
  BarSeriesOption,
  CustomSeriesOption,
  CustomSeriesRenderItem,
  CustomSeriesRenderItemReturn,
  EChartsOption,
  LineSeriesOption,
  PieSeriesOption,
  ScatterSeriesOption,
} from 'echarts'
import type { ChartTheme } from './echarts-wrapper'

/**
 * Pure ECharts option builders for the Explore page and (later) dashboards.
 * No React, no fetch, no console — everything is a function from a
 * QueryRunResponse + QuerySpec + viz config to a typed EChartsOption or a
 * table view model. Formatting goes through the shared formatters so digits
 * stay Latin and time buckets render Jalali in fa.
 */

export const VIZ_TYPES = ['bar', 'line', 'area', 'pie', 'donut', 'scatter', 'kpi', 'table'] as const

export type VizType = (typeof VIZ_TYPES)[number]

/** UI-only extra settings persisted in the chart's viz_config blob. */
export interface VizConfig {
  /** Bar: stack series instead of grouping. */
  stacked?: boolean
  /** Line/area: smooth the segments. */
  smooth?: boolean
  /** Pie/donut: show the top-N slices and aggregate the rest into "Other". */
  topN?: number
  /** Stored charts: a pie saved with this flag renders as a donut. */
  donut?: boolean
}

export const DEFAULT_TOP_N = 12

export interface ChartBuildInput {
  result: QueryRunResponse
  spec: QueryRunRequestSpec
  viz: VizType
  config: VizConfig
  locale: AppLocale
  theme: ChartTheme
  /** Label for the aggregated remainder in top-N pies (i18n). */
  otherLabel: string
  /** Label for the KPI previous-period comparison (i18n). */
  vsPreviousLabel: string
  /** Per-measure formatting from the semantic layer (admin builds). */
  measureFormats?: Record<string, MeasureFormatOptions>
}

export interface TableViewModel {
  columns: string[]
  rows: string[][]
}

const NULL_CELL = '—'
/** Above this many rows, cartesian charts get a data zoom. */
const DATA_ZOOM_THRESHOLD = 30

interface Prepared {
  measureNames: string[]
  categories: string[]
  /** measureValues[m][rowIndex] — null when the cell is not a number. */
  measureValues: Array<Array<number | null>>
  measureFormats: Array<MeasureFormatOptions | undefined>
}

function toNumber(value: unknown): number | null {
  if (typeof value === 'number') return Number.isFinite(value) ? value : null
  if (typeof value === 'boolean') return value ? 1 : 0
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    return Number.isFinite(parsed) ? parsed : null
  }
  return null
}

function dimensionCellLabel(
  value: unknown,
  grain: QueryRunRequestSpecDimensionsItemGrain | undefined,
  locale: AppLocale,
): string {
  if (value === null || value === undefined) return NULL_CELL
  if (grain !== undefined && typeof value === 'string') {
    return formatGrainLabel(value, locale, grain)
  }
  return String(value)
}

function categoryLabel(
  row: unknown[],
  dims: QueryRunRequestSpecDimensionsItem[],
  locale: AppLocale,
): string {
  if (dims.length === 0) return ''
  return dims.map((dim, i) => dimensionCellLabel(row[i], dim.grain, locale)).join(' · ')
}

/** Column names arrive as "model.field" (or "model.field@grain"). */
function columnDisplayName(name: string): string {
  const at = name.indexOf('@')
  return at === -1 ? name : name.slice(0, at)
}

function prepare(input: ChartBuildInput): Prepared {
  const dims = input.spec.dimensions ?? []
  const measures = input.spec.measures ?? []
  const rows = input.result.rows
  return {
    measureNames: measures.map((name) => name),
    categories: rows.map((row) => categoryLabel(row, dims, input.locale)),
    measureValues: measures.map((_, m) => rows.map((row) => toNumber(row[dims.length + m]))),
    measureFormats: measures.map((name) => input.measureFormats?.[name]),
  }
}

/**
 * Auto-recommendation used until the user picks a type manually:
 * 2+ measures → scatter; 1 measure + no dims → kpi; 1 measure + time dim →
 * line; 1 measure + 1 dim → bar; no measures → table.
 */
export function recommendViz(spec: QueryRunRequestSpec): VizType {
  const measures = spec.measures ?? []
  const dims = spec.dimensions ?? []
  if (measures.length === 0) return 'table'
  if (measures.length >= 2) return 'scatter'
  if (dims.length === 0) return 'kpi'
  const firstDim = dims[0]
  if (dims.length === 1 && firstDim !== undefined && firstDim.grain !== undefined) return 'line'
  return 'bar'
}

function formatMeasureValue(value: unknown, format: MeasureFormatOptions | undefined): string {
  const numeric = toNumber(value)
  return numeric === null ? NULL_CELL : formatMeasure(numeric, format)
}

function tooltipValueFormatter(format: MeasureFormatOptions | undefined) {
  return (value: unknown): string => formatMeasureValue(value, format)
}

function cartesianAxes(prepared: Prepared): EChartsOption {
  const withZoom = prepared.categories.length > DATA_ZOOM_THRESHOLD
  const option: EChartsOption = {
    grid: { left: 12, right: 16, top: 24, bottom: withZoom ? 44 : 12, containLabel: true },
    xAxis: {
      type: 'category',
      data: prepared.categories,
      axisLabel: { hideOverlap: true },
    },
    yAxis: {
      type: 'value',
      axisLabel: { formatter: (value: number) => formatCompact(value) },
    },
    tooltip: { trigger: 'axis', valueFormatter: (value) => formatMeasureValue(value, undefined) },
  }
  if (withZoom) {
    option.dataZoom = [{ type: 'inside' }, { type: 'slider', height: 16, bottom: 6 }]
  }
  return option
}

function buildBarOption(input: ChartBuildInput, prepared: Prepared): EChartsOption {
  const option = cartesianAxes(prepared)
  const stacked = input.config.stacked === true
  const series: BarSeriesOption[] = prepared.measureNames.map((name, m) => {
    const seriesOption: BarSeriesOption = {
      name,
      type: 'bar',
      data: prepared.measureValues[m] ?? [],
      ...(prepared.measureFormats[m] !== undefined
        ? { tooltip: { valueFormatter: tooltipValueFormatter(prepared.measureFormats[m]) } }
        : {}),
    }
    if (stacked) seriesOption.stack = 'total'
    return seriesOption
  })
  option.series = series
  if (prepared.measureNames.length > 1) option.legend = { show: true }
  return option
}

function buildLineOption(input: ChartBuildInput, prepared: Prepared, area: boolean): EChartsOption {
  const option = cartesianAxes(prepared)
  const smooth = input.config.smooth === true
  const series: LineSeriesOption[] = prepared.measureNames.map((name, m) => {
    const seriesOption: LineSeriesOption = {
      name,
      type: 'line',
      data: prepared.measureValues[m] ?? [],
      ...(prepared.measureFormats[m] !== undefined
        ? { tooltip: { valueFormatter: tooltipValueFormatter(prepared.measureFormats[m]) } }
        : {}),
    }
    if (smooth) seriesOption.smooth = true
    if (area) {
      seriesOption.areaStyle = {}
      seriesOption.stack = 'total'
    }
    return seriesOption
  })
  option.series = series
  if (prepared.measureNames.length > 1) option.legend = { show: true }
  return option
}

function buildPieOption(input: ChartBuildInput, prepared: Prepared, donut: boolean): EChartsOption {
  const topN = input.config.topN ?? DEFAULT_TOP_N
  const values = prepared.measureValues[0] ?? []
  const slices = prepared.categories
    .map((name, i) => ({ name, value: values[i] ?? null }))
    .filter((slice): slice is { name: string; value: number } => slice.value !== null)
    .sort((a, b) => b.value - a.value)
  let data = slices
  if (slices.length > topN) {
    const rest = slices.slice(topN)
    const otherSum = rest.reduce((sum, slice) => sum + slice.value, 0)
    data = [...slices.slice(0, topN), { name: input.otherLabel, value: otherSum }]
  }
  const series: PieSeriesOption = {
    name: prepared.measureNames[0] ?? '',
    type: 'pie',
    radius: donut ? ['42%', '68%'] : '68%',
    center: ['50%', '52%'],
    data,
    label: { show: true, formatter: '{b}' },
    tooltip: { valueFormatter: tooltipValueFormatter(prepared.measureFormats[0]) },
  }
  const option: EChartsOption = {
    series: [series],
    tooltip: { trigger: 'item' },
    ...(data.length <= 8 ? { legend: { show: true, bottom: 0 } } : {}),
  }
  return option
}

function buildScatterOption(_input: ChartBuildInput, prepared: Prepared): EChartsOption {
  const first = prepared.measureValues[0] ?? []
  const second = prepared.measureValues[1]
  const option: EChartsOption = {
    grid: { left: 12, right: 16, top: 24, bottom: 12, containLabel: true },
    tooltip: { trigger: 'item' },
  }
  if (second !== undefined) {
    // Two+ measures: x/y are the first two measures, points labeled by the
    // dimension combination when one exists.
    const series: ScatterSeriesOption = {
      name: prepared.measureNames.join(' · '),
      type: 'scatter',
      data: first.map((x, i) => [x, second[i] ?? null]),
      tooltip: {
        formatter: (params) => {
          const row = Array.isArray(params.value) ? params.value : []
          const x = formatMeasureValue(row[0], prepared.measureFormats[0])
          const y = formatMeasureValue(row[1], prepared.measureFormats[1])
          return `${prepared.measureNames[0] ?? 'x'}: ${x}<br/>${prepared.measureNames[1] ?? 'y'}: ${y}`
        },
      },
    }
    option.series = [series]
    option.xAxis = {
      type: 'value',
      name: prepared.measureNames[0] ?? '',
      axisLabel: { formatter: (value: number) => formatCompact(value) },
    }
    option.yAxis = {
      type: 'value',
      name: prepared.measureNames[1] ?? '',
      axisLabel: { formatter: (value: number) => formatCompact(value) },
    }
    return option
  }
  // One measure: x is the dimension (category), y the measure.
  const series: ScatterSeriesOption = {
    name: prepared.measureNames[0] ?? '',
    type: 'scatter',
    data: first,
    tooltip: { valueFormatter: tooltipValueFormatter(prepared.measureFormats[0]) },
  }
  option.series = [series]
  option.xAxis = { type: 'category', data: prepared.categories, axisLabel: { hideOverlap: true } }
  option.yAxis = {
    type: 'value',
    axisLabel: { formatter: (value: number) => formatCompact(value) },
  }
  return option
}

/**
 * KPI as a custom series: one datum, rendered as a big number plus an
 * optional previous-period delta (second row of the result).
 */
function buildKpiOption(input: ChartBuildInput, prepared: Prepared): EChartsOption {
  const current = prepared.measureValues[0]?.[0] ?? null
  const previous = prepared.measureValues[0]?.[1] ?? null
  const format = prepared.measureFormats[0]
  const currentText = current === null ? NULL_CELL : formatMeasure(current, format)
  const measureLabel = prepared.measureNames[0] ?? ''
  let delta: number | null = null
  if (current !== null && previous !== null && previous !== 0) {
    delta = (current - previous) / Math.abs(previous)
  }
  const theme = input.theme
  const renderItem: CustomSeriesRenderItem = (_params, api) => {
    const width = api.getWidth()
    const height = api.getHeight()
    const valueFontSize = Math.round(Math.min(64, Math.max(32, height / 3)))
    const children: CustomSeriesElement[] = [
      {
        type: 'text',
        style: {
          text: measureLabel,
          x: width / 2,
          y: height / 2 - valueFontSize / 2 - 18,
          align: 'center',
          font: `500 13px ${theme.fontFamily}`,
          fill: theme.textMuted,
        },
      },
      {
        type: 'text',
        style: {
          text: currentText,
          x: width / 2,
          y: height / 2,
          align: 'center',
          verticalAlign: 'middle',
          font: `600 ${valueFontSize}px ${theme.fontFamily}`,
          fill: theme.textColor,
        },
      },
    ]
    if (delta !== null) {
      children.push({
        type: 'text',
        style: {
          text: `${input.vsPreviousLabel}: ${delta >= 0 ? '+' : ''}${formatMeasure(delta * 100, {
            format: 'number',
            decimals: 1,
          })}%`,
          x: width / 2,
          y: height / 2 + valueFontSize / 2 + 14,
          align: 'center',
          font: `500 13px ${theme.fontFamily}`,
          fill: delta >= 0 ? theme.successColor : theme.dangerColor,
        },
      })
    }
    const group: CustomSeriesRenderItemReturn = { type: 'group', children }
    return group
  }
  const series: CustomSeriesOption = {
    type: 'custom',
    coordinateSystem: 'none',
    renderItem,
    data: [[0]],
    clip: false,
  }
  const option: EChartsOption = { series: [series] }
  return option
}

type CustomSeriesElement = NonNullable<
  Extract<CustomSeriesRenderItemReturn, { type: 'group' }>['children']
>[number]

/**
 * Build the ECharts option for the requested viz type. Returns null for
 * `table` — that viz renders as an HTML table via buildTableViewModel.
 */
export function buildChartOption(input: ChartBuildInput): EChartsOption | null {
  const prepared = prepare(input)
  switch (input.viz) {
    case 'bar':
      return buildBarOption(input, prepared)
    case 'line':
      return buildLineOption(input, prepared, false)
    case 'area':
      return buildLineOption(input, prepared, true)
    case 'pie':
      return buildPieOption(input, prepared, false)
    case 'donut':
      return buildPieOption(input, prepared, true)
    case 'scatter':
      return buildScatterOption(input, prepared)
    case 'kpi':
      return buildKpiOption(input, prepared)
    case 'table':
      return null
  }
}

/** Cell texts for the table viz / preview: dims keep their grain formatting. */
export function buildTableViewModel(input: Omit<ChartBuildInput, 'viz'>): TableViewModel {
  const dims = input.spec.dimensions ?? []
  const measures = input.spec.measures ?? []
  const formatOf = new Map<string, MeasureFormatOptions | undefined>(
    measures.map((name) => [name, input.measureFormats?.[name]]),
  )
  const columns = (input.result.columns ?? []).map((column) => columnDisplayName(column.name))
  const rows = input.result.rows.map((row) =>
    row.map((cell, i) => {
      if (i < dims.length) {
        return dimensionCellLabel(cell, dims[i]?.grain, input.locale)
      }
      // Result columns beyond the dimensions are the measures, in spec order.
      const specName = measures[i - dims.length]
      return formatMeasureValue(cell, specName !== undefined ? formatOf.get(specName) : undefined)
    }),
  )
  return { columns, rows }
}
