// Drawing, with a recording stand-in for the 2D context (jsdom has
// none): a frozen moment draws the same strokes every time, the amber
// posts are drawn, caught pulses are cut red, parting the halves moves the
// bars apart, and stopping cancels the next frame. Reduced motion draws no
// shock.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { startBars } from './bars'

type Call = [string, ...unknown[]]

function fakeContext() {
  const calls: Call[] = []
  const gradient = () => ({ addColorStop: (...a: unknown[]) => calls.push(['stop', ...a]) })
  const ctx = new Proxy({} as Record<string, unknown>, {
    get(target, key: string) {
      if (key === 'createLinearGradient') return (...a: unknown[]) => (calls.push(['gradient', ...a]), gradient())
      if (key in target) return target[key]
      return (...a: unknown[]) => calls.push([key, ...a])
    },
    set(target, key: string, value) {
      target[key] = value
      calls.push(['set ' + key, value])
      return true
    },
  })
  return { ctx, calls }
}

function canvasWith(ctx: unknown) {
  const c = document.createElement('canvas')
  c.getContext = (() => ctx) as unknown as HTMLCanvasElement['getContext']
  return c
}

function motion(reduced: boolean) {
  vi.stubGlobal('matchMedia', (q: string) => ({ matches: reduced && q.includes('reduce'), media: q }))
}

describe('startBars drawing', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('a frozen moment draws the same frame each time, with posts and caught pulses', () => {
    motion(false)
    vi.stubGlobal('requestAnimationFrame', () => 1)
    const a = fakeContext()
    const b = fakeContext()
    startBars(canvasWith(a.ctx), { frozenAt: 24 }).stop()
    startBars(canvasWith(b.ctx), { frozenAt: 24 }).stop()
    expect(a.calls.length).toBeGreaterThan(100)
    expect(JSON.stringify(a.calls)).toBe(JSON.stringify(b.calls))
    expect(a.calls).toContainEqual(['set strokeStyle', '#e8b05a'])
    // something is caught by 24 s at the mock-up's seed and sparse gaps, at
    // jsdom's 1024 x 768 (nothing is at 14 s): the red beat
    expect(a.calls.some((c) => c[0] === 'set shadowColor' && String(c[1]).startsWith('rgba(236,72,80'))).toBe(true)
  })

  it('the old opening option no longer parts the halves', () => {
    motion(true)
    const shut = fakeContext()
    const opts = fakeContext()
    startBars(canvasWith(shut.ctx)).stop()
    startBars(canvasWith(opts.ctx), { opening: () => true } as never).stop()
    const xs = (calls: Call[]) => calls.filter((c) => c[0] === 'moveTo').map((c) => c[1] as number)
    expect(xs(opts.calls)[0]).toBeCloseTo(xs(shut.calls)[0])
  })

  it('shock() under reduced motion draws nothing more and does not throw', () => {
    motion(true)
    const { ctx, calls } = fakeContext()
    const cage = startBars(canvasWith(ctx))
    const drawn = calls.length
    expect(() => cage.shock()).not.toThrow()
    expect(calls.length).toBe(drawn)
    cage.stop()
  })

  it('shock() on a frozen frame draws nothing more either', () => {
    motion(false)
    vi.stubGlobal('requestAnimationFrame', () => 1)
    const { ctx, calls } = fakeContext()
    const cage = startBars(canvasWith(ctx), { frozenAt: 5 })
    const drawn = calls.length
    expect(() => cage.shock()).not.toThrow()
    expect(calls.length).toBe(drawn)
    cage.stop()
  })

  it('set({ open: 1 }) moves the two halves apart: the left post goes left', () => {
    motion(false)
    const frames: FrameRequestCallback[] = []
    vi.stubGlobal('requestAnimationFrame', (f: FrameRequestCallback) => (frames.push(f), frames.length))
    vi.stubGlobal('cancelAnimationFrame', vi.fn())
    const { ctx, calls } = fakeContext()
    const cage = startBars(canvasWith(ctx))
    const frame = (t: number) => {
      calls.length = 0
      frames.pop()!(t)
    }
    const firstMove = () => calls.find((c) => c[0] === 'moveTo')![1] as number
    frame(performance.now() + 50)
    const shutLeft = firstMove()
    cage.set({ open: 1 })
    frame(performance.now() + 100)
    // the amber post on the left is the first bar drawn
    expect(firstMove()).toBeLessThan(shutLeft - 1)
    cage.stop()
  })

  it('animates frame by frame, and set() takes effect in the next frame', () => {
    motion(false)
    let frames: FrameRequestCallback[] = []
    let requested = 0
    vi.stubGlobal('requestAnimationFrame', (f: FrameRequestCallback) => (frames.push(f), ++requested))
    const cancel = vi.fn()
    vi.stubGlobal('cancelAnimationFrame', cancel)
    const { ctx, calls } = fakeContext()
    const cage = startBars(canvasWith(ctx))
    const run = (n: number, from: number) => {
      for (let i = 0; i < n; i++) {
        const f = frames.pop()!
        frames = []
        f(from + i * 50)
      }
    }
    run(200, performance.now() + 50)
    cage.set({ open: 1 })
    calls.length = 0
    run(20, performance.now() + 20000)
    expect(calls.some((c) => c[0] === 'moveTo')).toBe(true)
    // Stopping cancels the frame last requested, and a frame the browser
    // runs anyway draws nothing and asks for no more.
    expect(frames.length).toBe(1)
    const pending = frames[0]
    cage.stop()
    expect(cancel).toHaveBeenCalledWith(requested)
    calls.length = 0
    frames = []
    const before = requested
    pending(performance.now() + 40000)
    expect(calls).toEqual([])
    expect(requested).toBe(before)
  })

  it('a canvas whose context cannot be had draws nothing and still stops', () => {
    motion(true)
    const c = document.createElement('canvas')
    c.getContext = (() => {
      throw new Error('no context')
    }) as unknown as HTMLCanvasElement['getContext']
    const cage = startBars(c)
    expect(typeof cage.stop).toBe('function')
    cage.stop()
  })
})
