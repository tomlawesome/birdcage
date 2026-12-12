// #49, the addendum's R18: a burst the 20-line limit cuts is not drawn in part;
// it and everything older are counted in the "earlier" line, and the model
// says how many blocks that took with it (earlierBursts).
import { describe, expect, it } from 'vitest'
import { RAW_MAX, rawModelFor, type RawLine } from './rawLines'
import type { TraceHit } from './types'

const iso = (day: number, h: number, m: number, s = 0) => new Date(Date.UTC(2026, 8, day, h, m, s)).toISOString().replace('.000Z', 'Z')

function line(at: string, tried: string, over: Partial<TraceHit> = {}, from = 'canary-lan', port: string | null = '22'): RawLine {
  return { hit: { at, visitor: '203.0.113.250', kind: 'repeat', service: 'ssh', tried, client: '', ...over } as TraceHit, from, port }
}
/** A block of five, newest first: the fold row then the four older lines. `base` is its minute. */
function block(day: number, h: number, tag: string, from = 'canary-lan', port: string | null = '22'): RawLine[] {
  return [
    line(iso(day, h, 0, 32), `${tag}-5`, { repeats: 1496, last_received_at: iso(day, h, 1, 29) }, from, port),
    ...[4, 3, 2, 1].map((i) => line(iso(day, h, 0, 27 + i), `${tag}-${i}`, {}, from, port)),
  ]
}
/** n ordinary lines on ssh of another canary, newest first, one every minute from `h`. */
const ordinary = (n: number, day: number, h: number, tag: string): RawLine[] =>
  Array.from({ length: n }, (_, i) => line(iso(day, h, 59 - i), `${tag}-${i}`, { service: 'http' }, 'canary-srv', '80'))

describe('R18: a burst that does not fit is left out whole and counted', () => {
  it('16 newer lines then a block of five: the block is not drawn, five are earlier, one burst among them', () => {
    const m = rawModelFor([...ordinary(16, 12, 23, 'new'), ...block(12, 10, 'b')])
    expect(m.entries).toHaveLength(16)
    expect(m.entries.every((e) => 'line' in e)).toBe(true)
    expect(m.drawn).toBe(16)
    expect(m.earlier).toBe(5)
    expect(m.earlierBursts).toBe(1)
    expect(m.pure).toBeNull()
  })

  it('older ordinary lines past the block are counted too; still one burst', () => {
    const m = rawModelFor([...ordinary(16, 12, 23, 'new'), ...block(12, 10, 'b'), ...ordinary(2, 11, 8, 'old')])
    expect(m.drawn).toBe(16)
    expect(m.earlier).toBe(7)
    expect(m.earlierBursts).toBe(1)
  })

  it('two blocks cut: two bursts', () => {
    const m = rawModelFor([...ordinary(16, 12, 23, 'new'), ...block(12, 10, 'b'), ...block(11, 10, 'c', 'canary-srv', '22')])
    expect(m.drawn).toBe(16)
    expect(m.earlier).toBe(10)
    expect(m.earlierBursts).toBe(2)
  })

  it('only the blocks left out are counted: one drawn, one cut', () => {
    const m = rawModelFor([...ordinary(14, 12, 23, 'new'), ...block(12, 10, 'b'), ...block(11, 10, 'c', 'canary-srv', '22')])
    expect(m.drawn).toBe(19)
    expect(m.entries.filter((e) => 'block' in e)).toHaveLength(1)
    expect(m.earlier).toBe(5)
    expect(m.earlierBursts).toBe(1)
  })

  it('a block that fits exactly is drawn, and a burst older than it is the one left out', () => {
    const m = rawModelFor([...ordinary(15, 12, 23, 'new'), ...block(12, 10, 'b'), ...ordinary(3, 11, 8, 'old')])
    expect(m.drawn).toBe(RAW_MAX)
    expect(m.earlier).toBe(3)
    expect(m.earlierBursts).toBe(0)
  })

  it('with nothing cut the count is 0, with and without a block', () => {
    expect(rawModelFor(ordinary(3, 12, 23, 'a')).earlierBursts).toBe(0)
    const m = rawModelFor(block(12, 10, 'b'))
    expect(m.earlier).toBe(0)
    expect(m.earlierBursts).toBe(0)
  })

  it('ordinary lines cut by the limit, no block among them: 0', () => {
    const m = rawModelFor(ordinary(25, 12, 23, 'a'))
    expect(m.earlier).toBe(5)
    expect(m.earlierBursts).toBe(0)
  })
})
