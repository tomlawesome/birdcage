// Shared helpers for the door tests: a SessionState fixture, a fetch
// stub that records what was sent, and problem-document replies.
import { vi, type Mock } from 'vitest'
import type { SessionState } from '../lib/auth'

export function session(over: Record<string, unknown> = {}): SessionState {
  return {
    setupRequired: false,
    authenticated: false,
    mustChangePassword: false,
    mustEnrolSecondFactor: false,
    mustEnrolPasskey: false,
    hasLocalPassword: true,
    ssoConnected: false,
    hasTOTP: false,
    ssoAvailable: false,
    passkeys: { count: 0, status: 'ready' },
    ...over,
  } as unknown as SessionState
}

const PROBLEM_BASE = 'https://github.com/tomlawesome/gauntlet/blob/main/docs/api/errors.md#'

export function jsonReply(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

export function problem(kind: string, status: number, detail = 'detail text'): Response {
  return new Response(
    JSON.stringify({ type: PROBLEM_BASE + kind, title: kind, status, detail }),
    { status, headers: { 'Content-Type': 'application/problem+json' } },
  )
}

// Reply bodies, in the wire shapes of gauntlet v0.4.2's docs/api/auth.yaml
// (the Account, SecondFactorChallenge and ProveChallenge schemas; the
// sign-in-screens specification, docs/design/sign-in-screens.md, defers to
// it). The schemas allow no extra properties, so none are added here.
export function accountReply(username = 'ana', role = 'admin') {
  return jsonReply({ username, role })
}
export function secondFactorReply(methods: string[]) {
  return jsonReply(methods.includes('passkey') ? { secondFactor: methods, passkeyOrigin: 'http://localhost' } : { secondFactor: methods })
}
export function proveReply() {
  return jsonReply({ prove: 'passkey', passkeyOrigin: 'http://localhost' })
}

interface Call {
  method: string
  path: string
  headers: Record<string, string>
  body: unknown
  rawBody: string | undefined
}
type Reply = Response | Promise<Response>
type Handler = Reply | Reply[] | ((c: Call) => Reply)

/** Stubs global fetch. Keys are "METHOD /path". An array is answered in
 * order, the last entry repeating. Unlisted requests fail the test loudly. */
export function stubServer(routes: Record<string, Handler>) {
  const calls: Call[] = []
  const queues = new Map<string, Reply[]>()
  const fn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname + input.search : input.url
    const method = (init?.method ?? 'GET').toUpperCase()
    const headers: Record<string, string> = {}
    new Headers(init?.headers).forEach((v, k) => (headers[k.toLowerCase()] = v))
    const rawBody = typeof init?.body === 'string' ? init.body : undefined
    let body: unknown = undefined
    if (rawBody !== undefined) {
      try {
        body = JSON.parse(rawBody)
      } catch {
        body = rawBody
      }
    }
    const call: Call = { method, path: url, headers, body, rawBody }
    calls.push(call)
    const key = `${method} ${url.split('?')[0]}`
    const h = routes[key]
    if (h === undefined) throw new Error(`unexpected request: ${key}`)
    if (typeof h === 'function') return h(call)
    if (Array.isArray(h)) {
      let q = queues.get(key)
      if (!q) {
        q = [...h]
        queues.set(key, q)
      }
      return q.length > 1 ? q.shift()! : q[0]
    }
    return h
  })
  vi.stubGlobal('fetch', fn)
  return {
    calls,
    fn,
    to: (method: string, path: string) => calls.filter((c) => c.method === method && c.path.split('?')[0] === path),
    keys: () => calls.map((c) => `${c.method} ${c.path.split('?')[0]}`),
  }
}

export function deferred<T>() {
  let resolve!: (v: T) => void
  const promise = new Promise<T>((r) => (resolve = r))
  return { promise, resolve }
}

/** jsdom has no matchMedia or canvas; the door's bars must cope, and the
 * tests only need the door's own behaviour. Reduced motion is on. */
export function stubBrowser() {
  vi.stubGlobal(
    'matchMedia',
    vi.fn((q: string) => ({
      matches: q.includes('reduce'),
      media: q,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      onchange: null,
      dispatchEvent: () => false,
    })),
  )
}

/** A navigator.credentials stand-in for the passkey flows. */
export function stubCredentials() {
  const buf = new Uint8Array([1, 2, 3]).buffer
  const credentials = {
    get: vi.fn(async () => ({ id: 'x', rawId: buf, type: 'public-key', response: { clientDataJSON: buf, authenticatorData: buf, signature: buf, userHandle: null }, getClientExtensionResults: () => ({}) })),
    create: vi.fn(async () => ({ id: 'x', rawId: buf, type: 'public-key', response: { clientDataJSON: buf, attestationObject: buf, getTransports: () => [] }, getClientExtensionResults: () => ({}) })),
  }
  Object.defineProperty(navigator, 'credentials', { value: credentials, configurable: true })
  return credentials
}

export const flush = () => new Promise((r) => setTimeout(r, 0))

/** The reverse of stubBrowser: motion is allowed. */
export function stubMotion() {
  vi.stubGlobal(
    'matchMedia',
    vi.fn((q: string) => ({
      matches: false,
      media: q,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      onchange: null,
      dispatchEvent: () => false,
    })),
  )
}

// ---------------------------------------------------------------- the cage
// A stand-in for what startBars returns, so a component or App test can
// watch every call the door and the app make on the cage. A test file
// installs it with
//   vi.mock('./bars', async (orig) => ({ ...(await orig<typeof import('./bars')>()), startBars: (await import('./testkit')).fakeStartBars }))
// (the path is './door/bars' from src/). Every cage started since the
// last resetCages() is kept; the helpers below read across all of them.
export interface FakeCage {
  stop: Mock
  set: Mock
  to: Mock
  growTime: Mock
  ask: Mock
  rest: Mock
  shock: Mock
}
export const GROW_TIME = 1234
export const cages: FakeCage[] = []
/** Set `toNever` to make every cage's `to` a promise that never settles. */
export const cageSettings = { toNever: false }

export function fakeStartBars(): FakeCage {
  const cage: FakeCage = {
    stop: vi.fn(),
    set: vi.fn(),
    to: vi.fn(() => (cageSettings.toNever ? new Promise<void>(() => {}) : Promise.resolve())),
    growTime: vi.fn(() => GROW_TIME),
    ask: vi.fn(),
    rest: vi.fn(),
    shock: vi.fn(),
  }
  cages.push(cage)
  return cage
}
export function resetCages() {
  cages.length = 0
  cageSettings.toNever = false
}
/** Every call made so far to the named method, on any cage, as argument lists. */
export const cageCalls = (name: keyof FakeCage): unknown[][] => cages.flatMap((c) => c[name].mock.calls)
export function clearCageCalls() {
  for (const c of cages) for (const m of Object.values(c)) m.mockClear()
}

// --------------------------------------------------------- fake time
/** What the fake-timer tests fake: timers and the clock, nothing that the
 * stubbed server or Svelte's own scheduling waits on. */
export const FAKE_TIMERS = { toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] as ('setTimeout' | 'clearTimeout' | 'setInterval' | 'clearInterval' | 'Date')[] }

/** Lets pending promises and Svelte updates run, without moving the fake
 * clock (setImmediate is real). testing-library's waitFor and findBy*
 * wait on timers, so under fake time use this and until() instead. */
export async function settle(rounds = 8) {
  for (let i = 0; i < rounds; i++) {
    await vi.advanceTimersByTimeAsync(0)
    await new Promise((r) => setImmediate(r))
  }
}
/** Settles until the condition holds, without moving the fake clock. */
export async function until(cond: () => unknown, rounds = 60) {
  for (let i = 0; i < rounds; i++) {
    if (cond()) return
    await settle(1)
  }
  throw new Error('condition never held: ' + cond.toString())
}
/** Moves the fake clock, letting promises run between the timers. */
export async function advance(ms: number) {
  await vi.advanceTimersByTimeAsync(ms)
  await settle(2)
}
/** Every element reports the same box (top 300, height 40), so the
 * vertical middle of any button is 320 CSS pixels. */
export function stubBox() {
  const box = { x: 10, y: 300, left: 10, top: 300, right: 110, bottom: 340, width: 100, height: 40, toJSON: () => ({}) }
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue(box as DOMRect)
  return 320
}
