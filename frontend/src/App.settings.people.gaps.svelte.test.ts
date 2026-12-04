// #276 slice 3, review gaps: the create reply names the person; a half-done let-in; a half-done clear; no reset for an
// account with no local password; a failed Copy; focus after a refusal.
// Shapes: gauntlet v0.4.8 gate/users_handler.go (create answers {username, role, heldForPasskey}, 201).
// Decided here: a half-done let-in says the account was made and to reset the password from the row (matches /reset/i),
// never the second-step wording; a failed Copy says so (/not copied/i) and keeps the code shown.
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { jsonReply, problem, stubBrowser } from './door/testkit'
import { ADMIN_PW, AVERY, BO, CODE, EXPIRES, FakeEventSource, INES, MARIT, THREE, alertIn, btn, field, lastBtn, row, settings, squash, type } from './App.settings.kit'

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

const created = (username: string) => jsonReply({ username, role: 'viewer', heldForPasskey: false }, 201)
async function letIn(lists: unknown[][], routes: Record<string, any>, typed = 'marit') {
  const ctx = await settings(lists as unknown[], routes)
  await fireEvent.click(btn(ctx.people, /^\+ add person/))
  await type(field(ctx.people, 'Name'), typed)
  await type(field(ctx.people, 'Your password'), ADMIN_PW)
  await fireEvent.click(btn(ctx.people, 'add person'))
  return ctx
}

describe('let in: the create reply names the person', () => {
  it('finds them by the reply username (not what was typed) and resets that person', async () => {
    const { server } = await letIn([THREE, [...THREE, MARIT]], { 'POST /api/auth/users': created('marit'), 'POST /api/auth/users/u4/reset-password': jsonReply({ username: 'marit', code: CODE, expiresAt: EXPIRES }) }, '  Marit ')
    const sheet = await screen.findByRole('dialog', { name: 'One-time code for marit' })
    expect(sheet.textContent).toContain(CODE)
    expect(server.to('POST', '/api/auth/users/u4/reset-password')).toHaveLength(1)
  })
})

describe('let in: the account is made but the code is not issued', () => {
  // A fresh reply per case: a Response's body can be read only once.
  const routes = { 'POST /api/auth/users': () => created('marit') }
  const cases: [string, unknown[][] | (() => Response)][] = [
    ['the list read fails', [THREE] as never],
    ['the list does not have them', [THREE, THREE]],
  ]
  it.each(cases)('%s: a reset sentence in role="alert", not the second-step one, password cleared, no second create', async (name) => {
    let reads = 0
    const lists = name === 'the list read fails' ? () => (reads++ === 0 ? jsonReply(THREE) : problem('server-error', 500, 'boom')) : () => jsonReply(THREE)
    const ctx = await settings(THREE, { ...routes, 'GET /api/auth/users': lists })
    await fireEvent.click(btn(ctx.people, /^\+ add person/))
    await type(field(ctx.people, 'Name'), 'marit')
    await type(field(ctx.people, 'Your password'), ADMIN_PW)
    await fireEvent.click(btn(ctx.people, 'add person'))
    const text = await alertIn(ctx.people)
    expect(text).toMatch(/reset/i)
    expect(text).not.toMatch(/second step/i)
    expect(document.body.textContent).not.toContain(ADMIN_PW)
    const pw = within(ctx.people).queryByLabelText('Your password', { selector: 'input' }) as HTMLInputElement | null
    if (pw) expect(pw.value).toBe('')
    const again = within(ctx.people).queryByRole('button', { name: 'add person' })
    if (again) await fireEvent.click(again)
    expect(ctx.server.to('POST', '/api/auth/users')).toHaveLength(1)
  })
})

describe('clear second steps: half done', () => {
  it('totp cleared, passkeys refused: the list is read again, the app tag is gone and the alert says why', async () => {
    const before = { ...INES, passkeyCount: 1 }
    const after = { ...INES, hasTOTP: false, passkeyCount: 1 }
    const { server, people } = await settings([[AVERY, before, BO], [AVERY, after, BO]] as unknown as unknown[], {
      'DELETE /api/auth/users/u2/totp': jsonReply({ cleared: true }),
      'DELETE /api/auth/users/u2/passkeys': problem('conflict', 409, 'cannot clear that now'),
    })
    const r0 = row(people, 'ines')
    await fireEvent.click(btn(r0, 'clear second steps'))
    await type(field(r0, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r0, 'clear second steps'))
    await waitFor(() => expect(server.to('GET', '/api/auth/users').length).toBeGreaterThan(1))
    await waitFor(() => expect(row(people, 'ines').textContent).not.toContain('authenticator app'))
    expect(await alertIn(people)).toBe('Cannot clear that now.')
  })
})

describe('reset password is not offered without a local password', () => {
  it('an account with hasLocalPassword false has no `reset password`', async () => {
    const sso = { ...BO, hasLocalPassword: false, sso: true }
    const { people } = await settings([AVERY, INES, sso])
    expect(within(row(people, 'bo')).queryByRole('button', { name: 'reset password' })).toBeNull()
    expect(within(row(people, 'ines')).getByRole('button', { name: 'reset password' })).toBeTruthy()
  })
})

describe('Copy fails', () => {
  it('says the code was not copied and keeps it shown', async () => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn(async () => { throw new Error('denied') }) }, configurable: true })
    const { people } = await settings(THREE, { 'POST /api/auth/users/u2/reset-password': jsonReply({ username: 'ines', code: CODE, expiresAt: EXPIRES }) })
    const r = row(people, 'ines')
    await fireEvent.click(btn(r, 'reset password'))
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'reset password'))
    const sheet = await screen.findByRole('dialog', { name: 'One-time code for ines' })
    await fireEvent.click(btn(sheet, 'Copy'))
    await waitFor(() => expect(squash(sheet.textContent)).toMatch(/not copied/i))
    expect(sheet.textContent).toContain(CODE)
  })
})

describe('focus after a refusal', () => {
  it.each(['reset', 'letin'])('%s: focus stays on a field or the submit button, not on body', async (which) => {
    const ctx = await settings(THREE, { 'POST /api/auth/users/u2/reset-password': problem('invalid-credentials', 401, 'incorrect password'), 'POST /api/auth/users': problem('conflict', 409, 'taken') })
    let form: HTMLElement
    if (which === 'reset') {
      form = row(ctx.people, 'ines')
      await fireEvent.click(btn(form, 'reset password'))
      await type(field(form, 'Your password'), 'x')
      await fireEvent.click(lastBtn(form, 'reset password'))
    } else {
      form = ctx.people
      await fireEvent.click(btn(form, /^\+ add person/))
      await type(field(form, 'Name'), 'ines')
      await type(field(form, 'Your password'), 'x')
      await fireEvent.click(btn(form, 'add person'))
    }
    await alertIn(form)
    const a = document.activeElement as HTMLElement
    expect(a).not.toBe(document.body)
    expect(form.contains(a)).toBe(true)
    expect(['INPUT', 'BUTTON']).toContain(a.tagName)
  })
})
