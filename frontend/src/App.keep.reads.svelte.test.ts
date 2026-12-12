// #49 keep-for screen (TFK9): when the keep route is read. Fake timers throughout: the 30 s tick is advanced by hand.
import { cleanup, fireEvent, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { stubBrowser } from './door/testkit'
import { FakeEventSource, KEEP_ROUTE, TODAY_NOW, body, boot, keepBody, keepRoutes, putPath, reads } from './App.keep.kit'

const POLL_MS = 30_000
const settle = () => vi.advanceTimersByTimeAsync(0)

beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers()
  vi.setSystemTime(TODAY_NOW)
  localStorage.clear()
  location.hash = ''
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  onSignedOut(() => {})
  location.hash = ''
})

async function mount(hash: string) {
  const k = keepRoutes(keepBody())
  const server = boot(body(), { hash, routes: k.routes })
  await vi.waitFor(() => expect(reads(server).length).toBeGreaterThan(0))
  await settle()
  return { server, k }
}
const keepReads = (server: { to: (m: string, p: string) => unknown[] }) => server.to('GET', KEEP_ROUTE).length
const region = () => document.querySelector('section[aria-label="keep for"]') as HTMLElement
const goTo = async (hash: string) => {
  location.hash = hash
  window.dispatchEvent(new HashChangeEvent('hashchange'))
  await settle()
}

describe('TFK9: the keep route is read on opening Settings and after a save, not on the 30 s tick', () => {
  it('opening Settings reads it once; the dashboard tick and stream do not read it again', async () => {
    const { server } = await mount('#/settings')
    await vi.waitFor(() => expect(keepReads(server)).toBe(1))
    const storage = reads(server).length
    await vi.advanceTimersByTimeAsync(POLL_MS * 3)
    FakeEventSource.instances.find((s) => !s.closed)!.onmessage?.({ data: '' })
    await settle()
    expect(reads(server).length).toBeGreaterThan(storage) // the dashboard is still being read
    expect(keepReads(server)).toBe(1)
  })

  it('it is not read while Settings is not open, and is read when Settings opens', async () => {
    const { server } = await mount('#/')
    await vi.advanceTimersByTimeAsync(POLL_MS)
    expect(keepReads(server)).toBe(0)
    await goTo('#/settings')
    await vi.waitFor(() => expect(keepReads(server)).toBe(1))
  })

  it('a save reads it again, once, and the tick still does not', async () => {
    const { server } = await mount('#/settings')
    await vi.waitFor(() => expect(region().querySelectorAll('.kl').length).toBeGreaterThanOrEqual(3))
    const alerts = () => Array.from(region().querySelectorAll<HTMLElement>('.kl')).find((r) => r.querySelector('.s')!.textContent!.startsWith('Alerts are kept'))!
    fireEvent.click(within(alerts()).getByRole('button', { name: 'change' }))
    await settle()
    fireEvent.input(within(alerts()).getByLabelText(/^Alerts are kept for$/), { target: { value: '365' } })
    fireEvent.click(within(alerts()).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(server.to('PUT', putPath('alerts'))).toHaveLength(1))
    await vi.waitFor(() => expect(keepReads(server)).toBe(2))
    await vi.advanceTimersByTimeAsync(POLL_MS * 3)
    expect(keepReads(server)).toBe(2)
  })
})
