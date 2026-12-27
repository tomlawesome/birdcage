// #60 review faults on the phone alerts screen, as regression tests written from the required behaviour:
// 1. with the red storage band showing, the phone notice's status region is in the page before it fills (same node),
// 2. a test answer landing does not steal focus from a field the user moved to,
// 3. a test answer landing after leaving the settings page still re-reads the status at once.
import { cleanup, fireEvent, screen, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { deferred, jsonReply, problem, stubBrowser } from './door/testkit'
import { FakeEventSource, NOW, OK, PA, PA_PATH, TEST, accepted, apprise, body, boot, failing, ntfy, reads, section, squash, status, storageRow, testResult, verb } from './App.phonealerts.kit'

const POLL_MS = 30_000
const settle = async () => {
  for (let i = 0; i < 5; i++) await vi.advanceTimersByTimeAsync(0)
}

beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers()
  vi.setSystemTime(NOW)
  localStorage.clear()
  location.hash = ''
})
afterEach(() => {
  cleanup()
  document.querySelectorAll('input.elsewhere').forEach((e) => e.remove())
  vi.useRealTimers()
  vi.unstubAllGlobals()
  onSignedOut(() => {})
  location.hash = ''
})

const HEALTHY = status(ntfy(OK), apprise(OK))
const BAD = status(ntfy(failing('2026-09-05T14:02:11Z', 'token-refused', { status: 403 })))

const red = () => document.querySelector<HTMLElement>('.ntc.r')
/** The status regions that come after the red storage band (the red band is itself outside any live region). */
const liveAfterRed = () =>
  Array.from(document.querySelectorAll<HTMLElement>('[role="status"]')).filter(
    (e) => !e.contains(red()) && !!(red()!.compareDocumentPosition(e) & Node.DOCUMENT_POSITION_FOLLOWING),
  )
const phoneNotices = () => Array.from(document.querySelectorAll<HTMLElement>('.ntc')).filter((b) => /^Phone alerts/.test(squash(b.querySelector('.t')?.textContent)))

describe('red storage band: the phone notice\'s status region', () => {
  it('is in the page and empty while healthy, fills as the same node on a failing poll, and empties again on recovery', async () => {
    const server = boot(storageRow('over').body, { routes: { [PA]: [jsonReply(HEALTHY), jsonReply(BAD), jsonReply(HEALTHY)] as never } })
    await vi.waitFor(() => expect(reads(server).length).toBeGreaterThan(0))
    await settle()
    expect(red()).not.toBeNull()
    expect(phoneNotices()).toHaveLength(0)
    const live = liveAfterRed()
    expect(live).toHaveLength(1)
    const node = live[0]
    expect(squash(node.textContent)).toBe('')

    await vi.advanceTimersByTimeAsync(POLL_MS)
    await settle()
    expect(phoneNotices()).toHaveLength(1)
    expect(liveAfterRed()).toEqual([node])
    expect(node.isConnected).toBe(true)
    expect(node.contains(phoneNotices()[0])).toBe(true)
    expect(squash(node.textContent)).toMatch(/^Phone alerts to ntfy have been failing/)

    await vi.advanceTimersByTimeAsync(POLL_MS)
    await settle()
    expect(phoneNotices()).toHaveLength(0)
    expect(node.isConnected).toBe(true)
    expect(liveAfterRed()).toEqual([node])
    expect(squash(node.textContent)).toBe('')
  })
})

describe('the test alert answer and focus', () => {
  async function open(testReply: Promise<Response>) {
    const server = boot(body(), { hash: '#/settings', routes: { [PA]: () => jsonReply(HEALTHY), [TEST]: () => testReply } })
    await vi.waitFor(() => expect(reads(server).length).toBeGreaterThan(0))
    await settle()
    const main = await vi.waitFor(() => screen.getByRole('main', { name: 'settings' }))
    const sec = await vi.waitFor(() => within(main).getByRole('region', { name: 'phone alerts' }))
    await vi.waitFor(() => expect(verb(sec)).not.toBeNull())
    return { server, sec }
  }

  it('focus moved to a field elsewhere while sending: it stays there, with what was typed', async () => {
    const d = deferred<Response>()
    const { sec } = await open(d.promise)
    await fireEvent.click(verb(sec)!)
    await settle()
    const field = document.createElement('input')
    field.className = 'elsewhere'
    document.body.appendChild(field)
    field.focus()
    await fireEvent.input(field, { target: { value: 'half a sentence' } })
    expect(document.activeElement).toBe(field)
    d.resolve(jsonReply(testResult(accepted)))
    await settle()
    await vi.waitFor(() => expect(within(sec).queryByText(/Accepted by the server/)).not.toBeNull())
    await settle()
    expect(document.activeElement).toBe(field)
    expect(field.value).toBe('half a sentence')
  })

  it('focus not moved (on the body, the button being disabled): it returns to the test button', async () => {
    const d = deferred<Response>()
    const { sec } = await open(d.promise)
    await fireEvent.click(verb(sec)!)
    await settle()
    ;(document.activeElement as HTMLElement | null)?.blur()
    expect(document.activeElement).toBe(document.body)
    d.resolve(jsonReply(testResult(accepted)))
    await settle()
    await vi.waitFor(() => expect(verb(sec)).not.toBeNull())
    await settle()
    expect(document.activeElement).toBe(verb(sec))
  })
})

describe('the test alert answer after leaving the settings page', () => {
  it.each([
    ['an accepted answer', () => jsonReply(testResult(accepted))],
    ['a failed answer', () => problem('server-error', 500, 'boom')],
  ])('%s: the status is read again at once, not at the next 30 second poll', async (_n, answer) => {
    const d = deferred<Response>()
    const server = boot(body(), { hash: '#/settings', routes: { [PA]: () => jsonReply(HEALTHY), [TEST]: () => d.promise } })
    await vi.waitFor(() => expect(reads(server).length).toBeGreaterThan(0))
    await settle()
    const main = await vi.waitFor(() => screen.getByRole('main', { name: 'settings' }))
    const sec = await vi.waitFor(() => within(main).getByRole('region', { name: 'phone alerts' }))
    await vi.waitFor(() => expect(verb(sec)).not.toBeNull())
    await fireEvent.click(verb(sec)!)
    await settle()
    expect(server.to('POST', '/api/admin/phone-alerts/test')).toHaveLength(1)

    location.hash = '#/'
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    await settle()
    await vi.waitFor(() => expect(screen.queryByRole('main', { name: 'settings' })).toBeNull())
    await settle()
    const before = server.to('GET', PA_PATH).length

    d.resolve(answer())
    await settle()
    expect(server.to('GET', PA_PATH).length).toBe(before + 1)
  })
})
