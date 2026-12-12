// The hero + sub sentence, issue #38's four rules in priority order.
// Every value that Canary/Visitor actually carries is computed from the
// fixture data; the one clause with no field to compute it from (rule
// 4's "last touch before this window") is documented in quietStory.ts.
//
// Issue #45 widens rule 2 from "any silent canary" into the health
// slot: the fleet's worst-ranked state (token conflict, silent, not
// delivering, self-test failed (#46), throttled, rotation stalled --
// health.go's order) speaks there, each with its own copy in #38's
// voice. The slot itself does not move: a still-arriving sweep still
// outranks it, exactly as it already outranked silent, and rules 3 and
// 4 still only run when every canary is 'ok', so the quiet page gains
// no words.
import type { Canary, CanaryStatus, LastHit, Range, Visitor } from '../types'
import { agoWords } from './duration'
import { formatClock, formatClockShort } from './time'
import { canariesPhrase, minutesPhrase, rangeNoun, servicesNarrative, triedNarrative } from './narrative'
import { buildQuietStory, computeQuietDays } from './quietStory'
import { groupThousands } from './numbers'
import { portForService } from './ports'
import { wordOrNumber } from './words'
import { shortVersion } from './version'
import { stageLabel } from './stage'
import type { Segment } from './types'
import { MIKROVIEW_LINKS_LIVE } from '../writeActions'

export interface SentenceResult {
  rule: 1 | 2 | 3 | 4
  hero: Segment[]
  sub: Segment[]
}

function capitalize(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1)
}

function weekday(iso: string): string {
  return new Intl.DateTimeFormat('en-US', { weekday: 'long', timeZone: 'UTC' }).format(new Date(iso))
}

function rule1(visitor: Visitor, canaries: Canary[], visitors: Visitor[], range: Range, now: string): SentenceResult {
  const total = canaries.length
  const touched = visitor.canaries.length
  const minutes = Math.max(0, Math.round((new Date(now).getTime() - new Date(visitor.first_at).getTime()) / 60_000))
  const services = servicesNarrative(visitor.services)
  const tried = triedNarrative(visitor.tried)
  const more = visitors.length - 1
  return {
    rule: 1,
    hero: [{ text: 'One address is walking the cage.', bold: true, cls: 'r' }],
    sub: [
      { text: visitor.source_ip, cls: 'ip' },
      { text: ' has reached ' },
      { text: `${canariesPhrase(touched, total)} in ${minutesPhrase(minutes)}`, bold: true },
      { text: ' — ' },
      { text: `${services}, ${tried}` },
      { text: ' — and is still arriving. ' },
      { text: `${capitalize(wordOrNumber(more))} more visitor${more === 1 ? '' : 's'} in the ${rangeNoun(range)}. ` },
      ...(MIKROVIEW_LINKS_LIVE
        ? [{ text: 'Nothing here blocks: ' }, { text: 'lookback in mikroview ▸', bold: true }, { text: ' to act.' }]
        : [{ text: 'Nothing here blocks.' }]),
    ],
  }
}

/** Rule 2's opener -- "Quiet for 23 days — but " when there is a last
 * touch to count from, else just the contrast (never "Quiet for 0
 * days"). Issue #45's states inherit this shape rather than each
 * inventing an opener: the quiet page against the one canary that is
 * wrong is the contrast #38 chose for silent. */
function quietBut(now: string, lastHit: LastHit | null): Segment[] {
  const story = buildQuietStory(lastHit)
  if (!story) return [{ text: 'Nothing has touched a canary — but ' }]
  return [
    { text: 'Quiet for ' },
    { text: `${computeQuietDays(now, story)} days`, bold: true, cls: 'ok' },
    { text: ' — but ' },
  ]
}

/** Rule 2 closes "The other three are fine." For the #45 states that
 * clause is earned, not automatic: it appears only when every other
 * canary really is 'ok' -- with an ordered enum two can be wrong at
 * once, the hero speaks for the worst, and the rest show on their own
 * tiles -- and it covers the fleets the silent fixture never sees: one
 * canary (no clause) and two ("is", not "are"). */
function othersFine(canaries: Canary[], self: Canary): Segment[] {
  const others = canaries.filter((c) => c !== self)
  if (others.length === 0 || others.some((c) => c.status !== 'ok')) return []
  const n = others.length
  return [{ text: ` The other ${wordOrNumber(n)} ${n === 1 ? 'is' : 'are'} fine.` }]
}

function rule2(silent: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  const otherCount = canaries.length - 1
  return {
    rule: 2,
    hero: [
      ...quietBut(now, lastHit),
      { text: `${silent.name} is silent.`, bold: true },
    ],
    sub: [
      { text: 'Its last heartbeat was ' },
      { text: formatClock(silent.last_heartbeat_at ?? now), bold: true },
      {
        text:
          `, ${agoWords(silent.silent_for_s ?? 0)}; it phones home every minute. A silent agent is not the quiet ` +
          `we want — the host may be down, or its firewall rule on the router may have moved. The other ` +
          `${wordOrNumber(otherCount)} are fine.`,
      },
    ],
  }
}

// The #45 states below share rule 2's slot and shape: quietBut opener,
// bold state clause; sub = the concrete fact first (with its duration
// bold, as rule 2 bolds the heartbeat clock), what it means in plain
// words, the operator's next step in bold (as rule 1 bolds "lookback in
// mikroview ▸" once MIKROVIEW_LINKS_LIVE, #229), then othersFine when it
// is true. Each keeps to what
// birdcage actually knows -- health.go's comments draw the lines
// (throttled is delay, not loss; not-delivering is the agent's own
// log-read report; rotation-stalled has two triggers the frontend
// cannot tell apart except through `escalated`).

/** Token conflict: a revoked credential -- token or, since ADR-0012 Part
 * B, certificate -- was presented while its successor is active (#45
 * state 7) -- the one state whose next step is "look at the box now". */
function rule2TokenConflict(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name}'s revoked token came back.`, bold: true }],
    sub: [
      { text: 'It was presented ' },
      { text: agoWords(c.token_conflict_for_s ?? 0), bold: true },
      {
        text:
          ', while its successor was already active. Either the credential was stolen and the thief rotated ' +
          'first, or two boxes share one identity. ',
      },
      { text: 'Look at the box now.', bold: true },
      ...othersFine(canaries, c),
    ],
  }
}

/** Credential conflict (ADR-0012 Part B, issue #130): the same live
 * credential -- one certificate fingerprint -- seen from two places at
 * once within a heartbeat interval, ranked with token_conflict (same red
 * severity, never auto-cleared). The API's `credential_conflict` object
 * (internal/store.CredentialConflict) names the two source addresses
 * and/or the two agent build versions seen; the ADR's own sentence
 * ("credential in use from two addresses: <a> and <b>") is used
 * verbatim when addresses are present, its build twin when only
 * versions are, and a bare sentence when the window caught neither. */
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

function rule2CredentialConflict(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name}'s credential is live in two places at once.`, bold: true }],
    sub: [...credentialConflictDetail(c), { text: 'Revoke the node and re-enrol it.', bold: true }, ...othersFine(canaries, c)],
  }
}

/** Not delivering: normally the agent's own self-report saying its log
 * read is failing while its heartbeats are fine (#45 state 3) -- the
 * page would read quiet whatever the canary caught, which is #45's
 * founding case. ADR-0012 Part B (#130) adds a second cause the agent
 * never reports itself: `certificate_expired` when renewal_stalled ran
 * out the clock and the certificate it was using has expired, so it can
 * no longer authenticate at all. */
function rule2NotDelivering(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  const body: Segment[] = c.certificate_expired
    ? [
        {
          text:
            "Its certificate expired before the agent renewed it, so it can no longer authenticate to birdcage " +
            '— whatever the canary catches never reaches this page. ',
        },
      ]
    : [
        {
          text:
            "Its heartbeats arrive on time, but its agent can't read OpenCanary's log, so whatever the canary " +
            'catches never reaches this page — which would read just the same if the canary were catching someone ' +
            'right now. ',
        },
      ]
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name} is not delivering.`, bold: true }],
    sub: [...body, { text: 'Check the agent on the box.', bold: true }, ...othersFine(canaries, c)],
  }
}

/** OpenCanary down (issue #132): the agent's own per-heartbeat port
 * probe (replacing #69's child-process supervision, now that OpenCanary
 * runs in its own container) found none of its configured ports
 * answering. Deliberately narrower than not_delivering's wording -- the
 * agent itself is still heartbeating and reachable; what has stopped is
 * the honeypot it watches. */
function rule2OpenCanaryDown(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name}'s OpenCanary is not answering.`, bold: true }],
    sub: [
      {
        text:
          "The agent's own heartbeat is still arriving, but its port probe found nothing answering on " +
          'OpenCanary’s side — the honeypot itself has stopped, even though the box it runs on has not. ',
      },
      { text: 'Check OpenCanary on the box.', bold: true },
      ...othersFine(canaries, c),
    ],
  }
}

/** Hits merged (#45, owner-ratified 2026-09-25): the honeypot agent's own
 * heartbeat reports a nonzero cumulative event-id collision count -- two
 * log lines birdcage received under the same event id, folded into one
 * hit. OpenCanary cannot do this on a running clock by itself, so the
 * claim is narrower than "something is wrong": something on the box
 * changed underneath it. */
function rule2HitsMerged(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  const n = c.event_id_collisions ?? 0
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name} merged ${wordOrNumber(n)} hit${n === 1 ? '' : 's'}.`, bold: true }],
    sub: [
      {
        text:
          'Two log lines carried the same event id, so one hit was folded into another. OpenCanary cannot do ' +
          'this on a running clock, so something on the box changed: ',
      },
      { text: 'check its clock, that only one OpenCanary runs, and that the log rotates by rename.', bold: true },
      ...othersFine(canaries, c),
    ],
  }
}

/** Self-test failed (#45 state, issue #46): birdcage's own daily probe
 * of the canary's services -- the agent knocks, OpenCanary must catch
 * it -- came back short. This is the state proving #45's founding worry
 * wrong the other way round from not-delivering: there the log read is
 * broken while the ports are silent by choice; here birdcage went and
 * checked the ports themselves and found one that didn't answer at all,
 * so the claim is narrower and stronger -- named services, not "the
 * agent", failed to catch a probe birdcage knows it sent. */
function rule2SelfTestFailed(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  // A scanner's failed run leaves self_test_failed_services empty --
  // there is no per-service target to name, unlike a honeypot's
  // self-test (backend commit 89c56f7) -- and fills last_run instead,
  // the one field only a scanner ever carries. Its presence is the same
  // signal tileStatus.ts already uses to branch on kind; reuse that
  // wording verbatim rather than the port/visitor phrasing below, which
  // is nonsense for a scanner.
  if (c.last_run) {
    return {
      rule: 2,
      hero: [...quietBut(now, lastHit), { text: `${c.name} failed its self-test.`, bold: true }],
      sub: [
        {
          text: `Scan target failed — last stage ${stageLabel(c.last_run.last_stage)}${c.last_run.reason ? ` (${c.last_run.reason})` : ''} — `,
        },
        { text: 'check the scanner.', bold: true },
        ...othersFine(canaries, c),
      ],
    }
  }
  const services = c.self_test_failed_services ?? []
  const named = services.length > 0 ? services.join(', ') : 'one of its services'
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name} failed its self-test.`, bold: true }],
    sub: [
      { text: 'Birdcage tried its own door at ' },
      { text: formatClockShort(c.last_self_test_at ?? now), bold: true },
      {
        text: ` and ${named} didn't answer the way a canary must — a real visitor would get the same silence, so those ports are catching nothing right now. `,
      },
      { text: 'Go and see why.', bold: true },
      ...othersFine(canaries, c),
    ],
  }
}

/** ADR-0012 decision 10 (issue #116): a scanner's vulnerability database
 * refresh has been failing for over 24 hours, birdcage's own clock
 * deciding, never the agent's -- the same "check it can reach" next
 * step the tile line and the canary page give. */
function rule2DbStale(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  const hours = Math.max(
    0,
    Math.floor((Date.parse(now) - Date.parse(c.db_refresh?.failing_since ?? now)) / 3_600_000),
  )
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name}'s vulnerability database has gone stale.`, bold: true }],
    sub: [
      { text: 'Its refresh has been failing for ' },
      { text: `${hours} hours`, bold: true },
      {
        text:
          '. It is still scanning on the last database it could fetch, so a scan on it may be missing anything ' +
          'found since. ',
      },
      { text: 'Check the scanner can reach the vulnerability database mirror.', bold: true },
      ...othersFine(canaries, c),
    ],
  }
}

/** Throttled: the canary crossed its rate limit within the last few
 * minutes and birdcage refused part of what it sent (#45 state 2,
 * corrected: with a retrying agent a refusal is delay, not loss -- it
 * stays critical as an under-attack signal, not as missed hits). */
function rule2Throttled(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name} is throttled.`, bold: true }],
    sub: [
      { text: 'It crossed its rate limit ' },
      { text: agoWords(c.throttled_for_s ?? 0), bold: true },
      {
        text:
          ' and birdcage refused part of what it sent — delay, not loss: the events wait in its log. Either its ' +
          'agent is broken, or that box is under an attack larger than anything planned for. ',
      },
      { text: 'Go and see which.', bold: true },
      ...othersFine(canaries, c),
    ],
  }
}

/** Rotation stalled (#45 state 4, degraded): two triggers share this
 * state, and only `escalated` separates them here. Fresh can only be
 * the issued-but-unused token, so it may say so; escalated may be that
 * signal past a day or a rotation that was never asked for at all, so
 * it claims only what both make true -- no completed rotation in over a
 * day. Either way the canary itself is fine, or a worse state would
 * have outranked this one, so "nothing is being missed" holds. */
function rule2RotationStalled(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  const opening: Segment[] = c.rotation_stalled_escalated
    ? [{ text: "It hasn't completed a rotation in over a day." }]
    : [
        { text: 'Birdcage issued it a fresh token ' },
        { text: agoWords(c.rotation_stalled_for_s ?? 0), bold: true },
        { text: " and the agent hasn't picked it up." },
      ]
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name}'s token rotation has stalled.`, bold: true }],
    sub: [
      ...opening,
      {
        text:
          ' It still phones home every minute on the old token — nothing is being missed, but a protection has ' +
          'quietly lapsed. ',
      },
      { text: 'Check the agent.', bold: true },
      ...othersFine(canaries, c),
    ],
  }
}

/** Renewal stalled (ADR-0012 Part B, issue #130): the certificate twin
 * of rotation_stalled, same shape and the same degraded severity. The
 * agent renews its own certificate from half-life (B2); past that point
 * with no successful renewal, it becomes not_delivering once the
 * certificate itself expires -- so nothing is missed yet, but the clock
 * is running. */
function rule2RenewalStalled(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  const opening: Segment[] = c.renewal_stalled_escalated
    ? [{ text: "It hasn't renewed its certificate in over a day past its renewal point." }]
    : [
        { text: 'Its certificate passed its renewal point ' },
        { text: agoWords(c.renewal_stalled_for_s ?? 0), bold: true },
        { text: " and the agent hasn't renewed it." },
      ]
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name}'s certificate renewal has stalled.`, bold: true }],
    sub: [
      ...opening,
      {
        text:
          ' It still phones home every minute on the old certificate — nothing is being missed yet, but it will ' +
          'stop working once the certificate expires. ',
      },
      { text: "Check the agent can reach birdcage's ingest listener.", bold: true },
      ...othersFine(canaries, c),
    ],
  }
}

/** Agent out of date (issue #54): birdcage's own comparison of the
 * agent's build against its own stamped version, ranked between
 * renewal_stalled and pending -- degraded, the same tier as the two
 * stalled states above, since nothing is missed by an old build, but a
 * protection has quietly lapsed. Unlike rotation/renewal stalled there
 * is no "since" the API sends; the next step is on the canary page,
 * which names the command that prints the upgrade command. */
function rule2AgentOutOfDate(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name}'s agent has fallen behind.`, bold: true }],
    sub: [
      { text: 'It is running ' },
      { text: shortVersion(c.agent_version ?? '?'), bold: true },
      { text: '; birdcage is on ' },
      { text: shortVersion(c.birdcage_version ?? '?'), bold: true },
      {
        text:
          '. Nothing is being missed by the old build, but a protection has quietly lapsed. ',
      },
      { text: 'Its own page says how to get the upgrade command.', bold: true },
      ...othersFine(canaries, c),
    ],
  }
}

/** Upgrade in progress (issue #54, owner 2026-09-27): an upgrade token
 * was accepted, and until the window ends the old agent may still
 * heartbeat beside the new one without being called a credential
 * conflict. Degraded tier, like the state it ends; it clears by itself,
 * so there is nothing to do but let the old agent go. */
function rule2UpgradeInProgress(c: Canary, canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  const until = c.upgrade_window_until ? formatClockShort(c.upgrade_window_until) : null
  return {
    rule: 2,
    hero: [...quietBut(now, lastHit), { text: `${c.name} is being upgraded.`, bold: true }],
    sub: [
      {
        text: until
          ? `The old agent has until ${until} to go offline; until then, both builds reporting on one credential is expected.`
          : 'The old agent has a few minutes to go offline; until then, both builds reporting on one credential is expected.',
      },
      ...othersFine(canaries, c),
    ],
  }
}

/** No fixture or shot covers this state; the issue gives only an example
 * shape ("One address swept all four on {day}; {ip} keeps knocking on
 * {canary} :{port}."), so this builds one line per visitor kind present
 * rather than reproducing a literal transcript. Covered by a hand-built
 * test (issue #38), not a pixel comparison. */
function rule3(visitors: Visitor[], canaries: Canary[], range: Range): SentenceResult {
  const byId = new Map(canaries.map((c) => [c.id, c]))
  const kinds: Visitor['kind'][] = ['sweep', 'repeat', 'inside', 'touch']
  const lines: string[] = []
  for (const kind of kinds) {
    const matches = visitors.filter((v) => v.kind === kind)
    if (matches.length === 0) continue
    const v = matches.reduce((a, b) => (new Date(b.last_at) > new Date(a.last_at) ? b : a))
    const canary = byId.get(v.canaries[0]?.id ?? '')
    const canaryName = canary?.name ?? v.canaries[0]?.id ?? 'a canary'
    // Exact name compare, never a pattern built from canary data (S-F1, #279).
    const port = canary && v.services[0] ? (portForService(canary.ports, v.services[0]) ?? undefined) : undefined
    if (kind === 'sweep') {
      lines.push(`One address swept ${canariesPhrase(v.canaries.length, canaries.length)} on ${weekday(v.last_at)}.`)
    } else if (kind === 'repeat') {
      if (v.burst && v.hits === v.burst.hits) {
        // One burst and nothing else (#49 R17): name where the burst was.
        const bc = byId.get(v.burst.canary)
        const bPort = bc ? (portForService(bc.ports, v.burst.service) ?? undefined) : undefined
        lines.push(
          `${v.source_ip} knocked on ${bc?.name ?? v.burst.canary}${bPort ? ` :${bPort}` : ''} ${groupThousands(v.burst.hits)} times in one minute.`,
        )
      } else {
        lines.push(`${v.source_ip} keeps knocking on ${canaryName}${port ? ` :${port}` : ''}.`)
      }
    } else if (kind === 'inside') {
      lines.push(`${v.source_ip} browsed ${canaryName}${port ? ` :${port}` : ''} from inside.`)
    } else {
      lines.push(`${v.source_ip} touched ${canaryName}${port ? ` :${port}` : ''}, once.`)
    }
  }
  return {
    rule: 3,
    hero: [
      {
        text: `${capitalize(wordOrNumber(visitors.length))} visitor${visitors.length === 1 ? '' : 's'} in the ${rangeNoun(range)}, none tonight.`,
      },
    ],
    sub: lines.map((text, i) => ({ text: i === 0 ? text : ` ${text}` })),
  }
}

// Worst-first display rank over the ordered health enum -- mirrors
// internal/store/health.go's healthStateRank the same way status.ts
// does (duplicated, not shared: a display ordering over an API
// response, not database logic).
const HEALTH_RANK: Record<CanaryStatus, number> = {
  token_conflict: 0,
  // ADR-0012 Part B (#130): ranked with token_conflict, same severity.
  credential_conflict: 0,
  silent: 1,
  not_delivering: 2,
  // Issue #132: ranked beside not_delivering, ahead of hits_merged --
  // see status.ts's own RANK for the same addition.
  opencanary_down: 3,
  // Issue #45, owner-ratified 2026-09-25: ranked straight after
  // not_delivering, ahead of self_test_failed.
  hits_merged: 4,
  self_test_failed: 5,
  // ADR-0012 decision 10 (#116): ranked between self_test_failed and
  // throttled, exactly where the ADR puts it.
  db_stale: 6,
  throttled: 7,
  rotation_stalled: 8,
  // ADR-0012 Part B: ranked with rotation_stalled, its certificate twin.
  renewal_stalled: 8,
  // Issue #54: the upgrade window straight before agent_out_of_date,
  // and agent_out_of_date between it and pending -- see status.ts's own
  // RANK for the same additions.
  upgrade_in_progress: 9,
  agent_out_of_date: 10,
  pending: 11,
  ok: 12,
}

/** Exported for the footer (issue #45): both lines rank the fleet the
 * same way, so the footer cannot call clean what the hero calls broken.
 * 'pending' is excluded the same way 'ok' is (issue #155): a freshly
 * enrolled canary still registering is not a fault, so it never wins
 * "worst" -- the footer names it separately, neutrally, when it is all
 * that is left. */
export function worstCanary(canaries: Canary[]): Canary | null {
  let worst: Canary | null = null
  for (const c of canaries) {
    if (c.status === 'ok' || c.status === 'pending') continue
    if (!worst || HEALTH_RANK[c.status] < HEALTH_RANK[worst.status]) worst = c
  }
  return worst
}

function rule4(canaries: Canary[], now: string, lastHit: LastHit | null): SentenceResult {
  const newest = canaries.reduce((a, b) =>
    new Date(b.last_heartbeat_at ?? 0) > new Date(a.last_heartbeat_at ?? 0) ? b : a,
  )
  const newestAgoS = Math.max(
    0,
    Math.round((new Date(now).getTime() - new Date(newest.last_heartbeat_at ?? now).getTime()) / 1000),
  )
  const phonedHome = `The ${wordOrNumber(canaries.length)} canaries have phoned home every minute since; the newest heartbeat was ${agoWords(newestAgoS)}.`

  const story = buildQuietStory(lastHit)
  if (!story) {
    // No alert has ever been recorded -- shortest wording consistent
    // with rule4's voice, since there is no date to build "quiet for N
    // days" or "since {date}" from (issue #39).
    return {
      rule: 4,
      hero: [{ text: 'Nothing has ever touched a canary.' }],
      sub: [{ text: phonedHome }],
    }
  }

  const days = computeQuietDays(now, story)
  return {
    rule: 4,
    hero: [{ text: 'Quiet for ' }, { text: `${days} days`, bold: true, cls: 'ok' }, { text: '.' }],
    sub: [
      { text: 'Nothing has touched a canary since ' },
      { text: story.lastTouchDateLabel, bold: true },
      { text: ` — ${story.lastTouchPrefix}` },
      { text: story.lastTouchIp, cls: 'ip' },
      { text: `${story.lastTouchSuffix} ` },
      { text: phonedHome },
    ],
  }
}

export function computeSentence(
  canaries: Canary[],
  visitors: Visitor[],
  range: Range,
  now: string,
  lastHit: LastHit | null = null,
): SentenceResult {
  // A fleet with no canaries enrolled yet has no "worst" and no newest
  // heartbeat for rule4's reduce to start from -- say so plainly rather
  // than falling through into rules that all assume at least one canary.
  if (canaries.length === 0) {
    return { rule: 4, hero: [{ text: 'No canaries are enrolled yet.' }], sub: [] }
  }

  const arriving = visitors.find((v) => v.kind === 'sweep' && v.still_arriving)
  if (arriving) return rule1(arriving, canaries, visitors, range, now)

  // Rule 2, widened by #45: the fleet's worst-ranked unhealthy canary
  // speaks, in health.go's order. The slot is where silent always sat
  // -- below a still-arriving sweep, above the visitor recap and the
  // quiet story -- and each state carries its own copy.
  const worst = worstCanary(canaries)
  if (worst) {
    switch (worst.status) {
      case 'token_conflict':
        return rule2TokenConflict(worst, canaries, now, lastHit)
      case 'credential_conflict':
        return rule2CredentialConflict(worst, canaries, now, lastHit)
      case 'silent':
        return rule2(worst, canaries, now, lastHit)
      case 'not_delivering':
        return rule2NotDelivering(worst, canaries, now, lastHit)
      case 'opencanary_down':
        return rule2OpenCanaryDown(worst, canaries, now, lastHit)
      case 'hits_merged':
        return rule2HitsMerged(worst, canaries, now, lastHit)
      case 'self_test_failed':
        return rule2SelfTestFailed(worst, canaries, now, lastHit)
      case 'db_stale':
        return rule2DbStale(worst, canaries, now, lastHit)
      case 'throttled':
        return rule2Throttled(worst, canaries, now, lastHit)
      case 'rotation_stalled':
        return rule2RotationStalled(worst, canaries, now, lastHit)
      case 'renewal_stalled':
        return rule2RenewalStalled(worst, canaries, now, lastHit)
      case 'upgrade_in_progress':
        return rule2UpgradeInProgress(worst, canaries, now, lastHit)
      case 'agent_out_of_date':
        return rule2AgentOutOfDate(worst, canaries, now, lastHit)
    }
  }

  if (visitors.length > 0) return rule3(visitors, canaries, range)

  return rule4(canaries, now, lastHit)
}
