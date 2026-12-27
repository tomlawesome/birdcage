// #189: the notice on every page about locked, disabled and held accounts. However many there are, at most one red
// line and one amber line, in round 33's words: up to two names of a kind are written out, from three they are counted.
import { clock } from '../settings/holds'
import type { SignInHold } from './types'

/** One held sign-in, as `hide` remembers it. A later one on the same account has another time, so it shows again. */
export interface HiddenHold {
  id: string
  at: string
}
/** An account a notice line covers, and the kind of hold it covers it for. */
export interface HoldCover {
  username: string
  kind: SignInHold['kind']
}
export interface HoldsLine {
  bold: string
  rest: string
  hide: boolean
  /** What pressing `hide` remembers; empty when it is not offered. */
  hides: HiddenHold[]
  /** Every account the line covers, also when it only shows a count. */
  covers: HoldCover[]
}

export const isHidden = (h: SignInHold, hidden: HiddenHold[]) => hidden.some((x) => x.id === h.id && x.at === h.at)

const coversOf = (list: SignInHold[]): HoldCover[] => list.map((h) => ({ username: h.username, kind: h.kind }))
const names = (list: SignInHold[]) => list.map((h) => h.username).join(' and ')
const until = (h: SignInHold, now: string) => (h.until ? ` until ${clock(h.until, now)}` : '')

function redLine(disabled: SignInHold[], now: string): HoldsLine | null {
  if (!disabled.length) return null
  const line = { hide: false, hides: [], covers: coversOf(disabled) }
  if (disabled.length === 1) return { bold: `Sign-in as ${disabled[0].username} is disabled${until(disabled[0], now)}.`, rest: '50 failed sign-ins in a row. It lifts itself then.', ...line }
  const who = disabled.length === 2 ? `Sign-in as ${names(disabled)}` : `Sign-in to ${disabled.length} accounts`
  return { bold: `${who} is disabled.`, rest: '50 failed sign-ins in a row on each.', ...line }
}

function lockedClause(locked: SignInHold[], time: string): string {
  if (locked.length === 1) return `${locked[0].username} is locked out${time}`
  return `${locked.length === 2 ? names(locked) : `${locked.length} accounts`} are locked out`
}
function heldClause(held: SignInHold[], time: string): string {
  if (held.length === 1) return `sign-in as ${held[0].username} was held${time}`
  return held.length === 2 ? `sign-ins as ${names(held)} were held` : `${held.length} sign-ins were held`
}

function lockedRest(n: number): string {
  if (n === 1) return 'Too many failed sign-ins. It lifts itself then.'
  return `Too many failed sign-ins on each.${n > 2 ? ' Someone may be guessing passwords.' : ''}`
}
function heldRest(held: SignInHold[]): string {
  if (held.length !== 1) return ''
  const [h] = held
  return `${h.sso ? 'The SSO sign-in went through' : 'The password and second step were right'}, from a browser ${h.country ? 'or country ' : ''}birdcage has not seen on the account.`
}

function amberLine(locked: SignInHold[], held: SignInHold[], now: string): HoldsLine | null {
  if (!locked.length && !held.length) return null
  // Times are said only while the whole line is about one account.
  const one = new Set([...locked, ...held].map((h) => h.id)).size === 1
  const covers = coversOf([...locked, ...held])
  const heldText = heldClause(held, one && held[0]?.at ? ` at ${clock(held[0].at, now)}` : '')
  const lockedText = lockedClause(locked, one && locked[0] ? until(locked[0], now) : '')
  if (!locked.length) {
    const bold = held.length === 1 ? `A ${heldText}.` : `${heldText[0].toUpperCase()}${heldText.slice(1)}.`
    return { bold, rest: heldRest(held), hide: true, hides: held.map((h) => ({ id: h.id, at: h.at ?? '' })), covers }
  }
  const line = { hide: false, hides: [], covers }
  if (!held.length) return { bold: `${lockedText}.`, rest: lockedRest(locked.length), ...line }
  return { bold: `${lockedText}, and ${held.length === 1 ? 'a ' : ''}${heldText}.`, rest: locked.length > 2 ? lockedRest(locked.length) : '', ...line }
}

/** The lines for these holds; `hidden` held sign-ins are left out. */
export function holdsNotice(holds: SignInHold[], now: string, hidden: HiddenHold[]): { red: HoldsLine | null; amber: HoldsLine | null } {
  // An entry whose own end has passed is gone; one with no end stays.
  const live = holds.filter((h) => !h.until || Date.parse(h.until) > Date.parse(now))
  const of = (kind: SignInHold['kind']) => live.filter((h) => h.kind === kind)
  return {
    red: redLine(of('disabled'), now),
    amber: amberLine(of('locked'), of('held').filter((h) => !isHidden(h, hidden)), now),
  }
}
