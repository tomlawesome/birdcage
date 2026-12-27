// #235: the visitors page words state the total number of addresses in the
// range, not the number loaded. Signatures assumed: heroLine(visitors, range,
// total), visitorsFooter(visitors, range, total), groupLine(now, label, total),
// listHeader(shown, total).
import { describe, expect, it } from 'vitest'
import night from '../dev/fixtures/night.json'
import { groupLine, heroLine, listHeader, visitorsFooter } from './visitors'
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
