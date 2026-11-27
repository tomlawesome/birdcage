import { afterEach, describe, expect, it, vi } from 'vitest'
import { CAUGHT_SHARE, clampOffset, DOWN_SHARE, GAP_MIN, GAP_SPAN, makeTrace, pulseGap, seeded, startBars } from './bars'

describe('seeded', () => {
  it('repeats for the same seed', () => {
    const a = seeded(42)
    const b = seeded(42)
    for (let i = 0; i < 50; i++) expect(a()).toBe(b())
  })
  it('differs for another seed', () => {
    const a = Array.from({ length: 10 }, ((r) => () => r())(seeded(1)))
    const b = Array.from({ length: 10 }, ((r) => () => r())(seeded(2)))
    expect(a).not.toEqual(b)
  })
  it('stays in [0, 1) and is not constant', () => {
    const r = seeded(20261115)
    const vals = Array.from({ length: 2000 }, () => r())
    for (const v of vals) {
      expect(v).toBeGreaterThanOrEqual(0)
      expect(v).toBeLessThan(1)
    }
    expect(new Set(vals).size).toBeGreaterThan(1000)
  })
})

describe('makeTrace', () => {
  it.each([0, 5, 20])('every value within ±(3 + reach) for reach %i', (reach) => {
    const t = makeTrace(seeded(7), 400, reach)
    expect(t).toBeInstanceOf(Float32Array)
    expect(t.length).toBe(400)
    for (const v of t) expect(Math.abs(v)).toBeLessThanOrEqual(3 + reach)
  })
  it('at least a third of the values are exactly 0', () => {
    for (const seed of [1, 2, 3, 99]) {
      const t = makeTrace(seeded(seed), 300, 10)
      const zeros = Array.from(t).filter((v) => v === 0).length
      expect(zeros).toBeGreaterThanOrEqual(100)
    }
  })
  it('is not all zeros', () => {
    const t = makeTrace(seeded(5), 300, 10)
    expect(Array.from(t).some((v) => v !== 0)).toBe(true)
  })
  it('the same rnd sequence gives the same trace', () => {
    expect(Array.from(makeTrace(seeded(11), 120, 8))).toEqual(Array.from(makeTrace(seeded(11), 120, 8)))
  })
  it('another sequence gives another trace', () => {
    expect(Array.from(makeTrace(seeded(11), 120, 8))).not.toEqual(Array.from(makeTrace(seeded(12), 120, 8)))
  })
})

describe('clampOffset', () => {
  it('never goes beyond ±62', () => {
    for (const idx of [0, 2, 3, 5]) {
      for (const side of [-1, 1]) {
        expect(clampOffset(500, idx, side)).toBeLessThanOrEqual(62)
        expect(clampOffset(-500, idx, side)).toBeGreaterThanOrEqual(-62)
      }
    }
    expect(clampOffset(500, 1, 1)).toBeLessThanOrEqual(62)
    expect(clampOffset(-500, 1, -1)).toBeGreaterThanOrEqual(-62)
  })
  it('leaves values inside the limits alone', () => {
    expect(clampOffset(10, 0, 1)).toBe(10)
    expect(clampOffset(-10, 0, -1)).toBe(-10)
    expect(clampOffset(-62, 3, 1)).toBe(-62)
  })
  it('barIndex 1 is limited to 36 towards the form', () => {
    // left of the form (side -1): towards the form is positive v
    expect(clampOffset(60, 1, -1)).toBe(36)
    // right of the form (side +1): towards the form is negative v
    expect(clampOffset(-60, 1, 1)).toBe(-36)
  })
  it('barIndex 1 may still move up to 62 away from the form', () => {
    expect(clampOffset(-60, 1, -1)).toBe(-60)
    expect(clampOffset(60, 1, 1)).toBe(60)
    expect(clampOffset(-500, 1, -1)).toBe(-62)
  })
  it('barIndex 1 values within 36 towards the form are unchanged', () => {
    expect(clampOffset(30, 1, -1)).toBe(30)
    expect(clampOffset(-30, 1, 1)).toBe(-30)
  })
  it('barIndex 2 is not limited to 36 towards the form', () => {
    expect(clampOffset(60, 2, -1)).toBe(60)
    expect(clampOffset(-60, 2, 1)).toBe(-60)
  })
})

describe('CAUGHT_SHARE', () => {
  it('is 0.27', () => expect(CAUGHT_SHARE).toBe(0.27))
})

describe('signal timing (issue #261, section 1)', () => {
  it('GAP_MIN is 0.7 and GAP_SPAN is 5.2', () => {
    expect(GAP_MIN).toBe(0.7)
    expect(GAP_SPAN).toBe(5.2)
  })
  it('the shortest wait is 0.7 s and the longest 5.9 s', () => {
    expect(pulseGap(0, 0)).toBe(0.7)
    expect(pulseGap(1, 1)).toBe(5.9)
  })
  it('is GAP_MIN + a * b * GAP_SPAN', () => {
    expect(pulseGap(0.5, 0.5)).toBeCloseTo(GAP_MIN + 0.25 * GAP_SPAN, 10)
    expect(pulseGap(1, 0)).toBeCloseTo(0.7, 10)
    expect(pulseGap(0.2, 0.9)).toBeCloseTo(0.7 + 0.18 * 5.2, 10)
  })
  it('is never under 0.7 for any draws', () => {
    const r = seeded(99)
    for (let i = 0; i < 2000; i++) expect(pulseGap(r(), r())).toBeGreaterThanOrEqual(0.7)
    for (const a of [0, 0.001, 0.5, 0.999]) for (const b of [0, 0.001, 0.5, 0.999]) expect(pulseGap(a, b)).toBeGreaterThanOrEqual(0.7)
  })
  it('averages 2.0 s over a grid of draws', () => {
    const n = 200
    let sum = 0
    for (let i = 0; i < n; i++) for (let j = 0; j < n; j++) sum += pulseGap((i + 0.5) / n, (j + 0.5) / n)
    expect(sum / (n * n)).toBeCloseTo(2.0, 1)
  })
})

describe('DOWN_SHARE', () => {
  it('is 0.3', () => expect(DOWN_SHARE).toBe(0.3))
})

const CONTROLS = ['stop', 'set', 'to', 'growTime', 'ask', 'rest', 'shock'] as const

// Settled-or-not without touching a clock: a promise that is already
// resolved wins this race against a chain of ten microtask hops.
async function resolvesAtOnce(p: Promise<unknown>) {
  let hops: Promise<unknown> = Promise.resolve()
  for (let i = 0; i < 10; i++) hops = hops.then(() => undefined)
  return Promise.race([p.then(() => true), hops.then(() => false)])
}

describe('startBars', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  function motion(reduced: boolean) {
    vi.stubGlobal(
      'matchMedia',
      vi.fn((q: string) => ({ matches: reduced && q.includes('reduce'), media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, onchange: null, dispatchEvent: () => false })),
    )
  }
  const noContext = () => {
    const c = document.createElement('canvas')
    c.getContext = (() => null) as unknown as HTMLCanvasElement['getContext']
    return c
  }

  it('returns the cage: stop, set, to, growTime, ask, rest and shock, each a function', () => {
    motion(true)
    const cage = startBars(document.createElement('canvas'))
    for (const name of CONTROLS) expect(typeof cage[name], name).toBe('function')
    cage.stop()
  })

  it('under reduced motion requests no animation frame', () => {
    motion(true)
    const raf = vi.fn(() => 1)
    vi.stubGlobal('requestAnimationFrame', raf)
    const cage = startBars(document.createElement('canvas'))
    expect(raf).not.toHaveBeenCalled()
    cage.stop()
    expect(raf).not.toHaveBeenCalled()
  })

  it('with frozenAt requests no animation frame even when motion is allowed', () => {
    motion(false)
    const raf = vi.fn(() => 1)
    vi.stubGlobal('requestAnimationFrame', raf)
    const cage = startBars(document.createElement('canvas'), { frozenAt: 3 })
    expect(raf).not.toHaveBeenCalled()
    cage.stop()
  })

  it('with motion allowed and no frozenAt it does animate (neighbouring case)', () => {
    motion(false)
    const raf = vi.fn(() => 1)
    vi.stubGlobal('requestAnimationFrame', raf)
    vi.stubGlobal('cancelAnimationFrame', vi.fn())
    const cage = startBars(document.createElement('canvas'))
    expect(raf).toHaveBeenCalled()
    cage.stop()
  })

  it('to returns a promise', () => {
    motion(true)
    const cage = startBars(document.createElement('canvas'))
    expect(cage.to({ open: 1 }, 700)).toBeInstanceOf(Promise)
    cage.stop()
  })

  it('under reduced motion to resolves at once, with no timer or frame advanced', async () => {
    motion(true)
    vi.useFakeTimers()
    vi.stubGlobal('requestAnimationFrame', vi.fn(() => 1))
    const cage = startBars(document.createElement('canvas'))
    expect(await resolvesAtOnce(cage.to({ open: 1, glow: 1 }, 700))).toBe(true)
    expect(await resolvesAtOnce(cage.to({ grow: 1 }, cage.growTime(), undefined, 200))).toBe(true)
    cage.stop()
  })

  it('a frozen moment is still too: to resolves at once', async () => {
    motion(false)
    vi.useFakeTimers()
    vi.stubGlobal('requestAnimationFrame', vi.fn(() => 1))
    const cage = startBars(document.createElement('canvas'), { frozenAt: 3 })
    expect(await resolvesAtOnce(cage.to({ open: 1 }, 700))).toBe(true)
    cage.stop()
  })

  it('growTime is a number of milliseconds', () => {
    motion(true)
    const cage = startBars(document.createElement('canvas'))
    expect(typeof cage.growTime()).toBe('number')
    expect(cage.growTime()).toBeGreaterThan(0)
    cage.stop()
  })

  it('a canvas with no 2D context still returns the cage; nothing throws and to resolves at once', async () => {
    for (const reduced of [true, false]) {
      motion(reduced)
      vi.stubGlobal('requestAnimationFrame', vi.fn(() => 1))
      vi.stubGlobal('cancelAnimationFrame', vi.fn())
      const cage = startBars(noContext())
      for (const name of CONTROLS) expect(typeof cage[name], name).toBe('function')
      expect(() => {
        cage.set({ open: 0.5, mid: 0.5, side: 0.5, glow: 0.5, grow: 0.5, bead: 0.5 })
        cage.ask(120)
        cage.rest()
        cage.ask(120)
        cage.shock()
        cage.growTime()
      }).not.toThrow()
      expect(await resolvesAtOnce(cage.to({ open: 1 }, 700))).toBe(true)
      expect(() => cage.stop()).not.toThrow()
    }
  })

  it('every control can be called under reduced motion without throwing', () => {
    motion(true)
    const cage = startBars(document.createElement('canvas'))
    expect(() => {
      cage.set({ open: 1, grow: 0 })
      cage.ask(100)
      cage.rest()
      cage.shock()
      cage.stop()
    }).not.toThrow()
  })

  it('after stop() no further animation frame is requested, even for a frame already queued', () => {
    motion(false)
    let frames: FrameRequestCallback[] = []
    let requested = 0
    vi.stubGlobal('requestAnimationFrame', (f: FrameRequestCallback) => (frames.push(f), ++requested))
    vi.stubGlobal('cancelAnimationFrame', vi.fn())
    const cage = startBars(document.createElement('canvas'))
    const first = frames.pop()!
    first(performance.now() + 50)
    expect(requested).toBeGreaterThan(1)
    const queued = frames.pop()!
    cage.stop()
    const before = requested
    queued(performance.now() + 100)
    expect(requested).toBe(before)
  })
})
