// Shared helpers for the #49 keep-for screen and slice 3c-2 tests. Test code only.
// Written from the specification alone (build specification "The keep-for screen, with slice 3c-2" and note 80573),
// words from round 31's gen.py (ST31) and round 29's gen.py (STATES). The spec names no selectors; decided here,
// following the design's own classes:
//   - the section is `<section aria-label="keep for">` (a `region`), above `people` and `keys`;
//   - every row is a `.kl`; its sentence is `.s` (the bold part a `b`), its small print the FIRST `.sm`
//     (the saved line, the 8a sentences and the host line all live in it); an open row has the class `arm`,
//     a refusal is a `p.refuse[role=alert]`, the section's foot line is `.kfoot`;
//   - the open row has the text field (labelled by the sentence's own words, `Alerts are kept for`), a checkbox
//     named `keep for good`, `cancel`, and the pill: a button whose name starts `save`;
//   - the storage rows are `.kl` rows too (sentence `.s`, gauge `.mt.big`, small print `.sm`): the gauge has the
//     class `w` (amber) or `r` (red), none for grey, `ov` when over (then it has `--mark` and no tick; the tick
//     at 80% is drawn by CSS on every gauge without `ov`), and its fill is the custom property `--f`;
//   - the periods are saved with `PUT /api/admin/settings/keep/{kind}`, read with `GET /api/settings/keep`.
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { expect } from 'vitest'
import { jsonReply } from './door/testkit'
import { body, boot } from './App.storage.kit'

export { FakeEventSource, TODAY_NOW, ROWS, row, body, boot, ready, bandLinks, item, band, squash, reads } from './App.storage.kit'
export { ADMIN_PW } from './App.settings.kit'
import { squash } from './App.storage.kit'

export const GIB = 2 ** 30
export const KEEP_ROUTE = '/api/settings/keep'
export const putPath = (kind: Kind) => `/api/admin/settings/keep/${kind}`
export type Kind = 'alerts' | 'mail' | 'history'

export const VAR: Record<Kind, string> = { alerts: 'BIRDCAGE_ALERTS_KEEP_DAYS', mail: 'BIRDCAGE_MAIL_KEEP_DAYS', history: 'BIRDCAGE_HISTORY_KEEP_DAYS' }
export const PROT = 'Protected alerts are not removed by age. They stay until you remove them.'
export const HIST = 'Finished state periods, self-test runs, revoked keys and tokens, finished enrolments, expired certificates.'
export const FOOT = 'Clean-up runs every hour. Each run that removes anything is written to the audit log.'
export const REFUSED = 'Type a whole number of days, 1 or more, or choose keep for good.'
export const NOT_ANSWERED = 'Not saved: the cage did not answer. Try again.'
export const NOW_ON_HOST = 'Not saved: this is now set on the host.'
export const RAISE = 'Nothing is removed by keeping longer.'

interface Period {
  days: number
  source: 'host' | 'saved' | 'default'
  variable: string
}
export interface KeepBody {
  alerts: Period
  mail: Period
  history: Period
  limit_bytes: number
}
/** GET /api/settings/keep (K6): the defaults, with any period or the limit overridden. */
export function keepBody(over: { alerts?: Partial<Period>; mail?: Partial<Period>; history?: Partial<Period>; limit_bytes?: number } = {}): KeepBody {
  return {
    alerts: { days: 180, source: 'default', variable: VAR.alerts, ...over.alerts },
    mail: { days: 30, source: 'default', variable: VAR.mail, ...over.mail },
    history: { days: 365, source: 'default', variable: VAR.history, ...over.history },
    limit_bytes: over.limit_bytes ?? 20 * GIB,
  }
}

/** A server whose keep answer follows its saves, as the real one does (K13). `cur.body` can be swapped by a test. */
export function keepRoutes(initial: KeepBody, put: Partial<Record<Kind, (c: { body: unknown }) => Response | Promise<Response>>> = {}) {
  const cur = { body: initial }
  const routes: Record<string, any> = { ['GET ' + KEEP_ROUTE]: () => jsonReply(cur.body) }
  for (const kind of ['alerts', 'mail', 'history'] as Kind[]) {
    routes['PUT ' + putPath(kind)] =
      put[kind] ??
      ((c: { body: unknown }) => {
        const days = (c.body as { days: number }).days
        cur.body = { ...cur.body, [kind]: { ...cur.body[kind], days, source: 'saved' } }
        return jsonReply(cur.body)
      })
  }
  return { cur, routes }
}

/** Opens #/settings as the admin with the storage and keep answers given; waits until the section has its rows. */
export async function keepScreen(keep: KeepBody | ReturnType<typeof keepRoutes>, { storage = body(), over = {}, routes = {}, hash = '#/settings' }: { storage?: unknown; over?: Record<string, unknown>; routes?: Record<string, any>; hash?: string } = {}) {
  const k = 'routes' in keep ? keep : keepRoutes(keep)
  const server = boot(storage, { hash, over, routes: { ...k.routes, ...routes } })
  const main = await screen.findByRole('main', { name: 'settings' })
  const region = await within(main).findByRole('region', { name: 'keep for' })
  await waitFor(() => expect(region.querySelectorAll('.kl').length).toBeGreaterThanOrEqual(3))
  return { server, main, region, cur: k.cur }
}

export const sentenceOf = (r: Element | null | undefined) => squash(r?.querySelector('.s')?.textContent)
export const smallOf = (r: Element | null | undefined) => squash(r?.querySelector('.sm')?.textContent)
export const keepRows = (region: HTMLElement) => Array.from(region.querySelectorAll<HTMLElement>('.kl'))
const START: Record<string, string> = { alerts: 'Alerts are kept', mail: 'Sent mail is kept', history: 'History is kept', storage: 'Alerts use', protected: 'Protected alerts use' }
/** Always read the row afresh: it is redrawn when it opens, closes or saves. */
export const rowOf = (region: HTMLElement, which: keyof typeof START) => keepRows(region).find((r) => sentenceOf(r).startsWith(START[which]))!
export const startsOf = (region: HTMLElement) => keepRows(region).map((r) => Object.entries(START).find(([, s]) => sentenceOf(r).startsWith(s))?.[0])

export const changeButton = (r: HTMLElement) => within(r).queryByRole('button', { name: 'change' })
export const daysField = (r: HTMLElement) => within(r).queryByLabelText(/^(Alerts are kept for|Sent mail is kept for|History is kept for)$/) as HTMLInputElement | null
export const pill = (r: HTMLElement) => within(r).getByRole('button', { name: /^save/ })
export const pillText = (r: HTMLElement) => squash(pill(r).textContent)
export const goodBox = (r: HTMLElement) => within(r).getByRole('checkbox', { name: 'keep for good' }) as HTMLInputElement
export const typeDays = (r: HTMLElement, v: string) => fireEvent.input(daysField(r)!, { target: { value: v } })
export const refusalIn = (r: HTMLElement) => squash(within(r).getByRole('alert').textContent)

export async function openRow(region: HTMLElement, which: Kind) {
  fireEvent.click(changeButton(rowOf(region, which))!)
  await waitFor(() => expect(daysField(rowOf(region, which)) ?? within(rowOf(region, which)).queryByRole('checkbox')).toBeTruthy())
  return rowOf(region, which)
}

/** Fills the step-up fields when the open row shows them (the parked K24); true when it did. */
export function giveProof(r: HTMLElement, password = 'pw-fake-1', code = '123456'): boolean {
  const pw = within(r).queryByLabelText('Your password', { selector: 'input' })
  if (pw) fireEvent.input(pw, { target: { value: password } })
  const c = within(r).queryByLabelText('Authenticator code', { selector: 'input' })
  if (c) fireEvent.input(c, { target: { value: code } })
  return pw !== null
}

/** A stream message: what the dashboard reads on (K25: the saved line goes at the next reading). */
export function push(sources: { instances: { closed: boolean; onmessage: ((ev: { data: string }) => void) | null }[] }) {
  sources.instances.find((s) => !s.closed)!.onmessage?.({ data: '' })
}
