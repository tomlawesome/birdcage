// Shared helpers for the #189 slice 2 tests (locked, disabled and held accounts: the settings page and the notice on
// every page). Test code only. Words and states: docs/design/concepts/round-33 (the owner's approved drawing, README
// "Exact words" and index.html states 1 to 15, built by gen.py); where the build specification differs the drawing wins.
// Names chosen here (the drawing names no selectors) are in tmp-0/seams-189-2.md.
import { within } from '@testing-library/svelte'
import { jsonReply } from './door/testkit'
import { NOW, PA, status, boot as bootPhone, body } from './App.phonealerts.kit'

export { FakeEventSource, NOW, body, squash, storageRow, firstBand, ready, reads as storageReads } from './App.phonealerts.kit'
export { ADMIN_PW, alertIn, btn, field, lastBtn, row, settings, type } from './App.settings.kit'
import { squash } from './App.phonealerts.kit'

export const HOLDS = 'GET /api/settings/sign-in-holds'
export const HOLDS_PATH = '/api/settings/sign-in-holds'
export const USERS = 'GET /api/auth/users'
export const USERS_PATH = '/api/auth/users'
export const HIDDEN_KEY = 'birdcage.holdsBandHidden'
export const BACKGROUND = 'x-birdcage-background'
export const POLL_MS = 30_000

/** The drawing's clock: NOW is 22:04 UTC on Sat 5 Sep 2026 (the fixtures' `trace.now`). */
export const T_LOCKED = '2026-09-05T22:19:00Z' // 22:19, today
export const T_HELD = '2026-09-05T21:52:00Z' // 21:52, today
export const T_DISABLED = '2026-09-06T21:47:00Z' // tomorrow 21:47
export const T_ALLOWED = '2026-09-05T22:14:00Z' // 22:14, today
export const T_OTHER = '2026-09-05T22:41:00Z' // 22:41, today

/** The hold entries of GET /api/settings/sign-in-holds. */
export const lockedHold = (id: string, username: string, until = T_LOCKED) => ({ id, username, kind: 'locked', until })
export const disabledHold = (id: string, username: string, until = T_DISABLED) => ({ id, username, kind: 'disabled', until })
export const heldHold = (id: string, username: string, at = T_HELD, extra: Record<string, unknown> = {}) => ({ id, username, kind: 'held', at, ...extra })
export const holds = (...h: unknown[]) => ({ holds: h })

/** Account rows in gauntlet's userSummary shape (GET /api/auth/users). All three have an authenticator app, as drawn. */
const base = { createdAt: '2026-08-01T10:00:00Z', hasLocalPassword: true, sso: false, hasTOTP: true, passkeyCount: 0, heldForPasskey: false }
export const AVERY = { ...base, id: 'u1', username: 'avery', role: 'admin', lastLogin: NOW }
export const INES = { ...base, id: 'u2', username: 'ines', role: 'viewer', lastLogin: '2026-09-05T19:04:31Z' }
export const BO = { ...base, id: 'u3', username: 'bo', role: 'viewer', lastLogin: '2026-09-04T22:04:31Z' }
export const KIT = { ...base, id: 'u4', username: 'kit', role: 'viewer', lastLogin: '2026-09-04T20:00:00Z' }
export const THREE = [AVERY, INES, BO]
export const OTHER_VERBS = ['make admin', 'reset password', 'clear second steps', 'remove']

/** What a row says of a hold, from the drawing's markup: the `.h` pills (`.r` red), the `.hold` strips, the result line. */
export const FIREFOX_WINDOWS = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:121.0) Gecko/20100101 Firefox/121.0'
export const lockedRow = (p: Record<string, unknown>, until = T_LOCKED) => ({ ...p, lockedUntil: until })
export const disabledRow = (p: Record<string, unknown>, until = T_DISABLED) => ({ ...p, disabledUntil: until })
export const heldRow = (p: Record<string, unknown>, extra: Record<string, unknown> = {}) => ({
  ...p,
  heldSignIn: { at: T_HELD, outcome: 'refused', userAgent: FIREFOX_WINDOWS, ...extra },
})

/** A handler answering successive reads with successive bodies (the last repeats), a fresh Response each time.
 * An item that is a function is called, so a refusal can be a read. */
export function answers(...items: unknown[]) {
  let i = 0
  return () => {
    const item = items[Math.min(i++, items.length - 1)]
    return typeof item === 'function' ? (item as () => Response)() : jsonReply(item)
  }
}
const asHandler = (v: unknown) => (typeof v === 'function' ? (v as never) : answers(v))

interface Mount {
  hash?: string
  holds?: unknown
  users?: unknown
  over?: Record<string, unknown>
  storage?: Record<string, unknown>
  routes?: Record<string, any>
}
/** Renders the whole app with the holds read answering `holds` (a body, a handler or `answers(...)`) and the account
 * list answering `users`. Returns the stubbed server. */
export function mount({ hash = '#/', holds: h = holds(), users = [AVERY], over = {}, storage = body(), routes = {} }: Mount = {}) {
  return bootPhone(storage, {
    hash,
    over,
    routes: { [HOLDS]: asHandler(h), [USERS]: asHandler(users), [PA]: () => jsonReply(status()), ...routes },
  })
}

export const holdReads = (server: { to: (m: string, p: string) => any[] }) => server.to('GET', HOLDS_PATH)
export const userReads = (server: { to: (m: string, p: string) => any[] }) => server.to('GET', USERS_PATH)

/** Every account notice under the top bar: the bands that carry the `people` link. */
export const acctBands = () => Array.from(document.querySelectorAll<HTMLElement>('.ntc')).filter((b) => within(b).queryByRole('link', { name: 'people' }))
export const acctBand = (red?: boolean) => acctBands().find((b) => red === undefined || b.classList.contains('r') === red) ?? null
export const boldOf = (b: HTMLElement | null) => squash(b?.querySelector('.t b')?.textContent)
export const textOf = (b: HTMLElement | null) => squash(b?.querySelector('.t')?.textContent)
export const linksOf = (b: HTMLElement) => Array.from(b.querySelectorAll('.a a, .a button')).map((e) => squash(e.textContent))
export const allBands = () => Array.from(document.querySelectorAll<HTMLElement>('.ntc'))
/** Whether `a` comes before `b` in the page. */
export const before = (a: Node, b: Node) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING)

/** What the settings page's row says of holds. */
export function rowFacts(li: HTMLElement) {
  const text = (e: Element | null | undefined) => squash(e?.textContent)
  return {
    pills: Array.from(li.querySelectorAll('.tg')).map(text),
    holdPills: Array.from(li.querySelectorAll('.tg.h')).map(text),
    redPills: Array.from(li.querySelectorAll('.tg.h.r')).map(text),
    strips: Array.from(li.querySelectorAll('.hold')).map((h) => ({ text: text(h.querySelector('.why')), red: h.classList.contains('r'), button: text(h.querySelector('button')) || null })),
    done: text(li.querySelector('.done')) || null,
    verbs: Array.from(li.querySelectorAll('.vb button')).map(text),
  }
}

/** The count beside the section label `people`: its lines (one per kind), and whether it is red. */
export function countOf(people: HTMLElement) {
  const el = people.querySelector<HTMLElement>('.hcnt')
  if (!el) return null
  const clone = el.cloneNode(true) as HTMLElement
  clone.querySelectorAll('br').forEach((br) => br.replaceWith('\n'))
  return { lines: (clone.textContent ?? '').split('\n').map(squash).filter(Boolean), red: el.classList.contains('r') }
}
