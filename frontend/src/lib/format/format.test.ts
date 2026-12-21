import { describe, expect, it } from 'vitest'
import { formatCompact, formatMeasure, formatNumber } from '@/lib/format/numbers'
import { formatDate, formatGrainLabel, resolveRelativeRange } from '@/lib/format/dates'

describe('number formatters (Latin digits rule)', () => {
  it('formats with Latin digits even for large numbers', () => {
    expect(formatNumber(1234567)).toBe('1,234,567')
    // 1 (fa) must NOT produce Persian digits — the rule is always Latin.
    expect(formatCompact(1_500_000)).toMatch(/^[0-9.,]+M$/)
  })

  it('formats measures', () => {
    expect(formatMeasure(1234.5, { format: 'currency' })).toBe('$1,234.50')
    expect(formatMeasure(0.987, { format: 'percent', decimals: 1 })).toBe('98.7%')
    expect(formatMeasure(42, { format: 'number', decimals: 0 })).toBe('42')
  })
})

describe('date formatters (Jalali for fa, Gregorian for en)', () => {
  const iso = '2025-03-21T00:00:00Z' // 1 Farvardin 1404

  it('renders Jalali for fa with Latin digits', () => {
    const out = formatDate(iso, 'fa', 'medium')
    expect(out).toBe('1404/01/01')
    expect(out).toMatch(/^[0-9/]+$/)
  })

  it('renders Gregorian for en', () => {
    expect(formatDate(iso, 'en', 'medium')).toBe('2025-03-21')
  })

  it('returns an em dash for invalid dates', () => {
    expect(formatDate('not-a-date', 'en')).toBe('—')
  })

  it('formats grain labels', () => {
    expect(formatGrainLabel('2025-03-21T00:00:00Z', 'en', 'year')).toBe('2025')
    expect(formatGrainLabel('2025-03-21T00:00:00Z', 'fa', 'year')).toMatch(/^\d{4}$/)
  })

  it('resolves relative ranges to ISO dates', () => {
    const now = new Date('2025-06-15T12:00:00Z')
    const week = resolveRelativeRange('last_7_days', now)
    expect(week.from).toBe('2025-06-09')
    expect(week.to).toBe('2025-06-15')
    const month = resolveRelativeRange('this_month', now)
    expect(month.from).toBe('2025-06-01')
    const quarter = resolveRelativeRange('this_quarter', now)
    expect(quarter.from).toBe('2025-04-01')
  })
})
