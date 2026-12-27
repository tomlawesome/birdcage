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
