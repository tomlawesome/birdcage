// One row per visitor (issue #38 / gen.py EVENTS_NIGHT, EVENTS_SILENT),
// newest first, plus the quiet-day heading and its one italic line.
// Reads only Canary (for the dropped-out row and the "N of total"
// denominator) and Visitor -- unlike tiles, no hit-level detail is
// needed here, since a visitor's own first_at/last_at/hits already
// describe its row.
import type { Canary, Range, Visitor, VisitorKind } from '../types'
import { formatClock } from './time'
import { calendarDaysBetween, isSameUTCDate, relativeDayLabel } from './time'
import { durationExact } from './duration'
import { canariesPhrase, minutesPhrase, rangeLong, servicesNarrative, triedNarrative } from './narrative'
import { portForService } from './ports'
import { wordOrNumber } from './words'
import { groupThousands, visitorCount } from './numbers'
import type { Segment } from './types'
import { MIKROVIEW_LINKS_LIVE } from '../writeActions'
import { canaryHref } from '../route'

interface EventTime {
  primary: string
  small: string
}

interface EventKind {
  symbol: string
  label: string
  small: string
}

export interface EventAction {
  label: string
  quiet?: boolean
  /** Where the pill goes, when it goes anywhere (#229): rendered as a
   * link; without one the pill is a plain label. */
  href?: string
  /** The burst's mark (#49): mono, weight 500, as the round-25 mock-up draws it. */
  cnt?: boolean
}

export interface EventRow {
  key: string
  cls: string
  time: EventTime
  kind: EventKind
  who: Segment[]
  actions: EventAction[]
}

const KIND_CLS: Record<VisitorKind, string> = { sweep: 'k-sw', repeat: 'k-rp', inside: 'k-in', touch: 'k-tc' }
const KIND_SYMBOL: Record<VisitorKind, string> = { sweep: '✱', repeat: '✱', inside: '✱', touch: '▲' }
const KIND_LABEL: Record<VisitorKind, string> = {
  sweep: 'SWEEP',
  repeat: 'REPEAT',
  inside: 'FROM INSIDE',
  touch: 'ONE TOUCH',
}

function elapsedSmall(at: string, now: string): string {
  const ms = Math.max(0, Date.parse(now) - Date.parse(at))
  const hours = Math.round(ms / 3_600_000)
  if (hours >= 1) return `${hours} h ago`
  const minutes = Math.max(1, Math.round(ms / 60_000))
  return `${minutes} m ago`
}

function timeColumn(v: Visitor, now: string): EventTime {
  if (!isSameUTCDate(v.last_at, now)) {
    return { primary: relativeDayLabel(v.last_at, now), small: formatClock(v.last_at) }
  }
  if (v.kind === 'sweep' && v.still_arriving) {
    const minutes = Math.max(0, Math.round((Date.parse(v.last_at) - Date.parse(v.first_at)) / 60_000))
    return { primary: formatClock(v.last_at), small: `${minutes} m · still arriving` }
  }
  if (v.kind === 'repeat' && v.burst) {
    return { primary: formatClock(v.last_at), small: v.burst.until === v.last_at ? '1 min burst' : elapsedSmall(v.last_at, now) }
  }
  if (v.kind === 'repeat') {
    const nights = calendarDaysBetween(v.first_at, v.last_at) + 1
    return { primary: formatClock(v.last_at), small: `${nights} nights · on schedule` }
  }
  return { primary: formatClock(v.last_at), small: elapsedSmall(v.last_at, now) }
}

function defaultActions(v: Visitor): EventAction[] {
  // "raw lines" is drawn by Events.svelte (it expands in place); "which
  // device?" and "clear with a note" were unwired and are gone (#168 S4).
  const mikroview = MIKROVIEW_LINKS_LIVE && v.kind === 'sweep' ? [{ label: 'lookback in mikroview ▸' }] : []
  const mark: EventAction[] = v.burst ? [{ label: `×${groupThousands(v.burst.hits)} in 60 s`, quiet: true, cnt: true }] : []
  return v.kind === 'repeat' && !v.burst ? [...mikroview, { label: 'already blocked', quiet: true }] : [...mikroview, ...mark]
}

/** The poisoner sentence (#86 slice D). Its own branch rather than a variant
 * of the "inside" one it shares a kind with: a poisoner did not browse or try
 * anything, it answered a question the canary asked, and that is the whole
 * reason it is near-certain rather than suspicious.
 *
 * The bait name is bold because it is the point -- it does not exist, so
 * nothing should have answered for it. The protocol and the MAC follow, so an
 * operator can see which of the three bait protocols carried the answer and
 * has the hardware address to hand for blocking it. */
function poisonerSentence(v: Visitor): Segment[] {
  const p = v.poisoner!
  const alongside = [p.protocol, p.mac].filter((s) => s).join(' · ')
  return [
    { text: v.source_ip, cls: 'ip' },
    { text: ' answered for ' },
    { text: p.name, bold: true },
    { text: ', a name nobody should answer.' },
    { text: alongside ? ` ${alongside}` : '' },
  ]
}

// appendClientClause adds "Said it was <client>." using v.latest_client, the
// newest client (#143, #213), to every non-poisoner whoSentence branch -- a poisoner
// did not send an http/ssh hit, so poisonerSentence never calls this. No
// clause at all when there is no client to report, rather than an empty
// sentence fragment.
function appendClientClause(segments: Segment[], v: Visitor): Segment[] {
  const client = v.latest_client
  if (client) {
    segments.push({ text: ' Said it was ' }, { text: client, cls: 'client', title: client }, { text: '.' })
  }
  return segments
}

/** Where and what a visitor touched, for the rows that name a port (#245).
 * One service on one canary is "plain": the row names "canary :port". Anything
 * else is "mixed" and never shows a port, because the tried values are not
 * tied to a service. `names` is only set with two or more services. */
function touched(v: Visitor, canaries: Canary[]) {
  const mixed = v.services.length !== 1 || v.canaries.length !== 1
  const first = v.canaries[0]
  const where =
    v.canaries.length === 1
      ? (canaries.find((c) => c.id === first.id)?.name ?? first.id)
      : canariesPhrase(v.canaries.length, canaries.length)
  const what = v.services.length === 1 ? v.services[0] : `${wordOrNumber(v.services.length)} services`
  const left = v.services.length - 2
  const names =
    v.services.length >= 2 ? servicesNarrative(v.services) + (left > 0 ? `, and ${wordOrNumber(left)} more` : '') : ''
  return { mixed, where, what, names }
}

function whoSentence(v: Visitor, canaries: Canary[]): Segment[] {
  if (v.poisoner) return poisonerSentence(v)
  const total = canaries.length
  const canary = canaries.find((c) => c.id === v.canaries[0]?.id)
  const canaryPort = canary ? `${canary.name} :${portForService(canary.ports, v.services[0]) ?? ''}` : ''

  if (v.kind === 'sweep') {
    const minutes = Math.max(0, Math.round((Date.parse(v.last_at) - Date.parse(v.first_at)) / 60_000))
    const startedToday = isSameUTCDate(v.first_at, v.last_at)
    return appendClientClause(
      [
        { text: v.source_ip, cls: 'ip' },
        { text: ' walked ' },
        { text: `${canariesPhrase(v.canaries.length, total)} in ${minutesPhrase(minutes)}`, bold: true },
        { text: ` — ${servicesNarrative(v.services)}, ${triedNarrative(v.tried)}.` },
        { text: v.still_arriving && startedToday ? ' Never seen before tonight.' : '' },
      ],
      v,
    )
  }
  if (v.kind === 'repeat' && v.burst) {
    const b = v.burst
    const name = canaries.find((c) => c.id === b.canary)?.name ?? b.canary
    return appendClientClause(
      [
        { text: v.source_ip, cls: 'ip' },
        { text: ` tried ${b.service} on ` },
        { text: name, bold: true },
        { text: ` ${groupThousands(b.hits)} times in one minute.` },
      ],
      v,
    )
  }
  const t = touched(v, canaries)
  if (v.kind === 'repeat') {
    const spanMinutes = Math.max(1, Math.round((Date.parse(v.last_at) - Date.parse(v.first_at)) / 60_000))
    const interval = Math.max(1, Math.round(spanMinutes / Math.max(1, v.hits - 1)))
    const nights = calendarDaysBetween(v.first_at, v.last_at) + 1
    return appendClientClause(
      [
        { text: v.source_ip, cls: 'ip' },
        { text: ` knocks on ${t.mixed ? `${t.what} on ${t.where}` : canaryPort} every ~${interval} minutes through the night, ${wordOrNumber(nights)} nights running.` },
      ],
      v,
    )
  }
  if (v.kind === 'inside') {
    const last = v.tried[v.tried.length - 1] ?? ''
    if (t.mixed) {
      return appendClientClause(
        [
          { text: v.source_ip, cls: 'ip' },
          { text: ` tried ${t.what} on ${t.where}${t.names ? ` — ${t.names}` : ''}.` },
          ...(last ? [{ text: ' Last tried ' }, { text: last, bold: true }, { text: '.' }] : []),
        ],
        v,
      )
    }
    return appendClientClause(
      [
        { text: v.source_ip, cls: 'ip' },
        { text: ` browsed ${canaryPort} and tried ` },
        { text: last, bold: true },
        { text: '.' },
      ],
      v,
    )
  }
  const cred = (v.tried[0] ?? '').split(' / ')[0]
  if (t.mixed) {
    const as = cred ? ` as ${cred}` : ''
    const dash = t.names ? ` — ${t.names} —` : ''
    return appendClientClause(
      [
        { text: v.source_ip, cls: 'ip' },
        { text: ` tried ${t.what} on ${t.where}${dash}${as}, and left.`.replace(' —, and left', ' — and left') },
      ],
      v,
    )
  }
  return appendClientClause(
    [
      { text: v.source_ip, cls: 'ip' },
      { text: ` logged in to ${canaryPort} as ${cred}, once, and left.` },
    ],
    v,
  )
}

export function computeEventRow(v: Visitor, canaries: Canary[], now: string): EventRow {
  // A poisoner is labelled with the protocol that carried the answer rather
  // than with its kind. Its kind is "inside" -- it has to be, since a
  // link-local protocol can only be answered from the segment -- and
  // "FROM INSIDE" is true but says nothing an operator can act on, where
  // "LLMNR" says exactly which question was answered. No new colour comes
  // with it: ADR-0004's palette is the four validated in round 1, and this
  // rise is drawn in the one it already belongs to.
  const label = v.poisoner ? v.poisoner.protocol.toUpperCase() : KIND_LABEL[v.kind]
  return {
    key: `${v.source_ip}-${v.kind}-${v.last_at}`,
    cls: KIND_CLS[v.kind],
    time: timeColumn(v, now),
    kind: {
      symbol: KIND_SYMBOL[v.kind],
      label,
      small: `${groupThousands(v.hits)}× · ${v.canaries.length} of ${canaries.length}`,
    },
    who: whoSentence(v, canaries),
    actions: defaultActions(v),
  }
}

export function computeDroppedOutRow(canary: Canary): EventRow {
  return {
    key: `dropped-${canary.id}`,
    cls: 'k-off',
    time: { primary: formatClock(canary.last_heartbeat_at ?? ''), small: `${durationExact(canary.silent_for_s ?? 0)} ago` },
    kind: { symbol: '○', label: 'DROPPED OUT', small: canary.name },
    who: [
      { text: canary.name, bold: true },
      {
        text: ` stopped phoning home. ${capitalize(wordOrNumber(canary.beats_missed ?? 0))} heartbeats missed since. Not a visitor: the host may be down, or its firewall rule on the router may have moved.`,
      },
    ],
    actions: [
      { label: `open ${canary.name} ▸`, href: canaryHref(canary.id) },
      ...(MIKROVIEW_LINKS_LIVE ? [{ label: 'lookback in mikroview ▸' }] : []),
    ],
  }
}

function capitalize(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1)
}

/** One row per silent canary and one per visitor (issue #38), interleaved
 * newest-first by whichever timestamp is that row's own "when": a
 * visitor's `last_at`, or a dropped-out canary's `last_heartbeat_at`.
 * Extracted from Events.svelte (#74) so the merge-and-sort decision --
 * which of two very different row kinds reads as more recent -- is
 * testable without rendering. A canary that has never sent a heartbeat
 * sorts to the very end ('' sorts lowest under `<`), rather than
 * floating to the top or breaking the comparison. */
// The server keeps reporting silence in active_states even once a worse
// state (token/credential conflict) wins the headline status -- checking
// status alone drops the dropped-out row exactly when it matters most.
export function isSilent(c: Canary): boolean {
  return c.status === 'silent' || (c.active_states?.includes('silent') ?? false)
}

export function buildEventRows(canaries: Canary[], visitors: Visitor[], now: string): EventRow[] {
  const silentCanaries = canaries.filter(isSilent)
  return [
    ...silentCanaries.map((c) => ({ row: computeDroppedOutRow(c), sortKey: c.last_heartbeat_at ?? '' })),
    ...visitors.map((v) => ({ row: computeEventRow(v, canaries, now), sortKey: v.last_at })),
  ]
    .sort((a, b) => (a.sortKey < b.sortKey ? 1 : -1))
    .map((r) => r.row)
}

export interface EventsHeading {
  segments: Segment[]
  showQuietLine: boolean
}

export function computeEventsHeading(canaries: Canary[], visitors: Visitor[], range: Range, visitorTotal?: number): EventsHeading {
  const silentCount = canaries.filter(isSilent).length
  const prefix = `events · ${rangeLong(range)} · `
  if (visitors.length === 0 && silentCount === 0) {
    return { segments: [{ text: prefix }, { text: 'none', bold: true }], showQuietLine: true }
  }
  if (visitors.length === 0) {
    return {
      segments: [{ text: prefix }, { text: String(silentCount), bold: true }, { text: ' · no visitors' }],
      showQuietLine: false,
    }
  }
  const n = visitorCount(visitors.length, visitorTotal)
  const count = n > visitors.length ? `${visitors.length} of ${n}` : `${visitors.length}`
  return {
    segments: [{ text: prefix }, { text: `${count} visitors`, bold: true }, { text: ' · newest first' }],
    showQuietLine: false,
  }
}

export const QUIET_LINE =
  'Nothing in the window. A flat trace is the cage working — the only things moving on this page are the heartbeats.'
