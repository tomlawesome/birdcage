// #60 slice 3: the `phone alerts` section of the settings page -- every row state, the test action's outcomes,
// no action when both channels are off, the line about deploy tokens, admins only.
// Written from the specification (section 6.1) and the owner's drawing (round 32); the words are gen.py's.
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { deferred, jsonReply, problem, stubBrowser } from './door/testkit'
import {
  ACCEPTED_LINE, APPRISE_HOST, FakeEventSource, NOW, NTFY_HOST, NTFY_TOPIC, OFF, OK, PA, PA_PATH, SENT_BY, T_EARLIER, T_LAST_OK, T_LAST_OK_EARLIER, T_TODAY, TEST, TEST_PATH,
  accepted, apprise, body, boot, channelRow, failed, failing, line, notSetUp, ntfy, ready, section, squash, status, testResult, verb,
} from './App.phonealerts.kit'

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

/** Opens #/settings as the admin with the phone alerts read answering `reply` (a body, or a handler / list). */
async function open(reply: unknown, routes: Record<string, any> = {}, over: Record<string, unknown> = {}) {
  const handler = typeof reply === 'function' || Array.isArray(reply) ? reply : () => jsonReply(reply)
  const server = boot(body(), { hash: '#/settings', over, routes: { [PA]: handler as never, ...routes } })
  await ready(server)
  const main = await screen.findByRole('main', { name: 'settings' })
  const sec = await section(main)
  return { server, main, sec }
}
/** Waits for a channel's row to have said something, then returns it. */
async function rowOf(sec: HTMLElement, name: 'ntfy' | 'Apprise') {
  await waitFor(() => expect(within(sec).queryAllByRole('listitem').length).toBeGreaterThan(0))
  return channelRow(sec, name)
}

describe('the section', () => {
  it('is a region named phone alerts, after keys, with a row for each channel', async () => {
    const { main, sec } = await open(status())
    const regions = within(main).getAllByRole('region').map((r) => r.getAttribute('aria-label'))
    expect(regions.indexOf('phone alerts')).toBe(regions.indexOf('keys') + 1)
    expect(regions.at(-1)).toBe('phone alerts')
    await waitFor(() => expect(within(sec).getAllByRole('listitem')).toHaveLength(2))
    expect(channelRow(sec, 'ntfy')).toBeTruthy()
    expect(channelRow(sec, 'Apprise')).toBeTruthy()
  })

  it('reads GET /api/settings/phone-alerts', async () => {
    const { server, sec } = await open(status())
    await rowOf(sec, 'ntfy')
    expect(server.to('GET', PA_PATH).length).toBeGreaterThan(0)
  })

  it('says, in every state, what sends an alert: the line about deploy tokens, as drawn', async () => {
    for (const s of [status(), status(ntfy(OK)), status(ntfy(failing(T_TODAY, 'token-refused')), apprise(OK))]) {
      const { sec } = await open(s)
      await rowOf(sec, 'ntfy')
      expect(line(sec, SENT_BY)).not.toBeNull()
      cleanup()
    }
  })
})

describe('6.1 a channel that is off', () => {
  it('ntfy: the pill `off` and which settings turn it on (drawn: no leading "Off.")', async () => {
    const { sec } = await open(status())
    const r = await rowOf(sec, 'ntfy')
    expect(within(r).getByText('off', { exact: true })).toBeTruthy()
    expect(line(r, 'Set it up with BIRDCAGE_ALERTS_NTFY_URL, BIRDCAGE_ALERTS_NTFY_TOPIC and BIRDCAGE_ALERTS_NTFY_TOKEN_FILE on the host.')).not.toBeNull()
    expect(squash(r.textContent)).not.toMatch(/Off\./)
  })

  it('Apprise: the pill `off` and which settings turn it on', async () => {
    const { sec } = await open(status())
    const r = await rowOf(sec, 'Apprise')
    expect(within(r).getByText('off', { exact: true })).toBeTruthy()
    expect(line(r, 'Set it up with BIRDCAGE_ALERTS_APPRISE_URL and BIRDCAGE_ALERTS_APPRISE_KEY on the host.')).not.toBeNull()
  })

  it('a channel that is on has no set-up sentence', async () => {
    const { sec } = await open(status(ntfy(OK), apprise(OK)))
    const r = await rowOf(sec, 'ntfy')
    expect(squash(r.textContent)).not.toMatch(/Set it up with/)
    expect(squash(channelRow(sec, 'Apprise').textContent)).not.toMatch(/Set it up with/)
  })
})

describe('6.1 a channel that is on', () => {
  it('nothing sent yet: the pill `on`, host, topic and `no alert sent yet`', async () => {
    const { sec } = await open(status(ntfy(), apprise(OK)))
    const r = await rowOf(sec, 'ntfy')
    expect(within(r).getByText('on', { exact: true })).toBeTruthy()
    expect(line(r, `${NTFY_HOST} · topic ${NTFY_TOPIC} · no alert sent yet`)).not.toBeNull()
    expect(squash(r.textContent)).not.toMatch(/failing|dropped/i)
  })

  it('the last send accepted today: `last alert accepted 21:40`', async () => {
    const { sec } = await open(status(ntfy(OK)))
    const r = await rowOf(sec, 'ntfy')
    expect(within(r).getByText('on', { exact: true })).toBeTruthy()
    expect(line(r, `${NTFY_HOST} · topic ${NTFY_TOPIC} · last alert accepted 21:40`)).not.toBeNull()
    expect(squash(r.textContent)).not.toMatch(/no alert sent yet/)
  })

  it('the last send accepted on an earlier day: weekday, day and month', async () => {
    const { sec } = await open(status(ntfy({ last_success_at: T_LAST_OK_EARLIER })))
    const r = await rowOf(sec, 'ntfy')
    expect(line(r, `${NTFY_HOST} · topic ${NTFY_TOPIC} · last alert accepted Tue 1 Sep`)).not.toBeNull()
  })

  it('Apprise shows the host only, no topic', async () => {
    const { sec } = await open(status(OFF, apprise(OK)))
    const r = await rowOf(sec, 'Apprise')
    expect(within(r).getByText('on', { exact: true })).toBeTruthy()
    expect(line(r, `${APPRISE_HOST} · last alert accepted 21:40`)).not.toBeNull()
    expect(squash(r.textContent)).not.toMatch(/topic/)
  })

  it('a stale reason after a success is not failing: only failing_since says so', async () => {
    const { sec } = await open(status(ntfy({ last_success_at: T_LAST_OK, last_failure_at: T_TODAY, reason: 'token-refused', status: 403, dropped_24h: 0 })))
    const r = await rowOf(sec, 'ntfy')
    expect(within(r).getByText('on', { exact: true })).toBeTruthy()
    expect(within(r).queryByText('failing', { exact: true })).toBeNull()
    expect(squash(r.textContent)).not.toMatch(/Failing since|refused/)
  })
})

describe('6.1 a channel that is failing', () => {
  it('ntfy, as drawn: the pill `failing`, since when and why, the alerts dropped, and the facts stay', async () => {
    const { sec } = await open(
      status(ntfy({ ...failing(T_TODAY, 'token-refused', { status: 403, dropped_24h: 2 }), last_success_at: T_LAST_OK_EARLIER })),
    )
    const r = await rowOf(sec, 'ntfy')
    expect(within(r).getByText('failing', { exact: true })).toBeTruthy()
    expect(within(r).queryByText('on', { exact: true })).toBeNull()
    expect(
      line(r, 'Failing since 14:02: the token was refused, or may not write to this topic. 2 alerts dropped in the last 24 hours.'),
    ).not.toBeNull()
    expect(line(r, `${NTFY_HOST} · topic ${NTFY_TOPIC} · last alert accepted Tue 1 Sep`)).not.toBeNull()
  })

  it('one dropped alert is singular', async () => {
    const { sec } = await open(status(ntfy(failing(T_TODAY, 'timed-out', { dropped_24h: 1 }))))
    const r = await rowOf(sec, 'ntfy')
    expect(line(r, 'Failing since 14:02: the server did not answer in 10 seconds. 1 alert dropped in the last 24 hours.')).not.toBeNull()
  })

  it('none dropped: no dropped line', async () => {
    const { sec } = await open(status(ntfy(failing(T_TODAY, 'timed-out'))))
    const r = await rowOf(sec, 'ntfy')
    expect(line(r, 'Failing since 14:02: the server did not answer in 10 seconds.')).not.toBeNull()
    expect(squash(r.textContent)).not.toMatch(/dropped/)
  })

  it('since an earlier day reads weekday, day and month (UTC)', async () => {
    const { sec } = await open(status(OFF, apprise(failing(T_EARLIER, 'timed-out', { dropped_24h: 3 }))))
    const r = await rowOf(sec, 'Apprise')
    expect(within(r).getByText('failing', { exact: true })).toBeTruthy()
    expect(line(r, 'Failing since Thu 3 Sep: the server did not answer in 10 seconds. 3 alerts dropped in the last 24 hours.')).not.toBeNull()
  })

  it('Apprise says its own words for a refused password; ntfy says its own for a refused token', async () => {
    const { sec } = await open(status(ntfy(failing(T_TODAY, 'token-refused', { status: 403 })), apprise(failing(T_TODAY, 'token-refused', { status: 401 }))))
    const n = await rowOf(sec, 'ntfy')
    expect(line(n, 'Failing since 14:02: the token was refused, or may not write to this topic.')).not.toBeNull()
    expect(line(channelRow(sec, 'Apprise'), 'Failing since 14:02: the user name or password was refused.')).not.toBeNull()
  })

  it('a refusal with a status says the status', async () => {
    const { sec } = await open(status(ntfy(failing(T_TODAY, 'refused-status', { status: 502 }))))
    const r = await rowOf(sec, 'ntfy')
    expect(line(r, 'Failing since 14:02: the server refused with status 502.')).not.toBeNull()
  })

  it('with no accepted send on record the facts do not claim one', async () => {
    const { sec } = await open(status(ntfy(failing(T_TODAY, 'cannot-connect'))))
    const r = await rowOf(sec, 'ntfy')
    expect(line(r, 'Failing since 14:02: could not connect to the server.')).not.toBeNull()
    expect(squash(r.textContent)).not.toMatch(/last alert accepted/)
  })

  it('one of two failing: the other row is unaffected', async () => {
    const { sec } = await open(status(ntfy(failing(T_TODAY, 'token-refused', { dropped_24h: 2 })), apprise(OK)))
    await rowOf(sec, 'ntfy')
    const a = channelRow(sec, 'Apprise')
    expect(within(a).getByText('on', { exact: true })).toBeTruthy()
    expect(squash(a.textContent)).not.toMatch(/Failing since|dropped/)
  })
})

describe('6.1 the test row: when it can be used', () => {
  it('a channel is on: the verb `send a test alert`', async () => {
    const { sec } = await open(status(ntfy(OK)))
    await rowOf(sec, 'ntfy')
    expect(verb(sec)).not.toBeNull()
    expect(line(sec, 'Nothing to test: no channel is set up.')).toBeNull()
  })

  it('only Apprise on: the verb is there', async () => {
    const { sec } = await open(status(OFF, apprise(OK)))
    await rowOf(sec, 'Apprise')
    expect(verb(sec)).not.toBeNull()
  })

  it('both off: no verb at all, not even a disabled one, and the quiet sentence instead', async () => {
    const { sec } = await open(status())
    await rowOf(sec, 'ntfy')
    expect(within(sec).queryByRole('button', { name: /test/i })).toBeNull()
    expect(within(sec).queryByText(/send a test alert/)).toBeNull()
    expect(line(sec, 'Nothing to test: no channel is set up.')).not.toBeNull()
  })
})

describe('6.1 the test action', () => {
  const press = async (sec: HTMLElement) => fireEvent.click(verb(sec)!)

  it('sends one POST with the forgery-protection header and no body', async () => {
    const { server, sec } = await open(status(ntfy(OK)), { [TEST]: () => jsonReply(testResult(accepted)) })
    await rowOf(sec, 'ntfy')
    await press(sec)
    await waitFor(() => expect(line(sec, ACCEPTED_LINE)).not.toBeNull())
    const posts = server.to('POST', TEST_PATH)
    expect(posts).toHaveLength(1)
    expect(posts[0].headers['x-requested-with']).toBe('birdcage')
    expect(posts[0].rawBody).toBeUndefined()
  })

  it('while sending: the verb is replaced by `sending…`, marked aria-busy, and a second press sends nothing', async () => {
    const d = deferred<Response>()
    const { server, sec } = await open(status(ntfy(OK)), { [TEST]: () => d.promise })
    await rowOf(sec, 'ntfy')
    const button = verb(sec)!
    await fireEvent.click(button)
    await waitFor(() => expect(line(sec, 'sending…')).not.toBeNull())
    expect(line(sec, 'sending…')!.closest('[aria-busy="true"]')).not.toBeNull()
    expect(verb(sec)).toBeNull()
    await fireEvent.click(button)
    expect(server.to('POST', TEST_PATH)).toHaveLength(1)
    d.resolve(jsonReply(testResult(accepted)))
    await waitFor(() => expect(line(sec, 'sending…')).toBeNull())
  })

  it('accepted: `ntfy: Accepted by the server; check your phone.`, not an alert, and the verb comes back', async () => {
    const { sec } = await open(status(ntfy(OK)), { [TEST]: () => jsonReply(testResult(accepted)) })
    await rowOf(sec, 'ntfy')
    await press(sec)
    await waitFor(() => expect(line(sec, ACCEPTED_LINE)).not.toBeNull())
    expect(line(sec, ACCEPTED_LINE)!.closest('[role="alert"]')).toBeNull()
    expect(verb(sec)).not.toBeNull()
    expect(line(sec, 'sending…')).toBeNull()
  })

  it('both on, both accepted: one line for each, ntfy first', async () => {
    const { sec } = await open(status(ntfy(OK), apprise(OK)), { [TEST]: () => jsonReply(testResult(accepted, accepted)) })
    await rowOf(sec, 'ntfy')
    await press(sec)
    await waitFor(() => expect(line(sec, 'Apprise: Accepted by the server; check your phone.')).not.toBeNull())
    const a = line(sec, ACCEPTED_LINE)!
    const b = line(sec, 'Apprise: Accepted by the server; check your phone.')!
    expect(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('one failed, one accepted (as drawn): the failed line starts with a capital, is announced, the accepted one is not', async () => {
    const { sec } = await open(status(ntfy(OK), apprise(OK)), { [TEST]: () => jsonReply(testResult(accepted, failed('token-refused', 401))) })
    await rowOf(sec, 'ntfy')
    await press(sec)
    await waitFor(() => expect(line(sec, 'Apprise: The user name or password was refused.')).not.toBeNull())
    expect(line(sec, 'Apprise: The user name or password was refused.')!.closest('[role="alert"]')).not.toBeNull()
    expect(line(sec, ACCEPTED_LINE)!.closest('[role="alert"]')).toBeNull()
  })

  it('ntfy failed: `ntfy: <sentence>.` capitalised, in role="alert"', async () => {
    const { sec } = await open(status(ntfy(OK)), { [TEST]: () => jsonReply(testResult(failed('token-refused', 403))) })
    await rowOf(sec, 'ntfy')
    await press(sec)
    await waitFor(() => expect(line(sec, 'ntfy: The token was refused, or may not write to this topic.')).not.toBeNull())
    expect(line(sec, 'ntfy: The token was refused, or may not write to this topic.')!.closest('[role="alert"]')).not.toBeNull()
    expect(line(sec, ACCEPTED_LINE)).toBeNull()
  })

  it('a failed test with a status names it', async () => {
    const { sec } = await open(status(ntfy(OK)), { [TEST]: () => jsonReply(testResult(failed('refused-status', 502))) })
    await rowOf(sec, 'ntfy')
    await press(sec)
    await waitFor(() => expect(line(sec, 'ntfy: The server refused with status 502.')).not.toBeNull())
  })

  it('a channel that is off has no line, whichever way the test went', async () => {
    const { sec } = await open(status(OFF, apprise(OK)), { [TEST]: () => jsonReply(testResult(notSetUp, accepted)) })
    await rowOf(sec, 'Apprise')
    await press(sec)
    await waitFor(() => expect(line(sec, 'Apprise: Accepted by the server; check your phone.')).not.toBeNull())
    expect(squash(sec.textContent)).not.toMatch(/ntfy: /)
    expect(squash(sec.textContent)).not.toMatch(/not set up/i)
  })

  it('pressed again inside 10 seconds (429, test-alert-too-soon): `Wait a few seconds, then try again.`, announced', async () => {
    const { sec } = await open(status(ntfy(OK)), { [TEST]: () => problem('test-alert-too-soon', 429, 'wait a few seconds') })
    await rowOf(sec, 'ntfy')
    await press(sec)
    await waitFor(() => expect(line(sec, 'Wait a few seconds, then try again.')).not.toBeNull())
    expect(line(sec, 'Wait a few seconds, then try again.')!.closest('[role="alert"]')).not.toBeNull()
    expect(squash(sec.textContent)).not.toMatch(/Too many attempts/)
    expect(verb(sec)).not.toBeNull()
  })

  it('no public address (403, admin-writes-off): the existing sentence, then that the command on the host still works (drawn)', async () => {
    const { sec } = await open(status(ntfy(OK)), { [TEST]: () => problem('admin-writes-off', 403, 'off') })
    await rowOf(sec, 'ntfy')
    await press(sec)
    const text = 'Changes are off on this server until BIRDCAGE_PUBLIC_URL is set. birdcage alerts test on the host still works.'
    await waitFor(() => expect(line(sec, text)).not.toBeNull())
    expect(line(sec, text)!.closest('[role="alert"]')).not.toBeNull()
  })

  it('any other refusal says the server\'s own reason as a sentence, announced', async () => {
    const { sec } = await open(status(ntfy(OK)), { [TEST]: () => problem('server-error', 500, 'the server broke -- try later') })
    await rowOf(sec, 'ntfy')
    await press(sec)
    await waitFor(() => expect(line(sec, 'The server broke. Try later.')).not.toBeNull())
    expect(line(sec, 'The server broke. Try later.')!.closest('[role="alert"]')).not.toBeNull()
  })

  it('an answer is replaced by the next one, not stacked', async () => {
    const { sec } = await open(status(ntfy(OK)), { [TEST]: [jsonReply(testResult(failed('timed-out'))), jsonReply(testResult(accepted))] })
    await rowOf(sec, 'ntfy')
    await press(sec)
    await waitFor(() => expect(line(sec, 'ntfy: The server did not answer in 10 seconds.')).not.toBeNull())
    await press(sec)
    await waitFor(() => expect(line(sec, ACCEPTED_LINE)).not.toBeNull())
    expect(line(sec, 'ntfy: The server did not answer in 10 seconds.')).toBeNull()
  })
})

describe('admins only', () => {
  it('a viewer on settings sees no phone alerts section and the page reads nothing', async () => {
    location.hash = '#/settings'
    const server = boot(body(), { hash: '#/settings', over: { username: 'wren', role: 'viewer' }, routes: { [PA]: () => jsonReply(status(ntfy(OK))) } })
    await ready(server)
    await screen.findByRole('main', { name: 'admins only' })
    expect(screen.queryByRole('region', { name: 'phone alerts' })).toBeNull()
    expect(screen.queryByText(SENT_BY)).toBeNull()
    expect(screen.queryByRole('button', { name: 'send a test alert' })).toBeNull()
    expect(server.to('GET', PA_PATH)).toHaveLength(0)
  })

  it('the admin\'s cage page does not carry the section', async () => {
    const server = boot(body(), { hash: '#/', routes: { [PA]: () => jsonReply(status(ntfy(OK))) } })
    await ready(server)
    expect(screen.queryByRole('region', { name: 'phone alerts' })).toBeNull()
  })
})
