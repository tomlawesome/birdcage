// #189 slice 3, review finding: a held message must be announced. Held
// screen: focus stays on the account field, whose accessible description
// holds both paragraphs. Screens with no field to describe (the prove step,
// the no-field escape screen): the h1 takes focus and is not in the tab
// order. Escape screen with a field: the field's description holds the
// paragraph that says where the code is. Time is fake.
import { fireEvent, render, screen } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Door from './Door.svelte'
import { FAKE_TIMERS, jsonReply, problem, proveReply, secondFactorReply, session, settle, stubBrowser, stubCredentials, stubServer, until } from './testkit'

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
const HELD_FIRST = 'Everything you entered was right, but birdcage doesn’t recognise this browser or place on your account, so it stopped here.'
const HELD_FIRST_SSO = 'Your SSO sign-in went through, but birdcage doesn’t recognise this browser or place on your account, so it stopped here.'
const ASK_AN_ADMIN = 'Ask an admin to allow your next sign-in, then sign in again within ten minutes. Or use a browser and place you’ve signed in from before.'
const PROVE_HEADING = 'Prove it’s you'
const ESCAPE_LINK = 'Have an escape code from birdcage’s log?'
const ESCAPE_HEADING = 'Enter the escape code'
const ESCAPE_WORDS =
  'If you’re the only admin who could act, birdcage wrote a one-time escape code to its log when it held you, on the line that says “escape code”. It works from this browser only, for 15 minutes.'

const type = async (el: HTMLElement, value: string) => {
  await fireEvent.input(el, { target: { value } })
}
const click = async (el: HTMLElement) => {
  await fireEvent.click(el)
  await settle()
}
const ph = (t: string) => screen.getByPlaceholderText(t) as HTMLInputElement
const heading = (name: string) => screen.queryByRole('heading', { name })
const REFUSED = () => problem('sign-in-refused', 403, 'refused')
const guard = { 'GET /api/auth/session': () => jsonReply(session()) }

/** The element's accessible description: the text of what aria-describedby names. */
function described(el: Element): string {
  const ids = (el.getAttribute('aria-describedby') ?? '').split(/\s+/).filter(Boolean)
  return ids.map((id) => document.getElementById(id)?.textContent ?? '').join(' ').replace(/\s+/g, ' ').trim()
}

async function signInWith() {
  await type(ph('account'), 'ana')
  await type(ph('password'), 'pw-fake-ann-1')
  await click(screen.getByRole('button', { name: 'Enter' }))
}
async function toCodeStep(factor: () => Response) {
  stubServer({ ...guard, 'POST /api/auth/login': secondFactorReply(['totp']), 'POST /api/auth/login/factor': factor })
  render(Door, { session: session(), onenter: () => {} })
  await signInWith()
  await until(() => screen.queryByPlaceholderText('6-digit code'))
  await type(ph('6-digit code'), '123456')
  await click(screen.getByRole('button', { name: 'Continue' }))
}

describe('the held screen is announced through the account field', () => {
  const both = (first: string) => {
    const field = ph('account')
    expect(document.activeElement).toBe(field)
    const d = described(field)
    expect(d).toContain(first)
    expect(d).toContain(ASK_AN_ADMIN)
  }

  it('after a password 403', async () => {
    stubServer({ ...guard, 'POST /api/auth/login': REFUSED })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => heading(HELD_HEADING))
    both(HELD_FIRST)
  })

  it('after a 403 at the code step', async () => {
    await toCodeStep(REFUSED)
    await until(() => heading(HELD_HEADING))
    both(HELD_FIRST)
  })

  it('after ?ssoError=refused', () => {
    stubServer({})
    history.replaceState(null, '', '/?ssoError=refused')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    both(HELD_FIRST_SSO)
  })

  it('the ordinary sign-in screen has no such description', () => {
    stubServer({})
    render(Door, { session: session(), onenter: () => {} })
    expect(described(ph('account'))).toBe('')
    expect(document.activeElement).toBe(ph('account'))
  })
})

describe('screens with no field: the h1 takes focus', () => {
  const h1Focused = (name: string) => {
    const h = screen.getByRole('heading', { name })
    expect(h.tagName).toBe('H1')
    expect(h.getAttribute('tabindex')).toBe('-1')
    expect(document.activeElement).toBe(h)
  }

  it('Prove it’s you, from the code step', async () => {
    stubCredentials()
    await toCodeStep(() => proveReply())
    await until(() => heading(PROVE_HEADING))
    h1Focused(PROVE_HEADING)
  })

  it('Prove it’s you, from ?prove=1', () => {
    stubServer({})
    history.replaceState(null, '', '/?prove=1')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    h1Focused(PROVE_HEADING)
  })

  it('the no-field escape screen after an SSO hold', async () => {
    stubServer({})
    history.replaceState(null, '', '/?ssoError=refused')
    render(Door, { session: session({ ssoAvailable: true }), onenter: () => {} })
    await click(screen.getByText(ESCAPE_LINK))
    await until(() => heading(ESCAPE_HEADING))
    h1Focused(ESCAPE_HEADING)
  })
})

describe('the escape screen with a field', () => {
  it('focus is on the field and its description says where the code is', async () => {
    stubServer({ ...guard, 'POST /api/auth/login': REFUSED })
    render(Door, { session: session(), onenter: () => {} })
    await signInWith()
    await until(() => heading(HELD_HEADING))
    await click(screen.getByText(ESCAPE_LINK))
    await until(() => heading(ESCAPE_HEADING))
    const field = ph('escape code')
    expect(document.activeElement).toBe(field)
    expect(described(field)).toContain(ESCAPE_WORDS)
  })
})
