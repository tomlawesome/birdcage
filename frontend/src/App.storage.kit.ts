// Shared helpers for the #49 slice 3c-1 tests (alert storage item and band). Test code only.
// Decided here (the spec names no selectors): the top-bar item is `.status .stg` (class `w` amber, `r` red),
// its gauge `.mt` (`ov` when over, custom property `--f` the fill, `--mark` the limit mark in percent);
// the band is `.ntc` (class `r` red) holding `p.t` (its bold sentence in `b`) and links in `.a`; `one-touch` is `.nb`.
import { render, screen } from '@testing-library/svelte'
import { expect, vi } from 'vitest'
import App from './App.svelte'
import canaryQuiet from './dev/fixtures/canary-quiet.json'
import { jsonReply, session, stubServer } from './door/testkit'

const GIB = 2 ** 30
export const KEY = 'birdcage.storageBandHidden'
export const squash = (s: string | null | undefined) => (s ?? '').replace(/\s+/g, ' ').trim()
/** The item's text is compared without spaces: the gauge sits between the word and the figure. */
export const bare = (s: string | null | undefined) => (s ?? '').replace(/\s+/g, '')

export class FakeEventSource {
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

/** Every day-time here is the same UTC day as the fixture's `trace.now`, so "today" is unambiguous. */
export const TODAY_NOW = canaryQuiet.trace.now // 2026-09-05T22:04:31Z
export const SINCE_TODAY = '2026-09-05T14:02:00Z'
const SINCE_EARLIER = '2025-09-09T09:00:00Z'

export const body = (over: Record<string, unknown> = {}) => ({
  show: null, storage: 'room', protected: 'ok',
  used_bytes: Math.round(1.2 * GIB), limit_bytes: 20 * GIB, protected_used_bytes: Math.round(1.2 * GIB), protected_limit_bytes: 2 * GIB,
  keep_days: 180, removed: null, removed_since: null, removed_step: null, ...over,
})

export interface Row {
  id: string
  body: Record<string, unknown>
  item: string
  cls: 'w' | 'r'
  full: boolean
  fill?: number
  mark?: number
  bold: string
  rest: string
  links: string[]
}
const NB = 'one-touch'
const removedAt = { removed_since: SINCE_TODAY }
/** The round-29 states with their figures (gen.py STATES), N = 180. */
export const ROWS: Row[] = [
  { id: 'close', body: body({ show: 'close', storage: 'close', used_bytes: Math.ceil(17.2 * GIB) }), item: 'storage86%', cls: 'w', full: false, fill: 86,
    bold: 'Alert storage is 86% full: 17.2 GB of 20 GB.', rest: `When it is full, old alerts are removed before their 180 days, ${NB} visitors first.`, links: ['settings', 'hide'] },
  { id: 'removed', body: body({ show: 'removed', storage: 'removed', used_bytes: 18 * GIB, removed: 41200, removed_step: 2, ...removedAt }), item: 'storagefull', cls: 'w', full: true, fill: 100,
    bold: 'Storage is full, so 41,200 old alerts have been removed since 14:02.', rest: `They were self-tests, and port scans and login attempts from ${NB} visitors. Each address's first alert of every day is kept.`, links: ['settings', 'hide'] },
  { id: 'keep-broken', body: body({ show: 'keep-broken', storage: 'keep-broken', used_bytes: 18 * GIB, removed: 312000, removed_since: SINCE_EARLIER, removed_step: 4 }), item: 'storagefull·180daysnotkept', cls: 'w', full: true, fill: 100,
    bold: 'Storage is full, and alerts are no longer kept for 180 days.', rest: '312,000 removed since Tue 9 Sep; sweeps, repeats and inside addresses are kept. Raise the limit to keep more.', links: ['settings', 'hide'] },
  { id: 'over', body: body({ show: 'over', storage: 'over', used_bytes: Math.round(21.4 * GIB) }), item: 'storageoverlimit', cls: 'r', full: true, mark: 93,
    bold: 'Alert storage is over its 20 GB limit and growing: 21.4 GB.', rest: 'Protected alerts are not counted in this limit. Alerts from the last 24 hours are never removed, and they alone are over it. Raise the limit, or see who is sending them.', links: ['visitors', 'settings'] },
  { id: 'protected', body: body({ show: 'protected', protected: 'protected', protected_used_bytes: Math.round(1.69 * GIB) }), item: 'protected84%', cls: 'w', full: false, fill: 84,
    bold: 'Protected alerts use 1.7 GB of 2 GB.', rest: 'They are never removed automatically. Make sure the disk has room for them.', links: ['settings', 'hide'] },
  { id: 'protected-full', body: body({ show: 'protected-full', protected: 'protected-full', protected_used_bytes: Math.round(2.1 * GIB) }), item: 'protectedover2GB', cls: 'w', full: true, mark: 95,
    bold: 'Protected alerts have passed 2 GB: 2.1 GB.', rest: 'Nothing is removed. Make sure the disk has room for them.', links: ['settings', 'hide'] },
]
export const row = (id: string) => ROWS.find((r) => r.id === id)!

export const item = () => document.querySelector('.status .stg') as HTMLElement | null
export const band = () => document.querySelector('.ntc') as HTMLElement | null
export const bandText = () => squash(band()?.querySelector('.t')?.textContent)
export const bandLinks = () => Array.from(band()?.querySelectorAll('.a a, .a button, .a [role=link], .a [role=button]') ?? []).map((e) => squash(e.textContent))

const signedIn = (over: Record<string, unknown> = {}) => session({ authenticated: true, username: 'avery', role: 'admin', hasTOTP: true, passkeys: { count: 0, status: 'ready' }, ...over })

/** `storage` is the reply to GET /api/storage: a body, or a handler / list (see stubServer). Renders the app at `hash`. */
export function boot(storage: unknown, { hash = '#/', over = {}, routes = {} }: { hash?: string; over?: Record<string, unknown>; routes?: Record<string, any> } = {}) {
  location.hash = hash
  const f = canaryQuiet
  const handler = typeof storage === 'function' || Array.isArray(storage) ? storage : () => jsonReply(storage)
  const server = stubServer({
    'GET /api/auth/session': () => jsonReply(signedIn(over)),
    'GET /api/canaries': () => jsonReply(f.canaries),
    'GET /api/canaries/canary-iot': () => jsonReply((f.canary as Record<string, unknown>)['canary-iot']),
    'GET /api/canaries/canary-iot/runs': () => jsonReply({ runs: [] }),
    'GET /api/visitors': () => jsonReply(f.visitors),
    'GET /api/trace': () => jsonReply(f.trace),
    'GET /api/history': () => jsonReply(f.history),
    'GET /api/mail': () => jsonReply(f.mail),
    'GET /api/auth/users': () => jsonReply([]),
    'GET /api/tokens': () => jsonReply({ tokens: [] }),
    'GET /api/storage': handler as never,
    ...routes,
  })
  render(App)
  return server
}

export const reads = (server: ReturnType<typeof stubServer>) => server.to('GET', '/api/storage')

/** Waits until the storage route has been read once and the page has painted. */
export async function ready(server: ReturnType<typeof stubServer>) {
  await vi.waitFor(() => expect(reads(server).length).toBeGreaterThan(0))
  await screen.findByRole('button', { name: /^\w+ \((admin|viewer|user)\)$/ })
}
