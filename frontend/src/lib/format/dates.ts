import { isValid, format as formatEn } from 'date-fns'
import { format } from 'date-fns-jalali'
import type { AppLocale } from '@/i18n'

/**
 * Date handling contract:
 * - Storage and QuerySpec always carry ISO Gregorian (UTC where relevant).
 * - Jalali rendering is UI-only and happens here, at the edge.
 * - Digits stay Latin in both locales.
 */

/** Format an ISO instant for display in the active locale. */
export function formatDate(
  iso: string | Date,
  locale: AppLocale,
  pattern: 'short' | 'medium' | 'long' | 'dateTime' = 'medium',
): string {
  const d = typeof iso === 'string' ? new Date(iso) : iso
  if (!isValid(d)) return '—'
  if (locale === 'fa') {
    switch (pattern) {
      case 'short':
        return format(d, 'yy/MM/dd')
      case 'long':
        return format(d, 'EEEE DD MMMM yyyy')
      case 'dateTime':
        return `${format(d, 'yyyy/MM/dd HH:mm')}`
      default:
        return format(d, 'yyyy/MM/dd')
    }
  }
  switch (pattern) {
    case 'short':
      return formatEn(d, 'yy/MM/dd')
    case 'long':
      return formatEn(d, 'EEEE, d MMMM yyyy')
    case 'dateTime':
      return formatEn(d, 'yyyy-MM-dd HH:mm')
    default:
      return formatEn(d, 'yyyy-MM-dd')
  }
}

/** Format a time-grain bucket label for chart axes (Jalali for fa). */
export function formatGrainLabel(
  iso: string,
  locale: AppLocale,
  grain: 'hour' | 'day' | 'week' | 'month' | 'quarter' | 'year',
): string {
  const d = new Date(iso)
  if (!isValid(d)) return iso
  if (locale === 'fa') {
    switch (grain) {
      case 'hour':
        return format(d, 'yyyy/MM/dd HH:00')
      case 'month':
        return format(d, 'MMM yyyy')
      case 'quarter':
        return format(d, 'Q yyyy')
      case 'year':
        return format(d, 'yyyy')
      default:
        return format(d, 'yyyy/MM/dd')
    }
  }
  switch (grain) {
    case 'hour':
      return formatEn(d, 'yyyy-MM-dd HH:00')
    case 'month':
      return formatEn(d, 'MMM yyyy')
    case 'quarter':
      return `Q${formatEn(d, 'Q yyyy')}`
    case 'year':
      return formatEn(d, 'yyyy')
    default:
      return formatEn(d, 'yyyy-MM-dd')
  }
}

/** Truncate a Date to the start of a time grain (UTC, Gregorian). */
export function startOfGrain(
  d: Date,
  grain: 'hour' | 'day' | 'week' | 'month' | 'quarter' | 'year',
): Date {
  const out = new Date(d)
  out.setUTCHours(0, 0, 0, 0)
  if (grain === 'week') out.setUTCDate(out.getUTCDate() - out.getUTCDay())
  if (grain === 'month') out.setUTCDate(1)
  if (grain === 'quarter') out.setUTCMonth(Math.floor(out.getUTCMonth() / 3) * 3, 1)
  if (grain === 'year') out.setUTCMonth(0, 1)
  return out
}

/** Relative dates used by filters — always resolved to ISO Gregorian. */
export type RelativeRange =
  | 'today'
  | 'yesterday'
  | 'last_7_days'
  | 'last_30_days'
  | 'this_week'
  | 'this_month'
  | 'this_quarter'
  | 'last_quarter'
  | 'this_year'

export function resolveRelativeRange(range: RelativeRange, now = new Date()): { from: string; to: string } {
  const start = startOfGrain(now, 'day')
  const day = 86_400_000
  const iso = (d: Date) => d.toISOString().slice(0, 10)
  switch (range) {
    case 'today':
      return { from: iso(start), to: iso(start) }
    case 'yesterday':
      return { from: iso(new Date(start.getTime() - day)), to: iso(new Date(start.getTime() - day)) }
    case 'last_7_days':
      return { from: iso(new Date(start.getTime() - 6 * day)), to: iso(start) }
    case 'last_30_days':
      return { from: iso(new Date(start.getTime() - 29 * day)), to: iso(start) }
    case 'this_week':
      return { from: iso(startOfGrain(now, 'week')), to: iso(start) }
    case 'this_month':
      return { from: iso(startOfGrain(now, 'month')), to: iso(start) }
    case 'this_quarter':
      return { from: iso(startOfGrain(now, 'quarter')), to: iso(start) }
    case 'last_quarter': {
      const q = startOfGrain(now, 'quarter')
      return { from: iso(new Date(q.getTime() - 90 * day)), to: iso(new Date(q.getTime() - day)) }
    }
    case 'this_year':
      return { from: iso(startOfGrain(now, 'year')), to: iso(start) }
  }
}
