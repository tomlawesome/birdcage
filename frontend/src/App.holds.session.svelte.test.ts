// #189 slice 2, fix review F4: the notice about accounts belongs to the signed-in admin and to the newest read.
// (a) An admin really signs out and another person signs in: nothing of the first admin's notice shows, and a late
// answer to the first admin's read changes nothing. (b) Two reads answered in reverse order: the newer read's data
// stays. These pass on today's code; each fails if the guard it is about is taken out of App.svelte.
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { accountReply, deferred, jsonReply, session, stubBrowser } from './door/testkit'
import { ADMIN_PW, AVERY, BO, FakeEventSource, NOW, POLL_MS, acctBand, acctBands, boldOf, btn, field, holdReads, holds, lastBtn, lockedHold, lockedRow, mount, row, type } from './App.holds.kit'

beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  localStorage.clear()
  location.hash = ''
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  onSignedOut(() => {})
  location.hash = ''
})

const admin = (username: string) => session({ authenticated: true, username, role: 'admin', hasTOTP: true, passkeys: { count: 0, status: 'ready' } })
/** Every read of the holds route waits for the test to answer it. */
function readsToAnswer() {
  const reads: ReturnType<typeof deferred<Response>>[] = []
  const handler = () => {
    const d = deferred<Response>()
    reads.push(d)
    return d.promise
  }
  return { reads, handler }
}
const LOCKED_BO = () => jsonReply(holds(lockedHold('l1', 'bo')))

/** avery is signed in with her holds read pending; the routes let her sign out and bea sign in. */
function averyThenBea() {
  let who: string | null = 'avery'
  const { reads, handler } = readsToAnswer()
  const server = mount({
    holds: handler,
    routes: {
      'GET /api/auth/session': () => jsonReply(who ? admin(who) : session()),
      'POST /api/auth/logout': () => {
        who = null
        return jsonReply({})
      },
      'POST /api/auth/login': () => {
        who = 'bea'
        return accountReply('bea', 'admin')
      },
    },
  })
  return { server, reads }
}
async function signOut() {
  await fireEvent.click(await screen.findByRole('button', { name: 'avery (admin)' }))
  await fireEvent.click(await screen.findByRole('menuitem', { name: 'Sign out' }))
  await screen.findByPlaceholderText('account')
}
async function signInAsBea() {
  await fireEvent.input(screen.getByPlaceholderText('account'), { target: { value: 'bea' } })
  await fireEvent.input(screen.getByPlaceholderText('password'), { target: { value: 'fake-bea-password-1' } })
  await fireEvent.click(screen.getByRole('button', { name: 'Enter' }))
  await screen.findByRole('button', { name: 'bea (admin)' })
}

describe('F4a: another admin signs in after the first signs out', () => {
  it('nothing of the first admin\'s notice shows while the second admin\'s read is still out', async () => {
    const { reads } = averyThenBea()
    await vi.waitFor(() => expect(reads).toHaveLength(1))
    reads[0].resolve(LOCKED_BO())
    await waitFor(() => expect(acctBand(false)).not.toBeNull(), { timeout: 5000 })
    expect(boldOf(acctBand(false))).toBe('bo is locked out until 22:19.')
    await signOut()
    expect(acctBands()).toHaveLength(0)
    await signInAsBea()
    await vi.waitFor(() => expect(reads).toHaveLength(2))
    await new Promise((r) => setTimeout(r, 50))
    expect(acctBands()).toHaveLength(0)
  })

  it('a late answer to the first admin\'s read, arriving at the door, is not drawn for the second admin', async () => {
    const { reads } = averyThenBea()
    await vi.waitFor(() => expect(reads).toHaveLength(1))
    await signOut()
    reads[0].resolve(LOCKED_BO())
    await new Promise((r) => setTimeout(r, 50))
    await signInAsBea()
    await vi.waitFor(() => expect(reads).toHaveLength(2))
    await new Promise((r) => setTimeout(r, 50))
    expect(acctBands()).toHaveLength(0)
  })
})

describe('F4b: two reads answered in reverse order', () => {
  it('the newer read\'s data stays when the older read answers last', async () => {
    vi.useRealTimers()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
    // Read 1 answers at once; read 2 (the poll) is left waiting; read 3 (after unlocking bo) answers at once, newer.
    const slow = deferred<Response>()
    let n = 0
    const server = mount({
      hash: '#/settings',
      holds: () => (++n === 2 ? slow.promise : jsonReply(holds(lockedHold(n === 1 ? 'l1' : 'l2', n === 1 ? 'bo' : 'kit')))),
      users: [AVERY, lockedRow(BO)],
      routes: { 'POST /api/auth/users/u3/unlock': () => jsonReply({ username: 'bo', wasDisabled: false, wasLockedOut: true }) },
    })
    const people = await screen.findByRole('region', { name: 'people' })
    await vi.waitFor(() => expect(acctBand(false)).not.toBeNull())
    expect(boldOf(acctBand(false))).toBe('bo is locked out until 22:19.')
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await vi.waitFor(() => expect(holdReads(server)).toHaveLength(2))
    const r = row(people, 'bo')
    await fireEvent.click(btn(r, 'unlock'))
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'unlock'))
    await vi.waitFor(() => expect(holdReads(server)).toHaveLength(3))
    await vi.waitFor(() => expect(boldOf(acctBand(false))).toBe('kit is locked out until 22:19.'))
    slow.resolve(LOCKED_BO())
    await vi.advanceTimersByTimeAsync(10)
    expect(boldOf(acctBand(false))).toBe('kit is locked out until 22:19.')
    expect(acctBands()).toHaveLength(1)
  })
})
