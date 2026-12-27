// #279, S-F1: a service name comes from an agent and must never be compiled
// into a pattern. Written from ruling-S-F1.md alone.
import { describe, expect, it } from 'vitest'
import { computeSentence, plainText } from './index'
import type { Canary, Visitor } from '../types'
import { CANARY_BASE } from '../../test/canaryBase'

const canaries: Canary[] = [
  { id: 'canary-lan', name: 'canary-lan', ...CANARY_BASE, lane: 'lan', ports: 'ssh 22 · http 80', status: 'ok', last_heartbeat_at: null, hits: 3 },
  { id: 'canary-srv', name: 'canary-srv', ...CANARY_BASE, lane: 'srv', ports: 'ssh 22 · ftp 21', status: 'ok', last_heartbeat_at: null, hits: 1 },
]
const NOW = '2026-09-12T22:20:00Z'
const IP = '203.0.113.250'

function visitor(over: Partial<Visitor> = {}): Visitor {
  return {
    source_ip: IP,
    kind: 'touch',
    first_at: '2026-09-12T22:03:28Z',
    last_at: '2026-09-12T22:04:29Z',
    hits: 1,
    canaries: [{ id: 'canary-lan', hits: 1 }],
    services: ['ssh'],
    tried: [],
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
const burstOf = (service: string) =>
  visitor({ kind: 'repeat', hits: 1500, canaries: [{ id: 'canary-srv', hits: 1500 }], services: ['http'], burst: { hits: 1500, canary: 'canary-srv', service, until: '2026-09-12T22:04:29Z' } })

const BAD = ['(', ')', '[', '*', '+', '?', '(?<', 'a**']
const VALID_PATTERNS = ['.*', 's.h', 'sh', '\\w+']
const TOUCHED = `${IP} touched canary-lan, once.`
const KNOCKED = `${IP} knocked on canary-srv 1,500 times in one minute.`

describe('S-F1: a service name with pattern characters', () => {
  it.each(BAD)('T1 touch, services[0] %j: no throw, no port', (name) => {
    expect(sub(visitor({ services: [name] }))).toBe(TOUCHED)
  })
  it.each(BAD)('T2 one burst, burst.service %j: no throw, no port', (name) => {
    expect(sub(burstOf(name))).toBe(KNOCKED)
  })
  it.each(VALID_PATTERNS)('T3 valid pattern %j as services[0]: no port taken from another service', (name) => {
    expect(sub(visitor({ services: [name] }))).toBe(TOUCHED)
  })
  it.each(VALID_PATTERNS)('T3 valid pattern %j as burst.service: no port taken from another service', (name) => {
    expect(sub(burstOf(name))).toBe(KNOCKED)
  })
  it('T4 no services at all: written without a port', () => {
    expect(sub(visitor({ services: [] }))).toBe(TOUCHED)
  })
})

describe('S-F1: the ordinary path is unchanged', () => {
  it('T6 touch, ssh', () => {
    expect(sub(visitor({ services: ['ssh'] }))).toBe(`${IP} touched canary-lan :22, once.`)
  })
  it('T7 inside, http', () => {
    expect(sub(visitor({ kind: 'inside', services: ['http'] }))).toBe(`${IP} browsed canary-lan :80 from inside.`)
  })
  it('T8 repeat, 40 hits, http', () => {
    expect(sub(visitor({ kind: 'repeat', hits: 40, services: ['http'] }))).toBe(`${IP} keeps knocking on canary-lan :80.`)
  })
  it('T9 one burst, ftp on canary-srv', () => {
    expect(sub(burstOf('ftp'))).toBe(`${IP} knocked on canary-srv :21 1,500 times in one minute.`)
  })
  it('T10 rdp, not listed', () => {
    expect(sub(visitor({ services: ['rdp'] }))).toBe(TOUCHED)
  })
})
