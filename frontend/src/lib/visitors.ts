// #257 (ADR-0020, round 20 AR): the visitors page's words and its "when"
// picture, as pure functions so the wording and the geometry are tested
// without rendering. Every clock is UTC and measured against trace.now,
// like the rest of the app.
import type { Canary, Lane, Range, TraceResponse, Visitor, VisitorKind } from './types'
import { calendarDaysBetween, formatClock, formatClockShort, numberToWords, stamp, type Segment } from './sentence'

const D = 86_400

const RANGE_SECONDS: Record<Range, number> = { '15m': 900, '1h': 3600, '24h': D, '14d': 14 * D, '90d': 90 * D }

/** The server's still-arriving window (stillArrivingWindow in internal/store/visitor.go). */
const STILL_ARRIVING_MS = 5 * 60_000

/** The kept rows (cursor pages read past the window) to show under the
 * refreshed window (#357): none the window holds, none that has left the
 * range, one row per address (the newer read wins), in the server's order:
 * last_at newest first, then the address as plain text, descending. A kept
 * row is still arriving only while its last_at is inside the server's window. */
export function joinKept(window: Visitor[], kept: Visitor[], now: string, range: Range): Visitor[] {
  const held = new Set(window.map((v) => v.source_ip))
  const at = Date.parse(now)
  const start = at - RANGE_SECONDS[range] * 1000
  const byIp = new Map<string, Visitor>()
  for (const v of kept) {
    if (held.has(v.source_ip) || Date.parse(v.last_at) < start) continue
    const old = byIp.get(v.source_ip)
    if (!old || Date.parse(v.last_at) > Date.parse(old.last_at)) byIp.set(v.source_ip, v)
  }
  return [...byIp.values()]
    .map((v) => (v.still_arriving && Date.parse(v.last_at) < at - STILL_ARRIVING_MS ? { ...v, still_arriving: false } : v))
    .sort(
    (a, b) => Date.parse(b.last_at) - Date.parse(a.last_at) || (a.source_ip < b.source_ip ? 1 : a.source_ip > b.source_ip ? -1 : 0),
  )
}

/** The range in the hero's and the footer's words: "fourteen days". */
const RANGE_WORDS: Record<Range, string> = {
  '15m': 'fifteen minutes',
  '1h': 'an hour',
  '24h': 'a day',
  '14d': 'fourteen days',
  '90d': 'ninety days',
}

export const KIND_WORD: Record<VisitorKind, string> = {
  sweep: '✱ SWEEP',
  repeat: '✱ REPEAT',
  inside: '✱ FROM INSIDE',
  touch: '▲ ONE TOUCH',
}
export const KIND_CLS: Record<VisitorKind, string> = { sweep: 'k-sw', repeat: 'k-rp', inside: 'k-in', touch: 'k-tc' }
export const KIND_COLOUR: Record<VisitorKind, string> = {
  sweep: 'var(--sweep)',
  repeat: 'var(--repeat)',
  inside: 'var(--inside)',
  touch: 'var(--touch)',
}
const LANES: Lane[] = ['lan', 'srv', 'iot', 'guest']

const addresses = (n: number) => `${n} ${n === 1 ? 'address' : 'addresses'}`
// Spelled out to 999 ("two hundred and fifty"); digits from 1000.
const spell = (n: number): string => {
  if (n < 100 || n >= 1000) return numberToWords(n)
  const rest = n % 100
  return `${numberToWords(Math.floor(n / 100))} hundred${rest ? ` and ${numberToWords(rest)}` : ''}`
}
const countWords = (n: number) => {
  const w = spell(n)
  return w.charAt(0).toUpperCase() + w.slice(1)
}

/** "visitors · sat 12 sep · 14 d · 4 addresses · newest first"; the
 * address count is the bold part. */
export function groupLine(now: string, rangeLabel: string, total: number): { lead: string; count: string; tail: string } {
  return { lead: `visitors · ${stamp(now, false)} · ${rangeLabel} · `, count: addresses(total), tail: total > 0 ? ' · newest first' : '' }
}

/** The hero: how many, over what, and whether one is still arriving. */
export function heroLine(visitors: Visitor[], range: Range, total: number): Segment[] {
  const n = total
  if (n === 0) return [{ text: `No address has touched a canary in ${RANGE_WORDS[range]}.`, bold: true, cls: 'ok' }]
  const lead = `${countWords(n)} ${n === 1 ? 'address' : 'addresses'} in ${RANGE_WORDS[range]}`
  if (visitors.some((v) => v.still_arriving)) return [{ text: `${lead} — ` }, { text: 'one is walking the cage right now.', bold: true, cls: 'r' }]
  return [{ text: `${lead}.` }]
}

/** The footer sentence slot on the visitors page. */
export function visitorsFooter(visitors: Visitor[], range: Range, total: number): Segment[] {
  const n = total
  if (n === 0) return [{ text: 'nothing to list · ' }, { text: 'quiet is the cage working', cls: 'ok' }]
  const out: Segment[] = [{ text: `${addresses(n)} in ${RANGE_WORDS[range]}` }]
  if (visitors.some((v) => v.still_arriving)) out.push({ text: ' · ' }, { text: 'one still arriving', cls: 'r' })
  return out
}

/** The list header: "4 addresses · newest first · pick one", or "3 of 250
 * addresses · ..." while only some of the range's addresses are loaded. */
export const listHeader = (shown: number, total: number) =>
  `${shown < total ? `${shown} of ${addresses(total)}` : addresses(total)} · newest first · pick one`

/** A list entry's last seen: "21:59", "yesterday 03:18", "mon 7 sep 10:19". */
export function lastSeenShort(at: string, now: string): string {
  const days = calendarDaysBetween(at, now)
  if (days <= 0) return formatClockShort(at)
  if (days === 1) return `yesterday ${formatClockShort(at)}`
  return stamp(at, true)
}

/** The facts grid's full time: "21:55:39", "yesterday 03:18:40", "wed 12 aug 14:02:00". */
export function fullTime(at: string, now: string): string {
  const days = calendarDaysBetween(at, now)
  if (days <= 0) return formatClock(at)
  if (days === 1) return `yesterday ${formatClock(at)}`
  return `${stamp(at, false)} ${formatClock(at)}`
}

/** "once", "40 s", "8 min", "3 h", "6 days"; under a day that crosses
 * midnight adds " · 2 distinct days". */
export function hitSpan(v: Visitor): string {
  const s = Math.max(0, Math.round((Date.parse(v.last_at) - Date.parse(v.first_at)) / 1000))
  let span: string
  if (s < 60) span = v.hits <= 1 ? 'once' : `${s} s`
  else if (s < 3600) span = `${Math.floor(s / 60)} min`
  else if (s < D) span = `${Math.floor(s / 3600)} h`
  else {
    const d = Math.floor(s / D)
    return d === 1 ? '1 day' : `${d} days`
  }
  const days = calendarDaysBetween(v.first_at, v.last_at) + 1
  return days > 1 ? `${span} · ${days} distinct days` : span
}

/** A visitor's canaries in lane order (lan, srv, iot, guest), each with its lane. */
export function canariesInLaneOrder(v: Visitor, canaries: Canary[]): { id: string; hits: number; lane: Lane | null }[] {
  const laneOf = new Map(canaries.map((c) => [c.id, c.lane]))
  const rank = (id: string) => {
    const l = laneOf.get(id)
    return l ? LANES.indexOf(l) : LANES.length
  }
  return [...v.canaries].sort((a, b) => rank(a.id) - rank(b.id)).map((c) => ({ ...c, lane: laneOf.get(c.id) ?? null }))
}

/** When the cage went up: the earliest enrolled_at over /api/canaries
 * (#257 amendment). */
function enrolledAt(canaries: Canary[]): string | null {
  const times = canaries.map((c) => c.enrolled_at).filter((t): t is string => !!t && Date.parse(t) > 0)
  return times.length ? times.reduce((a, b) => (Date.parse(a) <= Date.parse(b) ? a : b)) : null
}

// ---------------------------------------------------------------- the when picture
const PICTURE_W = 760
const LABEL_W = 110
const LANE_TOP = 10
const LANE_GAP = 22

export interface Picture {
  width: number
  height: number
  viewBox: string
  lanes: { id: string; lane: Lane; y: number }[]
  /** One per hit: x already clamped inside [0, the brink]. */
  ticks: { x: number; y: number }[]
  weeks: number[]
  /** Present when the range starts before the cage went up. */
  enrol: { x: number; label: string } | null
  axisLeft: string
  axisRight: string
  colour: string
}

/** Lays out the picked visitor's picture: one lane per canary, x linear
 * over the range with now at the right edge, one tick per hit (from the
 * trace when it has this address's hits, else one at first_at and one at
 * last_at per touched canary). */
export function picture(v: Visitor, canaries: Canary[], trace: TraceResponse, range: Range, rangeLabel: string): Picture {
  const R = RANGE_SECONDS[range]
  const now = Date.parse(trace.now)
  const w = PICTURE_W
  const x = (iso: string) => w * (1 - (now - Date.parse(iso)) / 1000 / R)
  // A tick is 1.6 wide, centred on its x; one past the brink (or before
  // the range) is clamped so it stays inside the picture.
  const tickX = (iso: string) => Math.min(Math.max(x(iso), 0.8), w - 1.6) - 0.8
  const ordered = [...canaries].sort((a, b) => LANES.indexOf(a.lane) - LANES.indexOf(b.lane))
  const lanes = ordered.map((c, i) => ({ id: c.id, lane: c.lane, y: LANE_TOP + i * LANE_GAP }))
  const yOf = new Map(lanes.map((l) => [l.id, l.y]))
  const height = LANE_TOP + lanes.length * LANE_GAP + 22

  const traced = trace.canaries.flatMap((tc) => tc.hits.filter((h) => h.visitor === v.source_ip).map((h) => ({ id: tc.id, at: h.at })))
  const hits = traced.length
    ? traced
    : v.canaries.filter((c) => c.hits > 0).flatMap((c) => [
        { id: c.id, at: v.last_at },
        { id: c.id, at: v.first_at },
      ])
  const ticks = hits.filter((h) => yOf.has(h.id)).map((h) => ({ x: round1(tickX(h.at)), y: yOf.get(h.id)! - 7 }))

  const weeks: number[] = []
  for (let k = 1; k <= Math.floor(R / (7 * D)); k++) weeks.push(round1(w * (1 - (k * 7 * D) / R)))

  const enrolled = enrolledAt(canaries)
  const start = now - R * 1000
  const enrol = enrolled && Date.parse(enrolled) > start ? { x: round1(x(enrolled)), label: `the cage goes up · ${stamp(enrolled, false)}` } : null

  return {
    width: w + LABEL_W,
    height,
    viewBox: `${-LABEL_W} 0 ${w + LABEL_W} ${height}`,
    lanes,
    ticks,
    weeks,
    enrol,
    axisLeft: `${stamp(new Date(start).toISOString(), false)} · ${rangeLabel} ago`,
    axisRight: `NOW · ${formatClock(trace.now)}`,
    colour: KIND_COLOUR[v.kind],
  }
}

const round1 = (n: number) => Math.round(n * 10) / 10

/** The picture's text alternative. */
export function pictureLabel(v: Visitor, now: string): string {
  return `when ${v.source_ip} touched the cage: first seen ${fullTime(v.first_at, now)}, last seen ${fullTime(v.last_at, now)}, ${v.hits} ${v.hits === 1 ? 'hit' : 'hits'}`
}

