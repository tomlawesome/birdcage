import { describe, expect, it } from 'vitest'
import quietFixture from '../../dev/fixtures/quiet.json'
import silentFixture from '../../dev/fixtures/silent.json'
import nightFixture from '../../dev/fixtures/night.json'
import alertsFixture from '../../dev/fixtures/alerts.json'
import { computeFooter } from './footer'
import { plainText } from './types'
import type { Canary, LastHit, Visitor } from '../types'
import { CANARY_BASE } from '../../test/canaryBase'

const quiet = quietFixture as {
  canaries: { canaries: Canary[] }
  visitors: { visitors: Visitor[] }
  trace: { now: string; last_hit: LastHit | null }
}
const silent = silentFixture as typeof quiet
const night = nightFixture as typeof quiet
const alerts = alertsFixture as typeof quiet

describe('the footer sentence per state (issue #38)', () => {
  it('quiet fixture matches gen.py\'s .foot', () => {
    const f = computeFooter(quiet.canaries.canaries, quiet.visitors.visitors, '14d', quiet.trace.now, quiet.trace.last_hit)
    expect(plainText(f)).toBe('twenty-three quiet days · all four phoning home · nothing to act on')
  })

  it('silent fixture matches gen.py\'s .foot', () => {
    const f = computeFooter(silent.canaries.canaries, silent.visitors.visitors, '14d', silent.trace.now, silent.trace.last_hit)
    expect(plainText(f)).toBe(
      'twenty-three quiet days · one agent has stopped talking — silence is only good news while the heartbeat keeps coming',
    )
  })

  it('night fixture matches gen.py\'s .foot', () => {
    const f = computeFooter(night.canaries.canaries, night.visitors.visitors, '14d', night.trace.now)
    expect(plainText(f)).toBe('a quiet fortnight until 21:55 tonight — one address is walking the cage right now')
  })
})

// issue #45: the footer may not read "nothing to act on" while a
// health state is live. Ranked by the same worstCanary the hero uses.
describe('the footer under issue #45 health states', () => {
  function canary(id: string, status: Canary['status']): Canary {
    return { id, name: id, ...CANARY_BASE, lane: 'lan', ports: '', status, last_heartbeat_at: null, hits: 0 }
  }
  const lastHit = alerts.trace.last_hit
  const now = alerts.trace.now

  it('alerts fixture: counts all four, sends the operator to the conflict first', () => {
    const f = computeFooter(alerts.canaries.canaries, alerts.visitors.visitors, '14d', now, lastHit)
    expect(plainText(f)).toBe('thirty-five quiet days · four agents need attention — look at canary-iot first')
    expect(f.find((seg) => seg.text === 'look at canary-iot first')?.cls).toBe('r')
    expect(f.find((seg) => seg.text === 'four agents need attention')?.bold).toBe(true)
  })

  it('one conflicted canary alone: the ratified next step, in the alarm colour', () => {
    const f = computeFooter([canary('canary-iot', 'token_conflict'), canary('canary-lan', 'ok')], [], '14d', now, lastHit)
    expect(plainText(f)).toBe('thirty-five quiet days · canary-iot needs attention — look at the box now')
    expect(f.find((seg) => seg.text === 'look at the box now')?.cls).toBe('r')
  })

  it('a lesser state alone: named, no act-now clause', () => {
    const f = computeFooter([canary('canary-srv', 'throttled'), canary('canary-lan', 'ok')], [], '14d', now, lastHit)
    expect(plainText(f)).toBe(
      'thirty-five quiet days · canary-srv needs attention — quiet is only good news while the cage is sound',
    )
  })

  it('silent still owns its own footer when it is the worst state', () => {
    const f = computeFooter([canary('canary-iot', 'silent'), canary('canary-guest', 'rotation_stalled')], [], '14d', now, lastHit)
    expect(plainText(f)).toContain('one agent has stopped talking')
  })

  it('a conflict outranks silent and counts it', () => {
    const f = computeFooter([canary('canary-iot', 'silent'), canary('canary-srv', 'token_conflict')], [], '14d', now, lastHit)
    expect(plainText(f)).toBe('thirty-five quiet days · two agents need attention — look at canary-srv first')
  })
})

// Issue #155: a freshly enrolled canary still 'pending' is not a fault,
// so it must not read as one -- the hero already falls through to its
// ordinary quiet line for a lone pending canary (rules.test.ts), and the
// footer has to agree rather than calling it "needs attention".
describe('the footer and pending canaries (issue #155)', () => {
  function canary(id: string, status: Canary['status']): Canary {
    return { id, name: id, ...CANARY_BASE, lane: 'lan', ports: '', status, last_heartbeat_at: null, hits: 0 }
  }
  const lastHit = alerts.trace.last_hit
  const now = alerts.trace.now

  it('a lone pending canary is named neutrally, not as a fault', () => {
    const f = computeFooter([canary('canary-iot', 'pending'), canary('canary-lan', 'ok')], [], '14d', now, lastHit)
    expect(plainText(f)).toBe('thirty-five quiet days · canary-iot is still registering')
  })

  it('two pending canaries are named together', () => {
    const f = computeFooter(
      [canary('canary-iot', 'pending'), canary('canary-lan', 'pending'), canary('canary-srv', 'ok')],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(f)).toBe('thirty-five quiet days · canary-iot and canary-lan are still registering')
  })

  it('a real fault wins over a pending canary, which is not named as a fault', () => {
    const f = computeFooter([canary('canary-iot', 'throttled'), canary('canary-lan', 'pending')], [], '14d', now, lastHit)
    expect(plainText(f)).toBe('thirty-five quiet days · canary-iot needs attention — quiet is only good news while the cage is sound')
  })
})

// #357: the "visitors in the fortnight" figure is the range's total, not the
// rows held. computeFooter takes a new last argument, visitorTotal.
describe('the footer visitor total (#357)', () => {
  const canaries: Canary[] = [
    { id: 'canary-lan', name: 'canary-lan', ...CANARY_BASE, lane: 'lan', ports: '', status: 'ok', last_heartbeat_at: null, hits: 0 },
    { id: 'canary-srv', name: 'canary-srv', ...CANARY_BASE, lane: 'srv', ports: '', status: 'ok', last_heartbeat_at: null, hits: 0 },
  ]
  const rows = (n: number): Visitor[] =>
    Array.from({ length: n }, (_, i) => ({
      source_ip: `198.51.100.${i + 1}`,
      kind: 'touch',
      first_at: `2026-09-${10 + i}T03:00:00Z`,
      last_at: `2026-09-${10 + i}T03:00:00Z`,
      hits: 1,
      canaries: [{ id: 'canary-srv', hits: 1 }],
      services: ['ftp'],
      tried: ['anonymous / (empty)'],
      clients: [],
      latest_client: '',
      still_arriving: false,
    }))
  const now = '2026-09-14T00:00:00Z'
  const footer = (r: Visitor[], total?: number) => plainText(computeFooter(canaries, r, '14d', now, null, total))

  it('3 rows, total 250: "no sweep tonight · 250 visitors in the fortnight"', () => {
    expect(footer(rows(3), 250)).toBe('no sweep tonight · 250 visitors in the fortnight')
  })

  it.each([
    ['undefined', undefined],
    ['equal (3)', 3],
    ['smaller (2)', 2],
  ])('3 rows, total %s: three visitors, as today', (_name, total) => {
    expect(footer(rows(3), total)).toBe('no sweep tonight · three visitors in the fortnight')
  })

  it('arriving branch: same with and without a total', () => {
    const t = (total?: number) => plainText(computeFooter(night.canaries.canaries, night.visitors.visitors, '14d', night.trace.now, null, total))
    expect(t(250)).toBe(t())
  })

  it('silent branch: same with and without a total', () => {
    const t = (total?: number) =>
      plainText(computeFooter(silent.canaries.canaries, silent.visitors.visitors, '14d', silent.trace.now, silent.trace.last_hit, total))
    expect(t(250)).toBe(t())
  })

  it('attention branch: same with and without a total', () => {
    const t = (total?: number) =>
      plainText(computeFooter(alerts.canaries.canaries, alerts.visitors.visitors, '14d', alerts.trace.now, alerts.trace.last_hit, total))
    expect(t(250)).toBe(t())
  })

  it('registering branch: same with and without a total', () => {
    const pending = [{ ...canaries[0], status: 'pending' as const }, canaries[1]]
    const t = (total?: number) => plainText(computeFooter(pending, [], '14d', alerts.trace.now, alerts.trace.last_hit, total))
    expect(t(250)).toBe(t())
  })
})
