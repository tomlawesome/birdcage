// Issue #324: the first-run page reads the setup code from the URL fragment
// (`/setup#code=XXXX-XXXX-XXXX-XXXX`) and fills the field; the person still
// submits it. No new signature: FirstRun reads location.hash when it mounts.
import { fireEvent, render, screen } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Door from './Door.svelte'
import { accountReply, jsonReply, session, stubBrowser, stubServer } from './testkit'

beforeEach(() => {
  stubBrowser()
  location.hash = ''
})
afterEach(() => {
  vi.unstubAllGlobals()
  location.hash = ''
})

const ph = (t: string) => screen.getByPlaceholderText(t) as HTMLInputElement
const type = (el: HTMLElement, value: string) => fireEvent.input(el, { target: { value } })
const firstrun = () => session({ setupRequired: true })
const CODE = 'ABCD-EF12-3456-7890'

describe('first run with a code in the fragment', () => {
  it('fills the setup code field from #code=...', () => {
    stubServer({})
    location.hash = `#code=${CODE}`
    render(Door, { session: firstrun(), onenter: () => {} })
    expect(ph('setup code').value).toBe(CODE)
  })

  it('sends nothing until the person submits, then posts the filled code', async () => {
    const server = stubServer({
      'POST /api/auth/register': accountReply(),
      'GET /api/auth/session': jsonReply(session({ authenticated: true, mustEnrolSecondFactor: true })),
    })
    location.hash = `#code=${CODE}`
    render(Door, { session: firstrun(), onenter: () => {} })
    expect(server.calls).toHaveLength(0)
    await type(ph('account'), 'ana')
    await type(ph('password'), 'pw-fake-1')
    await type(ph('confirm password'), 'pw-fake-1')
    await fireEvent.click(screen.getByRole('button', { name: 'Create account' }))
    await screen.findByRole('heading', { name: 'Add a second step' })
    const reg = server.to('POST', '/api/auth/register')
    expect(reg).toHaveLength(1)
    expect(reg[0].body).toEqual({ username: 'ana', password: 'pw-fake-1', setupCode: CODE })
  })

  it('leaves the field empty with no fragment, or a fragment without a code (guard)', () => {
    stubServer({})
    const first = render(Door, { session: firstrun(), onenter: () => {} })
    expect(ph('setup code').value).toBe('')
    first.unmount()
    location.hash = '#/settings'
    render(Door, { session: firstrun(), onenter: () => {} })
    expect(ph('setup code').value).toBe('')
  })
})

// Added with the build (the specified tests did not cover it): the code must
// not stay in the address bar or the history once the field is filled.
describe('the fragment is removed once read', () => {
  it('replaces the address so #code=... is gone, and leaves other fragments alone', () => {
    stubServer({})
    const replace = vi.spyOn(history, 'replaceState')
    location.hash = `#code=${CODE}`
    render(Door, { session: firstrun(), onenter: () => {} })
    expect(ph('setup code').value).toBe(CODE)
    expect(replace).toHaveBeenCalledTimes(1)
    expect(location.hash).toBe('')
    expect(location.href).not.toContain(CODE)
    replace.mockClear()
    location.hash = '#/settings'
    render(Door, { session: firstrun(), onenter: () => {} })
    expect(replace).not.toHaveBeenCalled()
    expect(location.hash).toBe('#/settings')
    replace.mockRestore()
  })
})
