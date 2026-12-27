// #235: the visitors page words state the total number of addresses in the
// range, not the number loaded. Signatures assumed: heroLine(visitors, range,
// total), visitorsFooter(visitors, range, total), groupLine(now, label, total),
// listHeader(shown, total).
import { describe, expect, it } from 'vitest'
import night from '../dev/fixtures/night.json'
import { groupLine, heroLine, hitSpan, listHeader, visitorsFooter } from './visitors'
import type { Visitor } from './types'

const rows = (night.visitors.visitors as Visitor[]).slice(0, 3).map((v) => ({ ...v, still_arriving: false }))
const text = (segs: { text: string }[]) => segs.map((s) => s.text).join('')

describe('totals on the visitors page words', () => {
  it('heroLine states the total, not the loaded count', () => {
    expect(text(heroLine(rows, '14d', 250))).toMatch(/^Two hundred and fifty addresses in /)
  })

  it('heroLine keeps the still-arriving clause over the loaded rows', () => {
    const arriving = [{ ...rows[0], still_arriving: true }, rows[1], rows[2]]
    expect(text(heroLine(arriving, '14d', 250))).toMatch(/^Two hundred and fifty addresses in .* one is walking the cage right now\.$/)
  })

  it('heroLine with total equal to the rows is the old sentence', () => {
    expect(text(heroLine(rows, '14d', 3))).toMatch(/^Three addresses in /)
  })

  it('groupLine states the total', () => {
    expect(groupLine('2026-09-12T22:04:31Z', '14 d', 250).count).toBe('250 addresses')
  })

  it('visitorsFooter states the total', () => {
    expect(text(visitorsFooter(rows, '14d', 250))).toMatch(/^250 addresses in /)
  })

  it('visitorsFooter keeps the arriving clause over the loaded rows', () => {
    const arriving = [{ ...rows[0], still_arriving: true }, rows[1], rows[2]]
    expect(text(visitorsFooter(arriving, '14d', 250))).toMatch(/^250 addresses in .* one still arriving$/)
  })

  it('visitorsFooter with no rows is still "nothing to list"', () => {
    expect(text(visitorsFooter([], '14d', 0))).toContain('nothing to list')
  })

  it('listHeader says "3 of 250 addresses" when only some are shown', () => {
    expect(listHeader(3, 250)).toBe('3 of 250 addresses · newest first · pick one')
  })

  it('listHeader is unchanged when everything is shown (guard)', () => {
    expect(listHeader(3, 3)).toBe('3 addresses · newest first · pick one')
    expect(listHeader(1, 1)).toBe('1 address · newest first · pick one')
  })
})

// #235 point 3: from a day up, whole days rounded down, "1 day" in the singular.
describe('hitSpan: days (#235)', () => {
  const span = (first_at: string, last_at: string, hits = 5) => hitSpan({ ...rows[0], first_at, last_at, hits })
  const from = '2026-08-10T00:00:00Z'
  const plus = (h: number, m = 0) => new Date(Date.parse(from) + (h * 60 + m) * 60000).toISOString().replace('.000Z', 'Z')
  const days = (s: string) => s.split(' · ')[0]

  it('24 h to under 48 h is "1 day", singular', () => {
    expect(days(span(from, plus(24)))).toBe('1 day')
    expect(days(span(from, plus(47, 59)))).toBe('1 day')
  })
  it('1.5 days is "1 day", not rounded up to 2', () => {
    expect(days(span(from, plus(36)))).toBe('1 day')
  })
  it('6.6 days is "6 days", rounded down', () => {
    expect(days(span(from, plus(158, 24)))).toBe('6 days')
  })
  it('48 h is "2 days"', () => {
    expect(days(span(from, plus(48)))).toBe('2 days')
  })
  it('control: exactly six days is "6 days"', () => {
    expect(days(span(from, plus(144)))).toBe('6 days')
  })
  it('control: under a day is unchanged', () => {
    expect(span('2026-09-12T20:00:00Z', '2026-09-12T20:00:40Z')).toBe('40 s')
    expect(span('2026-09-12T10:00:00Z', '2026-09-12T13:00:00Z')).toBe('3 h')
    expect(span('2026-09-12T10:00:00Z', '2026-09-12T10:08:00Z')).toBe('8 min')
    expect(span('2026-09-12T10:00:00Z', '2026-09-12T10:00:00Z', 1)).toBe('once')
    expect(span('2026-09-11T23:50:00Z', '2026-09-12T00:10:00Z')).toBe('20 min · 2 distinct days')
  })
})
