// #60 slice 3: the words of the phone alerts screen (round 32's drawing), worked out from the status the cage
// reports (GET /api/settings/phone-alerts) and the answer to a test. The sentences are the fixed reasons of
// specification 5.1 as the drawing words them: lower case, no full stop, no channel prefix; the screen adds the
// capital and the full stop where the drawing does.
import type { PhoneAlertChannel, PhoneAlertsStatus } from './types'
import { formatSince } from './storage'

export type PhoneChannelName = 'ntfy' | 'apprise'
/** The channel names as the screen writes them. */
export const CHANNEL_LABEL: Record<PhoneChannelName, string> = { ntfy: 'ntfy', apprise: 'Apprise' }
const CHANNELS: PhoneChannelName[] = ['ntfy', 'apprise']

/** POST /api/admin/phone-alerts/test: one answer per channel. `not-set-up` is a channel that is off. */
interface PhoneTestChannel {
  result: 'accepted' | 'failed' | 'not-set-up'
  reason: string | null
  status: number | null
}
export interface PhoneTestResult {
  ntfy: PhoneTestChannel
  apprise: PhoneTestChannel
}

/** A reason code to its sentence. A code this build does not know is shown as sent, so it is never hidden. */
export function phoneReason(channel: PhoneChannelName, code: string | null, status: number | null): string {
  switch (code) {
    case 'not-set-up':
      return 'not set up'
    case 'name-not-found':
      return "the server's name was not found"
    case 'cannot-connect':
      return 'could not connect to the server'
    case 'timed-out':
      return 'the server did not answer in 10 seconds'
    case 'certificate-not-trusted':
      return "the server's certificate is not trusted"
    case 'redirected':
      return 'the server redirected; set its final address'
    case 'token-refused':
      return channel === 'ntfy' ? 'the token was refused, or may not write to this topic' : 'the user name or password was refused'
    case 'not-found':
      return 'the server has nothing at this address'
    case 'rate-limited':
      return 'the server is limiting how often birdcage may send'
    case 'server-error':
      return 'the server had an error'
    case 'service-failed':
      return 'Apprise reported a failed service, or no service has the tag'
    case 'refused-status':
      return `the server refused with status ${status ?? '?'}`
    default:
      return code ?? 'the reason is not known'
  }
}

const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/** Only `failing_since` says sending fails now: `reason` and `last_failure_at` stay after a later success. */
export const isFailing = (c: PhoneAlertChannel) => c.failing_since !== null

const droppedLine = (n: number) => `${n} alert${n === 1 ? '' : 's'} dropped in the last 24 hours`

/** The pill on a channel's row. */
export const pillOf = (c: PhoneAlertChannel): 'off' | 'on' | 'failing' => (!c.configured ? 'off' : isFailing(c) ? 'failing' : 'on')

/** The facts line, `host · topic t · last alert accepted <when>`; a healthy channel with dropped alerts ends with them. */
export function factsOf(name: PhoneChannelName, c: PhoneAlertChannel, now: string): string {
  const parts = [c.host ?? '']
  if (name === 'ntfy' && c.topic) parts.push(`topic ${c.topic}`)
  if (c.last_success_at) parts.push(`last alert accepted ${formatSince(c.last_success_at, now)}`)
  else if (!isFailing(c)) parts.push('no alert sent yet')
  if (!isFailing(c) && c.dropped_24h > 0) parts.push(droppedLine(c.dropped_24h))
  return parts.join(' · ')
}

/** A failing channel's line: since when and why, then the alerts dropped if any. */
export function failingLine(name: PhoneChannelName, c: PhoneAlertChannel, now: string): string {
  const dropped = c.dropped_24h > 0 ? ` ${droppedLine(c.dropped_24h)}.` : ''
  return `Failing since ${formatSince(c.failing_since!, now)}: ${phoneReason(name, c.reason, c.status)}.${dropped}`
}

/** The notice under the top bar while sending fails: a bold opening sentence, then the rest. Null when nothing fails. */
export function phoneNotice(s: PhoneAlertsStatus, now: string): { bold: string; rest: string } | null {
  const bad = CHANNELS.filter((n) => isFailing(s[n]))
  if (bad.length === 0) return null
  if (bad.length === 1) {
    const n = bad[0]
    const c = s[n]
    return {
      bold: `Phone alerts to ${CHANNEL_LABEL[n]} have been failing since ${formatSince(c.failing_since!, now)}.`,
      rest: `${capital(phoneReason(n, c.reason, c.status))}.`,
    }
  }
  const earliest = bad.map((n) => s[n].failing_since!).sort((a, b) => Date.parse(a) - Date.parse(b))[0]
  return {
    bold: `Phone alerts have been failing since ${formatSince(earliest, now)}.`,
    rest: bad.map((n) => `${n === 'ntfy' ? 'ntfy' : 'Apprise'}: ${phoneReason(n, s[n].reason, s[n].status)}.`).join(' '),
  }
}

/** The lines under the test verb, one per channel that is on; a failed one is announced. */
export function testAnswers(r: PhoneTestResult): { text: string; alert: boolean }[] {
  const out: { text: string; alert: boolean }[] = []
  for (const n of CHANNELS) {
    const a = r[n]
    if (a.result === 'accepted') out.push({ text: `${CHANNEL_LABEL[n]}: Accepted by the server; check your phone.`, alert: false })
    else if (a.result === 'failed') out.push({ text: `${CHANNEL_LABEL[n]}: ${capital(phoneReason(n, a.reason, a.status))}.`, alert: true })
  }
  return out
}
