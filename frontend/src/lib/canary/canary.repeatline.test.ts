// #49, the addendum after review (R14, R15, R16): how the canary page words a
// repeat visitor whose lines include a fold row (a burst). Written from the
// addendum alone. The base is the night scene; its repeat visitor
// 198.51.100.7 is given its own lines here, on canary-iot's ssh :22.
import { describe, expect, it } from 'vitest'
import { plainText } from '../sentence/types'
import type { TraceHit, Visitor } from '../types'
import { sceneInput } from './fixtures'
import type { CanaryPageInput } from './model'
import { canarySentence } from './sentence'
import { threadRows } from './thread'

const IP = '198.51.100.7'
const CANARY = 'canary-iot'

function hit(at: string, over: Partial<TraceHit> = {}): TraceHit {
  return { at, visitor: IP, kind: 'repeat', service: 'ssh', tried: 'root / x', client: '', ...over } as TraceHit
}

/** Four ordinary lines and the fold row of one burst: 1,500 events, 19:59:28 to 20:00:29. */
function burst(repeats = 1496): TraceHit[] {
  return [
    hit('2026-09-12T19:59:28Z'),
    hit('2026-09-12T19:59:29Z'),
    hit('2026-09-12T19:59:30Z'),
    hit('2026-09-12T19:59:31Z'),
    hit('2026-09-12T19:59:32Z', { repeats, last_received_at: '2026-09-12T20:00:29Z' }),
  ]
}

interface Setup {
  hits: TraceHit[]
  burst?: Visitor['burst']
  stillArriving?: boolean
  service?: string
}

/** The night scene with the repeat visitor's lines replaced. The sweep stops
 * arriving, so the hero's last clause depends on the repeat visitor alone,
 * and the repeat visitor is older than the sweep so the sweep leads. */
function build({ hits, burst: b, stillArriving = false }: Setup): CanaryPageInput {
  const input = sceneInput('night')
  const here = input.trace.canaries.find((c) => c.id === CANARY)!
  here.hits = [...here.hits.filter((h) => h.visitor !== IP), ...hits]
  for (const v of input.visitors) {
    if (v.kind === 'sweep') v.still_arriving = false
    if (v.source_ip === IP) {
      v.still_arriving = stillArriving
      v.last_at = '2026-09-12T20:00:29Z'
      v.hits = hits.reduce((n, h) => n + (h.repeats ?? 1), 0)
      if (b) v.burst = b
      else delete v.burst
    }
  }
  return input
}

const BURST_1500 = { hits: 1500, canary: CANARY, service: 'ssh', until: '2026-09-12T20:00:29Z' }
const detailOf = (input: CanaryPageInput) => {
  const row = threadRows(input).find((r) => r.state === 'repeat visitor')!
  return plainText(row.detail)
}
const subOf = (input: CanaryPageInput) => plainText(canarySentence(input).sub)
const heroOf = (input: CanaryPageInput) => plainText(canarySentence(input).hero)

// Five ordinary lines across midnight, 20 minutes apart: two nights.
const ordinaryLines = () => [
  hit('2026-09-11T23:40:00Z'),
  hit('2026-09-12T00:00:00Z'),
  hit('2026-09-12T00:20:00Z'),
  hit('2026-09-12T00:40:00Z'),
  hit('2026-09-12T01:00:00Z'),
]

describe('R14: the thread line of a repeat visitor', () => {
  it('no fold row: the wording is unchanged and the count is the events (the lines)', () => {
    expect(detailOf(build({ hits: ordinaryLines() }))).toBe(`${IP} knocks on :22 every ~20 min, 5 times in two nights`)
  })

  it('lines that are exactly one burst: "knocked on :22 1,500 times in one minute", no cadence', () => {
    const text = detailOf(build({ hits: burst(), burst: BURST_1500 }))
    expect(text).toBe(`${IP} knocked on :22 1,500 times in one minute`)
    expect(text).not.toContain('every ~')
  })

  it('a burst plus older lines on other nights: the sum of repeats, and the burst as the part', () => {
    const older = [
      hit('2026-09-10T21:00:00Z', { repeats: 46, last_received_at: '2026-09-10T21:00:40Z' }),
      hit('2026-09-11T21:00:00Z'),
      hit('2026-09-11T21:20:00Z'),
    ]
    const text = detailOf(build({ hits: [...older, ...burst()], burst: BURST_1500 }))
    // T = 46 + 1 + 1 + 1500 = 1548; the largest burst is 1500 (1496 + 4); three nights.
    expect(text).toBe(`${IP} knocks on :22, 1,548 times in three nights, 1,500 of them in one minute`)
    expect(text).not.toContain('every ~')
  })

  it('with no port the "on :<port>" part is left out', () => {
    const lines = burst().map((h) => ({ ...h, service: 'gopher' }))
    const text = detailOf(build({ hits: lines, burst: { ...BURST_1500, service: 'gopher' } }))
    expect(text).not.toContain(' on :')
    expect(text).toBe(`${IP} knocked 1,500 times in one minute`)
  })

  it('the row\'s state, dot and key are unchanged', () => {
    const row = threadRows(build({ hits: burst(), burst: BURST_1500 })).find((r) => r.state === 'repeat visitor')!
    expect(row.dot).toBe('fault')
    expect(row.key).toBe(`visitor:${IP}:repeat`)
  })
})

describe('R15: the "Underneath it" clause', () => {
  it('no fold row: unchanged', () => {
    expect(subOf(sceneInput('night'))).toContain(`Underneath it, ${IP} has knocked on :445 every twenty minutes for six nights. `)
  })

  it('lines that are exactly one burst', () => {
    const sub = subOf(build({ hits: burst(), burst: BURST_1500 }))
    expect(sub).toContain(`Underneath it, ${IP} knocked on :22 1,500 times in one minute. Nothing here blocks`)
  })

  it('a burst among other lines on one night: no night clause', () => {
    const sub = subOf(build({ hits: [hit('2026-09-12T19:00:00Z'), ...burst()], burst: BURST_1500 }))
    expect(sub).toContain(`Underneath it, ${IP} has knocked on :22 1,501 times, 1,500 of them in one minute. Nothing here blocks`)
  })

  it('a burst among lines on several nights: "for three nights" after the first count', () => {
    const older = [
      hit('2026-09-10T21:00:00Z', { repeats: 46, last_received_at: '2026-09-10T21:00:40Z' }),
      hit('2026-09-11T21:00:00Z'),
      hit('2026-09-11T21:20:00Z'),
    ]
    const sub = subOf(build({ hits: [...older, ...burst()], burst: BURST_1500 }))
    expect(sub).toContain(`Underneath it, ${IP} has knocked on :22 1,548 times for three nights, 1,500 of them in one minute. Nothing here blocks`)
    expect(sub).not.toContain('every ')
  })
})

describe('R16: "and is still being knocked on"', () => {
  const STILL = 'still being knocked on'

  it('a pure burst that has stopped arriving does not say it', () => {
    const hero = heroOf(build({ hits: burst(), burst: BURST_1500, stillArriving: false }))
    expect(hero).not.toContain(STILL)
    expect(hero.endsWith('.')).toBe(true)
  })

  it('a pure burst still arriving says it', () => {
    expect(heroOf(build({ hits: burst(), burst: BURST_1500, stillArriving: true }))).toContain(STILL)
  })

  it('an ordinary repeat visitor (no fold row) still says it, as today', () => {
    expect(heroOf(build({ hits: ordinaryLines(), stillArriving: false }))).toContain(STILL)
  })

  it('a burst among other lines is another repeat visitor: unchanged', () => {
    const hero = heroOf(build({ hits: [hit('2026-09-12T19:00:00Z'), ...burst()], burst: BURST_1500, stillArriving: false }))
    expect(hero).toContain(STILL)
  })
})
