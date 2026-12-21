import { describe, expect, it } from 'vitest'
import { ApiError } from '@/api/client'
import { describeExploreError } from '@/features/explore/explore-shared'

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
