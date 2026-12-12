// #49 slice 3c-1: the alert storage item in the top bar and the band under
// it (round 29, direction BA "gauge and band"). The server decides which
// state shows (GET /api/storage, `show`); this file only words and draws it,
// with gen.py's STATES as the words, plus the round's 2026-12-06 addendum
// (README) for the keep-broken step 5 and 6 words and the over rest. Every clock here is UTC, as the rest of
// the dashboard's (sentence/time.ts).
import { formatClockShort, isSameUTCDate } from './sentence/time'
import type { StorageStatus } from './types'

const GIB = 2 ** 30
const MIB = 2 ** 20

/** A used figure: from 1 GB one decimal (`17.2 GB`, `18.0 GB`), under it whole MB. */
export function formatUsed(bytes: number): string {
  if (bytes >= GIB) return `${(bytes / GIB).toFixed(1)} GB`
  return `${Math.round(bytes / MIB)} MB`
}

/** A limit: from 1 GB whole when exact (`20 GB`), else one decimal; under it whole MB. */
export function formatLimit(bytes: number): string {
  if (bytes >= GIB) return bytes % GIB === 0 ? `${bytes / GIB} GB` : `${(bytes / GIB).toFixed(1)} GB`
  return `${Math.round(bytes / MIB)} MB`
}

/** en-US grouping: `41,200`. */
export function formatCount(n: number): string {
  return n.toLocaleString('en-US')
}

const WEEKDAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

/** When an episode began: `14:02` when that is today (UTC), else `Tue 9 Sep`. */
export function formatSince(iso: string, now: string): string {
  if (isSameUTCDate(iso, now)) return formatClockShort(iso)
  const d = new Date(iso)
  return `${WEEKDAYS[d.getUTCDay()]} ${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]}`
}

/** P: floor(used*100/limit). */
export function fillPercent(used: number, limit: number): number {
  return limit > 0 ? Math.floor((used * 100) / limit) : 0
}

/** Where a gauge over its limit marks the limit: round(limit*100/used). */
export function limitMark(used: number, limit: number): number {
  return used > 0 ? Math.round((limit * 100) / used) : 100
}

/** The top-bar item: its word, its gauge and the figure after the gauge. */
interface StorageItem {
  cls: 'w' | 'r'
  word: string
  /** The gauge's fill, in percent (0 to 100). */
  fill: number
  /** The limit mark of a gauge over its limit, in percent; null under it. */
  mark: number | null
  tail: string
}

/** The band: the bold sentence, then the rest, with `one-touch` set apart. */
interface StorageBand {
  red: boolean
  bold: string
  /** The rest of the sentence, in parts; `nb` parts are `one-touch`. */
  rest: { text: string; nb?: boolean }[]
  visitors: boolean
  hide: boolean
}

interface StorageView {
  item: StorageItem
  band: StorageBand
  /** What `hide` is keyed by (C22): the state, and for the removing states the episode. */
  key: string
}

function gauge(used: number, limit: number): { fill: number; mark: number | null } {
  if (used > limit) return { fill: 100, mark: limitMark(used, limit) }
  return { fill: fillPercent(used, limit), mark: null }
}

const NB = { text: 'one-touch', nb: true }

/** What is still kept once clean-up has reached each step from 4 (P-F4, #292).
 * Anything else falls back to the step 6 words, which are true at every step. */
const KEPT: Record<number, string> = {
  4: 'sweeps, repeats and inside addresses are kept',
  5: 'inside addresses are kept',
  6: 'only protected alerts and the last 24 hours are kept',
}

/** The wording step for keep-broken: 4, 5 or 6, falling back to 6. */
function keptStep(step: unknown): number {
  return typeof step === 'number' && step in KEPT ? step : 6
}

/** The item, band and hide key for a read, or null when nothing is drawn. `now` is the page's clock. */
export function storageView(s: StorageStatus | null, now: string): StorageView | null {
  if (!s || !s.show) return null
  const used = formatUsed(s.used_bytes)
  const limit = formatLimit(s.limit_bytes)
  const pUsed = formatUsed(s.protected_used_bytes)
  const pLimit = formatLimit(s.protected_limit_bytes)
  const n = s.keep_days
  const count = s.removed ?? 0
  const since = s.removed_since ? formatSince(s.removed_since, now) : ''
  const step = keptStep(s.removed_step)
  const amber = (item: StorageItem, bold: string, rest: StorageBand['rest']): StorageView => ({
    item,
    band: { red: false, bold, rest, visitors: false, hide: true },
    key:
      s.show === 'keep-broken'
        ? `keep-broken@${s.removed_since ?? ''}@${step}`
        : s.show === 'removed'
          ? `removed@${s.removed_since ?? ''}`
          : (s.show ?? ''),
  })
  switch (s.show) {
    case 'close': {
      const p = fillPercent(s.used_bytes, s.limit_bytes)
      return amber(
        { cls: 'w', word: 'storage', ...gauge(s.used_bytes, s.limit_bytes), tail: `${p}%` },
        `Alert storage is ${p}% full: ${used} of ${limit}.`,
        [{ text: n > 0 ? `When it is full, old alerts are removed before their ${n} days, ` : 'When it is full, old alerts are removed, ' }, NB, { text: ' visitors first.' }],
      )
    }
    case 'removed':
      return amber(
        { cls: 'w', word: 'storage', fill: 100, mark: null, tail: 'full' },
        count === 1
          ? `Storage is full, so 1 old alert has been removed since ${since}.`
          : `Storage is full, so ${formatCount(count)} old alerts have been removed since ${since}.`,
        [{ text: 'They were self-tests, and port scans and login attempts from ' }, NB, { text: " visitors. Each address's first alert of every day is kept." }],
      )
    case 'keep-broken':
      return amber(
        { cls: 'w', word: 'storage', fill: 100, mark: null, tail: n > 0 ? `full · ${n} days not kept` : 'full · not kept for good' },
        n > 0 ? `Storage is full, and alerts are no longer kept for ${n} days.` : 'Storage is full, and alerts are no longer kept for good.',
        [{ text: `${formatCount(count)} removed since ${since}; ${KEPT[step]}. Raise the limit to keep more.` }],
      )
    case 'over':
      return {
        item: { cls: 'r', word: 'storage', fill: 100, mark: limitMark(s.used_bytes, s.limit_bytes), tail: 'over limit' },
        band: {
          red: true,
          bold: `Alert storage is over its ${limit} limit and growing: ${used}.`,
          rest: [{ text: 'Protected alerts are not counted in this limit. Alerts from the last 24 hours are never removed, and they alone are over it. Raise the limit, or see who is sending them.' }],
          visitors: true,
          hide: false,
        },
        key: 'over',
      }
    case 'protected': {
      const p = fillPercent(s.protected_used_bytes, s.protected_limit_bytes)
      return amber(
        { cls: 'w', word: 'protected', ...gauge(s.protected_used_bytes, s.protected_limit_bytes), tail: `${p}%` },
        `Protected alerts use ${pUsed} of ${pLimit}.`,
        [{ text: 'They are never removed automatically. Make sure the disk has room for them.' }],
      )
    }
    case 'protected-full':
      return amber(
        { cls: 'w', word: 'protected', fill: 100, mark: limitMark(s.protected_used_bytes, s.protected_limit_bytes), tail: `over ${pLimit}` },
        `Protected alerts have passed ${pLimit}: ${pUsed}.`,
        [{ text: 'Nothing is removed. Make sure the disk has room for them.' }],
      )
  }
  return null
}
