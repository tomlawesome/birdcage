// #276 slice 1, M1-M4: the name-chip menu (specification: the menu).
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import quiet from './dev/fixtures/quiet.json'
import { onSignedOut } from './lib/api'
import { jsonReply, session, stubBrowser, stubServer } from './door/testkit'

class FakeEventSource {
  onmessage: unknown = null
  constructor(public url: string) {}
  close() {}
}

function dashboard() {
  return {
    'GET /api/canaries': jsonReply(quiet.canaries),
    'GET /api/visitors': jsonReply(quiet.visitors),
    'GET /api/trace': jsonReply(quiet.trace),
    'GET /api/history': jsonReply({ range: '14d', since: quiet.trace.now, until: quiet.trace.now, periods: [], summary: [] }),
    'GET /api/mail': jsonReply({ configured: false, last_sent_at: null, failing_since: null, last_error: null, pending: 0, suppressed: 0 }),
  }
}

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

async function shell(over: Record<string, unknown> = {}) {
  const server = stubServer({
    'GET /api/auth/session': jsonReply(session({ authenticated: true, username: 'wren', role: 'viewer', passkeys: undefined, ...over })),
    'POST /api/auth/logout': jsonReply({}),
    ...dashboard(),
  })
  render(App)
  const chip = await screen.findByRole('button', { name: 'wren (viewer)' })
  return { server, chip }
}

async function open(chip: HTMLElement) {
  await fireEvent.click(chip)
  return screen.findByRole('menu')
}

const names = () => screen.getAllByRole('menuitem').map((e) => e.textContent?.trim())

describe('the account menu (#276 M1)', () => {
  it('lists Change password, the second-step items, a separator, Sign out last (no Passkeys: the server offers none here)', async () => {
    const { chip } = await shell()
    const menu = await open(chip)
    const n = names()
    expect(n).toHaveLength(4)
    expect(n[0]).toBe('Change password')
    expect(n[1]).toMatch(/^Authenticator app/)
    expect(n[2]).toMatch(/^New recovery codes/)
    expect(n[3]).toBe('Sign out')
    const sep = within(menu).getByRole('separator')
    const all = screen.getAllByRole('menuitem')
    const first = all[0]
    const last = all[all.length - 1]
    expect(first.compareDocumentPosition(sep) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(sep.compareDocumentPosition(last) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('the separator is not a menu item', async () => {
    const { chip } = await shell()
    await open(chip)
    expect(screen.getAllByRole('menuitem')).toHaveLength(4)
    expect(screen.getAllByRole('separator')).toHaveLength(1)
  })

  it('lists no Passkeys item when the session has no passkeys key, and lists the other second-step items', async () => {
    const { chip } = await shell()
    await open(chip)
    expect(screen.getByRole('menuitem', { name: /^Authenticator app/ })).toBeTruthy()
    expect(screen.queryByRole('menuitem', { name: /passkeys/i })).toBeNull()
    expect(screen.getByRole('menuitem', { name: /^New recovery codes/ })).toBeTruthy()
  })
})

describe('the account menu (#276 M2)', () => {
  it('an account with no local password does not see Change password', async () => {
    const { chip } = await shell({ hasLocalPassword: false })
    await open(chip)
    expect(screen.queryByRole('menuitem', { name: 'Change password' })).toBeNull()
    expect(screen.getByRole('menuitem', { name: 'Sign out' })).toBeTruthy()
  })

  it('an account with a local password does', async () => {
    const { chip } = await shell({ hasLocalPassword: true })
    await open(chip)
    expect(screen.getByRole('menuitem', { name: 'Change password' })).toBeTruthy()
  })
})

describe('the account menu keyboard (#276 M3)', () => {
  async function open0() {
    const { chip } = await shell()
    await open(chip)
    return { chip }
  }

  it('opening puts focus on the first item', async () => {
    const { chip } = await shell()
    await open(chip)
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: 'Change password' })))
  })

  it('ArrowDown moves to the next item and wraps to the first', async () => {
    const { chip } = await open0()
    const all = screen.getAllByRole('menuitem')
    await waitFor(() => expect(document.activeElement).toBe(all[0]))
    for (let i = 1; i < all.length; i++) {
      await fireEvent.keyDown(document.activeElement as HTMLElement, { key: 'ArrowDown' })
      expect(document.activeElement).toBe(all[i])
    }
    await fireEvent.keyDown(document.activeElement as HTMLElement, { key: 'ArrowDown' })
    expect(document.activeElement).toBe(all[0])
    expect(chip).toBeTruthy()
  })

  it('ArrowUp moves to the previous item and wraps to the last', async () => {
    await open0()
    const all = screen.getAllByRole('menuitem')
    await waitFor(() => expect(document.activeElement).toBe(all[0]))
    await fireEvent.keyDown(document.activeElement as HTMLElement, { key: 'ArrowUp' })
    expect(document.activeElement).toBe(all[all.length - 1])
    await fireEvent.keyDown(document.activeElement as HTMLElement, { key: 'ArrowUp' })
    expect(document.activeElement).toBe(all[all.length - 2])
  })

  it('Home goes to the first item and End to the last', async () => {
    const { chip } = await shell()
    await open(chip)
    const all = screen.getAllByRole('menuitem')
    const first = all[0]
    const last = all[all.length - 1]
    await waitFor(() => expect(document.activeElement).toBe(first))
    await fireEvent.keyDown(first, { key: 'End' })
    expect(document.activeElement).toBe(last)
    await fireEvent.keyDown(last, { key: 'Home' })
    expect(document.activeElement).toBe(first)
  })

  it('the separator is never focused', async () => {
    const { chip } = await shell()
    const menu = await open(chip)
    const sep = within(menu).getByRole('separator')
    const [first] = screen.getAllByRole('menuitem')
    await waitFor(() => expect(document.activeElement).toBe(first))
    for (const key of ['ArrowDown', 'ArrowDown', 'ArrowUp', 'End', 'Home']) {
      await fireEvent.keyDown(document.activeElement as HTMLElement, { key })
      expect(document.activeElement).not.toBe(sep)
    }
  })

  it('Escape closes the menu and returns focus to the chip', async () => {
    const { chip } = await shell()
    await open(chip)
    const first = screen.getAllByRole('menuitem')[0]
    await waitFor(() => expect(document.activeElement).toBe(first))
    await fireEvent.keyDown(first, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull())
    expect(document.activeElement).toBe(chip)
    expect(chip.getAttribute('aria-expanded')).toBe('false')
  })

  it('a click outside still closes it', async () => {
    const { chip } = await shell()
    await open(chip)
    await fireEvent.pointerDown(document.body)
    await fireEvent.mouseDown(document.body)
    await fireEvent.click(document.body)
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull())
  })
})

describe('the account menu (#276 M4)', () => {
  it('choosing Change password closes the menu and opens the sheet', async () => {
    const { chip } = await shell()
    await open(chip)
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Change password' }))
    expect(await screen.findByRole('dialog', { name: 'Change your password' })).toBeTruthy()
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull())
    expect(chip.getAttribute('aria-expanded')).toBe('false')
  })

  it('the sheet is not open before it is chosen', async () => {
    const { chip } = await shell()
    await open(chip)
    expect(screen.queryByRole('dialog', { name: 'Change your password' })).toBeNull()
  })
})
