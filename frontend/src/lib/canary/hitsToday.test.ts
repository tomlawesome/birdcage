import { describe, expect, it } from 'vitest'
import { plainText } from '../sentence/types'
import { sceneInput } from './fixtures'
import { canaryCrumb } from './sentence'

// #49 slice 2, F16: "N hits today" adds up each hit's `repeats` (events), not
// the rows. A hit with no `repeats` field counts as 1.
const hit = (at: string, repeats?: number) => ({
  at, visitor: '203.0.113.42', kind: 'sweep', service: 'ssh', tried: 'root / root', client: '', ...(repeats === undefined ? {} : { repeats }),
})

function crumbWith(hits: ReturnType<typeof hit>[]) {
  const input = sceneInput('night')
  const c = input.trace.canaries.find((x) => x.id === 'canary-iot')!
  c.hits = hits as unknown as typeof c.hits
  return plainText(canaryCrumb(input))
}

describe('canary page crumb: hits today counts events', () => {
  it('5 rows whose last has repeats 4 read "8 hits today"', () => {
    const day = '2026-09-12T21:55:0'
    const hits = [0, 1, 2, 3].map((i) => hit(`${day}${i}Z`, 1))
    hits.push(hit(`${day}4Z`, 4))
    expect(crumbWith(hits)).toMatch(/ · 8 hits today$/)
  })

  it('a hit with no repeats field counts as 1', () => {
    const hits = [hit('2026-09-12T21:55:00Z'), hit('2026-09-12T21:55:01Z'), hit('2026-09-12T21:55:02Z', 3)]
    expect(crumbWith(hits)).toMatch(/ · 5 hits today$/)
  })

  it('rows on other days still do not count, however many repeats', () => {
    const hits = [hit('2026-09-11T21:55:00Z', 50), hit('2026-09-12T21:55:00Z', 2)]
    expect(crumbWith(hits)).toMatch(/ · 2 hits today$/)
  })
})
