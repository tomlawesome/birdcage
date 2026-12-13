// #276 slice 3: people -- reset a password, clear second steps, remove; refusals; keyboard.
// Words: docs/design/concepts/round-28/gen.py (scenes reset-start, clear-steps, let-in-code) and round-26/gen.py.
// Server shapes: gauntlet v0.4.8 gate/users_handler.go (reset-password, delete) and the first note on #276.
// Decided here (spec silent):
//   - Remove has no drawn scene. Its form is headed `Remove bo`, asks `Your password`, and its confirm is `remove bo`
//     (the verb stays `remove`), the same shape as the reset form. It carries the amber `open` row like the others.
//   - Clear second steps makes the two calls the server has (there is no single one): DELETE .../totp when they have an
//     authenticator app, DELETE .../passkeys when they hold passkeys; each carries {password}.
//   - Opening a verb puts focus in the form's first field; Escape and `cancel` close it and focus returns to the verb.
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { deferred, jsonReply, problem, session, stubBrowser } from './door/testkit'
import { ADMIN_PW, BO, CODE, EXPIRES, FakeEventSource, INES, THREE, alertIn, btn, field, lastBtn, row, settings, squash, stubClipboard, type } from './App.settings.kit'

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

const RESET = '/api/auth/users/u2/reset-password'
const CLEAR_NOTE = 'Removes their authenticator app, passkeys and recovery codes. They add a new second step at next sign-in.'
const RESET_NOTE = 'ines is signed out everywhere. You get a one-time code to give them.'

async function openVerb(who: string, verb: string, users: unknown[] = THREE, routes: Record<string, any> = {}) {
  const ctx = await settings(users, routes)
  const r = row(ctx.people, who)
  await fireEvent.click(btn(r, verb))
  return { ...ctx, r }
}

describe('reset a password', () => {
  it("opens `Reset ines's password` with Your password, the note and a `reset password` confirm; sends nothing yet", async () => {
    const { server, r } = await openVerb('ines', 'reset password')
    expect(squash(r.textContent)).toContain("Reset ines's password")
    expect(field(r, 'Your password').type).toBe('password')
    expect(squash(r.textContent)).toContain(RESET_NOTE)
    expect(lastBtn(r, 'reset password')).toBeTruthy()
    expect(btn(r, 'cancel')).toBeTruthy()
    expect(server.to('POST', RESET)).toHaveLength(0)
  })

  it('POSTs /api/auth/users/{id}/reset-password {password} and shows the one-time code in a sheet', async () => {
    const { server, r } = await openVerb('ines', 'reset password', THREE, { ['POST ' + RESET]: jsonReply({ username: 'ines', code: CODE, expiresAt: EXPIRES }) })
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'reset password'))
    const sheet = await screen.findByRole('dialog', { name: 'One-time code for ines' })
    expect(server.to('POST', RESET)[0].body).toEqual({ password: ADMIN_PW })
    expect(server.to('POST', RESET)[0].headers['x-requested-with']).toBe('birdcage')
    expect(sheet.textContent).toContain(CODE)
    expect(squash(sheet.textContent)).toContain('ines signs in with it. Works once, within 24 hours.')
    expect(squash(sheet.textContent)).toContain('Not shown again. If it is lost, reset their password.')
  })

  it('Copy puts the code on the clipboard; Done closes the sheet and the code is gone from the page for good', async () => {
    const clip = stubClipboard()
    const { r } = await openVerb('ines', 'reset password', THREE, { ['POST ' + RESET]: jsonReply({ username: 'ines', code: CODE, expiresAt: EXPIRES }) })
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'reset password'))
    const sheet = await screen.findByRole('dialog', { name: 'One-time code for ines' })
    await fireEvent.click(btn(sheet, 'Copy'))
    expect(clip).toHaveBeenCalledWith(CODE)
    await fireEvent.click(btn(sheet, 'Done'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(document.body.textContent).not.toContain(CODE)
    // The row is at rest again: no open form, and `reset password` is a plain verb once more.
    expect(within(screen.getByRole('region', { name: 'people' })).queryByLabelText('Your password')).toBeNull()
  })

  it('a second reset is a new request: the code is not kept between them', async () => {
    const { people, r } = await openVerb('ines', 'reset password', THREE, { ['POST ' + RESET]: [jsonReply({ username: 'ines', code: CODE, expiresAt: EXPIRES }), jsonReply({ username: 'ines', code: 'EXAM-PLE0-CODE-0002', expiresAt: EXPIRES })] })
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'reset password'))
    await fireEvent.click(btn(await screen.findByRole('dialog', { name: 'One-time code for ines' }), 'Done'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    await fireEvent.click(btn(row(people, 'ines'), 'reset password'))
    expect(field(row(people, 'ines'), 'Your password').value).toBe('')
  })

  it('a wrong password says why with role="alert", keeps the form and shows no code', async () => {
    const { r } = await openVerb('ines', 'reset password', THREE, { ['POST ' + RESET]: problem('invalid-credentials', 401, 'incorrect password') })
    await type(field(r, 'Your password'), 'wrong')
    await fireEvent.click(lastBtn(r, 'reset password'))
    expect(await alertIn(r)).toMatch(/password/i)
    expect(field(r, 'Your password').value).toBe('wrong')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('an empty password sends nothing', async () => {
    const { server, r } = await openVerb('ines', 'reset password')
    await fireEvent.click(lastBtn(r, 'reset password'))
    expect(await alertIn(r)).toBeTruthy()
    expect(server.to('POST', RESET)).toHaveLength(0)
  })

  it('in flight the confirm is disabled and a second press sends nothing', async () => {
    const hold = deferred<Response>()
    const { server, r } = await openVerb('ines', 'reset password', THREE, { ['POST ' + RESET]: () => hold.promise })
    await type(field(r, 'Your password'), ADMIN_PW)
    const go = lastBtn(r, 'reset password')
    await fireEvent.click(go)
    await waitFor(() => expect(go.disabled).toBe(true))
    await fireEvent.click(go)
    expect(server.to('POST', RESET)).toHaveLength(1)
    hold.resolve(problem('rate-limited', 429, 'slow down'))
  })
})

describe('clear second steps', () => {
  it('opens `Clear ines\'s second steps` with Your password, the note and a `clear second steps` confirm', async () => {
    const { r } = await openVerb('ines', 'clear second steps', [{ ...INES, passkeyCount: 1 }, ...THREE.slice(0, 1), BO])
    expect(squash(r.textContent)).toContain("Clear ines's second steps")
    expect(squash(r.textContent)).toContain(CLEAR_NOTE)
    expect(field(r, 'Your password').type).toBe('password')
    expect(lastBtn(r, 'clear second steps')).toBeTruthy()
  })

  it('with an authenticator app and a passkey: two calls, DELETE .../totp and DELETE .../passkeys, each with {password}', async () => {
    const users = [THREE[0], { ...INES, passkeyCount: 1 }, BO]
    const { server, r } = await openVerb('ines', 'clear second steps', users, {
      'DELETE /api/auth/users/u2/totp': jsonReply({ cleared: true }),
      'DELETE /api/auth/users/u2/passkeys': jsonReply({ cleared: 1 }),
    })
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'clear second steps'))
    await waitFor(() => expect(server.to('DELETE', '/api/auth/users/u2/passkeys')).toHaveLength(1))
    expect(server.to('DELETE', '/api/auth/users/u2/totp')).toHaveLength(1)
    expect(server.to('DELETE', '/api/auth/users/u2/totp')[0].body).toEqual({ password: ADMIN_PW })
    expect(server.to('DELETE', '/api/auth/users/u2/passkeys')[0].body).toEqual({ password: ADMIN_PW })
  })

  it('with only an authenticator app: only the totp call; the list is read again afterwards', async () => {
    const { server, r } = await openVerb('ines', 'clear second steps', THREE, { 'DELETE /api/auth/users/u2/totp': jsonReply({ cleared: true }) })
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'clear second steps'))
    await waitFor(() => expect(server.to('GET', '/api/auth/users').length).toBeGreaterThan(1))
    expect(server.to('DELETE', '/api/auth/users/u2/totp')).toHaveLength(1)
    expect(server.to('DELETE', '/api/auth/users/u2/passkeys')).toHaveLength(0)
  })

  it('a refusal says why with role="alert" and the form stays open', async () => {
    const { r } = await openVerb('ines', 'clear second steps', THREE, { 'DELETE /api/auth/users/u2/totp': problem('invalid-credentials', 401, 'incorrect password') })
    await type(field(r, 'Your password'), 'wrong')
    await fireEvent.click(lastBtn(r, 'clear second steps'))
    expect(await alertIn(r)).toMatch(/password/i)
    expect(field(r, 'Your password').value).toBe('wrong')
  })
})

describe('remove', () => {
  it('opens `Remove bo` with Your password and a `remove bo` confirm; sends nothing yet', async () => {
    const { server, r } = await openVerb('bo', 'remove')
    expect(squash(r.textContent)).toContain('Remove bo')
    expect(field(r, 'Your password').type).toBe('password')
    expect(btn(r, 'remove bo')).toBeTruthy()
    expect(server.to('DELETE', '/api/auth/users/u3')).toHaveLength(0)
  })

  it('DELETEs /api/auth/users/{id} {password}; the row goes after the list is read again', async () => {
    const { server, people, r } = await openVerb('bo', 'remove', [THREE, [THREE[0], THREE[1]]] as unknown as unknown[], { 'DELETE /api/auth/users/u3': jsonReply({ username: 'bo', tokensRevoked: 0 }) })
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(btn(r, 'remove bo'))
    await waitFor(() => expect(within(people).queryByText('bo')).toBeNull())
    expect(server.to('DELETE', '/api/auth/users/u3')[0].body).toEqual({ password: ADMIN_PW })
    expect(within(people).getAllByRole('listitem')).toHaveLength(2)
  })

  it('a refusal says why with role="alert"; the person stays', async () => {
    const { people, r } = await openVerb('bo', 'remove', THREE, { 'DELETE /api/auth/users/u3': problem('conflict', 409, 'an administrator cannot delete their own account -- ask another admin to') })
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(btn(r, 'remove bo'))
    expect(await alertIn(r)).toBe('An administrator cannot delete their own account. Ask another admin to.')
    expect(within(people).getByText('bo')).toBeTruthy()
  })
})

describe('refusals from the server say why', () => {
  it('429 rate-limited: `Too many attempts. Try again later.`', async () => {
    const { r } = await openVerb('ines', 'reset password', THREE, { ['POST ' + RESET]: problem('rate-limited', 429, 'slow down') })
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'reset password'))
    expect(await alertIn(r)).toBe('Too many attempts. Try again later.')
  })

  it('a reason keeps its own ending: the server sentence is capitalised and given a full stop unless it ends in ? or !', async () => {
    const a = await openVerb('ines', 'reset password', THREE, { ['POST ' + RESET]: problem('invalid-request', 400, 'is that right?') })
    await type(field(a.r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(a.r, 'reset password'))
    expect(await alertIn(a.r)).toBe('Is that right?')
  })

  it('no answer: `Could not finish that. Try again.`-style sentence in an alert, not a blank or a stack', async () => {
    const { r } = await openVerb('ines', 'reset password', THREE, { ['POST ' + RESET]: () => Promise.reject(new TypeError('network')) })
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'reset password'))
    const text = await alertIn(r)
    expect(text).toMatch(/try again/i)
    expect(text).not.toMatch(/TypeError|network/)
  })

  it('401 sign-in-required: the app goes back to the sign-in door (the page is gone), no sentence', async () => {
    let reads = 0
    const { r } = await openVerb('ines', 'reset password', THREE, {
      // The app re-asks the session after the 401: the first answer is the admin, every later one is signed out.
      'GET /api/auth/session': () => jsonReply(reads++ === 0 ? session({ authenticated: true, username: 'avery', role: 'admin', hasTOTP: true }) : session({ authenticated: false })),
      ['POST ' + RESET]: problem('sign-in-required', 401, 'sign in first'),
    })
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'reset password'))
    await waitFor(() => expect(screen.queryByRole('main', { name: 'settings' })).toBeNull())
    expect(screen.queryByRole('region', { name: 'people' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'avery (admin)' })).toBeNull()
    expect(document.body.textContent).not.toContain(CODE)
  })

  it('a new refusal replaces the old one, and editing a field clears it', async () => {
    const { r } = await openVerb('ines', 'reset password', THREE, { ['POST ' + RESET]: [problem('invalid-credentials', 401, 'incorrect password'), problem('rate-limited', 429, 'x')] })
    await type(field(r, 'Your password'), 'a')
    await fireEvent.click(lastBtn(r, 'reset password'))
    expect(await alertIn(r)).toMatch(/password/i)
    await fireEvent.click(lastBtn(r, 'reset password'))
    await waitFor(async () => expect(await alertIn(r)).toBe('Too many attempts. Try again later.'))
    expect(within(r).getAllByRole('alert')).toHaveLength(1)
    await type(field(r, 'Your password'), 'ab')
    expect(within(r).queryByRole('alert')).toBeNull()
  })
})

describe('keyboard and one open row at a time', () => {
  it('opening a row puts focus in its form: Your password for a verb, Name for + add person', async () => {
    const { people, r } = await openVerb('ines', 'reset password')
    expect(document.activeElement).toBe(field(r, 'Your password'))
    await fireEvent.click(btn(people, /^\+ add person/))
    expect(document.activeElement).toBe(field(people, 'Name'))
  })

  it('Escape closes the open row and returns focus to the verb that opened it', async () => {
    const { people, r } = await openVerb('ines', 'reset password')
    await fireEvent.keyDown(field(r, 'Your password'), { key: 'Escape' })
    expect(within(people).queryByLabelText('Your password')).toBeNull()
    expect(document.activeElement).toBe(btn(row(people, 'ines'), 'reset password'))
  })

  it('cancel closes it the same way and what was typed is not kept', async () => {
    const { people, r } = await openVerb('ines', 'reset password')
    await type(field(r, 'Your password'), 'typed')
    await fireEvent.click(btn(r, 'cancel'))
    expect(within(people).queryByLabelText('Your password')).toBeNull()
    expect(document.activeElement).toBe(btn(row(people, 'ines'), 'reset password'))
    await fireEvent.click(btn(row(people, 'ines'), 'reset password'))
    expect(field(row(people, 'ines'), 'Your password').value).toBe('')
  })

  it('Escape closes `+ add person` and returns focus to it', async () => {
    const { people } = await settings()
    const add = btn(people, /^\+ add person/)
    await fireEvent.click(add)
    await fireEvent.keyDown(field(people, 'Name'), { key: 'Escape' })
    expect(within(people).queryByLabelText('Name')).toBeNull()
    expect(document.activeElement).toBe(btn(people, /^\+ add person/))
  })

  it('opening another verb closes the first: only one form is open', async () => {
    const { people, r } = await openVerb('ines', 'reset password')
    await fireEvent.click(btn(row(people, 'bo'), 'remove'))
    expect(within(people).getAllByLabelText('Your password')).toHaveLength(1)
    expect(within(r).queryByLabelText('Your password')).toBeNull()
  })
})
