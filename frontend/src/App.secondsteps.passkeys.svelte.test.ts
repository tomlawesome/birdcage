// #276 slice 2: the Passkeys sheet (scenes passkey-none, passkey-add, passkey-add-fresh, passkey-remove, passkey-remove-last).
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { deferred } from './door/testkit'
import { jsonReply, problem, stubBrowser, stubCredentials } from './door/testkit'
import { CODES, FakeEventSource, alertText, button, choose, dialog, input, shell, type } from './App.secondsteps.kit'

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

const LAPTOP = { id: 'pk1', name: 'this laptop', createdAt: '2026-09-03T10:00:00Z', lastUsedAt: '2026-12-02T10:00:00Z' }
const PHONE = { id: 'pk2', name: 'phone', createdAt: '2026-09-09T10:00:00Z' }
const WORK = { id: 'pk3', name: 'work laptop', createdAt: '2026-12-04T10:00:00Z' }
const BEGIN = { publicKey: { challenge: 'AQID', rp: { name: 'b' }, user: { id: 'AQID', name: 'wren', displayName: 'wren' }, pubKeyCredParams: [] } }
const REMOVE_LAST_LEAD = 'This is your only second step. Removing it signs you out, and you add a new one at your next sign-in.'

const list = (...rows: unknown[]) => ({ 'GET /api/auth/passkeys': jsonReply(rows) })
const two = (over: Record<string, unknown> = {}) => ({ hasTOTP: true, passkeys: { count: 2, status: 'ready' }, ...over })

async function open(over: Record<string, unknown>, routes: Record<string, any>) {
  const ctx = await shell(over, routes)
  await choose(ctx.chip, 'Passkeys')
  const sheet = await dialog('Passkeys')
  return { ...ctx, sheet }
}

describe('passkeys: the list', () => {
  it('lists each passkey by name with its facts, and the footer', async () => {
    const { sheet } = await open(two(), list(LAPTOP, PHONE))
    expect(await within(sheet).findByText('this laptop')).toBeTruthy()
    expect(within(sheet).getByText('phone')).toBeTruthy()
    expect(sheet.textContent).toMatch(/added 3 Sep/)
    expect(sheet.textContent).toMatch(/added 9 Sep/)
    expect(sheet.textContent).toMatch(/never used/)
    expect(sheet.textContent).toContain('Authenticator app: on')
    expect(within(sheet).getAllByRole('button', { name: 'remove' })).toHaveLength(2)
  })

  it('says No passkeys. when there are none, and still offers + add passkey', async () => {
    const { sheet } = await open({ hasTOTP: true, passkeys: { count: 0, status: 'ready' } }, list())
    expect(await within(sheet).findByText('No passkeys.')).toBeTruthy()
    expect(button(sheet, /^\+ add passkey/)).toBeTruthy()
  })
})

describe('passkeys: add (password asked)', () => {
  it('opens a form with Name and Password, cancel and Add passkey, and sends nothing yet', async () => {
    const { server, sheet } = await open(two(), list(LAPTOP, PHONE))
    await fireEvent.click(await within(sheet).findByRole('button', { name: /^\+ add passkey/ }))
    expect(input(sheet, 'Name')).toBeTruthy()
    expect(input(sheet, 'Password').type).toBe('password')
    expect(button(sheet, 'Add passkey')).toBeTruthy()
    expect(button(sheet, 'cancel')).toBeTruthy()
    expect(server.to('POST', '/api/auth/passkeys/register/begin')).toHaveLength(0)
  })

  it('adds: begin with the password, the browser makes the credential, finish with credential and name, list refreshed', async () => {
    const creds = stubCredentials()
    const { server, sheet } = await open(two(), {
      'GET /api/auth/passkeys': [jsonReply([LAPTOP, PHONE]), jsonReply([LAPTOP, PHONE, WORK])],
      'POST /api/auth/passkeys/register/begin': jsonReply(BEGIN),
      'POST /api/auth/passkeys/register/finish': jsonReply({ passkey: WORK }),
    })
    await fireEvent.click(await within(sheet).findByRole('button', { name: /^\+ add passkey/ }))
    await type(input(sheet, 'Name'), 'work laptop')
    await type(input(sheet, 'Password'), 'pw-fake-1')
    await fireEvent.click(button(sheet, 'Add passkey'))
    await waitFor(() => expect(server.to('POST', '/api/auth/passkeys/register/finish')).toHaveLength(1))
    expect(server.to('POST', '/api/auth/passkeys/register/begin')[0].body).toEqual({ password: 'pw-fake-1' })
    expect(creds.create).toHaveBeenCalledTimes(1)
    const fin = server.to('POST', '/api/auth/passkeys/register/finish')[0].body as Record<string, unknown>
    expect(fin.name).toBe('work laptop')
    expect(fin.credential).toBeTruthy()
    expect(await within(sheet).findByText('work laptop')).toBeTruthy()
  })

  it('cancel closes the form and sends nothing', async () => {
    const { server, sheet } = await open(two(), list(LAPTOP, PHONE))
    await fireEvent.click(await within(sheet).findByRole('button', { name: /^\+ add passkey/ }))
    await fireEvent.click(button(sheet, 'cancel'))
    expect(within(sheet).queryByLabelText('Name', { selector: 'input' })).toBeNull()
    expect(server.to('POST', '/api/auth/passkeys/register/begin')).toHaveLength(0)
    expect(screen.getByRole('dialog', { name: 'Passkeys' })).toBeTruthy()
  })

  it('a refused password says why in an alert and adds nothing', async () => {
    stubCredentials()
    const { server, sheet } = await open(two(), { ...list(LAPTOP), 'POST /api/auth/passkeys/register/begin': problem('invalid-credentials', 401, 'incorrect password') })
    await fireEvent.click(await within(sheet).findByRole('button', { name: /^\+ add passkey/ }))
    await type(input(sheet, 'Name'), 'work laptop')
    await type(input(sheet, 'Password'), 'wrong')
    await fireEvent.click(button(sheet, 'Add passkey'))
    expect(await alertText(sheet)).toMatch(/password/i)
    expect(server.to('POST', '/api/auth/passkeys/register/finish')).toHaveLength(0)
  })
})

describe('passkeys: add (passwordFresh)', () => {
  it('passwordFresh true: the form is Name only, cancel and Add passkey', async () => {
    const { sheet } = await open(two({ passwordFresh: true }), list(LAPTOP, PHONE))
    await fireEvent.click(await within(sheet).findByRole('button', { name: /^\+ add passkey/ }))
    expect(input(sheet, 'Name')).toBeTruthy()
    expect(sheet.querySelector('input[type="password"]')).toBeNull()
    expect(button(sheet, 'cancel')).toBeTruthy()
    expect(button(sheet, 'Add passkey')).toBeTruthy()
  })

  it('passwordFresh true: begin is sent without a password', async () => {
    stubCredentials()
    const { server, sheet } = await open(two({ passwordFresh: true }), {
      ...list(LAPTOP),
      'POST /api/auth/passkeys/register/begin': jsonReply(BEGIN),
      'POST /api/auth/passkeys/register/finish': jsonReply({ passkey: WORK }),
    })
    await fireEvent.click(await within(sheet).findByRole('button', { name: /^\+ add passkey/ }))
    await type(input(sheet, 'Name'), 'work laptop')
    await fireEvent.click(button(sheet, 'Add passkey'))
    await waitFor(() => expect(server.to('POST', '/api/auth/passkeys/register/begin')).toHaveLength(1))
    expect(server.to('POST', '/api/auth/passkeys/register/begin')[0].body ?? {}).not.toHaveProperty('password')
  })

  for (const [label, over] of [['false', { passwordFresh: false }], ['absent', {}]] as const) {
    it(`passwordFresh ${label}: the password is asked for in the form`, async () => {
      const { sheet } = await open(two(over), list(LAPTOP))
      await fireEvent.click(await within(sheet).findByRole('button', { name: /^\+ add passkey/ }))
      expect(input(sheet, 'Password')).toBeTruthy()
    })
  }

  it('a 401 password-required from begin leads back to asking for the password, and sends no passkey', async () => {
    stubCredentials()
    const { server, sheet } = await open(two({ passwordFresh: true }), {
      ...list(LAPTOP),
      'POST /api/auth/passkeys/register/begin': problem('password-required', 401, 'enter your password to continue'),
    })
    await fireEvent.click(await within(sheet).findByRole('button', { name: /^\+ add passkey/ }))
    await type(input(sheet, 'Name'), 'work laptop')
    await fireEvent.click(button(sheet, 'Add passkey'))
    expect(await within(sheet).findByLabelText('Password', { selector: 'input' })).toBeTruthy()
    expect(server.to('POST', '/api/auth/passkeys/register/finish')).toHaveLength(0)
    expect((input(sheet, 'Name') as HTMLInputElement).value).toBe('work laptop')
  })
})

describe('passkeys: remove', () => {
  async function toRemove(over: Record<string, unknown>, rows: unknown[], routes: Record<string, any> = {}) {
    const ctx = await open(over, { ...list(...rows), ...routes })
    const removes = await within(ctx.sheet).findAllByRole('button', { name: 'remove' })
    await fireEvent.click(removes[removes.length - 1])
    return ctx
  }

  it('asks for the Password with Remove passkey and no warning when another second step remains', async () => {
    const { sheet } = await toRemove(two(), [LAPTOP, PHONE])
    expect(input(sheet, 'Password')).toBeTruthy()
    expect(button(sheet, 'Remove passkey')).toBeTruthy()
    expect(sheet.textContent).not.toContain('This is your only second step')
  })

  it('DELETEs /api/auth/passkeys/{id} with the password and the row goes', async () => {
    const { server, sheet } = await toRemove(two(), [LAPTOP, PHONE], {
      'GET /api/auth/passkeys': [jsonReply([LAPTOP, PHONE]), jsonReply([LAPTOP])],
      'DELETE /api/auth/passkeys/pk2': jsonReply({ removed: true, signedOut: false }),
    })
    await type(input(sheet, 'Password'), 'pw-fake-1')
    await fireEvent.click(button(sheet, 'Remove passkey'))
    await waitFor(() => expect(server.to('DELETE', '/api/auth/passkeys/pk2')).toHaveLength(1))
    expect(server.to('DELETE', '/api/auth/passkeys/pk2')[0].body).toEqual({ password: 'pw-fake-1' })
    await waitFor(() => expect(within(sheet).queryByText('phone')).toBeNull())
    expect(within(sheet).getByText('this laptop')).toBeTruthy()
  })

  it('removing your only second step states the consequence before the button', async () => {
    const { sheet } = await toRemove({ hasTOTP: false, passkeys: { count: 1, status: 'ready' } }, [LAPTOP])
    expect(sheet.textContent?.replace(/\s+/g, ' ')).toContain(REMOVE_LAST_LEAD)
    expect(button(sheet, 'Remove passkey')).toBeTruthy()
  })

  it('a refused password says why in an alert and the row stays', async () => {
    const { sheet } = await toRemove(two(), [LAPTOP, PHONE], { 'DELETE /api/auth/passkeys/pk2': problem('invalid-credentials', 401, 'incorrect password') })
    await type(input(sheet, 'Password'), 'wrong')
    await fireEvent.click(button(sheet, 'Remove passkey'))
    expect(await alertText(sheet)).toMatch(/password/i)
    expect(within(sheet).getByText('phone')).toBeTruthy()
  })

  it('a 409 (the only passkey that can sign an admin in) is refused with an alert and the row stays', async () => {
    const { sheet } = await toRemove(two(), [LAPTOP, PHONE], { 'DELETE /api/auth/passkeys/pk2': problem('conflict', 409, 'cannot remove') })
    await type(input(sheet, 'Password'), 'pw-fake-1')
    await fireEvent.click(button(sheet, 'Remove passkey'))
    expect((await alertText(sheet))?.length).toBeGreaterThan(0)
    expect(within(sheet).getByText('phone')).toBeTruthy()
  })
})

describe('passkeys the server cannot make here (#276: remove still works)', () => {
  for (const status of ['ip', 'insecure']) {
    it(`status ${status}, one passkey: the Passkeys item is shown, the sheet lists it, remove works, and there is no + add passkey`, async () => {
      const { server, sheet } = await open({ hasTOTP: true, passkeys: { count: 1, status } }, {
        'GET /api/auth/passkeys': [jsonReply([LAPTOP]), jsonReply([])],
        'DELETE /api/auth/passkeys/pk1': jsonReply({ removed: true, signedOut: false }),
      })
      expect(await within(sheet).findByText('this laptop')).toBeTruthy()
      expect(within(sheet).queryByRole('button', { name: /add passkey/i })).toBeNull()
      await fireEvent.click(within(sheet).getByRole('button', { name: 'remove' }))
      await type(input(sheet, 'Password'), 'pw-fake-1')
      await fireEvent.click(button(sheet, 'Remove passkey'))
      await waitFor(() => expect(server.to('DELETE', '/api/auth/passkeys/pk1')).toHaveLength(1))
      expect(server.to('DELETE', '/api/auth/passkeys/pk1')[0].body).toEqual({ password: 'pw-fake-1' })
    })
  }

  it('status ip, no passkeys: there is no Passkeys item', async () => {
    const { chip } = await shell({ hasTOTP: true, passkeys: { count: 0, status: 'ip' } })
    await fireEvent.click(chip)
    await screen.findByRole('menu')
    expect(screen.queryByRole('menuitem', { name: /passkeys/i })).toBeNull()
  })
})

describe('review gaps (#276 slice 2): passkeys', () => {
  it('the first second step: finish answers ten codes on hold, they are shown, and I have saved these confirms', async () => {
    stubCredentials()
    const { server, sheet } = await open({ hasTOTP: false, passkeys: { count: 0, status: 'ready' }, passwordFresh: true }, {
      ...list(),
      'POST /api/auth/passkeys/register/begin': jsonReply(BEGIN),
      'POST /api/auth/passkeys/register/finish': jsonReply({ passkey: WORK, recoveryCodes: CODES, pendingConfirmation: true }),
      'POST /api/auth/recovery-codes/confirm': jsonReply({ confirmed: true, factor: 'passkey' }),
    })
    await fireEvent.click(await within(sheet).findByRole('button', { name: /^\+ add passkey/ }))
    await type(input(sheet, 'Name'), 'work laptop')
    await fireEvent.click(button(sheet, 'Add passkey'))
    const codes = await dialog('Recovery codes')
    for (const c of CODES) expect(codes.textContent).toContain(c)
    await fireEvent.click(button(codes, 'I have saved these'))
    await waitFor(() => expect(server.to('POST', '/api/auth/recovery-codes/confirm')).toHaveLength(1))
  })

  it('closing the sheet with Escape while the browser prompt is pending: finish is not sent', async () => {
    const creds = stubCredentials()
    const gate = deferred<unknown>()
    creds.create.mockImplementation((() => gate.promise) as never)
    const { server, sheet } = await open(two({ passwordFresh: true }), {
      ...list(LAPTOP),
      'POST /api/auth/passkeys/register/begin': jsonReply(BEGIN),
      'POST /api/auth/passkeys/register/finish': jsonReply({ passkey: WORK }),
    })
    await fireEvent.click(await within(sheet).findByRole('button', { name: /^\+ add passkey/ }))
    await type(input(sheet, 'Name'), 'work laptop')
    await fireEvent.click(button(sheet, 'Add passkey'))
    await waitFor(() => expect(creds.create).toHaveBeenCalledTimes(1))
    await fireEvent.keyDown(document.activeElement ?? sheet, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    const buf = new Uint8Array([1, 2, 3]).buffer
    gate.resolve({ id: 'x', rawId: buf, type: 'public-key', response: { clientDataJSON: buf, attestationObject: buf, getTransports: () => [] }, getClientExtensionResults: () => ({}) })
    await new Promise((r) => setTimeout(r, 50))
    expect(server.to('POST', '/api/auth/passkeys/register/finish')).toHaveLength(0)
  })
})
