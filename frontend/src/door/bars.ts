// The bars behind the door (ADR-0017 decisions 2 to 4, 6, 8, 9 and 10),
// ported from docs/design/concepts/round-20/bars.js with its numbers, its
// drawing and the order of its random draws unchanged, so a frozen moment
// here is the mock-up's at the same `?t=` with `?pulses=sparse`.
// Restructured only as far as the specification's exports need: the
// seeded generator, the trace, the offset clamp, the gap between signals
// and the shares are their own exports; startBars() is the rest of the
// file and returns the cage the mock-up keeps on `window.cage`.
//
// Left out as mock-up furniture: `?speed=slow` (K is always 1),
// `?motion=today`, `?hold=`, the pulse densities other than sparse and
// the body data attributes the mock-up writes for its camera. Its `?t=`
// is opts.frozenAt. Every signal is drawn from a timer, never from data
// (decision 6).

/** The share of pulses that are caught: stopped part-way, cut, beating red. */
export const CAUGHT_SHARE = 0.27
/** The share of signals that start at the top and run down. */
export const DOWN_SHARE = 0.3
/** Seconds between one signal setting off and the next: at least GAP_MIN,
 * and up to GAP_SPAN more (the mock-up's `?pulses=sparse`). */
export const GAP_MIN = 0.7
export const GAP_SPAN = 5.2

/** The wait, in seconds, before the next signal, from two draws a and b. */
export function pulseGap(a: number, b: number): number {
  return GAP_MIN + a * b * GAP_SPAN
}

/** A deterministic generator in [0, 1) (mulberry32, as the mock-up). */
export function seeded(seed: number): () => number {
  let s = seed
  return () => {
    s |= 0
    s = (s + 0x6d2b79f5) | 0
    let t = Math.imul(s ^ (s >>> 15), 1 | s)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

// The trace a pulse leaves: sharp, like activity on a line chart, and
// unruly. Spikes are mostly small with a few long ones that reach across
// the neighbouring bars; the trace flickers while it lasts. The two bars
// either side pick up a weaker trace of their own, so a pulse disturbs
// its neighbourhood, not one line.
const DY = 3
const REACH = 62
const NEAR = [1, 0.34, 0.13]
const LAG = 26

/** The sharp trace, `length` steps of DY pixels, every value within
 * ±(3 + reach). */
export function makeTrace(rnd: () => number, length: number, reach: number): Float32Array {
  const a = new Float32Array(length)
  let burst = 0,
    sign = 1,
    hold = 0
  for (let i = 0; i < length; i++) {
    if (burst <= 0 && rnd() < 0.07) burst = 3 + Math.floor(rnd() * rnd() * 26)
    if (burst > 0) {
      burst--
      if (hold > 0) {
        hold--
        a[i] = a[i - 1] || 0
        continue
      }
      sign = rnd() < 0.72 ? -sign : sign
      a[i] = sign * (3 + Math.pow(rnd(), 3.2) * reach)
      if (rnd() < 0.22) a[i] = 0
      if (rnd() < 0.18) hold = 1 + Math.floor(rnd() * 3)
    } else a[i] = rnd() < 0.1 ? (rnd() - 0.5) * 5 : 0
  }
  return a
}

/** A bar's sideways offset, never beyond ±REACH; the bar next to an
 * amber post (barIndex 1) never more than 36 towards the form, so
 * nothing crosses the posts into the form. side is -1 left of the form,
 * +1 right. */
export function clampOffset(v: number, barIndex: number, side: number): number {
  v = Math.max(-REACH, Math.min(REACH, v))
  if (barIndex === 1 && v * side < 0) v = Math.max(-36, Math.min(36, v))
  return v
}

/** The stage, each value 0 to 1: how far the halves have parted (open),
 * the dark between the posts (mid) and behind the bars (side), the
 * posts' extra light (glow), how far the bars have risen (grow), and how
 * strongly the beads show (bead). */
export interface Stage {
  open: number
  mid: number
  side: number
  glow: number
  grow: number
  bead: number
}
export type Ease = 'lin' | 'out' | 'inout'

/** What startBars returns: the mock-up's `window.cage`. */
export interface Cage {
  /** Stops drawing and lets go of the window. */
  stop(): void
  /** Sets stage values at once. */
  set(values: Partial<Stage>): void
  /** Moves stage values over ms (after delay ms); resolves when they
   * arrive. Still: sets them at once and resolves at once. */
  to(values: Partial<Stage>, ms: number, ease?: Ease, delay?: number): Promise<void>
  /** How long the rise takes, in ms. */
  growTime(): number
  /** Beads climb each post from height y (CSS pixels from the top). */
  ask(y: number): void
  /** No more beads. */
  rest(): void
  /** A refused sign-in: the cage takes a shock (decision 9). Still: nothing. */
  shock(): void
}

export interface BarsOptions {
  /** Seconds: run the simulation this long from the seed and draw one
   * still frame (the mock-up's `?t=`). */
  frozenAt?: number
}

type RGB = number[]
interface Bar {
  id: number
  x: number
  side: number
  n: number
  ph: number
  sp: number
  k: number
  P?: Path2D | null
}
interface Pulse {
  bar: Bar
  col: RGB
  t0: number
  id: number
  tr: Float32Array[]
  stop?: number
  tc?: number
  down?: boolean
}
interface Tween {
  k: keyof Stage
  to: number
  t0: number
  dur: number
  ease: (t: number) => number
  res: () => void
  from?: number
  done?: boolean
}
interface Arc {
  side: number
  n: number
  y: number
  t: number
  life: number
}
interface Ember {
  a: Arc
  dx: number
  vx: number
  vy: number
  t: number
  life: number
}
interface Shock {
  t0: number
  y: number
  far: number
  arcs: Arc[]
  embers: Ember[]
}

const SEED = 20261115
const COL: RGB[] = [
  [57, 135, 229],
  [25, 158, 112],
  [232, 176, 90],
  [215, 106, 158],
]
const RED: RGB = [236, 72, 80],
  AMBER: RGB = [232, 176, 90],
  VOID = '6,8,14'
const GAP = 210,
  STEP = 46,
  PULSE = 130,
  RISE = 2.6
const HOLD = 2.7
const EASE: Record<Ease, (t: number) => number> = {
  lin: (t) => t,
  out: (t) => 1 - (1 - t) ** 3,
  inout: (t) => (t < 0.5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2),
}
const GROW_LAG = 0.03,
  GROW_ONE = 0.55
// Beads: px a second, px long, seconds apart.
const BEAD = 700,
  BEAD_LEN = 90,
  BEAD_EVERY = 0.55
// The shock. FRONT: how fast it spreads, px a second. A bar is thrown
// about hardest as the front passes, then trembles and settles. Red
// arrives with the front and drains back from the far edge to the
// posts, which go last.
const FRONT = 2600,
  HOT: RGB = [255, 226, 214]
// A bar stays this dim after the red has left it, then flickers back on.
const DIM = 0.26

const hsh = (i: number, j: number) => {
  const v = Math.sin(i * 127.1 + j * 311.7) * 43758.5453
  return v - Math.floor(v)
}
const sn = (i: number, j: number) => hsh(i, j) * 2 - 1
const mix = (a: RGB, b: RGB, u: number) => a.map((v, i) => Math.round(v + (b[i] - v) * u))

function reducedMotion(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
}

/** Draws and animates the bars on canvas; returns the cage. */
export function startBars(c: HTMLCanvasElement, opts: BarsOptions = {}): Cage {
  let x: CanvasRenderingContext2D | null = null
  try {
    x = c.getContext('2d')
  } catch {
    x = null
  }
  // No animation frames to ask for (a test DOM) is drawn as still, too.
  const FROZEN = opts.frozenAt ?? null
  const STILL = FROZEN != null || reducedMotion() || typeof requestAnimationFrame !== 'function'
  // Nothing to draw on: the controls do nothing and `to` resolves at once.
  const INERT = STILL || !x
  const rnd = seeded(SEED)
  let W = 0,
    H = 0,
    D = 1,
    bars: Bar[] = [],
    pulses: Pulse[] = [],
    next = 0.6,
    open = 0,
    T = 0

  function size() {
    D = Math.min(devicePixelRatio || 1, 2)
    W = innerWidth
    H = innerHeight
    c.width = W * D
    c.height = H * D
    bars = []
    for (let n = 0; W / 2 - GAP - n * STEP > -2; n++) {
      bars.push({ id: bars.length, x: W / 2 - GAP - n * STEP, side: -1, n, ph: rnd() * 9, sp: 0.05 + rnd() * 0.06, k: Math.floor(rnd() * 4) })
      bars.push({ id: bars.length, x: W / 2 + GAP + n * STEP, side: 1, n, ph: rnd() * 9, sp: 0.05 + rnd() * 0.06, k: Math.floor(rnd() * 4) })
    }
  }
  const farthest = () => Math.max(0, ...bars.map((b) => b.n))

  // ---- the stage ------------------------------------------------------
  // open: 0 shut .. 1 the halves fully apart.  side / mid: how dark the
  // dark is outside / between the posts.  glow: the posts, 0 as drawn .. 1
  // bright.  grow: 0 no bars yet .. 1 all risen.  bead: how strongly beads
  // show. The door lowers grow to raise the bars on arriving.
  const S: Stage = { open: 0, mid: 1, side: 1, glow: 0, grow: 1, bead: 0 }
  let tweens: Tween[] = [],
    beads: { t0: number }[] = [],
    shock: Shock | null = null,
    asking = false,
    beadY = 0,
    nextBead = 0,
    B = 0
  const drop = (k: keyof Stage) => {
    tweens = tweens.filter((t) => t.k !== k || (t.res(), false))
  }
  const growTime = () => (GROW_LAG * farthest() + GROW_ONE) * 1000

  const cage: Cage = {
    stop: () => {},
    set(v) {
      for (const k of Object.keys(v) as (keyof Stage)[]) {
        drop(k)
        S[k] = v[k]!
      }
      if (STILL) draw()
    },
    to(v, ms, ease = 'out', delay = 0) {
      if (INERT) {
        this.set(v)
        return Promise.resolve()
      }
      return Promise.all(
        (Object.keys(v) as (keyof Stage)[]).map(
          (k) =>
            new Promise<void>((res) => {
              drop(k)
              tweens.push({ k, to: v[k]!, t0: performance.now() + delay, dur: ms, ease: EASE[ease], res })
            }),
        ),
      ).then(() => undefined)
    },
    growTime,
    ask(y) {
      if (INERT) return
      asking = true
      beadY = y
      nextBead = B
      this.set({ bead: 1 })
    },
    rest() {
      asking = false
      void this.to({ bead: 0 }, 180)
    },
    // Refused: the cage takes a shock. It starts on the posts at the
    // button's height and runs out through every bar.
    shock() {
      if (INERT) return
      asking = false
      this.set({ bead: 0 })
      const y = beadY || H / 2,
        far = farthest()
      const arcs: Arc[] = [
        { side: -1, n: 0, y: y - 30, t: 0, life: 0.11 },
        { side: 1, n: 0, y: y + 24, t: 0.02, life: 0.11 },
      ]
      for (let i = 0; i < 22; i++) {
        const n = Math.floor(Math.random() ** 1.5 * far),
          ay = Math.max(20, Math.min(H - 20, y + (Math.random() - 0.5) * H * 1.1))
        arcs.push({ side: Math.random() < 0.5 ? -1 : 1, n, y: ay, t: Math.hypot(n * STEP, ay - y) / FRONT + Math.random() * 0.25, life: 0.06 + Math.random() * 0.08 })
      }
      const embers: Ember[] = [] // each spark throws a few embers that fall and go out
      for (const a of arcs)
        for (let k = 0; k < 4; k++)
          embers.push({ a, dx: (Math.random() - 0.5) * STEP, vx: (Math.random() - 0.5) * 170, vy: -40 - Math.random() * 170, t: a.t + Math.random() * a.life, life: 0.35 + Math.random() * 0.45 })
      shock = { t0: B, y, far, arcs, embers }
      pulses = pulses.filter((p) => p.stop != null || head(p) < H - 30) // one only just setting off never gets going
      for (const p of pulses) {
        // every signal in flight is stopped where it is, as the shock reaches it
        const h = head(p)
        if (h < 30 || h > H - 30 || (p.stop != null && T >= p.tc!)) continue
        p.stop = h
        p.tc = T + Math.hypot(p.bar.n * STEP, (p.down ? H - h : h) - y) / FRONT
      }
      next = Math.max(next, T + 2.2) // and nothing new until the cage is lit again
    },
  }

  function jolt(b: Bar, y: number) {
    const s = shock!
    const d = Math.hypot(b.n * STEP, y - s.y),
      u = B - s.t0 - d / FRONT
    if (u <= 0) return 0
    const A = (34 * Math.exp(-u * 5.5) + 5 * Math.exp(-u * 1.7)) * (1 - 0.4 * Math.min(1, d / 900))
    if (A < 0.25) return 0
    const tb = Math.floor(B * 22)
    let v = A * (0.7 * sn(Math.floor(y / 12) + b.id * 31, tb) + 0.3 * sn(Math.floor(y / DY) + b.id * 57 + 977, tb + 5))
    if (b.n === 0) v *= 0.07
    else if (b.n === 1 && v * b.side < 0) v = Math.max(-30, Math.min(30, v)) // the posts only quiver; nothing crosses into the form
    return v
  }
  // not reached yet, or settled: the bar is straight
  const calm = (b: Bar) => {
    const u = B - shock!.t0 - (b.n * STEP) / FRONT
    return u <= 0 || u > 1.9
  }
  function redOf(b: Bar): [number, number] {
    // [how red, how white-hot] this bar is now
    const s = shock!
    const t = B - s.t0,
      ua = t - (b.n * STEP) / FRONT
    if (ua <= 0) return [0, 0]
    const drain = 0.62 + (s.far - b.n) * 0.024 + (b.n === 0 ? 0.14 : 0)
    return [Math.min(1, ua / 0.03) * (t < drain ? 1 : Math.max(0, 1 - (t - drain) / 0.5)), Math.max(0, 1 - ua / 0.1)]
  }
  // The shock knocks the cage's own light out. A bar stays dim after the
  // red has left it, then flickers back on, the bars nearest the posts first.
  function lit(b: Bar) {
    if (!shock || b.n === 0) return 1
    const t = B - shock.t0
    if (t - (b.n * STEP) / FRONT <= 0) return 1
    const u = t - (1.25 + b.n * 0.04 + hsh(b.id, 7) * 0.12)
    if (u < 0) return DIM
    if (u > 0.22) return 1
    return hsh(b.id * 3, Math.floor(B * 28)) < 0.25 + u * 3 ? 1 : DIM
  }
  function stage(now: number, dt: number) {
    for (const t of tweens) {
      if (now < t.t0) continue
      t.from ??= S[t.k]
      const u = t.dur ? Math.min(1, (now - t.t0) / t.dur) : 1
      S[t.k] = t.from + (t.to - t.from) * t.ease(u)
      if (u >= 1) {
        t.done = true
        t.res()
      }
    }
    tweens = tweens.filter((t) => !t.done)
    if (shock && B - shock.t0 > 2.8) shock = null
    B += dt
    if (asking && B >= nextBead) {
      beads.push({ t0: B })
      nextBead = B + BEAD_EVERY
    }
    beads = beads.filter((b) => beadY - (B - b.t0) * BEAD > -BEAD_LEN && (asking || S.bead > 0))
  }
  const top = (b: Bar) => {
    if (S.grow >= 1) return 0
    const u = ((S.grow * growTime()) / 1000 - b.n * GROW_LAG) / GROW_ONE
    return H * (1 - EASE.out(Math.max(0, Math.min(1, u))))
  }

  // ---- round 18's signals, with round 20's sparser gaps and direction --
  function step(dt: number) {
    T += dt
    if (T >= next) {
      const free = bars.filter((b) => b.n > 0 && !pulses.some((p) => p.bar === b))
      if (free.length) pulses.push(newPulse(free[Math.floor(rnd() * free.length)]))
      // pulseGap(a, b), added in the mock-up's order so the frame is its frame
      const a = rnd(),
        b = rnd()
      next = T + GAP_MIN + a * b * GAP_SPAN
    }
    pulses = pulses.filter((p) => (p.stop != null ? T - p.tc! < HOLD : T - p.t0 < RISE + 2.2))
  }
  // About one pulse in four is caught: it stops dead part-way up, the bar
  // is cut there and pulses red, then mends. A signal that runs down is
  // the same thing upside down: head() and p.stop are measured from the
  // bottom for it.
  const my = (p: Pulse, y: number) => (p.down ? H - y : y)
  const head = (p: Pulse) => {
    const h = H + 20 - ((T - p.t0) / RISE) * (H + PULSE + 40)
    return p.stop != null ? Math.max(h, p.stop) : h
  }
  const ca = (p: Pulse) => (p.stop == null ? -1 : T - p.tc!) // seconds since it was caught
  const live = (p: Pulse) => {
    const a = ca(p)
    return a <= 0 ? 1 : Math.max(0, 1 - a / 0.4)
  }
  const trace = (big: number) => makeTrace(rnd, Math.ceil((innerHeight + 400) / DY), big)
  const newPulse = (bar: Bar): Pulse => {
    const p: Pulse = { bar, col: COL[Math.floor(rnd() * 4)], t0: T, id: Math.floor(rnd() * 1e4), tr: [trace(REACH), trace(REACH), trace(REACH)] }
    if (rnd() < CAUGHT_SHARE) {
      p.stop = H * (0.2 + rnd() * 0.5)
      p.tc = T + ((H + 20 - p.stop) / (H + PULSE + 40)) * RISE
    }
    p.down = rnd() < DOWN_SHARE
    return p
  }
  function part(p: Pulse, k: number, y: number) {
    // what pulse p does at height y to a bar k places away from its own
    y = my(p, y)
    const d = y - head(p) - k * LAG
    if (d <= 0) return 0
    const env = Math.min(1, d / 5) * (d < 240 ? 1 : Math.max(0, 1 - (d - 240) / 320))
    if (env <= 0) return 0
    const i = Math.max(0, Math.floor((y + 120) / DY)),
      v = p.tr[k][i] || 0
    if (!v) return 0
    return v * NEAR[k] * env * live(p) * (0.45 + 1.0 * hsh(i + p.id + k * 97, Math.floor(T * 13)))
  }
  const near = (b: Bar) => (b.n === 0 ? [] : pulses.filter((p) => p.bar.side === b.side && Math.abs(p.bar.n - b.n) <= 2))
  function off(b: Bar, ps: Pulse[], y: number) {
    let v = 0
    for (const p of ps) v += part(p, Math.abs(p.bar.n - b.n), y)
    return clampOffset(v, b.n, b.side)
  }

  function draw() {
    if (!x) return
    const g2 = x
    open = (S.open * W) / 2
    const path = (b: Bar, ps: Pulse[] | null, y0: number, y1: number, P?: Path2D | null) => {
      const cx: CanvasRenderingContext2D | Path2D = P || g2,
        bx = b.x + b.side * open,
        any = !!ps && ps.length > 0,
        sh = !!shock && !calm(b)
      if (!P) g2.beginPath()
      if (!any && !sh) {
        cx.moveTo(bx, y0)
        cx.lineTo(bx, y1)
        return
      }
      y0 = Math.floor(y0 / DY) * DY
      for (let y = y0; y <= y1 + DY; y += DY) {
        const X = bx + (any ? off(b, ps!, y) : 0) + (sh ? jolt(b, y) : 0)
        if (y === y0) cx.moveTo(X, y)
        else cx.lineTo(X, y)
      }
    }
    g2.setTransform(D, 0, 0, D, 0, 0)
    g2.clearRect(0, 0, W, H)
    g2.lineCap = 'butt'
    g2.lineJoin = 'miter'
    // The dark is painted here, either side of the posts and between
    // them, so it parts with the bars.
    const L = W / 2 - GAP - open,
      R = W / 2 + GAP + open
    if (S.side > 0 && L > 0) {
      g2.fillStyle = `rgba(${VOID},${S.side})`
      g2.fillRect(0, 0, L, H)
      g2.fillRect(R, 0, W - R, H)
    }
    if (S.mid > 0) {
      const l = Math.max(0, L),
        r = Math.min(W, R)
      g2.fillStyle = `rgba(${VOID},${S.mid})`
      g2.fillRect(l, 0, r - l, H)
    }
    if (shock) {
      // a red bloom behind the bars, out from each post; it reaches in between the posts too, behind the form
      const a = 0.3 * Math.exp(-(B - shock.t0) * 2.4) * Math.min(1, (B - shock.t0) / 0.04),
        M = (L + R) / 2
      if (a > 0.004)
        for (const [cx, x0, w] of [
          [L, 0, M],
          [R, M, W - M],
        ]) {
          const g = g2.createRadialGradient(cx, shock.y, 0, cx, shock.y, 620)
          g.addColorStop(0, `rgba(${RED},${a})`)
          g.addColorStop(0.5, `rgba(${RED},${a * 0.35})`)
          g.addColorStop(1, `rgba(${RED},0)`)
          g2.fillStyle = g
          g2.fillRect(x0, 0, w, H)
        }
    }
    const base = g2.createLinearGradient(0, 0, 0, H)
    base.addColorStop(0, 'rgba(160,185,230,.42)')
    base.addColorStop(0.7, 'rgba(160,185,230,.10)')
    base.addColorStop(1, 'rgba(160,185,230,.04)')
    for (const b of bars) {
      const p = near(b),
        y0 = top(b)
      if (y0 >= H) continue
      if (b.n === 0) {
        // the posts can glow
        const g = S.glow
        g2.shadowColor = `rgba(232,176,90,${0.45 + 0.5 * g})`
        g2.shadowBlur = 14 + 18 * g
        g2.strokeStyle = g ? `rgb(${mix(AMBER, [255, 240, 210], g)})` : '#e8b05a'
        g2.lineWidth = 1.5 + 0.7 * g
        path(b, null, y0, H)
        g2.stroke()
        g2.shadowBlur = 0
        continue
      }
      const P = shock ? new Path2D() : null // one outline for a bar per frame while the shock is on
      b.P = P
      g2.globalAlpha = lit(b)
      g2.strokeStyle = base
      g2.lineWidth = 1.5
      path(b, p, y0, H, P)
      if (P) g2.stroke(P)
      else g2.stroke()
      // shimmer: each bar carries a faint drifting patch of colour
      const yy = H * (0.5 + 0.62 * Math.sin(T * b.sp * 2.2 + b.ph)),
        a = 0.22 + 0.68 * Math.max(0, Math.sin(T * b.sp * 1.3 + b.ph * 2.1)) ** 2,
        cc = COL[b.k]
      const g = g2.createLinearGradient(0, yy - 200, 0, yy + 200)
      g.addColorStop(0, `rgba(${cc},0)`)
      g.addColorStop(0.5, `rgba(${cc},${a})`)
      g.addColorStop(1, `rgba(${cc},0)`)
      g2.strokeStyle = g
      if (P) g2.stroke(P)
      else g2.stroke()
      g2.globalAlpha = 1
    }
    for (const p of pulses) {
      // the disturbed stretch takes the pulse's colour, on its own bar and fainter on the neighbours
      const h = head(p)
      if (h > H) continue
      for (const b of bars) {
        if (b.side !== p.bar.side || b.n === 0) continue
        const k = Math.abs(b.n - p.bar.n)
        if (k > 2) continue
        const y0 = Math.max(0, h + k * LAG),
          y1 = Math.min(H, y0 + 560)
        if (y1 <= y0) continue
        const g = g2.createLinearGradient(0, my(p, h + k * LAG), 0, my(p, h + k * LAG + 560)),
          a = [0.85, 0.5, 0.28][k] * live(p)
        g.addColorStop(0, `rgba(${p.col},${a})`)
        g.addColorStop(0.45, `rgba(${p.col},${a * 0.7})`)
        g.addColorStop(1, `rgba(${p.col},0)`)
        g2.strokeStyle = g
        g2.lineWidth = k ? 1.2 : 1.5
        path(b, near(b), Math.min(my(p, y0), my(p, y1)), Math.max(my(p, y0), my(p, y1)))
        g2.stroke()
      }
    }
    for (const p of pulses) {
      // the pulse itself, following the bar
      const h = head(p),
        f = live(p)
      if (h < -PULSE - 10 || f <= 0) continue
      const col = ca(p) > 0 ? RED : p.col
      const g = g2.createLinearGradient(0, my(p, h), 0, my(p, h + PULSE))
      g.addColorStop(0, `rgba(${col},0)`)
      g.addColorStop(0.04, `rgba(255,255,255,${0.95 * f})`)
      g.addColorStop(0.3, `rgba(${col},${0.95 * f})`)
      g.addColorStop(1, `rgba(${col},0)`)
      g2.shadowColor = `rgba(${col},.9)`
      g2.shadowBlur = 9
      g2.strokeStyle = g
      g2.lineWidth = 1.8
      {
        const a = my(p, Math.max(0, h)),
          c2 = my(p, Math.min(H, h + PULSE))
        path(p.bar, near(p.bar), Math.min(a, c2), Math.max(a, c2))
      }
      g2.stroke()
      g2.shadowBlur = 0
    }
    if (S.bead > 0)
      for (const bd of beads)
        for (const b of bars) {
          // the bead on the posts while the server is asked
          if (b.n !== 0) continue
          const h = beadY - (B - bd.t0) * BEAD,
            f = S.bead,
            y0 = Math.max(0, h),
            y1 = Math.min(beadY, h + BEAD_LEN)
          if (y1 <= y0) continue
          const g = g2.createLinearGradient(0, h, 0, h + BEAD_LEN)
          g.addColorStop(0, `rgba(${AMBER},0)`)
          g.addColorStop(0.06, `rgba(255,255,255,${0.95 * f})`)
          g.addColorStop(0.35, `rgba(255,222,160,${0.9 * f})`)
          g.addColorStop(1, `rgba(${AMBER},0)`)
          g2.shadowColor = `rgba(${AMBER},${0.9 * f})`
          g2.shadowBlur = 10
          g2.strokeStyle = g
          g2.lineWidth = 2.2
          path(b, null, y0, y1)
          g2.stroke()
          g2.shadowBlur = 0
        }
    for (const p of pulses) {
      // caught: the cut, the red beat, the mend
      const a = ca(p)
      if (a <= 0) continue
      const bx = p.bar.x + p.bar.side * open + (shock ? jolt(p.bar, my(p, p.stop!)) : 0),
        y = my(p, p.stop!)
      const beat = Math.exp(-a * 1.25) * (0.5 + 0.5 * Math.cos(a * 15)) + 0.22 * Math.max(0, 1 - a / HOLD),
        A = Math.min(1, beat) * Math.min(1, (HOLD - a) / 0.5)
      const gap = 8 * (a < 0.1 ? a / 0.1 : a < 1.7 ? 1 : Math.max(0, 1 - (a - 1.7) / 0.8))
      const g = g2.createLinearGradient(0, y - 190, 0, y + 190)
      g.addColorStop(0, `rgba(${RED},0)`)
      g.addColorStop(0.5, `rgba(${RED},${A})`)
      g.addColorStop(1, `rgba(${RED},0)`)
      g2.shadowColor = `rgba(${RED},${A})`
      g2.shadowBlur = 12
      g2.strokeStyle = g
      g2.lineWidth = 1.8
      g2.beginPath()
      g2.moveTo(bx, y - 190)
      g2.lineTo(bx, y + 190)
      g2.stroke()
      g2.shadowBlur = 0
      if (gap > 0.3) {
        g2.clearRect(bx - 5, y - gap, 10, gap * 2)
        g2.fillStyle = `rgba(${VOID},${Math.max(S.side, bx > L && bx < R ? S.mid : 0)})`
        g2.fillRect(bx - 5, y - gap, 10, gap * 2)
        g2.strokeStyle = `rgba(${RED},${Math.min(1, 0.35 + A)})`
        g2.lineWidth = 1.5
        g2.beginPath()
        g2.moveTo(bx - 5, y - gap)
        g2.lineTo(bx + 5, y - gap)
        g2.moveTo(bx - 5, y + gap)
        g2.lineTo(bx + 5, y + gap)
        g2.stroke()
      }
    }
    if (shock) {
      const t = B - shock.t0
      for (const b of bars) {
        // the bars go white-hot as the front passes, then red; the red drains back to the posts
        const [r, w] = redOf(b),
          y0 = top(b)
        if (r <= 0 || y0 >= H) continue
        const col = mix(RED, HOT, w),
          g = g2.createLinearGradient(0, 0, 0, H)
        g.addColorStop(0, `rgba(${col},${r})`)
        g.addColorStop(0.7, `rgba(${col},${0.75 * r})`)
        g.addColorStop(1, `rgba(${col},${0.55 * r})`)
        if (b.n === 0 || !b.P) {
          g2.shadowColor = `rgba(${RED},${0.9 * r})`
          g2.shadowBlur = 20
          g2.strokeStyle = g
          g2.lineWidth = 2 + 0.8 * w
          path(b, null, y0, H)
          g2.stroke()
          g2.shadowBlur = 0
          continue
        }
        // a soft glow: a wide faint stroke on the bar's own outline, cheaper than a shadow on every bar
        g2.lineJoin = 'round'
        g2.strokeStyle = `rgba(${RED},${0.15 * r + 0.2 * w})`
        g2.lineWidth = 7
        g2.stroke(b.P)
        g2.lineJoin = 'miter'
        g2.strokeStyle = g
        g2.lineWidth = 1.5 + 0.8 * w
        g2.stroke(b.P)
      }
      const tb = Math.floor(B * 30)
      for (const [i, a] of shock.arcs.entries()) {
        // sparks jump from one bar to the next
        if (t < a.t || t > a.t + a.life) continue
        const b0 = bars[a.n * 2 + (a.side > 0 ? 1 : 0)],
          b1 = bars[(a.n + 1) * 2 + (a.side > 0 ? 1 : 0)]
        if (!b0 || !b1) continue
        const x0 = b0.x + b0.side * open + jolt(b0, a.y),
          x1 = b1.x + b1.side * open + jolt(b1, a.y)
        g2.beginPath()
        g2.moveTo(x0, a.y)
        for (let k = 1; k < 6; k++) g2.lineTo(x0 + ((x1 - x0) * k) / 6, a.y + 9 * sn(i * 13 + k, tb))
        g2.lineTo(x1, a.y + 5 * sn(i * 13 + 7, tb))
        g2.shadowColor = `rgba(${RED},1)`
        g2.shadowBlur = 12
        g2.strokeStyle = `rgba(${HOT},.95)`
        g2.lineWidth = 1.3
        g2.stroke()
        g2.shadowBlur = 0
      }
      for (const e of shock.embers) {
        const u = t - e.t
        if (u < 0 || u > e.life) continue
        const b0 = bars[e.a.n * 2 + (e.a.side > 0 ? 1 : 0)]
        if (!b0) continue
        const f = 1 - u / e.life
        g2.fillStyle = `rgba(${mix(RED, HOT, f)},${f})`
        g2.fillRect(b0.x + b0.side * (open + STEP / 2) + e.dx + e.vx * u, e.a.y + e.vy * u + 520 * u * u, 1.8, 1.8)
      }
    }
  }

  size()
  addEventListener('resize', size)
  if (STILL) {
    if (FROZEN != null && !reducedMotion()) for (let i = 0; i < FROZEN * 60; i++) step(1 / 60)
    else T = 20
    draw()
    addEventListener('resize', draw)
    cage.stop = () => {
      removeEventListener('resize', size)
      removeEventListener('resize', draw)
    }
    return cage
  }
  let last = performance.now(),
    frame = 0,
    stopped = false
  const loop = (now: number) => {
    if (stopped) return
    const raw = (now - last) / 1000,
      dt = Math.min(0.05, raw)
    last = now
    step(dt)
    stage(now, Math.min(0.25, raw)) // the stage keeps to the clock on a slow machine
    draw()
    frame = requestAnimationFrame(loop)
  }
  loop(last)
  cage.stop = () => {
    stopped = true
    if (typeof cancelAnimationFrame === 'function') cancelAnimationFrame(frame)
    removeEventListener('resize', size)
  }
  return cage
}
