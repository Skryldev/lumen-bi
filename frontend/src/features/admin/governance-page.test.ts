import { describe, expect, it } from 'vitest'
import { buildRequest, hiddenKeys, parseScalar, rowValue, type PolicyFormValues } from '@/features/admin/governance-page'

const base = (over: Partial<PolicyFormValues>): PolicyFormValues => ({
  name: 'Paid only',
  kind: 'row',
  role: '',
  userId: '',
  field: 'orders.status',
  op: 'eq',
  valueFrom: 'paid',
  valueTo: '',
  hiddenText: '',
  enabled: true,
  ...over,
})

describe('the governance form builds exactly what the API accepts', () => {
  it('sends numbers as numbers, text as text', () => {
    expect(rowValue(base({ valueFrom: '300' }))).toBe(300)
    expect(rowValue(base({ valueFrom: '12.5' }))).toBe(12.5)
    expect(rowValue(base({ valueFrom: 'paid' }))).toBe('paid')
    expect(parseScalar('007')).toBe(7)
    // A zip code that looks numeric but is an identifier stays text is not
    // decided here: any pure number is a number, matching the planner.
  })

  it('builds an "in" list and a between pair', () => {
    const request = buildRequest(
      base({ op: 'in', valueFrom: 'paid, shipped, 300' }),
    )
    expect(request.value).toEqual(['paid', 'shipped', 300])
    const range = buildRequest(base({ op: 'between', valueFrom: '2026-01-01', valueTo: '2026-06-30' }))
    expect(range.value).toEqual(['2026-01-01', '2026-06-30'])
  })

  it('scopes to a user over a role, and passes the role only when no user is set', () => {
    const byUser = buildRequest(base({ userId: '8c9e4f2a-1b3d-4e5f-9a7b-0c1d2e3f4a5b', role: 'viewer' }))
    expect(byUser.user_id).toBe('8c9e4f2a-1b3d-4e5f-9a7b-0c1d2e3f4a5b')
    expect(byUser.role).toBeUndefined()
    const byRole = buildRequest(base({ role: 'viewer' }))
    expect(byRole.role).toBe('viewer')
    expect(byRole.user_id).toBeUndefined()
    const everyone = buildRequest(base({}))
    expect(everyone.role).toBeUndefined()
    expect(everyone.user_id).toBeUndefined()
  })

  it('parses the hidden-key list: trimmed, one per line, no empties', () => {
    expect(hiddenKeys(base({ kind: 'column', hiddenText: ' orders.total \n\ncustomers.country\n' }))).toEqual([
      'orders.total',
      'customers.country',
    ])
    expect(hiddenKeys(base({ kind: 'column', hiddenText: '' }))).toEqual([])
    const request = buildRequest(base({ kind: 'column', hiddenText: 'orders.total' }))
    expect(request.hidden).toEqual(['orders.total'])
    expect(request.field).toBeUndefined()
  })
})
