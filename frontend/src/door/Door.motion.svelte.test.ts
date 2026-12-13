// The door's motion (issue #261, sections 3, 4 and 6): what the door asks
// of the cage while a request is out, how a refusal is told apart from a
// fault, and the rise on arriving. The cage is a fake (see testkit.ts);
// time is fake; reduced motion is a case of its own.
import { fireEvent, render, screen } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Door from './Door.svelte'
import {
  FAKE_TIMERS,
  GROW_TIME,
  accountReply,
  advance,
  cageCalls,
  clearCageCalls,
  deferred,
  jsonReply,
  problem,
  proveReply,
  resetCages,
  secondFactorReply,
  session,
  settle,
  stubBox,
  stubBrowser,
  stubCredentials,
  stubMotion,
  stubServer,
  until,
} from './testkit'

vi.mock('./bars', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./bars')>()),
  startBars: (await import('./testkit')).fakeStartBars,
}))

let middle = 0
beforeEach(() => {
  resetCages()
  vi.useFakeTimers(FAKE_TIMERS)
  stubMotion()
  middle = stubBox()
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const type = (el: HTMLElement, value: string) => fireEvent.input(el, { target: { value } })
const ph = (t: string) => screen.getByPlaceholderText(t) as HTMLInputElement
const button = (name: string) => screen.getByRole('button', { name })
const door = () => document.querySelector('.door') as HTMLElement
const zapped = () => door().classList.contains('zap')
const alertText = () => screen.queryAllByRole('alert').map((a) => a.textContent ?? '').join(' | ')

const TOO_MANY = 'Too many attempts. Try again later.'
const FAILED = 'Sign-in failed. Try again.'
const owed = () => session({ authenticated: true, mustEnrolSecondFactor: true, passkeys: { count: 0, status: 'ready' } })
// The session read after a step that finishes without entering: a second
// step is still owed, so the door carries on to the choose screen.
const stillOwed = () => jsonReply(owed())

type Answer = () => Response | Promise<Response>
interface Scenario {
  name: string
  /** The button's own words. */
  words: string
  /** Shows the form with the server answering the form's own request by `answer`. */
  reach: (answer: Answer) => Promise<{ fill: () => Promise<void>; press: () => Promise<void> }>
  /** An answer that succeeds without entering. */
  ok: () => Response
  /** Refusals: what the server says and what the door says. */
  refusals?: { label: string; reply: Answer; text: string }[]
  /** Whether a 500 says "Sign-in failed. Try again." as it does today. */
  failsAsToday?: boolean
}

const refusals = (wrong: string) => [
  { label: '401', reply: () => problem('invalid-credentials', 401), text: wrong },
  { label: '429', reply: () => problem('rate-limited', 429), text: TOO_MANY },
]

const scenarios: Scenario[] = [
  {
    name: 'sign in',
    words: 'Enter',
    ok: () => secondFactorReply(['totp']),
    refusals: refusals('Incorrect account or password.'),
    failsAsToday: true,
    async reach(answer) {
      stubServer({ 'POST /api/auth/login': answer })
      render(Door, { session: session(), onenter: () => {} })
      await settle()
      return {
        fill: async () => {
          await type(ph('account'), 'ana')
          await type(ph('password'), 'pw-fake-1')
        },
        press: async () => {
          await fireEvent.click(button('Enter'))
          await settle()
        },
      }
    },
  },
  {
    name: 'code step',
    words: 'Continue',
    ok: () => proveReply(),
    refusals: refusals('Incorrect code.'),
    failsAsToday: true,
    async reach(answer) {
      stubServer({ 'POST /api/auth/login': secondFactorReply(['totp']), 'POST /api/auth/login/factor': answer })
      render(Door, { session: session(), onenter: () => {} })
      await settle()
      await type(ph('account'), 'ana')
      await type(ph('password'), 'pw-fake-1')
      await fireEvent.click(button('Enter'))
      await until(() => screen.queryByPlaceholderText('6-digit code'))
      // Whatever the first step asked of the cage is not this form's.
      clearCageCalls()
      return {
        fill: async () => void (await type(ph('6-digit code'), '123456')),
        press: async () => {
          await fireEvent.click(button('Continue'))
          await settle()
        },
      }
    },
  },
  {
    name: 'first run',
    words: 'Create account',
    ok: () => accountReply(),
    refusals: refusals('Incorrect setup code.'),
    failsAsToday: true,
    async reach(answer) {
      stubServer({ 'POST /api/auth/register': answer, 'GET /api/auth/session': stillOwed() })
      render(Door, { session: session({ setupRequired: true }), onenter: () => {} })
      await settle()
      return {
        fill: async () => {
          await type(ph('setup code'), 'setup-fake-1')
          await type(ph('account'), 'ana')
          await type(ph('password'), 'pw-fake-1')
          await type(ph('confirm password'), 'pw-fake-1')
        },
        press: async () => {
          await fireEvent.click(button('Create account'))
          await settle()
        },
      }
    },
  },
  {
    name: 'session expired',
    words: 'Continue',
    ok: () => accountReply(),
    refusals: refusals('Incorrect password.'),
    failsAsToday: true,
    async reach(answer) {
      stubServer({ 'POST /api/auth/reauthenticate': answer, 'GET /api/auth/session': stillOwed() })
      render(Door, { session: session({ resumable: true, username: 'ana' }), onenter: () => {} })
      await settle()
      return {
        fill: async () => void (await type(ph('password'), 'pw-fake-1')),
        press: async () => {
          await fireEvent.click(button('Continue'))
          await settle()
        },
      }
    },
  },
  {
    name: 'new password',
    words: 'Set password',
    ok: () => jsonReply({}),
    async reach(answer) {
      stubServer({ 'POST /api/auth/password': answer, 'GET /api/auth/session': stillOwed() })
      render(Door, { session: session({ authenticated: true, mustChangePassword: true }), onenter: () => {} })
      await settle()
      return {
        fill: async () => {
          await type(ph('new password'), 'new-fake-pass-1')
          await type(ph('confirm password'), 'new-fake-pass-1')
        },
        press: async () => {
          await fireEvent.click(button('Set password'))
          await settle()
        },
      }
    },
  },
  {
    name: 'second step, password',
    words: 'Continue',
    ok: () => jsonReply({ uri: 'otpauth://totp/birdcage:ana?secret=JBSWY3DPEHPK3PXP', secret: 'JBSWY3DPEHPK3PXP' }),
    async reach(answer) {
      stubServer({ 'POST /api/auth/totp/enrol': answer })
      render(Door, { session: owed(), onenter: () => {} })
      await settle()
      await fireEvent.click(screen.getByText('Authenticator app'))
      await settle()
      return {
        fill: async () => void (await type(ph('password'), 'pw-fake-1')),
        press: async () => {
          await fireEvent.click(button('Continue'))
          await settle()
        },
      }
    },
  },
]

describe('waiting for the server, every form (section 3)', () => {
  it.each(scenarios)('$name: the button keeps its words, is disabled, the form is busy, and the cage is asked once', async (sc) => {
    const gate = deferred<Response>()
    const { fill, press } = await sc.reach(() => gate.promise)
    await fill()
    await press()
    const b = button(sc.words)
    expect(b.hasAttribute('disabled')).toBe(true)
    expect(screen.queryByText('Please wait…')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Please wait…' })).toBeNull()
    expect(b.closest('form')!.getAttribute('aria-busy')).toBe('true')
    const asks = cageCalls('ask')
    expect(asks).toHaveLength(1)
    expect(typeof asks[0][0]).toBe('number')
    expect(Number.isFinite(asks[0][0])).toBe(true)
    expect(cageCalls('rest')).toHaveLength(0)
    expect(cageCalls('shock')).toHaveLength(0)
  })

  it.each(scenarios)('$name: a second press while waiting asks the cage no more', async (sc) => {
    const gate = deferred<Response>()
    const { fill, press } = await sc.reach(() => gate.promise)
    await fill()
    await press()
    await fireEvent.click(button(sc.words))
    await fireEvent.submit(button(sc.words).closest('form')!)
    await settle()
    expect(cageCalls('ask')).toHaveLength(1)
  })

  it.each(scenarios)('$name: when the answer comes the cage is told to rest, once, and not to shock', async (sc) => {
    const gate = deferred<Response>()
    const { fill, press } = await sc.reach(() => gate.promise)
    await fill()
    await press()
    gate.resolve(sc.ok())
    await settle()
    expect(cageCalls('rest')).toHaveLength(1)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(cageCalls('ask')).toHaveLength(1)
    expect(screen.queryByText('Please wait…')).toBeNull()
  })

  it('asks from the vertical middle of the pressed button', async () => {
    const gate = deferred<Response>()
    const { fill, press } = await scenarios[0].reach(() => gate.promise)
    await fill()
    await press()
    expect(cageCalls('ask')).toEqual([[middle]])
  })

  it('the form is not busy before the press, and not once the answer has come (a refusal)', async () => {
    const gate = deferred<Response>()
    const { fill, press } = await scenarios[0].reach(() => gate.promise)
    await fill()
    expect(button('Enter').closest('form')!.getAttribute('aria-busy')).not.toBe('true')
    await press()
    gate.resolve(problem('invalid-credentials', 401))
    await settle()
    const b = button('Enter')
    expect(b.hasAttribute('disabled')).toBe(false)
    expect(b.closest('form')!.getAttribute('aria-busy')).not.toBe('true')
  })

  it.each(scenarios)('$name, reduced motion: the cage is not asked, rested or shocked', async (sc) => {
    stubBrowser()
    const gate = deferred<Response>()
    const { fill, press } = await sc.reach(() => gate.promise)
    await fill()
    await press()
    // still in the way of the button's words and busy state
    expect(button(sc.words).hasAttribute('disabled')).toBe(true)
    expect(screen.queryByText('Please wait…')).toBeNull()
    gate.resolve(sc.ok())
    await settle()
    expect(cageCalls('ask')).toHaveLength(0)
    expect(cageCalls('rest')).toHaveLength(0)
    expect(cageCalls('shock')).toHaveLength(0)
  })
})

describe('a refusal (section 4)', () => {
  const refusing = scenarios.filter((s) => s.refusals)
  const cases = refusing.flatMap((sc) => sc.refusals!.map((r) => ({ sc, ...r, name: `${sc.name}, ${r.label}` })))

  it.each(cases)('$name: the message, one shock, and zap on the door for 0.8 s', async ({ sc, reply, text }) => {
    const { fill, press } = await sc.reach(reply)
    await fill()
    await press()
    expect(alertText()).toContain(text)
    expect(cageCalls('shock')).toHaveLength(1)
    expect(cageCalls('rest')).toHaveLength(0)
    expect(zapped()).toBe(true)
    await advance(799)
    expect(zapped()).toBe(true)
    await advance(1)
    expect(zapped()).toBe(false)
    expect(cageCalls('shock')).toHaveLength(1)
    // the message is still there once the zap has gone
    expect(alertText()).toContain(text)
  })

  it.each(cases)('$name, reduced motion: the message, no shock and no zap', async ({ sc, reply, text }) => {
    stubBrowser()
    const { fill, press } = await sc.reach(reply)
    await fill()
    await press()
    expect(alertText()).toContain(text)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(cageCalls('ask')).toHaveLength(0)
    expect(zapped()).toBe(false)
  })

  it('the code step, in recovery mode, shocks for a wrong recovery code too', async () => {
    const { fill, press } = await scenarios[1].reach(() => problem('invalid-credentials', 401))
    void fill
    await fireEvent.click(screen.getByText('Use a recovery code instead'))
    await settle()
    await type(ph('recovery code'), 'abcd-efgh-ijkl')
    await press()
    expect(alertText()).toContain('Incorrect code.')
    expect(cageCalls('shock')).toHaveLength(1)
    expect(zapped()).toBe(true)
  })

  it('the sign-in refusal empties the password as today, and the account stays', async () => {
    const { fill, press } = await scenarios[0].reach(() => problem('invalid-credentials', 401))
    await fill()
    await press()
    expect(ph('password').value).toBe('')
    expect(ph('account').value).toBe('ana')
  })

  it('a second refusal shocks a second time, and zaps again after the first zap has gone', async () => {
    const { fill, press } = await scenarios[0].reach(() => problem('invalid-credentials', 401))
    await fill()
    await press()
    expect(cageCalls('shock')).toHaveLength(1)
    await advance(800)
    expect(zapped()).toBe(false)
    await fill()
    await press()
    expect(cageCalls('shock')).toHaveLength(2)
    expect(cageCalls('ask')).toHaveLength(2)
    expect(zapped()).toBe(true)
    await advance(800)
    expect(zapped()).toBe(false)
  })

  it('a second refusal inside the first zap still shocks', async () => {
    const { fill, press } = await scenarios[0].reach(() => problem('invalid-credentials', 401))
    await fill()
    await press()
    await advance(200)
    await fill()
    await press()
    expect(cageCalls('shock')).toHaveLength(2)
    expect(zapped()).toBe(true)
  })

  const faults = scenarios
    .filter((s) => s.failsAsToday)
    .flatMap((sc) => [
      { name: `${sc.name}, a 500`, sc, reply: (() => problem('internal', 500)) as Answer },
      { name: `${sc.name}, no network`, sc, reply: (() => Promise.reject(new TypeError('network'))) as Answer },
    ])

  it.each(faults)('$name: the failure message as today, no shock, no zap', async ({ sc, reply }) => {
    const { fill, press } = await sc.reach(reply)
    await fill()
    await press()
    expect(alertText()).toContain(FAILED)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(zapped()).toBe(false)
    await advance(1000)
    expect(zapped()).toBe(false)
    expect(cageCalls('shock')).toHaveLength(0)
  })

  it.each(faults)('$name: the cage is asked once and told to rest', async ({ sc, reply }) => {
    const { fill, press } = await sc.reach(reply)
    await fill()
    await press()
    expect(cageCalls('ask')).toHaveLength(1)
    expect(cageCalls('rest')).toHaveLength(1)
  })

  it('an empty field is not a refusal: nothing is sent, nothing is shocked', async () => {
    const server = stubServer({})
    render(Door, { session: session(), onenter: () => {} })
    await settle()
    await type(ph('account'), 'ana')
    await fireEvent.click(button('Enter'))
    await settle()
    expect(alertText()).toContain('Enter your password.')
    expect(server.calls).toHaveLength(0)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(zapped()).toBe(false)
  })
})

describe('arriving (section 6)', () => {
  it('a cold load onto the sign-in raises the bars over growTime()', async () => {
    stubServer({})
    render(Door, { session: session(), onenter: () => {} })
    await settle()
    const rise = cageCalls('to').find((a) => (a[0] as { grow?: number }).grow === 1)
    expect(rise).toBeTruthy()
    expect(rise![1]).toBe(GROW_TIME)
  })

  it('a cold load onto the expired screen draws the door at once: no rise', async () => {
    stubServer({})
    render(Door, { session: session({ resumable: true, username: 'ana' }), onenter: () => {} })
    await settle()
    expect(cageCalls('to').some((a) => 'grow' in (a[0] as object))).toBe(false)
  })
})

// ------------------------------------------------- the refusal, widened
// A refusal is a 429, or a 401 of any kind except step-expired and
// sign-in-required, in answer to a request from any door form.
describe('what counts as a refusal (section 4, in full)', () => {
  const widened = scenarios.flatMap((sc) => [
    { name: `${sc.name}, 429`, sc, reply: (() => problem('rate-limited', 429)) as Answer },
    { name: `${sc.name}, a 401 of another kind`, sc, reply: (() => problem('unauthorized', 401)) as Answer },
  ])

  it.each(widened)('$name: one ask, one shock, zap for 0.8 s', async ({ sc, reply }) => {
    const { fill, press } = await sc.reach(reply)
    await fill()
    await press()
    expect(cageCalls('ask')).toHaveLength(1)
    expect(cageCalls('shock')).toHaveLength(1)
    expect(zapped()).toBe(true)
    await advance(799)
    expect(zapped()).toBe(true)
    await advance(1)
    expect(zapped()).toBe(false)
  })

  it.each(widened)('$name, reduced motion: no shock, no zap', async ({ sc, reply }) => {
    stubBrowser()
    const { fill, press } = await sc.reach(reply)
    await fill()
    await press()
    expect(cageCalls('shock')).toHaveLength(0)
    expect(cageCalls('ask')).toHaveLength(0)
    expect(zapped()).toBe(false)
  })

  it('new password, 429: the too-many message as today', async () => {
    const { fill, press } = await scenarios[4].reach(() => problem('rate-limited', 429))
    await fill()
    await press()
    expect(alertText()).toContain(TOO_MANY)
  })

  it('sign in, a 401 of another kind: the failure message as today', async () => {
    const { fill, press } = await scenarios[0].reach(() => problem('unauthorized', 401))
    await fill()
    await press()
    expect(alertText()).toContain(FAILED)
  })
})

describe('refused passkeys and the wait for the prompt (sections 3 and 4)', () => {
  async function toPasskey(finish: Answer) {
    const creds = stubCredentials()
    const cred = await creds.get()
    const prompt = deferred<unknown>()
    creds.get.mockImplementation(() => prompt.promise as never)
    stubServer({
      'POST /api/auth/login': secondFactorReply(['passkey']),
      'POST /api/auth/login/factor/begin': jsonReply({ publicKey: { challenge: 'AQID' } }),
      'POST /api/auth/login/factor': finish,
    })
    render(Door, { session: session(), onenter: () => {} })
    await settle()
    await type(ph('account'), 'ana')
    await type(ph('password'), 'pw-fake-1')
    await fireEvent.click(button('Enter'))
    await until(() => screen.queryByRole('button', { name: 'Use your passkey' }))
    return { prompt, cred }
  }

  it('while the browser prompt is up the button reads Waiting…, is disabled, and the door is not rested or shocked', async () => {
    await toPasskey(() => problem('invalid-credentials', 401))
    await fireEvent.click(button('Use your passkey'))
    await until(() => screen.queryByRole('button', { name: 'Waiting…' }))
    expect(button('Waiting…').hasAttribute('disabled')).toBe(true)
    expect(screen.queryByText('Please wait…')).toBeNull()
    expect(cageCalls('shock')).toHaveLength(0)
  })

  it('the server request is the one that is waited for: with the finish request unanswered the button keeps its words and the cage has been asked', async () => {
    const gate = deferred<Response>()
    const { prompt, cred } = await toPasskey(() => gate.promise)
    await fireEvent.click(button('Use your passkey'))
    await until(() => screen.queryByRole('button', { name: 'Waiting…' }))
    prompt.resolve(cred)
    await until(() => screen.queryByRole('button', { name: 'Use your passkey' }))
    const b = button('Use your passkey')
    expect(b.hasAttribute('disabled')).toBe(true)
    expect(b.closest('form')!.getAttribute('aria-busy')).toBe('true')
    expect(cageCalls('ask').length).toBeGreaterThan(0)
    expect(cageCalls('shock')).toHaveLength(0)
  })

  it('a refused passkey (401 at the finish) shocks once and zaps', async () => {
    const { prompt, cred } = await toPasskey(() => problem('invalid-credentials', 401))
    await fireEvent.click(button('Use your passkey'))
    await until(() => screen.queryByRole('button', { name: 'Waiting…' }))
    prompt.resolve(cred)
    await settle()
    expect(cageCalls('shock')).toHaveLength(1)
    expect(zapped()).toBe(true)
  })

  it('a passkey prompt the person cancels is not a refusal', async () => {
    const { prompt } = await toPasskey(() => problem('invalid-credentials', 401))
    await fireEvent.click(button('Use your passkey'))
    await until(() => screen.queryByRole('button', { name: 'Waiting…' }))
    prompt.resolve(null)
    await settle()
    expect(cageCalls('shock')).toHaveLength(0)
    expect(zapped()).toBe(false)
  })
})

describe('what is not a refusal (section 4)', () => {
  it('a timed-out code step (401 step-expired): back to sign in with the timed-out message, one rest, no shock, no zap', async () => {
    const { fill, press } = await scenarios[1].reach(() => problem('step-expired', 401))
    await fill()
    await press()
    expect(await screen.findByText(/Your sign-in timed out\. Enter your password again\./)).toBeTruthy()
    expect(screen.getByPlaceholderText('account')).toBeTruthy()
    expect(cageCalls('rest')).toHaveLength(1)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(zapped()).toBe(false)
  })

  it('a timed-out expired screen (401 sign-in-required): on to the full sign-in, one rest, no shock, no zap', async () => {
    const { fill, press } = await scenarios[3].reach(() => problem('sign-in-required', 401))
    await fill()
    await press()
    expect(screen.getByPlaceholderText('account')).toBeTruthy()
    expect(cageCalls('rest')).toHaveLength(1)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(zapped()).toBe(false)
  })

  it('first run, a 400: its detail as today, one rest, no shock, no zap', async () => {
    const { fill, press } = await scenarios[2].reach(() => problem('invalid-request', 400, 'The password is too short.'))
    await fill()
    await press()
    expect(alertText()).toContain('The password is too short.')
    expect(cageCalls('rest')).toHaveLength(1)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(zapped()).toBe(false)
  })

  it('new password, a 400: its detail as today, one rest, no shock, no zap', async () => {
    const { fill, press } = await scenarios[4].reach(() => problem('invalid-request', 400, 'That password is too common.'))
    await fill()
    await press()
    expect(alertText()).toContain('That password is too common.')
    expect(cageCalls('rest')).toHaveLength(1)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(zapped()).toBe(false)
  })

  it('first run, a 409 (an account exists): on by the session, one rest, no shock, no zap', async () => {
    const { fill, press } = await scenarios[2].reach(() => problem('conflict', 409))
    await fill()
    await press()
    expect(await screen.findByRole('heading', { name: 'Add a second step' })).toBeTruthy()
    expect(cageCalls('rest')).toHaveLength(1)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(zapped()).toBe(false)
  })
})

describe('a form that fails its own check (section 4)', () => {
  it.each(scenarios)('$name, nothing typed: nothing is sent, and neither ask nor shock is called', async (sc) => {
    const answer = vi.fn(() => problem('invalid-credentials', 401))
    const { press } = await sc.reach(answer)
    await press()
    expect(answer).not.toHaveBeenCalled()
    expect(screen.queryAllByRole('alert').length).toBeGreaterThan(0)
    expect(cageCalls('ask')).toHaveLength(0)
    expect(cageCalls('shock')).toHaveLength(0)
    expect(zapped()).toBe(false)
  })
})

describe('one screen to the next (section 5)', () => {
  it('the fading copy of the old form never holds the typed password, cannot be reached, and is gone 0.11 s later', async () => {
    stubServer({ 'POST /api/auth/login': secondFactorReply(['totp']) })
    render(Door, { session: session(), onenter: () => {} })
    await settle()
    // No stylesheet is loaded here: give the form the fade door.css gives it.
    ;(document.querySelector('form') as HTMLElement).style.setProperty('transition-duration', '0.22s')
    await type(ph('account'), 'ana')
    await type(ph('password'), 'pw-fake-1')
    await fireEvent.click(button('Enter'))
    await until(() => document.querySelector('form.outgoing'))
    const copy = document.querySelector('form.outgoing') as HTMLFormElement
    const values = [...copy.querySelectorAll('input')].map((i) => i.value)
    expect(values).toContain('ana')
    expect(values).not.toContain('pw-fake-1')
    // The same number of dots, so the form looks as it did.
    expect(copy.querySelector<HTMLInputElement>('input[type=password]')?.value).toHaveLength('pw-fake-1'.length)
    expect(copy.getAttribute('aria-hidden')).toBe('true')
    expect(copy.inert).toBe(true)
    await advance(110)
    expect(document.querySelector('form.outgoing')).toBeNull()
    expect(screen.queryByPlaceholderText('6-digit code')).not.toBeNull()
  })
})
