// Shared helpers for the #276 slice 2 tests (second steps). Test code only.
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

export function dashboard() {
  return {
    'GET /api/canaries': jsonReply(quiet.canaries),
    'GET /api/visitors': jsonReply(quiet.visitors),
    'GET /api/trace': jsonReply(quiet.trace),
    'GET /api/history': jsonReply({ range: '14d', since: quiet.trace.now, until: quiet.trace.now, periods: [], summary: [] }),
    'GET /api/mail': jsonReply({ configured: false, last_sent_at: null, failing_since: null, last_error: null, pending: 0, suppressed: 0 }),
  }
}

export const SECRET = 'JBSWY3DPEHPK3PXP'
export const URI = 'otpauth://totp/birdcage:wren?secret=' + SECRET
export const CODES = ['q7m2-x9kd', 'b4n8-t2wz', 'z1c5-h6rj', 'a9p3-v7ls', 'm2d6-f8yg', 'k5t1-w3nb', 'x8h4-c2qe', 'f3v9-r5ju', 'c6s7-p1ma', 'd2g8-y4zk']

/** A signed-in viewer called wren. `over` changes the session (hasTOTP, passkeys, passwordFresh ...). */
export const signedIn = (over: Record<string, unknown> = {}) => session({ authenticated: true, username: 'wren', role: 'viewer', passkeys: { count: 0, status: 'ready' }, ...over })

export async function shell(over: Record<string, unknown> = {}, routes: Record<string, any> = {}) {
  const server = stubServer({
    'GET /api/auth/session': jsonReply(signedIn(over)),
    ...dashboard(),
    ...routes,
  })
  render(App)
  const chip = await screen.findByRole('button', { name: 'wren (viewer)' })
  return { server, chip }
}

/** Opens the name-chip menu and chooses the item whose name starts with `name`. */
export async function choose(chip: HTMLElement, name: RegExp | string) {
  await fireEvent.click(chip)
  const re = typeof name === 'string' ? new RegExp('^' + name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')) : name
  await fireEvent.click(await screen.findByRole('menuitem', { name: re }))
}

export const dialog = (name: RegExp | string) => screen.findByRole('dialog', { name })
export const type = (el: HTMLElement, value: string) => fireEvent.input(el, { target: { value } })
export const input = (root: HTMLElement, label: string | RegExp) => within(root).getByLabelText(label, { selector: 'input' }) as HTMLInputElement
export const button = (root: HTMLElement, name: string | RegExp) => within(root).getByRole('button', { name }) as HTMLButtonElement
export const alertText = async (root: HTMLElement) => (await within(root).findByRole('alert')).textContent?.replace(/\s+/g, ' ').trim()

export function stubClipboard() {
  const writeText = vi.fn(async (_: string) => {})
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  return writeText
}
