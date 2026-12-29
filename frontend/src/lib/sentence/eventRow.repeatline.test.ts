// #49 slice 3: the event row's sentence, caption and actions for a burst
// (rules R6 to R9 of the specification), written from the specification alone.
import { describe, expect, it } from 'vitest'
import { computeEventRow, type EventAction } from './eventRow'
import { plainText } from './types'
import type { Canary, Visitor, VisitorKind } from '../types'
import { CANARY_BASE } from '../../test/canaryBase'

const canaries: Canary[] = [
  { id: 'canary-lan', name: 'canary-lan', ...CANARY_BASE, lane: 'lan', ports: 'ssh 22 · http 80', status: 'ok', last_heartbeat_at: null, hits: 0 },
  { id: 'canary-srv', name: 'canary-srv', ...CANARY_BASE, lane: 'srv', ports: 'ssh 22', status: 'ok', last_heartbeat_at: null, hits: 0 },
  { id: 'canary-iot', name: 'canary-iot', ...CANARY_BASE, lane: 'iot', ports: 'ssh 22', status: 'ok', last_heartbeat_at: null, hits: 0 },
  { id: 'canary-guest', name: 'canary-guest', ...CANARY_BASE, lane: 'guest', ports: 'ssh 22', status: 'ok', last_heartbeat_at: null, hits: 0 },
]
const NOW = '2026-09-12T22:04:31Z'

function visitor(kind: VisitorKind, over: Record<string, unknown> = {}): Visitor {
  return {
    source_ip: '203.0.113.250',
    first_at: '2026-09-12T22:03:31Z',
    last_at: '2026-09-12T22:04:29Z',
    hits: 1500,
    canaries: [{ id: 'canary-lan', hits: 1500 }],
    services: ['ssh'],
    tried: ['login root / •••'],
    clients: [],
    latest_client: '',
    still_arriving: false,
    kind,
    burst: { hits: 1500, canary: 'canary-lan', service: 'ssh', until: '2026-09-12T22:04:29Z' },
    ...over,
  } as Visitor
}
const noBurst = (kind: VisitorKind, over: Record<string, unknown> = {}) => visitor(kind, { burst: undefined, hits: 40, ...over })
const labels = (a: EventAction[]) => a.map((x) => x.label)

describe('R7: the burst sentence', () => {
  it('"<ip> tried <service> on <canary> N times in one minute." with the canary name bold', () => {
    const row = computeEventRow(visitor('repeat'), canaries, NOW)
    expect(plainText(row.who)).toBe('203.0.113.250 tried ssh on canary-lan 1,500 times in one minute.')
    const bold = row.who.filter((s) => s.bold).map((s) => s.text)
    expect(bold).toEqual(['canary-lan'])
    expect(row.who[0]).toMatchObject({ text: '203.0.113.250', cls: 'ip' })
  })

  it('appends "Said it was <client>." when there is a client', () => {
    const row = computeEventRow(visitor('repeat', { latest_client: 'libssh_0.9.6' }), canaries, NOW)
    expect(plainText(row.who)).toBe('203.0.113.250 tried ssh on canary-lan 1,500 times in one minute. Said it was libssh_0.9.6.')
  })

  it('names the burst\'s own canary and service, not the first of the visitor\'s', () => {
    const v = visitor('repeat', {
      canaries: [{ id: 'canary-srv', hits: 3 }, { id: 'canary-lan', hits: 1500 }],
      services: ['http', 'ssh'],
    })
    expect(plainText(computeEventRow(v, canaries, NOW).who)).toContain('tried ssh on canary-lan 1,500 times')
  })

  it('kind repeat without a burst keeps today\'s sentence', () => {
    const row = computeEventRow(noBurst('repeat', { first_at: '2026-09-10T08:00:00Z', last_at: '2026-09-12T22:04:00Z' }), canaries, NOW)
    expect(plainText(row.who)).toMatch(/^203\.0\.113\.250 knocks on canary-lan :22 every ~\d+ minutes through the night, three nights running\.$/)
  })

  it('inside and sweep with a burst keep their sentences', () => {
    const inside = computeEventRow(visitor('inside', { services: ['http'], tried: ['/admin'] }), canaries, NOW)
    expect(plainText(inside.who)).toBe('203.0.113.250 browsed canary-lan :80 and tried /admin.')
    const sweep = computeEventRow(visitor('sweep', { first_at: '2026-09-12T21:50:00Z' }), canaries, NOW)
    expect(plainText(sweep.who)).toMatch(/^203\.0\.113\.250 walked .* in .*\.$/)
    expect(plainText(sweep.who)).not.toMatch(/times in one minute/)
  })
})

describe('R8: the time caption and the pill', () => {
  it('"1 min burst" when burst.until is last_at on the same day', () => {
    const row = computeEventRow(visitor('repeat'), canaries, NOW)
    expect(row.time).toEqual({ primary: '22:04:29', small: '1 min burst' })
  })

  it('the ordinary "N m ago" when something newer than the burst arrived', () => {
    const row = computeEventRow(visitor('repeat', { last_at: '2026-09-12T22:14:59Z' }), canaries, '2026-09-12T22:20:00Z')
    expect(row.time.small).toBe('5 m ago')
  })

  it('the ordinary "N h ago" when it is hours old', () => {
    const v = visitor('repeat', { last_at: '2026-09-12T19:30:00Z' })
    expect(computeEventRow(v, canaries, '2026-09-12T22:04:31Z').time.small).toBe('3 h ago')
  })

  it('an older day keeps the day-label rule', () => {
    const v = visitor('repeat', { last_at: '2026-09-10T03:18:40Z', burst: { hits: 1500, canary: 'canary-lan', service: 'ssh', until: '2026-09-10T03:18:40Z' } })
    expect(computeEventRow(v, canaries, NOW).time).toEqual({ primary: '2 days ago', small: '03:18:40' })
  })

  it('no "already blocked" pill on a burst row; still there without a burst', () => {
    expect(labels(computeEventRow(visitor('repeat'), canaries, NOW).actions)).not.toContain('already blocked')
    expect(labels(computeEventRow(noBurst('repeat'), canaries, NOW).actions)).toContain('already blocked')
  })
})

describe('R9: the caption groups thousands with a comma', () => {
  it('"1,500× · 1 of 4"', () => {
    expect(computeEventRow(visitor('repeat'), canaries, NOW).kind.small).toBe('1,500× · 1 of 4')
  })
  it('no comma below 1,000', () => {
    expect(computeEventRow(visitor('repeat', { hits: 999 }), canaries, NOW).kind.small).toBe('999× · 1 of 4')
  })
})
