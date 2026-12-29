import { describe, expect, it } from 'vitest'
import quietFixture from '../../dev/fixtures/quiet.json'
import silentFixture from '../../dev/fixtures/silent.json'
import nightFixture from '../../dev/fixtures/night.json'
import { computeSentence, plainText } from './index'
import type { Canary, LastHit, Visitor } from '../types'
import { CANARY_BASE } from '../../test/canaryBase'

const quiet = quietFixture as {
  canaries: { canaries: Canary[] }
  visitors: { visitors: Visitor[] }
  trace: { now: string; last_hit: LastHit | null }
}
const silent = silentFixture as typeof quiet
const night = nightFixture as typeof quiet

describe('rule 1 -- a sweep with still_arriving (night fixture)', () => {
  it('hero: One address is walking the cage.', () => {
    const s = computeSentence(night.canaries.canaries, night.visitors.visitors, '14d', night.trace.now)
    expect(s.rule).toBe(1)
    expect(plainText(s.hero)).toBe('One address is walking the cage.')
  })

  it('sub matches NIGHT_SUB from gen.py, minus the mikroview pointer (#229)', () => {
    const s = computeSentence(night.canaries.canaries, night.visitors.visitors, '14d', night.trace.now)
    expect(plainText(s.sub)).toBe(
      '203.0.113.42 has reached all four canaries in nine minutes — ssh, then mysql, default passwords — ' +
        'and is still arriving. Three more visitors in the fortnight. Nothing here blocks.',
    )
  })

  it('colours the ip and the count clause', () => {
    const s = computeSentence(night.canaries.canaries, night.visitors.visitors, '14d', night.trace.now)
    expect(s.sub.find((seg) => seg.text === '203.0.113.42')?.cls).toBe('ip')
    expect(s.sub.some((seg) => seg.bold && seg.text.includes('nine minutes'))).toBe(true)
  })
})

describe('rule 2 -- any silent canary (silent fixture)', () => {
  it('hero: Quiet for 23 days — but canary-iot is silent.', () => {
    const s = computeSentence(silent.canaries.canaries, silent.visitors.visitors, '14d', silent.trace.now, silent.trace.last_hit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe('Quiet for 23 days — but canary-iot is silent.')
  })

  it('sub matches SILENT_SUB from gen.py', () => {
    const s = computeSentence(silent.canaries.canaries, silent.visitors.visitors, '14d', silent.trace.now, silent.trace.last_hit)
    expect(plainText(s.sub)).toBe(
      'Its last heartbeat was 21:58:19, six minutes ago; it phones home every minute. A silent agent is not the ' +
        'quiet we want — the host may be down, or its firewall rule on the router may have moved. The other three are fine.',
    )
  })

  it('the day count is bold and --ok', () => {
    const s = computeSentence(silent.canaries.canaries, silent.visitors.visitors, '14d', silent.trace.now, silent.trace.last_hit)
    const days = s.hero.find((seg) => seg.text === '23 days')
    expect(days?.bold).toBe(true)
    expect(days?.cls).toBe('ok')
  })

  it('with no last_hit the hero is only the silence, never "Quiet for 0 days"', () => {
    const s = computeSentence(silent.canaries.canaries, silent.visitors.visitors, '14d', silent.trace.now, null)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe('Nothing has touched a canary — but canary-iot is silent.')
  })
})

describe('rule 3 -- visitors in range, none tonight (hand-built)', () => {
  const canaries: Canary[] = [
    { id: 'canary-lan', name: 'canary-lan', ...CANARY_BASE, lane: 'lan', ports: 'ssh 22 · http 80', status: 'ok', last_heartbeat_at: null, hits: 3 },
    { id: 'canary-srv', name: 'canary-srv', ...CANARY_BASE, lane: 'srv', ports: 'ssh 22 · ftp 21', status: 'ok', last_heartbeat_at: null, hits: 1 },
  ]
  const visitors: Visitor[] = [
    {
      source_ip: '203.0.113.9',
      kind: 'sweep',
      first_at: '2026-09-10T10:00:00Z',
      last_at: '2026-09-10T10:05:00Z',
      hits: 2,
      canaries: [
        { id: 'canary-lan', hits: 1 },
        { id: 'canary-srv', hits: 1 },
      ],
      services: ['ssh'],
      tried: ['root / root'],
      clients: [],
      latest_client: '',
      still_arriving: false,
    },
    {
      source_ip: '198.51.100.4',
      kind: 'touch',
      first_at: '2026-09-11T03:00:00Z',
      last_at: '2026-09-11T03:00:00Z',
      hits: 1,
      canaries: [{ id: 'canary-srv', hits: 1 }],
      services: ['ftp'],
      tried: ['anonymous / (empty)'],
      clients: [],
      latest_client: '',
      still_arriving: false,
    },
  ]
  const now = '2026-09-12T00:00:00Z'

  it('picks rule 3 when visitors exist but none is a still-arriving sweep', () => {
    const s = computeSentence(canaries, visitors, '14d', now)
    expect(s.rule).toBe(3)
  })

  it('hero: N visitors in the fortnight, none tonight.', () => {
    const s = computeSentence(canaries, visitors, '14d', now)
    expect(plainText(s.hero)).toBe('Two visitors in the fortnight, none tonight.')
  })

  it('one line per kind present', () => {
    const s = computeSentence(canaries, visitors, '14d', now)
    const text = plainText(s.sub)
    expect(text).toContain('One address swept all two canaries on Thursday.')
    expect(text).toContain('198.51.100.4 touched canary-srv :21, once.')
  })
})

describe('rule 4 -- nothing (quiet fixture)', () => {
  it('hero: Quiet for 23 days.', () => {
    const s = computeSentence(quiet.canaries.canaries, quiet.visitors.visitors, '14d', quiet.trace.now, quiet.trace.last_hit)
    expect(s.rule).toBe(4)
    expect(plainText(s.hero)).toBe('Quiet for 23 days.')
  })

  it('sub built from last_hit, no "cleared with a note" clause', () => {
    const s = computeSentence(quiet.canaries.canaries, quiet.visitors.visitors, '14d', quiet.trace.now, quiet.trace.last_hit)
    expect(plainText(s.sub)).toBe(
      'Nothing has touched a canary since Thu 13 Aug — one touch on canary-guest :23 from 198.51.100.200. ' +
        'The four canaries have phoned home every minute since; the newest heartbeat was three seconds ago.',
    )
  })

  it('last_hit null: shortest wording, no date to build a day count or a since-clause from', () => {
    const s = computeSentence(quiet.canaries.canaries, quiet.visitors.visitors, '14d', quiet.trace.now, null)
    expect(s.rule).toBe(4)
    expect(plainText(s.hero)).toBe('Nothing has ever touched a canary.')
    expect(plainText(s.sub)).toBe(
      'The four canaries have phoned home every minute since; the newest heartbeat was three seconds ago.',
    )
  })
})

describe('rule 4 -- empty fleet, zero canaries enrolled (hand-built)', () => {
  it('hero: No canaries are enrolled yet, with no sub line, and does not throw', () => {
    const s = computeSentence([], [], '14d', '2026-09-12T00:00:00Z')
    expect(s.rule).toBe(4)
    expect(plainText(s.hero)).toBe('No canaries are enrolled yet.')
    expect(s.sub).toEqual([])
  })
})

// issue #45 -- the health states that widen rule 2's slot. Hand-built
// like rule 3 and status.test.ts's ranking cases: no fixture covers the
// new states yet, and building canaries directly isolates the copy and
// the ranking from fixture detail.
describe('rule 2 -- issue #45 health states (hand-built)', () => {
  function canary(id: string, status: Canary['status'], extra: Partial<Canary> = {}): Canary {
    return {
      id,
      name: id,
      ...CANARY_BASE,
      lane: 'lan',
      ports: 'ssh 22',
      status,
      last_heartbeat_at: '2026-09-05T22:04:00Z',
      hits: 0,
      ...extra,
    }
  }
  // Same 23-day quiet story shape the quiet/silent fixtures carry.
  const lastHit: LastHit = {
    at: '2026-08-13T21:14:09Z',
    visitor: '198.51.100.200',
    canary: 'canary-guest',
    port: 23,
    service: 'telnet',
    kind: 'touch',
  }
  const now = '2026-09-05T22:04:31Z'
  const fleet = (bad: Canary): Canary[] => [canary('canary-lan', 'ok'), canary('canary-srv', 'ok'), bad, canary('canary-guest', 'ok')]

  it('token conflict: hero and sub', () => {
    const bad = canary('canary-iot', 'token_conflict', { token_conflict_for_s: 300 })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe("Quiet for 23 days — but canary-iot's revoked token came back.")
    expect(plainText(s.sub)).toBe(
      'It was presented five minutes ago, while its successor was already active. Either the credential was ' +
        'stolen and the thief rotated first, or two boxes share one identity. Look at the box now. The other three are fine.',
    )
    expect(s.sub.find((seg) => seg.text === 'five minutes ago')?.bold).toBe(true)
    expect(s.sub.find((seg) => seg.text === 'Look at the box now.')?.bold).toBe(true)
  })

  // Issue #46: #45's self_test_failed state gets rule 2's own copy,
  // shaped like rule2Throttled per the brief.
  it('self-test failed: hero and sub name the failed services and the time', () => {
    const bad = canary('canary-iot', 'self_test_failed', {
      last_self_test_at: '2026-09-05T04:00:00Z',
      last_self_test_passed: false,
      self_test_failed_services: ['vnc', 'ntp'],
    })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe('Quiet for 23 days — but canary-iot failed its self-test.')
    expect(plainText(s.sub)).toBe(
      "Birdcage tried its own door at 04:00 and vnc, ntp didn't answer the way a canary must — a real visitor " +
        'would get the same silence, so those ports are catching nothing right now. Go and see why. The other ' +
        'three are fine.',
    )
    expect(s.sub.find((seg) => seg.text === '04:00')?.bold).toBe(true)
    expect(s.sub.find((seg) => seg.text === 'Go and see why.')?.bold).toBe(true)
  })

  // Backend commit 89c56f7: a scanner's failed run leaves
  // self_test_failed_services empty and fills last_run instead -- the
  // one field only a scanner ever carries (ADR-0012 decision 6), the
  // same signal tileStatus.ts already uses to branch on kind.
  it('self-test failed, scanner kind (last_run present): names the stalled stage, never port wording', () => {
    const bad = canary('canary-scan', 'self_test_failed', {
      self_test_failed_services: [],
      last_run: { verdict: 'fail', last_stage: 'collected', reason: 'grype exited 1', ended_at: now },
    })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe('Quiet for 23 days — but canary-scan failed its self-test.')
    expect(plainText(s.sub)).toContain('Scan target failed — last stage order received (grype exited 1)')
    expect(plainText(s.sub)).toContain('check the scanner')
    expect(plainText(s.sub)).not.toContain('silent port')
    expect(plainText(s.sub)).not.toContain('catching nothing')
  })

  it('not delivering: hero and sub', () => {
    const bad = canary('canary-iot', 'not_delivering', { not_delivering: true })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe('Quiet for 23 days — but canary-iot is not delivering.')
    expect(plainText(s.sub)).toBe(
      "Its heartbeats arrive on time, but its agent can't read OpenCanary's log, so whatever the canary catches " +
        'never reaches this page — which would read just the same if the canary were catching someone right now. ' +
        'Check the agent on the box. The other three are fine.',
    )
  })

  // Issue #132: opencanary_down gets rule 2's own copy, distinct from
  // not_delivering's -- the agent itself is still heartbeating, only
  // the honeypot it watches has stopped answering.
  it('opencanary down: hero and sub', () => {
    const bad = canary('canary-iot', 'opencanary_down')
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe("Quiet for 23 days — but canary-iot's OpenCanary is not answering.")
    expect(plainText(s.sub)).toBe(
      "The agent's own heartbeat is still arriving, but its port probe found nothing answering on OpenCanary’s " +
        'side — the honeypot itself has stopped, even though the box it runs on has not. Check OpenCanary on the ' +
        'box. The other three are fine.',
    )
    expect(s.sub.find((seg) => seg.text === 'Check OpenCanary on the box.')?.bold).toBe(true)
  })

  // Issue #45, owner-ratified 2026-09-25: hits_merged gets rule 2's own
  // copy, naming the collision count and the check-the-box next step.
  it('hits merged: hero and sub', () => {
    const bad = canary('canary-iot', 'hits_merged', { event_id_collisions: 2 })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe('Quiet for 23 days — but canary-iot merged two hits.')
    expect(plainText(s.sub)).toBe(
      'Two log lines carried the same event id, so one hit was folded into another. OpenCanary cannot do this ' +
        'on a running clock, so something on the box changed: check its clock, that only one OpenCanary runs, ' +
        'and that the log rotates by rename. The other three are fine.',
    )
    expect(
      s.sub.find((seg) => seg.text === 'check its clock, that only one OpenCanary runs, and that the log rotates by rename.')
        ?.bold,
    ).toBe(true)
  })

  // ADR-0012 Part B (#130): certificate_expired says why not_delivering
  // is on when the agent's own log-read report did not.
  it('not delivering: certificate expired names that cause instead of the log read', () => {
    const bad = canary('canary-iot', 'not_delivering', { not_delivering: true, certificate_expired: true })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(plainText(s.sub)).toBe(
      "Its certificate expired before the agent renewed it, so it can no longer authenticate to birdcage — " +
        'whatever the canary catches never reaches this page. Check the agent on the box. The other three are fine.',
    )
  })

  // ADR-0012 decision 10 (#116): db_stale gets its own rule 2 copy,
  // shaped like rule2Throttled -- named hours, next action, "others fine".
  it('db_stale: hero and sub name the hours and the next action', () => {
    const bad = canary('canary-iot', 'db_stale', {
      db_refresh: { failing_since: '2026-09-04T22:04:31Z', last_error: 'dial tcp: i/o timeout' },
    })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe("Quiet for 23 days — but canary-iot's vulnerability database has gone stale.")
    expect(plainText(s.sub)).toBe(
      'Its refresh has been failing for 24 hours. It is still scanning on the last database it could fetch, so ' +
        'a scan on it may be missing anything found since. Check the scanner can reach the vulnerability ' +
        'database mirror. The other three are fine.',
    )
    expect(s.sub.find((seg) => seg.text === '24 hours')?.bold).toBe(true)
  })

  it('throttled: hero and sub, delay not loss', () => {
    const bad = canary('canary-iot', 'throttled', { throttled_for_s: 120 })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe('Quiet for 23 days — but canary-iot is throttled.')
    expect(plainText(s.sub)).toBe(
      'It crossed its rate limit two minutes ago and birdcage refused part of what it sent — delay, not loss: ' +
        'the events wait in its log. Either its agent is broken, or that box is under an attack larger than ' +
        'anything planned for. Go and see which. The other three are fine.',
    )
  })

  it('rotation stalled, not escalated: names the issued, unused token', () => {
    const bad = canary('canary-iot', 'rotation_stalled', { rotation_stalled: true, rotation_stalled_for_s: 1200 })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe("Quiet for 23 days — but canary-iot's token rotation has stalled.")
    expect(plainText(s.sub)).toBe(
      "Birdcage issued it a fresh token 20 minutes ago and the agent hasn't picked it up. It still phones home " +
        'every minute on the old token — nothing is being missed, but a protection has quietly lapsed. ' +
        'Check the agent. The other three are fine.',
    )
  })

  it('rotation stalled, escalated: claims only what both triggers make true', () => {
    const bad = canary('canary-iot', 'rotation_stalled', {
      rotation_stalled: true,
      rotation_stalled_for_s: 93600,
      rotation_stalled_escalated: true,
    })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    const text = plainText(s.sub)
    expect(text).toContain("It hasn't completed a rotation in over a day.")
    expect(text).not.toContain('fresh token')
    expect(text).toContain('nothing is being missed')
  })

  it('durations past the hour read in hours, not minutes', () => {
    const bad = canary('canary-iot', 'token_conflict', { token_conflict_for_s: 72000 })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(plainText(s.sub)).toContain('It was presented 20 hours ago')
  })

  // ADR-0012 Part B (issue #130): credential_conflict is ranked with
  // token_conflict (same red severity), the same live credential --
  // certificate or token -- seen from two addresses at once. The API's
  // `credential_conflict` object names the two source addresses and/or
  // the two agent build versions seen; the ADR's own sentence is used
  // verbatim when addresses are present.
  it('credential conflict: names the two addresses the ADR asks for', () => {
    const bad = canary('canary-iot', 'credential_conflict', { credential_conflict: { addresses: ['198.51.100.1', '198.51.100.2'] } })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe("Quiet for 23 days — but canary-iot's credential is live in two places at once.")
    expect(plainText(s.sub)).toBe(
      'credential in use from two addresses: 198.51.100.1 and 198.51.100.2. A copy of its key may be in use elsewhere, ' +
        'or the node itself moved address. Revoke the node and re-enrol it. The other three are fine.',
    )
    expect(s.sub.find((seg) => seg.text === '198.51.100.1')?.bold).toBe(true)
    expect(s.sub.find((seg) => seg.text === '198.51.100.2')?.bold).toBe(true)
    expect(s.sub.find((seg) => seg.text === 'Revoke the node and re-enrol it.')?.bold).toBe(true)
  })

  it('credential conflict: names the two build versions when only they are sent', () => {
    const bad = canary('canary-iot', 'credential_conflict', { credential_conflict: { versions: ['1.0.0', '0.9.9'] } })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(plainText(s.sub)).toContain('credential in use from two builds: 1.0.0 and 0.9.9.')
    expect(plainText(s.sub)).not.toMatch(/\d+\.\d+\.\d+\.\d+ and \d/)
  })

  it('credential conflict: bare sentence when neither addresses nor versions are sent', () => {
    const bad = canary('canary-iot', 'credential_conflict', {})
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(plainText(s.sub)).toContain('Its credential is in use from two places at once.')
  })

  it('credential conflict outranks silent, tied with token conflict', () => {
    const s = computeSentence(
      [
        canary('canary-iot', 'silent', { silent_for_s: 372 }),
        canary('canary-srv', 'credential_conflict', { credential_conflict: { addresses: ['198.51.100.1', '198.51.100.2'] } }),
      ],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(s.hero)).toContain("canary-srv's credential is live in two places at once")
  })

  // ADR-0012 Part B: renewal_stalled is rotation_stalled's certificate
  // twin, same shape, same degraded severity.
  it('renewal stalled: names the certificate past its renewal point', () => {
    const bad = canary('canary-iot', 'renewal_stalled', { renewal_stalled: true, renewal_stalled_for_s: 1200 })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe("Quiet for 23 days — but canary-iot's certificate renewal has stalled.")
    expect(plainText(s.sub)).toBe(
      "Its certificate passed its renewal point 20 minutes ago and the agent hasn't renewed it. It still phones " +
        'home every minute on the old certificate — nothing is being missed yet, but it will stop working once ' +
        "the certificate expires. Check the agent can reach birdcage's ingest listener. The other three are fine.",
    )
  })

  it('renewal stalled is ranked with rotation stalled, both outrank pending', () => {
    const s = computeSentence(
      [canary('canary-lan', 'pending'), canary('canary-srv', 'renewal_stalled', { renewal_stalled: true, renewal_stalled_for_s: 1200 })],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(s.hero)).toContain("canary-srv's certificate renewal has stalled")
  })

  // Issue #54: birdcage's own comparison of the agent's build against
  // its own stamped version, ranked between renewal_stalled and pending.
  it('agent out of date: hero and sub name the running and current versions, dropping the commit', () => {
    const bad = canary('canary-iot', 'agent_out_of_date', {
      agent_version: '0.1.0+2ea21b94',
      birdcage_version: '0.1.1+edc3691a',
    })
    const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe("Quiet for 23 days — but canary-iot's agent has fallen behind.")
    expect(plainText(s.sub)).toBe(
      'It is running 0.1.0; birdcage is on 0.1.1. Nothing is being missed by the old build, but a protection ' +
        'has quietly lapsed. Its own page says how to get the upgrade command. The other three are fine.',
    )
    expect(s.sub.find((seg) => seg.text === '0.1.0')?.bold).toBe(true)
    expect(s.sub.some((seg) => seg.text.includes('2ea21b94'))).toBe(false)
  })

  // Issue #54 (owner, 2026-09-27): the upgrade window, ranked straight
  // before agent_out_of_date.
  it('upgrade in progress: hero and sub name when the old agent has to be gone by', () => {
    const s = computeSentence(
      fleet(canary('canary-iot', 'upgrade_in_progress', { upgrade_window_until: '2026-09-20T09:18:02Z' })),
      [],
      '14d',
      now,
      lastHit,
    )
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toBe('Quiet for 23 days — but canary-iot is being upgraded.')
    expect(plainText(s.sub)).toBe(
      'The old agent has until 09:18 to go offline; until then, both builds reporting on one credential is ' +
        'expected. The other three are fine.',
    )
  })

  it('upgrade in progress outranks agent out of date and is outranked by renewal stalled', () => {
    const over = computeSentence(
      [
        canary('canary-lan', 'agent_out_of_date', { agent_version: '0.1.0', birdcage_version: '0.1.1' }),
        canary('canary-srv', 'upgrade_in_progress', { upgrade_window_until: '2026-09-20T09:18:02Z' }),
      ],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(over.hero)).toContain('canary-srv is being upgraded')
    const under = computeSentence(
      [
        canary('canary-lan', 'upgrade_in_progress'),
        canary('canary-srv', 'renewal_stalled', { renewal_stalled: true, renewal_stalled_for_s: 1200 }),
      ],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(under.hero)).toContain("canary-srv's certificate renewal has stalled")
  })

  it('agent out of date is ranked between renewal stalled and pending', () => {
    const s = computeSentence(
      [
        canary('canary-lan', 'pending'),
        canary('canary-srv', 'agent_out_of_date', { agent_version: '0.1.0', birdcage_version: '0.1.1' }),
      ],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(s.hero)).toContain("canary-srv's agent has fallen behind")

    const outranked = computeSentence(
      [
        canary('canary-lan', 'agent_out_of_date', { agent_version: '0.1.0', birdcage_version: '0.1.1' }),
        canary('canary-srv', 'renewal_stalled', { renewal_stalled: true, renewal_stalled_for_s: 1200 }),
      ],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(outranked.hero)).toContain("canary-srv's certificate renewal has stalled")
  })

  it('with no last_hit the opener is the contrast alone, as rule 2 already does', () => {
    const bad = canary('canary-iot', 'throttled', { throttled_for_s: 120 })
    const s = computeSentence(fleet(bad), [], '14d', now, null)
    expect(plainText(s.hero)).toBe('Nothing has touched a canary — but canary-iot is throttled.')
  })

  it('a still-arriving sweep outranks every health state, as it already outranked silent', () => {
    const bad = canary('canary-iot', 'token_conflict', { token_conflict_for_s: 300 })
    const sweep: Visitor = {
      source_ip: '203.0.113.42',
      kind: 'sweep',
      first_at: '2026-09-05T21:55:00Z',
      last_at: '2026-09-05T22:04:00Z',
      hits: 7,
      canaries: [{ id: 'canary-lan', hits: 2 }],
      services: ['ssh'],
      tried: ['root / root'],
      clients: [],
      latest_client: '',
      still_arriving: true,
    }
    const s = computeSentence(fleet(bad), [sweep], '14d', now, lastHit)
    expect(s.rule).toBe(1)
  })

  it('a health state outranks the visitor recap, as silent already did', () => {
    const bad = canary('canary-iot', 'rotation_stalled', { rotation_stalled: true, rotation_stalled_for_s: 1200 })
    const touch: Visitor = {
      source_ip: '198.51.100.4',
      kind: 'touch',
      first_at: '2026-09-05T03:00:00Z',
      last_at: '2026-09-05T03:00:00Z',
      hits: 1,
      canaries: [{ id: 'canary-srv', hits: 1 }],
      services: ['ssh'],
      tried: ['root / root'],
      clients: [],
      latest_client: '',
      still_arriving: false,
    }
    const s = computeSentence(fleet(bad), [touch], '14d', now, lastHit)
    expect(s.rule).toBe(2)
    expect(plainText(s.hero)).toContain('token rotation has stalled')
  })

  it('token conflict outranks silent; silent keeps its own copy over lesser states', () => {
    const conflicted = computeSentence(
      [canary('canary-iot', 'silent', { silent_for_s: 372 }), canary('canary-srv', 'token_conflict', { token_conflict_for_s: 300 })],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(conflicted.hero)).toContain("canary-srv's revoked token came back")

    const silenced = computeSentence(
      [
        canary('canary-lan', 'not_delivering', { not_delivering: true }),
        canary('canary-iot', 'silent', { silent_for_s: 372 }),
        canary('canary-srv', 'rotation_stalled', { rotation_stalled: true, rotation_stalled_for_s: 1200 }),
      ],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(silenced.hero)).toContain('canary-iot is silent.')
  })

  it('not delivering outranks throttled', () => {
    const s = computeSentence(
      [canary('canary-lan', 'throttled', { throttled_for_s: 120 }), canary('canary-srv', 'not_delivering', { not_delivering: true })],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(s.hero)).toContain('canary-srv is not delivering.')
  })

  it('not delivering outranks self-test failed', () => {
    const s = computeSentence(
      [
        canary('canary-lan', 'self_test_failed', { self_test_failed_services: ['vnc'] }),
        canary('canary-srv', 'not_delivering', { not_delivering: true }),
      ],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(s.hero)).toContain('canary-srv is not delivering.')
  })

  it('self-test failed outranks throttled', () => {
    const s = computeSentence(
      [
        canary('canary-lan', 'throttled', { throttled_for_s: 120 }),
        canary('canary-srv', 'self_test_failed', { self_test_failed_services: ['vnc'] }),
      ],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(s.hero)).toContain('canary-srv failed its self-test.')
  })

  it('"the other N are fine" is earned: absent when another canary is not ok', () => {
    const s = computeSentence(
      [
        canary('canary-iot', 'token_conflict', { token_conflict_for_s: 300 }),
        canary('canary-srv', 'throttled', { throttled_for_s: 120 }),
        canary('canary-lan', 'ok'),
      ],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(s.hero)).toContain('revoked token came back')
    expect(plainText(s.sub)).not.toContain('The other')
  })

  it('a fleet of one has no others to vouch for', () => {
    const s = computeSentence([canary('canary-iot', 'throttled', { throttled_for_s: 120 })], [], '14d', now, lastHit)
    expect(plainText(s.sub)).not.toContain('The other')
    expect(plainText(s.sub)).toContain('Go and see which.')
  })

  it('a fleet of two says "is", not "are"', () => {
    const s = computeSentence(
      [canary('canary-iot', 'throttled', { throttled_for_s: 120 }), canary('canary-srv', 'ok')],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(s.sub)).toContain('The other one is fine.')
  })

  // Issue #47 steps 7-9: rule 2's switch has no case for 'pending' --
  // #45's own "hero-sentence prose is a separate design call" applies
  // here too, so a fleet whose only issue is one pending canary falls
  // through to rule 4's ordinary quiet story, not a fault sentence. The
  // dashboard tile still says "pending" (Tiles.svelte); this pins that
  // the hero voice deliberately does not, until that copy is written.
  it('a lone pending canary does not trigger rule 2', () => {
    const s = computeSentence([canary('canary-iot', 'pending')], [], '14d', now, lastHit)
    expect(s.rule).toBe(4)
  })

  it('rotation stalled still outranks pending', () => {
    const s = computeSentence(
      [
        canary('canary-lan', 'pending'),
        canary('canary-srv', 'rotation_stalled', { rotation_stalled: true, rotation_stalled_for_s: 1200 }),
      ],
      [],
      '14d',
      now,
      lastHit,
    )
    expect(plainText(s.hero)).toContain("canary-srv's token rotation has stalled")
  })

  // Gap closed for #45: "all quiet" (rule 4) must never render while any
  // agent is in one of status.ts's alarm tiers -- kind 'silent' and kind
  // 'critical' (token_conflict, credential_conflict, not_delivering,
  // hits_merged, self_test_failed, db_stale, throttled). status.ts's kind 'degraded'
  // (rotation_stalled, renewal_stalled) is a separate, softer tier and
  // is already covered above ("still outranks pending" etc.), not here.
  // Table-driven so a future alarm-tier state added to status.ts without
  // a matching row here is a visible gap, not a silent one.
  describe('"all quiet" never renders while an agent is in an alarm-tier state', () => {
    const alarmStates: [string, Canary['status'], Partial<Canary>][] = [
      ['silent', 'silent', { silent_for_s: 372 }],
      ['token_conflict', 'token_conflict', { token_conflict_for_s: 300 }],
      [
        'credential_conflict',
        'credential_conflict',
        { credential_conflict: { addresses: ['198.51.100.1', '198.51.100.2'] } },
      ],
      ['not_delivering', 'not_delivering', { not_delivering: true }],
      [
        'not_delivering (certificate_expired)',
        'not_delivering',
        { not_delivering: true, certificate_expired: true },
      ],
      ['hits_merged', 'hits_merged', { event_id_collisions: 2 }],
      ['self_test_failed', 'self_test_failed', { self_test_failed_services: ['vnc'] }],
      [
        'db_stale',
        'db_stale',
        { db_refresh: { failing_since: '2026-09-04T22:04:31Z', last_error: 'dial tcp: i/o timeout' } },
      ],
      ['throttled', 'throttled', { throttled_for_s: 120 }],
    ]

    it.each(alarmStates)(
      '%s with no recent hits: hero is not rule 4 (all quiet)',
      (_label, status, extra) => {
        const bad = canary('canary-iot', status, extra)
        const s = computeSentence(fleet(bad), [], '14d', now, lastHit)
        expect(s.rule).not.toBe(4)
      },
    )

    it('several agents, only one alarm-tier: still not rule 4', () => {
      const s = computeSentence(
        [
          canary('canary-lan', 'ok'),
          canary('canary-srv', 'ok'),
          canary('canary-iot', 'self_test_failed', { self_test_failed_services: ['vnc'] }),
          canary('canary-guest', 'ok'),
          canary('canary-extra', 'ok'),
        ],
        [],
        '14d',
        now,
        lastHit,
      )
      expect(s.rule).not.toBe(4)
    })
  })
})

// #357: every "in the {range}" figure is the range's total, not the rows held.
// The ruling's sections 3 and 4: computeSentence takes a new last argument,
// visitorTotal; missing, equal or below the rows it counts the rows.
describe('visitor total (#357)', () => {
  const lanCanaries: Canary[] = [
    { id: 'canary-lan', name: 'canary-lan', ...CANARY_BASE, lane: 'lan', ports: 'ssh 22 · http 80', status: 'ok', last_heartbeat_at: null, hits: 3 },
    { id: 'canary-srv', name: 'canary-srv', ...CANARY_BASE, lane: 'srv', ports: 'ssh 22 · ftp 21', status: 'ok', last_heartbeat_at: null, hits: 1 },
  ]
  const touch = (ip: string, day: number): Visitor => ({
    source_ip: ip,
    kind: 'touch',
    first_at: `2026-09-${day}T03:00:00Z`,
    last_at: `2026-09-${day}T03:00:00Z`,
    hits: 1,
    canaries: [{ id: 'canary-srv', hits: 1 }],
    services: ['ftp'],
    tried: ['anonymous / (empty)'],
    clients: [],
    latest_client: '',
    still_arriving: false,
  })
  const rows = (n: number) => Array.from({ length: n }, (_, i) => touch(`198.51.100.${i + 1}`, 10 + i))
  const now = '2026-09-14T00:00:00Z'
  const hero = (r: Visitor[], total?: number) => plainText(computeSentence(lanCanaries, r, '14d', now, null, total).hero)
  const sub = (r: Visitor[], total?: number) => plainText(computeSentence(lanCanaries, r, '14d', now, null, total).sub)

  describe('rule 3', () => {
    it('3 rows, total 250: the hero says 250', () => {
      expect(hero(rows(3), 250)).toBe('250 visitors in the fortnight, none tonight.')
    })

    it('3 rows, total 250: the sub is the one with no total', () => {
      expect(sub(rows(3), 250)).toBe(sub(rows(3)))
    })

    it('3 rows, total 250: still rule 3', () => {
      expect(computeSentence(lanCanaries, rows(3), '14d', now, null, 250).rule).toBe(3)
    })

    it.each([
      ['undefined', undefined],
      ['equal (3)', 3],
      ['smaller (2)', 2],
    ])('3 rows, total %s: Three visitors, as today', (_name, total) => {
      expect(hero(rows(3), total)).toBe('Three visitors in the fortnight, none tonight.')
    })

    it('1 row, no total: One visitor in the fortnight', () => {
      expect(hero(rows(1))).toMatch(/^One visitor in the fortnight, none tonight\./)
    })
  })

  describe('rule 1', () => {
    const arriving = () => night.visitors.visitors
    const more = (r: Visitor[], total?: number) =>
      plainText(computeSentence(night.canaries.canaries, r, '14d', night.trace.now, null, total).sub)

    it('4 rows, total 250: 249 more visitors', () => {
      expect(arriving()).toHaveLength(4)
      const s = computeSentence(night.canaries.canaries, arriving(), '14d', night.trace.now, null, 250)
      expect(s.rule).toBe(1)
      expect(plainText(s.sub)).toContain('and is still arriving. 249 more visitors in the fortnight. ')
    })

    it.each([
      ['4', 4],
      ['undefined', undefined],
    ])('4 rows, total %s: Three more visitors, as today', (_name, total) => {
      expect(more(arriving(), total)).toContain('Three more visitors in the fortnight. ')
    })

    it('2 rows (the sweep arriving), no total: One more visitor', () => {
      expect(more(arriving().slice(0, 2))).toContain('One more visitor in the fortnight. ')
    })
  })
})
