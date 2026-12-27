// #235 (PF1-F2): a tile in maintenance has no critical outline.
import { cleanup, render } from '@testing-library/svelte'
import { afterEach, describe, expect, it } from 'vitest'
import Tiles from './Tiles.svelte'
import type { Canary, TraceResponse } from './lib/types'

const trace: TraceResponse = { now: '2026-09-12T22:04:00Z', range: '24h', canaries: [], last_hit: null }
const UNTIL = '2026-09-13T22:00:00Z'

function canary(overrides: Record<string, unknown> = {}): Canary {
  return {
    id: 'canary-iot',
    name: 'canary-iot',
    lane: 'iot',
    ports: 'ssh 22',
    status: 'ok',
    last_heartbeat_at: '2026-09-12T22:00:00Z',
    hits: 0,
    ...overrides,
  } as Canary
}

const STATES: [string, Record<string, unknown>][] = [
  ['self_test_failed', { last_self_test_passed: false, last_self_test_at: '2026-09-12T21:00:00Z', self_test_failed_services: ['ssh'] }],
  ['opencanary_down', {}],
  ['throttled', { throttled_for_s: 120 }],
]

afterEach(cleanup)

describe('critical outline and maintenance (#235)', () => {
  it.each(STATES)('%s in maintenance: no critical class', (status, extra) => {
    const { container } = render(Tiles, { canaries: [canary({ status, maintenance_until: UNTIL, ...extra })], trace, range: '24h' })
    const tile = container.querySelector('.tile')!
    expect(tile.classList.contains('maint')).toBe(true)
    expect(tile.classList.contains('critical')).toBe(false)
  })

  it.each(STATES)('%s outside maintenance: critical class', (status, extra) => {
    const { container } = render(Tiles, { canaries: [canary({ status, ...extra })], trace, range: '24h' })
    expect(container.querySelector('.tile')!.classList.contains('critical')).toBe(true)
  })
})
