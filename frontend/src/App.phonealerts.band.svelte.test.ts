// #60 slice 3: the notice under the top bar while phone alerts fail (specification 6.2, with the owner's round-32
// drawing, which names the channel and reads "have been failing since"): shown to an admin while failing, not to
// anyone else, gone after a success, its wording for one channel and for both, its `settings` link, its place under
// the storage band, no `hide`, nothing when the read fails.
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { deferred, jsonReply, problem, stubBrowser } from './door/testkit'
import {
  FakeEventSource, NOW, OFF, OK, PA, PA_PATH, T_EARLIER, T_LAST_OK, T_TODAY, TEST, accepted, apprise, body, boot, failed, failing, firstBand, line, ntfy, phoneBand,
  phoneBandBold, phoneBandText, phoneBands, ready, reads, squash, status, storageRow, testResult, verb,
} from './App.phonealerts.kit'

const POLL_MS = 30_000
const settle = () => vi.advanceTimersByTimeAsync(0)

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

const NTFY_REFUSED = 'the token was refused, or may not write to this topic'
const NTFY_REFUSED_CAP = 'The token was refused, or may not write to this topic.'
const SLOW = 'the server did not answer in 10 seconds'
const SLOW_CAP = 'The server did not answer in 10 seconds.'
const NTFY_BAD = status(ntfy(failing(T_TODAY, 'token-refused', { status: 403, dropped_24h: 2 })))
const HEALTHY = status(ntfy(OK), apprise(OK))

interface Opts {
  hash?: string
  over?: Record<string, unknown>
  storage?: Record<string, unknown>
  routes?: Record<string, any>
}
/** Renders the app with the phone alerts read answering `reply` (a body, a handler or a list of replies). */
async function shown(reply: unknown, { hash = '#/', over = {}, storage = body(), routes = {} }: Opts = {}) {
  const handler = typeof reply === 'function' || Array.isArray(reply) ? reply : () => jsonReply(reply)
  const server = boot(storage, { hash, over, routes: { [PA]: handler as never, ...routes } })
  await ready(server)
  return server
}
const appears = () => waitFor(() => expect(phoneBand()).not.toBeNull(), { timeout: 5000 })
/** Waits until the phone alerts read has been made and the page has had time to draw its answer. */
async function quiet(server: Parameters<typeof reads>[0]) {
  await vi.waitFor(() => expect(reads(server).length).toBeGreaterThan(0))
  await new Promise((r) => setTimeout(r, 20))
}

describe('the wording', () => {
  it('ntfy failing, as drawn: the channel is named, then the sentence in capitals and a full stop', async () => {
    await shown(NTFY_BAD)
    await appears()
    expect(phoneBandBold()).toBe('Phone alerts to ntfy have been failing since 14:02.')
    expect(phoneBandText()).toBe(`Phone alerts to ntfy have been failing since 14:02. ${NTFY_REFUSED_CAP}`)
    expect(phoneBand()!.querySelectorAll('.t b')).toHaveLength(1)
  })

  it('Apprise failing: its own words for a refused password', async () => {
    await shown(status(OFF, apprise(failing(T_TODAY, 'token-refused', { status: 401 }))))
    await appears()
    expect(phoneBandText()).toBe('Phone alerts to Apprise have been failing since 14:02. The user name or password was refused.')
  })

  it('since an earlier day reads weekday, day and month', async () => {
    await shown(status(ntfy(failing(T_EARLIER, 'timed-out'))))
    await appears()
    expect(phoneBandText()).toBe(`Phone alerts to ntfy have been failing since Thu 3 Sep. ${SLOW_CAP}`)
  })

  it('a refusal with a status says it', async () => {
    await shown(status(ntfy(failing(T_TODAY, 'refused-status', { status: 502 }))))
    await appears()
    expect(phoneBandText()).toBe('Phone alerts to ntfy have been failing since 14:02. The server refused with status 502.')
  })

  it('both failing: one notice, the earlier time, each channel with its own sentence', async () => {
    await shown(status(ntfy(failing(T_TODAY, 'token-refused', { status: 403 })), apprise(failing(T_EARLIER, 'timed-out'))))
    await appears()
    expect(phoneBands()).toHaveLength(1)
    expect(phoneBandBold()).toBe('Phone alerts have been failing since Thu 3 Sep.')
    expect(phoneBandText()).toBe(`Phone alerts have been failing since Thu 3 Sep. ntfy: ${NTFY_REFUSED}. Apprise: ${SLOW}.`)
  })

  it('both failing, ntfy the earlier: the same order of channels, ntfy\'s time', async () => {
    await shown(status(ntfy(failing(T_EARLIER, 'token-refused', { status: 403 })), apprise(failing(T_TODAY, 'timed-out'))))
    await appears()
    expect(phoneBandText()).toBe(`Phone alerts have been failing since Thu 3 Sep. ntfy: ${NTFY_REFUSED}. Apprise: ${SLOW}.`)
  })

  it('both failing today: the earlier of two clock times', async () => {
    await shown(status(ntfy(failing('2026-09-05T14:02:11Z', 'timed-out')), apprise(failing('2026-09-05T09:15:00Z', 'timed-out'))))
    await appears()
    expect(phoneBandBold()).toBe('Phone alerts have been failing since 09:15.')
  })

  it('one failing while the other delivers: it names the failing channel only, so it does not say nothing gets through', async () => {
    await shown(status(ntfy(failing(T_TODAY, 'token-refused', { status: 403 })), apprise(OK)))
    await appears()
    expect(phoneBandBold()).toBe('Phone alerts to ntfy have been failing since 14:02.')
    expect(phoneBandText()).not.toMatch(/Apprise/)
  })
})

describe('when it is not shown', () => {
  it('not while both channels are off', async () => {
    const server = await shown(status())
    await quiet(server)
    expect(phoneBand()).toBeNull()
  })

  it('not while the channels deliver, or have never sent', async () => {
    for (const s of [HEALTHY, status(ntfy(), apprise())]) {
      const server = await shown(s)
      await quiet(server)
      expect(phoneBand()).toBeNull()
      cleanup()
    }
  })

  it('not for a reason left from an old failure: only failing_since says sending fails now', async () => {
    const server = await shown(status(ntfy({ last_success_at: T_LAST_OK, last_failure_at: T_TODAY, reason: 'token-refused', status: 403 })))
    await quiet(server)
    expect(phoneBand()).toBeNull()
  })

  it.each([
    ['a viewer', { username: 'wren', role: 'viewer' }],
    ['a user', { username: 'bo', role: 'user' }],
  ])('not to %s, who does not even ask', async (_who, over) => {
    const server = await shown(NTFY_BAD, { over })
    await new Promise((r) => setTimeout(r, 50))
    expect(phoneBand()).toBeNull()
    for (const live of document.querySelectorAll('[role="status"]')) expect(live.textContent).not.toMatch(/Phone alerts/)
    expect(reads(server)).toHaveLength(0)
  })

  it.each([
    ['a 500', () => problem('server-error', 500, 'boom')],
    ['a 404', () => problem('not-found', 404, 'no such thing')],
    ['a network failure', () => Promise.reject(new TypeError('network down'))],
    ['an answer that is not JSON', () => new Response('<html>', { status: 200 })],
  ])('nothing is drawn when the read fails: %s', async (_n, reply) => {
    const server = await shown(reply)
    await quiet(server)
    expect(phoneBand()).toBeNull()
    expect(document.querySelector('.ntc')).toBeNull()
  })

  it('a failed read does not break the page', async () => {
    const server = await shown(() => problem('server-error', 500, 'boom'))
    await quiet(server)
    expect(screen.getByRole('button', { name: /^avery \(/ })).toBeTruthy()
    expect(screen.queryByRole('alert')).toBeNull()
  })
})

describe('where it is shown, and its link', () => {
  const pages = [
    ['the cage', '#/'],
    ['a canary', '#/canaries/canary-iot'],
    ['visitors', '#/visitors'],
  ] as const
  it.each(pages)('on %s: shown, with a `settings` link to the settings page', async (_n, hash) => {
    await shown(NTFY_BAD, { hash })
    await appears()
    const link = within(phoneBand()!).getByRole('link', { name: 'settings' })
    expect(link.getAttribute('href')).toMatch(/#\/settings$/)
  })

  it('on the settings page: shown, and the `settings` link is left out', async () => {
    await shown(NTFY_BAD, { hash: '#/settings' })
    await appears()
    expect(phoneBandText()).toBe(`Phone alerts to ntfy have been failing since 14:02. ${NTFY_REFUSED_CAP}`)
    expect(within(phoneBand()!).queryByRole('link', { name: 'settings' })).toBeNull()
    expect(within(phoneBand()!).queryAllByRole('link')).toHaveLength(0)
  })

  it('the link goes to the settings page', async () => {
    await shown(NTFY_BAD)
    await appears()
    await fireEvent.click(within(phoneBand()!).getByRole('link', { name: 'settings' }))
    await screen.findByRole('main', { name: 'settings' })
  })

  it('has no hide: neither a control in the notice nor a way to put it away', async () => {
    await shown(NTFY_BAD)
    await appears()
    const b = phoneBand()!
    expect(within(b).queryByRole('button')).toBeNull()
    expect(within(b).queryByText(/hide/i)).toBeNull()
    expect(localStorage.length).toBe(0)
  })
})

describe('with the storage band', () => {
  it('amber storage band first, the phone alerts notice under it, and only the storage band has `hide`', async () => {
    await shown(NTFY_BAD, { storage: storageRow('close').body })
    await appears()
    const bands = Array.from(document.querySelectorAll<HTMLElement>('.ntc'))
    expect(bands).toHaveLength(2)
    expect(bands[0]).toBe(firstBand())
    expect(squash(bands[0].textContent)).toMatch(/^Alert storage is 86% full/)
    expect(bands[1]).toBe(phoneBand())
    expect(within(bands[0]).getByRole('button', { name: 'hide' })).toBeTruthy()
    expect(within(bands[1]).queryByRole('button', { name: 'hide' })).toBeNull()
  })

  it('red storage band first, the phone alerts notice under it, in a status region of its own', async () => {
    await shown(NTFY_BAD, { storage: storageRow('over').body })
    await appears()
    const red = firstBand()!
    expect(red.classList.contains('r')).toBe(true)
    expect(red.compareDocumentPosition(phoneBand()!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(phoneBand()!.classList.contains('r')).toBe(false)
    const live = phoneBand()!.closest('[role="status"]')
    expect(live).not.toBeNull()
    expect(live!.contains(red)).toBe(false)
  })

  it('hiding the storage band leaves the phone alerts notice', async () => {
    await shown(NTFY_BAD, { storage: storageRow('close').body })
    await appears()
    await fireEvent.click(within(firstBand()!).getByRole('button', { name: 'hide' }))
    await waitFor(() => expect(document.querySelectorAll('.ntc')).toHaveLength(1))
    expect(phoneBand()).not.toBeNull()
  })

  it('with no storage band the notice is the only one', async () => {
    await shown(NTFY_BAD)
    await appears()
    expect(document.querySelectorAll('.ntc')).toHaveLength(1)
  })
})

describe('announced when it appears', () => {
  it('amber: it sits in a status region that was in the page before it filled, not an alert', async () => {
    const d = deferred<Response>()
    const server = await shown(() => d.promise)
    const before = Array.from(document.querySelectorAll('[role="status"]'))
    expect(before.length).toBeGreaterThan(0)
    d.resolve(jsonReply(NTFY_BAD))
    await appears()
    const live = phoneBand()!.closest('[role="status"]')
    expect(live).not.toBeNull()
    expect(before).toContain(live)
    expect(phoneBand()!.closest('[role="alert"]')).toBeNull()
    expect(reads(server).length).toBeGreaterThan(0)
  })
})

describe('it follows the 30 second read', () => {
  beforeEach(() => {
    vi.useRealTimers()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
  })
  const mount = async (reply: unknown, hash = '#/') => {
    const server = boot(body(), { hash, routes: { [PA]: reply as never } })
    await vi.waitFor(() => expect(reads(server).length).toBeGreaterThan(0))
    await settle()
    return server
  }

  it('gone after a success: the next read says sending works again', async () => {
    const server = await mount([jsonReply(NTFY_BAD), jsonReply(status(ntfy(OK)))])
    await vi.waitFor(() => expect(phoneBand()).not.toBeNull())
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await vi.waitFor(() => expect(phoneBand()).toBeNull())
    expect(reads(server).length).toBeGreaterThanOrEqual(2)
  })

  it('shown when a later read finds sending failing', async () => {
    await mount([jsonReply(HEALTHY), jsonReply(NTFY_BAD)])
    await settle()
    expect(phoneBand()).toBeNull()
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await vi.waitFor(() => expect(phoneBand()).not.toBeNull())
  })

  it('one channel mending leaves the other\'s notice, naming only the one still failing', async () => {
    const both = status(ntfy(failing(T_TODAY, 'token-refused', { status: 403 })), apprise(failing(T_EARLIER, 'timed-out')))
    const server = await mount([jsonReply(both), jsonReply(status(ntfy(OK), apprise(failing(T_EARLIER, 'timed-out'))))])
    await vi.waitFor(() => expect(phoneBandBold()).toBe('Phone alerts have been failing since Thu 3 Sep.'))
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await vi.waitFor(() => expect(phoneBandBold()).toBe('Phone alerts to Apprise have been failing since Thu 3 Sep.'))
    expect(reads(server).length).toBeGreaterThanOrEqual(2)
  })

  it('a viewer is never read for, however long the page stays open', async () => {
    const server = boot(body(), { over: { username: 'wren', role: 'viewer' }, routes: { [PA]: () => jsonReply(NTFY_BAD) } })
    await vi.advanceTimersByTimeAsync(POLL_MS * 3)
    expect(server.to('GET', PA_PATH)).toHaveLength(0)
    expect(phoneBand()).toBeNull()
  })
})

describe('after the test action on the settings page (a test is a send, specification 5.2)', () => {
  const press = async () => {
    const main = await screen.findByRole('main', { name: 'settings' })
    const sec = await within(main).findByRole('region', { name: 'phone alerts' })
    await waitFor(() => expect(verb(sec)).not.toBeNull())
    await fireEvent.click(verb(sec)!)
    return sec
  }

  it('an accepted test clears the notice at once, without waiting for the 30 seconds, and the row follows', async () => {
    let tested = false
    const mended = status(ntfy({ last_success_at: '2026-09-05T22:04:00Z' }))
    await shown(() => jsonReply(tested ? mended : NTFY_BAD), {
      hash: '#/settings',
      routes: { [TEST]: () => ((tested = true), jsonReply(testResult(accepted))) },
    })
    await appears()
    const sec = await press()
    await waitFor(() => expect(line(sec, 'ntfy: Accepted by the server; check your phone.')).not.toBeNull())
    await waitFor(() => expect(phoneBand()).toBeNull())
    expect(screen.queryByText('failing', { exact: true })).toBeNull()
  })

  it('a failed test brings the notice up at once, with the sentence in the answer and in the band', async () => {
    let tested = false
    const worse = status(ntfy(OK), apprise(failing('2026-09-05T22:04:00Z', 'token-refused', { status: 401 })))
    await shown(() => jsonReply(tested ? worse : HEALTHY), {
      hash: '#/settings',
      routes: { [TEST]: () => ((tested = true), jsonReply(testResult(accepted, failed('token-refused', 401)))) },
    })
    const sec = await press()
    await waitFor(() => expect(line(sec, 'Apprise: The user name or password was refused.')).not.toBeNull())
    await appears()
    expect(phoneBandText()).toBe('Phone alerts to Apprise have been failing since 22:04. The user name or password was refused.')
  })
})
