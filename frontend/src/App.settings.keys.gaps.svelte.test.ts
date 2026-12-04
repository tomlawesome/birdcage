// #276 slice 4, review gaps: a keys read that fails (no answer, 500) says so and keeps `+ new key`, also after Done and
// after a revoke; a 401 sign-in-required on the keys calls, or any 401 on a path that is not POST /api/tokens, signs out.
// Decided here: the load-failure sentence is only asserted to be a non-empty role="alert" inside the keys region.
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { jsonReply, problem, session, stubBrowser } from './door/testkit'
import { ADMIN_PW, DEPLOY, FakeEventSource, NEW_KEY, NIGHTLY, THREE, TWO_KEYS, alertIn, btn, field, keyRow, keysRegion, settings, tokenLists, type } from './App.settings.kit'

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  onSignedOut(() => {})
})

const down = () => Promise.reject(new TypeError('Failed to fetch'))
const fails: [string, () => Response | Promise<Response>][] = [
  ['no answer (network error)', down],
  ['a 500', () => problem('server-error', 500, 'boom')],
]
const lists = async (routes: Record<string, any>) => {
  const ctx = await settings(THREE, routes)
  return { ...ctx, k: keysRegion(ctx.main) }
}

describe('a keys read that fails', () => {
  it.each(fails)('%s: role="alert" in the keys region, `+ new key` still offered, people still shown', async (_n, bad) => {
    const { k, people } = await lists({ 'GET /api/tokens': bad })
    expect(await alertIn(k)).toBeTruthy()
    expect(btn(k, /^\+ new key/)).toBeTruthy()
    expect(within(people).getAllByRole('listitem')).toHaveLength(3)
  })

  it.each(fails)('%s after Done: the list read again fails and says so', async (_n, bad) => {
    let reads = 0
    const { k } = await lists({
      'GET /api/tokens': () => (reads++ === 0 ? jsonReply({ tokens: TWO_KEYS }) : bad()),
      'POST /api/tokens': () => jsonReply(NEW_KEY, 201),
    })
    await within(k).findAllByRole('listitem')
    await fireEvent.click(btn(k, /^\+ new key/))
    await type(field(k, 'Name'), 'backup')
    await type(field(k, 'Your password'), ADMIN_PW)
    await fireEvent.click(btn(k, 'make key'))
    const sheet = await screen.findByRole('dialog', { name: 'New key backup' })
    await fireEvent.click(btn(sheet, 'Done'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(await alertIn(k)).toBeTruthy()
  })

  it.each(fails)('%s after a revoke: the list read again fails and says so', async (_n, bad) => {
    let reads = 0
    const { k } = await lists({
      'GET /api/tokens': () => (reads++ === 0 ? jsonReply({ tokens: TWO_KEYS }) : bad()),
      'DELETE /api/tokens/k1': () => jsonReply({ revoked: true }),
    })
    await within(k).findAllByRole('listitem')
    const r = keyRow(k, 'deploy')
    await fireEvent.click(btn(r, 'revoke'))
    await fireEvent.click(btn(r, 'revoke key'))
    await waitFor(() => expect(within(k).queryAllByRole('alert').length).toBeGreaterThan(0))
  })
})

describe('a 401 that means signed out', () => {
  const goneAfterFirst = (extra: Record<string, any>) => {
    let reads = 0
    return {
      // The app re-asks the session after the 401: the first answer is the admin, every later one is signed out.
      'GET /api/auth/session': () => jsonReply(reads++ === 0 ? session({ authenticated: true, username: 'avery', role: 'admin', hasTOTP: true }) : session({ authenticated: false })),
      ...extra,
    }
  }
  const out = async () => {
    await waitFor(() => expect(screen.queryByRole('main', { name: 'settings' })).toBeNull())
    expect(screen.queryByRole('region', { name: 'keys' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'avery (admin)' })).toBeNull()
  }

  it('sign-in-required on GET /api/tokens', async () => {
    location.hash = '#/settings'
    await import('./App.settings.kit').then((m) => m.boot({}, goneAfterFirst({ 'GET /api/auth/users': () => jsonReply(THREE), 'GET /api/tokens': () => problem('sign-in-required', 401, 'sign in first') })))
    await out()
  })

  it('sign-in-required on POST /api/tokens', async () => {
    const { k } = await lists(goneAfterFirst({ ...tokenLists(TWO_KEYS), 'POST /api/tokens': () => problem('sign-in-required', 401, 'sign in first') }))
    await within(k).findAllByRole('listitem')
    await fireEvent.click(btn(k, /^\+ new key/))
    await type(field(k, 'Name'), 'backup')
    await type(field(k, 'Your password'), ADMIN_PW)
    await fireEvent.click(btn(k, 'make key'))
    await out()
  })

  it('sign-in-required on DELETE /api/tokens/<id>', async () => {
    const { k } = await lists(goneAfterFirst({ ...tokenLists(TWO_KEYS), 'DELETE /api/tokens/k1': () => problem('sign-in-required', 401, 'sign in first') }))
    await within(k).findAllByRole('listitem')
    const r = keyRow(k, 'deploy')
    await fireEvent.click(btn(r, 'revoke'))
    await fireEvent.click(btn(r, 'revoke key'))
    await out()
  })

  it('invalid-credentials on a path other than POST /api/tokens (a dashboard read) still signs out', async () => {
    const { server } = await lists(goneAfterFirst({ ...tokenLists(TWO_KEYS), 'GET /api/canaries': () => problem('invalid-credentials', 401, 'no') }))
    expect(server).toBeTruthy()
    await out()
  })
})
