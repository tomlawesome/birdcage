// #49 slice 3, R13: the visitors page's dossier draws the burst block too.
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import night from './dev/fixtures/night.json'
import type { Visitor } from './lib/types'
import { entries, squash, stubApi } from './visitorsKit'

beforeEach(() => vi.stubGlobal('EventSource', undefined))
afterEach(() => {
  cleanup()
  location.hash = ''
  vi.unstubAllGlobals()
})

const IP = '203.0.113.250'
const iso = (s: number) => new Date(Date.UTC(2026, 8, 12, 22, 3, s)).toISOString().replace('.000Z', 'Z')
const hit = (s: number, tried: string, over: object = {}) => ({ at: iso(s), visitor: IP, kind: 'repeat', service: 'ssh', tried, client: '', ...over })

describe('the dossier draws a burst as a block (R10, R11, R13)', () => {
  it('five lines oldest first, the fold sentence, and the burst count line', async () => {
    const lan = { id: 'canary-lan' }
    const burst: Visitor = {
      source_ip: IP,
      first_at: iso(28),
      last_at: '2026-09-12T22:04:29Z',
      hits: 1500,
      canaries: [{ id: lan.id, hits: 1500 }],
      services: ['ssh'],
      tried: ['login root / •••'],
      clients: [],
      latest_client: '',
      still_arriving: false,
      kind: 'repeat',
      burst: { hits: 1500, canary: lan.id, service: 'ssh', until: '2026-09-12T22:04:29Z' },
    } as Visitor
    const trace = {
      ...night.trace,
      canaries: night.trace.canaries.map((c) =>
        c.id === lan.id
          ? { ...c, hits: [...[1, 2, 3, 4].map((i) => hit(27 + i, `try-${i}`)), hit(32, 'try-5', { repeats: 1496, last_received_at: '2026-09-12T22:04:29Z' })] }
          : { ...c, hits: [] },
      ),
    }
    stubApi({ visitors: [burst], next_before: null }, trace)
    location.hash = '#/visitors'
    render(App)
    await waitFor(() => expect(entries().length).toBeGreaterThan(0))
    const main = screen.getByRole('main', { name: 'visitors' })
    await fireEvent.click(within(main).getByRole('button', { name: /raw lines ▸/ }))
    const raw = main.querySelector('.raw') as HTMLElement
    const lines = [...raw.querySelectorAll('.l')].map((l) => squash(l.textContent))
    expect(lines.map((l) => /try-\d/.exec(l)![0])).toEqual(['try-1', 'try-2', 'try-3', 'try-4', 'try-5'])
    const kids = [...raw.children].map((k) => squash(k.textContent))
    expect(kids[5]).toBe('and 1,495 more like it, until 22:04:29. Their payloads were not kept.')
    expect(kids[6]).toBe('1,500 hits · the first five of the burst, whole · what the canary logged, verbatim')
  })
})
