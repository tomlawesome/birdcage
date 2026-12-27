// #49 keep-for screen (TFK9): when the keep route is read. Fake timers throughout: the 30 s tick is advanced by hand.
import { cleanup, fireEvent, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { jsonReply, problem, stubBrowser } from './door/testkit'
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

// #235 point 6: a failed first read is asked again at the next reading of the dashboard (a new storage answer),
// never while a period is shown, never on a timer of KeepFor's own.
describe('#235: a failed first read of the keep route is asked again at the next reading', () => {
  const FAILED = 'server-error'
  async function mountWith(replies: Response[]) {
    const k = keepRoutes(keepBody())
    const server = boot(body(), { hash: '#/settings', routes: { ...k.routes, ['GET ' + KEEP_ROUTE]: replies } })
    await vi.waitFor(() => expect(keepReads(server)).toBe(1))
    await settle()
    return server
  }
  const reading = async () => {
    FakeEventSource.instances.find((s) => !s.closed)!.onmessage?.({ data: '' })
    await settle()
  }
  const rows = () => region().querySelectorAll('.kl').length
  const errorLine = () => region().querySelector('p.refuse')

  it('the next reading asks again; when it answers, the rows show and the error line goes', async () => {
    const server = await mountWith([problem(FAILED, 500, 'could not read the settings'), jsonReply(keepBody())])
    expect(errorLine()).toBeTruthy()
    expect(rows()).toBe(0)
    await reading()
    await vi.waitFor(() => expect(keepReads(server)).toBe(2))
    await vi.waitFor(() => expect(rows()).toBeGreaterThanOrEqual(3))
    expect(errorLine()).toBeNull()
  })

  it('it keeps asking at each reading until one answers', async () => {
    const bad = () => problem(FAILED, 500, 'could not read the settings')
    const server = await mountWith([bad(), bad(), jsonReply(keepBody())])
    await reading()
    await vi.waitFor(() => expect(keepReads(server)).toBe(2))
    await settle()
    expect(rows()).toBe(0)
    expect(errorLine()).toBeTruthy()
    await reading()
    await vi.waitFor(() => expect(keepReads(server)).toBe(3))
    await vi.waitFor(() => expect(rows()).toBeGreaterThanOrEqual(3))
    expect(errorLine()).toBeNull()
  })

  it('control: it does not ask again on a timer of its own', async () => {
    const server = await mountWith([problem(FAILED, 500, 'could not read the settings'), jsonReply(keepBody())])
    await vi.advanceTimersByTimeAsync(POLL_MS - 5000)
    expect(keepReads(server)).toBe(1)
    expect(rows()).toBe(0)
  })

  it('control: while a period is shown, a new reading does not ask again', async () => {
    const server = await mountWith([jsonReply(keepBody())])
    await vi.waitFor(() => expect(rows()).toBeGreaterThanOrEqual(3))
    await reading()
    await reading()
    expect(keepReads(server)).toBe(1)
  })
})
