// #276 slice 3: people on the settings page -- the list, the sentences that stand in for verbs, letting someone
// in, making an admin and stopping being one. Words: docs/design/concepts/round-28/gen.py and round-26/gen.py.
// Server shapes: gauntlet v0.4.8 gate/users_handler.go and the first note on #276.
// Decided here (spec silent): each person is a role="listitem" in a list inside the region "people"; the roles
// read `admin` and `can only look` (gauntlet's user and viewer both); a verb that opens a form and the form's
// confirm may share a name (the confirm is the later button); opening a row closes any other open row.
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { deferred, jsonReply, problem, stubBrowser, stubCredentials } from './door/testkit'
import { ADMIN_PW, AVERY, BO, CODE, EXPIRES, FakeEventSource, INES, MARIT, MARIT_ADMIN, THREE, alertIn, btn, field, lastBtn, row, settings, squash, stubClipboard, type } from './App.settings.kit'

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

const ADMIN_NOTE = 'Admins can change settings, people and keys.'
const LETIN_NOTE = 'You get a one-time code to give them.'
const reset = (id: string) => `/api/auth/users/${id}/reset-password`
const verbs = (r: HTMLElement) => within(r).queryAllByRole('button').map((b) => squash(b.textContent))

describe('the list', () => {
  it('GETs /api/auth/users and shows each person by name', async () => {
    const { server, people } = await settings()
    expect(server.to('GET', '/api/auth/users')).toHaveLength(1)
    for (const n of ['avery', 'ines', 'bo']) expect(within(people).getByText(n)).toBeTruthy()
    expect(within(people).getAllByRole('listitem')).toHaveLength(3)
  })

  it('reads the two kinds of people as `admin` and `can only look` (gauntlet user and viewer both)', async () => {
    const { people } = await settings()
    expect(row(people, 'avery').textContent).toContain('admin')
    expect(row(people, 'ines').textContent).toContain('can only look')
    expect(row(people, 'bo').textContent).toContain('can only look')
    expect(people.textContent).not.toMatch(/\bviewer\b|\buser\b/)
  })

  it('tags an authenticator app only on who has one, and says `never signed in` when there is no last login', async () => {
    const { people } = await settings()
    expect(row(people, 'ines').textContent).toContain('authenticator app')
    expect(row(people, 'bo').textContent).not.toContain('authenticator app')
    expect(row(people, 'bo').textContent).toContain('never signed in')
  })

  it('offers each other person their verbs, in the mock-up order, and `clear second steps` only where they have one', async () => {
    const { people } = await settings()
    expect(verbs(row(people, 'ines'))).toEqual(['make admin', 'reset password', 'clear second steps', 'remove'])
    expect(verbs(row(people, 'bo'))).toEqual(['make admin', 'reset password', 'remove'])
  })

  it('an admin who is not you has `revoke admin` in place of `make admin`', async () => {
    const { people } = await settings([AVERY, MARIT_ADMIN, INES, BO])
    expect(verbs(row(people, 'marit'))).toEqual(['revoke admin', 'reset password', 'clear second steps', 'remove'])
  })

  it('has `+ add person` at the foot of the list', async () => {
    const { people } = await settings()
    expect(btn(people, /^\+ add person/)).toBeTruthy()
  })
})

describe('the last admin and yourself: a sentence in place of the verbs', () => {
  it('you, the only admin: your row says `the only admin` and has no buttons at all', async () => {
    const { people } = await settings()
    const me = row(people, 'avery')
    expect(me.textContent).toContain('you')
    expect(me.textContent).toContain('the only admin')
    expect(within(me).queryAllByRole('button')).toHaveLength(0)
  })

  it('you, one of two admins: your row says `your account is in the menu, top right` and has no buttons', async () => {
    const { people } = await settings([AVERY, MARIT_ADMIN, INES, BO])
    const me = row(people, 'avery')
    expect(me.textContent).toContain('your account is in the menu, top right')
    expect(me.textContent).not.toContain('the only admin')
    expect(within(me).queryAllByRole('button')).toHaveLength(0)
  })

  it('never a disabled button: no verb anywhere is disabled while the list is at rest', async () => {
    const { people } = await settings()
    for (const b of within(people).getAllByRole('button')) expect((b as HTMLButtonElement).disabled).toBe(false)
  })
})

describe('let someone in', () => {
  const open = async (users: unknown[] = THREE, routes: Record<string, any> = {}, over: Record<string, unknown> = {}) => {
    const ctx = await settings(users, routes, over)
    await fireEvent.click(btn(ctx.people, /^\+ add person/))
    return ctx
  }

  it('opens a form headed `Add person`: Name, a Role choice defaulting to `can only look`, Your password, the note, cancel and `add person`; sends nothing yet', async () => {
    const { server, people } = await open()
    expect(within(people).getByText('Add person')).toBeTruthy()
    expect(field(people, 'Name').type).toBe('text')
    expect(within(people).getByRole('radio', { name: 'can only look' })).toHaveProperty('checked', true)
    expect(within(people).getByRole('radio', { name: 'admin' })).toHaveProperty('checked', false)
    expect(field(people, 'Your password').type).toBe('password')
    expect(within(people).queryByLabelText('Authenticator code')).toBeNull()
    expect(people.textContent).toContain(LETIN_NOTE)
    expect(people.textContent).not.toContain(ADMIN_NOTE)
    expect(btn(people, 'cancel')).toBeTruthy()
    expect(btn(people, 'add person')).toBeTruthy()
    expect(server.to('POST', '/api/auth/users')).toHaveLength(0)
  })

  it('a first password is never asked for: the new person gets a one-time code instead', async () => {
    const { people } = await open()
    expect(within(people).queryByLabelText(/first password|their password|^password$/i)).toBeNull()
  })

  it('choosing admin adds `Authenticator code`, the second note and renames the button `add marit as admin`', async () => {
    const { people } = await open()
    await type(field(people, 'Name'), 'marit')
    await fireEvent.click(within(people).getByRole('radio', { name: 'admin' }))
    expect(field(people, 'Authenticator code')).toBeTruthy()
    expect(people.textContent).toContain(ADMIN_NOTE)
    expect(btn(people, 'add marit as admin')).toBeTruthy()
  })

  it('creates a can-only-look person: POST /api/auth/users with a name, role viewer and a generated password; then resets it with your password for the one-time code', async () => {
    const { server, people } = await open(
      [[AVERY, INES, BO], [AVERY, INES, BO, MARIT]] as unknown as unknown[],
      { 'POST /api/auth/users': jsonReply({ username: 'marit', role: 'viewer', heldForPasskey: false }, 201), ['POST ' + reset('u4')]: jsonReply({ username: 'marit', code: CODE, expiresAt: EXPIRES }) },
    )
    await type(field(people, 'Name'), 'marit')
    await type(field(people, 'Your password'), ADMIN_PW)
    await fireEvent.click(btn(people, 'add person'))
    const sheet = await screen.findByRole('dialog', { name: 'One-time code for marit' })
    expect(sheet.textContent).toContain(CODE)
    const made = server.to('POST', '/api/auth/users')
    expect(made).toHaveLength(1)
    const body = made[0].body as Record<string, unknown>
    expect(body.username).toBe('marit')
    expect(body.role).toBe('viewer')
    expect(typeof body.password).toBe('string')
    expect((body.password as string).length).toBeGreaterThanOrEqual(16)
    expect(body.password).not.toBe(ADMIN_PW)
    expect(body).not.toHaveProperty('adminPassword')
    expect(made[0].headers['x-requested-with']).toBe('birdcage')
    const r = server.to('POST', reset('u4'))
    expect(r).toHaveLength(1)
    expect(r[0].body).toEqual({ password: ADMIN_PW })
  })

  it('creates an admin: role admin with your password and code as adminPassword and adminCode', async () => {
    const { server, people } = await open(
      [[AVERY, INES, BO], [AVERY, INES, BO, MARIT_ADMIN]] as unknown as unknown[],
      { 'POST /api/auth/users': jsonReply({ username: 'marit', role: 'admin', heldForPasskey: false }, 201), ['POST ' + reset('u4')]: jsonReply({ username: 'marit', code: CODE, expiresAt: EXPIRES }) },
    )
    await type(field(people, 'Name'), 'marit')
    await fireEvent.click(within(people).getByRole('radio', { name: 'admin' }))
    await type(field(people, 'Your password'), ADMIN_PW)
    await type(field(people, 'Authenticator code'), '123456')
    await fireEvent.click(btn(people, 'add marit as admin'))
    await screen.findByRole('dialog', { name: 'One-time code for marit' })
    const body = server.to('POST', '/api/auth/users')[0].body as Record<string, unknown>
    expect(body).toMatchObject({ username: 'marit', role: 'admin', adminPassword: ADMIN_PW, adminCode: '123456' })
  })

  it('an admin whose second step is a passkey: no code field; the passkey is the proof (step-up begin, then adminAssertion)', async () => {
    stubCredentials()
    const options = { publicKey: { challenge: 'AQID', rpId: 'localhost', allowCredentials: [] } }
    const { server, people } = await open(
      [[AVERY, INES, BO], [AVERY, INES, BO, MARIT_ADMIN]] as unknown as unknown[],
      {
        'POST /api/auth/step-up/passkey/begin': jsonReply(options),
        'POST /api/auth/users': jsonReply({ username: 'marit', role: 'admin', heldForPasskey: false }, 201),
        ['POST ' + reset('u4')]: jsonReply({ username: 'marit', code: CODE, expiresAt: EXPIRES }),
      },
      { hasTOTP: false, passkeys: { count: 1, status: 'ready' } },
    )
    await type(field(people, 'Name'), 'marit')
    await fireEvent.click(within(people).getByRole('radio', { name: 'admin' }))
    expect(within(people).queryByLabelText('Authenticator code')).toBeNull()
    await type(field(people, 'Your password'), ADMIN_PW)
    await fireEvent.click(btn(people, 'add marit as admin'))
    await screen.findByRole('dialog', { name: 'One-time code for marit' })
    expect(server.to('POST', '/api/auth/step-up/passkey/begin')).toHaveLength(1)
    const body = server.to('POST', '/api/auth/users')[0].body as Record<string, unknown>
    expect(body.adminPassword).toBe(ADMIN_PW)
    expect(body).toHaveProperty('adminAssertion')
    expect(body).not.toHaveProperty('adminCode')
  })

  it('an empty name or password sends nothing and says so with role="alert"', async () => {
    const { server, people } = await open()
    await fireEvent.click(btn(people, 'add person'))
    expect(await alertIn(people)).toBeTruthy()
    expect(server.to('POST', '/api/auth/users')).toHaveLength(0)
  })

  it('while it is in flight the button is disabled and a second press sends nothing', async () => {
    const hold = deferred<Response>()
    const { server, people } = await open(THREE, { 'POST /api/auth/users': () => hold.promise })
    await type(field(people, 'Name'), 'marit')
    await type(field(people, 'Your password'), ADMIN_PW)
    const go = btn(people, 'add person')
    await fireEvent.click(go)
    await waitFor(() => expect(go.disabled).toBe(true))
    await fireEvent.click(go)
    expect(server.to('POST', '/api/auth/users')).toHaveLength(1)
    hold.resolve(problem('conflict', 409, 'username taken'))
  })

  it('a refusal says why with role="alert", keeps the form open as typed and shows no code', async () => {
    const { people } = await open(THREE, { 'POST /api/auth/users': problem('conflict', 409, 'that username is already taken') })
    await type(field(people, 'Name'), 'ines')
    await type(field(people, 'Your password'), ADMIN_PW)
    await fireEvent.click(btn(people, 'add person'))
    expect(await alertIn(people)).toBe('That username is already taken.')
    expect(field(people, 'Name').value).toBe('ines')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('a wrong password for the admin proof says so and creates nothing more', async () => {
    const { server, people } = await open(THREE, { 'POST /api/auth/users': problem('invalid-credentials', 401, 'incorrect password') })
    await type(field(people, 'Name'), 'marit')
    await type(field(people, 'Your password'), 'wrong')
    await fireEvent.click(btn(people, 'add person'))
    expect(await alertIn(people)).toMatch(/password/i)
    expect(server.to('POST', reset('u4'))).toHaveLength(0)
  })
})

describe('the one-time code sheet (shown once)', () => {
  async function made() {
    const clip = stubClipboard()
    const ctx = await settings(
      [[AVERY, INES, BO], [AVERY, INES, BO, MARIT]] as unknown as unknown[],
      { 'POST /api/auth/users': jsonReply({ username: 'marit', role: 'viewer', heldForPasskey: false }, 201), ['POST ' + reset('u4')]: jsonReply({ username: 'marit', code: CODE, expiresAt: EXPIRES }) },
    )
    await fireEvent.click(btn(ctx.people, /^\+ add person/))
    await type(field(ctx.people, 'Name'), 'marit')
    await type(field(ctx.people, 'Your password'), ADMIN_PW)
    await fireEvent.click(btn(ctx.people, 'add person'))
    const sheet = await screen.findByRole('dialog', { name: 'One-time code for marit' })
    return { ...ctx, sheet, clip }
  }

  it('shows the code, the line `marit signs in with it. Works once, within 24 hours.`, the note, Copy and Done', async () => {
    const { sheet } = await made()
    expect(sheet.textContent).toContain(CODE)
    expect(squash(sheet.textContent)).toContain('marit signs in with it. Works once, within 24 hours.')
    expect(squash(sheet.textContent)).toContain('Not shown again. If it is lost, reset their password.')
    expect(btn(sheet, 'Copy')).toBeTruthy()
    expect(btn(sheet, 'Done')).toBeTruthy()
  })

  it('Copy puts exactly the code on the clipboard', async () => {
    const { sheet, clip } = await made()
    await fireEvent.click(btn(sheet, 'Copy'))
    expect(clip).toHaveBeenCalledWith(CODE)
  })

  it('Done closes it; the code is nowhere on the page and the new person is in the list', async () => {
    const { sheet, people } = await made()
    await fireEvent.click(btn(sheet, 'Done'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(document.body.textContent).not.toContain(CODE)
    expect(within(people).getByText('marit')).toBeTruthy()
  })

  it('Escape closes it too, and the code does not come back', async () => {
    const { sheet } = await made()
    await fireEvent.keyDown(sheet, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(document.body.textContent).not.toContain(CODE)
  })
})

describe('make admin (asks for your password and a code)', () => {
  const open = async (over: Record<string, unknown> = {}, routes: Record<string, any> = {}) => {
    const ctx = await settings(THREE, routes, over)
    const r = row(ctx.people, 'ines')
    await fireEvent.click(btn(r, 'make admin'))
    return { ...ctx, r }
  }

  it('opens `Make ines an admin` with Your password and Authenticator code, the note and a `make admin` confirm; sends nothing yet', async () => {
    const { server, r } = await open()
    expect(r.textContent).toContain('Make ines an admin')
    expect(field(r, 'Your password').type).toBe('password')
    expect(field(r, 'Authenticator code')).toBeTruthy()
    expect(squash(r.textContent)).toContain(ADMIN_NOTE)
    expect(lastBtn(r, 'make admin')).toBeTruthy()
    expect(server.to('PUT', '/api/auth/users/u2/role')).toHaveLength(0)
  })

  it('PUTs /api/auth/users/{id}/role {role:"admin", password, code}, then the list is read again', async () => {
    const { server, people, r } = await open({}, { 'PUT /api/auth/users/u2/role': jsonReply({ username: 'ines', role: 'admin' }) })
    await type(field(r, 'Your password'), ADMIN_PW)
    await type(field(r, 'Authenticator code'), '123456')
    await fireEvent.click(lastBtn(r, 'make admin'))
    await waitFor(() => expect(server.to('PUT', '/api/auth/users/u2/role')).toHaveLength(1))
    expect(server.to('PUT', '/api/auth/users/u2/role')[0].body).toEqual({ role: 'admin', password: ADMIN_PW, code: '123456' })
    await waitFor(() => expect(server.to('GET', '/api/auth/users').length).toBeGreaterThan(1))
    expect(people).toBeTruthy()
  })

  it('when your second step is a passkey there is no code field: the passkey is the proof (assertion)', async () => {
    stubCredentials()
    const options = { publicKey: { challenge: 'AQID', rpId: 'localhost', allowCredentials: [] } }
    const { server, r } = await open(
      { hasTOTP: false, passkeys: { count: 1, status: 'ready' } },
      { 'POST /api/auth/step-up/passkey/begin': jsonReply(options), 'PUT /api/auth/users/u2/role': jsonReply({ username: 'ines', role: 'admin' }) },
    )
    expect(within(r).queryByLabelText('Authenticator code')).toBeNull()
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'make admin'))
    await waitFor(() => expect(server.to('PUT', '/api/auth/users/u2/role')).toHaveLength(1))
    expect(server.to('POST', '/api/auth/step-up/passkey/begin')).toHaveLength(1)
    const body = server.to('PUT', '/api/auth/users/u2/role')[0].body as Record<string, unknown>
    expect(body).toMatchObject({ role: 'admin', password: ADMIN_PW })
    expect(body).toHaveProperty('assertion')
    expect(body).not.toHaveProperty('code')
  })

  it('a refused code says why with role="alert" and keeps the form open as typed', async () => {
    const { r } = await open({}, { 'PUT /api/auth/users/u2/role': problem('invalid-credentials', 401, 'incorrect password or code') })
    await type(field(r, 'Your password'), ADMIN_PW)
    await type(field(r, 'Authenticator code'), '000000')
    await fireEvent.click(lastBtn(r, 'make admin'))
    expect(await alertIn(r)).toBe('Incorrect password or code.')
    expect(field(r, 'Authenticator code').value).toBe('000000')
  })

  it('empty fields send nothing', async () => {
    const { server, r } = await open()
    await fireEvent.click(lastBtn(r, 'make admin'))
    expect(await alertIn(r)).toBeTruthy()
    expect(server.to('PUT', '/api/auth/users/u2/role')).toHaveLength(0)
  })
})

describe('revoke admin (stop being an admin: no password asked)', () => {
  const open = async (routes: Record<string, any> = {}) => {
    const ctx = await settings([AVERY, MARIT_ADMIN, INES, BO], routes)
    const r = row(ctx.people, 'marit')
    await fireEvent.click(btn(r, 'revoke admin'))
    return { ...ctx, r }
  }

  it("opens `Revoke marit's admin role` with the note and no field", async () => {
    const { r } = await open()
    expect(squash(r.textContent)).toContain("Revoke marit's admin role")
    expect(squash(r.textContent)).toContain('marit can only look after this, and is signed out everywhere.')
    expect(within(r).queryAllByLabelText(/.*/, { selector: 'input' })).toHaveLength(0)
  })

  it('PUTs the role route with role viewer and nothing else', async () => {
    const { server, r } = await open({ 'PUT /api/auth/users/u4/role': jsonReply({ username: 'marit', role: 'viewer' }) })
    await fireEvent.click(lastBtn(r, 'revoke admin'))
    await waitFor(() => expect(server.to('PUT', '/api/auth/users/u4/role')).toHaveLength(1))
    expect(server.to('PUT', '/api/auth/users/u4/role')[0].body).toEqual({ role: 'viewer' })
  })

  it('the last admin refusal (409 last-admin) says why with role="alert"', async () => {
    const { r } = await open({ 'PUT /api/auth/users/u4/role': problem('last-admin', 409, 'cannot demote the last administrator') })
    await fireEvent.click(lastBtn(r, 'revoke admin'))
    expect(await alertIn(r)).toBe('Cannot demote the last administrator.')
  })
})
