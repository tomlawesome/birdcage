// #49 slice 3: the repeat line on the cage page (rules R6 to R13 of the
// specification), written from the specification and the round-25 mock-up
// (shared-repeat-line.html) alone. Fixtures use the drawing's data:
// 203.0.113.250 knocked on ssh at canary-lan 1,500 times, 22:03:31 to 22:04:29.
import { cleanup, fireEvent, render } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import Events from './Events.svelte'
import type { Canary, TraceHit, TraceResponse, Visitor } from './lib/types'

const IP = '203.0.113.250'
const NOW = '2026-09-12T22:20:00Z'
const canaries = [
  { id: 'canary-lan', name: 'canary-lan', lane: 'lan', ports: 'ssh 22 · http 80', status: 'ok', last_heartbeat_at: '2026-09-12T22:19:00Z', hits: 0 },
] as Canary[]

const iso = (h: number, m: number, s: number) => new Date(Date.UTC(2026, 8, 12, h, m, s)).toISOString().replace('.000Z', 'Z')

function hit(at: string, tried: string, over: Partial<TraceHit> = {}): TraceHit {
  return { at, visitor: IP, kind: 'repeat', service: 'ssh', tried, client: '', ...over } as TraceHit
}
/** The four older kept lines of a burst: 22:03:28 to 22:03:31, tried try-1..try-4. */
const olderFour = (): TraceHit[] => [1, 2, 3, 4].map((i) => hit(iso(22, 3, 27 + i), `try-${i}`))
/** The fold row: the fifth stored row, repeats 1496, last arrival 22:04:29. */
const fold = (repeats = 1496): TraceHit => hit(iso(22, 3, 32), 'try-5', { repeats, last_received_at: iso(22, 4, 29) } as Partial<TraceHit>)

function traceWith(hits: TraceHit[]): TraceResponse {
  return {
    now: NOW,
    range: '14d',
    last_hit: null,
    canaries: [{ id: 'canary-lan', lane: 'lan', status: 'ok', last_heartbeat_at: iso(22, 19, 0), beats: [], hits }],
  } as unknown as TraceResponse
}

function burstVisitor(over: Partial<Visitor> = {}, hits = 1500): Visitor {
  return {
    source_ip: IP,
    first_at: iso(22, 3, 28),
    last_at: iso(22, 4, 29),
    hits,
    canaries: [{ id: 'canary-lan', hits }],
    services: ['ssh'],
    tried: ['login root / •••'],
    clients: [],
    latest_client: '',
    still_arriving: false,
    kind: 'repeat',
    burst: { hits, canary: 'canary-lan', service: 'ssh', until: iso(22, 4, 29) },
    ...over,
  } as Visitor
}
const ordinary = (over: Partial<Visitor> = {}): Visitor => {
  const { burst: _b, ...rest } = burstVisitor({ kind: 'sweep', source_ip: '192.0.2.23', hits: 2 }, 2)
  return { ...rest, last_at: iso(19, 11, 22), first_at: iso(19, 11, 4), ...over } as Visitor
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const squash = (s: string | null | undefined) => (s ?? '').replace(/\s+/g, ' ').trim()
function mount(visitors: Visitor[], hits: TraceHit[]) {
  return render(Events, { canaries, visitors, trace: traceWith(hits), range: '14d' })
}
const rowOf = (c: HTMLElement, ip: string) => [...c.querySelectorAll<HTMLElement>('.row')].find((r) => r.textContent?.includes(ip))!
const rawBtn = (row: HTMLElement) => [...row.querySelectorAll<HTMLElement>('button')].find((b) => /^raw lines/.test(b.textContent?.trim() ?? ''))!
async function openRaw(c: HTMLElement, ip = IP) {
  await fireEvent.click(rawBtn(rowOf(c, ip)))
  const raw = c.querySelector('.raw') as HTMLElement
  const kids = [...raw.children].map((k) => squash(k.textContent))
  return { raw, kids, text: squash(raw.textContent), lines: [...raw.querySelectorAll('.l')].map((l) => squash(l.textContent)) }
}
const pureBurst = () => [...olderFour(), fold()]
const FOLD_LINE = 'and 1,495 more like it, until 22:04:29. Their payloads were not kept.'
const COUNT_PURE = '1,500 hits · the first five of the burst, whole · what the canary logged, verbatim'

describe('R6: the mark', () => {
  it('a burst visitor carries "×1,500 in 60 s", directly before its raw lines button', () => {
    const { container } = mount([burstVisitor()], pureBurst())
    const acts = rowOf(container, IP).querySelector('.acts') as HTMLElement
    const kids = [...acts.children]
    const btn = rawBtn(rowOf(container, IP))
    const mark = kids[kids.indexOf(btn) - 1] as HTMLElement
    expect(squash(mark.textContent)).toBe('×1,500 in 60 s')
    expect(mark.classList.contains('pill')).toBe(true)
    expect(mark.classList.contains('quiet')).toBe(true)
  })

  it('a visitor without a burst gets no mark', () => {
    const { container } = mount([ordinary(), burstVisitor({ kind: 'repeat', burst: undefined, hits: 40 }, 40)], [])
    expect(container.textContent).not.toMatch(/in 60 s/)
  })

  it('inside and sweep rows with a burst keep their sentence and gain the mark', () => {
    for (const kind of ['inside', 'sweep'] as const) {
      const { container } = mount([burstVisitor({ kind, tried: ['/admin'], services: ['http'] })], pureBurst())
      const row = rowOf(container, IP)
      expect(squash(row.textContent)).toContain('×1,500 in 60 s')
      expect(squash(row.textContent)).not.toMatch(/times in one minute/)
      cleanup()
    }
  })
})

describe('R9: thousands are grouped with a comma whatever the browser language', () => {
  beforeEach(() => {
    // A browser whose language groups with dots: a build that leans on the
    // locale (toLocaleString, Intl.NumberFormat) draws 1.500 and fails.
    const dots = (n: number) => String(n).replace(/\B(?=(\d{3})+(?!\d))/g, '.')
    vi.spyOn(Number.prototype, 'toLocaleString').mockImplementation(function (this: number) {
      return dots(this)
    })
    vi.stubGlobal('navigator', { ...navigator, language: 'de-DE', languages: ['de-DE'] })
    const Real = Intl.NumberFormat
    vi.stubGlobal('Intl', {
      ...Intl,
      NumberFormat: class extends Real {
        format = (n: number | bigint) => dots(Number(n))
      },
    })
  })

  it('1,500 in the mark, the sentence, the fold sentence, the count line and the caption', async () => {
    const { container } = mount([burstVisitor()], pureBurst())
    const row = squash(rowOf(container, IP).textContent)
    expect(row).toContain('×1,500 in 60 s')
    expect(row).toContain('tried ssh on canary-lan 1,500 times in one minute.')
    expect(row).toContain('1,500× · 1 of 1')
    const { text } = await openRaw(container)
    expect(text).toContain(FOLD_LINE)
    expect(text).toContain(COUNT_PURE)
    expect(text).not.toMatch(/1\.\d{3}/)
  })

  it('no comma below 1,000, a comma from 1,000', async () => {
    for (const [hits, shown, more] of [
      [999, '999', '994'],
      [1000, '1,000', '995'],
      [120, '120', '115'],
    ] as const) {
      const f = fold(hits - 4)
      const { container } = mount([burstVisitor({}, hits)], [...olderFour(), f])
      const row = squash(rowOf(container, IP).textContent)
      expect(row).toContain(`×${shown} in 60 s`)
      expect(row).toContain(`${shown} times in one minute`)
      const { text } = await openRaw(container)
      expect(text).toContain(`and ${more} more like it, until 22:04:29.`)
      expect(text).toContain(`${shown} hits · the first five of the burst`)
      cleanup()
    }
  })
})

describe('R8: the time caption and the blocked pill', () => {
  it('"1 min burst" under the clock when the burst is the newest thing', () => {
    const { container } = mount([burstVisitor()], pureBurst())
    expect(squash(rowOf(container, IP).querySelector('.t')!.textContent)).toBe('22:04:291 min burst')
    expect(rowOf(container, IP).querySelector('.t small')!.textContent).toBe('1 min burst')
  })

  it('the ordinary "N m ago" when something newer than the burst arrived', () => {
    const v = burstVisitor({ last_at: iso(22, 14, 59) })
    const { container } = mount([v], pureBurst())
    expect(rowOf(container, IP).querySelector('.t small')!.textContent).toBe('5 m ago')
  })

  it('an older day keeps the day label', () => {
    const until = '2026-09-10T03:18:40Z'
    const v = burstVisitor({ last_at: until, first_at: '2026-09-10T03:17:41Z', burst: { hits: 1500, canary: 'canary-lan', service: 'ssh', until } })
    const { container } = mount([v], pureBurst())
    const t = rowOf(container, IP).querySelector('.t')!
    expect(t.childNodes[0].textContent).toBe('2 days ago')
    expect(t.querySelector('small')!.textContent).toBe('03:18:40')
  })

  it('no "already blocked" on a burst row; still there on a repeat row without one', () => {
    const plain = burstVisitor({ source_ip: '198.51.100.7', burst: undefined, hits: 40, last_at: iso(21, 0, 0) }, 40)
    const { container } = mount([burstVisitor(), plain], pureBurst())
    expect(rowOf(container, IP).textContent).not.toMatch(/already blocked/)
    expect(rowOf(container, '198.51.100.7').textContent).toMatch(/already blocked/)
  })
})

describe('R10: a burst is a block', () => {
  it('a pure burst draws five lines oldest first, then the fold sentence', async () => {
    const { container } = mount([burstVisitor()], pureBurst())
    const { lines, kids } = await openRaw(container)
    expect(lines).toHaveLength(5)
    expect(lines.map((l) => /try-\d/.exec(l)![0])).toEqual(['try-1', 'try-2', 'try-3', 'try-4', 'try-5'])
    expect(lines[0]).toContain('22:03:28')
    expect(kids[5]).toBe(FOLD_LINE)
    expect(kids[6]).toBe(COUNT_PURE)
  })

  it('the clock of the fold sentence is the lines\' clock (UTC)', async () => {
    const { container } = mount([burstVisitor()], pureBurst())
    const { text } = await openRaw(container)
    expect(text).toContain('until 22:04:29.')
  })

  it('a mixed panel keeps newest-first order, the block where its fold row sits, other lines outside it', async () => {
    const hits = [
      hit(iso(22, 10, 0), 'newer', { service: 'http' }),
      ...pureBurst(),
      hit(iso(21, 0, 0), 'older'),
      hit(iso(22, 3, 50), 'other', { service: 'http' }),
    ]
    const { container } = mount([burstVisitor()], hits)
    const { kids } = await openRaw(container)
    const order = kids.map((k) => (/(newer|other|older|try-\d)/.exec(k) ?? [k.startsWith('and 1,495') ? 'FOLD' : k.slice(0, 12)])[0])
    expect(order.slice(0, 9)).toEqual(['newer', 'other', 'try-1', 'try-2', 'try-3', 'try-4', 'try-5', 'FOLD', 'older'])
    expect(kids[7]).toBe(FOLD_LINE)
  })

  it('a fold row with only two older matching lines in view makes a three-line block', async () => {
    const f = fold()
    const hits = [hit(iso(22, 3, 30), 'try-3'), hit(iso(22, 3, 31), 'try-4'), f]
    const { container } = mount([burstVisitor()], hits)
    const { lines, kids } = await openRaw(container)
    expect(lines).toHaveLength(3)
    expect(kids[3]).toBe(FOLD_LINE)
    expect(lines.map((l) => /try-\d/.exec(l)![0])).toEqual(['try-3', 'try-4', 'try-5'])
  })

  it('a matching line more than 60 s before the fold row is not in the block', async () => {
    const hits = [hit(iso(22, 2, 30), 'stale'), ...pureBurst()]
    const { container } = mount([burstVisitor()], hits)
    const { kids, lines } = await openRaw(container)
    expect(lines.map((l) => /(stale|try-\d)/.exec(l)![0])).toEqual(['try-1', 'try-2', 'try-3', 'try-4', 'try-5', 'stale'])
    expect(kids.indexOf(FOLD_LINE)).toBe(5)
    expect(kids.findIndex((k) => k.includes('stale'))).toBe(6)
  })

  it('a matching line exactly 60 s before the fold row is still in the block', async () => {
    const hits = [hit(iso(22, 2, 32), 'edge'), ...[2, 3, 4].map((i) => hit(iso(22, 3, 27 + i), `try-${i}`)), fold()]
    const { container } = mount([burstVisitor()], hits)
    const { lines } = await openRaw(container)
    expect(lines.map((l) => /(edge|try-\d)/.exec(l)![0])).toEqual(['edge', 'try-2', 'try-3', 'try-4', 'try-5'])
  })

  it('the 20-line cap and "and N earlier in this range" still hold', async () => {
    const ordinaryHits = Array.from({ length: 18 }, (_, i) => hit(iso(10, i, 0), `old-${String(i).padStart(2, '0')}`))
    const { container } = mount([burstVisitor()], [...ordinaryHits, ...pureBurst()])
    const { lines, text, kids } = await openRaw(container)
    expect(lines).toHaveLength(20)
    expect(text).toContain('and 3 earlier in this range')
    expect(text).toContain(FOLD_LINE)
    expect(kids[kids.length - 1]).toMatch(/^20 lines · /)
  })
})

describe('R11: the count line', () => {
  it('one block of five and nothing else: the burst wording', async () => {
    const { container } = mount([burstVisitor()], pureBurst())
    const { kids } = await openRaw(container)
    expect(kids[kids.length - 1]).toBe(COUNT_PURE)
  })

  it('a mixed panel keeps today\'s wording, counting the whole lines drawn', async () => {
    const hits = [...pureBurst(), hit(iso(21, 0, 0), 'older')]
    const { container } = mount([burstVisitor()], hits)
    const { kids } = await openRaw(container)
    expect(kids[kids.length - 1]).toBe("6 lines · this address's hits in the chosen range, newest first · what the canary logged, verbatim")
  })

  it('a three-line block keeps today\'s wording', async () => {
    const hits = [hit(iso(22, 3, 30), 'try-3'), hit(iso(22, 3, 31), 'try-4'), fold()]
    const { container } = mount([burstVisitor()], hits)
    const { kids } = await openRaw(container)
    expect(kids[kids.length - 1]).toBe("3 lines · this address's hits in the chosen range, newest first · what the canary logged, verbatim")
  })
})

describe('R12: nothing below an open burst overlaps it', () => {
  // jsdom has no layout, so this pins the arithmetic the page uses to place
  // the next row (its --top); the rendered clearance is the pixel script's
  // check (scripts/repeat-line-compare.mjs, step c).
  it('the next row starts below the five lines, the fold line and the count line', async () => {
    const { container } = mount([burstVisitor(), ordinary()], [...pureBurst(), hit(iso(19, 11, 22), 'GET /admin', { visitor: '192.0.2.23', service: 'http' })])
    await fireEvent.click(rawBtn(rowOf(container, IP)))
    const top = (el: HTMLElement) => parseFloat(el.style.getPropertyValue('--top'))
    const raw = container.querySelector('.raw') as HTMLElement
    const next = rowOf(container, '192.0.2.23')
    // 21px padding and border, 5 lines of 19, a fold line of at least one
    // line (19), the count line (19 + 4 margin).
    expect(top(next) - top(raw)).toBeGreaterThanOrEqual(21 + 5 * 19 + 19 + 23)
  })
})

describe('R13: an ordinary row does not change', () => {
  it('same lines, same order, today\'s count line, no fold line, no mark', async () => {
    const hits = [
      hit(iso(19, 11, 22), 'GET /admin', { visitor: '192.0.2.23', service: 'http', kind: 'inside' }),
      hit(iso(19, 11, 4), 'GET /', { visitor: '192.0.2.23', service: 'http', kind: 'inside' }),
    ]
    const { container } = mount([ordinary({ kind: 'inside', services: ['http'] })], hits)
    expect(container.textContent).not.toMatch(/in 60 s/)
    const { lines, kids, text } = await openRaw(container, '192.0.2.23')
    expect(lines).toHaveLength(2)
    expect(lines[0]).toContain('GET /admin')
    expect(lines[1]).toContain('GET /')
    expect(text).not.toMatch(/more like it/)
    expect(kids[kids.length - 1]).toBe("2 lines · this address's hits in the chosen range, newest first · what the canary logged, verbatim")
  })
})
