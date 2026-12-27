// Shared helpers for the #60 slice 3 tests (phone alerts: the settings section and the band). Test code only.
// Words and states: docs/design/concepts/round-32 (the owner's drawing, README and gen.py); where it differs
// from section 6 of the build specification the drawing wins. Server shapes: docs/api/dashboard.yaml.
// Decided here (the drawing names no selectors): the section is a region named `phone alerts`; each channel is a
// listitem naming the channel (`ntfy`, `Apprise`) with its state pill; the test verb is a button `send a test alert`;
// the band is a `.ntc` whose bold sentence starts `Phone alerts`.
import { within } from '@testing-library/svelte'
import canaryQuiet from './dev/fixtures/canary-quiet.json'

export { FakeEventSource, band as firstBand, body, boot, ready, row as storageRow, squash } from './App.storage.kit'
import { squash } from './App.storage.kit'

export const PA = 'GET /api/settings/phone-alerts'
export const PA_PATH = '/api/settings/phone-alerts'
export const TEST = 'POST /api/admin/phone-alerts/test'
export const TEST_PATH = '/api/admin/phone-alerts/test'

/** "Now" in every test: the same UTC day as the times below, so `14:02` is today and `Thu 3 Sep` is earlier. */
export const NOW = canaryQuiet.trace.now // 2026-09-05T22:04:31Z
export const T_TODAY = '2026-09-05T14:02:11Z' // 14:02
export const T_LAST_OK = '2026-09-05T21:40:00Z' // 21:40
export const T_EARLIER = '2026-09-03T10:00:00Z' // Thu 3 Sep
export const T_LAST_OK_EARLIER = '2026-09-01T08:00:00Z' // Tue 1 Sep

export const NTFY_HOST = 'ntfy.example.com'
export const NTFY_TOPIC = 'birdcage-alerts'
export const APPRISE_HOST = 'apprise.example.com'

const idle = { last_success_at: null, last_failure_at: null, failing_since: null, reason: null, status: null, dropped_24h: 0 }
export const OFF = { configured: false, host: null, topic: null, ...idle }
/** An ntfy channel that is on and has never sent. */
export const ntfy = (over: Record<string, unknown> = {}) => ({ configured: true, host: NTFY_HOST, topic: NTFY_TOPIC, ...idle, ...over })
export const apprise = (over: Record<string, unknown> = {}) => ({ configured: true, host: APPRISE_HOST, topic: null, ...idle, ...over })
/** The last send was accepted at 21:40. */
export const OK = { last_success_at: T_LAST_OK }
/** Failing since `since`, with a reason (and status for `refused-status`). */
export const failing = (since: string, reason: string, over: Record<string, unknown> = {}) => ({ last_failure_at: since, failing_since: since, reason, ...over })

export const status = (n: unknown = OFF, a: unknown = OFF) => ({ ntfy: n, apprise: a })

/** The reply of POST /api/admin/phone-alerts/test for one channel. */
export const accepted = { result: 'accepted', reason: null, status: 200 }
export const notSetUp = { result: 'not-set-up', reason: 'not-set-up', status: null }
export const failed = (reason: string, st: number | null = null) => ({ result: 'failed', reason, status: st })
export const testResult = (n: unknown = notSetUp, a: unknown = notSetUp) => ({ ntfy: n, apprise: a })

export const SENT_BY = 'An alert is sent when a deploy token is used a second time.'
export const ACCEPTED_LINE = 'ntfy: Accepted by the server; check your phone.'

/** The smallest element whose whole text (spaces squashed) is `text`, or null: pieces in `<code>` or other spans count. */
export function line(root: HTMLElement, text: string): HTMLElement | null {
  const hits = Array.from(root.querySelectorAll<HTMLElement>('*')).filter(
    (e) => squash(e.textContent) === text && !Array.from(e.children).some((c) => squash(c.textContent) === text),
  )
  return hits[0] ?? null
}

/** The phone alerts section of the settings page. */
export const section = (main: HTMLElement) => within(main).findByRole('region', { name: 'phone alerts' })
/** A channel's row: the list item that names it. */
export function channelRow(sec: HTMLElement, name: 'ntfy' | 'Apprise'): HTMLElement {
  const hit = within(sec)
    .getAllByRole('listitem')
    .find((li) => within(li).queryByText(name, { exact: true }))
  if (!hit) throw new Error('no row for ' + name)
  return hit
}
export const verb = (sec: HTMLElement) => within(sec).queryByRole('button', { name: 'send a test alert' }) as HTMLButtonElement | null

/** Every band that is about phone alerts (the storage band is another `.ntc`). */
export const phoneBands = () => Array.from(document.querySelectorAll<HTMLElement>('.ntc')).filter((b) => /^Phone alerts/.test(squash(b.querySelector('.t')?.textContent)))
export const phoneBand = () => phoneBands()[0] ?? null
export const phoneBandText = () => squash(phoneBand()?.querySelector('.t')?.textContent)
export const phoneBandBold = () => squash(phoneBand()?.querySelector('.t b')?.textContent)
/** Every request to the phone alerts read. */
export const reads = (server: { to: (m: string, p: string) => unknown[] }) => server.to('GET', PA_PATH)
