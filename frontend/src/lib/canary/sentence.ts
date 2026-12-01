// The canary page's own sentences (issue #118, round 7 direction O):
// the crumb above the hero, the hero and sub, the footer line, and the
// actions the state earns. Same shape as lib/sentence's fleet rules --
// segments, never HTML -- and the same voice; what changes is the
// subject. The fleet page speaks about a cage; this one speaks about one
// canary, so "the other three are fine" has no place here and "it" does.
import type { Canary, TraceHit, Visitor, VisitorKind } from '../types'
import type { Segment } from '../sentence/types'
import { MIKROVIEW_LINKS_LIVE } from '../writeActions'
import { agoWords, durationCoarse, durationExact } from '../sentence/duration'
import { calendarDaysBetween, formatClock, formatClockShort, relativeDayLabel, stamp } from '../sentence/time'
import { canariesPhrase, triedNarrative } from '../sentence/narrative'
import { groupThousands } from '../sentence/numbers'
import { numberToWords, plural, wordOrNumber } from '../sentence/words'
import { shortVersion } from '../sentence/version'
import { stageLabel } from '../sentence/stage'
import {
  canaryOf,
  lastCompletedRun,
  selfTestCards,
  silences,
  traceOf,
  visitorsHere,
  type CanaryPageInput,
  type Silence,
} from './model'

const WEEKDAYS_SHORT = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat']
const MONTHS_SHORT = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']

/** "sat 5 sep" -- the crumb's and the thread's lowercase date. */
export function dateLower(iso: string): string {
  const d = new Date(iso)
  return `${WEEKDAYS_SHORT[d.getUTCDay()]} ${d.getUTCDate()} ${MONTHS_SHORT[d.getUTCMonth()]}`
}

/** "Wed 12 Aug" -- prose capitalisation, as the hero's sub uses it. */
function dateProper(iso: string): string {
  const lower = dateLower(iso)
  return lower.replace(/(^|\s)([a-z])/g, (_, lead: string, letter: string) => `${lead}${letter.toUpperCase()}`)
}

function capitalize(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1)
}

/** Which rule speaks for this page, in the fleet rules' own precedence:
 * a visit in progress first, then the canary's own worst state, then a
 * visit that has finished, then quiet. */
export type CanaryScene =
  | { kind: 'visited'; visitor: Visitor; hit: TraceHit }
  | { kind: 'state'; status: Canary['status'] }
  | { kind: 'quiet' }

function newestHitOf(input: CanaryPageInput, visitor: Visitor): TraceHit | null {
  const hits = (traceOf(input)?.hits ?? []).filter((h) => h.visitor === visitor.source_ip)
  if (hits.length === 0) return null
  return hits.reduce((a, b) => (Date.parse(b.at) > Date.parse(a.at) ? b : a))
}

/** The loudest visitor on this canary: a still-arriving sweep first,
 * else whichever reached it most recently. */
function leadVisitor(input: CanaryPageInput): Visitor | null {
  const here = visitorsHere(input)
  return here.find((v) => v.kind === 'sweep' && v.still_arriving) ?? here[0] ?? null
}

export function canaryScene(input: CanaryPageInput): CanaryScene {
  const canary = canaryOf(input)
  const visitor = leadVisitor(input)
  const hit = visitor ? newestHitOf(input, visitor) : null

  if (visitor && hit && visitor.kind === 'sweep' && visitor.still_arriving) {
    return { kind: 'visited', visitor, hit }
  }
  if (canary.status !== 'ok') return { kind: 'state', status: canary.status }
  if (visitor && hit) return { kind: 'visited', visitor, hit }
  return { kind: 'quiet' }
}

// ---------------------------------------------------------------- crumb

/** "the cage › canary-iot · sat 5 sep · 22:04:31", or the state / the
 * night's counts in place of the clock -- gen.py's GRP line. The canary
 * name carries the lane colour class every mention of it does. */
export function canaryCrumb(input: CanaryPageInput): Segment[] {
  const canary = canaryOf(input)
  const now = input.trace.now
  const lead: Segment[] = [
    { text: 'the cage › ' },
    { text: canary.name, cls: 'c' },
    { text: ` · ${dateLower(now)}` },
  ]

  const scene = canaryScene(input)
  if (scene.kind === 'visited') {
    const hitsToday = (traceOf(input)?.hits ?? []).filter((h) => calendarDaysBetween(h.at, now) === 0).reduce((n, h) => n + (h.repeats ?? 1), 0)
    const flagged = visitorsHere(input).filter((v) => v.kind === 'sweep' && v.still_arriving).length
    const out = [...lead]
    if (flagged > 0) out.push({ text: ' · ' }, { text: `${flagged} flagged`, cls: 'r' })
    out.push({ text: ` · ${hitsToday} hits today` })
    return out
  }
  if (scene.kind === 'state') {
    return [...lead, { text: ' · ' }, { text: stateWords(canary), bold: true }]
  }
  return [...lead, { text: ` · ${formatClock(now)}` }]
}

/** The crumb's and the status strip's short words for a state -- the
 * tile's voice, not the hero's. */
function stateWords(c: Canary): string {
  switch (c.status) {
    case 'silent':
      return `silent ${durationExact(c.silent_for_s ?? 0)}`
    case 'self_test_failed':
      return 'self-test failed'
    case 'token_conflict':
      return `token conflict ${durationCoarse(c.token_conflict_for_s ?? 0)}`
    case 'credential_conflict':
      return 'credential conflict'
    case 'not_delivering':
      return c.certificate_expired ? 'not delivering · certificate expired' : 'not delivering'
    // Verbatim from status.ts's label() for these three (name prefix and
    // any action suffix stripped, the same way every other case here is
    // status.ts's own wording minus the name), so the crumb/footer never
    // invent a voice of their own.
    case 'opencanary_down':
      return 'OpenCanary not answering'
    case 'hits_merged':
      return 'hits merged'
    case 'db_stale':
      return 'vulnerability database stale'
    case 'throttled':
      return `throttled ${durationCoarse(c.throttled_for_s ?? 0)}`
    case 'rotation_stalled':
      return `rotation stalled ${durationCoarse(c.rotation_stalled_for_s ?? 0)}`
    case 'renewal_stalled':
      return `renewal stalled ${durationCoarse(c.renewal_stalled_for_s ?? 0)}`
    case 'upgrade_in_progress':
      return c.upgrade_window_until
        ? `upgrade in progress until ${formatClockShort(c.upgrade_window_until)}`
        : 'upgrade in progress'
    case 'agent_out_of_date':
      return `agent behind: runs ${shortVersion(c.agent_version ?? '?')}, current ${shortVersion(c.birdcage_version ?? '?')}`
    case 'pending':
      return 'pending its first self-test'
    default:
      return 'ok'
  }
}

// ---------------------------------------------------------------- hero + sub

export interface CanarySentence {
  hero: Segment[]
  sub: Segment[]
}

const VISIT_VERB: Record<VisitorKind, string> = {
  sweep: 'swept at',
  repeat: 'knocked on at',
  inside: 'browsed from inside at',
  touch: 'touched at',
}

/** How the self-test run reads in prose: "this morning's", "today's",
 * "yesterday's", or the date. */
function runPossessive(at: string, now: string): string {
  const days = calendarDaysBetween(at, now)
  if (days === 0) return new Date(at).getUTCHours() < 12 ? "this morning's" : "today's"
  if (days === 1) return "yesterday's"
  return `${dateProper(at)}'s`
}

/** "ssh, smb and the portscan lure" -- the services a run reached, with
 * a lure named as one so the list does not read as five open ports. */
function reachedNarrative(input: CanaryPageInput): string {
  const names = selfTestCards(canaryOf(input))
    .filter((card) => card.outcome === 'passed')
    .map((card) => (card.lure ? `the ${card.service} lure` : card.service))
  if (names.length === 0) return 'none of its services'
  if (names.length === 1) return names[0]
  return `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
}

/** "telnet :23" -- the store's "service dest_port" strings, said the way
 * the rest of the page says a port. */
function failedNarrative(services: string[]): string {
  if (services.length === 0) return 'one of its services'
  const named = services.map((s) => {
    const [service, port] = s.split(/\s+/)
    return port && port !== '0' ? `${service} :${port}` : service
  })
  if (named.length === 1) return named[0]
  return `${named.slice(0, -1).join(', ')} and ${named[named.length - 1]}`
}

function quietSentence(input: CanaryPageInput): CanarySentence {
  const canary = canaryOf(input)
  const facts = input.page.facts
  const now = input.trace.now
  const run = lastCompletedRun(input.page.self_test_runs)
  const reached = selfTestCards(canary).filter((c) => c.outcome === 'passed').length
  const beatAgo = canary.last_heartbeat_at
    ? Math.max(0, Math.round((Date.parse(now) - Date.parse(canary.last_heartbeat_at)) / 1000))
    : null

  const sub: Segment[] = [
    { text: 'Nothing has touched it since it was enrolled on ' },
    { text: dateProper(facts.enrolled_at), bold: true },
    { text: `. It phones home every ${intervalWords(facts.heartbeat_interval_s)}` },
  ]
  if (beatAgo !== null) sub.push({ text: ` — the last heartbeat was ${agoWords(beatAgo)} —` })
  if (run?.completed_at) {
    sub.push({ text: ` and ${runPossessive(run.completed_at, now)} self-test at ` })
    sub.push({ text: formatClockShort(run.completed_at), bold: true })
    sub.push({ text: ` reached all ${wordOrNumber(reached)} of its services.` })
  } else {
    sub.push({ text: '. No self-test has completed yet.' })
  }
  const recent = recentSilences(input)
  if (recent.length > 0) sub.push({ text: ` ${silenceRecap(recent)}` })

  return {
    hero: [
      { text: canary.name, cls: 'c' },
      { text: ' is quiet, and ' },
      { text: 'answers when tested', bold: true, cls: 'ok' },
      { text: '.' },
    ],
    sub,
  }
}

/** "every minute" / "every 5 minutes" -- the heartbeat interval as the
 * page says it. */
export function intervalWords(seconds: number): string {
  if (seconds === 60) return 'minute'
  if (seconds % 60 === 0) return `${wordOrNumber(seconds / 60)} minutes`
  return `${wordOrNumber(seconds)} seconds`
}

/** The silences inside the last week -- what "two short silences this
 * week" counts. */
function recentSilences(input: CanaryPageInput): Silence[] {
  const now = Date.parse(input.trace.now)
  return silences(input).filter((s) => now - Date.parse(s.startedAt) <= 7 * 86400_000)
}

/** "Two short silences this week, both over in minutes." */
function silenceRecap(recent: Silence[]): string {
  const n = recent.length
  const allShort = recent.every((s) => !s.open && s.seconds < 3600)
  const short = allShort ? 'short ' : ''
  const tail = allShort ? (n === 1 ? ', over in minutes' : n === 2 ? ', both over in minutes' : ', all over in minutes') : ''
  return `${capitalize(numberToWords(n))} ${short}${plural(n, 'silence')} this week${tail}.`
}

function selfTestFailedSentence(input: CanaryPageInput): CanarySentence {
  const canary = canaryOf(input)
  const now = input.trace.now

  // A scanner's failed run leaves self_test_failed_services empty --
  // there is no per-service target to name, unlike a honeypot's
  // self-test (backend commit 89c56f7) -- and fills last_run instead,
  // the one field only a scanner ever carries. Its presence is the same
  // signal tileStatus.ts already uses to branch on kind; reuse that
  // wording verbatim rather than the port/visitor phrasing below, which
  // is nonsense for a scanner.
  if (canary.last_run) {
    return {
      hero: [{ text: canary.name, cls: 'c' }, { text: ' failed its self-test.', bold: true }],
      sub: [
        {
          text: `Scan target failed — last stage ${stageLabel(canary.last_run.last_stage)}${canary.last_run.reason ? ` (${canary.last_run.reason})` : ''} — `,
        },
        { text: 'check the scanner.', bold: true },
      ],
    }
  }

  const failed = canary.self_test_failed_services ?? []
  const at = canary.last_self_test_at ?? now
  const ports = failed.length === 1 ? 'that port' : 'those ports'

  const sub: Segment[] = [
    { text: `${capitalize(runPossessive(at, now))} self-test at ` },
    { text: formatClockShort(at), bold: true },
    { text: ` reached ${reachedNarrative(input)}; ` },
    { text: `${failedNarrative(failed)} did not answer`, bold: true },
    {
      text:
        `. The agent is fine and the box is up, so a visitor on ${ports} would go unseen. ` +
        'Run the test again after looking at the box',
    },
  ]
  sub.push({ text: nextRunClause(input.page.facts.self_test_schedule, now) })

  return {
    hero: [
      { text: canary.name, cls: 'c' },
      { text: ' is phoning home — but ' },
      { text: `deaf on ${deafOn(failed)}.`, bold: true },
    ],
    sub,
  }
}

/** "telnet" / "telnet and smb" -- the hero's shortest naming of what did
 * not answer, service names only (the sub carries the ports). */
function deafOn(failed: string[]): string {
  const names = failed.map((s) => s.split(/\s+/)[0])
  if (names.length === 0) return 'one of its services'
  if (names.length === 1) return names[0]
  return `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
}

/** "; the next scheduled run is 04:00 tomorrow." -- a schedule the page
 * can name, or a full stop when the self-test is switched off. */
function nextRunClause(schedule: string, now: string): string {
  if (!schedule) return '.'
  const [hh, mm] = schedule.split(':').map(Number)
  const d = new Date(now)
  const todayAt = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate(), hh, mm)
  const when = todayAt > Date.parse(now) ? 'today' : 'tomorrow'
  return `; the next scheduled run is ${schedule} ${when}.`
}

function silentSentence(input: CanaryPageInput): CanarySentence {
  const canary = canaryOf(input)
  const now = input.trace.now
  const all = silences(input)
  const earlier = all.filter((s) => !s.open)
  const total = all.length

  const sub: Segment[] = [
    { text: 'Its last heartbeat was ' },
    { text: formatClock(canary.last_heartbeat_at ?? now), bold: true },
    { text: `, ${agoWords(canary.silent_for_s ?? 0)}.` },
  ]
  if (earlier.length > 0) {
    // Oldest first: the reader is being shown a run of silences
    // building up to now, which only reads as one in that order.
    const ordered = [...earlier].reverse()
    sub.push({ text: ' It also dropped out on ' })
    ordered.forEach((s, i) => {
      if (i > 0) sub.push({ text: i === ordered.length - 1 ? ' and on ' : ', on ' })
      sub.push({ text: dateProper(s.startedAt), bold: true })
      // The unit is said once: "for eleven minutes and on Thu 3 Sep for
      // one" -- repeating it makes a list of dates read as a table.
      sub.push({ text: ` for ${i === 0 ? minutesWords(s.seconds) : numberToWords(Math.max(1, Math.round(s.seconds / 60)))}` })
    })
    sub.push({ text: `, and came back on its own ${ordered.length === 1 ? 'that time' : 'both times'}.` })
  }
  sub.push({ text: ` ${silentVerdict(total, all, now)}` })

  return {
    hero: [
      { text: canary.name, cls: 'c' },
      { text: ' is silent — ' },
      { text: `${ordinalTimeThisWeek(total)}.`, bold: true },
    ],
    sub,
  }
}

/** "eleven minutes" / "one" -- a silence's length in the sub's prose
 * voice, where the second and later clauses drop the unit ("for eleven
 * minutes and on Thu 3 Sep for one"). */
function minutesWords(seconds: number): string {
  const m = Math.max(1, Math.round(seconds / 60))
  return `${numberToWords(m)} ${plural(m, 'minute')}`
}

/** "the third time this week" -- how the hero names a repeat silence,
 * and "silent" plainly when it is the first. */
function ordinalTimeThisWeek(total: number): string {
  const ORDINALS = ['', 'first', 'second', 'third', 'fourth', 'fifth', 'sixth', 'seventh', 'eighth', 'ninth']
  if (total <= 1) return 'and nothing has come back yet'
  const word = ORDINALS[total] ?? `${total}th`
  return `the ${word} time this week`
}

/** The closing verdict: a run of silences is the router or the host, a
 * single one is a bad minute. */
function silentVerdict(total: number, all: Silence[], now: string): string {
  if (total < 3) {
    return (
      'A silent agent is not the quiet we want — the host may be down, or its firewall rule on the router may ' +
      'have moved.'
    )
  }
  const oldest = all[all.length - 1]
  // Inclusive: Tuesday to Saturday is five days, not the four a
  // subtraction gives -- this clause counts days that had a silence in
  // them, so both ends are days.
  const days = Math.max(1, calendarDaysBetween(oldest.startedAt, now) + 1)
  return (
    `${capitalize(numberToWords(total))} silences in ${numberToWords(days)} days is not a bad minute: ` +
    'the host, or its rule on the router, wants looking at.'
  )
}

/** Same rule as lib/sentence/rules.ts's own copy -- duplicated, not
 * shared: this page's voice ("it", not "the second address") differs
 * enough that a shared function would need its own branching anyway. */
function credentialConflictDetail(c: Canary): Segment[] {
  const addrs = c.credential_conflict?.addresses
  if (addrs && addrs.length >= 2) {
    return [
      { text: 'credential in use from two addresses: ' },
      { text: addrs[0], bold: true },
      { text: ' and ' },
      { text: addrs[1], bold: true },
      { text: '. A copy of its key may be in use elsewhere, or the node itself moved address. ' },
    ]
  }
  const versions = c.credential_conflict?.versions
  if (versions && versions.length >= 2) {
    return [
      { text: 'credential in use from two builds: ' },
      { text: versions[0], bold: true },
      { text: ' and ' },
      { text: versions[1], bold: true },
      { text: '. A copy of its key may be in use on a second install, or the node itself was reimaged. ' },
    ]
  }
  return [
    {
      text:
        'Its credential is in use from two places at once. A copy of its key may be in use elsewhere, or the ' +
        'node itself moved. ',
    },
  ]
}

function stateSentence(input: CanaryPageInput, status: Canary['status']): CanarySentence {
  const canary = canaryOf(input)
  switch (status) {
    case 'silent':
      return silentSentence(input)
    case 'self_test_failed':
      return selfTestFailedSentence(input)
    case 'token_conflict':
      // ADR-0012 Part B widens this to also mean a superseded
      // certificate still in use, not tokens alone -- "the credential",
      // not "the token", is what may have been stolen.
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: "'s revoked token came back.", bold: true }],
        sub: [
          { text: 'It was presented ' },
          { text: agoWords(canary.token_conflict_for_s ?? 0), bold: true },
          {
            text:
              ', while its successor was already active. Either the credential was stolen and the thief rotated ' +
              'first, or two boxes share one identity. ',
          },
          { text: 'Look at the box now.', bold: true },
        ],
      }
    case 'credential_conflict':
      // ADR-0012 Part B (#130): one live credential seen from two
      // places at once. The API's `credential_conflict` object names
      // the two source addresses and/or the two agent build versions
      // seen; the ADR's own sentence ("credential in use from two
      // addresses: <a> and <b>") is used verbatim when addresses are
      // present, its build twin when only versions are, and a bare
      // sentence when neither is.
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: "'s credential is live in two places at once.", bold: true }],
        sub: [
          ...credentialConflictDetail(canary),
          { text: 'Revoke the node (birdcage agent revoke <agent-id>) and re-enrol it.', bold: true },
        ],
      }
    case 'not_delivering':
      // ADR-0012 Part B (#130): certificate_expired says why this is on
      // when the agent's own log-read report did not -- its certificate
      // expired before it renewed, so it can no longer authenticate.
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: ' is not delivering.', bold: true }],
        sub: canary.certificate_expired
          ? [
              {
                text:
                  "Its certificate expired before it renewed, so it can no longer authenticate to birdcage " +
                  '— whatever it catches never reaches this page. ',
              },
              { text: 'Check the agent on the box.', bold: true },
            ]
          : [
              {
                text:
                  "Its heartbeats arrive on time, but its agent can't read OpenCanary's log, so whatever it catches " +
                  'never reaches this page — which would read just the same if it were catching someone right now. ',
              },
              { text: 'Check the agent on the box.', bold: true },
            ],
      }
    case 'throttled':
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: ' is throttled.', bold: true }],
        sub: [
          { text: 'It crossed its rate limit ' },
          { text: agoWords(canary.throttled_for_s ?? 0), bold: true },
          {
            text:
              ' and birdcage refused part of what it sent — delay, not loss: the events wait in its log. Either its ' +
              'agent is broken, or this box is under an attack larger than anything planned for. ',
          },
          { text: 'Go and see which.', bold: true },
        ],
      }
    case 'rotation_stalled':
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: "'s token rotation has stalled.", bold: true }],
        sub: [
          canary.rotation_stalled_escalated
            ? { text: "It hasn't completed a rotation in over a day." }
            : { text: `Birdcage issued it a fresh token ${agoWords(canary.rotation_stalled_for_s ?? 0)} and the agent hasn't picked it up.` },
          {
            text:
              ' It still phones home on the old token — nothing is being missed, but a protection has quietly ' +
              'lapsed. ',
          },
          { text: 'Check the agent.', bold: true },
        ],
      }
    case 'renewal_stalled':
      // ADR-0012 Part B (#130): rotation_stalled's certificate twin --
      // the agent renews its own certificate from half-life rather than
      // birdcage issuing one, so it becomes not_delivering once the
      // certificate expires rather than staying stalled forever.
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: "'s certificate renewal has stalled.", bold: true }],
        sub: [
          canary.renewal_stalled_escalated
            ? { text: "It hasn't renewed its certificate in over a day past its renewal point." }
            : {
                text: `Its certificate passed its renewal point ${agoWords(canary.renewal_stalled_for_s ?? 0)} and the agent hasn't renewed it.`,
              },
          {
            text:
              ' It still phones home on the old certificate — nothing is being missed yet, but it will stop ' +
              'working once the certificate expires. ',
          },
          { text: "Check the agent can reach birdcage's ingest listener.", bold: true },
        ],
      }
    case 'upgrade_in_progress': {
      // Issue #54 (owner, 2026-09-27): an accepted upgrade token's
      // window, shown so it is never invisible. It ends by itself.
      const until = canary.upgrade_window_until ? formatClockShort(canary.upgrade_window_until) : null
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: ' is being upgraded.', bold: true }],
        sub: until
          ? [
              { text: 'The old agent has until ' },
              { text: until, bold: true },
              {
                text: ' to go offline. Until then, the old and new builds both reporting on this credential is expected, not a credential conflict; after it, detection is back to normal.',
              },
            ]
          : [
              {
                text: 'The old agent has a few minutes to go offline. Until then, the old and new builds both reporting on this credential is expected, not a credential conflict.',
              },
            ],
      }
    }
    // The three cases below use the same wording rules.ts's
    // rule2OpenCanaryDown / rule2HitsMerged / rule2DbStale already give
    // the fleet-level hero for these states, so the canary's own page
    // does not fall through to the 'pending' default and read a broken
    // honeypot as healthy and unprovisioned.
    case 'opencanary_down':
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: "'s OpenCanary is not answering.", bold: true }],
        sub: [
          {
            text:
              "The agent's own heartbeat is still arriving, but its port probe found nothing answering on " +
              'OpenCanary’s side — the honeypot itself has stopped, even though the box it runs on has not. ',
          },
          { text: 'Check OpenCanary on the box.', bold: true },
        ],
      }
    case 'hits_merged': {
      const n = canary.event_id_collisions ?? 0
      return {
        hero: [
          { text: canary.name, cls: 'c' },
          { text: ` merged ${wordOrNumber(n)} hit${n === 1 ? '' : 's'}.`, bold: true },
        ],
        sub: [
          {
            text:
              'Two log lines carried the same event id, so one hit was folded into another. OpenCanary cannot do ' +
              'this on a running clock, so something on the box changed: ',
          },
          { text: 'check its clock, that only one OpenCanary runs, and that the log rotates by rename.', bold: true },
        ],
      }
    }
    case 'db_stale': {
      const hours = Math.max(
        0,
        Math.floor((Date.parse(input.trace.now) - Date.parse(canary.db_refresh?.failing_since ?? input.trace.now)) / 3_600_000),
      )
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: "'s vulnerability database has gone stale.", bold: true }],
        sub: [
          { text: 'Its refresh has been failing for ' },
          { text: `${hours} hours`, bold: true },
          {
            text:
              '. It is still scanning on the last database it could fetch, so a scan on it may be missing anything ' +
              'found since. ',
          },
          { text: 'Check the scanner can reach the vulnerability database mirror.', bold: true },
        ],
      }
    }
    case 'agent_out_of_date':
      // Issue #54: birdcage's own comparison of the agent's build
      // against its own stamped version -- same degraded severity as
      // rotation/renewal stalled, nothing missed, a lapsed protection.
      // The next step is the facts column below, which names the
      // command that prints the upgrade command.
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: "'s agent has fallen behind.", bold: true }],
        sub: [
          { text: 'It is running ' },
          { text: shortVersion(canary.agent_version ?? '?'), bold: true },
          { text: '; birdcage is on ' },
          { text: shortVersion(canary.birdcage_version ?? '?'), bold: true },
          { text: '. Nothing is being missed by the old build, but a protection has quietly lapsed. ' },
          { text: 'Get its upgrade command as shown below.', bold: true },
        ],
      }
    default:
      return {
        hero: [{ text: canary.name, cls: 'c' }, { text: ' is pending its first self-test.', bold: true }],
        sub: [
          { text: 'It was provisioned on ' },
          { text: dateProper(input.page.facts.enrolled_at), bold: true },
          {
            text:
              ' and has not yet proved a round trip end to end. It is not a fault: until the first self-test passes, ' +
              'birdcage has nothing to claim about it either way.',
          },
        ],
      }
  }
}

/** Seconds between consecutive hits, median -- the honest cadence for
 * "every twenty minutes", where dividing the whole span by the count
 * would be pulled out of shape by the nights in between. */
export function medianGapS(hits: TraceHit[]): number | null {
  if (hits.length < 2) return null
  const times = hits.map((h) => Date.parse(h.at)).sort((a, b) => a - b)
  const gaps: number[] = []
  for (let i = 1; i < times.length; i++) gaps.push((times[i] - times[i - 1]) / 1000)
  gaps.sort((a, b) => a - b)
  return gaps[Math.floor(gaps.length / 2)]
}

/** "every twenty minutes" from a median gap, rounded to the nearest
 * five minutes -- a knock every 1198 seconds is a knock every twenty
 * minutes, and saying "every 19.97 minutes" claims a precision the
 * clocks involved do not have. */
function cadenceWords(gapS: number): string {
  const minutes = Math.max(1, Math.round(gapS / 60 / 5) * 5)
  if (minutes >= 60 && minutes % 60 === 0) {
    const h = minutes / 60
    return `every ${numberToWords(h)} ${plural(h, 'hour')}`
  }
  return `every ${numberToWords(minutes)} ${plural(minutes, 'minute')}`
}

/** T and B of a repeat visitor's stored lines on one canary (#49 R14):
 * T the events they stand for (the sum of repeats, 1 when absent), B the
 * largest burst among them (repeats + 4 of a fold row), or null when no
 * line is a fold row. */
export function burstShare(own: TraceHit[]): { total: number; burst: number | null } {
  let total = 0
  let burst: number | null = null
  for (const h of own) {
    const r = h.repeats ?? 1
    total += r
    if (r > 1) burst = Math.max(burst ?? 0, r + 4)
  }
  return { total, burst }
}

function visitedSentence(input: CanaryPageInput, visitor: Visitor, hit: TraceHit): CanarySentence {
  const canary = canaryOf(input)
  const fleetSize = input.trace.canaries.length
  const traceHits = traceOf(input)?.hits ?? []
  const repeat = visitorsHere(input).find((v) => v.kind === 'repeat' && v.source_ip !== visitor.source_ip)

  const sub: Segment[] = [
    { text: visitor.source_ip, cls: 'ip' },
    { text: ' tried ' },
    // The literal credential, not triedNarrative's "default passwords":
    // on the fleet page that clause summarises a walk across four
    // canaries, here it is the one thing this visitor typed at this
    // canary, and the operator wants to see it.
    { text: hit.tried || triedNarrative(visitor.tried), bold: true },
    { text: ` on ${hit.service} at ${formatClockShort(hit.at)}` },
  ]
  if (visitor.canaries.length > 1) {
    sub.push({ text: ` — the same address that walked ${canariesPhrase(visitor.canaries.length, fleetSize)} tonight` })
  }
  sub.push({ text: '. ' })

  // #143: what this one hit said it was, straight from hit.client -- no
  // clause at all when there is nothing to report.
  if (hit.client) {
    sub.push({ text: 'Said it was ' }, { text: hit.client, cls: 'client', title: hit.client }, { text: '. ' })
  }

  if (repeat) {
    const repeatHits = traceHits.filter((h) => h.visitor === repeat.source_ip)
    const gap = medianGapS(repeatHits)
    const nights = new Set(repeatHits.map((h) => h.at.slice(0, 10))).size
    const port = repeatHits[0] ? portOf(canary, repeatHits[0].service) : null
    const { total, burst } = burstShare(repeatHits)
    const onPort = port ? ` on :${port}` : ''
    sub.push({ text: 'Underneath it, ' })
    sub.push({ text: repeat.source_ip, cls: 'ip' })
    if (burst === null) {
      sub.push({
        text:
          ` has knocked${onPort}${gap === null ? '' : ` ${cadenceWords(gap)}`}` +
          `${nights > 1 ? ` for ${numberToWords(nights)} nights` : ''}. `,
      })
    } else if (total === burst) {
      sub.push({ text: ` knocked${onPort} ${groupThousands(burst)} times in one minute. ` })
    } else {
      sub.push({
        text:
          ` has knocked${onPort} ${groupThousands(total)} times` +
          `${nights > 1 ? ` for ${numberToWords(nights)} nights` : ''}, ${groupThousands(burst)} of them in one minute. `,
      })
    }
  }
  if (MIKROVIEW_LINKS_LIVE) {
    sub.push({ text: 'Nothing here blocks: ' })
    sub.push({ text: 'lookback in mikroview ▸', bold: true })
    sub.push({ text: ' to act.' })
  } else {
    sub.push({ text: 'Nothing here blocks.' })
  }

  // A repeat visitor that is one burst and nothing else is knocking only
  // while its own lines are still arriving (#49 R16).
  let repeatKnocking = repeat !== undefined
  if (repeat) {
    const { total, burst } = burstShare(traceHits.filter((h) => h.visitor === repeat.source_ip))
    if (burst !== null && total === burst) repeatKnocking = repeat.still_arriving
  }
  const stillKnocking = repeatKnocking || visitor.still_arriving
  return {
    hero: [
      { text: canary.name, cls: 'c' },
      { text: ' was ' },
      { text: `${VISIT_VERB[visitor.kind]} ${formatClockShort(hit.at)}`, bold: true, cls: 'r' },
      { text: stillKnocking ? ', and is still being knocked on.' : '.' },
    ],
    sub,
  }
}

function portOf(canary: Canary, service: string): string | null {
  for (const part of canary.ports.split(' · ')) {
    const [name, port] = part.trim().split(/\s+/)
    if (name === service) return port ?? null
  }
  return null
}

export function canarySentence(input: CanaryPageInput): CanarySentence {
  const scene = canaryScene(input)
  const s =
    scene.kind === 'visited'
      ? visitedSentence(input, scene.visitor, scene.hit)
      : scene.kind === 'state'
        ? stateSentence(input, scene.status)
        : quietSentence(input)
  // #227: maintenance is a flag over whatever the state says, so the
  // sentence is the state's own, plus one clause.
  const until = canaryOf(input).maintenance_until
  if (!until) return s
  return { ...s, sub: [...s.sub, { text: ` In maintenance until ${stamp(until, true)}: health warnings are quiet, hits are not.` }] }
}

// ---------------------------------------------------------------- footer

export function canaryFooter(input: CanaryPageInput): Segment[] {
  const canary = canaryOf(input)
  const now = input.trace.now
  const scene = canaryScene(input)
  const days = calendarDaysBetween(input.page.facts.enrolled_at, now)

  if (scene.kind === 'visited') {
    return [
      { text: `a quiet ${quietSpanWords(input, scene.visitor.kind)} until ` },
      { text: formatClockShort(scene.hit.at), bold: true },
      { text: ' tonight — ' },
      { text: 'the address walking the cage reached this one too', cls: 'r' },
    ]
  }
  if (scene.kind === 'state' && scene.status === 'silent') {
    const total = silences(input).length
    const oldest = silences(input)[silences(input).length - 1]
    const span = oldest ? Math.max(1, calendarDaysBetween(oldest.startedAt, now) + 1) : 1
    return [
      { text: `${numberToWords(total)} ${plural(total, 'silence')} in ${numberToWords(span)} ${plural(span, 'day')}`, bold: true },
      { text: ' — silence is only good news while the heartbeat keeps coming' },
    ]
  }
  if (scene.kind === 'state' && scene.status === 'self_test_failed') {
    const failed = canary.self_test_failed_services ?? []
    return [
      { text: 'phoning home, delivering, ' },
      { text: `deaf on ${failed.length === 1 ? 'one port' : `${wordOrNumber(failed.length)} ports`}`, bold: true },
      { text: ' — a canary that cannot hear a visitor is no canary on that port' },
    ]
  }
  if (scene.kind === 'state') {
    return [
      { text: `${numberToWords(days)} days on the ${canary.lane} lane · ` },
      { text: stateWords(canary), bold: true },
      { text: ' — quiet is only good news while the cage is sound' },
    ]
  }
  return [
    { text: `${numberToWords(days)} days on the ${canary.lane} lane · ` },
    { text: 'answers when tested', cls: 'ok' },
    { text: ' · nothing to act on' },
  ]
}

/** "three weeks" -- how long this canary had been untouched before the
 * visit the footer is about. */
function quietSpanWords(input: CanaryPageInput, kind: VisitorKind): string {
  const now = input.trace.now
  // How long since the last visit of the same kind: a footer about
  // tonight's sweep is measuring the quiet a sweep broke, and the
  // repeat visitor knocking away underneath it never broke that quiet.
  const earlier = (traceOf(input)?.hits ?? []).filter((h) => h.kind === kind && calendarDaysBetween(h.at, now) > 0)
  const since =
    earlier.length > 0
      ? earlier.reduce((a, b) => (Date.parse(b.at) > Date.parse(a.at) ? b : a)).at
      : input.page.facts.enrolled_at
  const days = Math.max(0, calendarDaysBetween(since, now))
  if (days >= 14) return `${numberToWords(Math.round(days / 7))} weeks`
  if (days >= 7) return 'a week'
  return `${numberToWords(days)} ${plural(days, 'day')}`
}

// ---------------------------------------------------------------- actions

export interface CanaryAction {
  label: string
  /** A quiet pill is an action the state has not earned but that is
   * still available -- gen.py's `.pill.quiet`. */
  quiet: boolean
}

/** The actions the state earns (ADR-0004 rule 5): run the self-test now,
 * lookback in mikroview, raw lines. Each appears
 * only where it would do something. The write pills (#227: the
 * self-test and maintenance) are not listed here: they depend on the
 * signed-in role and on a write in flight, so CanaryPage draws them
 * itself, after these. */
export function canaryActions(input: CanaryPageInput): CanaryAction[] {
  const canary = canaryOf(input)
  const scene = canaryScene(input)
  const hits = traceOf(input)?.hits ?? []
  const out: CanaryAction[] = []

  if (scene.kind === 'visited') {
    if (MIKROVIEW_LINKS_LIVE) out.push({ label: 'lookback in mikroview ▸', quiet: false })
    if (MIKROVIEW_LINKS_LIVE && hits.length > 0) out.push({ label: 'raw lines ▸', quiet: false })
    return out
  }

  if (MIKROVIEW_LINKS_LIVE && (canary.status !== 'ok' || hits.length > 0)) out.push({ label: 'lookback in mikroview ▸', quiet: false })
  return out
}

// ---------------------------------------------------------------- ledger heading

/** "self-test · today 04:00:07 · passed · 4 of 4", plus "· no run since
 * it went silent" when the canary has been silent since the last run. */
export interface SelfTestHeading {
  lead: string
  verdict: { text: string; cls: string } | null
  tail: string
  /** Said in bold after the counts, when there is something the counts
   * do not say on their own. */
  note: string
}

export function selfTestHeading(input: CanaryPageInput): SelfTestHeading {
  const canary = canaryOf(input)
  const now = input.trace.now
  const run = lastCompletedRun(input.page.self_test_runs)
  if (!run?.completed_at) {
    return { lead: 'self-test · ', verdict: { text: 'never run', cls: 'r' }, tail: '', note: '' }
  }
  const cards = selfTestCards(canary)
  const probed = cards.filter((c) => c.outcome !== 'untested')
  const passed = probed.filter((c) => c.outcome === 'passed')
  const ok = run.passed === true
  const at = `${relativeDayLabel(run.completed_at, now)} ${formatClock(run.completed_at)}`

  let note = ''
  if (canary.status === 'silent' && canary.last_heartbeat_at && Date.parse(run.completed_at) < Date.parse(canary.last_heartbeat_at)) {
    note = 'no run since it went silent'
  }
  return {
    lead: `self-test · ${at} · `,
    verdict: { text: ok ? 'passed' : 'failed', cls: ok ? 'ok' : 'r' },
    tail: ` · ${passed.length} of ${probed.length}`,
    note,
  }
}
