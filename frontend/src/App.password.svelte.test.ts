// #276 slice 1, S1-S6: the change-password sheet (specification: the sheet).
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import quiet from './dev/fixtures/quiet.json'
import { onSignedOut } from './lib/api'
import { CONFIRM_PASSWORD, ENTER_PASSWORD, MISMATCH, TOO_MANY } from './door/messages'
import { deferred, flush, jsonReply, problem, session, stubBrowser, stubServer } from './door/testkit'

class FakeEventSource {
  onmessage: unknown = null
  constructor(public url: string) {}
  close() {}
}

const signedIn = () => session({ authenticated: true, username: 'wren', role: 'viewer' })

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

type Reply = Response | Promise<Response> | (() => Response | Promise<Response>)

async function shell(change: Reply = jsonReply({ changed: true, otherSessionsEnded: true }), sessionReplies: Response[] = [jsonReply(signedIn())]) {
  const server = stubServer({
    'GET /api/auth/session': sessionReplies,
    'POST /api/auth/password': typeof change === 'function' ? () => change() : change,
    ...dashboard(),
  })
  render(App)
  const chip = await screen.findByRole('button', { name: 'wren (viewer)' })
  return { server, chip }
}

async function openSheet(chip: HTMLElement) {
  await fireEvent.click(chip)
  await fireEvent.click(await screen.findByRole('menuitem', { name: 'Change password' }))
  return screen.findByRole('dialog', { name: 'Change your password' })
}

const field = (sheet: HTMLElement, name: string) => within(sheet).getByLabelText(name, { selector: 'input' }) as HTMLInputElement
const pill = (sheet: HTMLElement) => within(sheet).getByRole('button', { name: 'Change password' }) as HTMLButtonElement

async function fill(sheet: HTMLElement, cur: string, next: string, again: string) {
  await fireEvent.input(field(sheet, 'Current password'), { target: { value: cur } })
  await fireEvent.input(field(sheet, 'New password'), { target: { value: next } })
  await fireEvent.input(field(sheet, 'New password again'), { target: { value: again } })
}

async function submit(sheet: HTMLElement) {
  await fireEvent.click(pill(sheet))
}

async function fillAndSubmit(sheet: HTMLElement, cur = 'old-secret-1', next = 'new-secret-2', again = next) {
  await fill(sheet, cur, next, again)
  await submit(sheet)
}

async function alertIn(sheet: HTMLElement) {
  return (await within(sheet).findByRole('alert')).textContent?.trim()
}

describe('the sheet (#276 S1)', () => {
  it('is a modal dialog labelled by its title', async () => {
    const { chip } = await shell()
    const sheet = await openSheet(chip)
    expect(sheet.getAttribute('role')).toBe('dialog')
    expect(sheet.getAttribute('aria-modal')).toBe('true')
    const labelled = sheet.getAttribute('aria-labelledby')
    expect(labelled).toBeTruthy()
    const title = document.getElementById(labelled!)
    expect(title?.textContent?.trim()).toBe('Change your password')
  })

  it('has three labelled password inputs with the right autocomplete', async () => {
    const { chip } = await shell()
    const sheet = await openSheet(chip)
    for (const [name, auto] of [
      ['Current password', 'current-password'],
      ['New password', 'new-password'],
      ['New password again', 'new-password'],
    ]) {
      const input = field(sheet, name)
      expect(input.type).toBe('password')
      expect(input.getAttribute('autocomplete')).toBe(auto)
    }
  })

  it('holds the note, a close button, cancel and the pill', async () => {
    const { chip } = await shell()
    const sheet = await openSheet(chip)
    expect(sheet.textContent).toContain("Everywhere else this account is signed in will be signed out. You'll stay signed in here.")
    expect(within(sheet).getByRole('button', { name: /close/ })).toBeTruthy()
    expect(sheet.textContent).toContain('esc · close')
    expect(within(sheet).getByRole('button', { name: 'cancel' })).toBeTruthy()
    expect(pill(sheet)).toBeTruthy()
    expect(sheet.querySelector('[role="alert"]')).toBeNull()
  })
})

describe('the sheet: focus and closing (#276 S2)', () => {
  it('puts focus in Current password on opening', async () => {
    const { chip } = await shell()
    const sheet = await openSheet(chip)
    await waitFor(() => expect(document.activeElement).toBe(field(sheet, 'Current password')))
  })

  const tabbables = (sheet: HTMLElement) => [...sheet.querySelectorAll<HTMLElement>('button:not([disabled]), input, a[href], [tabindex]:not([tabindex="-1"])')]

  it('Tab from the last control wraps to the first, inside the sheet', async () => {
    const { chip } = await shell()
    const sheet = await openSheet(chip)
    const all = tabbables(sheet)
    const last = all[all.length - 1]
    last.focus()
    await fireEvent.keyDown(last, { key: 'Tab' })
    expect(document.activeElement).toBe(all[0])
  })

  it('Shift+Tab from the first control wraps to the last, inside the sheet', async () => {
    const { chip } = await shell()
    const sheet = await openSheet(chip)
    const all = tabbables(sheet)
    all[0].focus()
    await fireEvent.keyDown(all[0], { key: 'Tab', shiftKey: true })
    expect(document.activeElement).toBe(all[all.length - 1])
  })

  const closers: [string, (sheet: HTMLElement) => Promise<unknown>][] = [
    ['Escape', (sheet) => fireEvent.keyDown(field(sheet, 'Current password'), { key: 'Escape' })],
    ['the close button', (sheet) => fireEvent.click(within(sheet).getByRole('button', { name: /close/ }))],
    ['cancel', (sheet) => fireEvent.click(within(sheet).getByRole('button', { name: 'cancel' }))],
    ['a click on the dimmed area', async () => fireEvent.click(document.querySelector('[role="presentation"]') as HTMLElement)],
  ]
  for (const [how, act] of closers) {
    it(`${how} closes it, returns focus to the chip and sends nothing`, async () => {
      const { server, chip } = await shell()
      const sheet = await openSheet(chip)
      await act(sheet)
      await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Change your password' })).toBeNull())
      expect(document.activeElement).toBe(chip)
      expect(server.to('POST', '/api/auth/password')).toHaveLength(0)
    })
  }

  it('reopened, the three fields are empty: nothing typed is kept', async () => {
    const { chip } = await shell()
    const sheet = await openSheet(chip)
    await fill(sheet, 'aaa', 'bbb', 'ccc')
    await fireEvent.click(within(sheet).getByRole('button', { name: 'cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    const again = await openSheet(chip)
    for (const n of ['Current password', 'New password', 'New password again']) expect(field(again, n).value).toBe('')
  })

  it('a refusal does not survive closing and reopening', async () => {
    const { chip } = await shell(problem('invalid-credentials', 401))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    await alertIn(sheet)
    await fireEvent.keyDown(field(sheet, 'Current password'), { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    const again = await openSheet(chip)
    expect(again.querySelector('[role="alert"]')).toBeNull()
  })
})

describe('sending (#276 S3)', () => {
  it('POSTs /api/auth/password with the current and new password', async () => {
    const { server, chip } = await shell()
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet, 'old-secret-1', 'new-secret-2')
    await waitFor(() => expect(server.to('POST', '/api/auth/password')).toHaveLength(1))
    const call = server.to('POST', '/api/auth/password')[0]
    expect(call.body).toEqual({ currentPassword: 'old-secret-1', newPassword: 'new-secret-2' })
    expect(call.headers['x-requested-with']).toBe('birdcage')
  })

  it('disables the pill while in flight, and a second press sends nothing', async () => {
    const gate = deferred<Response>()
    const { server, chip } = await shell(() => gate.promise)
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    await waitFor(() => expect(pill(sheet).disabled).toBe(true))
    await fireEvent.click(pill(sheet))
    await fireEvent.submit(sheet.querySelector('form') ?? sheet)
    await flush()
    expect(server.to('POST', '/api/auth/password')).toHaveLength(1)
    gate.resolve(jsonReply({ changed: true, otherSessionsEnded: true }))
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Change your password' })).toBeNull())
    expect(server.to('POST', '/api/auth/password')).toHaveLength(1)
  })

  it('Enter in a field sends it too', async () => {
    const { server, chip } = await shell()
    const sheet = await openSheet(chip)
    await fill(sheet, 'old-secret-1', 'new-secret-2', 'new-secret-2')
    const form = sheet.querySelector('form')
    expect(form).not.toBeNull()
    await fireEvent.submit(form!)
    await waitFor(() => expect(server.to('POST', '/api/auth/password')).toHaveLength(1))
  })
})

describe('success (#276 S4)', () => {
  it('closes the sheet and changes nothing else on the page', async () => {
    const { server, chip } = await shell()
    // The shell's own status strip is role="status"; success must add none.
    const statusBefore = screen.queryAllByRole('status').length
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Change your password' })).toBeNull())
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.queryAllByRole('status')).toHaveLength(statusBefore)
    expect(screen.getByRole('button', { name: 'wren (viewer)' })).toBeTruthy()
    expect(screen.queryByPlaceholderText('account')).toBeNull()
    expect(server.to('POST', '/api/auth/password')).toHaveLength(1)
  })
})

describe('refusals (#276 S5)', () => {
  it('a field left empty sends nothing and shows the door message', async () => {
    const { server, chip } = await shell()
    const sheet = await openSheet(chip)
    await submit(sheet)
    expect([ENTER_PASSWORD, CONFIRM_PASSWORD]).toContain(await alertIn(sheet))
    await flush()
    expect(server.to('POST', '/api/auth/password')).toHaveLength(0)
    expect(screen.getByRole('dialog', { name: 'Change your password' })).toBeTruthy()
  })

  it('an empty current password gets the door message, focus on that field', async () => {
    const { server, chip } = await shell()
    const sheet = await openSheet(chip)
    await fill(sheet, '', 'new-secret-2', 'new-secret-2')
    await submit(sheet)
    expect([ENTER_PASSWORD, CONFIRM_PASSWORD]).toContain(await alertIn(sheet))
    await waitFor(() => expect(document.activeElement).toBe(field(sheet, 'Current password')))
    expect(server.to('POST', '/api/auth/password')).toHaveLength(0)
  })

  it('two new passwords that differ send nothing: Passwords do not match.', async () => {
    const { server, chip } = await shell()
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet, 'old-secret-1', 'new-secret-2', 'new-secret-3')
    expect(await alertIn(sheet)).toBe(MISMATCH)
    expect(MISMATCH).toBe('Passwords do not match.')
    await waitFor(() => expect(document.activeElement).toBe(field(sheet, 'New password again')))
    expect(server.to('POST', '/api/auth/password')).toHaveLength(0)
    expect(field(sheet, 'New password').value).toBe('new-secret-2')
  })

  it('401 invalid-credentials: The current password is not right., focus on Current password, fields kept', async () => {
    const { chip } = await shell(problem('invalid-credentials', 401, 'current password is incorrect'))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe('The current password is not right.')
    await waitFor(() => expect(document.activeElement).toBe(field(sheet, 'Current password')))
    expect(field(sheet, 'Current password').value).toBe('old-secret-1')
    expect(field(sheet, 'New password').value).toBe('new-secret-2')
    expect(screen.getByRole('dialog', { name: 'Change your password' })).toBeTruthy()
  })

  it('400 invalid-request: the reason as sentences, focus on New password', async () => {
    const detail = 'that password is on a list of common or breached passwords -- choose a different one'
    const { chip } = await shell(problem('invalid-request', 400, detail))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe('That password is on a list of common or breached passwords. Choose a different one.')
    await waitFor(() => expect(document.activeElement).toBe(field(sheet, 'New password')))
  })

  it('400 with no detail: Could not change the password. Try again.', async () => {
    const { chip } = await shell(problem('invalid-request', 400, ''))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe('Could not change the password. Try again.')
  })

  it('429 rate-limited: the door message', async () => {
    const { chip } = await shell(problem('rate-limited', 429))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe(TOO_MANY)
    expect(TOO_MANY).toBe('Too many attempts. Try again later.')
  })

  // #235 point 5: gauntlet answers 409 for two things (gate/httpjson.go): ErrNoLocalPassword and ErrResetDuringChange.
  // Both carry kind `conflict`; only `detail` differs.
  const NO_LOCAL = 'gauntlet: this account signs in through its identity provider, so there is no local password to reset'
  const RESET_DURING = "an administrator reset this account's password while you were changing it, so your change was not saved -- sign in with the code they give you"
  const IDP_SENTENCE = 'This account signs in through your identity provider and has no password here.'

  it('409 conflict, no local password: the identity-provider sentence', async () => {
    const { chip } = await shell(problem('conflict', 409, NO_LOCAL))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe(IDP_SENTENCE)
  })

  it('409 conflict, an administrator reset the password during the change: the server\'s own detail as a sentence', async () => {
    const { chip } = await shell(problem('conflict', 409, RESET_DURING))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe(
      "An administrator reset this account's password while you were changing it, so your change was not saved. Sign in with the code they give you.",
    )
  })

  it('409 conflict with some other detail: that detail as a sentence, not the identity-provider one', async () => {
    const { chip } = await shell(problem('conflict', 409, 'something else changed -- try again'))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe('Something else changed. Try again.')
  })

  it('409 conflict with no detail: the identity-provider sentence', async () => {
    const { chip } = await shell(problem('conflict', 409, ''))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe(IDP_SENTENCE)
  })

  it('401 sign-in-required: back to the door, no sentence', async () => {
    const { chip } = await shell(problem('sign-in-required', 401, 'sign in first'), [jsonReply(signedIn()), jsonReply(session({ authenticated: false }))])
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await screen.findByPlaceholderText('account')).toBeTruthy()
    expect(screen.queryByRole('dialog', { name: 'Change your password' })).toBeNull()
    expect(screen.queryByText('Could not change the password. Try again.')).toBeNull()
  })

  it('a server error: Could not change the password. Try again.', async () => {
    const { chip } = await shell(problem('server-error', 500, 'could not change the password'))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe('Could not change the password. Try again.')
    expect(screen.getByRole('dialog', { name: 'Change your password' })).toBeTruthy()
  })

  it('no answer: Could not change the password. Try again.', async () => {
    const { chip } = await shell(() => Promise.reject(new TypeError('network down')) as unknown as Promise<Response>)
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe('Could not change the password. Try again.')
  })

  it('the refusal is above the note, one sentence in an alert', async () => {
    const { chip } = await shell(problem('invalid-credentials', 401))
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    await alertIn(sheet)
    const alerts = within(sheet).getAllByRole('alert')
    expect(alerts).toHaveLength(1)
    const note = [...sheet.querySelectorAll('*')].filter((e) => e.children.length === 0 && e.textContent?.includes('Everywhere else this account is signed in'))[0]
    expect(alerts[0].compareDocumentPosition(note) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })
})

describe('refusals replace and clear (#276 S6)', () => {
  it('a new refusal replaces the old one', async () => {
    const { chip } = await shell([problem('invalid-credentials', 401), problem('rate-limited', 429)] as unknown as Reply)
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    expect(await alertIn(sheet)).toBe('The current password is not right.')
    await submit(sheet)
    await waitFor(() => expect(within(sheet).getByRole('alert').textContent?.trim()).toBe(TOO_MANY))
    expect(within(sheet).getAllByRole('alert')).toHaveLength(1)
  })

  for (const name of ['Current password', 'New password', 'New password again']) {
    it(`editing ${name} clears the refusal`, async () => {
      const { chip } = await shell(problem('invalid-credentials', 401))
      const sheet = await openSheet(chip)
      await fillAndSubmit(sheet)
      await alertIn(sheet)
      await fireEvent.input(field(sheet, name), { target: { value: 'changed-value' } })
      await waitFor(() => expect(within(sheet).queryByRole('alert')).toBeNull())
    })
  }
})

describe('a late answer does nothing (#276 S8)', () => {
  const ok = () => jsonReply({ changed: true, otherSessionsEnded: true })

  it('after closing, a success moves no focus and reopens or closes nothing', async () => {
    const gate = deferred<Response>()
    const errors: unknown[] = []
    const onError = (e: ErrorEvent) => errors.push(e.error ?? e.message)
    window.addEventListener('error', onError)
    const { server, chip } = await shell(() => gate.promise)
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    await waitFor(() => expect(server.to('POST', '/api/auth/password')).toHaveLength(1))
    await fireEvent.keyDown(field(sheet, 'Current password'), { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    const other = document.createElement('input')
    document.body.appendChild(other)
    other.focus()
    gate.resolve(ok())
    await flush()
    await flush()
    window.removeEventListener('error', onError)
    expect(errors).toEqual([])
    expect(document.activeElement).toBe(other)
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('button', { name: 'wren (viewer)' })).toBeTruthy()
    other.remove()
  })

  it('a success for a closed sheet leaves a reopened sheet open with what was typed', async () => {
    const gate = deferred<Response>()
    const { server, chip } = await shell(() => gate.promise)
    const first = await openSheet(chip)
    await fillAndSubmit(first)
    await waitFor(() => expect(server.to('POST', '/api/auth/password')).toHaveLength(1))
    await fireEvent.keyDown(field(first, 'Current password'), { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    const again = await openSheet(chip)
    await fill(again, 'typed-a', 'typed-b', 'typed-b')
    gate.resolve(ok())
    await flush()
    await flush()
    const now = screen.getByRole('dialog', { name: 'Change your password' })
    expect(field(now, 'Current password').value).toBe('typed-a')
    expect(field(now, 'New password').value).toBe('typed-b')
    expect(field(now, 'New password again').value).toBe('typed-b')
    expect(pill(now).disabled).toBe(false)
  })

  it('a sign-in-required answer for a closed sheet does not start the signed-out handling', async () => {
    const gate = deferred<Response>()
    const { server, chip } = await shell(() => gate.promise, [jsonReply(signedIn()), jsonReply(session({ authenticated: false }))])
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    await waitFor(() => expect(server.to('POST', '/api/auth/password')).toHaveLength(1))
    await fireEvent.keyDown(field(sheet, 'Current password'), { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    gate.resolve(problem('sign-in-required', 401, 'sign in first'))
    await flush()
    await flush()
    expect(screen.queryByPlaceholderText('account')).toBeNull()
    expect(screen.getByRole('button', { name: 'wren (viewer)' })).toBeTruthy()
  })
})

describe('in flight, the keyboard still works (#276 S9)', () => {
  it('Escape on the document closes the sheet when focus fell to the body', async () => {
    const gate = deferred<Response>()
    const { chip } = await shell(() => gate.promise)
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    await waitFor(() => expect(pill(sheet).disabled).toBe(true))
    ;(document.activeElement as HTMLElement).blur()
    expect(document.activeElement).toBe(document.body)
    await fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Change your password' })).toBeNull())
    gate.resolve(jsonReply({ changed: true, otherSessionsEnded: true }))
  })

  it('Tab on the document puts focus inside the sheet when focus fell to the body', async () => {
    const gate = deferred<Response>()
    const { chip } = await shell(() => gate.promise)
    const first = await openSheet(chip)
    await fillAndSubmit(first)
    await waitFor(() => expect(pill(first).disabled).toBe(true))
    await fireEvent.keyDown(field(first, 'Current password'), { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    const sheet = await openSheet(chip)
    await fillAndSubmit(sheet)
    await waitFor(() => expect(pill(sheet).disabled).toBe(true))
    ;(document.activeElement as HTMLElement).blur()
    expect(document.activeElement).toBe(document.body)
    await fireEvent.keyDown(document, { key: 'Tab' })
    expect(sheet.contains(document.activeElement)).toBe(true)
    expect(document.activeElement).not.toBe(document.body)
    gate.resolve(jsonReply({ changed: true, otherSessionsEnded: true }))
  })
})
