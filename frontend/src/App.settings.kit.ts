// Shared helpers for the #276 slice 3 tests (the settings page and people). Test code only.
import { fireEvent, render, screen, within } from '@testing-library/svelte'
import { vi } from 'vitest'
import App from './App.svelte'
import quiet from './dev/fixtures/quiet.json'
import { jsonReply, session, stubServer } from './door/testkit'

export class FakeEventSource {
  onmessage: unknown = null
  constructor(public url: string) {}
  close() {}
}

/** A phone alert channel that is not set up. */
const OFF = { configured: false, host: null, topic: null, last_success_at: null, last_failure_at: null, failing_since: null, reason: null, status: null, dropped_24h: 0, repeats: 0 }

function dashboard() {
  return {
    'GET /api/canaries': jsonReply(quiet.canaries),
    'GET /api/visitors': jsonReply(quiet.visitors),
    'GET /api/trace': jsonReply(quiet.trace),
    'GET /api/history': jsonReply({ range: '14d', since: quiet.trace.now, until: quiet.trace.now, periods: [], summary: [] }),
    'GET /api/mail': jsonReply({ configured: false, last_sent_at: null, failing_since: null, last_error: null, pending: 0, suppressed: 0 }),
    'GET /api/settings/phone-alerts': () => jsonReply({ ntfy: OFF, apprise: OFF }),
  }
}

/** Account rows in gauntlet v0.4.8's userSummary shape (GET /api/auth/users). */
const base = { createdAt: '2026-08-01T10:00:00Z', hasLocalPassword: true, sso: false, hasTOTP: false, passkeyCount: 0, heldForPasskey: false }
export const AVERY = { ...base, id: 'u1', username: 'avery', role: 'admin', hasTOTP: true, lastLogin: new Date().toISOString() }
export const INES = { ...base, id: 'u2', username: 'ines', role: 'viewer', hasTOTP: true, lastLogin: '2026-12-04T08:00:00Z' }
export const BO = { ...base, id: 'u3', username: 'bo', role: 'user' }
export const MARIT = { ...base, id: 'u4', username: 'marit', role: 'viewer' }
export const MARIT_ADMIN = { ...base, id: 'u4', username: 'marit', role: 'admin', hasTOTP: true, lastLogin: '2026-12-03T08:00:00Z' }
export const THREE = [AVERY, INES, BO]

export const ADMIN_PW = 'pw-fake-1'
export const EXPIRES = '2026-12-05T10:00:00Z'
export const CODE = 'EXAM-PLE0-CODE-0001'

const signedIn = (over: Record<string, unknown> = {}) =>
  session({ authenticated: true, username: 'avery', role: 'admin', hasTOTP: true, passkeys: { count: 0, status: 'ready' }, ...over })

/** Renders the app signed in as `over` says (default: the admin avery) and returns the stubbed server. */
export function boot(over: Record<string, unknown> = {}, routes: Record<string, any> = {}) {
  const server = stubServer({
    'GET /api/auth/session': jsonReply(signedIn(over)),
    ...dashboard(),
    'GET /api/tokens': () => jsonReply({ tokens: [] }),
    ...routes,
  })
  render(App)
  return server
}

/** Opens #/settings as the admin and waits for the people list. */
export async function settings(users: unknown[] = THREE, routes: Record<string, any> = {}, over: Record<string, unknown> = {}) {
  location.hash = '#/settings'
  // A list of lists is the answers to successive reads (the last repeats); a Response body can be read once, so each read gets a fresh one.
  const answers = (Array.isArray(users[0]) ? users : [users]) as unknown[][]
  let reads = 0
  const server = boot(over, { 'GET /api/auth/users': () => jsonReply(answers[Math.min(reads++, answers.length - 1)]), ...routes })
  const main = await screen.findByRole('main', { name: 'settings' })
  const people = within(main).getByRole('region', { name: 'people' })
  await within(people).findAllByRole('listitem')
  return { server, main, people }
}

/** A person's row: the list item that names them. */
export function row(people: HTMLElement, name: string): HTMLElement {
  const hit = within(people)
    .getAllByRole('listitem')
    .find((li) => within(li).queryByText(name, { exact: true }))
  if (!hit) throw new Error('no row for ' + name)
  return hit
}

export const squash = (s: string | null | undefined) => (s ?? '').replace(/\s+/g, ' ').trim()
export const type = (el: HTMLElement, value: string) => fireEvent.input(el, { target: { value } })
export const field = (root: HTMLElement, label: string | RegExp) => within(root).getByLabelText(label, { selector: 'input' }) as HTMLInputElement
export const btn = (root: HTMLElement, name: string | RegExp) => within(root).getByRole('button', { name }) as HTMLButtonElement
/** The verb and its confirm can share a name (`reset password`); the confirm is the later one. */
export const lastBtn = (root: HTMLElement, name: string | RegExp) => within(root).getAllByRole('button', { name }).at(-1) as HTMLButtonElement
export const alertIn = async (root: HTMLElement) => squash((await within(root).findByRole('alert')).textContent)

export function stubClipboard() {
  const writeText = vi.fn(async (_: string) => {})
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  return writeText
}

/** Keys in gauntlet v0.4.8's token shape (GET /api/tokens). Fake values only. */
export const KEY_VALUE = 'bc_fake_key_0001'
const keyBase = { kind: 'api', device: '', createdAt: '2026-09-09T12:00:00Z' }
export const DEPLOY = { ...keyBase, id: 'k1', name: 'deploy', lastUsedAt: new Date(Date.now() - 2 * 3600 * 1000).toISOString(), expiresAt: '2026-09-09T12:00:00Z' }
export const NIGHTLY = { ...keyBase, id: 'k2', name: 'nightly' }
export const TWO_KEYS = [DEPLOY, NIGHTLY]
export const NEW_KEY = { ...keyBase, id: 'k3', name: 'backup', expiresAt: '2027-12-04T12:00:00Z', value: KEY_VALUE }

/** `GET /api/tokens` answering successive lists (the last repeats), a fresh Response per read. */
export function tokenLists(...lists: unknown[][]) {
  let reads = 0
  return { 'GET /api/tokens': () => jsonReply({ tokens: lists[Math.min(reads++, lists.length - 1)] }) }
}

/** The keys region of the settings page. */
export const keysRegion = (main: HTMLElement) => within(main).getByRole('region', { name: 'keys' })
/** A key's row: the list item that names it. */
export function keyRow(keys: HTMLElement, name: string): HTMLElement {
  const hit = within(keys)
    .getAllByRole('listitem')
    .find((li) => within(li).queryByText(name, { exact: true }))
  if (!hit) throw new Error('no row for ' + name)
  return hit
}
