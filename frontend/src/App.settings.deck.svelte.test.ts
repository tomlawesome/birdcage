// #276 slice 3: SETTINGS at the end of the deck for admins only; a viewer is refused the page.
// Specification: issue #276 item 3 and "Done when"; ADR-0021 decision 2 ("Someone who can only look has no
// SETTINGS entry and the page is refused to them").
// Decided here (the spec is silent): the page is at #/settings, its main is named "settings", and a refused
// visitor gets one sentence with role="alert" that says admins only, never the page and never a users request.
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { jsonReply, problem, stubBrowser } from './door/testkit'
import { FakeEventSource, THREE, boot, settings, squash } from './App.settings.kit'

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

const deck = () => screen.getByRole('navigation', { name: 'Pages' })
const links = () => [...deck().querySelectorAll('a')]
const settingsLink = () => links().find((a) => /^settings$/i.test(squash(a.textContent)))

describe('the deck entry', () => {
  it('an admin has SETTINGS as the last entry, after VISITORS, pointing at #/settings', async () => {
    boot({}, { 'GET /api/auth/users': jsonReply(THREE) })
    await screen.findByRole('button', { name: 'avery (admin)' })
    await waitFor(() => expect(settingsLink()).toBeTruthy())
    expect(settingsLink()!.getAttribute('href')).toBe('#/settings')
    expect(links().at(-1)).toBe(settingsLink())
    expect(links().at(-2)!.textContent?.toLowerCase()).toContain('visitors')
  })

  it.each(['viewer', 'user'])('someone who can only look (%s) has the menu but no SETTINGS', async (role) => {
    boot({ username: 'wren', role }, {})
    await screen.findByRole('button', { name: `wren (${role})` })
    await screen.findByRole('navigation', { name: 'Pages' })
    expect(settingsLink()).toBeUndefined()
    expect(deck().textContent).not.toMatch(/settings/i)
  })

  it('clicking SETTINGS opens the page; the entry is marked as the current page and THE CAGE is not', async () => {
    boot({}, { 'GET /api/auth/users': jsonReply(THREE) })
    await waitFor(() => expect(settingsLink()).toBeTruthy())
    await fireEvent.click(settingsLink()!)
    expect(await screen.findByRole('main', { name: 'settings' })).toBeTruthy()
    expect(settingsLink()!.getAttribute('aria-current')).toBe('page')
    expect(links().find((a) => /^the cage$/i.test(squash(a.textContent)))!.getAttribute('aria-current')).toBeNull()
  })
})

describe('the page is refused to someone who can only look', () => {
  it.each(['viewer', 'user'])('%s at #/settings gets no page, no people and no users request', async (role) => {
    location.hash = '#/settings'
    const server = boot({ username: 'wren', role }, {})
    await screen.findByRole('button', { name: `wren (${role})` })
    expect(screen.queryByRole('main', { name: 'settings' })).toBeNull()
    expect(screen.queryByRole('region', { name: 'people' })).toBeNull()
    expect(server.to('GET', '/api/auth/users')).toHaveLength(0)
  })

  it('says why in one sentence with role="alert"', async () => {
    location.hash = '#/settings'
    boot({ username: 'wren', role: 'viewer' }, {})
    const alert = await screen.findByRole('alert')
    expect(squash(alert.textContent)).toMatch(/admin/i)
  })

  it('the admin still sees the page itself', async () => {
    const { main } = await settings()
    expect(within(main).getByRole('region', { name: 'people' })).toBeTruthy()
    expect(screen.queryByRole('alert')).toBeNull()
  })
})

describe('the server refuses the list', () => {
  it('a 403 on the users list shows the reason with role="alert" and no rows', async () => {
    location.hash = '#/settings'
    boot({}, { 'GET /api/auth/users': problem('forbidden', 403, 'admin only') })
    const main = await screen.findByRole('main', { name: 'settings' })
    expect(squash((await within(main).findByRole('alert')).textContent)).toMatch(/admin only/i)
    // Only the people section: phone alerts has rows of its own (#60).
    const people = within(main).getByRole('region', { name: 'people' })
    expect(within(people).queryAllByRole('listitem')).toHaveLength(0)
  })
})
