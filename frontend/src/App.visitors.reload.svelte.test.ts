// #235: the load effect in App.svelte. (A) a refresh queued behind a read in flight must not run once the operator
// has moved to another page, and a reply for the old page must not replace the new page; (B) leaving the visitors
// page or changing its range after "older" is one load, not two; (C) a new sign-in does not inherit the last
// session's grown window or its total. Every fetch is a controllable promise: no waits on the clock.
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import { accountReply, deferred, jsonReply, session, stubBrowser } from './door/testkit'
import night from './dev/fixtures/night.json'
import quiet from './dev/fixtures/canary-quiet.json'
import { entries, squash, SWEEP, type VisitorsReply } from './visitorsKit'
import type { Visitor } from './lib/types'

const mk = (i: number): Visitor => ({ ...SWEEP, source_ip: `198.51.100.${i}`, still_arriving: false, kind: 'repeat', last_at: `2026-09-12T${String(20 - i).padStart(2, '0')}:00:00Z` })
const rows = Array.from({ length: 6 }, (_, i) => mk(10 + i))
/** The server's model of /api/visitors: default page 3, else `limit`. */
function serve(u: URL): VisitorsReply {
  const limit = Number(u.searchParams.get('limit')) || 3
  return { visitors: rows.slice(0, limit), total: rows.length, next_cursor: limit < rows.length ? String(limit) : null }
}

const admin = (name: string) => session({ authenticated: true, username: name, role: 'admin', hasTOTP: true, passkeys: { count: 0, status: 'ready' } })
const page = (id: string) => {
  const p = structuredClone(quiet.canary['canary-iot']) as { canary: { id: string; name: string }; facts: { kind: string } }
  p.facts.kind = 'scanner' // only a scanner's page draws the runs list
  p.canary.id = id
  p.canary.name = id
  return p
}
const historyFor = (canary: string | null) => {
  const h = structuredClone(quiet.history) as { periods: Record<string, unknown>[] }
  if (canary) h.periods = h.periods.map((p) => ({ ...p, canary_id: canary, canary_name: canary }))
  // The fleet's history (no canary asked for) holds a period of canary B's own that B's thread does not have.
  else h.periods.push({ ...h.periods[0], canary_id: 'canary-b', canary_name: 'canary-b', started_at: '2026-09-02T10:00:00Z', ended_at: '2026-09-02T10:30:00Z' })
  return h
}

interface Held {
  url: string
  /** Answer it: with `body`, else with the page the route gives by default. */
  release: (body?: unknown) => void
}
/** The fetch stub. Every request is recorded; `hold` keeps the next matching requests unanswered until released. */
function world() {
  const urls: string[] = []
  const gates: { re: RegExp; left: number; out: Held[] }[] = []
  let who: string | null = 'avery'
  const refuse: { re: RegExp; status: number; left: number }[] = []
  let sessionGate: ReturnType<typeof deferred<Response>>[] | null = null
  const body = (url: string): unknown => {
    const u = new URL(url, 'http://x')
    const run = /^\/api\/canaries\/([^/?]+)\/runs/.exec(url)
    if (run) return { runs: [], next_cursor: null }
    const one = /^\/api\/canaries\/([^/?]+)(\?|$)/.exec(url)
    if (one) return page(decodeURIComponent(one[1]))
    if (url.startsWith('/api/canaries')) return night.canaries
    if (url.startsWith('/api/visitors')) return serve(u)
    if (url.startsWith('/api/trace')) return night.trace
    if (url.startsWith('/api/history')) return historyFor(u.searchParams.get('canary'))
    return night.mail
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const method = (init?.method ?? 'GET').toUpperCase()
      if (url === '/api/auth/session') {
        if (sessionGate) {
          const d = deferred<Response>()
          sessionGate.push(d)
          return d.promise
        }
        return Promise.resolve(jsonReply(who ? admin(who) : session()))
      }
      if (method === 'POST' && url === '/api/auth/logout') {
        who = null
        return Promise.resolve(jsonReply({}))
      }
      if (method === 'POST' && url === '/api/auth/login') {
        who = 'bea'
        return Promise.resolve(accountReply('bea', 'admin'))
      }
      urls.push(url)
      const bad = refuse.find((r) => r.left > 0 && r.re.test(url))
      if (bad) {
        bad.left--
        return Promise.resolve(new Response('no', { status: bad.status }))
      }
      const gate = gates.find((g) => g.left > 0 && g.re.test(url))
      if (gate) {
        gate.left--
        const d = deferred<Response>()
        gate.out.push({ url, release: (b) => d.resolve(jsonReply(b ?? body(url))) })
        return d.promise
      }
      return Promise.resolve(jsonReply(body(url)))
    }),
  )
  return {
    urls,
    hold(re: RegExp, times = 1) {
      const out: Held[] = []
      gates.push({ re, left: times, out })
      return out
    },
    /** The next `times` matching reads are refused with `status`. */
    refuse: (re: RegExp, status: number, times = 1) => void refuse.push({ re, status, left: times }),
    /** Session reads stay open from now on; the returned list is what is waiting, answered with the session. */
    holdSession() {
      const out: ReturnType<typeof deferred<Response>>[] = (sessionGate = [])
      return { out, answer: () => { sessionGate = null; out.forEach((d) => d.resolve(jsonReply(admin('avery')))) } }
    },
    count: (re: RegExp, from = 0) => urls.slice(from).filter((u) => re.test(u)).length,
    visitorLimits: (from = 0) => urls.slice(from).filter((u) => u.startsWith('/api/visitors')).map((u) => new URL(u, 'http://x').searchParams.get('limit')),
  }
}

const settle = async () => {
  for (let i = 0; i < 6; i++) await new Promise((r) => setTimeout(r, 0))
}
const go = (hash: string) => {
  location.hash = hash
  window.dispatchEvent(new HashChangeEvent('hashchange'))
}
const hero = () => document.querySelector('.hero')?.textContent ?? ''
const mainText = () => squash(document.querySelector('main')?.textContent)
function stream() {
  const h: { fire?: () => void } = {}
  vi.stubGlobal('EventSource', class { set onmessage(f: () => void) { h.fire = f } close() {} })
  return h
}

beforeEach(() => {
  stubBrowser()
  localStorage.clear()
})
afterEach(() => {
  cleanup()
  location.hash = ''
  vi.unstubAllGlobals()
})

const A_READS = /^\/api\/(canaries\/canary-a(\?|\/|$)|history\?.*canary=canary-a)/
const TRACE = /^\/api\/trace/

describe('A: a refresh queued behind a read does not outlive its page (#235)', () => {
  it('the read queued on canary A is not run after the move to canary B; B stays on screen', async () => {
    const w = world()
    const ev = stream()
    location.hash = '#/canaries/canary-a'
    render(App)
    await waitFor(() => expect(hero()).toContain('canary-a'))
    await settle()
    const held = w.hold(TRACE) // the next read on A stays in flight
    ev.fire?.()
    await waitFor(() => expect(held).toHaveLength(1))
    ev.fire?.() // queued behind it
    go('#/canaries/canary-b')
    await waitFor(() => expect(hero()).toContain('canary-b'))
    await settle()
    const mark = w.urls.length
    const historyB = mainText()
    held[0].release()
    await settle()
    expect(w.urls.slice(mark).filter((u) => A_READS.test(u))).toEqual([])
    expect(hero()).toContain('canary-b')
    expect(mainText()).toBe(historyB)
  })

  it('control: the read queued on an unchanged page runs exactly once', async () => {
    const w = world()
    const ev = stream()
    location.hash = '#/canaries/canary-a'
    render(App)
    await waitFor(() => expect(hero()).toContain('canary-a'))
    await settle()
    const n0 = w.count(/^\/api\/canaries\/canary-a\?/)
    const held = w.hold(TRACE)
    ev.fire?.()
    await waitFor(() => expect(held).toHaveLength(1))
    ev.fire?.()
    ev.fire?.() // two asks while in flight are one queued read
    held[0].release()
    await settle()
    expect(w.count(/^\/api\/canaries\/canary-a\?/)).toBe(n0 + 2)
  })

  it.each([
    ['page data', /^\/api\/canaries\/canary-a\?/, () => page('canary-a')],
    ['runs', /^\/api\/canaries\/canary-a\/runs/, () => ({ runs: [{ trigger: 'manual', issued_at: '2026-09-05T20:00:00Z', ended_at: '2026-09-05T20:01:00Z', verdict: 'fail', last_stage: 'running', reason: 'late-reply-from-canary-a' }], next_cursor: null })],
    ['history', /^\/api\/history\?.*canary=canary-a/, () => historyFor('canary-a')],
  ])('a reply for canary A already in flight when the operator moved does not replace B\'s %s', async (_n, re, late) => {
    const w = world()
    const ev = stream()
    location.hash = '#/canaries/canary-a'
    render(App)
    await waitFor(() => expect(hero()).toContain('canary-a'))
    await settle()
    const held = w.hold(re)
    ev.fire?.() // a read on A, with this one reply still out
    await waitFor(() => expect(held).toHaveLength(1))
    go('#/canaries/canary-b')
    await waitFor(() => expect(hero()).toContain('canary-b'))
    await settle()
    const before = mainText()
    held[0].release(late())
    await settle()
    expect(hero()).toContain('canary-b')
    expect(document.body.textContent).not.toContain('canary-a')
    expect(mainText()).toBe(before)
  })
})

describe('B: moving after "older" is one load (#235)', () => {
  async function olderOnVisitors() {
    const w = world()
    location.hash = '#/visitors'
    render(App)
    await waitFor(() => expect(entries()).toHaveLength(3))
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(6))
    await settle()
    return w
  }

  it('leaving for another page asks /api/visitors and /api/trace once each', async () => {
    const w = await olderOnVisitors()
    const mark = w.urls.length
    go('#/')
    await screen.findByRole('main', { name: 'the cage' })
    await settle()
    expect({ visitors: w.count(/^\/api\/visitors/, mark), trace: w.count(TRACE, mark) }).toEqual({ visitors: 1, trace: 1 })
  })

  it('changing the range asks /api/visitors and /api/trace once each', async () => {
    const w = await olderOnVisitors()
    const mark = w.urls.length
    await fireEvent.click(screen.getByRole('button', { name: '24 h' }))
    await waitFor(() => expect(w.count(/^\/api\/visitors/, mark)).toBeGreaterThan(0))
    await settle()
    expect({ visitors: w.count(/^\/api\/visitors/, mark), trace: w.count(TRACE, mark) }).toEqual({ visitors: 1, trace: 1 })
  })

  it('control: "older" asks for the larger window, and coming back starts with the default window', async () => {
    const w = await olderOnVisitors()
    expect(w.visitorLimits().at(-1)).toBe('103')
    go('#/')
    await screen.findByRole('main', { name: 'the cage' })
    await settle()
    const mark = w.urls.length
    go('#/visitors')
    await waitFor(() => expect(w.count(/^\/api\/visitors/, mark)).toBeGreaterThan(0))
    await settle()
    expect(w.visitorLimits(mark)[0]).toBeNull()
    expect(entries()).toHaveLength(3)
  })
})

describe('C: the door comes back and somebody signs in again (#235)', () => {
  async function signedOutAndBackIn() {
    const w = world()
    location.hash = '#/visitors'
    render(App)
    await waitFor(() => expect(entries()).toHaveLength(3))
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(6))
    await settle()
    await fireEvent.click(await screen.findByRole('button', { name: 'avery (admin)' }))
    await fireEvent.click(await screen.findByRole('menuitem', { name: 'Sign out' }))
    await screen.findByPlaceholderText('account')
    const mark = w.urls.length
    const held = w.hold(/^\/api\/visitors/) // the new session's first visitors read stays out
    await fireEvent.input(screen.getByPlaceholderText('account'), { target: { value: 'bea' } })
    await fireEvent.input(screen.getByPlaceholderText('password'), { target: { value: 'fake-bea-password-1' } })
    await fireEvent.click(screen.getByRole('button', { name: 'Enter' }))
    await waitFor(() => expect(held).toHaveLength(1))
    await settle()
    return { w, held, mark }
  }

  it('the new session\'s first visitors request does not carry the previous session\'s window', async () => {
    const { w, mark } = await signedOutAndBackIn()
    expect(w.visitorLimits(mark)[0]).toBeNull()
  })

  it('the previous session\'s total is not shown before the new session\'s first reply', async () => {
    await signedOutAndBackIn()
    expect(document.body.textContent).not.toMatch(/\b6 addresses/)
  })
})

describe('D: the page does not wear the last page\'s data while its own is out (#235)', () => {
  const waiting = () => document.querySelector('.state-line')?.textContent ?? ''
  const A_HISTORY = 'silent 11 min'

  it('moving from canary A to canary B: nothing of A is on screen until B\'s page lands, only the waiting line', async () => {
    const w = world()
    location.hash = '#/canaries/canary-a'
    render(App)
    await waitFor(() => expect(hero()).toContain('canary-a'))
    await settle()
    const heldPage = w.hold(/^\/api\/canaries\/canary-b(\?|$)/)
    const heldHistory = w.hold(/^\/api\/history\?.*canary=canary-b/)
    const heldRuns = w.hold(/^\/api\/canaries\/canary-b\/runs/)
    go('#/canaries/canary-b')
    await waitFor(() => expect(heldPage).toHaveLength(1))
    await settle()
    expect(document.body.textContent).not.toContain('canary-a')
    expect(document.body.textContent).not.toContain(A_HISTORY)
    expect(document.querySelector('.hero')).toBeNull()
    expect(waiting()).toMatch(/listening\s+for/)
    heldHistory.forEach((h) => h.release())
    heldRuns.forEach((h) => h.release())
    heldPage[0].release()
    await waitFor(() => expect(hero()).toContain('canary-b'))
  })

  it('moving from the cage to a canary: the fleet\'s history is not drawn as that canary\'s while its own is out', async () => {
    const w = world()
    location.hash = '#/'
    render(App)
    await screen.findByRole('main', { name: 'the cage' })
    await settle()
    const heldHistory = w.hold(/^\/api\/history\?.*canary=canary-b/)
    go('#/canaries/canary-b')
    await waitFor(() => expect(hero()).toContain('canary-b'))
    await waitFor(() => expect(heldHistory).toHaveLength(1))
    await settle()
    expect(mainText()).not.toContain('wed 2 sep') // the fleet's period for B, not in B's own thread
    heldHistory[0].release()
    await settle()
    expect(hero()).toContain('canary-b')
  })

  it('control: a background refresh on an unchanged page keeps its content on screen while it runs', async () => {
    const w = world()
    const ev = stream()
    location.hash = '#/canaries/canary-a'
    render(App)
    await waitFor(() => expect(hero()).toContain('canary-a'))
    await settle()
    const held = w.hold(/^\/api\/canaries\/canary-a(\?|$)/)
    ev.fire?.()
    await waitFor(() => expect(held).toHaveLength(1))
    await settle()
    expect(hero()).toContain('canary-a')
    expect(document.querySelector('.state-line')).toBeNull()
    held[0].release()
    await settle()
    expect(hero()).toContain('canary-a')
  })

  it('control: runs for the page on screen are drawn (so the runs test above can see a stray reply)', async () => {
    const w = world()
    const ev = stream()
    location.hash = '#/canaries/canary-a'
    render(App)
    await waitFor(() => expect(hero()).toContain('canary-a'))
    await settle()
    const held = w.hold(/^\/api\/canaries\/canary-a\/runs/)
    ev.fire?.()
    await waitFor(() => expect(held).toHaveLength(1))
    held[0].release({ runs: [{ trigger: 'manual', issued_at: '2026-09-05T20:00:00Z', ended_at: '2026-09-05T20:01:00Z', verdict: 'fail', last_stage: 'running', reason: 'late-reply-from-canary-a' }], next_cursor: null })
    await waitFor(() => expect(document.body.textContent).toContain('late-reply-from-canary-a'))
  })
})

describe('E: "older" after a failed load, and a move while the session is re-checked (#235)', () => {
  const older = () => screen.getByRole('button', { name: /older ▸/ })
  const big = /^\/api\/visitors\?.*limit=103/

  it('"older" pressed again after its load failed asks at once for the same window', async () => {
    const w = world()
    location.hash = '#/visitors'
    render(App)
    await waitFor(() => expect(entries()).toHaveLength(3))
    w.refuse(big, 500)
    await fireEvent.click(older())
    await waitFor(() => expect(w.count(big)).toBe(1))
    await settle()
    await fireEvent.click(older())
    await settle()
    expect(w.count(big)).toBe(2)
  })

  it('control: a double press while the first load is in flight sends at most one queued read more', async () => {
    const w = world()
    location.hash = '#/visitors'
    render(App)
    await waitFor(() => expect(entries()).toHaveLength(3))
    const held = w.hold(big)
    await fireEvent.click(older())
    await waitFor(() => expect(held).toHaveLength(1))
    await fireEvent.click(older())
    await fireEvent.click(older())
    held[0].release()
    await settle()
    expect(w.count(big)).toBeGreaterThanOrEqual(1)
    expect(w.count(big)).toBeLessThanOrEqual(2)
    await waitFor(() => expect(entries()).toHaveLength(6))
  })

  it('while the session is re-checked, a move from A to B shows nothing of A, and a late answer for A is not drawn', async () => {
    const w = world()
    const ev = stream()
    location.hash = '#/canaries/canary-a'
    render(App)
    await waitFor(() => expect(hero()).toContain('canary-a'))
    await settle()
    const session_ = w.holdSession()
    const heldPage = w.hold(/^\/api\/canaries\/canary-a(\?|$)/)
    w.refuse(TRACE, 401)
    ev.fire?.() // a read on A; its trace is refused, so the session is checked again
    await waitFor(() => expect(session_.out).toHaveLength(1))
    await waitFor(() => expect(heldPage).toHaveLength(1))
    go('#/canaries/canary-b')
    await settle()
    expect(document.body.textContent).not.toContain('canary-a')
    heldPage[0].release(page('canary-a')) // a late answer for A
    await settle()
    expect(document.body.textContent).not.toContain('canary-a')
    session_.answer()
    await waitFor(() => expect(hero()).toContain('canary-b'))
  })
})
