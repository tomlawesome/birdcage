// #49 slice 3c-1 (TF1, TF2, TF4, TF5, TF6, TF9): the alert storage item in the top bar and the band under it.
// Written from the spec (build specification for slice 3c, round 29 direction BA); the words are gen.py's STATES.
import { cleanup, render, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import canaryQuiet from './dev/fixtures/canary-quiet.json'
import { onSignedOut } from './lib/api'
import { jsonReply, session, stubBrowser, stubServer } from './door/testkit'
import { FakeEventSource, KEY, ROWS, band, bandLinks, bandText, bare, body, boot, item, ready, reads, row, squash } from './App.storage.kit'
import { TODAY_NOW } from './App.storage.kit'

beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(TODAY_NOW)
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

async function shown(b: unknown, opts: Parameters<typeof boot>[1] = {}) {
  const server = boot(b, opts)
  await ready(server)
  return server
}

describe('TF1: each state draws the round-29 item and band (N = 180)', () => {
  it.each(ROWS.map((r) => [r.id]))('%s', async (id) => {
    const r = row(id)
    await shown(r.body)
    const it_ = await waitFor(() => item()!, { timeout: 5000 })
    expect(bare(it_.textContent)).toBe(r.item)
    expect(it_.classList.contains(r.cls)).toBe(true)
    const b = band()!
    expect(b).not.toBeNull()
    expect(bandText()).toBe(`${r.bold} ${r.rest}`)
    expect(squash(b.querySelector('.t b')!.textContent)).toBe(r.bold)
    expect(b.classList.contains('r')).toBe(r.cls === 'r')
    expect(bandLinks().filter((l) => l !== 'settings')).toEqual(r.links.filter((l) => l !== 'settings'))
    // one-touch is set apart as round 29's .nb span
    if (/one-touch/.test(r.rest)) expect(squash(b.querySelector('.nb')?.textContent)).toBe('one-touch')
  })

  it('the gauge of a state under 100% fills P%', async () => {
    await shown(row('close').body)
    const mt = (await waitFor(() => item()!)).querySelector('.mt') as HTMLElement
    expect(mt.getAttribute('style')).toMatch(/--f:\s*86%/)
    expect(mt.classList.contains('ov')).toBe(false)
  })

  it('a full item (removed, keep-broken) draws the gauge full', async () => {
    await shown(row('removed').body)
    const mt = (await waitFor(() => item()!)).querySelector('.mt') as HTMLElement
    expect(mt.getAttribute('style')).toMatch(/--f:\s*100%/)
  })

  it('the item comes after the mail item and before the account chip', async () => {
    await shown(row('close').body)
    await waitFor(() => item()!)
    const chip = screen.getByRole('button', { name: /^avery \(/ })
    expect(item()!.compareDocumentPosition(chip) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    const status = document.querySelector('.status')!
    expect(status.contains(item())).toBe(true)
  })

  it('one old alert is singular', async () => {
    await shown({ ...row('removed').body, removed: 1 })
    await waitFor(() => band()!)
    expect(squash(band()!.querySelector('.t b')!.textContent)).toBe('Storage is full, so 1 old alert has been removed since 14:02.')
  })

  it('removed since an earlier day reads weekday, day and month (UTC)', async () => {
    await shown({ ...row('removed').body, removed_since: '2025-09-09T09:00:00Z' })
    await waitFor(() => band()!)
    expect(squash(band()!.querySelector('.t b')!.textContent)).toBe('Storage is full, so 41,200 old alerts have been removed since Tue 9 Sep.')
  })

  it('N = 0 (kept for good): the close band', async () => {
    await shown({ ...row('close').body, keep_days: 0 })
    await waitFor(() => band()!)
    expect(bandText()).toBe('Alert storage is 86% full: 17.2 GB of 20 GB. When it is full, old alerts are removed, one-touch visitors first.')
  })

  it('N = 0 (kept for good): keep-broken item and band', async () => {
    await shown({ ...row('keep-broken').body, keep_days: 0 })
    await waitFor(() => band()!)
    expect(bare(item()!.textContent)).toBe('storagefull·notkeptforgood')
    expect(squash(band()!.querySelector('.t b')!.textContent)).toBe('Storage is full, and alerts are no longer kept for good.')
    expect(bandText()).toBe('Storage is full, and alerts are no longer kept for good. 312,000 removed since Tue 9 Sep; sweeps, repeats and inside addresses are kept. Raise the limit to keep more.')
  })
})

describe('TF2: nothing to say draws nothing, on every page', () => {
  const quietBodies = [['room', body()], ['no-limit', body({ storage: 'no-limit', limit_bytes: 0, used_bytes: 3.1 * 2 ** 30 })]] as const
  const pages = [['the cage', '#/'], ['a canary', '#/canaries/canary-iot'], ['visitors', '#/visitors'], ['settings', '#/settings']] as const
  for (const [name, b] of quietBodies) {
    it.each(pages)(`${name}: no item and no band on %s`, async (_p, hash) => {
      const server = boot(b, { hash })
      await ready(server)
      await screen.findByRole('button', { name: /^avery \(/ })
      expect(item()).toBeNull()
      expect(band()).toBeNull()
    })
  }
})

describe('TF4: over the limit', () => {
  it('the item gauge is full, with the limit mark at round(limit*100/used)%', async () => {
    await shown(row('over').body)
    const mt = (await waitFor(() => item()!)).querySelector('.mt') as HTMLElement
    expect(mt.classList.contains('ov')).toBe(true)
    expect(mt.getAttribute('style')).toMatch(/--f:\s*100%/)
    expect(mt.getAttribute('style')).toMatch(/--mark:\s*93%/)
  })
  it('protected over its limit: full, mark at 95% for 2.1 GB over 2 GB', async () => {
    await shown(row('protected-full').body)
    const mt = (await waitFor(() => item()!)).querySelector('.mt') as HTMLElement
    expect(mt.classList.contains('ov')).toBe(true)
    expect(mt.getAttribute('style')).toMatch(/--mark:\s*95%/)
  })
  it('a percentage over 100 within close (no run yet) shows its true figure and a full gauge', async () => {
    await shown({ ...row('close').body, used_bytes: Math.ceil(20.6 * 2 ** 30) })
    await waitFor(() => item()!)
    expect(bare(item()!.textContent)).toBe('storage103%')
  })
})

describe('TF5: the band is on every page, with its role', () => {
  const pages: [string, string, Record<string, unknown>][] = [
    ['the cage', '#/', {}],
    ['a canary', '#/canaries/canary-iot', {}],
    ['visitors', '#/visitors', {}],
    ['settings (admin)', '#/settings', {}],
    ['settings refused (viewer)', '#/settings', { username: 'wren', role: 'viewer' }],
  ]
  it.each(pages)('amber on %s has role="status"', async (_n, hash, over) => {
    await shown(row('close').body, { hash, over })
    const b = await waitFor(() => band()!)
    // In a status region that was in the page before it filled (#49 3c-1 review).
    expect(b.closest('[role="status"]')).not.toBeNull()
  })
  it.each(pages)('red on %s has role="alert"', async (_n, hash, over) => {
    await shown(row('over').body, { hash, over })
    const b = await waitFor(() => band()!)
    expect(b.getAttribute('role')).toBe('alert')
    expect(b.classList.contains('r')).toBe(true)
  })
  it('it is one band, not one per region', async () => {
    await shown(row('over').body)
    await waitFor(() => band()!)
    expect(document.querySelectorAll('.ntc')).toHaveLength(1)
  })
})

// 3c-2 (TF11, App.keep.storage) gives an admin the settings link and the linked item; TF6's first case holds for everyone else.
describe('TF6: no settings link for a viewer; visitors and hide', () => {
  it.each(ROWS.map((r) => [r.id]))('%s: no link or button named settings in the band, and the item is not a link', async (id) => {
    await shown(row(id).body, { over: { username: 'wren', role: 'viewer' } })
    const b = await waitFor(() => band()!)
    expect(Array.from(b.querySelectorAll('a, button, [role=link], [role=button]')).map((e) => squash(e.textContent))).not.toContain('settings')
    expect(b.querySelector('a[href="#/settings"]')).toBeNull()
    const it_ = item()!
    expect(it_.closest('a')).toBeNull()
    expect(it_.querySelector('a')).toBeNull()
    expect(it_.getAttribute('role')).not.toBe('link')
    expect(it_.getAttribute('tabindex')).toBeNull()
  })
  it('the red band has visitors, going to the visitors page, and no hide', async () => {
    await shown(row('over').body)
    const b = await waitFor(() => band()!)
    const link = Array.from(b.querySelectorAll('a')).find((a) => squash(a.textContent) === 'visitors')!
    expect(link.getAttribute('href')).toBe('#/visitors')
    expect(bandLinks()).not.toContain('hide')
  })
  it.each(['close', 'removed', 'keep-broken', 'protected', 'protected-full'])('the amber %s band has hide', async (id) => {
    await shown(row(id).body)
    await waitFor(() => band()!)
    expect(bandLinks()).toContain('hide')
  })
  it('hide is offered to someone who can only look (any role)', async () => {
    await shown(row('close').body, { over: { username: 'wren', role: 'viewer' } })
    await waitFor(() => band()!)
    expect(bandLinks()).toContain('hide')
  })
})

describe('TF9: nothing behind the sign-in door', () => {
  it('signed out: no item, no band, no read', async () => {
    const server = stubServer({ 'GET /api/auth/session': jsonReply(session({ authenticated: false })) })
    render(App)
    await screen.findByRole('button', { name: 'Enter' })
    await vi.waitFor(() => expect(server.keys()).toContain('GET /api/auth/session'))
    expect(item()).toBeNull()
    expect(band()).toBeNull()
    expect(reads(server)).toHaveLength(0)
    expect(server.keys().filter((k) => k !== 'GET /api/auth/session')).toEqual([])
  })
  it('after a 401 the door shows and the item and band are gone', async () => {
    let n = 0
    const server = boot(row('over').body, {
      routes: { 'GET /api/auth/session': [jsonReply(session({ authenticated: true, username: 'avery', role: 'admin' })), jsonReply(session({ resumable: true }))], 'GET /api/trace': () => (n++ === 0 ? jsonReply(canaryQuiet.trace) : new Response('', { status: 401 })) },
    })
    await ready(server)
    await waitFor(() => expect(item()).not.toBeNull())
    ;(await screen.findByRole('button', { name: '24 h' })).click()
    await screen.findByRole('heading', { name: 'Session expired' })
    expect(item()).toBeNull()
    expect(band()).toBeNull()
  })
  it('the hidden-band key is not read or written before sign-in', async () => {
    stubServer({ 'GET /api/auth/session': jsonReply(session({ authenticated: false })) })
    const get = vi.spyOn(Storage.prototype, 'getItem')
    render(App)
    await screen.findByRole('button', { name: 'Enter' })
    expect(get.mock.calls.filter((c) => c[0] === KEY)).toEqual([])
  })
})

describe('the amber band is a live region in the page before its text arrives', () => {
  it('an empty role="status" region is there before the storage answer, and the band text appears in that same node', async () => {
    let answer!: (r: Response) => void
    const pending = new Promise<Response>((res) => (answer = res))
    const server = boot(() => pending)
    await ready(server)
    // The storage answer has not arrived: the page is painted, the read is in flight.
    const empties = Array.from(document.querySelectorAll('[role="status"]')).filter((e) => squash(e.textContent) === '')
    expect(empties.length, 'an empty role="status" region for the storage notice before the storage answer').toBeGreaterThan(0)
    answer(jsonReply(row('close').body))
    await waitFor(() => expect(bandText()).toBe(`${row('close').bold} ${row('close').rest}`))
    const live = band()!.querySelector('.t')!.closest('[role="status"]')
    expect(live, 'the band text sits inside a role="status" region').not.toBeNull()
    expect(empties.includes(live!), 'the band text appears inside the same role="status" node that was in the page, empty, before the answer').toBe(true)
  })
})
