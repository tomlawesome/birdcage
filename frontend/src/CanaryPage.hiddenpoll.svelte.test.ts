// #235 (W-R1): the queued self-test poll sends nothing while the tab is
// hidden and resumes within one tick of the tab becoming visible.
import { cleanup, fireEvent, render } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import CanaryPage from './CanaryPage.svelte'
import { sceneInput } from './lib/canary/fixtures'

function props() {
  const input = sceneInput('quiet')
  return { page: input.page, trace: input.trace, visitors: input.visitors, history: input.history, runs: null, range: '14d' as const }
}

let state: 'visible' | 'hidden' = 'visible'
let fetchMock: ReturnType<typeof vi.fn>
const flush = () => vi.advanceTimersByTimeAsync(0)
function setVisibility(next: 'visible' | 'hidden') {
  state = next
  document.dispatchEvent(new Event('visibilitychange'))
}

async function queue() {
  const onchanged = vi.fn()
  const { container } = render(CanaryPage, { ...props(), role: 'admin', onchanged })
  const btn = [...container.querySelectorAll<HTMLButtonElement>('.acts button.pill')].find((b) => b.textContent?.trim() === 'run the self-test now ▸')!
  await fireEvent.click(btn)
  await flush()
  return { onchanged, after: onchanged.mock.calls.length }
}

beforeEach(() => {
  state = 'visible'
  fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ command_id: 'c1' }), { status: 202 }))
  vi.stubGlobal('fetch', fetchMock)
  vi.useFakeTimers()
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => state })
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.useRealTimers()
  delete (document as unknown as Record<string, unknown>).visibilityState
})

describe('queued self-test poll and a hidden tab (#235)', () => {
  it('visible: polls every 10 s (as today)', async () => {
    const { onchanged, after } = await queue()
    await vi.advanceTimersByTimeAsync(30_000)
    expect(onchanged.mock.calls.length).toBe(after + 3)
  })

  it('hidden: sends no poll however many ticks pass', async () => {
    const { onchanged, after } = await queue()
    setVisibility('hidden')
    await flush()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(onchanged.mock.calls.length).toBe(after)
  })

  it('visible again: polling resumes within one tick', async () => {
    const { onchanged, after } = await queue()
    setVisibility('hidden')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(onchanged.mock.calls.length).toBe(after)
    setVisibility('visible')
    await vi.advanceTimersByTimeAsync(10_000)
    expect(onchanged.mock.calls.length).toBeGreaterThan(after)
  })

  it('visible: stops at the 10-minute end (as today)', async () => {
    const { onchanged } = await queue()
    await vi.advanceTimersByTimeAsync(10 * 60_000 + 1000)
    const n = onchanged.mock.calls.length
    await vi.advanceTimersByTimeAsync(60_000)
    expect(onchanged.mock.calls.length).toBe(n)
  })
})
