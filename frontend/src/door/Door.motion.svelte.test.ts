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
