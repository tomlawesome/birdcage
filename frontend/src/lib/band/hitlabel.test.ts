// Issue #336: the hit label on the activity band, and on a canary's own
// line, names the canary by its name, never by its 32-hex id.
//
// Assumed signature: the trace API's per-canary entry carries the canary's
// name, so `TraceCanary` gains `name: string` (the band reads canary.name).
import { describe, expect, it } from 'vitest'
import { sceneInput } from '../canary/fixtures'
import { traceOf } from '../canary/model'
import type { TraceResponse } from '../types'
import { buildBandModel } from './model'
import { buildLine2 } from './format'
import { buildCanaryLineModel } from './single'

const ID = '8439fe0ae3e29b509d3fe98aa58326ed'
const NAME = 'office-nas'
const hit = {
  at: '2026-09-12T22:00:00Z',
  visitor: '192.0.2.10',
  kind: 'repeat',
  service: 'ssh',
  tried: 'root / hunter2',
  client: '',
}

describe('hit label names the canary (issue #336)', () => {
  it('buildLine2 prints whatever name it is given, with the service port (guard)', () => {
    const l2 = buildLine2('192.0.2.10', NAME, 'ssh', new Date('2026-09-12T22:00:00Z'), new Date('2026-09-12T22:04:31Z'))
    expect(l2.startsWith('192.0.2.10 → office-nas :22 · ')).toBe(true)
  })

  it('the band labels a hit on a canary whose id and name differ by the name', () => {
    const trace = {
      now: '2026-09-12T22:04:31Z',
      range: '14d',
      canaries: [
        { id: ID, name: NAME, lane: 'lan', status: 'ok', last_heartbeat_at: '2026-09-12T22:04:22Z', beats: [], hits: [hit] },
      ],
    } as unknown as TraceResponse
    const model = buildBandModel(trace, 1600)
    const labelled = model.labels.filter((l) => l.l2 !== '')
    expect(labelled).toHaveLength(1)
    expect(labelled[0].l2.startsWith(`192.0.2.10 → ${NAME} :22 · `)).toBe(true)
    expect(labelled[0].l2).not.toContain(ID)
  })

  it("a canary's own line labels the hit by the name too", () => {
    const input = sceneInput('night')
    const trace = { ...traceOf(input), id: ID, name: NAME, hits: [hit] }
    const m = buildCanaryLineModel(
      {
        canary: { ...input.page.canary, id: ID, name: NAME },
        trace: trace as never,
        now: input.trace.now,
        range: '14d',
        runs: [],
        silences: [],
      },
      1600,
    )
    const labelled = m.labels.filter((l) => l.l2 !== '')
    expect(labelled).toHaveLength(1)
    expect(labelled[0].l2.startsWith(`192.0.2.10 → ${NAME} :22 · `)).toBe(true)
    expect(labelled[0].l2).not.toContain(ID)
  })
})
