// #49 slice 3c-1, TF3 (C18): the formats of the alert storage item and band, as pure functions.
// Module: ./storage. Exports: formatUsed, formatLimit, formatCount, formatSince, fillPercent, limitMark.
import { afterEach, describe, expect, it } from 'vitest'
import { fillPercent, formatCount, formatLimit, formatSince, formatUsed, limitMark, storageView } from './storage'

const GIB = 2 ** 30
const MIB = 2 ** 20

describe('sizes are 1,024-based', () => {
  it('a used figure from 1 GB has one decimal', () => {
    expect(formatUsed(GIB)).toBe('1.0 GB')
    expect(formatUsed(Math.round(17.2 * GIB))).toBe('17.2 GB')
    expect(formatUsed(18 * GIB)).toBe('18.0 GB')
    expect(formatUsed(Math.round(21.4 * GIB))).toBe('21.4 GB')
  })
  it('a limit is whole when exact, else one decimal', () => {
    expect(formatLimit(20 * GIB)).toBe('20 GB')
    expect(formatLimit(2 * GIB)).toBe('2 GB')
    expect(formatLimit(Math.round(1.5 * GIB))).toBe('1.5 GB')
  })
  it('under 1 GB it is whole MB, for used and limit alike', () => {
    expect(formatUsed(900 * MIB)).toBe('900 MB')
    expect(formatLimit(900 * MIB)).toBe('900 MB')
    expect(formatUsed(128 * MIB)).toBe('128 MB')
  })
})

describe('counts', () => {
  it.each([[41200, '41,200'], [312000, '312,000'], [7, '7'], [1, '1']])('%i reads %s', (n, text) => {
    expect(formatCount(n)).toBe(text)
  })
})

describe('percent and the limit mark', () => {
  it('P is floor(used*100/limit)', () => {
    expect(fillPercent(Math.ceil(17.2 * GIB), 20 * GIB)).toBe(86)
    expect(fillPercent(20 * GIB - 1, 20 * GIB)).toBe(99)
    expect(fillPercent(20 * GIB, 20 * GIB)).toBe(100)
    expect(fillPercent(Math.ceil(20.6 * GIB), 20 * GIB)).toBe(103)
  })
  it('the limit mark of a gauge over its limit is round(limit*100/used)', () => {
    expect(limitMark(Math.round(21.4 * GIB), 20 * GIB)).toBe(93)
    expect(limitMark(Math.round(2.1 * GIB), 2 * GIB)).toBe(95)
  })
})

describe('the since clock is UTC whatever the zone', () => {
  const zone = process.env.TZ
  afterEach(() => {
    process.env.TZ = zone
  })
  const NOW = '2026-12-05T20:00:00Z'
  it.each(['UTC', 'America/New_York', 'Pacific/Auckland'])('in %s: today is the clock, earlier is the weekday, day and month', (tz) => {
    process.env.TZ = tz
    expect(formatSince('2026-12-05T14:02:00Z', NOW)).toBe('14:02')
    expect(formatSince('2025-09-09T01:00:00Z', NOW)).toBe('Tue 9 Sep')
    expect(formatSince('2025-09-09T23:30:00Z', NOW)).toBe('Tue 9 Sep')
  })
  it('just before UTC midnight the day before is not today', () => {
    expect(formatSince('2026-12-04T23:59:00Z', NOW)).toBe('Fri 4 Dec')
  })
})

// P-F4 and P-F5: the band words what is still kept at the step reached; the over band says protected alerts are not counted.
const NOW = '2026-09-05T22:04:31Z'
const SINCE = '2025-09-09T09:00:00Z'
const KB = {
  show: 'keep-broken', storage: 'keep-broken', protected: 'ok',
  used_bytes: 18 * GIB, limit_bytes: 20 * GIB, protected_used_bytes: 0, protected_limit_bytes: 2 * GIB,
  keep_days: 180, removed: 312000, removed_since: SINCE, removed_step: 4,
}
const view = (over: Record<string, unknown>) => storageView({ ...KB, ...over } as never, NOW)!
const restOf = (v: ReturnType<typeof view>) => v.band.rest.map((p) => p.text).join('')
const BOLD = 'Storage is full, and alerts are no longer kept for 180 days.'
const kept = (words: string) => `312,000 removed since Tue 9 Sep; ${words}. Raise the limit to keep more.`
const W4 = 'sweeps, repeats and inside addresses are kept'
const W5 = 'inside addresses are kept'
const W6 = 'only protected alerts and the last 24 hours are kept'

describe('keep-broken band by clean-up step', () => {
  it.each([[4, W4], [5, W5], [6, W6]])('F1-F3: step %i words what is kept and keys the hide', (step, words) => {
    const v = view({ removed_step: step })
    expect(v.band.bold).toBe(BOLD)
    expect(restOf(v)).toBe(kept(words))
    expect(v.key).toBe(`keep-broken@${SINCE}@${step}`)
  })
  it('F4: a missing or out-of-range step falls back to the step 6 words', () => {
    for (const step of [null, 0, 3, 7]) {
      const v = view({ removed_step: step })
      expect(restOf(v)).toBe(kept(W6))
      expect(v.key).toBe(`keep-broken@${SINCE}@6`)
    }
    const { removed_step: _drop, ...noStep } = KB
    const v = storageView(noStep as never, NOW)!
    expect(restOf(v)).toBe(kept(W6))
    expect(v.key).toBe(`keep-broken@${SINCE}@6`)
  })
  it('F5: the rest never holds words of another step', () => {
    expect(restOf(view({ removed_step: 5 }))).not.toContain('sweeps')
    for (const w of ['sweeps', 'inside addresses']) expect(restOf(view({ removed_step: 6 }))).not.toContain(w)
  })
  it('F6: for good, and the item, are the same at every step', () => {
    const v = view({ keep_days: 0, removed_step: 5 })
    expect(v.band.bold).toBe('Storage is full, and alerts are no longer kept for good.')
    expect(v.item.tail).toBe('full · not kept for good')
    expect(restOf(v)).toBe(kept(W5))
    for (const step of [4, 5, 6]) {
      const i = view({ removed_step: step }).item
      expect(i).toEqual({ cls: 'w', word: 'storage', fill: 100, mark: null, tail: 'full · 180 days not kept' })
    }
  })
})

describe('removed is not keyed by step', () => {
  it.each([1, 2, 3])('F7: step %i', (step) => {
    const v = view({ show: 'removed', storage: 'removed', removed: 41200, removed_since: '2026-09-05T14:02:00Z', removed_step: step })
    expect(v.key).toBe('removed@2026-09-05T14:02:00Z')
    const first = view({ show: 'removed', storage: 'removed', removed: 41200, removed_since: '2026-09-05T14:02:00Z', removed_step: 1 })
    expect(v.band).toEqual(first.band)
  })
})

describe('the over band', () => {
  it('F8: says protected alerts are not counted', () => {
    const v = view({ show: 'over', storage: 'over', used_bytes: Math.round(21.4 * GIB), removed_step: 6 })
    expect(v.band.bold).toBe('Alert storage is over its 20 GB limit and growing: 21.4 GB.')
    expect(restOf(v)).toBe('Protected alerts are not counted in this limit. Alerts from the last 24 hours are never removed, and they alone are over it. Raise the limit, or see who is sending them.')
    expect(v.band.red).toBe(true)
    expect(v.band.hide).toBe(false)
    expect(v.band.visitors).toBe(true)
    expect(v.key).toBe('over')
  })
})
