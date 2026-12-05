// #49 keep-for screen, review findings: a passkey step-up that does not complete, and a 409 whose re-read shows the host state.
import { cleanup, fireEvent, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { jsonReply, stubBrowser, stubCredentials } from './door/testkit'
import { FakeEventSource, HIST, KEEP_ROUTE, NOT_ANSWERED, NOW_ON_HOST, TODAY_NOW, VAR, changeButton, daysField, keepBody, keepRoutes, keepScreen, openRow, putPath, refusalIn, rowOf, smallOf, typeDays } from './App.keep.kit'

beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(TODAY_NOW)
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

// What People says when the passkey prompt gives no credential: its `sentence(err)` of a CeremonyError, SECOND_FAILED.
const PASSKEY_FAILED = 'That did not work. Try again.'

describe('step-up by passkey that does not complete (K24)', () => {
  it('a dismissed prompt sends no PUT, says People\'s line, does not re-read, and keeps the row open as typed', async () => {
    const creds = stubCredentials()
    creds.get.mockRejectedValue(new DOMException('The operation either timed out or was not allowed.', 'NotAllowedError'))
    const options = { publicKey: { challenge: 'AQID', rpId: 'localhost', allowCredentials: [] } }
    const { region, server } = await keepScreen(keepBody(), {
      over: { hasTOTP: false, passkeys: { count: 1, status: 'ready' } },
      routes: { 'POST /api/auth/step-up/passkey/begin': jsonReply(options) },
    })
    await openRow(region, 'history')
    typeDays(rowOf(region, 'history'), '90')
    fireEvent.input(within(rowOf(region, 'history')).getByLabelText('Your password', { selector: 'input' }), { target: { value: 'pw-fake-1' } })
    const before = server.to('GET', KEEP_ROUTE).length
    fireEvent.click(within(rowOf(region, 'history')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(creds.get).toHaveBeenCalled())
    await vi.waitFor(() => expect(refusalIn(rowOf(region, 'history'))).toBe(PASSKEY_FAILED))
    expect(refusalIn(rowOf(region, 'history'))).not.toBe(NOT_ANSWERED)
    expect(server.to('PUT', putPath('history'))).toHaveLength(0)
    expect(server.to('GET', KEEP_ROUTE)).toHaveLength(before)
    const r = rowOf(region, 'history')
    expect(r.classList.contains('arm')).toBe(true)
    expect(daysField(r)!.value).toBe('90')
  })
})

describe('a 409 whose re-read shows the host state', () => {
  it('the row shows the host state, with the line, and no way to save again', async () => {
    const k = keepRoutes(keepBody())
    k.routes['PUT ' + putPath('history')] = () => {
      k.cur.body = keepBody({ history: { days: 30, source: 'host' } })
      return jsonReply({ error: 'set on the host' }, 409)
    }
    const { region, server } = await keepScreen(k)
    await openRow(region, 'history')
    typeDays(rowOf(region, 'history'), '400')
    fireEvent.click(within(rowOf(region, 'history')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(server.to('PUT', putPath('history'))).toHaveLength(1))
    await vi.waitFor(() => expect(rowOf(region, 'history').classList.contains('arm')).toBe(false))
    const r = rowOf(region, 'history')
    expect(daysField(r)).toBeNull()
    expect(changeButton(r)).toBeNull()
    expect(within(r).queryByRole('button', { name: /^save/ })).toBeNull()
    expect(smallOf(r)).toContain(`Set on the host by ${VAR.history}. Change it there. ${HIST}`)
    expect((r.textContent ?? '').replace(/\s+/g, ' ')).toContain(NOW_ON_HOST)
  })
})
