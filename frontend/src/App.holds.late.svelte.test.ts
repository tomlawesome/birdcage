// #189 slice 2, fix review F2: a late answer never touches a panel it was not sent from. A verb is sent for bo; while
// it is pending the admin opens ines's panel and types a password; then bo's answer arrives. ines's panel stays open
// with what was typed, shows no refusal that was bo's, and the focus does not move. The list is still read again after
// a success. The same for the older verbs that share the one-request-at-a-time runner (here: `remove`).
import { cleanup, fireEvent, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { deferred, jsonReply, problem, stubBrowser } from './door/testkit'
import { ADMIN_PW, AVERY, BO, FakeEventSource, HOLDS, INES, NOW, answers, btn, field, heldRow, holds, lastBtn, lockedRow, row, settings, type, userReads } from './App.holds.kit'

beforeEach(() => {
  stubBrowser()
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

const BO_PATH = '/api/auth/users/u3'
const TYPED = 'typed-for-ines-1'
const quiet = () => new Promise((r) => setTimeout(r, 50))

/** bo's verb is sent and left pending; ines's panel is then opened and a password typed in it. */
async function setUp(verb: 'unlock' | 'remove') {
  const answer = deferred<Response>()
  const route = verb === 'unlock' ? `POST ${BO_PATH}/unlock` : `DELETE ${BO_PATH}`
  const { server, people } = await settings([AVERY, heldRow(INES), lockedRow(BO)], { [HOLDS]: answers(holds()), [route]: () => answer.promise })
  const bo = row(people, 'bo')
  await fireEvent.click(btn(bo, verb === 'unlock' ? 'unlock' : 'remove'))
  await type(field(bo, 'Your password'), ADMIN_PW)
  await fireEvent.click(lastBtn(bo, verb === 'unlock' ? 'unlock' : /^remove bo$/))
  await vi.waitFor(() => expect(server.to(verb === 'unlock' ? 'POST' : 'DELETE', verb === 'unlock' ? `${BO_PATH}/unlock` : BO_PATH)).toHaveLength(1))
  const ines = row(people, 'ines')
  await fireEvent.click(btn(ines, 'allow next sign-in'))
  await type(field(ines, 'Your password'), TYPED)
  expect(document.activeElement).toBe(field(ines, 'Your password'))
  return { server, people, ines, answer }
}

describe.each([['unlock'], ['remove']] as const)('F2: bo\'s %s answers while ines\'s panel is open', (verb) => {
  it('200: ines\'s panel stays open with the password typed in it, and the list is read again', async () => {
    const { server, people, answer } = await setUp(verb)
    const reads = userReads(server).length
    answer.resolve(jsonReply(verb === 'unlock' ? { username: 'bo', wasDisabled: false, wasLockedOut: true } : {}))
    await waitFor(() => expect(userReads(server).length).toBeGreaterThan(reads))
    await quiet()
    const ines = row(people, 'ines')
    expect(field(ines, 'Your password').value).toBe(TYPED)
    expect(within(ines).getAllByRole('button', { name: 'allow next sign-in' })).toHaveLength(1)
    expect(document.activeElement).toBe(field(ines, 'Your password'))
  })

  it('401 Incorrect password: nothing of it in ines\'s panel, her password is kept, the focus stays where it was', async () => {
    const { people, answer } = await setUp(verb)
    answer.resolve(problem('invalid-credentials', 401, 'incorrect password'))
    await quiet()
    const ines = row(people, 'ines')
    expect(within(ines).queryByRole('alert')).toBeNull()
    expect(ines.textContent).not.toContain('Incorrect password.')
    expect(field(ines, 'Your password').value).toBe(TYPED)
    expect(document.activeElement).toBe(field(ines, 'Your password'))
  })
})
