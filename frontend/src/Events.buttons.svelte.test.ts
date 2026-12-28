// #168 S4 "Buttons": only buttons that work. Written from the spec alone.
// Raw-line data: the Visitor type carries no per-hit lines, so the lines are
// the TraceResponse hits (trace.canaries[].hits) whose `visitor` is the row's
// source_ip: time (at), service, what (tried), from (the canary's id).
import { cleanup, fireEvent, render } from '@testing-library/svelte'
import { afterEach, describe, expect, it } from 'vitest'
import Events from './Events.svelte'
import type { Canary, TraceResponse, Visitor } from './lib/types'

const canaries: Canary[] = [
  { id: 'canary-lan', name: 'canary-lan', lane: 'lan', ports: 'ssh 22', status: 'ok', last_heartbeat_at: '2026-09-12T22:00:00Z', hits: 3 },
] as Canary[]

const trace: TraceResponse = {
  now: '2026-09-12T22:04:00Z',
  range: '24h',
  last_hit: null,
  canaries: [
    {
      id: 'canary-lan',
      name: 'canary-lan',
      lane: 'lan',
      status: 'ok',
      last_heartbeat_at: '2026-09-12T22:00:00Z',
      beats: [],
      hits: [
        { at: '2026-09-12T21:58:31Z', visitor: '203.0.113.9', kind: 'sweep', service: 'ssh', tried: 'root / hunter2', client: '', repeats: 1 },
        { at: '2026-09-12T21:56:12Z', visitor: '203.0.113.9', kind: 'sweep', service: 'mysql', tried: 'admin / letmein', client: '', repeats: 1 },
        { at: '2026-09-12T21:50:00Z', visitor: '198.51.100.77', kind: 'touch', service: 'ftp', tried: 'anonymous / x@y', client: '', repeats: 1 },
      ],
    },
  ],
}

function visitor(overrides: Partial<Visitor> & { kind: Visitor['kind'] }): Visitor {
  return {
    source_ip: '203.0.113.9',
    first_at: '2026-09-12T21:55:00Z',
    last_at: '2026-09-12T21:58:31Z',
    hits: 2,
    canaries: [{ id: 'canary-lan', hits: 2 }],
    services: ['ssh', 'mysql'],
    tried: ['root / hunter2'],
    clients: [],
    latest_client: '',
    still_arriving: false,
    ...overrides,
  }
}

const rawBtn = (c: HTMLElement) =>
  [...c.querySelectorAll<HTMLElement>('.row button, .row a, .row .pill')].find((e) => /^raw lines/.test(e.textContent?.trim() ?? ''))

afterEach(cleanup)

describe('"raw lines" expands in place (#168 S4)', () => {
  for (const kind of ['sweep', 'repeat', 'inside', 'touch'] as const) {
    it(`a ${kind} row offers a "raw lines" control`, () => {
      const { container } = render(Events, { canaries, visitors: [visitor({ kind })], trace, range: '24h' })
      expect(rawBtn(container)).toBeTruthy()
    })
  }

  it('the lines are hidden until clicked', () => {
    const { container } = render(Events, { canaries, visitors: [visitor({ kind: 'sweep' })], trace, range: '24h' })
    expect(container.textContent).not.toContain('letmein')
  })

  it('a click shows time, service, what and from for this visitor\'s hits, in the page', async () => {
    const { container } = render(Events, { canaries, visitors: [visitor({ kind: 'sweep' })], trace, range: '24h' })
    await fireEvent.click(rawBtn(container)!)
    const text = container.textContent ?? ''
    for (const s of ['21:58:31', 'ssh', 'root / hunter2', '21:56:12', 'mysql', 'admin / letmein', 'canary-lan']) expect(text).toContain(s)
  })

  it('shows only the clicked visitor\'s hits, not another address\'s', async () => {
    const { container } = render(Events, { canaries, visitors: [visitor({ kind: 'sweep' })], trace, range: '24h' })
    await fireEvent.click(rawBtn(container)!)
    expect(container.textContent).not.toContain('anonymous / x@y')
  })

  it('opens under its own row: after the row\'s address, before the next row', async () => {
    const other = visitor({ kind: 'touch', source_ip: '198.51.100.77', last_at: '2026-09-12T21:50:00Z', hits: 1 })
    const { container } = render(Events, { canaries, visitors: [visitor({ kind: 'sweep' }), other], trace, range: '24h' })
    await fireEvent.click(rawBtn(container)!)
    const html = container.innerHTML
    const ip1 = html.indexOf('203.0.113.9')
    const lines = html.indexOf('letmein')
    const ip2 = html.indexOf('198.51.100.77')
    expect(ip1).toBeGreaterThan(-1)
    expect(lines).toBeGreaterThan(ip1)
    expect(lines).toBeLessThan(ip2)
  })

  it('a second click collapses it again', async () => {
    const { container } = render(Events, { canaries, visitors: [visitor({ kind: 'sweep' })], trace, range: '24h' })
    await fireEvent.click(rawBtn(container)!)
    expect(container.textContent).toContain('letmein')
    await fireEvent.click(rawBtn(container)!)
    expect(container.textContent).not.toContain('letmein')
  })

  it('expanding one row leaves another row collapsed', async () => {
    const other = visitor({ kind: 'touch', source_ip: '198.51.100.77', last_at: '2026-09-12T21:50:00Z', hits: 1 })
    const { container } = render(Events, { canaries, visitors: [visitor({ kind: 'sweep' }), other], trace, range: '24h' })
    await fireEvent.click(rawBtn(container)!)
    expect(container.textContent).not.toContain('anonymous / x@y')
  })
})

describe('"which device?" and "clear with a note" are not drawn (#168 S4)', () => {
  it.each(['inside', 'touch'] as const)('a %s row draws neither', (kind) => {
    const { container } = render(Events, { canaries, visitors: [visitor({ kind })], trace, range: '24h' })
    const t = container.textContent ?? ''
    expect(t).not.toContain('which device?')
    expect(t).not.toContain('clear with a note')
  })
})
