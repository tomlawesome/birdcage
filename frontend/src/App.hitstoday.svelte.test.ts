// #49 slice 2, F16: the cage page header's "N hits today" adds up each hit's
// `repeats`, not the rows. A hit with no `repeats` counts as 1.
import { cleanup, render, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import night from './dev/fixtures/night.json'
import { squash, stubApi } from './visitorsKit'

beforeEach(() => vi.stubGlobal('EventSource', undefined))
afterEach(() => {
  cleanup()
  location.hash = ''
  vi.unstubAllGlobals()
})

const hit = (at: string, repeats?: number) => ({
  at, visitor: '203.0.113.42', kind: 'sweep', service: 'ssh', tried: 'root / root', client: '', ...(repeats === undefined ? {} : { repeats }),
})

async function headerWith(hitsPerCanary: Record<string, ReturnType<typeof hit>[]>) {
  const trace = { ...night.trace, canaries: night.trace.canaries.map((c) => ({ ...c, hits: hitsPerCanary[c.id] ?? [] })) }
  stubApi(night.visitors as never, trace)
  location.hash = '#/'
  render(App)
  await waitFor(() => expect(squash(document.body.textContent)).toMatch(/\d+ hits today/))
  return squash(document.body.textContent).match(/(\d+) hits today/)![1]
}

describe('cage header: hits today counts events', () => {
  it('5 rows where the last has repeats 4 read 8', async () => {
    const day = '2026-09-12T21:55:0'
    const rows = [0, 1, 2, 3].map((i) => hit(`${day}${i}Z`, 1))
    rows.push(hit(`${day}4Z`, 4))
    expect(await headerWith({ 'canary-iot': rows })).toBe('8')
  })

  it('a hit with no repeats field counts as 1, and sums across canaries', async () => {
    const n = await headerWith({
      'canary-lan': [hit('2026-09-12T21:55:00Z'), hit('2026-09-12T21:55:01Z', 3)],
      'canary-srv': [hit('2026-09-12T21:56:00Z', 2)],
    })
    expect(n).toBe('6')
  })

  it('other days do not count', async () => {
    expect(await headerWith({ 'canary-iot': [hit('2026-09-11T21:55:00Z', 50), hit('2026-09-12T21:55:00Z', 2)] })).toBe('2')
  })
})
