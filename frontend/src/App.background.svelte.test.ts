// Issue #190 (gauntlet v0.4.7, Gate.ProtectBackground): the dashboard's own
// background requests carry the request header `X-Birdcage-Background: 1`, so
// the server counts them as no activity; anything a person causes does not.
//
// Marked: the 30 s poll of every dashboard route it refreshes, and the
// refresh a pushed stream event triggers (the stream is the dashboard's own
// re-check; an EventSource cannot set headers, so its refresh reads are the
// requests that carry the mark).
// Not marked: the first load, a range change, and the one refresh on
// returning to the tab (a person looked at the page).
// A 401 on a marked poll shows the timed-out state, as any 401 does.
import { fireEvent, render, screen } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import quiet from './dev/fixtures/quiet.json'
import { onSignedOut } from './lib/api'
import { jsonReply, session, stubBrowser, stubServer } from './door/testkit'

const MARK = 'x-birdcage-background' // stubServer lower-cases header names
const POLL_MS = 30_000

class FakeEventSource {
  static instances: FakeEventSource[] = []
  onmessage: ((ev: { data: string }) => void) | null = null
  closed = false
  constructor(public url: string) {
    FakeEventSource.instances.push(this)
  }
  close() {
    this.closed = true
  }
}

const signedIn = () => session({ authenticated: true, username: 'ana', role: 'admin' })

function dashboard(extra: Record<string, unknown> = {}) {
  return {
    'GET /api/canaries': jsonReply(quiet.canaries),
    'GET /api/visitors': jsonReply(quiet.visitors),
    'GET /api/trace': jsonReply(quiet.trace),
    'GET /api/history': jsonReply({ range: '14d', since: quiet.trace.now, until: quiet.trace.now, periods: [], summary: [] }),
    'GET /api/mail': jsonReply({ configured: false, last_sent_at: null, failing_since: null, last_error: null, pending: 0, suppressed: 0 }),
    ...extra,
  }
}

let visibility: 'visible' | 'hidden' = 'visible'

beforeEach(() => {
  visibility = 'visible'
  FakeEventSource.instances = []
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers()
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => visibility })
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
  onSignedOut(() => {})
  delete (document as unknown as Record<string, unknown>).visibilityState
})

type Server = ReturnType<typeof stubServer>
const dashCalls = (s: Server) => s.calls.filter((c) => !c.path.startsWith('/api/auth/'))
const isMarked = (c: { headers: Record<string, string> }) => c.headers[MARK] === '1'
const settle = () => vi.advanceTimersByTimeAsync(0)

async function mount(routes: Record<string, unknown> = dashboard()) {
  const server = stubServer({ 'GET /api/auth/session': jsonReply(signedIn()), ...routes } as never)
  render(App)
  await settle()
  return server
}

describe('background requests carry the mark (#190)', () => {
  it('the first load is not marked', async () => {
    const server = await mount()
    const first = dashCalls(server)
    expect(first.length).toBeGreaterThan(0)
    expect(first.filter(isMarked).map((c) => c.path)).toEqual([])
  })

  it('every read of the 30 s poll is marked', async () => {
    const server = await mount()
    const before = dashCalls(server).length
    await vi.advanceTimersByTimeAsync(POLL_MS)
    const polled = dashCalls(server).slice(before)
    // All five routes the page refreshes are polled again, each marked.
    for (const route of ['/api/canaries', '/api/visitors', '/api/trace', '/api/history', '/api/mail']) {
      expect(polled.some((c) => c.path.startsWith(route)), `${route} polled`).toBe(true)
    }
    expect(polled.filter((c) => !isMarked(c)).map((c) => c.path)).toEqual([])
    // And the next tick too.
    const mid = dashCalls(server).length
    await vi.advanceTimersByTimeAsync(POLL_MS)
    const again = dashCalls(server).slice(mid)
    expect(again.length).toBeGreaterThan(0)
    expect(again.filter((c) => !isMarked(c)).map((c) => c.path)).toEqual([])
  })

  it('the refresh a pushed stream event triggers is marked', async () => {
    const server = await mount()
    const before = dashCalls(server).length
    const stream = FakeEventSource.instances.find((s) => !s.closed)!
    stream.onmessage?.({ data: '' })
    await settle()
    const pushed = dashCalls(server).slice(before)
    expect(pushed.length).toBeGreaterThan(0)
    expect(pushed.filter((c) => !isMarked(c)).map((c) => c.path)).toEqual([])
  })

  it('a range change is not marked, and the poll after it is again', async () => {
    const server = await mount()
    const before = dashCalls(server).length
    await fireEvent.click(screen.getByRole('button', { name: '24 h' }))
    await settle()
    const changed = dashCalls(server).slice(before)
    expect(changed.length).toBeGreaterThan(0)
    expect(changed.filter(isMarked).map((c) => c.path)).toEqual([])

    const mid = dashCalls(server).length
    await vi.advanceTimersByTimeAsync(POLL_MS)
    const polled = dashCalls(server).slice(mid)
    expect(polled.length).toBeGreaterThan(0)
    expect(polled.filter((c) => !isMarked(c)).map((c) => c.path)).toEqual([])
  })

  it('the one refresh on returning to the tab is not marked; the next poll is', async () => {
    const server = await mount()
    visibility = 'hidden'
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(POLL_MS * 3)
    const before = dashCalls(server).length
    visibility = 'visible'
    document.dispatchEvent(new Event('visibilitychange'))
    await settle()
    const shown = dashCalls(server).slice(before)
    expect(shown.length).toBeGreaterThan(0)
    expect(shown.filter(isMarked).map((c) => c.path)).toEqual([])

    const mid = dashCalls(server).length
    await vi.advanceTimersByTimeAsync(POLL_MS)
    const polled = dashCalls(server).slice(mid)
    expect(polled.length).toBeGreaterThan(0)
    expect(polled.filter((c) => !isMarked(c)).map((c) => c.path)).toEqual([])
  })

  it('a 401 on a marked poll shows the timed-out state', async () => {
    const server = stubServer({
      'GET /api/auth/session': [jsonReply(signedIn()), jsonReply(session({ resumable: true }))],
      ...dashboard({
        // The server has timed the session out: it answers 401 to the marked
        // poll, and to nothing before it.
        'GET /api/trace': (c: { headers: Record<string, string> }) =>
          isMarked(c) ? new Response('', { status: 401 }) : jsonReply(quiet.trace),
      }),
    } as never)
    render(App)
    await settle()
    expect(screen.queryByRole('heading', { name: 'Session expired' })).toBeNull()
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await settle()
    expect(server.calls.some((c) => c.path.startsWith('/api/trace') && isMarked(c))).toBe(true)
    expect(await screen.findByRole('heading', { name: 'Session expired' })).toBeTruthy()
  })
})
