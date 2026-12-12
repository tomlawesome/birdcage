// #168 S4: "lookback in mikroview" appears only with MIKROVIEW_LINKS_LIVE on.
// The off case is already proved by Events.svelte.test.ts ("no row renders a
// lookback or raw lines pill") and CanaryPage.svelte.test.ts; this file proves
// the on case, which nothing else does.
import { cleanup, render } from '@testing-library/svelte'
import { afterEach, describe, expect, it, vi } from 'vitest'

vi.mock('./lib/writeActions', () => ({ MIKROVIEW_LINKS_LIVE: true }))

import Events from './Events.svelte'
import type { Canary, TraceResponse, Visitor } from './lib/types'

const canaries = [{ id: 'canary-lan', name: 'canary-lan', lane: 'lan', ports: 'ssh 22', status: 'ok', last_heartbeat_at: '2026-09-12T22:00:00Z', hits: 1 }] as Canary[]
const trace: TraceResponse = { now: '2026-09-12T22:04:00Z', range: '24h', canaries: [], last_hit: null }
const sweep: Visitor = {
  source_ip: '203.0.113.9', kind: 'sweep', first_at: '2026-09-12T21:55:00Z', last_at: '2026-09-12T22:00:00Z', hits: 1,
  canaries: [{ id: 'canary-lan', hits: 1 }], services: ['ssh'], tried: ['root / x'], clients: [], latest_client: '', still_arriving: false,
}

afterEach(cleanup)

describe('MIKROVIEW_LINKS_LIVE on', () => {
  it('a sweep row offers "lookback in mikroview"', () => {
    const { container } = render(Events, { canaries, visitors: [sweep], trace, range: '24h' })
    expect(container.textContent).toContain('lookback in mikroview')
  })

  it('"which device?" and "clear with a note" stay gone even then', () => {
    const { container } = render(Events, { canaries, visitors: [{ ...sweep, kind: 'inside' }, { ...sweep, kind: 'touch', source_ip: '203.0.113.10' }], trace, range: '24h' })
    expect(container.textContent).not.toContain('which device?')
    expect(container.textContent).not.toContain('clear with a note')
  })
})
