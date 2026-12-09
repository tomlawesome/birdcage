// #49 keep-for screen (round 31, with round 25's KEEP and round 29's storage rows): the three keep periods
// the cage reads and saves, and the words the Settings rows say about them and about alert storage.
import { fillPercent, formatCount, formatLimit, formatSince, formatUsed, limitMark } from './storage'
import type { StorageStatus } from './types'

export type KeepKind = 'alerts' | 'mail' | 'history'
export const KEEP_KINDS: KeepKind[] = ['alerts', 'mail', 'history']

/** One period as GET /api/settings/keep answers it (K6). `days` 0 is kept for good. */
interface KeepPeriod {
  days: number
  source: 'host' | 'saved' | 'default'
  variable: string
}
export interface KeepStatus {
  alerts: KeepPeriod
  mail: KeepPeriod
  history: KeepPeriod
  /** The alert budget in force, 0 for no limit. */
  limit_bytes: number
}

export const KEEP_ROUTE = '/api/settings/keep'
export const keepPutPath = (kind: KeepKind) => `/api/admin/settings/keep/${kind}`
const KEEP_MAX_DAYS = 366000

/** A save's answer is K6's body; anything else is read again instead. */
export function isKeepStatus(v: unknown): v is KeepStatus {
  const o = v as Partial<KeepStatus> | null
  return !!o && KEEP_KINDS.every((k) => typeof o[k]?.days === 'number') && typeof o.limit_bytes === 'number'
}

/** A typed number of days (K23): whole, 1 to 366000; null for anything else. */
export function parseDays(text: string): number | null {
  const t = text.trim()
  if (!/^\d+$/.test(t)) return null
  const n = Number(t)
  return n >= 1 && n <= KEEP_MAX_DAYS ? n : null
}

/** K10: a save lowers when the new value removes anything the old one keeps (0 is for good). */
export const isLowering = (old: number, next: number) => next > 0 && (old === 0 || next < old)
/** K21: a raise keeps more than before; going to or from for good is not one. */
export const isRaising = (old: number, next: number) => old > 0 && next > old

export const KEEP_FOOT = 'Clean-up runs every hour. Each run that removes anything is written to the audit log.'
export const KEEP_REFUSED = 'Type a whole number of days, 1 or more, or choose keep for good.'
export const NOT_ANSWERED = 'Not saved: the cage did not answer. Try again.'
export const NOW_ON_HOST = 'Not saved: this is now set on the host.'
const KEEP_RAISE = 'Nothing is removed by keeping longer.'

interface Words {
  /** The sentence before the number. */
  lead: string
  /** The sentence's subject at the head of a sentence, and in the middle of one. */
  head: string
  noun: string
  verb: 'go' | 'goes'
  /** The period's own small print (K16). */
  small: string
}
export const WORDS: Record<KeepKind, Words> = {
  alerts: { lead: 'Alerts are kept for', head: 'Alerts', noun: 'alerts', verb: 'go', small: 'Protected alerts are not removed by age. They stay until you remove them.' },
  mail: { lead: 'Sent mail is kept for', head: 'Sent mail', noun: 'sent mail', verb: 'goes', small: '' },
  history: {
    lead: 'History is kept for',
    head: 'History',
    noun: 'history',
    verb: 'goes',
    small: 'Finished state periods, self-test runs, revoked keys and tokens, finished enrolments, expired certificates.',
  },
}

/** The pill: what it will remove when it lowers (K20). */
export const pillWords = (kind: KeepKind, days: number | null, lowering: boolean) =>
  lowering ? `save — ${WORDS[kind].noun} older than ${days} days ${WORDS[kind].verb} within the hour` : 'save'

/** The line a lowering save adds under the row (K25). */
export const savedLine = (kind: KeepKind, days: number) => `${WORDS[kind].head} older than ${days} days ${WORDS[kind].verb} within the hour.`

const join = (...s: (string | false)[]) => s.filter(Boolean).join(' ')

/** The small print of a row at rest (K16, K17). */
export function restSmall(kind: KeepKind, days: number, limit: number): string {
  if (days !== 0) return WORDS[kind].small
  if (kind === 'alerts' && limit > 0) return 'Nothing is removed by age. When storage is full, old alerts go, one-touch visitors first.'
  return 'Nothing is removed by age.'
}

/** The small print of an open row (K21, K22): the period's own, then what the typed value brings. */
export function openSmall(kind: KeepKind, o: { good: boolean; raising: boolean; days: number | null; limit: number }): string {
  const w = WORDS[kind]
  if (o.good) {
    return join(
      w.small,
      `${w.head} ${kind === 'alerts' ? 'are' : 'is'} no longer removed by age.`,
      kind === 'alerts' && o.limit > 0 && `The ${formatLimit(o.limit)} limit still applies: when storage is full, old alerts go, one-touch visitors first.`,
    )
  }
  return join(
    w.small,
    o.raising && KEEP_RAISE,
    o.raising && kind === 'alerts' && o.limit > 0 && `With the ${formatLimit(o.limit)} limit, storage may fill before ${o.days} days; then old alerts go early.`,
  )
}

/** A run of a sentence: plain, bold, or a variable's name in <code>. */
interface Part {
  t: string
  b?: boolean
  code?: boolean
}
export interface StorageRow {
  id: 'storage' | 'protected'
  sentence: Part[]
  /** The gauge: `fill` in percent, `mark` the limit mark of one over its limit, `cls` its colour ('' is grey). */
  gauge: { fill: number; mark: number | null; cls: '' | 'w' | 'r' } | null
  small: Part[]
}

const ENV = 'BIRDCAGE_ALERTS_MAX_BYTES'
const ENV_P = 'BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES'
const gaugeOf = (used: number, limit: number, cls: '' | 'w' | 'r'): NonNullable<StorageRow['gauge']> =>
  used > limit ? { fill: 100, mark: limitMark(used, limit), cls } : { fill: fillPercent(used, limit), mark: null, cls }

/** Round 29's Settings rows (C24, C25): the alert storage row always, and the protected row when it is not ok. `now` is the page's clock. */
export function storageRows(s: StorageStatus, now: string): StorageRow[] {
  const used = formatUsed(s.used_bytes)
  const limit = formatLimit(s.limit_bytes)
  const n = s.keep_days
  const t = (text: string): Part => ({ t: text })
  const b = (text: string): Part => ({ t: text, b: true })
  const code = (text: string): Part => ({ t: text, code: true })
  const change: Part[] = [t('Change the limit with '), code(ENV), t(' on the host.')]
  const since = s.removed_since ? formatSince(s.removed_since, now) : ''
  const removed = [t(' of '), t(`${limit}. `), b(formatCount(s.removed ?? 0)), t(` removed since ${since}.`)]
  let row: StorageRow
  switch (s.storage) {
    case 'no-limit':
      row = { id: 'storage', sentence: [t('Alerts use '), b(used), t('. No size limit.')], gauge: null, small: [t('Set one with '), code(ENV), t(' on the host.')] }
      break
    case 'over':
      row = { id: 'storage', sentence: [t('Alerts use '), b(used), t(`, over the ${limit} limit.`)], gauge: gaugeOf(s.used_bytes, s.limit_bytes, 'r'), small: [t('Nothing more can be removed. '), ...change] }
      break
    case 'removed':
    case 'keep-broken':
      row = {
        id: 'storage',
        sentence: [t('Alerts use '), b(used), ...removed],
        gauge: gaugeOf(s.used_bytes, s.limit_bytes, 'w'),
        small: [t(s.storage === 'removed' ? whenFull(n) : n > 0 ? `Not every alert reaches ${n} days while storage is full. ` : 'Not every alert is kept for good while storage is full. '), ...change],
      }
      break
    default:
      row = {
        id: 'storage',
        sentence: [t('Alerts use '), b(used), t(` of ${limit}.`)],
        gauge: gaugeOf(s.used_bytes, s.limit_bytes, s.storage === 'close' ? 'w' : ''),
        small: [t(whenFull(n)), ...change],
      }
  }
  const rows = [row]
  if (s.protected !== 'ok') {
    const pUsed = formatUsed(s.protected_used_bytes)
    const pLimit = formatLimit(s.protected_limit_bytes)
    rows.push({
      id: 'protected',
      sentence: s.protected === 'protected-full' ? [t('Protected alerts use '), b(pUsed), t(`, over ${pLimit}.`)] : [t('Protected alerts use '), b(pUsed), t(` of ${pLimit}.`)],
      gauge: gaugeOf(s.protected_used_bytes, s.protected_limit_bytes, 'w'),
      small: [t(`Nothing is removed at ${pLimit}; it is where this warning starts. Change it with `), code(ENV_P), t(' on the host.')],
    })
  }
  return rows
}

/** The first half of the small print the rows share while the limit has not been reached. */
const whenFull = (n: number) =>
  n > 0 ? `When that is full, old alerts are removed before their ${n} days, one-touch visitors first. ` : 'When that is full, old alerts are removed, one-touch visitors first. '
