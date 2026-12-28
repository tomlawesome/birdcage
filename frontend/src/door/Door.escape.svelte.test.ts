// Spec: #189 build specification 4.2 ("Escape screen") and test 18 (slice
// 3); the approved drawing docs/design/concepts/round-33, "Exact words" and
// states 18, 19 and 21 (door-escape, door-escape-wrong, door-escape-sso);
// the server: gauntlet v0.4.12 gate/escapelogin.go (POST
// /api/auth/login/escape {code}: 200 {username, role}; wrong code 401
// invalid-credentials; no, old or used ticket 401 step-expired; 429) and
// docs/api/errors.md. The held screen is in Door.held.svelte.test.ts.
// Time is fake; nothing waits for real.
import { fireEvent, render, screen } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Door from './Door.svelte'
import {
  FAKE_TIMERS,
  accountReply,
  deferred,
  jsonReply,
  problem,
  proveReply,
  secondFactorReply,
  session,
  settle,
  stubBrowser,
  stubCredentials,
  stubServer,
  until,
} from './testkit'

beforeEach(() => {
  vi.useFakeTimers(FAKE_TIMERS)
  stubBrowser()
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  history.replaceState(null, '', '/')
})

const HELD_HEADING = 'Your sign-in was held'
const ESCAPE_LINK = 'Have an escape code from birdcage’s log?'
const ESCAPE_HEADING = 'Enter the escape code'
const ESCAPE_WORDS =
  'If you’re the only admin who could act, birdcage wrote a one-time escape code to its log when it held you, on the line that says “escape code”. It works from this browser only, for 15 minutes.'
const ESCAPE_SSO_WORDS =
  'Escape codes are only written for a password sign-in. If you’re the only admin who could act, sign in with your password; if that is held too, birdcage writes a one-time escape code to its log.'
const SIGN_IN_WITH_CODE = 'Sign in with the code'
const BACK = 'Back to sign in'
const EMPTY = 'Enter the escape code from birdcage’s log.'
const WRONG = 'Incorrect code.'
const TIMED_OUT = 'Your sign-in timed out. Enter your password again.'
const TOO_MANY = 'Too many attempts. Try again later.'
const FAILED = 'Sign-in failed. Try again.'
const PW = 'pw-fake-escape-1'
const CODE = 'zq7-fake-code'

const type = async (el: HTMLElement, value: string) => {
  await fireEvent.input(el, { target: { value } })
}
const click = async (el: HTMLElement) => {
  await fireEvent.click(el)
  await settle()
}
const ph = (t: string) => screen.getByPlaceholderText(t) as HTMLInputElement
const field = () => ph('escape code')
const heading = (name: string) => screen.queryByRole('heading', { name })
const alerts = () => screen.queryAllByRole('alert').map((a) => a.textContent ?? '')
const REFUSED = () => problem('sign-in-refused', 403, 'this sign-in was refused by the account’s sign-in policy')
const guard = { 'GET /api/auth/session': () => jsonReply(session()) }

async function signInWith(user = 'ana', pw = PW) {
  await type(ph('account'), user)
  await type(ph('password'), pw)
  await click(screen.getByRole('button', { name: 'Enter' }))
}

/** A password sign-in that is held, then the escape link followed. */
async function toEscape(extra: Record<string, any> = {}, opts: { sso?: boolean; onenter?: () => void } = {}) {
  const server = stubServer({ ...guard, 'POST /api/auth/login': REFUSED, ...extra })
  render(Door, { session: session({ ssoAvailable: opts.sso ?? false }), onenter: opts.onenter ?? (() => {}) })
  await signInWith()
  await until(() => heading(HELD_HEADING))
  await click(screen.getByText(ESCAPE_LINK))
  await until(() => heading(ESCAPE_HEADING))
  return server
}
const withEscape = (reply: unknown) => ({ 'POST /api/auth/login/escape': reply }) as Record<string, any>

describe('the escape screen', () => {
  it('has the exact words, one field and two buttons', async () => {
    await toEscape()
    expect(heading(HELD_HEADING)).toBeNull()
    expect(screen.getByText(ESCAPE_WORDS)).toBeTruthy()
    expect(screen.getByRole('button', { name: SIGN_IN_WITH_CODE })).toBeTruthy()
    expect(screen.getByRole('button', { name: BACK })).toBeTruthy()
    expect(document.querySelectorAll('input')).toHaveLength(1)
    expect(alerts()).toEqual([])
  })

  it('the field: named, no autocomplete, no capital letters, not a password field', async () => {
    await toEscape()
    expect(screen.getByLabelText('escape code')).toBe(field())
    expect(field().getAttribute('autocomplete')).toBe('off')
    expect(field().getAttribute('autocapitalize')).toBe('off')
    expect(field().type).not.toBe('password')
    expect(field().value).toBe('')
  })

  it('focus goes to the field', async () => {
    await toEscape()
    expect(document.activeElement).toBe(field())
  })

  it('is reached from the prove step too, with the same screen', async () => {
    stubCredentials()
    stubServer({
      ...guard,
      'POST /api/auth/login': secondFactorReply(['totp']),
      'POST /api/auth/login/factor': proveReply(),
    })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByPlaceholderText('6-digit code'))
    await type(ph('6-digit code'), '123456')
    await click(screen.getByRole('button', { name: 'Continue' }))
    await until(() => screen.queryByText(ESCAPE_LINK))
    await click(screen.getByText(ESCAPE_LINK))
    await until(() => heading(ESCAPE_HEADING))
    expect(screen.getByText(ESCAPE_WORDS)).toBeTruthy()
    expect(field()).toBeTruthy()
  })

  it('the typed password is not kept in the page or address after leaving the held screen', async () => {
    await toEscape()
    expect(Array.from(document.querySelectorAll('input')).some((i) => (i as HTMLInputElement).value === PW)).toBe(false)
    expect(document.body.innerHTML).not.toContain(PW)
    expect(location.href).not.toContain(PW)
  })

  it('an empty code sends nothing and says what to enter, announced', async () => {
    const server = await toEscape(withEscape(accountReply()))
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => alerts().length > 0)
    expect(alerts()).toEqual([EMPTY])
    expect(server.to('POST', '/api/auth/login/escape')).toHaveLength(0)
    expect(heading(ESCAPE_HEADING)).toBeTruthy()
  })

  it('a right code: posts {code} with the header, re-reads the session and enters', async () => {
    const onenter = vi.fn()
    const server = await toEscape(
      { ...withEscape(accountReply()), 'GET /api/auth/session': jsonReply(session({ authenticated: true })) },
      { onenter },
    )
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => onenter.mock.calls.length > 0)
    expect(onenter).toHaveBeenCalledTimes(1)
    const sent = server.to('POST', '/api/auth/login/escape')
    expect(sent).toHaveLength(1)
    expect(sent[0].body).toEqual({ code: CODE })
    expect(sent[0].headers['x-requested-with']).toBe('birdcage')
    expect(sent[0].headers['content-type']).toBe('application/json')
    expect(sent[0].path).not.toContain(CODE)
    expect(sent[0].rawBody).not.toContain(PW)
    expect(server.keys().slice(-2)).toEqual(['POST /api/auth/login/escape', 'GET /api/auth/session'])
  })

  it('a right code that leaves a second step owed carries on as any sign-in does', async () => {
    const onenter = vi.fn()
    await toEscape(
      { ...withEscape(accountReply()), 'GET /api/auth/session': jsonReply(session({ authenticated: true, mustEnrolSecondFactor: true })) },
      { onenter },
    )
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => heading('Add a second step'))
    expect(onenter).not.toHaveBeenCalled()
  })

  it('401 invalid-credentials: Incorrect code., announced, the field emptied and focused, still on the screen', async () => {
    const server = await toEscape(withEscape(problem('invalid-credentials', 401, 'invalid escape code')))
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => alerts().length > 0)
    expect(alerts()).toEqual([WRONG])
    expect(field().value).toBe('')
    expect(document.activeElement).toBe(field())
    expect(heading(ESCAPE_HEADING)).toBeTruthy()
    expect(document.body.textContent).not.toContain('invalid escape code')
    expect(server.to('POST', '/api/auth/login/escape')).toHaveLength(1)
  })

  it('after a wrong code, another try is sent', async () => {
    const server = await toEscape(withEscape([problem('invalid-credentials', 401), accountReply()]))
    await type(field(), 'wrong-fake')
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => alerts().length > 0)
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => server.to('POST', '/api/auth/login/escape').length === 2)
    expect(server.to('POST', '/api/auth/login/escape')[1].body).toEqual({ code: CODE })
  })

  it('401 step-expired: back to sign in with the timed-out words, the code gone', async () => {
    await toEscape(withEscape(problem('step-expired', 401, 'sign in again')))
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => screen.queryByPlaceholderText('account'))
    expect(alerts()).toEqual([TIMED_OUT])
    expect(ph('password')).toBeTruthy()
    expect(heading(ESCAPE_HEADING)).toBeNull()
    expect(screen.queryByPlaceholderText('escape code')).toBeNull()
    expect(heading(HELD_HEADING)).toBeNull()
    expect(screen.queryByText(ESCAPE_LINK)).toBeNull()
    expect(Array.from(document.querySelectorAll('input')).some((i) => (i as HTMLInputElement).value !== '')).toBe(false)
    expect(document.body.innerHTML).not.toContain(CODE)
    expect(location.href).not.toContain(CODE)
  })

  it('429: try again later, the field kept usable', async () => {
    await toEscape(withEscape(problem('rate-limited', 429)))
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => alerts().length > 0)
    expect(alerts()).toEqual([TOO_MANY])
    expect(field().disabled).toBe(false)
    expect(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }).hasAttribute('disabled')).toBe(false)
    expect(heading(ESCAPE_HEADING)).toBeTruthy()
  })

  it('429 with SSO on adds the SSO line, as every other 429 does', async () => {
    await toEscape(withEscape(problem('rate-limited', 429)), { sso: true })
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => alerts().length > 0)
    expect(alerts()[0]).toContain(TOO_MANY)
    expect(alerts()[0]).toContain('SSO sign-in still works.')
  })

  it('a server fault says Sign-in failed', async () => {
    await toEscape(withEscape(problem('internal', 500)))
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => alerts().length > 0)
    expect(alerts()).toEqual([FAILED])
    expect(heading(ESCAPE_HEADING)).toBeTruthy()
  })

  it('a network failure says Sign-in failed', async () => {
    await toEscape(withEscape(() => Promise.reject(new TypeError('network'))))
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    await until(() => alerts().length > 0)
    expect(alerts()).toEqual([FAILED])
  })

  it('a double submit sends one request', async () => {
    const gate = deferred<Response>()
    const server = await toEscape(withEscape(() => gate.promise))
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
    const wait = screen.getByRole('button', { name: SIGN_IN_WITH_CODE })
    expect(wait.hasAttribute('disabled')).toBe(true)
    await fireEvent.click(wait)
    await fireEvent.submit(wait.closest('form') ?? wait)
    await settle()
    expect(server.to('POST', '/api/auth/login/escape')).toHaveLength(1)
    gate.resolve(problem('invalid-credentials', 401))
    await until(() => alerts().length > 0)
    expect(alerts()).toEqual([WRONG])
  })

  it('server text is never rendered as markup', async () => {
    const detail = '<img src=x onerror=alert(1)><b>bold</b>'
    for (const make of [() => problem('invalid-credentials', 401, detail), () => problem('rate-limited', 429, detail), () => problem('internal', 500, detail)]) {
      const { unmount } = await openEscapeWith(make)
      await type(field(), CODE)
      await click(screen.getByRole('button', { name: SIGN_IN_WITH_CODE }))
      await until(() => alerts().length > 0)
      expect(document.querySelector('img, b')).toBeNull()
      expect(document.body.textContent).not.toContain('onerror')
      expect(document.body.textContent).not.toContain('bold')
      unmount()
    }
  })

  it('Back to sign in: the sign-in form, empty, the code not kept', async () => {
    await toEscape(withEscape(accountReply()))
    await type(field(), CODE)
    await click(screen.getByRole('button', { name: BACK }))
    await until(() => screen.queryByPlaceholderText('account'))
    expect(ph('password').value).toBe('')
    expect(heading(ESCAPE_HEADING)).toBeNull()
    expect(screen.queryByPlaceholderText('escape code')).toBeNull()
    expect(Array.from(document.querySelectorAll('input')).some((i) => (i as HTMLInputElement).value === CODE || (i as HTMLInputElement).value === PW)).toBe(false)
    expect(document.body.innerHTML).not.toContain(CODE)
    expect(location.href).not.toContain(CODE)
    expect(document.activeElement).toBe(ph('account'))
  })

  it('Back to sign in sends nothing, and signing in again from there is a normal sign-in', async () => {
    const onenter = vi.fn()
    const server = stubServer({
      ...guard,
      'POST /api/auth/login': [REFUSED(), accountReply()],
      'POST /api/auth/login/escape': accountReply(),
      'GET /api/auth/session': jsonReply(session({ authenticated: true })),
    })
    render(Door, { session: session(), onenter })
    await signInWith()
    await until(() => heading(HELD_HEADING))
    await click(screen.getByText(ESCAPE_LINK))
    await until(() => heading(ESCAPE_HEADING))
    await click(screen.getByRole('button', { name: BACK }))
    await until(() => screen.queryByPlaceholderText('account'))
    expect(server.to('POST', '/api/auth/login/escape')).toHaveLength(0)
    await signInWith('ana', 'pw-fake-escape-2')
    await until(() => onenter.mock.calls.length > 0)
    expect(server.to('POST', '/api/auth/login')[1].body).toEqual({ username: 'ana', password: 'pw-fake-escape-2' })
  })
})

describe('the escape screen after an SSO hold', () => {
  async function toSsoEscape() {
    const server = stubServer({ ...guard, 'POST /api/auth/login/escape': accountReply() })
    history.replaceState(null, '', '/?ssoError=refused')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    await click(screen.getByText(ESCAPE_LINK))
    await until(() => heading(ESCAPE_HEADING))
    return server
  }

  it('says escape codes are for a password sign-in, with no field and no code button', async () => {
    await toSsoEscape()
    expect(screen.getByText(ESCAPE_SSO_WORDS)).toBeTruthy()
    expect(screen.queryByText(ESCAPE_WORDS)).toBeNull()
    expect(document.querySelectorAll('input')).toHaveLength(0)
    expect(screen.queryByPlaceholderText('escape code')).toBeNull()
    expect(screen.queryByRole('button', { name: SIGN_IN_WITH_CODE })).toBeNull()
    expect(screen.getByRole('button', { name: BACK })).toBeTruthy()
  })

  it('Back to sign in shows the usual fields; nothing was sent', async () => {
    const server = await toSsoEscape()
    await click(screen.getByRole('button', { name: BACK }))
    await until(() => screen.queryByPlaceholderText('account'))
    expect(ph('password')).toBeTruthy()
    expect(server.calls).toHaveLength(0)
  })

  it('?prove=1 then the escape link is the same no-field screen', async () => {
    stubServer({})
    history.replaceState(null, '', '/?prove=1')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    await click(screen.getByText(ESCAPE_LINK))
    await until(() => heading(ESCAPE_HEADING))
    expect(screen.getByText(ESCAPE_SSO_WORDS)).toBeTruthy()
    expect(document.querySelectorAll('input')).toHaveLength(0)
  })

  it('a later password hold gets the field again', async () => {
    stubServer({ ...guard, 'POST /api/auth/login': REFUSED })
    history.replaceState(null, '', '/?ssoError=refused')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByText('Everything you entered was right, but birdcage doesn’t recognise this browser or place on your account, so it stopped here.'))
    await click(screen.getByText(ESCAPE_LINK))
    await until(() => heading(ESCAPE_HEADING))
    expect(screen.getByText(ESCAPE_WORDS)).toBeTruthy()
    expect(field()).toBeTruthy()
  })
})

// Opens the escape screen with the escape route answering by `make`.
async function openEscapeWith(make: () => Response) {
  stubServer({ ...guard, 'POST /api/auth/login': REFUSED, 'POST /api/auth/login/escape': make })
  const view = render(Door, { session: session(), onenter: () => {} })
  await signInWith()
  await until(() => heading(HELD_HEADING))
  await click(screen.getByText(ESCAPE_LINK))
  await until(() => heading(ESCAPE_HEADING))
  return view
}
