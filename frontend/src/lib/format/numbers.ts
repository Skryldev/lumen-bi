const numberFormat = new Intl.NumberFormat('en-US', { numberingSystem: 'latn' })

/**
 * Latin digits are a hard product rule in BOTH locales (fa UI included).
 * Everything user-facing goes through these formatters — components never
 * call Intl directly.
 */
export function formatNumber(value: number, options?: Intl.NumberFormatOptions): string {
  const fmt = options
    ? new Intl.NumberFormat('en-US', { ...options, numberingSystem: 'latn' })
    : numberFormat
  return fmt.format(value)
}

export function formatCompact(value: number): string {
  return formatNumber(value, { notation: 'compact', maximumFractionDigits: 1 })
}

export function formatPercent(value: number, fractionDigits = 1): string {
  return formatNumber(value, {
    style: 'percent',
    minimumFractionDigits: fractionDigits,
    maximumFractionDigits: fractionDigits,
  })
}

export type MeasureFormat = 'number' | 'currency' | 'percent'

export interface MeasureFormatOptions {
  format?: MeasureFormat
  currency?: string
  decimals?: number
}

/** Format a measure value according to its semantic-layer format config. */
export function formatMeasure(value: number, opts: MeasureFormatOptions = {}): string {
  const { format = 'number', currency = 'USD', decimals = 2 } = opts
  switch (format) {
    case 'currency':
      return formatNumber(value, { style: 'currency', currency, numberingSystem: 'latn' })
    case 'percent':
      return formatPercent(value, decimals)
    default:
      return formatNumber(value, {
        minimumFractionDigits: decimals,
        maximumFractionDigits: decimals,
      })
  }
}
