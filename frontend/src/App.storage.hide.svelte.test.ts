// #49 slice 3c-1 (TF7, TF8): hiding the amber band, and how the dashboard learns of changes.
// Fake timers throughout: the 30 s tick is advanced by hand.
import { cleanup, fireEvent, render } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import { onSignedOut } from './lib/api'
import { jsonReply, stubBrowser } from './door/testkit'
import { FakeEventSource, KEY, SINCE_TODAY, TODAY_NOW, band, bandLinks, bandText, body, boot, item, reads, row } from './App.storage.kit'

const POLL_MS = 30_000
const MARK = 'x-birdcage-background'
let visibility: 'visible' | 'hidden' = 'visible'
const settle = () => vi.advanceTimersByTimeAsync(0)

beforeEach(() => {
  visibility = 'visible'
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers()
  vi.setSystemTime(TODAY_NOW)
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => visibility })
  localStorage.clear()
  location.hash = ''
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  onSignedOut(() => {})
  delete (document as unknown as Record<string, unknown>).visibilityState
  location.hash = ''
})

/** Mounts with a server whose storage answer `current.body` can change between reads. */
async function mount(initial: Record<string, unknown>) {
  const current = { body: initial }
  const server = boot(() => jsonReply(current.body))
  await settle()
  return { server, current }
}
const push = async () => {
  FakeEventSource.instances.find((s) => !s.closed)!.onmessage?.({ data: '' })
  await settle()
}
const hide = async () => {
  const link = Array.from(band()!.querySelectorAll('a, button, [role=link], [role=button]')).find((e) => e.textContent!.trim() === 'hide')!
  await fireEvent.click(link)
  await settle()
}
const reload = async () => {
  cleanup()
  render(App)
  await settle()
}
const REMOVED = row('removed').body
const EPISODE_B = { ...REMOVED, removed_since: '2026-09-05T18:30:00Z' }

describe('TF7: hide (amber bands only), keyed by cause', () => {
  it('hide on close: the band goes, the item stays, and it stays gone after a reload', async () => {
    await mount(row('close').body)
    expect(band()).not.toBeNull()
    await hide()
    expect(band()).toBeNull()
    expect(item()).not.toBeNull()
    expect(localStorage.getItem(KEY)).toBe('close')
    await reload()
    expect(band()).toBeNull()
    expect(item()).not.toBeNull()
  })

  it('a different percentage within close does not bring it back', async () => {
    const { current } = await mount(row('close').body)
    await hide()
    current.body = { ...row('close').body, used_bytes: Math.round(18.4 * 2 ** 30) } // 92%
    await push()
    expect(item()!.textContent).toMatch(/92%/)
    expect(band()).toBeNull()
    expect(localStorage.getItem(KEY)).toBe('close')
  })

  it('a different show brings it back, and the stored key is deleted', async () => {
    const { current } = await mount(row('close').body)
    await hide()
    current.body = REMOVED
    await push()
    expect(band()).not.toBeNull()
    expect(localStorage.getItem(KEY)).toBeNull()
  })

  it('removed is keyed with its start: the stored key is show@removed_since', async () => {
    await mount(REMOVED)
    await hide()
    expect(localStorage.getItem(KEY)).toBe(`removed@${SINCE_TODAY}`)
    expect(band()).toBeNull()
  })

  it('keep-broken is keyed the same way', async () => {
    const kb = row('keep-broken').body
    await mount(kb)
    await hide()
    expect(localStorage.getItem(KEY)).toBe(`keep-broken@${kb.removed_since}@4`)
  })

  it('F11: a band hidden at step 4 comes back at step 5 with its words, and the key is deleted', async () => {
    const kb = row('keep-broken').body
    const { current } = await mount(kb)
    await hide()
    expect(band()).toBeNull()
    expect(localStorage.getItem(KEY)).toBe(`keep-broken@${kb.removed_since}@4`)
    current.body = { ...kb, removed_step: 5 }
    await push()
    expect(band()).not.toBeNull()
    expect(bandText()).toContain('312,000 removed since Tue 9 Sep; inside addresses are kept. Raise the limit to keep more.')
    expect(localStorage.getItem(KEY)).toBeNull()
  })

  it('F12: hidden at step 5, the same step with more removed stays hidden', async () => {
    const kb = { ...row('keep-broken').body, removed_step: 5 }
    const { current } = await mount(kb)
    await hide()
    expect(band()).toBeNull()
    current.body = { ...kb, removed: 400000 }
    await push()
    expect(band()).toBeNull()
  })

  it('a new episode (new removed_since) brings a hidden removed band back', async () => {
    const { current } = await mount(REMOVED)
    await hide()
    expect(band()).toBeNull()
    current.body = EPISODE_B
    await push()
    expect(band()).not.toBeNull()
    expect(localStorage.getItem(KEY)).toBeNull()
  })

  it('the same episode with more removed keeps it hidden', async () => {
    const { current } = await mount(REMOVED)
    await hide()
    current.body = { ...REMOVED, removed: 52000 }
    await push()
    expect(band()).toBeNull()
  })

  it('a hidden band stays hidden in the same episode after a reload, and returns for a new one', async () => {
    const { current } = await mount(REMOVED)
    await hide()
    await reload()
    expect(band()).toBeNull()
    current.body = EPISODE_B
    await push()
    expect(band()).not.toBeNull()
  })

  it('hide works for someone who can only look', async () => {
    const server = boot(() => jsonReply(row('close').body), { over: { username: 'wren', role: 'viewer' } })
    await settle()
    void server
    await hide()
    expect(band()).toBeNull()
    expect(item()).not.toBeNull()
  })

  it('storage that throws: hide lasts until reload, with no error', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new DOMException('denied', 'SecurityError')
    })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('denied', 'SecurityError')
    })
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => {
      throw new DOMException('denied', 'SecurityError')
    })
    const { current } = await mount(row('close').body)
    expect(band()).not.toBeNull()
    await hide()
    expect(band()).toBeNull()
    expect(item()).not.toBeNull()
    current.body = row('close').body
    await push()
    expect(band()).toBeNull() // still hidden in memory
    await reload()
    expect(band()).not.toBeNull() // gone with the reload
  })

  it('no hide on the red band, and a stored key for over is not written', async () => {
    await mount(row('over').body)
    expect(bandLinks()).not.toContain('hide')
    expect(localStorage.getItem(KEY)).toBeNull()
  })
})

describe('TF8: when the route is read', () => {
  it('on load, on the 30 s tick, and on a stream message', async () => {
    const { server } = await mount(row('close').body)
    expect(reads(server)).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(POLL_MS)
    expect(reads(server)).toHaveLength(2)
    await push()
    expect(reads(server)).toHaveLength(3)
    await vi.advanceTimersByTimeAsync(POLL_MS)
    expect(reads(server)).toHaveLength(4)
  })

  it('the first read is not marked as background; the tick and the stream read are', async () => {
    const { server } = await mount(row('close').body)
    expect(reads(server)[0].headers[MARK]).toBeUndefined()
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await push()
    expect(reads(server).slice(1).map((c) => c.headers[MARK])).toEqual(['1', '1'])
  })

  it('not while the tab is hidden; one read when it returns', async () => {
    const { server } = await mount(row('close').body)
    visibility = 'hidden'
    document.dispatchEvent(new Event('visibilitychange'))
    await settle()
    const before = reads(server).length
    await vi.advanceTimersByTimeAsync(POLL_MS * 3)
    expect(reads(server)).toHaveLength(before)
    visibility = 'visible'
    document.dispatchEvent(new Event('visibilitychange'))
    await settle()
    expect(reads(server).length).toBeGreaterThan(before)
  })

  it('a new answer replaces the band on the next read', async () => {
    const { current } = await mount(row('close').body)
    current.body = row('over').body
    await vi.advanceTimersByTimeAsync(POLL_MS)
    expect(band()!.getAttribute('role')).toBe('alert')
    current.body = body()
    await vi.advanceTimersByTimeAsync(POLL_MS)
    expect(band()).toBeNull()
    expect(item()).toBeNull()
  })

  it('a failed read leaves the last known band and item in place', async () => {
    let fail = false
    const server = boot(() => (fail ? new Response('{"error":"internal error"}', { status: 500 }) : jsonReply(row('over').body)))
    await settle()
    expect(band()).not.toBeNull()
    fail = true
    await vi.advanceTimersByTimeAsync(POLL_MS)
    expect(reads(server)).toHaveLength(2)
    expect(band()).not.toBeNull()
    expect(item()).not.toBeNull()
  })

  it('a first read that fails shows nothing, and the next good one shows it', async () => {
    let fail = true
    boot(() => (fail ? new Response('{"error":"internal error"}', { status: 500 }) : jsonReply(row('over').body)))
    await settle()
    expect(band()).toBeNull()
    expect(item()).toBeNull()
    fail = false
    await vi.advanceTimersByTimeAsync(POLL_MS)
    expect(band()).not.toBeNull()
  })

  it('a fixture scene without a storage block draws nothing and makes no request', async () => {
    history.replaceState(null, '', '/?scene=quiet')
    try {
      const server = boot(() => jsonReply(row('over').body))
      await settle()
      expect(reads(server)).toHaveLength(0)
      expect(item()).toBeNull()
      expect(band()).toBeNull()
    } finally {
      history.replaceState(null, '', '/')
    }
  })
})
