import { describe, expect, it } from 'vitest'
import { ApiError } from '@/api/client'
import {
  buildSpec,
  describeExploreError,
  filterSummary,
  isRollingValue,
  parseQuerySpec,
  type BuilderState,
} from '@/features/explore/explore-shared'
import type { ChartFull } from '@/api/generated/model'

const t = (key: string): string => key

describe('describeExploreError', () => {
  it('names a restricted field before the generic refusal (it is a 403 too)', () => {
    const error = new ApiError(403, {
      code: 'RESTRICTED_FIELD',
      message: 'this query uses fields you do not have access to: customers.country',
    })
    expect(describeExploreError(error, t, 'explore.errorRun')).toBe('explore.errorRestrictedField')
  })

  it('maps an expired session, a refusal and a validation failure', () => {
    expect(describeExploreError(new ApiError(401, { code: 'unauthorized' }), t, 'x')).toBe('explore.errorSessionExpired')
    expect(describeExploreError(new ApiError(403, { code: 'forbidden' }), t, 'x')).toBe('explore.errorForbidden')
    expect(describeExploreError(new ApiError(400, { code: 'validation_failed', message: 'bad' }), t, 'x')).toBe('bad')
  })

  it('falls back for anything else, including other planning codes', () => {
    expect(describeExploreError(new ApiError(400, { code: 'FAN_OUT_AGGREGATE' }), t, 'explore.errorRun')).toBe(
      'explore.errorRun',
    )
    expect(describeExploreError(new Error('network'), t, 'explore.errorRun')).toBe('explore.errorRun')
  })
})

describe('relative time ranges', () => {
  const t = (key: string): string => key

  it('sends a rolling range authored as kind:n in the object form', () => {
    const state: BuilderState = {
      model: 'orders',
      measures: ['row_count'],
      dimensions: [],
      filters: [
        { field: 'placed_at', op: 'relative', value: 'last_n_days:30' },
        { field: 'placed_at', op: 'relative', value: 'this_month' },
      ],
      sort: [],
      limit: null,
    }
    const spec = buildSpec(state)
    expect(spec.filters?.[0]?.value).toEqual({ relative: 'last_n_days', n: 30 })
    expect(spec.filters?.[1]?.value).toBe('this_month')
  })

  it('round-trips a saved rolling range object back to the editor text', () => {
    const state = parseQuerySpec({
      model: 'orders',
      filters: [
        { field: 'placed_at', op: 'relative', value: { relative: 'last_n_months', n: 6 } },
        { field: 'status', op: 'eq', value: 'paid' },
      ],
    } as ChartFull['query_spec'])
    expect(state.filters[0]?.value).toBe('last_n_months:6')
    expect(state.filters[1]?.value).toBe('paid')
  })

  it('describes a range in plain language, rolling ranges with their length', () => {
    expect(filterSummary({ field: 'placed_at', op: 'relative', value: 'this_month' }, t)).toBe(
      'placed_at explore.opRelative explore.rel.thisMonth',
    )
    expect(filterSummary({ field: 'placed_at', op: 'relative', value: 'last_n_days:30' }, t)).toBe(
      'placed_at explore.opRelative explore.rel.lastNDays 30',
    )
  })

  it('rejects a rolling length out of range', () => {
    expect(isRollingValue('last_n_days:3651')).toBe(false)
    expect(isRollingValue('last_n_months:121')).toBe(false)
    expect(isRollingValue('last_n_days:0')).toBe(false)
    expect(isRollingValue('last_n_days:3650')).toBe(true)
    expect(isRollingValue('last_n_days:abc')).toBe(false)
  })
})
