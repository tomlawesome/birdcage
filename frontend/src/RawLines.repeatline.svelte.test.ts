// #49, the addendum's R18 in the rendered panel: the "earlier" line says how
// many bursts the 20-line limit left out. Written from the addendum alone.
import { cleanup, render } from '@testing-library/svelte'
import { afterEach, describe, expect, it } from 'vitest'
import RawLines from './RawLines.svelte'
import type { RawLine } from './lib/rawLines'
import type { TraceHit } from './lib/types'

afterEach(cleanup)

const iso = (day: number, h: number, m: number, s = 0) => new Date(Date.UTC(2026, 8, day, h, m, s)).toISOString().replace('.000Z', 'Z')

function line(at: string, tried: string, over: Partial<TraceHit> = {}, from = 'canary-lan', port: string | null = '22'): RawLine {
  return { hit: { at, visitor: '203.0.113.250', kind: 'repeat', service: 'ssh', tried, client: '', ...over } as TraceHit, from, port }
}
function block(day: number, h: number, tag: string, from = 'canary-lan', port: string | null = '22'): RawLine[] {
  return [
    line(iso(day, h, 0, 32), `${tag}-5`, { repeats: 1496, last_received_at: iso(day, h, 1, 29) }, from, port),
    ...[4, 3, 2, 1].map((i) => line(iso(day, h, 0, 27 + i), `${tag}-${i}`, {}, from, port)),
  ]
}
const ordinary = (n: number, day: number, h: number, tag: string): RawLine[] =>
  Array.from({ length: n }, (_, i) => line(iso(day, h, 59 - i), `${tag}-${i}`, { service: 'http' }, 'canary-srv', '80'))

const squash = (s: string | null | undefined) => (s ?? '').replace(/\s+/g, ' ').trim()
function earlierLine(all: RawLine[]): string | undefined {
  const { container } = render(RawLines, { all })
  return [...container.querySelectorAll('.more')].map((e) => squash(e.textContent)).find((t) => t.startsWith('and ') && t.includes('earlier'))
}

describe('R18: the earlier line names the bursts left out', () => {
  it('one block cut: ", 1 burst among them"', () => {
    expect(earlierLine([...ordinary(16, 12, 23, 'new'), ...block(12, 10, 'b')])).toBe('and 5 earlier in this range, 1 burst among them')
  })

  it('two blocks cut: ", 2 bursts among them"', () => {
    const all = [...ordinary(16, 12, 23, 'new'), ...block(12, 10, 'b'), ...block(11, 10, 'c', 'canary-srv', '22')]
    expect(earlierLine(all)).toBe('and 10 earlier in this range, 2 bursts among them')
  })

  it('a cut block is not drawn in part: none of its lines is on the panel', () => {
    const { container } = render(RawLines, { all: [...ordinary(16, 12, 23, 'new'), ...block(12, 10, 'b')] })
    expect(container.textContent).not.toMatch(/b-\d/)
    expect(container.textContent).not.toMatch(/more like it/)
  })

  it('nothing cut by the limit: the line is exactly as today, no burst words', () => {
    expect(earlierLine([...ordinary(23, 12, 23, 'a')])).toBe('and 3 earlier in this range')
  })

  it('a burst that is drawn does not appear in the count', () => {
    const all = [...ordinary(14, 12, 23, 'new'), ...block(12, 10, 'b'), ...ordinary(2, 11, 8, 'old')]
    // 14 + the block's five = 19 drawn, one old line fits, the other is earlier.
    expect(earlierLine(all)).toBe('and 1 earlier in this range')
  })
})
