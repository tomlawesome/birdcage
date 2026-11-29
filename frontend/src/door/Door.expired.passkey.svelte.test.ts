import { fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Door from './Door.svelte'
import { accountReply, deferred, flush, jsonReply, problem, session, stubBrowser, stubCredentials, stubServer } from './testkit'

beforeEach(() => stubBrowser())
afterEach(() => vi.unstubAllGlobals())

const expired = () => session({ resumable: true, passkeys: { count: 1, status: 'ready', signIn: true } })
const begin = () => ({ 'POST /api/auth/login/passkey/begin': jsonReply({ publicKey: { challenge: 'AQID' } }) })

async function toPasskeyScreen() {
  await fireEvent.click(screen.getByText('Use your passkey instead'))
  return screen.findByRole('button', { name: 'Use your passkey' })
}

describe('session expired, resumed with a passkey', () => {
  it('asks for a challenge, then sends the assertion to reauthenticate and resumes', async () => {
    const creds = stubCredentials()
    const onenter = vi.fn()
    const server = stubServer({
      ...begin(),
      'POST /api/auth/reauthenticate': accountReply(),
      'GET /api/auth/session': jsonReply(session({ authenticated: true })),
    })
    render(Door, { session: expired(), onenter })
    await fireEvent.click(await toPasskeyScreen())
    await waitFor(() => expect(onenter).toHaveBeenCalledTimes(1))
    expect(creds.get).toHaveBeenCalledTimes(1)
    const keys = server.keys()
    expect(keys.indexOf('POST /api/auth/login/passkey/begin')).toBeLessThan(keys.indexOf('POST /api/auth/reauthenticate'))
    const sent = server.to('POST', '/api/auth/reauthenticate')
    expect(sent).toHaveLength(1)
    expect(sent[0].body).toHaveProperty('assertion')
  })

  it('shows Waiting… and a disabled button during the browser prompt', async () => {
    const creds = stubCredentials()
    const prompt = deferred<unknown>()
    creds.get.mockImplementation(() => prompt.promise as never)
    const server = stubServer({ ...begin(), 'POST /api/auth/reauthenticate': accountReply(), 'GET /api/auth/session': jsonReply(session({ authenticated: true })) })
    render(Door, { session: expired(), onenter: () => {} })
    await fireEvent.click(await toPasskeyScreen())
    const waiting = await screen.findByRole('button', { name: 'Waiting…' })
    expect(waiting.hasAttribute('disabled')).toBe(true)
    await fireEvent.click(waiting)
    await flush()
    expect(server.to('POST', '/api/auth/login/passkey/begin')).toHaveLength(1)
    prompt.resolve(await creds.create())
    await waitFor(() => expect(server.to('POST', '/api/auth/reauthenticate')).toHaveLength(1))
  })

  it('a cancelled prompt says it failed and leaves the button usable', async () => {
    const creds = stubCredentials()
    creds.get.mockRejectedValue(new Error('NotAllowedError'))
    const server = stubServer({ ...begin() })
    const onenter = vi.fn()
    render(Door, { session: expired(), onenter })
    await fireEvent.click(await toPasskeyScreen())
    expect((await screen.findByRole('alert')).textContent).toContain('Sign-in failed. Try again.')
    expect(server.to('POST', '/api/auth/reauthenticate')).toHaveLength(0)
    expect(onenter).not.toHaveBeenCalled()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Use your passkey' }).hasAttribute('disabled')).toBe(false))
  })

  it('a server error shows the generic failure sentence', async () => {
    stubCredentials()
    stubServer({ ...begin(), 'POST /api/auth/reauthenticate': problem('internal', 500) })
    render(Door, { session: expired(), onenter: () => {} })
    await fireEvent.click(await toPasskeyScreen())
    expect((await screen.findByRole('alert')).textContent).toContain('Sign-in failed. Try again.')
  })

  it('429 shows the too-many-attempts text', async () => {
    stubCredentials()
    stubServer({ ...begin(), 'POST /api/auth/reauthenticate': problem('rate-limited', 429) })
    render(Door, { session: expired(), onenter: () => {} })
    await fireEvent.click(await toPasskeyScreen())
    await screen.findByText(/Too many attempts\. Try again later\./)
  })

  it('sign-in-required from the server moves to the full sign-in', async () => {
    stubCredentials()
    stubServer({ ...begin(), 'POST /api/auth/reauthenticate': problem('sign-in-required', 401) })
    render(Door, { session: expired(), onenter: () => {} })
    await fireEvent.click(await toPasskeyScreen())
    expect(await screen.findByPlaceholderText('account')).toBeTruthy()
  })

  it('Use your password instead goes back to the password field', async () => {
    stubCredentials()
    stubServer({})
    render(Door, { session: expired(), onenter: () => {} })
    await toPasskeyScreen()
    await fireEvent.click(screen.getByText('Use your password instead'))
    expect(await screen.findByRole('heading', { name: 'Session expired' })).toBeTruthy()
    await waitFor(() => expect(document.activeElement).toBe(screen.getByPlaceholderText('password')))
  })
})
