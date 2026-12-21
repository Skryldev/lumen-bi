import { BarChart, CustomChart, LineChart, PieChart, ScatterChart } from 'echarts/charts'
import {
  DataZoomComponent,
  DatasetComponent,
  GridComponent,
  LegendComponent,
  TitleComponent,
  TooltipComponent,
} from 'echarts/components'
import { init, registerTheme, use as registerEChartsParts, type EChartsType } from 'echarts/core'
import { UniversalTransition } from 'echarts/features'
import { CanvasRenderer } from 'echarts/renderers'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { EChartsOption, ECElementEvent } from 'echarts'
import { resolveTheme, useUiStore } from '@/stores/ui'

/**
 * Thin typed React wrapper around a tree-shaken ECharts build. The wrapper
 * owns the full instance lifecycle (init → resize → dispose), re-inits on
 * theme flips (ECharts reads themes only at init time) and derives every
 * color from the design tokens in tokens.css, so the charts follow the same
 * light/dark palette as the rest of the app.
 */
registerEChartsParts([
  BarChart,
  LineChart,
  PieChart,
  ScatterChart,
  CustomChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  DataZoomComponent,
  TitleComponent,
  DatasetComponent,
  CanvasRenderer,
  UniversalTransition,
])

/** Read one CSS custom property from :root, falling back when absent. */
function cssVar(name: string, fallback: string): string {
  if (typeof window === 'undefined') return fallback
  const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim()
  return value !== '' ? value : fallback
}

/**
 * ECharts theme object built from the design tokens: the categorical palette
 * (--cat-1..10), text colors (--lumen-fg / --lumen-fg-muted), grid lines
 * (--lumen-border) and the token family (Inter / Vazirmatn via CSS font
 * stack). Also carries the raw token values chart-option builders need
 * (series colors, success/danger for KPI deltas).
 */
export interface ChartTheme {
  dark: boolean
  /** Categorical series palette, --cat-1..10 in order. */
  color: string[]
  backgroundColor: string
  textStyle: { color: string; fontFamily: string }
  legend: { textStyle: { color: string } }
  categoryAxis: {
    axisLine: { lineStyle: { color: string } }
    axisTick: { lineStyle: { color: string } }
    axisLabel: { color: string }
    splitLine: { lineStyle: { color: string } }
  }
  valueAxis: {
    axisLine: { lineStyle: { color: string } }
    axisTick: { lineStyle: { color: string } }
    axisLabel: { color: string }
    splitLine: { lineStyle: { color: string } }
  }
  tooltip: {
    backgroundColor: string
    borderColor: string
    textStyle: { color: string }
  }
  /** Token conveniences for option builders. */
  textColor: string
  textMuted: string
  borderColor: string
  successColor: string
  dangerColor: string
  primaryColor: string
  fontFamily: string
}

const FALLBACK_PALETTE = [
  '#4f46e5',
  '#d97706',
  '#0d9488',
  '#dc2626',
  '#0284c7',
  '#7c3aed',
  '#65a30d',
  '#db2777',
  '#64748b',
  '#b45309',
]

/** Categorical palette from --cat-1..10 (falls back to the light theme set). */
function readPalette(): string[] {
  const colors = Array.from({ length: 10 }, (_, i) => cssVar(`--cat-${i + 1}`, FALLBACK_PALETTE[i] ?? '#4f46e5'))
  return colors.every((c) => c !== '') ? colors : FALLBACK_PALETTE
}

/**
 * Build the ECharts theme for the current darkness. Reads live CSS custom
 * properties so the result always matches tokens.css (including a future
 * palette change) without duplicating values here.
 */
export function buildChartTheme(dark: boolean): ChartTheme {
  const palette = readPalette()
  const fg = cssVar('--lumen-fg', dark ? '#e2e8f0' : '#0f172a')
  const fgMuted = cssVar('--lumen-fg-muted', dark ? '#94a3b8' : '#475569')
  const border = cssVar('--lumen-border', dark ? '#1e293b' : '#e2e8f0')
  const surface = cssVar('--lumen-surface', dark ? '#111827' : '#ffffff')
  const success = cssVar('--lumen-success', dark ? '#34d399' : '#059669')
  const danger = cssVar('--lumen-danger', dark ? '#f87171' : '#dc2626')
  const primary = cssVar('--lumen-primary', dark ? '#818cf8' : '#4f46e5')
  const fontFamily = 'InterVariable, Vazirmatn, system-ui, sans-serif'
  return {
    dark,
    color: palette,
    backgroundColor: 'transparent',
    textStyle: { color: fg, fontFamily },
    legend: { textStyle: { color: fgMuted } },
    categoryAxis: {
      axisLine: { lineStyle: { color: border } },
      axisTick: { lineStyle: { color: border } },
      axisLabel: { color: fgMuted },
      splitLine: { lineStyle: { color: border } },
    },
    valueAxis: {
      axisLine: { lineStyle: { color: border } },
      axisTick: { lineStyle: { color: border } },
      axisLabel: { color: fgMuted },
      splitLine: { lineStyle: { color: border } },
    },
    tooltip: {
      backgroundColor: surface,
      borderColor: border,
      textStyle: { color: fg },
    },
    textColor: fg,
    textMuted: fgMuted,
    borderColor: border,
    successColor: success,
    dangerColor: danger,
    primaryColor: primary,
    fontFamily,
  }
}

const THEME_NAME = 'lumen-tokens'

function usePrefersDark(): boolean {
  const [prefersDark, setPrefersDark] = useState(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
    return window.matchMedia('(prefers-color-scheme: dark)').matches
  })
  useEffect(() => {
    if (typeof window.matchMedia !== 'function') return
    const query = window.matchMedia('(prefers-color-scheme: dark)')
    const onChange = (event: MediaQueryListEvent) => setPrefersDark(event.matches)
    query.addEventListener('change', onChange)
    return () => query.removeEventListener('change', onChange)
  }, [])
  return prefersDark
}

/** Resolved darkness (store intent + OS preference) for chart consumers. */
export function useResolvedDark(): boolean {
  const theme = useUiStore((s) => s.theme)
  const prefersDark = usePrefersDark()
  return resolveTheme(theme, prefersDark) === 'dark'
}

/** Minimal payload of a clicked chart element (bar / pie slice / point). */
export interface ChartItemClickInfo {
  /** Category label of the clicked element. */
  name: string
  /** ECharts series type, e.g. "bar", "pie", "line", "scatter". */
  seriesType: string
}

interface EChartsViewProps {
  option: EChartsOption
  height: number | string
  loading?: boolean
  /** Accessible name for the canvas (it renders pixels, not DOM text). */
  ariaLabel?: string
  className?: string
  /** Optional click-through for dashboard cross-filtering (view mode only). */
  onItemClick?: (info: ChartItemClickInfo) => void
}

/**
 * Renders one ECharts canvas. Re-inits when the resolved theme flips because
 * registered themes only apply at init; every other change flows through
 * `setOption` with notMerge so switching viz types never leaks series state.
 */
export function EChartsView({ option, height, loading, ariaLabel, className, onItemClick }: EChartsViewProps) {
  const containerRef = useRef<HTMLDivElement | null>(null)
  const chartRef = useRef<EChartsType | null>(null)
  const dark = useResolvedDark()

  // Effects run in declaration order, so the theme is always registered
  // before the (re-)init below.
  useEffect(() => {
    registerTheme(THEME_NAME, buildChartTheme(dark))
  }, [dark])

  useEffect(() => {
    const container = containerRef.current
    if (container === null) return
    const chart = init(container, THEME_NAME)
    chartRef.current = chart
    if (typeof ResizeObserver === 'function') {
      const observer = new ResizeObserver(() => chart.resize())
      observer.observe(container)
      return () => {
        observer.disconnect()
        chart.dispose()
        chartRef.current = null
      }
    }
    return () => {
      chart.dispose()
      chartRef.current = null
    }
  }, [dark])

  useEffect(() => {
    const chart = chartRef.current
    if (chart === null) return
    chart.setOption(option, { notMerge: true })
  }, [option, dark])

  useEffect(() => {
    const chart = chartRef.current
    if (chart === null) return
    if (loading === true) {
      chart.showLoading({ text: '' })
    } else {
      chart.hideLoading()
    }
  }, [loading, dark])

  // Element click-through (dashboards cross-filtering). Re-bound whenever the
  // callback identity changes; never fires without a subscriber.
  useEffect(() => {
    const chart = chartRef.current
    if (chart === null || onItemClick === undefined) return
    const handler = (params: ECElementEvent): void => {
      if (params.targetType !== undefined && params.targetType !== 'series') return
      onItemClick({ name: params.name, seriesType: params.seriesType ?? '' })
    }
    chart.on('click', handler)
    return () => {
      chart.off('click', handler)
    }
  }, [onItemClick, dark])

  return (
    <div
      ref={containerRef}
      role="img"
      aria-label={ariaLabel}
      className={className}
      style={{ height, width: '100%' }}
    />
  )
}

/** Memoized theme for a resolved darkness (helper for option builders). */
export function useChartTheme(): ChartTheme {
  const dark = useResolvedDark()
  return useMemo(() => buildChartTheme(dark), [dark])
}
