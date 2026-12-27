// Spec: #189 build specification 4.2 and 5, test 18 (slice 3), and the
// approved drawing docs/design/concepts/round-33, "Exact words" and states
// 16, 17, 20 (door-held, door-prove, door-held-sso). A refused sign-in
// (403 sign-in-refused) shows the held screen; ?ssoError=refused and
// ?prove=1 show the SSO words; the prove step gains one line and the
// escape link. The escape screen itself is in Door.escape.svelte.test.ts.
// Time is fake; nothing waits for real.
import { fireEvent, render, screen } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Door from './Door.svelte'
import {
  FAKE_TIMERS,
  accountReply,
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

// The drawing's words, character for character (curly apostrophes).
const HELD_HEADING = 'Your sign-in was held'
const HELD_FIRST = 'Everything you entered was right, but birdcage doesn’t recognise this browser or place on your account, so it stopped here.'
const HELD_FIRST_SSO = 'Your SSO sign-in went through, but birdcage doesn’t recognise this browser or place on your account, so it stopped here.'
const ASK_AN_ADMIN = 'Ask an admin to allow your next sign-in, then sign in again within ten minutes. Or use a browser and place you’ve signed in from before.'
const PROVE_HEADING = 'Prove it’s you'
const PROVE_FIRST = 'Your password and code were right, but birdcage doesn’t recognise this browser or place on your account. Your passkey settles it.'
// README: "(after SSO: `Your SSO sign-in went through, but …`)": the tail is
// taken to be the same as the line above it.
const PROVE_FIRST_SSO = 'Your SSO sign-in went through, but birdcage doesn’t recognise this browser or place on your account. Your passkey settles it.'
const NO_PASSKEY = 'No passkey with you? ' + ASK_AN_ADMIN
const ESCAPE_LINK = 'Have an escape code from birdcage’s log?'
const ESCAPE_HEADING = 'Enter the escape code'
const FAILED = 'Sign-in failed. Try again.'
const BEADS = 'pw-fake-held-1'

const type = async (el: HTMLElement, value: string) => {
  await fireEvent.input(el, { target: { value } })
}
const click = async (el: HTMLElement) => {
  await fireEvent.click(el)
  await settle()
}
const ph = (t: string) => screen.getByPlaceholderText(t) as HTMLInputElement
const heading = (name: string) => screen.queryByRole('heading', { name })
const alerts = () => screen.queryAllByRole('alert').map((a) => a.textContent ?? '')
const REFUSED = () => problem('sign-in-refused', 403, 'this sign-in was refused by the account’s sign-in policy')

async function signInWith(user = 'ana', pw = BEADS) {
  await type(ph('account'), user)
  await type(ph('password'), pw)
  await click(screen.getByRole('button', { name: 'Enter' }))
}

const guard = {
  'GET /api/auth/session': () => jsonReply(session()),
}

/** Opens the door, signs in, and waits for the screen a 403 gives. */
async function toHeld(login: () => Response, opts: { sso?: boolean; onenter?: () => void } = {}) {
  const server = stubServer({ ...guard, 'POST /api/auth/login': login })
  render(Door, { session: session({ ssoAvailable: opts.sso ?? false }), onenter: opts.onenter ?? (() => {}) })
  await signInWith()
  await until(() => heading(HELD_HEADING))
  return server
}

function expectHeldWords(first = HELD_FIRST) {
  expect(heading(HELD_HEADING)).toBeTruthy()
  expect(screen.getByText(first)).toBeTruthy()
  expect(screen.getByText(ASK_AN_ADMIN)).toBeTruthy()
  expect(screen.getByText(ESCAPE_LINK)).toBeTruthy()
}

describe('a held sign-in (403 sign-in-refused)', () => {
  it('after the password step: the held screen, with the exact words and the usual fields', async () => {
    await toHeld(REFUSED)
    expectHeldWords()
    expect(ph('account')).toBeTruthy()
    expect(ph('password')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Enter' })).toBeTruthy()
    // The server's own words are not shown, and no failure line either.
    expect(document.body.textContent).not.toContain('refused by the account')
    expect(alerts()).toEqual([])
    expect(screen.queryByText(FAILED)).toBeNull()
  })

  it('after the code step', async () => {
    stubServer({
      ...guard,
      'POST /api/auth/login': secondFactorReply(['totp']),
      'POST /api/auth/login/factor': REFUSED(),
    })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByPlaceholderText('6-digit code'))
    await type(ph('6-digit code'), '123456')
    await click(screen.getByRole('button', { name: 'Continue' }))
    await until(() => heading(HELD_HEADING))
    expectHeldWords()
    expect(ph('account')).toBeTruthy()
    expect(screen.queryByPlaceholderText('6-digit code')).toBeNull()
  })

  it('after a recovery code', async () => {
    stubServer({
      ...guard,
      'POST /api/auth/login': secondFactorReply(['totp']),
      'POST /api/auth/login/factor': REFUSED(),
    })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByText('Use a recovery code instead'))
    await click(screen.getByText('Use a recovery code instead'))
    await type(ph('recovery code'), 'abcd-efgh-ijkl')
    await click(screen.getByRole('button', { name: 'Continue' }))
    await until(() => heading(HELD_HEADING))
    expectHeldWords()
  })

  it('after the passkey step', async () => {
    stubCredentials()
    stubServer({
      ...guard,
      'POST /api/auth/login': secondFactorReply(['passkey']),
      'POST /api/auth/login/factor/begin': jsonReply({ publicKey: { challenge: 'AQID' } }),
      'POST /api/auth/login/factor': REFUSED(),
    })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByRole('button', { name: 'Use your passkey' }))
    await click(screen.getByRole('button', { name: 'Use your passkey' }))
    await until(() => heading(HELD_HEADING))
    expectHeldWords()
    expect(screen.queryByRole('button', { name: 'Use your passkey' })).toBeNull()
  })

  it('keeps the SSO button when SSO is on', async () => {
    await toHeld(REFUSED, { sso: true })
    expect(screen.getByRole('link', { name: 'Sign in with SSO' }).getAttribute('href')).toBe('/api/auth/oidc/login')
  })

  it('opens with the first field focused, and the wording is plain text', async () => {
    const detail = '<img src=x onerror=alert(1)><b>bold</b>'
    stubServer({ ...guard, 'POST /api/auth/login': () => problem('sign-in-refused', 403, detail) })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => heading(HELD_HEADING))
    expect(document.activeElement).toBe(ph('account'))
    expect(document.querySelector('img, b')).toBeNull()
    expect(document.body.textContent).not.toContain('onerror')
  })

  it('the typed password is not kept: the held screen starts with an empty password and asks for it', async () => {
    const server = await toHeld(REFUSED)
    const inputs = Array.from(document.querySelectorAll('input')) as HTMLInputElement[]
    expect(inputs.some((i) => i.value === BEADS)).toBe(false)
    expect(ph('password').value).toBe('')
    expect(document.body.innerHTML).not.toContain(BEADS)
    expect(location.href).not.toContain(BEADS)
    await type(ph('account'), 'ana')
    await click(screen.getByRole('button', { name: 'Enter' }))
    expect(alerts()).toEqual(['Enter your password.'])
    expect(server.to('POST', '/api/auth/login')).toHaveLength(1)
  })

  it('the typed code is not kept either', async () => {
    stubServer({
      ...guard,
      'POST /api/auth/login': secondFactorReply(['totp']),
      'POST /api/auth/login/factor': REFUSED(),
    })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByPlaceholderText('6-digit code'))
    await type(ph('6-digit code'), '654321')
    await click(screen.getByRole('button', { name: 'Continue' }))
    await until(() => heading(HELD_HEADING))
    expect(Array.from(document.querySelectorAll('input')).some((i) => (i as HTMLInputElement).value === '654321')).toBe(false)
    expect(document.body.innerHTML).not.toContain('654321')
    expect(location.href).not.toContain('654321')
  })

  it('signing in again from it is a normal sign-in', async () => {
    const onenter = vi.fn()
    const server = stubServer({
      ...guard,
      'POST /api/auth/login': [REFUSED(), accountReply()],
      'GET /api/auth/session': jsonReply(session({ authenticated: true })),
    })
    render(Door, { session: session(), onenter })
    await signInWith()
    await until(() => heading(HELD_HEADING))
    await signInWith('ana', 'pw-fake-held-2')
    await until(() => onenter.mock.calls.length > 0)
    expect(onenter).toHaveBeenCalledTimes(1)
    const logins = server.to('POST', '/api/auth/login')
    expect(logins).toHaveLength(2)
    expect(logins[1].body).toEqual({ username: 'ana', password: 'pw-fake-held-2' })
  })

  it('signing in again from it can go to a second step like any other sign-in', async () => {
    stubServer({
      ...guard,
      'POST /api/auth/login': [REFUSED(), secondFactorReply(['totp'])],
    })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => heading(HELD_HEADING))
    await signInWith()
    await until(() => screen.queryByPlaceholderText('6-digit code'))
    expect(heading('Enter your code')).toBeTruthy()
    expect(heading(HELD_HEADING)).toBeNull()
  })

  it('a second refusal keeps it held', async () => {
    stubServer({ ...guard, 'POST /api/auth/login': [REFUSED(), REFUSED()] })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => heading(HELD_HEADING))
    await signInWith()
    await settle()
    expectHeldWords()
  })

  it('a wrong password from it says so, as on the sign-in screen', async () => {
    stubServer({ ...guard, 'POST /api/auth/login': [REFUSED(), problem('invalid-credentials', 401)] })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => heading(HELD_HEADING))
    await signInWith()
    await until(() => alerts().length > 0)
    expect(alerts()).toEqual(['Incorrect account or password.'])
  })
})

describe('other refusals are not a held sign-in', () => {
  const others: [string, () => Response][] = [
    ['403 must-change-password', () => problem('must-change-password', 403)],
    ['403 forbidden', () => problem('forbidden', 403)],
    ['403 with a body that is not a problem', () => new Response('nope', { status: 403 })],
    ['401 invalid-credentials', () => problem('invalid-credentials', 401)],
    ['500', () => problem('internal', 500)],
  ]
  it.each(others)('%s', async (_n, reply) => {
    stubServer({ ...guard, 'POST /api/auth/login': reply })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => alerts().length > 0)
    expect(heading(HELD_HEADING)).toBeNull()
    expect(screen.queryByText(ESCAPE_LINK)).toBeNull()
    expect(screen.queryByText(HELD_FIRST)).toBeNull()
  })

  it('a 403 of another kind at the code step says Sign-in failed, not held', async () => {
    stubServer({
      ...guard,
      'POST /api/auth/login': secondFactorReply(['totp']),
      'POST /api/auth/login/factor': problem('forbidden', 403),
    })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByPlaceholderText('6-digit code'))
    await type(ph('6-digit code'), '123456')
    await click(screen.getByRole('button', { name: 'Continue' }))
    await until(() => alerts().length > 0)
    expect(alerts()).toEqual([FAILED])
    expect(heading(HELD_HEADING)).toBeNull()
    expect(screen.queryByText(ESCAPE_LINK)).toBeNull()
  })

  it('the escape link is on no other screen of the sign-in', async () => {
    stubServer({ ...guard, 'POST /api/auth/login': secondFactorReply(['totp', 'passkey']) })
    render(Door, { session: session(), onenter: () => {} })
    expect(screen.queryByText(ESCAPE_LINK)).toBeNull()
    await signInWith()
    await until(() => screen.queryByPlaceholderText('6-digit code'))
    expect(screen.queryByText(ESCAPE_LINK)).toBeNull()
    expect(screen.queryByText(/No passkey with you/)).toBeNull()
    await click(screen.getByText('Use a recovery code instead'))
    expect(screen.queryByText(ESCAPE_LINK)).toBeNull()
    stubCredentials()
    await click(screen.getByText('Use your passkey instead'))
    expect(heading('Use your passkey')).toBeTruthy()
    expect(screen.queryByText(ESCAPE_LINK)).toBeNull()
    expect(screen.queryByText(/No passkey with you/)).toBeNull()
  })
})

describe('the sign-in page after an SSO hold', () => {
  it('?ssoError=refused: the held screen with the SSO words, the parameter removed', async () => {
    stubServer({})
    history.replaceState(null, '', '/?ssoError=refused')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    expectHeldWords(HELD_FIRST_SSO)
    expect(screen.queryByText(HELD_FIRST)).toBeNull()
    expect(location.search).toBe('')
    expect(screen.queryByText(/SSO sign-in failed/)).toBeNull()
    expect(alerts()).toEqual([])
  })

  it('keeps the usual fields and the SSO button', async () => {
    stubServer({})
    history.replaceState(null, '', '/?ssoError=refused')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    expect(ph('account')).toBeTruthy()
    expect(ph('password')).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Sign in with SSO' })).toBeTruthy()
  })

  it('leaves other parameters and the hash alone', async () => {
    stubServer({})
    history.replaceState(null, '', '/app/?scene=quiet&ssoError=refused&x=1#/settings')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    expectHeldWords(HELD_FIRST_SSO)
    expect(location.pathname).toBe('/app/')
    expect(location.search).toBe('?scene=quiet&x=1')
    expect(location.hash).toBe('#/settings')
  })

  it('the first field is focused', () => {
    stubServer({})
    history.replaceState(null, '', '/?ssoError=refused')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    expect(document.activeElement).toBe(ph('account'))
  })

  it('signing in from it with a password is a normal sign-in, and a held one shows the password words', async () => {
    const server = stubServer({ ...guard, 'POST /api/auth/login': REFUSED() })
    history.replaceState(null, '', '/?ssoError=refused')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByText(HELD_FIRST))
    expect(server.to('POST', '/api/auth/login')).toHaveLength(1)
    expect(screen.queryByText(HELD_FIRST_SSO)).toBeNull()
  })

  it('other ssoError values keep today’s behaviour', async () => {
    for (const [code, line] of [
      ['not_permitted', 'Your account signed in but is not permitted to use this birdcage.'],
      ['provider_error', 'SSO sign-in failed. Try again, or sign in with your password.'],
      ['Refused', 'SSO sign-in failed. Try again, or sign in with your password.'],
      ['refused_by_policy', 'SSO sign-in failed. Try again, or sign in with your password.'],
    ]) {
      stubServer({})
      history.replaceState(null, '', `/?ssoError=${code}&scene=quiet`)
      const { unmount } = render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
      expect(screen.getByText(line)).toBeTruthy()
      expect(heading(HELD_HEADING)).toBeNull()
      expect(screen.queryByText(ESCAPE_LINK)).toBeNull()
      expect(location.search).toBe('?scene=quiet')
      unmount()
    }
  })

  it('the parameter is shown as text, never as markup', () => {
    stubServer({})
    history.replaceState(null, '', '/?ssoError=' + encodeURIComponent('<img src=x onerror=alert(1)>'))
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    expect(document.querySelector('img')).toBeNull()
    expect(document.body.textContent).not.toContain('onerror')
  })

  it('without the parameter, no held words', () => {
    stubServer({})
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    expect(heading(HELD_HEADING)).toBeNull()
  })

  it('?prove=1: the passkey step with the SSO words, the parameter removed, other parts left alone', async () => {
    stubServer({})
    history.replaceState(null, '', '/?scene=quiet&prove=1#top')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    expect(heading(PROVE_HEADING)).toBeTruthy()
    expect(screen.getByText(PROVE_FIRST_SSO)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Use your passkey' })).toBeTruthy()
    expect(screen.getByText(NO_PASSKEY)).toBeTruthy()
    expect(screen.getByText(ESCAPE_LINK)).toBeTruthy()
    expect(location.search).toBe('?scene=quiet')
    expect(location.hash).toBe('#top')
    expect(screen.queryByPlaceholderText('account')).toBeNull()
  })

  it('?prove=1 alone leaves a bare address', () => {
    stubServer({})
    history.replaceState(null, '', '/?prove=1')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    expect(location.search).toBe('')
  })

  it('?prove=1: the passkey button finishes the sign-in on the prove routes', async () => {
    const creds = stubCredentials()
    const onenter = vi.fn()
    const server = stubServer({
      'POST /api/auth/login/prove/begin': jsonReply({ publicKey: { challenge: 'AQID' } }),
      'POST /api/auth/login/prove': accountReply(),
      'GET /api/auth/session': jsonReply(session({ authenticated: true })),
    })
    history.replaceState(null, '', '/?prove=1')
    render(Door, { session: session({ ssoAvailable: true }), onenter })
    await click(screen.getByRole('button', { name: 'Use your passkey' }))
    await until(() => onenter.mock.calls.length > 0)
    expect(creds.get).toHaveBeenCalledTimes(1)
    expect(server.keys()).toEqual(['POST /api/auth/login/prove/begin', 'POST /api/auth/login/prove', 'GET /api/auth/session'])
  })
})

describe('the prove step (a passkey owed after the code)', () => {
  async function toProve() {
    stubCredentials()
    const server = stubServer({
      ...guard,
      'POST /api/auth/login': secondFactorReply(['totp']),
      'POST /api/auth/login/factor': proveReply(),
    })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByPlaceholderText('6-digit code'))
    await type(ph('6-digit code'), '123456')
    await click(screen.getByRole('button', { name: 'Continue' }))
    await until(() => heading(PROVE_HEADING))
    return server
  }

  it('says why, offers the passkey, then the way without one, then the escape link, in that order', async () => {
    await toProve()
    expect(screen.getByText(PROVE_FIRST)).toBeTruthy()
    const key = screen.getByRole('button', { name: 'Use your passkey' })
    const line = screen.getByText(NO_PASSKEY)
    const link = screen.getByText(ESCAPE_LINK)
    expect(key.compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(line.compareDocumentPosition(link) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    // One thing at a time: no code field and no other way offered.
    expect(screen.queryByPlaceholderText('6-digit code')).toBeNull()
    expect(screen.queryByText('Use a recovery code instead')).toBeNull()
  })

  it('the typed code is not kept in the page', async () => {
    await toProve()
    expect(Array.from(document.querySelectorAll('input')).some((i) => (i as HTMLInputElement).value === '123456')).toBe(false)
    expect(document.body.innerHTML).not.toContain('123456')
  })

  it('a failed passkey press keeps the line and the link', async () => {
    stubCredentials().get.mockRejectedValue(new Error('NotAllowedError'))
    stubServer({
      ...guard,
      'POST /api/auth/login': secondFactorReply(['totp']),
      'POST /api/auth/login/factor': proveReply(),
      'POST /api/auth/login/prove/begin': jsonReply({ publicKey: { challenge: 'AQID' } }),
    })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByPlaceholderText('6-digit code'))
    await type(ph('6-digit code'), '123456')
    await click(screen.getByRole('button', { name: 'Continue' }))
    await until(() => heading(PROVE_HEADING))
    await click(screen.getByRole('button', { name: 'Use your passkey' }))
    await until(() => alerts().length > 0)
    expect(alerts()).toEqual([FAILED])
    expect(screen.getByText(NO_PASSKEY)).toBeTruthy()
    expect(screen.getByText(ESCAPE_LINK)).toBeTruthy()
  })

  it('the passkey as an ordinary second step has neither the line nor the link', async () => {
    stubCredentials()
    stubServer({ ...guard, 'POST /api/auth/login': secondFactorReply(['passkey']) })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => screen.queryByRole('button', { name: 'Use your passkey' }))
    expect(heading('Use your passkey')).toBeTruthy()
    expect(heading(PROVE_HEADING)).toBeNull()
    expect(screen.queryByText(/No passkey with you/)).toBeNull()
    expect(screen.queryByText(ESCAPE_LINK)).toBeNull()
  })
})
