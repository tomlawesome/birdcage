// #276 slice 4: keys on the settings page -- the list, making a key and revoking one.
// Words: docs/design/concepts/round-28/gen.py; server shapes: gauntlet v0.4.8 gate/tokens_handler.go.
// Decided here (spec silent): the sheet is closed with `Done`, as people's code sheet is; each key is a
// role="listitem" in the region "keys"; a verb and its confirm may share a name (`revoke`, the confirm is
// `revoke key`); the new-key form opens inside the keys region, headed `New key`.
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { deferred, jsonReply, problem, stubBrowser } from './door/testkit'
import { ADMIN_PW, DEPLOY, FakeEventSource, KEY_VALUE, NEW_KEY, NIGHTLY, THREE, TWO_KEYS, alertIn, btn, field, keyRow, keysRegion, settings, squash, stubClipboard, tokenLists, type } from './App.settings.kit'

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

const DAY = 24 * 3600 * 1000
const keys = async (lists: unknown[][] = [TWO_KEYS], routes: Record<string, any> = {}) => {
  const ctx = await settings(THREE, { ...tokenLists(...lists), ...routes })
  const k = keysRegion(ctx.main)
  if (lists[0].length) await within(k).findAllByRole('listitem')
  return { ...ctx, k }
}
const openForm = async (routes: Record<string, any> = {}, lists: unknown[][] = [TWO_KEYS]) => {
  const ctx = await keys(lists, routes)
  await fireEvent.click(btn(ctx.k, /^\+ new key/))
  return ctx
}
const make = async (k: HTMLElement, name = 'backup', pw = ADMIN_PW) => {
  await type(field(k, 'Name'), name)
  await type(field(k, 'Your password'), pw)
  await fireEvent.click(btn(k, 'make key'))
}
const openRevoke = async (name: string, routes: Record<string, any> = {}, lists: unknown[][] = [TWO_KEYS]) => {
  const ctx = await keys(lists, routes)
  const r = keyRow(ctx.k, name)
  await fireEvent.click(btn(r, 'revoke'))
  return { ...ctx, r }
}
const pwOf = (k: HTMLElement) => within(k).queryByLabelText('Your password', { selector: 'input' }) as HTMLInputElement | null

describe('the list', () => {
  it('is a region named keys after people, read once from GET /api/tokens when the page opens', async () => {
    const { server, main, k } = await keys()
    expect(server.to('GET', '/api/tokens')).toHaveLength(1)
    const regions = within(main).getAllByRole('region').map((r) => r.getAttribute('aria-label'))
    expect(regions.indexOf('keys')).toBe(regions.indexOf('people') + 1)
    expect(within(k).getAllByRole('listitem')).toHaveLength(2)
  })

  it('shows each key by name with the tag `read-only` and the facts line', async () => {
    const { k } = await keys()
    const r = keyRow(k, 'deploy')
    expect(r.textContent).toContain('read-only')
    expect(squash(r.textContent)).toMatch(/created 9 Sep · last used 2 h ago · expires 9 Sep 2026/)
  })

  it('says `never used` and `never expires` when the key has neither', async () => {
    const { k } = await keys()
    const t = squash(keyRow(k, 'nightly').textContent)
    expect(t).toContain('never used')
    expect(t).toContain('never expires')
    expect(t).not.toMatch(/last used \d/)
    expect(t).not.toMatch(/expires \d/)
  })

  it('with no keys says `No keys yet.`', async () => {
    const { k } = await keys([[]])
    expect(k.textContent).toContain('No keys yet.')
    expect(within(k).queryAllByRole('listitem')).toHaveLength(0)
  })

  it('a failed read says so in role="alert" in the keys region and people still shows', async () => {
    const { people, k } = await keys([[]], { 'GET /api/tokens': () => problem('server-error', 500, 'boom') })
    expect(await alertIn(k)).toBeTruthy()
    expect(within(people).getAllByRole('listitem')).toHaveLength(3)
    expect(within(people).getByText('ines')).toBeTruthy()
  })
})

describe('make a key: the form', () => {
  it('`+ new key` opens Name, `one year` (checked) and `never` radios, Your password and `make key`; sends nothing yet', async () => {
    const { server, k } = await openForm()
    expect(field(k, 'Name').type).toBe('text')
    expect(within(k).getByRole('radio', { name: 'one year' })).toHaveProperty('checked', true)
    expect(within(k).getByRole('radio', { name: 'never' })).toHaveProperty('checked', false)
    expect(field(k, 'Your password').type).toBe('password')
    expect(btn(k, 'make key')).toBeTruthy()
    expect(server.to('POST', '/api/tokens')).toHaveLength(0)
  })

  it('one year POSTs the trimmed name, expiresAt about now + 365 days in RFC 3339, and the password', async () => {
    const { server, k } = await openForm({ 'POST /api/tokens': () => jsonReply(NEW_KEY, 201) })
    const before = Date.now()
    await make(k, '  backup  ')
    await screen.findByRole('dialog')
    const posts = server.to('POST', '/api/tokens')
    expect(posts).toHaveLength(1)
    const body = posts[0].body as Record<string, string>
    expect(body.name).toBe('backup')
    expect(body.password).toBe(ADMIN_PW)
    expect(body.expiresAt).toMatch(/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)$/)
    expect(Math.abs(Date.parse(body.expiresAt) - (before + 365 * DAY))).toBeLessThan(DAY)
  })

  it('never sends expiresAt as the string "never"', async () => {
    const { server, k } = await openForm({ 'POST /api/tokens': () => jsonReply(NEW_KEY, 201) })
    await fireEvent.click(within(k).getByRole('radio', { name: 'never' }))
    await make(k)
    await screen.findByRole('dialog')
    expect((server.to('POST', '/api/tokens')[0].body as Record<string, string>).expiresAt).toBe('never')
  })

  it('a blank name is refused with `Enter a name.` in role="alert" and nothing is sent', async () => {
    const { server, k } = await openForm()
    await type(field(k, 'Name'), '   ')
    await type(field(k, 'Your password'), ADMIN_PW)
    await fireEvent.click(btn(k, 'make key'))
    expect(await alertIn(k)).toBe('Enter a name.')
    expect(server.to('POST', '/api/tokens')).toHaveLength(0)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('in flight the confirm is disabled and a second press sends nothing: one POST per click', async () => {
    const hold = deferred<Response>()
    const { server, k } = await openForm({ 'POST /api/tokens': () => hold.promise })
    await make(k)
    const go = btn(k, 'make key')
    await waitFor(() => expect(go.disabled).toBe(true))
    await fireEvent.click(go)
    expect(server.to('POST', '/api/tokens')).toHaveLength(1)
    hold.resolve(jsonReply(NEW_KEY, 201))
    await screen.findByRole('dialog')
    expect(server.to('POST', '/api/tokens')).toHaveLength(1)
  })
})

describe('make a key: the sheet', () => {
  const made = async () => {
    const ctx = await openForm({ 'POST /api/tokens': () => jsonReply(NEW_KEY, 201) }, [TWO_KEYS, [...TWO_KEYS, { ...NEW_KEY, value: undefined }]])
    await make(ctx.k)
    const sheet = await screen.findByRole('dialog', { name: 'New key backup' })
    return { ...ctx, sheet }
  }

  it('shows the value once with Copy and the sentence that it is shown only now; the password is nowhere', async () => {
    const { sheet } = await made()
    expect(sheet.textContent).toContain(KEY_VALUE)
    expect(squash(sheet.textContent)).toContain('This is the only time the key is shown.')
    expect(btn(sheet, 'Copy')).toBeTruthy()
    expect(document.body.textContent).not.toContain(ADMIN_PW)
  })

  it('Copy puts exactly the value on the clipboard', async () => {
    const clip = stubClipboard()
    const { sheet } = await made()
    await fireEvent.click(btn(sheet, 'Copy'))
    expect(clip).toHaveBeenCalledWith(KEY_VALUE)
  })

  it('a failed Copy says `Not copied. Select the code and copy it by hand.` and keeps the value shown', async () => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn(async () => { throw new Error('denied') }) }, configurable: true })
    const { sheet } = await made()
    await fireEvent.click(btn(sheet, 'Copy'))
    await waitFor(() => expect(squash(sheet.textContent)).toContain('Not copied. Select the code and copy it by hand.'))
    expect(sheet.textContent).toContain(KEY_VALUE)
  })

  it('Done closes it: the list is read again and shows the new key, the value and password are gone, the password field is empty', async () => {
    const { server, k, sheet } = await made()
    await fireEvent.click(btn(sheet, 'Done'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    await waitFor(() => expect(within(k).getByText('backup')).toBeTruthy())
    expect(server.to('GET', '/api/tokens').length).toBeGreaterThanOrEqual(2)
    expect(document.body.textContent).not.toContain(KEY_VALUE)
    expect(document.body.textContent).not.toContain(ADMIN_PW)
    const pw = pwOf(k)
    if (pw) expect(pw.value).toBe('')
  })

  it('the password field is already cleared while the sheet is up', async () => {
    const { k } = await made()
    const pw = pwOf(k)
    if (pw) expect(pw.value).toBe('')
  })
})

describe('make a key: refusals', () => {
  it.each([
    ['401', problem('invalid-credentials', 401, 'incorrect password'), /password/i],
    ['409', problem('conflict', 409, 'this account has no local password'), /password/i],
    ['429', problem('rate-limited', 429, 'slow down'), /\S/],
    ['400', problem('invalid-request', 400, 'bad expiry'), /\S/],
  ])('%s: the form stays, the reason is in role="alert", the password is cleared and shown nowhere, no sheet', async (_s, reply, reason) => {
    const { k } = await openForm({ 'POST /api/tokens': () => reply.clone() })
    await make(k)
    expect(await alertIn(k)).toMatch(reason)
    expect(btn(k, 'make key')).toBeTruthy()
    expect(field(k, 'Name').value).toBe('backup')
    expect(field(k, 'Your password').value).toBe('')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(document.body.textContent).not.toContain(ADMIN_PW)
    expect(within(k).queryByText('backup', { selector: 'li *' })).toBeNull()
    expect(within(k).getAllByRole('listitem')).toHaveLength(2)
  })

  it('focus stays in the form on a field or button, and the confirm is usable again', async () => {
    const { k } = await openForm({ 'POST /api/tokens': () => problem('invalid-credentials', 401, 'incorrect password') })
    await make(k)
    await alertIn(k)
    const a = document.activeElement as HTMLElement
    expect(a).not.toBe(document.body)
    expect(k.contains(a)).toBe(true)
    expect(['INPUT', 'BUTTON']).toContain(a.tagName)
    expect(btn(k, 'make key').disabled).toBe(false)
  })
})

describe('revoke', () => {
  it('each row has the verb `revoke`; its panel says `Revoke <name>`, the note and `revoke key`; sends nothing yet', async () => {
    const { server, k, r } = await openRevoke('deploy')
    for (const n of ['deploy', 'nightly']) expect(btn(keyRow(k, n), 'revoke')).toBeTruthy()
    expect(r.textContent).toContain('Revoke deploy')
    expect(squash(r.textContent)).toContain('Anything using this key loses access. This cannot be undone.')
    expect(btn(r, 'revoke key')).toBeTruthy()
    expect(server.to('DELETE', '/api/tokens/k1')).toHaveLength(0)
  })

  it('the confirm sends one DELETE /api/tokens/<id> with no body and the list is read again without the key', async () => {
    const { server, k, r } = await openRevoke('deploy', { 'DELETE /api/tokens/k1': () => jsonReply({ revoked: true }) }, [TWO_KEYS, [NIGHTLY]])
    await fireEvent.click(btn(r, 'revoke key'))
    await waitFor(() => expect(within(k).queryByText('deploy')).toBeNull())
    expect(server.to('DELETE', '/api/tokens/k1')).toHaveLength(1)
    expect(server.to('DELETE', '/api/tokens/k1')[0].rawBody).toBeUndefined()
    expect(server.to('GET', '/api/tokens')).toHaveLength(2)
    expect(within(k).getByText('nightly')).toBeTruthy()
  })

  it('a 404 (already gone) reads the list again and the key is gone', async () => {
    const { server, k, r } = await openRevoke('deploy', { 'DELETE /api/tokens/k1': () => problem('not-found', 404, 'no such token') }, [TWO_KEYS, [NIGHTLY]])
    await fireEvent.click(btn(r, 'revoke key'))
    await waitFor(() => expect(within(k).queryByText('deploy')).toBeNull())
    expect(server.to('GET', '/api/tokens')).toHaveLength(2)
  })

  it('another refusal shows its reason in role="alert" in the row and keeps the key', async () => {
    const { server, r, k } = await openRevoke('deploy', { 'DELETE /api/tokens/k1': () => problem('server-error', 503, 'try later') })
    await fireEvent.click(btn(r, 'revoke key'))
    expect(await alertIn(r)).toBeTruthy()
    expect(within(k).getByText('deploy')).toBeTruthy()
    expect(server.to('GET', '/api/tokens')).toHaveLength(1)
  })

  it('in flight the confirm is disabled: one DELETE per click', async () => {
    const hold = deferred<Response>()
    const { server, r } = await openRevoke('deploy', { 'DELETE /api/tokens/k1': () => hold.promise })
    const go = btn(r, 'revoke key')
    await fireEvent.click(go)
    await waitFor(() => expect(go.disabled).toBe(true))
    await fireEvent.click(go)
    expect(server.to('DELETE', '/api/tokens/k1')).toHaveLength(1)
    hold.resolve(jsonReply({ revoked: true }))
  })

  it('opening one row closes any other open panel', async () => {
    const { k, r } = await openRevoke('deploy')
    const other = keyRow(k, 'nightly')
    await fireEvent.click(btn(other, 'revoke'))
    expect(within(other).getByRole('button', { name: 'revoke key' })).toBeTruthy()
    expect(within(r).queryByRole('button', { name: 'revoke key' })).toBeNull()
    expect(within(k).getAllByRole('button', { name: 'revoke key' })).toHaveLength(1)
  })

  it('opening the new-key form closes an open revoke panel, and the reverse', async () => {
    const { k, r } = await openRevoke('deploy')
    await fireEvent.click(btn(k, /^\+ new key/))
    expect(within(r).queryByRole('button', { name: 'revoke key' })).toBeNull()
    await fireEvent.click(btn(r, 'revoke'))
    expect(within(k).queryByRole('button', { name: 'make key' })).toBeNull()
  })
})

describe('people keep working', () => {
  it('a failed keys read leaves people usable: its verbs still open', async () => {
    const { people } = await keys([[]], { 'GET /api/tokens': () => problem('server-error', 500, 'boom') })
    const ines = within(people).getAllByRole('listitem').find((li) => within(li).queryByText('ines'))!
    await fireEvent.click(btn(ines, 'reset password'))
    expect(field(ines, 'Your password')).toBeTruthy()
  })
})
