// #276 slice 2: the name-chip menu's second-step items, and the one sheet (specification: round 28, scenes 1 and 3-6).
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { jsonReply, stubBrowser } from './door/testkit'
import { FakeEventSource, SECRET, URI, choose, dialog, shell } from './App.secondsteps.kit'

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

const passkeyList = { 'GET /api/auth/passkeys': jsonReply([{ id: 'pk1', name: 'this laptop', createdAt: '2026-09-03T10:00:00Z' }]) }
const names = () => screen.getAllByRole('menuitem').map((e) => e.textContent?.trim() ?? '')

describe('the menu items for second steps', () => {
  it('lists Change password, Authenticator app, Passkeys, New recovery codes, a separator, Sign out, in that order', async () => {
    const { chip } = await shell({ hasTOTP: true, passkeys: { count: 2, status: 'ready' } })
    await fireEvent.click(chip)
    const menu = await screen.findByRole('menu')
    const n = names()
    expect(n).toHaveLength(5)
    expect(n[0]).toBe('Change password')
    expect(n[1]).toMatch(/^Authenticator app/)
    expect(n[2]).toMatch(/^Passkeys/)
    expect(n[3]).toMatch(/^New recovery codes/)
    expect(n[4]).toBe('Sign out')
    const sep = within(menu).getByRole('separator')
    const items = screen.getAllByRole('menuitem')
    expect(items[3].compareDocumentPosition(sep) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(sep.compareDocumentPosition(items[4]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('the authenticator item says it is on, and the passkeys item says how many', async () => {
    const { chip } = await shell({ hasTOTP: true, passkeys: { count: 2, status: 'ready' } })
    await fireEvent.click(chip)
    await screen.findByRole('menu')
    expect(screen.getByRole('menuitem', { name: /^Authenticator app.*\bon\b/ })).toBeTruthy()
    expect(screen.getByRole('menuitem', { name: /^Passkeys.*2/ })).toBeTruthy()
  })

  it('has no Passkeys item when the server does not offer passkeys, and keeps the rest', async () => {
    const { chip } = await shell({ passkeys: undefined })
    await fireEvent.click(chip)
    await screen.findByRole('menu')
    expect(screen.queryByRole('menuitem', { name: /passkeys/i })).toBeNull()
    expect(screen.getByRole('menuitem', { name: /^Authenticator app/ })).toBeTruthy()
    expect(screen.getByRole('menuitem', { name: /^New recovery codes/ })).toBeTruthy()
  })

  it('first focus is still on Change password, and ArrowDown reaches the new items in order', async () => {
    const { chip } = await shell({ hasTOTP: true, passkeys: { count: 1, status: 'ready' } })
    await fireEvent.click(chip)
    await screen.findByRole('menu')
    const items = screen.getAllByRole('menuitem')
    await waitFor(() => expect(document.activeElement).toBe(items[0]))
    for (let i = 1; i < items.length; i++) {
      await fireEvent.keyDown(document.activeElement as HTMLElement, { key: 'ArrowDown' })
      expect(document.activeElement).toBe(items[i])
    }
  })

  it('Authenticator app, when off, opens the set-up sheet and closes the menu', async () => {
    const { chip } = await shell({ hasTOTP: false })
    await choose(chip, 'Authenticator app')
    expect(await dialog('Set up authenticator app')).toBeTruthy()
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull())
  })

  it('Authenticator app, when on, opens the turn-off sheet', async () => {
    const { chip } = await shell({ hasTOTP: true, passkeys: { count: 1, status: 'ready' } })
    await choose(chip, 'Authenticator app')
    expect(await dialog(/^Turn off (the )?authenticator app$/)).toBeTruthy()
  })

  it('New recovery codes… opens its password sheet', async () => {
    const { chip } = await shell({ hasTOTP: true })
    await choose(chip, 'New recovery codes')
    expect(await dialog('New recovery codes')).toBeTruthy()
  })

  it('Passkeys opens the passkeys sheet', async () => {
    const { chip } = await shell({ passkeys: { count: 1, status: 'ready' } }, passkeyList)
    await choose(chip, 'Passkeys')
    expect(await dialog('Passkeys')).toBeTruthy()
  })
})

describe('the sheet is one component (#276 slice 2)', () => {
  type Open = [string, () => Promise<{ chip: HTMLElement; title: RegExp | string }>]
  const opens: Open[] = [
    ['set up authenticator app', async () => ({ chip: (await shell({ hasTOTP: false })).chip, title: 'Set up authenticator app' })],
    [
      'authenticator app QR sheet',
      async () => {
        const { chip } = await shell({ hasTOTP: false, passwordFresh: true }, { 'POST /api/auth/totp/enrol': jsonReply({ uri: URI, secret: SECRET }) })
        return { chip, title: 'Authenticator app' }
      },
    ],
    ['turn off authenticator app', async () => ({ chip: (await shell({ hasTOTP: true, passkeys: { count: 1, status: 'ready' } })).chip, title: /^Turn off (the )?authenticator app$/ })],
    ['new recovery codes', async () => ({ chip: (await shell({ hasTOTP: true })).chip, title: 'New recovery codes' })],
    ['passkeys', async () => ({ chip: (await shell({ passkeys: { count: 1, status: 'ready' } }, passkeyList)).chip, title: 'Passkeys' })],
  ]
  const item: Record<string, string> = {
    'set up authenticator app': 'Authenticator app',
    'authenticator app QR sheet': 'Authenticator app',
    'turn off authenticator app': 'Authenticator app',
    'new recovery codes': 'New recovery codes',
    passkeys: 'Passkeys',
  }
  for (const [name, make] of opens) {
    it(`${name}: a modal dialog with the esc · close button over the dim, and Escape closes it, focus back on the chip`, async () => {
      const { chip, title } = await make()
      await choose(chip, item[name])
      const sheet = await dialog(title)
      expect(sheet.getAttribute('aria-modal')).toBe('true')
      expect(sheet.textContent).toContain('esc · close')
      expect(document.querySelector('[role="presentation"]')).not.toBeNull()
      await fireEvent.keyDown(document.activeElement ?? sheet, { key: 'Escape' })
      await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
      expect(document.activeElement).toBe(chip)
    })
  }

  it('the change-password sheet, from slice 1, is the same kind of dialog', async () => {
    const { chip } = await shell({ hasTOTP: true })
    await choose(chip, 'Change password')
    const sheet = await dialog('Change your password')
    expect(sheet.getAttribute('aria-modal')).toBe('true')
    expect(sheet.textContent).toContain('esc · close')
  })
})
