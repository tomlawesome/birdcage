// #289: rename a passkey, from the spec (round 28, scene passkey-rename; the mock-up's
// `passkey-remove` row also draws `rename` beside `remove`).
// Reading of the mock-up: `rename` opens a form under the clicked row (the row stays,
// the other row stays quiet), holding a "Name" field prefilled with the current name,
// a `cancel` link and a `Rename` button. No password is asked (the issue: renaming is
// cosmetic). The refusal shows in a role="alert" inside the sheet, as the other sheets do.
import { fireEvent, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { jsonReply, problem, stubBrowser } from './door/testkit'
import { FakeEventSource, alertText, button, choose, dialog, input, shell, type } from './App.secondsteps.kit'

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
const RENAMED = { ...PHONE, name: 'work phone' }
const session = { hasTOTP: true, passkeys: { count: 2, status: 'ready' } }

async function open(routes: Record<string, any> = {}) {
  const ctx = await shell(session, {
    'GET /api/auth/passkeys': jsonReply([LAPTOP, PHONE]),
    ...routes,
  })
  await choose(ctx.chip, 'Passkeys')
  const sheet = await dialog('Passkeys')
  await within(sheet).findByText('phone')
  return { ...ctx, sheet }
}
const renameOfPhone = (sheet: HTMLElement) => within(sheet).getAllByRole('button', { name: 'rename' })[1]

describe('passkey rename: the rows', () => {
  it('each row has rename and remove', async () => {
    const { sheet } = await open()
    expect(within(sheet).getAllByRole('button', { name: 'rename' })).toHaveLength(2)
    expect(within(sheet).getAllByRole('button', { name: 'remove' })).toHaveLength(2)
  })

  it('rename opens a Name field under the row holding the current name, with cancel and Rename; nothing sent, no password', async () => {
    const { server, sheet } = await open()
    await fireEvent.click(renameOfPhone(sheet))
    expect(input(sheet, 'Name').value).toBe('phone')
    expect(button(sheet, 'cancel')).toBeTruthy()
    expect(button(sheet, 'Rename')).toBeTruthy()
    expect(sheet.querySelector('input[type="password"]')).toBeNull()
    expect(server.to('PATCH', '/api/auth/passkeys/pk2')).toHaveLength(0)
  })
})

describe('passkey rename: saving', () => {
  it('sends PATCH /api/auth/passkeys/{id} with the typed name and shows the new name', async () => {
    const { server, sheet } = await open({
      'PATCH /api/auth/passkeys/pk2': jsonReply(RENAMED),
      'GET /api/auth/passkeys': [jsonReply([LAPTOP, PHONE]), jsonReply([LAPTOP, RENAMED])],
    })
    await fireEvent.click(renameOfPhone(sheet))
    await type(input(sheet, 'Name'), 'work phone')
    await fireEvent.click(button(sheet, 'Rename'))
    await waitFor(() => expect(server.to('PATCH', '/api/auth/passkeys/pk2')).toHaveLength(1))
    expect(server.to('PATCH', '/api/auth/passkeys/pk2')[0].body).toEqual({ name: 'work phone' })
    expect(await within(sheet).findByText('work phone')).toBeTruthy()
    expect(within(sheet).queryByText('phone')).toBeNull()
    expect(within(sheet).getByText('this laptop')).toBeTruthy()
    expect(within(sheet).queryByLabelText('Name', { selector: 'input' })).toBeNull()
  })
})

describe('passkey rename: refusal and cancel', () => {
  it('a refused rename says why in an alert in the sheet and keeps the old name', async () => {
    const { sheet } = await open({
      'PATCH /api/auth/passkeys/pk2': problem('invalid-request', 400, 'name must not be empty'),
    })
    await fireEvent.click(renameOfPhone(sheet))
    await type(input(sheet, 'Name'), '   ')
    await fireEvent.click(button(sheet, 'Rename'))
    expect(await alertText(sheet)).toMatch(/name must not be empty/i)
    expect(within(sheet).getByText('phone')).toBeTruthy()
    expect(within(sheet).getByText('this laptop')).toBeTruthy()
  })

  it('cancel closes the field and sends nothing', async () => {
    const { server, sheet } = await open()
    await fireEvent.click(renameOfPhone(sheet))
    await type(input(sheet, 'Name'), 'something else')
    await fireEvent.click(button(sheet, 'cancel'))
    expect(within(sheet).queryByLabelText('Name', { selector: 'input' })).toBeNull()
    expect(within(sheet).getByText('phone')).toBeTruthy()
    expect(server.calls.filter((c) => c.method === 'PATCH')).toHaveLength(0)
  })
})
