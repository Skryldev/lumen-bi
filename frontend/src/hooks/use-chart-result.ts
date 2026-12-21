import { useMemo } from 'react'
import type { QueryRunRequestSpec, QueryRunResponse } from '@/api/generated/model'
import type { EChartsOption } from 'echarts'
import {
  buildChartOption,
  buildTableViewModel,
  type TableViewModel,
  type VizConfig,
  type VizType,
} from '@/components/charts/chart-option'
import { useChartTheme } from '@/components/charts/echarts-wrapper'
import type { MeasureFormatOptions } from '@/lib/format/numbers'
import { useUiStore } from '@/stores/ui'

/**
 * Memoizes the ECharts option (and the table view model) for the current
 * result + spec + viz config + theme. Every consumer of a QueryRunResponse
 * visualization goes through this hook so the option object is stable across
 * renders and only rebuilds when one of its inputs changes.
 */
export interface UseChartResultInput {
  result: QueryRunResponse | null
  spec: QueryRunRequestSpec | null
  viz: VizType
  config: VizConfig
  /** Label for the top-N "Other" slice (i18n). */
  otherLabel: string
  /** Label for the KPI previous-period comparison (i18n). */
  vsPreviousLabel: string
  measureFormats?: Record<string, MeasureFormatOptions>
}

export interface ChartResultView {
  /** null for the table viz (see `table`) or when there is nothing to draw. */
  option: EChartsOption | null
  table: TableViewModel | null
}

export function useChartResult(input: UseChartResultInput): ChartResultView {
  const locale = useUiStore((s) => s.locale)
  const theme = useChartTheme()
  const { result, spec, viz, config, otherLabel, vsPreviousLabel, measureFormats } = input

  const option = useMemo(
    () =>
      result !== null && spec !== null
        ? buildChartOption({
            result,
            spec,
            viz,
            config,
            locale,
            theme,
            otherLabel,
            vsPreviousLabel,
            ...(measureFormats !== undefined ? { measureFormats } : {}),
          })
        : null,
    [result, spec, viz, config, locale, theme, otherLabel, vsPreviousLabel, measureFormats],
  )

  const table = useMemo(
    () =>
      viz === 'table' && result !== null && spec !== null
        ? buildTableViewModel({
            result,
            spec,
            config,
            locale,
            theme,
            otherLabel,
            vsPreviousLabel,
            ...(measureFormats !== undefined ? { measureFormats } : {}),
          })
        : null,
    [result, spec, viz, config, locale, theme, otherLabel, vsPreviousLabel, measureFormats],
  )

  return { option, table }
}
