// #257 section 5: the "when" picture. Written from the spec alone: four lanes
// labelled canary-<id> 22 px apart, linear x with the brink at the right,
// 1.6 x 14 ticks, a tick past the brink clamped to it, hatch and
// "the cage goes up" only when the range starts before enrolment, and never
// an empty picture for a listed address.
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import night from './dev/fixtures/night.json'
import type { Visitor } from './lib/types'
import { entries, REPEAT, squash, stubApi, SWEEP } from './visitorsKit'

beforeEach(() => vi.stubGlobal('EventSource', undefined))
afterEach(() => {
  cleanup()
  location.hash = ''
  vi.unstubAllGlobals()
})

const emptyTrace = { ...night.trace, canaries: night.trace.canaries.map((c) => ({ ...c, hits: [] })) }
async function open() {
  location.hash = '#/visitors'
  render(App)
  await waitFor(() => expect(entries().length).toBeGreaterThan(0))
  const svg = screen.getByRole('main', { name: 'visitors' }).querySelector('svg[aria-hidden="true"]') as SVGSVGElement
  expect(svg).toBeTruthy()
  return svg
}
const ticks = (svg: SVGSVGElement) => [...svg.querySelectorAll('rect')].filter((r) => r.getAttribute('width') === '1.6' && r.getAttribute('height') === '14')
// The viewBox starts at the label gutter (negative x), so the brink is the
// right edge of the lanes, read from the brink line itself, not the viewBox width.
const brinkX = (svg: SVGSVGElement) => Number(svg.querySelector('line.brink')!.getAttribute('x1'))

describe('the when picture', () => {
  it('four lanes labelled canary-<id>, and a text alternative with first, last and hits', async () => {
    stubApi()
    const svg = await open()
    for (const id of ['canary-lan', 'canary-srv', 'canary-iot', 'canary-guest']) expect(svg.textContent).toContain(id)
    const alt = screen.getByRole('main', { name: 'visitors' }).querySelector('[aria-label*="first"]')!
    expect(alt.getAttribute('aria-label')).toMatch(/last/)
    expect(alt.getAttribute('aria-label')).toMatch(/7/)
  })

  it('axis words: left "<ddd d mon> · <range> ago", right "NOW · HH:MM:SS"', async () => {
    stubApi()
    const svg = await open()
    const t = squash(svg.textContent)
    expect(t).toMatch(/sat 29 aug · 14 d ago/i)
    expect(t).toContain('NOW · 22:04:31')
  })

  it('before raw lines load: one tick at last_at and one at first_at per canary with hits (never empty)', async () => {
    stubApi(undefined, emptyTrace)
    const svg = await open()
    // SWEEP touched four canaries with hits > 0: two ticks each.
    expect(ticks(svg).length).toBe(SWEEP.canaries.filter((c) => c.hits > 0).length * 2)
  })

  it('one tick per hit from the raw-lines data when loaded', async () => {
    stubApi()
    const svg = await open()
    const hits = night.trace.canaries.flatMap((c) => c.hits).filter((h) => h.visitor === SWEEP.source_ip).length
    expect(ticks(svg).length).toBe(hits)
  })

  it('ticks are drawn in the kind colour', async () => {
    stubApi()
    const svg = await open()
    const fills = new Set(ticks(svg).map((t) => t.getAttribute('fill') ?? t.getAttribute('style') ?? t.getAttribute('class')))
    expect(fills.size).toBe(1)
    // The picked visitor is the first listed (SWEEP): its kind colour, exactly.
    expect([...fills]).toEqual(['var(--sweep)'])
  })

  it('a visitor seen only in the last minute still shows, clamped to the brink', async () => {
    const v: Visitor = { ...REPEAT, kind: 'touch', first_at: '2026-09-12T22:04:31Z', last_at: '2026-09-12T22:04:31Z', hits: 1, canaries: [{ id: 'canary-lan', hits: 1 }], still_arriving: true }
    stubApi({ visitors: [v], next_before: null }, emptyTrace)
    const svg = await open()
    const ts = ticks(svg)
    expect(ts.length).toBeGreaterThan(0)
    // Clamped: the tick is centred 0.8 inside the last 1.6 before the brink, so x is exactly brink - 2.4 (not merely at or before it).
    for (const t of ts) expect(Number(t.getAttribute('x'))).toBeCloseTo(brinkX(svg) - 2.4, 5)
  })

  it('a hit stamped after "now" is clamped, not drawn outside the picture', async () => {
    const v: Visitor = { ...REPEAT, last_at: '2026-09-12T22:30:00Z', first_at: '2026-09-12T22:30:00Z', hits: 1, canaries: [{ id: 'canary-lan', hits: 1 }] }
    stubApi({ visitors: [v], next_before: null }, emptyTrace)
    const svg = await open()
    const ts = ticks(svg)
    expect(ts.length).toBeGreaterThan(0)
    // Clamped: the tick is centred 0.8 inside the last 1.6 before the brink, so x is exactly brink - 2.4 (not merely at or before it).
    for (const t of ts) expect(Number(t.getAttribute('x'))).toBeCloseTo(brinkX(svg) - 2.4, 5)
  })

  it('range starting before enrolment: hatch and "the cage goes up · <ddd d mon>"', async () => {
    // Round-20 scene 2: 90 d range, cage enrolled 12 Aug.
    const canaries = night.canaries.canaries.map((c) => ({ ...c, enrolled_at: '2026-08-12T14:00:00Z' }))
    stubApi({ visitors: [{ ...REPEAT, first_at: '2026-08-12T14:02:00Z', last_at: '2026-08-18T05:37:00Z' }], next_before: null })
    const orig = globalThis.fetch as unknown as (u: string, i?: RequestInit) => Promise<unknown>
    vi.stubGlobal('fetch', (url: string, i?: RequestInit) => (url.startsWith('/api/canaries') ? Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ canaries }) }) : orig(url, i)))
    location.hash = '#/visitors'
    render(App)
    await waitFor(() => expect(entries().length).toBe(1))
    await fireEvent.click(screen.getByRole('button', { name: '90 d' }))
    await waitFor(() => expect(squash(document.body.textContent)).toMatch(/the cage goes up · wed 12 aug/i))
    const svg = screen.getByRole('main', { name: 'visitors' }).querySelector('svg')!
    expect(svg.querySelector('pattern')).toBeTruthy()
  })

  it('range starting after enrolment: no hatch, no "the cage goes up"', async () => {
    stubApi()
    const svg = await open()
    expect(squash(svg.textContent)).not.toMatch(/the cage goes up/i)
    expect(svg.querySelector('pattern')).toBeNull()
  })
  async function openEnrolled(enrolledAt: string) {
    const canaries = night.canaries.canaries.map((c) => ({ ...c, enrolled_at: enrolledAt }))
    stubApi()
    const orig = globalThis.fetch as unknown as (u: string, i?: RequestInit) => Promise<unknown>
    vi.stubGlobal('fetch', (url: string, i?: RequestInit) => (url.startsWith('/api/canaries') ? Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ canaries }) }) : orig(url, i)))
    return open()
  }
  const hatchRect = (svg: SVGSVGElement) => svg.querySelector('rect[fill="url(#vhatch)"]')

  it('a canary enrolled before the range starts: no hatch, no "the cage goes up"', async () => {
    const svg = await openEnrolled('2026-08-01T00:00:00Z') // range is 14 d back from 12 Sep
    expect(squash(svg.textContent)).not.toMatch(/the cage goes up/i)
    expect(svg.querySelector('pattern')).toBeNull()
    expect(hatchRect(svg)).toBeNull()
  })

  it('a canary enrolled inside the range: hatch from the left edge up to that point', async () => {
    const svg = await openEnrolled('2026-09-05T22:04:31Z') // exactly 7 d before now: half of 14 d
    expect(squash(svg.textContent)).toMatch(/the cage goes up · sat 5 sep/i)
    const rect = hatchRect(svg)!
    expect(rect).toBeTruthy()
    expect(Number(rect.getAttribute('x'))).toBe(0)
    expect(Number(rect.getAttribute('width'))).toBeCloseTo(brinkX(svg) / 2, 0)
  })
})
