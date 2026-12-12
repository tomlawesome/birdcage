import { describe, expect, it } from 'vitest'
import { madeOn } from './dates'

describe('madeOn', () => {
  const now = Date.parse('2026-12-04T12:00:00Z')
  it('says just now under a minute', () => {
    expect(madeOn('2026-12-04T11:59:30Z', now)).toBe('just now')
    expect(madeOn('2026-12-04T12:00:05Z', now)).toBe('just now')
  })
  it('says the day from a minute on', () => {
    expect(madeOn('2026-12-04T11:59:00Z', now)).toMatch(/^\d{1,2} Dec$/)
    expect(madeOn('2026-09-09T12:00:00Z', now)).toMatch(/^\d{1,2} Sep$/)
  })
  it('says the day for a date more than five minutes ahead', () => {
    expect(madeOn('2027-12-04T12:00:00Z', now)).toMatch(/^\d{1,2} Dec$/)
  })
  it('says nothing for a bad date', () => {
    expect(madeOn('nope', now)).toBe('')
  })
})
