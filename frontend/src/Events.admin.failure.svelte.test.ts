// #227: a maintenance write the server refuses shows its reason on the
// dropped-out row, leaves the refetch uncalled and the pill usable again.
import { cleanup, fireEvent, render } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Events from './Events.svelte'
import type { Canary, TraceResponse } from './lib/types'

const trace: TraceResponse = { now: '2026-09-12T22:04:00Z', range: '24h', canaries: [], last_hit: null }
const silent = {
  id: 'canary-lan',
  name: 'canary-lan',
  lane: 'lan',
  ports: 'ssh 22',
  status: 'silent',
  last_heartbeat_at: '2026-09-12T20:00:00Z',
  silent_for_s: 7440,
  hits: 0,
} as Canary
const pill = (c: HTMLElement) => [...c.querySelectorAll<HTMLElement>('.row .acts .pill')].find((p) => p.textContent?.trim() === 'mark as maintenance · 24 h') as HTMLButtonElement

let fetchMock: ReturnType<typeof vi.fn>
beforeEach(() => {
  fetchMock = vi.fn()
  vi.stubGlobal('fetch', fetchMock)
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('a refused maintenance write', () => {
  it('shows an alert on the row, does not refetch, and the pill can be pressed again', async () => {
    fetchMock.mockResolvedValue(new Response('{}', { status: 500 }))
    const onchanged = vi.fn()
    const { container } = render(Events, { canaries: [silent], visitors: [], trace, range: '24h', role: 'admin', onchanged })
    await fireEvent.click(pill(container))
    const alert = await vi.waitFor(() => {
      const a = container.querySelector('.row [role="alert"].act-error')
      expect(a).toBeTruthy()
      return a as HTMLElement
    })
    expect(alert.textContent?.trim()).toBe('Could not set maintenance. Try again.')
    expect(onchanged).not.toHaveBeenCalled()
    expect(pill(container).hasAttribute('disabled')).toBe(false)
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ maintenance_until: '2026-09-13T22:00:00Z' }), { status: 200 }))
    await fireEvent.click(pill(container))
    await vi.waitFor(() => expect(onchanged).toHaveBeenCalledTimes(1))
    expect(container.querySelector('.act-error')).toBeNull()
  })
})
