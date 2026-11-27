// The door's motion in the app (issue #261, sections 7 and 8): entering
// waits for the dashboard's first fetch (or 1.5 s), then opens; the door
// is removed 810 ms after it starts to open; signing out puts the door
// back at once and forgets the dashboard 560 ms later. The cage is a fake
// (door/testkit.ts) and time is fake: nothing here waits for real.
import { fireEvent, render, screen } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import quiet from './dev/fixtures/quiet.json'
import { onSignedOut } from './lib/api'
import {
  FAKE_TIMERS,
  accountReply,
  advance,
  cageCalls,
  cageSettings,
  deferred,
  jsonReply,
  resetCages,
  session,
  settle,
  stubBrowser,
  stubMotion,
  stubServer,
  until,
} from './door/testkit'

vi.mock('./door/bars', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./door/bars')>()),
  startBars: (await import('./door/testkit')).fakeStartBars,
}))

class FakeEventSource {
  onmessage: unknown = null
  constructor(public url: string) {}
  close() {}
}

beforeEach(() => {
  resetCages()
  vi.useFakeTimers(FAKE_TIMERS)
  stubMotion()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

const signedIn = () => session({ authenticated: true, username: 'ana', role: 'admin' })
const isDashboard = (path: string) => !path.startsWith('/api/auth/')
const type = (el: HTMLElement, value: string) => fireEvent.input(el, { target: { value } })
const door = () => document.querySelector('.door')
const leaving = () => door()?.classList.contains('leaving') ?? false
const dashboardShown = () => document.querySelector('.hero') !== null && document.querySelector('.tile') !== null

/** The dashboard's reads, answered by `answer` (a function so each read
 * gets a fresh Response). */
function dashboard(answer: (body: unknown) => Response | Promise<Response> = (b) => jsonReply(b)) {
  return {
    'GET /api/canaries': () => answer(quiet.canaries),
    'GET /api/visitors': () => answer(quiet.visitors),
    'GET /api/trace': () => answer(quiet.trace),
    'GET /api/history': () => answer({ range: '14d', since: quiet.trace.now, until: quiet.trace.now, periods: [], summary: [] }),
    'GET /api/mail': () => answer({ configured: false, last_sent_at: null, failing_since: null, last_error: null, pending: 0, suppressed: 0 }),
  }
}
/** Every dashboard read waits for the gate, then answers with data. */
const gatedData = (gate: { promise: Promise<void> }) => dashboard((b) => gate.promise.then(() => jsonReply(b)))
/** Every dashboard read waits for the gate, then fails with a 500. */
const gatedError = (gate: { promise: Promise<void> }) => dashboard(() => gate.promise.then(() => new Response('', { status: 500 })))

async function toDoor() {
  render(App)
  await until(() => screen.queryByPlaceholderText('account'))
}
async function signIn() {
  await type(screen.getByPlaceholderText('account'), 'ana')
  await type(screen.getByPlaceholderText('password'), 'hunter2hunter2')
  await fireEvent.click(screen.getByRole('button', { name: 'Enter' }))
  await settle()
}
const signInRoutes = () => ({
  'GET /api/auth/session': [jsonReply(session()), jsonReply(signedIn())],
  'POST /api/auth/login': accountReply(),
})
const opened = () => cageCalls('to').filter((a) => (a[0] as { open?: number }).open === 1)

describe('entering (section 7)', () => {
  it('starts the first fetch at once, and keeps the door shut, not leaving, while it is unanswered', async () => {
    const gate = deferred<void>()
    const server = stubServer({ ...signInRoutes(), ...gatedData(gate) })
    await toDoor()
    expect(server.calls.filter((c) => isDashboard(c.path))).toEqual([])
    await signIn()
    expect(server.calls.some((c) => isDashboard(c.path))).toBe(true)
    expect(door()).not.toBeNull()
    expect(leaving()).toBe(false)
    await advance(1000)
    expect(door()).not.toBeNull()
    expect(leaving()).toBe(false)
    expect(opened()).toHaveLength(0)
    // the beads are still climbing: the cage has been asked, not told to rest
    expect(cageCalls('ask')).toHaveLength(1)
    expect(cageCalls('rest')).toHaveLength(0)
    expect(cageCalls('shock')).toHaveLength(0)
  })

  it.each([
    ['data', gatedData],
    ['an error', gatedError],
  ])('once the first fetch settles with %s the door is leaving, and is removed 810 ms later, not before', async (_n, routes) => {
    const gate = deferred<void>()
    stubServer({ ...signInRoutes(), ...routes(gate) })
    await toDoor()
    await signIn()
    await advance(700)
    expect(leaving()).toBe(false)
    gate.resolve()
    await settle()
    expect(leaving()).toBe(true)
    expect(opened().length).toBeGreaterThan(0)
    await advance(809)
    expect(door()).not.toBeNull()
    expect(leaving()).toBe(true)
    await advance(1)
    expect(door()).toBeNull()
  })

  it('a first fetch that settles at once opens the door at once, without waiting the 1.5 s', async () => {
    stubServer({ ...signInRoutes(), ...dashboard() })
    await toDoor()
    await signIn()
    expect(leaving()).toBe(true)
    await advance(809)
    expect(door()).not.toBeNull()
    await advance(1)
    expect(door()).toBeNull()
    expect(screen.getByRole('button', { name: 'ana (admin)' })).toBeTruthy()
  })

  it('a first fetch that never settles: the door is leaving 1.5 s after sign-in succeeded, and gone 810 ms after that', async () => {
    const gate = deferred<void>()
    stubServer({ ...signInRoutes(), ...gatedData(gate) })
    await toDoor()
    await signIn()
    await advance(1499)
    expect(leaving()).toBe(false)
    expect(opened()).toHaveLength(0)
    await advance(1)
    expect(leaving()).toBe(true)
    expect(opened().length).toBeGreaterThan(0)
    await advance(809)
    expect(door()).not.toBeNull()
    await advance(1)
    expect(door()).toBeNull()
  })

  it('the door is removed on a timer, not when the cage says it has finished: a cage that never finishes still loses it', async () => {
    cageSettings.toNever = true
    stubServer({ ...signInRoutes(), ...dashboard() })
    await toDoor()
    await signIn()
    expect(leaving()).toBe(true)
    await advance(810)
    expect(door()).toBeNull()
  })

  it('when still: the door is removed as soon as sign-in succeeds, and the cage is left alone', async () => {
    stubBrowser()
    const gate = deferred<void>()
    stubServer({ ...signInRoutes(), ...gatedData(gate) })
    await toDoor()
    await signIn()
    expect(door()).toBeNull()
    expect(screen.getByRole('button', { name: 'ana (admin)' })).toBeTruthy()
    expect(cageCalls('ask')).toHaveLength(0)
    expect(cageCalls('rest')).toHaveLength(0)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(opened()).toHaveLength(0)
  })

})

describe('signing out (section 8)', () => {
  async function toDashboard(logout: () => Response | Promise<Response> = () => jsonReply({})) {
    const server = stubServer({
      'GET /api/auth/session': [jsonReply(signedIn()), jsonReply(session())],
      'POST /api/auth/logout': logout,
      ...dashboard(),
    })
    render(App)
    await until(() => screen.queryByRole('button', { name: 'ana (admin)' }))
    await until(dashboardShown)
    return server
  }
  async function signOut() {
    await fireEvent.click(screen.getByRole('button', { name: 'ana (admin)' }))
    await until(() => screen.queryByRole('menuitem', { name: 'Sign out' }))
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Sign out' }))
    await settle()
  }

  it('there is no door while the dashboard is up', async () => {
    await toDashboard()
    expect(door()).toBeNull()
  })

  it('puts the door back at once, not leaving, and sends the request at once', async () => {
    const server = await toDashboard()
    await signOut()
    expect(server.to('POST', '/api/auth/logout')).toHaveLength(1)
    expect(door()).not.toBeNull()
    expect(leaving()).toBe(false)
  })

  it('keeps the dashboard in the page until 560 ms have passed, then forgets it', async () => {
    await toDashboard()
    await signOut()
    expect(dashboardShown()).toBe(true)
    await advance(300)
    expect(dashboardShown()).toBe(true)
    await advance(259)
    expect(dashboardShown()).toBe(true)
    await advance(1)
    expect(document.querySelector('.hero')).toBeNull()
    expect(document.querySelector('.tile')).toBeNull()
    expect(door()).not.toBeNull()
    expect(screen.getByPlaceholderText('account')).toBeTruthy()
  })

  it('forgets the dashboard on a timer, not when the cage says it has finished', async () => {
    cageSettings.toNever = true
    await toDashboard()
    await signOut()
    expect(dashboardShown()).toBe(true)
    await advance(560)
    expect(document.querySelector('.hero')).toBeNull()
  })

  it('when still: the dashboard is forgotten at once, the door is there, and the cage is left alone', async () => {
    stubBrowser()
    const server = await toDashboard()
    await signOut()
    expect(server.to('POST', '/api/auth/logout')).toHaveLength(1)
    expect(document.querySelector('.hero')).toBeNull()
    expect(document.querySelector('.tile')).toBeNull()
    expect(door()).not.toBeNull()
    expect(screen.getByPlaceholderText('account')).toBeTruthy()
    expect(cageCalls('ask')).toHaveLength(0)
    expect(cageCalls('rest')).toHaveLength(0)
    expect(cageCalls('shock')).toHaveLength(0)
  })

  it('a sign-out the server fails keeps the dashboard and puts no door back', async () => {
    await toDashboard(() => new Response('', { status: 500 }))
    await signOut()
    expect(door()).toBeNull()
    await advance(2000)
    expect(door()).toBeNull()
    expect(dashboardShown()).toBe(true)
    expect(screen.getByRole('alert').textContent).toContain('Could not sign out. Try again.')
  })

  it('signing in again after signing out opens onto a fresh dashboard', async () => {
    const server = stubServer({
      'GET /api/auth/session': [jsonReply(signedIn()), jsonReply(signedIn())],
      'POST /api/auth/logout': jsonReply({}),
      'POST /api/auth/login': accountReply(),
      ...dashboard(),
    })
    render(App)
    await until(() => screen.queryByRole('button', { name: 'ana (admin)' }))
    await signOut()
    await advance(600)
    expect(screen.getByPlaceholderText('account')).toBeTruthy()
    const before = server.calls.filter((c) => isDashboard(c.path)).length
    await signIn()
    expect(server.calls.filter((c) => isDashboard(c.path)).length).toBeGreaterThan(before)
    expect(leaving()).toBe(true)
    await advance(810)
    expect(door()).toBeNull()
    expect(dashboardShown()).toBe(true)
  })
})

describe('the door opening onto the dashboard (W-S2, with the new timing)', () => {
  it('signing in then signing out while the door is still leaving shows the sign-in form again, and the old removal does not cut it short', async () => {
    stubServer({
      'GET /api/auth/session': [jsonReply(session()), jsonReply(signedIn()), jsonReply(session())],
      'POST /api/auth/login': accountReply(),
      'POST /api/auth/logout': jsonReply({}),
      ...dashboard(),
    })
    await toDoor()
    await signIn()
    expect(leaving()).toBe(true)
    await fireEvent.click(screen.getByRole('button', { name: 'ana (admin)' }))
    await until(() => screen.queryByRole('menuitem', { name: 'Sign out' }))
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Sign out' }))
    await settle()
    expect(door()).not.toBeNull()
    expect(leaving()).toBe(false)
    await advance(2000)
    expect(door()).not.toBeNull()
    expect(screen.getByPlaceholderText('account')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Enter' })).toBeTruthy()
  })
})

describe('expiring while the dashboard is up (section 8)', () => {
  it('puts the door back at once and forgets the dashboard only when the close has finished', async () => {
    let n = 0
    stubServer({
      'GET /api/auth/session': [jsonReply(signedIn()), jsonReply(session({ resumable: true }))],
      ...dashboard(),
      'GET /api/trace': () => (n++ === 0 ? jsonReply(quiet.trace) : new Response('', { status: 401 })),
    })
    render(App)
    await until(() => screen.queryByRole('button', { name: 'ana (admin)' }))
    await until(dashboardShown)
    await fireEvent.click(screen.getByRole('button', { name: '24 h' }))
    await until(() => door())
    await settle()
    expect(door()).not.toBeNull()
    expect(leaving()).toBe(false)
    expect(dashboardShown()).toBe(true)
    await advance(559)
    expect(dashboardShown()).toBe(true)
    await advance(1)
    // Nothing of the session that expired stays in the page behind the door.
    expect(dashboardShown()).toBe(false)
    await advance(3000)
    expect(dashboardShown()).toBe(false)
    expect(door()).not.toBeNull()
  })
})
