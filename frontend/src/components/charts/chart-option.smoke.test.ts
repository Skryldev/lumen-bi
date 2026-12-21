import { describe, expect, it } from 'vitest'
import {
  buildChartOption,
  buildTableViewModel,
  recommendViz,
  type ChartBuildInput,
} from './chart-option'
import { buildChartTheme } from './echarts-wrapper'

const theme = buildChartTheme(false)

const result = {
  ok: true,
  columns: [
    { name: 'orders.status', type: 'string' },
    { name: 'orders.row_count', type: 'number' },
    { name: 'orders.total_cents_sum', type: 'number' },
  ],
  rows: [
    ['paid', 10, 1000],
    ['pending', 4, 200],
    [null, 1, null],
  ],
  row_count: 3,
  truncated: false,
  duration_ms: 12,
  cached: false,
}

const spec = {
  model: 'orders',
  measures: ['row_count', 'total_cents_sum'],
  dimensions: [{ name: 'status' }],
}

const base: ChartBuildInput = {
  result,
  spec,
  viz: 'bar',
  config: {},
  locale: 'en',
  theme,
  otherLabel: 'Other',
  vsPreviousLabel: 'vs previous',
}

describe('chart-option smoke', () => {
  it('builds a bar option with dims + measures', () => {
    const option = buildChartOption(base)
    expect(option).not.toBeNull()
    const series = option?.series as Array<{ type: string; data: unknown[] }>
    expect(series).toHaveLength(2)
    expect(series[0]?.type).toBe('bar')
    expect(series[0]?.data).toEqual([10, 4, 1])
  })

  it('stacks bars when configured', () => {
    const option = buildChartOption({ ...base, config: { stacked: true } })
    const series = option?.series as Array<{ stack?: string }>
    expect(series[0]?.stack).toBe('total')
  })

  it('builds area with stack + areaStyle', () => {
    const option = buildChartOption({ ...base, viz: 'area' })
    const series = option?.series as Array<{ areaStyle?: object }>
    expect(series[0]?.areaStyle).toBeDefined()
  })

  it('aggregates pie into Other beyond topN', () => {
    const rows = Array.from({ length: 15 }, (_, i) => [`c${i}`, i + 1, 0])
    const option = buildChartOption({
      ...base,
      viz: 'pie',
      result: { ...result, rows },
      config: { topN: 12 },
    })
    const series = option?.series as Array<{ type: string; data: Array<{ name: string }> }>
    expect(series[0]?.data).toHaveLength(13) // 12 + Other
    expect(series[0]?.data[12]?.name).toBe('Other')
  })

  it('renders kpi with previous-period delta as custom series', () => {
    const option = buildChartOption({
      ...base,
      viz: 'kpi',
      spec: { model: 'orders', measures: ['row_count'] },
      result: { ...result, columns: [{ name: 'orders.row_count', type: 'number' }], rows: [[10], [4]] },
    })
    const series = option?.series as Array<{ type: string; renderItem: (params: object, api: { getWidth: () => number; getHeight: () => number }) => { type: string; children: unknown[] } | null }>
    expect(series[0]?.type).toBe('custom')
    expect(typeof series[0]?.renderItem).toBe('function')
    // fake api for renderItem
    const el = series[0]?.renderItem(
      {},
      { getWidth: () => 400, getHeight: () => 200 },
    )
    expect(el?.type).toBe('group')
    expect(el?.children.length).toBe(3) // label + value + delta
  })

  it('scatter uses two measures as x/y', () => {
    const option = buildChartOption({ ...base, viz: 'scatter' })
    const xAxis = option?.xAxis as { type: string }
    expect(xAxis.type).toBe('value')
  })

  it('returns null option + table view model for table viz', () => {
    expect(buildChartOption({ ...base, viz: 'table' })).toBeNull()
    const table = buildTableViewModel(base)
    expect(table.columns).toEqual(['orders.status', 'orders.row_count', 'orders.total_cents_sum'])
    expect(table.rows[0]).toEqual(['paid', '10.00', '1,000.00'])
    expect(table.rows[2]).toContain('—')
  })

  it('handles an empty result without throwing', () => {
    const option = buildChartOption({
      ...base,
      result: { ...result, rows: [], row_count: 0 },
    })
    expect(option).not.toBeNull()
  })

  it('recommends line for a time grain, kpi for single value', () => {
    expect(recommendViz({ model: 'orders', measures: ['x'], dimensions: [{ name: 'placed_at', grain: 'month' }] })).toBe('line')
    expect(recommendViz({ model: 'orders', measures: ['x'] })).toBe('kpi')
    expect(recommendViz({ model: 'orders', measures: ['x', 'y'] })).toBe('scatter')
    expect(recommendViz({ model: 'orders', measures: ['x'], dimensions: [{ name: 'status' }] })).toBe('bar')
    expect(recommendViz({ model: 'orders' })).toBe('table')
  })
})
