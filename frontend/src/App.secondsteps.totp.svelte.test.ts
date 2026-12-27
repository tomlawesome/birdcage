// #276 slice 2: authenticator app (scenes auth-start, QR sheet, auth-off-kept, last step) and recovery codes (codes-start, codes).
// Words: docs/design/concepts/round-28/gen.py and round-26/gen.py, round-25/gen.py.
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { PASSKEY_BUSY } from './door/messages'
import { CONFLICT } from './account/messages'
import { deferred, jsonReply, problem, stubBrowser } from './door/testkit'
import { CODES, FakeEventSource, SECRET, URI, alertText, button, choose, dialog, input, shell, stubClipboard, type } from './App.secondsteps.kit'

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

const enrol = () => jsonReply({ uri: URI, secret: SECRET })
const TOTP_LEAD = 'Scan this with your authenticator app, or type the secret in by hand.'
const TOTP_NOTE = "When the setup is finished, this account is signed out everywhere else. You'll stay signed in here."
const CODES_LEAD = 'Ten recovery codes. Each works once, in place of a code or a passkey, if you lose them. Save them somewhere safe now: this is the only time they are shown.'

async function toQr(over: Record<string, unknown> = {}, routes: Record<string, any> = {}) {
  const ctx = await shell({ hasTOTP: false, ...over }, { 'POST /api/auth/totp/enrol': enrol(), ...routes })
  await choose(ctx.chip, 'Authenticator app')
  const pw = await dialog('Set up authenticator app')
  await type(input(pw, 'Password'), 'pw-fake-1')
  await fireEvent.click(button(pw, 'Continue'))
  const qr = await dialog('Authenticator app')
  return { ...ctx, qr }
}

describe('authenticator app: set up (password asked)', () => {
  it('asks for the Password first, with Continue, and sends nothing until then', async () => {
    const { server, chip } = await shell({ hasTOTP: false }, { 'POST /api/auth/totp/enrol': enrol() })
    await choose(chip, 'Authenticator app')
    const pw = await dialog('Set up authenticator app')
    expect(input(pw, 'Password').type).toBe('password')
    expect(button(pw, 'Continue')).toBeTruthy()
    expect(server.to('POST', '/api/auth/totp/enrol')).toHaveLength(0)
  })

  it('POSTs /api/auth/totp/enrol with the password', async () => {
    const { server } = await toQr()
    const c = server.to('POST', '/api/auth/totp/enrol')
    expect(c).toHaveLength(1)
    expect(c[0].body).toEqual({ password: 'pw-fake-1' })
    expect(c[0].headers['x-requested-with']).toBe('birdcage')
  })

  it('a refused password says why in an alert and stays on the password step', async () => {
    const { chip } = await shell({ hasTOTP: false }, { 'POST /api/auth/totp/enrol': problem('invalid-credentials', 401, 'incorrect password') })
    await choose(chip, 'Authenticator app')
    const pw = await dialog('Set up authenticator app')
    await type(input(pw, 'Password'), 'wrong')
    await fireEvent.click(button(pw, 'Continue'))
    expect(await alertText(pw)).toMatch(/password/i)
    expect(screen.queryByRole('dialog', { name: 'Authenticator app' })).toBeNull()
  })
})

describe('authenticator app: the QR sheet and confirming', () => {
  it('shows the QR, the secret in groups of four, the code field, Confirm and the note', async () => {
    const { qr } = await toQr()
    expect(qr.textContent).toContain(TOTP_LEAD)
    expect(qr.querySelector('canvas, svg, img, [role="img"]')).not.toBeNull()
    expect(qr.textContent?.replace(/\s+/g, ' ')).toContain('JBSW Y3DP EHPK 3PXP')
    expect(input(qr, 'Code from the app')).toBeTruthy()
    expect(button(qr, 'Confirm')).toBeTruthy()
    expect(qr.textContent).toContain(TOTP_NOTE)
  })

  it('a typed code confirms: POST /api/auth/totp/confirm {code}, then the sheet closes', async () => {
    const { server, qr } = await toQr({ passkeys: { count: 1, status: 'ready' } }, { 'POST /api/auth/totp/confirm': jsonReply({ enabled: true }) })
    await type(input(qr, 'Code from the app'), '123456')
    await fireEvent.click(button(qr, 'Confirm'))
    await waitFor(() => expect(server.to('POST', '/api/auth/totp/confirm')).toHaveLength(1))
    expect(server.to('POST', '/api/auth/totp/confirm')[0].body).toEqual({ code: '123456' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('a refused code says why in an alert and the sheet stays, with the QR still there', async () => {
    const { qr } = await toQr({}, { 'POST /api/auth/totp/confirm': problem('invalid-credentials', 401, 'incorrect code') })
    await type(input(qr, 'Code from the app'), '000000')
    await fireEvent.click(button(qr, 'Confirm'))
    expect(await alertText(qr)).toMatch(/code/i)
    expect(screen.getByRole('dialog', { name: 'Authenticator app' })).toBeTruthy()
    expect(qr.textContent).toContain(TOTP_LEAD)
  })

  it('a code the server calls invalid-request (400) is also refused with an alert', async () => {
    const { qr } = await toQr({}, { 'POST /api/auth/totp/confirm': problem('invalid-request', 400) })
    await type(input(qr, 'Code from the app'), 'abc')
    await fireEvent.click(button(qr, 'Confirm'))
    expect((await alertText(qr))?.length).toBeGreaterThan(0)
    expect(screen.getByRole('dialog', { name: 'Authenticator app' })).toBeTruthy()
  })

  it('the first second step comes back with ten codes on hold: they are shown, and saving them confirms', async () => {
    const { server, qr } = await toQr(
      {},
      {
        'POST /api/auth/totp/confirm': jsonReply({ enabled: true, recoveryCodes: CODES, pendingConfirmation: true }),
        'POST /api/auth/recovery-codes/confirm': jsonReply({ confirmed: true, factor: 'totp' }),
      },
    )
    await type(input(qr, 'Code from the app'), '123456')
    await fireEvent.click(button(qr, 'Confirm'))
    const codes = await dialog('Recovery codes')
    for (const c of CODES) expect(codes.textContent).toContain(c)
    await fireEvent.click(button(codes, 'I have saved these'))
    await waitFor(() => expect(server.to('POST', '/api/auth/recovery-codes/confirm')).toHaveLength(1))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })
})

describe('authenticator app: passwordFresh (gauntlet v0.4.8)', () => {
  it('passwordFresh true: no password is asked, the QR sheet opens directly and enrol is sent without one', async () => {
    const { server, chip } = await shell({ hasTOTP: false, passwordFresh: true }, { 'POST /api/auth/totp/enrol': enrol() })
    await choose(chip, 'Authenticator app')
    const qr = await dialog('Authenticator app')
    expect(screen.queryByRole('dialog', { name: 'Set up authenticator app' })).toBeNull()
    expect(qr.querySelector('input[type="password"]')).toBeNull()
    const c = server.to('POST', '/api/auth/totp/enrol')
    expect(c).toHaveLength(1)
    expect(c[0].body ?? {}).not.toHaveProperty('password')
  })

  for (const [label, over] of [['false', { passwordFresh: false }], ['absent', {}]] as const) {
    it(`passwordFresh ${label}: the password is asked first and enrol waits for it`, async () => {
      const { server, chip } = await shell({ hasTOTP: false, ...over }, { 'POST /api/auth/totp/enrol': enrol() })
      await choose(chip, 'Authenticator app')
      const pw = await dialog('Set up authenticator app')
      expect(input(pw, 'Password')).toBeTruthy()
      expect(server.to('POST', '/api/auth/totp/enrol')).toHaveLength(0)
    })
  }

  it('a 401 password-required from the server leads back to asking for the password, then enrols with it', async () => {
    const { server, chip } = await shell(
      { hasTOTP: false, passwordFresh: true },
      { 'POST /api/auth/totp/enrol': [problem('password-required', 401, 'enter your password to continue'), enrol()] },
    )
    await choose(chip, 'Authenticator app')
    const pw = await dialog('Set up authenticator app')
    await type(input(pw, 'Password'), 'pw-fake-1')
    await fireEvent.click(button(pw, 'Continue'))
    await dialog('Authenticator app')
    const c = server.to('POST', '/api/auth/totp/enrol')
    expect(c).toHaveLength(2)
    expect(c[1].body).toEqual({ password: 'pw-fake-1' })
  })
})

describe('authenticator app: turn off', () => {
  const TITLE = /^Turn off (the )?authenticator app$/

  it('with a passkey remaining it says so, and sends DELETE /api/auth/totp {password}', async () => {
    const { server, chip } = await shell({ hasTOTP: true, passkeys: { count: 1, status: 'ready' } }, { 'DELETE /api/auth/totp': jsonReply({ disabled: true, signedOut: false }) })
    await choose(chip, 'Authenticator app')
    const sheet = await dialog(TITLE)
    expect(sheet.textContent).toContain('Sign-in will still ask for a passkey.')
    expect(sheet.textContent).not.toMatch(/signs you out/i)
    await type(input(sheet, 'Password'), 'pw-fake-1')
    await fireEvent.click(button(sheet, 'Turn off'))
    await waitFor(() => expect(server.to('DELETE', '/api/auth/totp')).toHaveLength(1))
    expect(server.to('DELETE', '/api/auth/totp')[0].body).toEqual({ password: 'pw-fake-1' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('as your only second step its confirm states the consequence: it signs you out, you set one up at next sign-in', async () => {
    const { chip } = await shell({ hasTOTP: true, passkeys: { count: 0, status: 'ready' } })
    await choose(chip, 'Authenticator app')
    const sheet = await dialog(TITLE)
    const text = sheet.textContent?.replace(/\s+/g, ' ') ?? ''
    expect(text).toMatch(/only one/i)
    expect(text).toMatch(/signs you out now/i)
    expect(text).toMatch(/set one up again the next time you sign in/i)
    expect(text).not.toContain('Sign-in will still ask for a passkey.')
    expect(within(sheet).getByRole('button', { name: /^Turn off/ })).toBeTruthy()
  })

  it('a refused password says why in an alert and the sheet stays open', async () => {
    const { chip } = await shell({ hasTOTP: true, passkeys: { count: 1, status: 'ready' } }, { 'DELETE /api/auth/totp': problem('invalid-credentials', 401, 'incorrect password') })
    await choose(chip, 'Authenticator app')
    const sheet = await dialog(TITLE)
    await type(input(sheet, 'Password'), 'wrong')
    await fireEvent.click(button(sheet, /^Turn off/))
    expect(await alertText(sheet)).toMatch(/password/i)
    expect(screen.getByRole('dialog', { name: TITLE })).toBeTruthy()
  })
})

describe('recovery codes', () => {
  it('asks for the password first, with the warning and Generate new codes', async () => {
    const { server, chip } = await shell({ hasTOTP: true }, { 'POST /api/auth/recovery-codes': jsonReply({ recoveryCodes: CODES }) })
    await choose(chip, 'New recovery codes')
    const sheet = await dialog('New recovery codes')
    expect(sheet.textContent).toContain('Your old codes stop working.')
    expect(input(sheet, 'Password')).toBeTruthy()
    expect(button(sheet, 'Generate new codes')).toBeTruthy()
    expect(server.to('POST', '/api/auth/recovery-codes')).toHaveLength(0)
  })

  async function toCodes() {
    const ctx = await shell({ hasTOTP: true }, { 'POST /api/auth/recovery-codes': jsonReply({ recoveryCodes: CODES }) })
    await choose(ctx.chip, 'New recovery codes')
    const sheet = await dialog('New recovery codes')
    await type(input(sheet, 'Password'), 'pw-fake-1')
    await fireEvent.click(button(sheet, 'Generate new codes'))
    const codes = await dialog('Recovery codes')
    return { ...ctx, codes }
  }

  it('POSTs the password, then shows all ten codes with the lead, Copy all and I have saved these', async () => {
    const { server, codes } = await toCodes()
    expect(server.to('POST', '/api/auth/recovery-codes')[0].body).toEqual({ password: 'pw-fake-1' })
    expect(codes.textContent?.replace(/\s+/g, ' ')).toContain(CODES_LEAD)
    for (const c of CODES) expect(codes.textContent).toContain(c)
    expect(button(codes, 'Copy all')).toBeTruthy()
    expect(button(codes, 'I have saved these')).toBeTruthy()
  })

  it('Copy all copies all ten codes', async () => {
    const writeText = stubClipboard()
    const { codes } = await toCodes()
    await fireEvent.click(button(codes, 'Copy all'))
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1))
    const copied = writeText.mock.calls[0][0]
    for (const c of CODES) expect(copied).toContain(c)
  })

  it('they are shown once: after I have saved these the sheet closes and the codes are gone from the page, and a reopen asks for the password again', async () => {
    const { chip, codes } = await toCodes()
    await fireEvent.click(button(codes, 'I have saved these'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(document.body.textContent).not.toContain(CODES[0])
    await choose(chip, 'New recovery codes')
    const again = await dialog('New recovery codes')
    expect(again.textContent).not.toContain(CODES[0])
    expect(input(again, 'Password')).toBeTruthy()
  })

  it('a refused password says why in an alert and shows no codes', async () => {
    const { chip } = await shell({ hasTOTP: true }, { 'POST /api/auth/recovery-codes': problem('invalid-credentials', 401, 'incorrect password') })
    await choose(chip, 'New recovery codes')
    const sheet = await dialog('New recovery codes')
    await type(input(sheet, 'Password'), 'wrong')
    await fireEvent.click(button(sheet, 'Generate new codes'))
    expect(await alertText(sheet)).toMatch(/password/i)
    expect(document.body.textContent).not.toContain(CODES[0])
  })
})

// #235 point 1: while the new-codes request is in flight the sheet cannot be closed; a refusal or a failure
// that brings no codes makes every way of closing work again.
describe('new recovery codes: not closable while the request is in flight (#235)', () => {
  async function inFlight(reply: Promise<Response> | Response) {
    const ctx = await shell({ hasTOTP: true }, { 'POST /api/auth/recovery-codes': () => reply })
    await choose(ctx.chip, 'New recovery codes')
    const sheet = await dialog('New recovery codes')
    await type(input(sheet, 'Password'), 'pw-fake-1')
    await fireEvent.click(button(sheet, 'Generate new codes'))
    await waitFor(() => expect(ctx.server.to('POST', '/api/auth/recovery-codes')).toHaveLength(1))
    return { ...ctx, sheet }
  }
  const open = () => screen.queryByRole('dialog', { name: 'New recovery codes' })
  const dim = () => document.querySelector('[role="presentation"]') as HTMLElement
  const closeButton = () => screen.queryByRole('button', { name: 'close' })
  const settle = () => new Promise((r) => setTimeout(r, 0))

  it('Escape does not close it', async () => {
    const gate = deferred<Response>()
    await inFlight(gate.promise)
    await fireEvent.keyDown(document, { key: 'Escape' })
    await settle()
    expect(open()).toBeTruthy()
  })

  it('a click on the dimmed background does not close it', async () => {
    const gate = deferred<Response>()
    await inFlight(gate.promise)
    await fireEvent.click(dim())
    await settle()
    expect(open()).toBeTruthy()
  })

  it('there is no close button, and cancel is disabled', async () => {
    const gate = deferred<Response>()
    const { sheet } = await inFlight(gate.promise)
    expect(closeButton()).toBeNull()
    expect(button(sheet, 'cancel').disabled).toBe(true)
  })

  it('clicking cancel does not close it', async () => {
    const gate = deferred<Response>()
    const { sheet } = await inFlight(gate.promise)
    await fireEvent.click(button(sheet, 'cancel'))
    await settle()
    expect(open()).toBeTruthy()
  })

  it('when the codes arrive they are shown, as now', async () => {
    const gate = deferred<Response>()
    await inFlight(gate.promise)
    gate.resolve(jsonReply({ recoveryCodes: CODES }))
    const codes = await dialog('Recovery codes')
    for (const c of CODES) expect(codes.textContent).toContain(c)
    expect(closeButton()).toBeNull()
  })

  it('a refusal makes Escape, the dim, the close button and cancel work again', async () => {
    const gate = deferred<Response>()
    const { sheet } = await inFlight(gate.promise)
    gate.resolve(problem('invalid-credentials', 401, 'incorrect password'))
    expect(await alertText(sheet)).toMatch(/password/i)
    expect(closeButton()).toBeTruthy()
    expect(button(sheet, 'cancel').disabled).toBe(false)
    await fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(open()).toBeNull())
  })

  it('a refusal: the dim closes it', async () => {
    const gate = deferred<Response>()
    const { sheet } = await inFlight(gate.promise)
    gate.resolve(problem('invalid-credentials', 401, 'incorrect password'))
    await alertText(sheet)
    await fireEvent.click(dim())
    await waitFor(() => expect(open()).toBeNull())
  })

  it('a refusal: cancel closes it', async () => {
    const gate = deferred<Response>()
    const { sheet } = await inFlight(gate.promise)
    gate.resolve(problem('invalid-credentials', 401, 'incorrect password'))
    await alertText(sheet)
    await fireEvent.click(button(sheet, 'cancel'))
    await waitFor(() => expect(open()).toBeNull())
  })

  it('no answer from the server (network): it can be closed again and shows the refusal it shows today', async () => {
    let drop!: (e: unknown) => void
    const p = new Promise<Response>((_, rej) => (drop = rej))
    const { sheet } = await inFlight(p)
    expect(button(sheet, 'cancel').disabled).toBe(true)
    drop(new TypeError('network down'))
    expect(await alertText(sheet)).toBe('That did not work. Try again.')
    expect(closeButton()).toBeTruthy()
    expect(button(sheet, 'cancel').disabled).toBe(false)
    await fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(open()).toBeNull())
  })

  it('an answer that carries no codes: it can be closed again and shows the refusal it shows today', async () => {
    const gate = deferred<Response>()
    const { sheet } = await inFlight(gate.promise)
    gate.resolve(jsonReply({ recoveryCodes: [] }))
    expect(await alertText(sheet)).toBe('That did not work. Try again.')
    expect(closeButton()).toBeTruthy()
    expect(button(sheet, 'cancel').disabled).toBe(false)
    await fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(open()).toBeNull())
  })
})

describe('review gaps (#276 slice 2)', () => {
  it('fresh path: confirm answers step-expired and re-enrol answers password-required: back to the Password stage, no error on the old QR', async () => {
    const { server, chip } = await shell(
      { hasTOTP: false, passwordFresh: true },
      {
        'POST /api/auth/totp/enrol': [enrol(), problem('password-required', 401, 'enter your password to continue')],
        'POST /api/auth/totp/confirm': problem('step-expired', 401, 'this authenticator app setup has expired'),
      },
    )
    await choose(chip, 'Authenticator app')
    const qr = await dialog('Authenticator app')
    await type(input(qr, 'Code from the app'), '123456')
    await fireEvent.click(button(qr, 'Confirm'))
    const pw = await dialog('Set up authenticator app')
    expect(input(pw, 'Password')).toBeTruthy()
    expect(server.to('POST', '/api/auth/totp/enrol')).toHaveLength(2)
    expect(screen.queryByRole('dialog', { name: 'Authenticator app' })).toBeNull()
  })

  async function toCodesByConfirm() {
    const ctx = await toQr({}, { 'POST /api/auth/totp/confirm': jsonReply({ enabled: true, recoveryCodes: CODES, pendingConfirmation: true }) })
    await type(input(ctx.qr, 'Code from the app'), '123456')
    await fireEvent.click(button(ctx.qr, 'Confirm'))
    return dialog('Recovery codes')
  }
  async function toCodesByRegenerate() {
    const { chip } = await shell({ hasTOTP: true }, { 'POST /api/auth/recovery-codes': jsonReply({ recoveryCodes: CODES }) })
    await choose(chip, 'New recovery codes')
    const sheet = await dialog('New recovery codes')
    await type(input(sheet, 'Password'), 'pw-fake-1')
    await fireEvent.click(button(sheet, 'Generate new codes'))
    return dialog('Recovery codes')
  }
  const stages: [string, () => Promise<HTMLElement>][] = [
    ['authenticator confirm to codes', toCodesByConfirm],
    ['new recovery codes to codes', toCodesByRegenerate],
  ]
  for (const [name, make] of stages) {
    it(`${name}: focus lands inside the codes stage, not on body`, async () => {
      const codes = await make()
      await waitFor(() => expect(codes.contains(document.activeElement)).toBe(true))
      expect(document.activeElement).not.toBe(document.body)
    })

    it(`${name}: Escape and a click on the dim do not close the codes stage`, async () => {
      const codes = await make()
      await waitFor(() => expect(codes.contains(document.activeElement)).toBe(true))
      await fireEvent.keyDown(document.activeElement as HTMLElement, { key: 'Escape' })
      const dim = document.querySelector('[role="presentation"]')
      if (dim) await fireEvent.click(dim)
      await new Promise((r) => setTimeout(r, 50))
      expect(screen.getByRole('dialog', { name: 'Recovery codes' })).toBeTruthy()
      expect(document.body.textContent).toContain(CODES[0])
    })
  }

  it('a 409 from enrol that is not a held passkey (authenticator app already active) does not say another key is waiting', async () => {
    const { chip } = await shell({ hasTOTP: false }, { 'POST /api/auth/totp/enrol': problem('conflict', 409, 'an authenticator app is already active') })
    await choose(chip, 'Authenticator app')
    const pw = await dialog('Set up authenticator app')
    await type(input(pw, 'Password'), 'pw-fake-1')
    await fireEvent.click(button(pw, 'Continue'))
    expect(await alertText(pw)).toBe(CONFLICT)
    expect(document.body.textContent).not.toContain(PASSKEY_BUSY)
    expect(document.body.textContent).not.toMatch(/Another key is waiting/)
  })
})
