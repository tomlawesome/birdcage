// #168 S1: the band is drawn at the container's width, and "now" stays at
// its right edge, in view. buildBandModel already takes the width; these
// pin what it must do for every width from a 1280 window down to a narrow
// column, on the busiest fixtures.
import { render } from '@testing-library/svelte'
import { afterEach, describe, expect, it, vi } from 'vitest'
import nightFixture from '../../dev/fixtures/night.json'
import quietFixture from '../../dev/fixtures/quiet.json'
import silentFixture from '../../dev/fixtures/silent.json'
import type { TraceResponse } from '../types'
import Band from './Band.svelte'
import { buildBandModel } from './model'

const FIXTURES: Array<[string, TraceResponse]> = [
  ['quiet', quietFixture.trace as unknown as TraceResponse],
  ['silent', silentFixture.trace as unknown as TraceResponse],
  ['night', nightFixture.trace as unknown as TraceResponse],
]
// 1200 is a 1280 window less the page's side padding; 1000 and 760 are narrower windows.
const WIDTHS = [760, 1000, 1200, 1280, 1440, 1600]

describe('buildBandModel at the container width (#168 S1)', () => {
  for (const [scene, trace] of FIXTURES) {
    for (const w of WIDTHS) {
      it(`${scene} @${w}: the axis, the lines and "now" end inside the container`, () => {
        const m = buildBandModel(trace, w)
        expect(m.x0).toBeLessThan(m.x1)
        expect(m.x1).toBeLessThanOrEqual(w)
        expect(m.now.x).toBeLessThanOrEqual(w)
        expect(m.now.x).toBeGreaterThan(m.x1 - 40)
        expect(m.brink.x).toBeLessThanOrEqual(w)
        for (const line of m.lines) expect(line.xTo).toBeLessThanOrEqual(w)
        for (const t of m.axisTicks) expect(t.x).toBeLessThanOrEqual(w)
      })

      it(`${scene} @${w}: every label box stays inside the container`, () => {
        const m = buildBandModel(trace, w)
        for (const l of m.labels) {
          expect(l.box.xFrom).toBeGreaterThanOrEqual(0)
          expect(l.box.xTo).toBeLessThanOrEqual(w)
        }
      })
    }
  }

  it('1600 is today: right edge 80 in from the container, left edge at 190', () => {
    const m = buildBandModel(FIXTURES[2][1], 1600)
    expect(m.x0).toBe(190)
    expect(m.x1).toBe(1520)
  })
})

describe('Band draws itself at the width it is given (#168 S1)', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('the svg is as wide as its container, not the 1600 default', () => {
    class RO {
      constructor(private cb: (e: Array<{ contentRect: { width: number } }>) => void) {}
      observe() {
        this.cb([{ contentRect: { width: 1100 } }])
      }
      disconnect() {}
    }
    vi.stubGlobal('ResizeObserver', RO)
    const { container } = render(Band, { trace: FIXTURES[2][1] })
    const svg = container.querySelector('svg.band-svg')!
    return vi.waitFor(() => {
      expect(svg.getAttribute('width')).toBe('1100')
      expect(svg.getAttribute('viewBox')!.split(' ')[2]).toBe('1100')
    })
  })
})
