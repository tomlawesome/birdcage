// #49, the addendum's R17: the cage page's quiet-night summary line for a
// repeat visitor that is one burst. Written from the addendum alone.
import { describe, expect, it } from 'vitest'
import { computeSentence, plainText } from './index'
import type { Canary, Visitor } from '../types'
import { CANARY_BASE } from '../../test/canaryBase'

const canaries: Canary[] = [
  { id: 'canary-lan', name: 'canary-lan', ...CANARY_BASE, lane: 'lan', ports: 'ssh 22 · http 80', status: 'ok', last_heartbeat_at: null, hits: 3 },
  { id: 'canary-srv', name: 'canary-srv', ...CANARY_BASE, lane: 'srv', ports: 'ssh 22 · ftp 21', status: 'ok', last_heartbeat_at: null, hits: 1 },
]
const NOW = '2026-09-12T22:20:00Z'

function repeat(over: Partial<Visitor> = {}): Visitor {
  return {
    source_ip: '203.0.113.250',
    kind: 'repeat',
    first_at: '2026-09-12T22:03:28Z',
    last_at: '2026-09-12T22:04:29Z',
    hits: 1500,
    canaries: [{ id: 'canary-lan', hits: 1500 }],
    services: ['http'],
    tried: ['login root / •••'],
    clients: [],
    latest_client: '',
    still_arriving: false,
    ...over,
  } as Visitor
}
const sub = (v: Visitor) => {
  const s = computeSentence(canaries, [v], '14d', NOW)
  expect(s.rule).toBe(3)
  return plainText(s.sub)
}

describe('R17: rule 3 for a repeat visitor that is one burst', () => {
  it('"<ip> knocked on <canary> :<port> 1,500 times in one minute.", canary and port from the burst', () => {
    // The visitor's own first canary and service are other ones: the burst's are used.
    const v = repeat({ burst: { hits: 1500, canary: 'canary-srv', service: 'ssh', until: '2026-09-12T22:04:29Z' } })
    expect(sub(v)).toBe('203.0.113.250 knocked on canary-srv :22 1,500 times in one minute.')
  })

  it('a repeat visitor without a burst still "keeps knocking"', () => {
    expect(sub(repeat({ hits: 40 }))).toBe('203.0.113.250 keeps knocking on canary-lan :80.')
  })

  it('a burst among more hits than the burst still "keeps knocking"', () => {
    const v = repeat({ hits: 1600, burst: { hits: 1500, canary: 'canary-lan', service: 'http', until: '2026-09-12T22:04:29Z' } })
    expect(sub(v)).toBe('203.0.113.250 keeps knocking on canary-lan :80.')
  })
})
