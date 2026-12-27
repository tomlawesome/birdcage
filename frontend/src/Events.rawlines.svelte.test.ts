// #168 review fixes, item 3: a raw-lines block shows at most the 20 newest
// lines for its address, then one "and N earlier in this range" line when
// there are more; its heading says the lines are this address's hits in the
// chosen range, not "every hit". Written from the fix spec alone.
import { cleanup, fireEvent, render } from '@testing-library/svelte'
import { afterEach, describe, expect, it } from 'vitest'
import Events from './Events.svelte'
import type { Canary, TraceHit, TraceResponse, Visitor } from './lib/types'

const IP = '203.0.113.9'
const canaries = [
  { id: 'canary-lan', name: 'canary-lan', lane: 'lan', ports: 'ssh 22', status: 'ok', last_heartbeat_at: '2026-09-12T22:00:00Z', hits: 0 },
] as Canary[]

/** n hits for IP, one a minute, the i-th tried string `try-NN` (NN = i, 0 is the oldest). */
function hitsFor(n: number, ip = IP): TraceHit[] {
  return Array.from({ length: n }, (_, i) => ({
    at: new Date(Date.UTC(2026, 8, 12, 20, 0, 0) + i * 60000).toISOString().replace('.000Z', 'Z'),
    visitor: ip,
    kind: 'sweep' as const,
    service: 'ssh',
    tried: `try-${String(i).padStart(2, '0')}`,
    client: '',
    repeats: 1,
  }))
}

function traceWith(hits: TraceHit[]): TraceResponse {
  return {
    now: '2026-09-12T22:04:00Z',
    range: '24h',
    last_hit: null,
    canaries: [{ id: 'canary-lan', name: 'canary-lan', lane: 'lan', status: 'ok', last_heartbeat_at: '2026-09-12T22:00:00Z', beats: [], hits }],
  }
}

const visitor: Visitor = {
  source_ip: IP,
  first_at: '2026-09-12T20:00:00Z',
  last_at: '2026-09-12T21:59:00Z',
  hits: 25,
  canaries: [{ id: 'canary-lan', hits: 25 }],
  services: ['ssh'],
  tried: ['try-00'],
  clients: [],
  latest_client: '',
  still_arriving: false,
  kind: 'sweep',
}

async function open(hits: TraceHit[]) {
  const { container } = render(Events, { canaries, visitors: [visitor], trace: traceWith(hits), range: '24h' })
  const btn = [...container.querySelectorAll<HTMLElement>('.row button')].find((e) => /^raw lines/.test(e.textContent?.trim() ?? ''))!
  await fireEvent.click(btn)
  const raw = container.querySelector('.raw') as HTMLElement
  return { raw, text: raw.textContent ?? '', lines: raw.querySelectorAll('.l') }
}

afterEach(cleanup)

describe('raw lines: the 20-line cap (#168 review fix 3)', () => {
  it('25 hits show the 20 newest and "and 5 earlier in this range"', async () => {
    const { text, lines } = await open(hitsFor(25))
    expect(lines).toHaveLength(20)
    expect(text).toContain('try-24')
    expect(text).toContain('try-05')
    expect(text).not.toContain('try-04')
    expect(text).not.toContain('try-00')
    expect(text).toContain('and 5 earlier in this range')
  })

  it('21 hits: "and 1 earlier in this range"', async () => {
    const { text, lines } = await open(hitsFor(21))
    expect(lines).toHaveLength(20)
    expect(text).toContain('and 1 earlier in this range')
  })

  it('exactly 20 hits: all 20, no "earlier" line', async () => {
    const { text, lines } = await open(hitsFor(20))
    expect(lines).toHaveLength(20)
    expect(text).toContain('try-00')
    expect(text).not.toMatch(/earlier in this range/)
  })

  it('3 hits: all 3, no "earlier" line', async () => {
    const { text, lines } = await open(hitsFor(3))
    expect(lines).toHaveLength(3)
    expect(text).not.toMatch(/earlier in this range/)
  })

  it('another address\'s hits are not counted toward the cap or the N', async () => {
    const { text, lines } = await open([...hitsFor(22), ...hitsFor(40, '198.51.100.77')])
    expect(lines).toHaveLength(20)
    expect(text).toContain('and 2 earlier in this range')
  })

  it('the lines stay newest first', async () => {
    const { raw } = await open(hitsFor(25))
    const order = [...raw.querySelectorAll('.l')].map((l) => /try-(\d\d)/.exec(l.textContent ?? '')![1])
    expect(order).toEqual([...order].sort().reverse())
  })
})

describe('raw lines: the heading copy (#168 review fix 3)', () => {
  it('says the lines are this address\'s hits in the chosen range, not every hit', async () => {
    const { text } = await open(hitsFor(5))
    expect(text).toMatch(/this address/i)
    expect(text).toMatch(/range/i)
    expect(text).not.toMatch(/every hit/i)
  })
})

// #235 point 9: an address's opened raw lines stay open when a refresh brings a later hit from it. The open
// state belongs to the address and the kind of row, not to the row's last_at.
describe('raw lines stay open across a refresh (#235)', () => {
  const later = (v: Visitor, last_at: string, hits: number): Visitor => ({ ...v, last_at, hits })
  const buttons = (c: HTMLElement) => [...c.querySelectorAll<HTMLButtonElement>('.row button')].filter((e) => /^raw lines/.test(e.textContent?.trim() ?? ''))
  const top = (el: Element) => parseFloat((el as HTMLElement).style.getPropertyValue('--top'))
  const OTHER = '198.51.100.77'
  const other: Visitor = { ...visitor, source_ip: OTHER, first_at: '2026-09-12T19:00:00Z', last_at: '2026-09-12T19:30:00Z', hits: 2, tried: [] }

  it('the block stays open, with the new line, when a later hit from the address arrives', async () => {
    const { container, rerender } = render(Events, { canaries, visitors: [visitor], trace: traceWith(hitsFor(3)), range: '24h' })
    await fireEvent.click(buttons(container)[0])
    expect(container.querySelectorAll('.raw .l')).toHaveLength(3)
    await rerender({ canaries, visitors: [later(visitor, '2026-09-12T22:01:00Z', 4)], trace: traceWith(hitsFor(4)), range: '24h' })
    expect(buttons(container)[0].getAttribute('aria-expanded')).toBe('true')
    expect(container.querySelectorAll('.raw .l')).toHaveLength(4)
  })

  it('the row below follows the new number of lines', async () => {
    const mk = (v: Visitor, n: number) => ({ canaries, visitors: [v, other], trace: traceWith([...hitsFor(n), ...hitsFor(2, OTHER)]), range: '24h' as const })
    const { container, rerender } = render(Events, mk(visitor, 3))
    await fireEvent.click(buttons(container)[0])
    const below = () => container.querySelectorAll('.row')[1]
    const before = top(below())
    await rerender(mk(later(visitor, '2026-09-12T22:01:00Z', 5), 5))
    expect(top(below())).toBe(before + 2 * 19)
  })

  it('control: a refresh with nothing new keeps it open', async () => {
    const { container, rerender } = render(Events, { canaries, visitors: [visitor], trace: traceWith(hitsFor(3)), range: '24h' })
    await fireEvent.click(buttons(container)[0])
    await rerender({ canaries, visitors: [{ ...visitor }], trace: traceWith(hitsFor(3)), range: '24h' })
    expect(buttons(container)[0].getAttribute('aria-expanded')).toBe('true')
    expect(container.querySelectorAll('.raw .l')).toHaveLength(3)
  })

  it('control: a block left closed stays closed across a refresh', async () => {
    const { container, rerender } = render(Events, { canaries, visitors: [visitor], trace: traceWith(hitsFor(3)), range: '24h' })
    await rerender({ canaries, visitors: [later(visitor, '2026-09-12T22:01:00Z', 4)], trace: traceWith(hitsFor(4)), range: '24h' })
    expect(buttons(container)[0].getAttribute('aria-expanded')).toBe('false')
    expect(container.querySelector('.raw')).toBeNull()
  })

  it('control: another address stays closed when the open one refreshes', async () => {
    const { container, rerender } = render(Events, { canaries, visitors: [visitor, other], trace: traceWith([...hitsFor(3), ...hitsFor(2, OTHER)]), range: '24h' })
    await fireEvent.click(buttons(container)[0])
    await rerender({ canaries, visitors: [later(visitor, '2026-09-12T22:01:00Z', 4), other], trace: traceWith([...hitsFor(4), ...hitsFor(2, OTHER)]), range: '24h' })
    const [a, b] = buttons(container)
    expect(a.getAttribute('aria-expanded')).toBe('true')
    expect(b.getAttribute('aria-expanded')).toBe('false')
    expect(container.querySelectorAll('.raw')).toHaveLength(1)
  })

  it('control: the same address with another kind of row is a separate row, and stays closed', async () => {
    const touch: Visitor = { ...visitor, kind: 'touch', last_at: '2026-09-12T21:30:00Z', hits: 1 }
    const trace = traceWith(hitsFor(3))
    const { container, rerender } = render(Events, { canaries, visitors: [visitor, touch], trace, range: '24h' })
    expect(buttons(container)).toHaveLength(2)
    await fireEvent.click(buttons(container)[0])
    await rerender({ canaries, visitors: [later(visitor, '2026-09-12T22:01:00Z', 4), touch], trace: traceWith(hitsFor(4)), range: '24h' })
    const [a, b] = buttons(container)
    expect(a.getAttribute('aria-expanded')).toBe('true')
    expect(b.getAttribute('aria-expanded')).toBe('false')
  })

  it('control: it can still be closed after a refresh', async () => {
    const { container, rerender } = render(Events, { canaries, visitors: [visitor], trace: traceWith(hitsFor(3)), range: '24h' })
    await fireEvent.click(buttons(container)[0])
    await rerender({ canaries, visitors: [later(visitor, '2026-09-12T22:01:00Z', 4)], trace: traceWith(hitsFor(4)), range: '24h' })
    await fireEvent.click(buttons(container)[0])
    expect(container.querySelector('.raw')).toBeNull()
  })
})
