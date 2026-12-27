import { describe, expect, it } from 'vitest'
import { buildEventRows, computeDroppedOutRow, computeEventRow, computeEventsHeading, type EventAction } from './eventRow'
import { plainText } from './types'
import { canaryHref } from '../route'
import type { Canary, Visitor, VisitorKind } from '../types'
import { CANARY_BASE } from '../../test/canaryBase'

// Hand-built canaries and visitors (like rules.test.ts's rule-3 and issue #45
// blocks) so each test isolates one branch of eventRow's decision logic from
// fixture noise -- night.json only carries one visitor per kind, with fixed
// timestamps that can't show the still-arriving / day-boundary / interval
// edges below.

const canaries: Canary[] = [
  { id: 'canary-lan', name: 'canary-lan', ...CANARY_BASE, lane: 'lan', ports: 'ssh 22 · http 80 · smb 445', status: 'ok', last_heartbeat_at: null, hits: 0 },
  { id: 'canary-srv', name: 'canary-srv', ...CANARY_BASE, lane: 'srv', ports: 'ssh 22 · mysql 3306 · ftp 21', status: 'ok', last_heartbeat_at: null, hits: 0 },
]

function visitor(overrides: Partial<Visitor> & { kind: VisitorKind }): Visitor {
  return {
    source_ip: '203.0.113.9',
    first_at: '2026-09-12T21:00:00Z',
    last_at: '2026-09-12T21:00:00Z',
    hits: 1,
    canaries: [{ id: 'canary-lan', hits: 1 }],
    services: ['ssh'],
    tried: ['root / root'],
    clients: [],
    latest_client: '',
    still_arriving: false,
    ...overrides,
  }
}

describe('timeColumn: a different day than now', () => {
  it('uses the relative day label and the raw clock, not an elapsed-time label', () => {
    const v = visitor({ kind: 'touch', first_at: '2026-09-10T03:18:40Z', last_at: '2026-09-10T03:18:40Z' })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:31Z')
    expect(row.time.primary).toBe('2 days ago')
    expect(row.time.small).toBe('03:18:40')
  })
})

describe('timeColumn: a still-arriving sweep, same day', () => {
  it('shows "N m · still arriving", not an elapsed-time label', () => {
    const v = visitor({ kind: 'sweep', still_arriving: true, first_at: '2026-09-12T21:55:00Z', last_at: '2026-09-12T22:04:00Z' })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(row.time.primary).toBe('22:04:00')
    expect(row.time.small).toBe('9 m · still arriving')
  })
})

describe('timeColumn: a repeat visitor, same day', () => {
  it('counts calendar nights between first and last contact, inclusive', () => {
    // Sep 10 -> Sep 12 is 2 calendar days apart, so 3 nights running.
    const v = visitor({ kind: 'repeat', first_at: '2026-09-10T08:00:00Z', last_at: '2026-09-12T22:04:00Z' })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(row.time.primary).toBe('22:04:00')
    expect(row.time.small).toBe('3 nights · on schedule')
  })
})

describe('timeColumn: elapsed time (touch/inside/sweep-not-still-arriving), same day', () => {
  it('well under the rounding threshold shows minutes', () => {
    const v = visitor({ kind: 'touch', last_at: '2026-09-12T21:52:00Z' })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(row.time.small).toBe('12 m ago')
  })

  it('45 minutes rounds up to 1 hour, crossing the hours>=1 threshold', () => {
    // Math.round(45/60) = Math.round(0.75) = 1, so this is the real
    // boundary case: one minute later and it would already read "1 h ago".
    const v = visitor({ kind: 'touch', last_at: '2026-09-12T21:19:00Z' })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(row.time.small).toBe('1 h ago')
  })

  it('90 minutes rounds to 2 hours, not floors to 1', () => {
    const v = visitor({ kind: 'inside', last_at: '2026-09-12T20:34:00Z' })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(row.time.small).toBe('2 h ago')
  })
})

describe('whoSentence: sweep "never seen before tonight"', () => {
  it('appends the clause when still arriving and first contact was today', () => {
    const v = visitor({
      kind: 'sweep',
      still_arriving: true,
      first_at: '2026-09-12T21:55:00Z',
      last_at: '2026-09-12T22:04:00Z',
    })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(plainText(row.who)).toContain(' Never seen before tonight.')
  })

  it('omits the clause when not still arriving, even if first contact was today', () => {
    const v = visitor({
      kind: 'sweep',
      still_arriving: false,
      first_at: '2026-09-12T21:55:00Z',
      last_at: '2026-09-12T22:04:00Z',
    })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(plainText(row.who)).not.toContain('Never seen before tonight')
  })

  it('omits the clause when still arriving but first contact crossed a UTC day boundary', () => {
    const v = visitor({
      kind: 'sweep',
      still_arriving: true,
      first_at: '2026-09-11T23:55:00Z',
      last_at: '2026-09-12T00:04:00Z',
    })
    const row = computeEventRow(v, canaries, '2026-09-12T00:04:00Z')
    expect(plainText(row.who)).not.toContain('Never seen before tonight')
  })
})

describe('whoSentence: repeat interval arithmetic', () => {
  it('reflects hits and span for a picked example (120 min span, 4 hits -> ~40 min interval)', () => {
    // spanMinutes = round((22:00 - 20:00) / 60000) = 120
    // interval = round(120 / max(1, 4 - 1)) = round(120 / 3) = 40
    const v = visitor({
      kind: 'repeat',
      first_at: '2026-09-12T20:00:00Z',
      last_at: '2026-09-12T22:00:00Z',
      hits: 4,
      canaries: [{ id: 'canary-srv', hits: 4 }],
      services: ['mysql'],
    })
    const row = computeEventRow(v, canaries, '2026-09-12T22:00:00Z')
    expect(plainText(row.who)).toContain('every ~40 minutes')
  })
})

describe('whoSentence: inside bolds the last tried path, not the first', () => {
  it('bolds tried[tried.length - 1]', () => {
    const v = visitor({
      kind: 'inside',
      tried: ['/', '/admin', '/config'],
      canaries: [{ id: 'canary-lan', hits: 3 }],
      services: ['http'],
    })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    const bolded = row.who.find((seg) => seg.bold)
    expect(bolded?.text).toBe('/config')
  })
})

describe('whoSentence: touch credential is the part before the slash', () => {
  it('splits tried[0] on " / " and keeps only the username', () => {
    const v = visitor({
      kind: 'touch',
      tried: ['administrator / hunter2'],
      canaries: [{ id: 'canary-srv', hits: 1 }],
      services: ['ftp'],
    })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(plainText(row.who)).toContain('as administrator,')
    expect(plainText(row.who)).not.toContain('hunter2')
  })
})

describe('whoSentence: client clause', () => {
  it('appends "Said it was <client>" from the newest client', () => {
    const v = visitor({ kind: 'touch', clients: ['curl/8.5.0', 'nuclei'], latest_client: 'nuclei' })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(plainText(row.who)).toContain('Said it was nuclei.')
    expect(plainText(row.who)).not.toContain('curl/8.5.0')
    const client = row.who.find((s) => s.cls === 'client')
    expect(client?.text).toBe('nuclei')
    expect(client?.title).toBe('nuclei')
  })

  it('uses latest_client, not the last of the four oldest clients (#213)', () => {
    const v = visitor({
      kind: 'touch',
      clients: ['c-one', 'c-two', 'c-three', 'c-four'],
      latest_client: 'c-five',
    })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(plainText(row.who)).toContain('Said it was c-five.')
    expect(plainText(row.who)).not.toContain('c-four')
    expect(row.who.find((s) => s.cls === 'client')?.text).toBe('c-five')
  })

  it('omits the clause when latest_client is empty even if clients is not (#213)', () => {
    const v = visitor({ kind: 'touch', clients: ['curl/8.5.0'], latest_client: '' })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(row.who.some((s) => s.cls === 'client')).toBe(false)
  })

  it('omits the clause when clients is empty', () => {
    const v = visitor({ kind: 'touch', clients: [] })
    const row = computeEventRow(v, canaries, '2026-09-12T22:04:00Z')
    expect(plainText(row.who)).not.toContain('Said it was')
    expect(row.who.some((s) => s.cls === 'client')).toBe(false)
  })

  it('never adds the clause to a poisoner row', () => {
    const v = visitor({
      kind: 'inside',
      services: ['poisoner'],
      tried: ['llmnr'],
      clients: ['should-never-appear'],
      poisoner: { name: 'fs-lon-02', protocol: 'llmnr', mac: '52:54:00:8a:1c:3d' },
    })
    const row = computeEventRow(v, canaries, '2026-09-12T21:05:00Z')
    expect(plainText(row.who)).not.toContain('Said it was')
    expect(plainText(row.who)).not.toContain('should-never-appear')
  })
})

describe('defaultActions: one action set per kind (#168 S4: no which-device / clear-with-a-note)', () => {
  const labelsOf = (kind: VisitorKind) =>
    computeEventRow(visitor({ kind }), canaries, '2026-09-12T22:04:00Z').actions.map((a) => a.label)

  it('repeat keeps its quiet "already blocked"', () => {
    const row = computeEventRow(visitor({ kind: 'repeat' }), canaries, '2026-09-12T22:04:00Z')
    expect(row.actions.filter((a) => a.label === 'already blocked')).toEqual([{ label: 'already blocked', quiet: true }])
  })

  it.each(['sweep', 'repeat', 'inside', 'touch'] as VisitorKind[])('%s never offers "which device?" or "clear with a note"', (kind) => {
    expect(labelsOf(kind).filter((l) => /which device|clear with a note/.test(l))).toEqual([])
  })

  it.each(['sweep', 'inside', 'touch'] as VisitorKind[])('%s offers no mikroview lookback while the links are off', (kind) => {
    expect(labelsOf(kind).filter((l) => /mikroview/.test(l))).toEqual([])
  })
})

describe('computeDroppedOutRow: the helper adds no maintenance action; Events.svelte draws it (#227)', () => {
  it('offers only open, no lookback and no "mark as maintenance" (#229)', () => {
    const silent: Canary = { ...canaries[0], status: 'silent', last_heartbeat_at: '2026-09-12T21:30:00Z' }
    const labels = computeDroppedOutRow(silent).actions.map((a) => a.label)
    expect(labels).toEqual(['open canary-lan ▸'])
  })

  it('the open pill carries the canary page href (#229)', () => {
    const silent: Canary = { ...canaries[0], status: 'silent', last_heartbeat_at: '2026-09-12T21:30:00Z' }
    expect(computeDroppedOutRow(silent).actions[0].href).toBe(canaryHref('canary-lan'))
  })

  it('no row anywhere offers a mikroview lookback while the links are off (#229)', () => {
    const silent: Canary = { ...canaries[0], status: 'silent', last_heartbeat_at: '2026-09-12T21:30:00Z' }
    const kinds: VisitorKind[] = ['sweep', 'repeat', 'inside', 'touch']
    const rows = [computeDroppedOutRow(silent), ...kinds.map((kind) => computeEventRow(visitor({ kind }), canaries, '2026-09-12T22:04:00Z'))]
    for (const r of rows) expect(r.actions.map((a) => a.label).filter((l) => /mikroview/.test(l))).toEqual([])
  })
})

describe('buildEventRows: Events.svelte\'s merge-and-sort decision (#74)', () => {
  it('interleaves a dropped-out canary among visitor rows by its own timestamp, newest first', () => {
    const silent: Canary = { ...canaries[0], status: 'silent', last_heartbeat_at: '2026-09-12T21:30:00Z' }
    const others = [canaries[1]]
    const older = visitor({ kind: 'touch', last_at: '2026-09-12T21:00:00Z' })
    const newer = visitor({ kind: 'inside', last_at: '2026-09-12T22:00:00Z' })
    const rows = buildEventRows([silent, ...others], [older, newer], '2026-09-12T22:04:00Z')
    // Newest first: the 22:00 visitor, then the 21:30 dropout, then the 21:00 visitor.
    expect(rows.map((r) => r.key)).toEqual([
      `${newer.source_ip}-inside-${newer.last_at}`,
      `dropped-${silent.id}`,
      `${older.source_ip}-touch-${older.last_at}`,
    ])
  })

  it('a canary that has never sent a heartbeat sorts last, not first', () => {
    const neverHeard: Canary = { ...canaries[0], status: 'silent', last_heartbeat_at: null }
    const v = visitor({ kind: 'touch', last_at: '2026-09-12T21:00:00Z' })
    const rows = buildEventRows([neverHeard, canaries[1]], [v], '2026-09-12T22:04:00Z')
    expect(rows.map((r) => r.key)).toEqual([`${v.source_ip}-touch-${v.last_at}`, `dropped-${neverHeard.id}`])
  })

  it('no silent canaries: only visitor rows, no dropped-out row', () => {
    const v = visitor({ kind: 'touch' })
    const rows = buildEventRows(canaries, [v], '2026-09-12T22:04:00Z')
    expect(rows).toHaveLength(1)
    expect(rows[0].cls).not.toBe('k-off')
  })

  it('no visitors: only dropped-out rows, one per silent canary', () => {
    const silent: Canary = { ...canaries[0], status: 'silent', last_heartbeat_at: '2026-09-12T21:30:00Z' }
    const rows = buildEventRows([silent, canaries[1]], [], '2026-09-12T22:04:00Z')
    expect(rows).toEqual([expect.objectContaining({ key: `dropped-${silent.id}`, cls: 'k-off' })])
  })

  it('a canary silent in active_states still gets its dropped-out row when a worse state is the headline', () => {
    const conflicted: Canary = {
      ...canaries[0],
      status: 'token_conflict',
      active_states: ['token_conflict', 'silent'],
      last_heartbeat_at: '2026-09-12T21:30:00Z',
    }
    const rows = buildEventRows([conflicted, canaries[1]], [], '2026-09-12T22:04:00Z')
    expect(rows).toEqual([expect.objectContaining({ key: `dropped-${conflicted.id}`, cls: 'k-off' })])
  })
})

describe('computeEventsHeading', () => {
  it('no visitors and no silent canaries: "none", quiet line shown', () => {
    const h = computeEventsHeading(canaries, [], '14d')
    expect(plainText(h.segments)).toBe('events · 14 days · none')
    expect(h.showQuietLine).toBe(true)
  })

  it('no visitors but some silent canaries: counts them, no quiet line', () => {
    const withSilent: Canary[] = [{ ...canaries[0], status: 'silent' }, canaries[1]]
    const h = computeEventsHeading(withSilent, [], '14d')
    expect(plainText(h.segments)).toBe('events · 14 days · 1 · no visitors')
    expect(h.showQuietLine).toBe(false)
  })

  it('counts a canary silent in active_states even when a worse state is the headline', () => {
    const conflicted: Canary[] = [
      { ...canaries[0], status: 'token_conflict', active_states: ['token_conflict', 'silent'] },
      canaries[1],
    ]
    const h = computeEventsHeading(conflicted, [], '14d')
    expect(plainText(h.segments)).toBe('events · 14 days · 1 · no visitors')
  })

  it('visitors present: counts them, "newest first", no quiet line', () => {
    const v = visitor({ kind: 'touch' })
    const h = computeEventsHeading(canaries, [v], '14d')
    expect(plainText(h.segments)).toBe('events · 14 days · 1 visitors · newest first')
    expect(h.showQuietLine).toBe(false)
  })
})

// #357: the heading sits on a list, so it says how many rows it lists of how
// many there are: "100 of 250 visitors". computeEventsHeading takes a new
// last argument, visitorTotal.
describe('computeEventsHeading with a visitor total (#357)', () => {
  const rows = (n: number): Visitor[] => Array.from({ length: n }, (_, i) => visitor({ kind: 'touch', source_ip: `198.51.100.${i + 1}` }))

  it('100 rows, total 250: bold "100 of 250 visitors", then " · newest first"', () => {
    const h = computeEventsHeading(canaries, rows(100), '14d', 250)
    expect(plainText(h.segments)).toBe('events · 14 days · 100 of 250 visitors · newest first')
    expect(h.segments.find((s) => s.bold)?.text).toBe('100 of 250 visitors')
    expect(h.segments.at(-1)?.text).toBe(' · newest first')
    expect(h.showQuietLine).toBe(false)
  })

  it.each([
    ['100 (equal)', 100],
    ['undefined', undefined],
    ['50 (smaller)', 50],
  ])('100 rows, total %s: "100 visitors", as today', (_name, total) => {
    const h = computeEventsHeading(canaries, rows(100), '14d', total)
    expect(plainText(h.segments)).toBe('events · 14 days · 100 visitors · newest first')
    expect(h.segments.find((s) => s.bold)?.text).toBe('100 visitors')
  })

  it.each([
    ['0', 0],
    ['undefined', undefined],
  ])('no rows, a silent canary, total %s: "no visitors" as today', (_name, total) => {
    const withSilent: Canary[] = [{ ...canaries[0], status: 'silent' }, canaries[1]]
    const h = computeEventsHeading(withSilent, [], '14d', total)
    expect(plainText(h.segments)).toBe('events · 14 days · 1 · no visitors')
    expect(h.showQuietLine).toBe(false)
  })
})

describe('whoSentence: poisoner answered a name nobody should answer', () => {
  const poisoned = (mac: string) =>
    visitor({
      kind: 'inside',
      source_ip: '198.51.100.51',
      services: ['poisoner'],
      tried: ['llmnr'],
      poisoner: { name: 'fs-lon-02', protocol: 'llmnr', mac },
    })

  it('says what answered, for which name, and why that matters', () => {
    const row = computeEventRow(poisoned('52:54:00:8a:1c:3d'), canaries, '2026-09-12T21:05:00Z')
    expect(plainText(row.who)).toBe(
      '198.51.100.51 answered for fs-lon-02, a name nobody should answer. llmnr · 52:54:00:8a:1c:3d',
    )
  })

  it('bolds the bait name, because it is the point -- nothing should have answered for it', () => {
    const row = computeEventRow(poisoned('52:54:00:8a:1c:3d'), canaries, '2026-09-12T21:05:00Z')
    expect(row.who.find((s) => s.bold)?.text).toBe('fs-lon-02')
  })

  it('leaves the MAC out when the canary had no neighbour entry for the answerer', () => {
    // An answer from off-segment or over IPv6 has none to read
    // (internal/agent/poisoner/arp.go), which is ordinary rather than a gap.
    const row = computeEventRow(poisoned(''), canaries, '2026-09-12T21:05:00Z')
    expect(plainText(row.who)).toBe(
      '198.51.100.51 answered for fs-lon-02, a name nobody should answer. llmnr',
    )
  })

  it('is labelled with the protocol, not with the kind it shares', () => {
    // Its kind has to be "inside" -- a link-local protocol can only be
    // answered from the segment -- but "FROM INSIDE" says nothing an operator
    // can act on where "LLMNR" says which question was answered.
    for (const [protocol, label] of [
      ['llmnr', 'LLMNR'],
      ['nbt-ns', 'NBT-NS'],
      ['mdns', 'MDNS'],
    ]) {
      const v = poisoned('52:54:00:8a:1c:3d')
      v.poisoner!.protocol = protocol
      expect(computeEventRow(v, canaries, '2026-09-12T21:05:00Z').kind.label).toBe(label)
    }
  })

  it('keeps the inside rise colour, so no fifth colour enters the palette', () => {
    // ADR-0004: the palette is the four kind colours validated in round 1.
    const row = computeEventRow(poisoned('52:54:00:8a:1c:3d'), canaries, '2026-09-12T21:05:00Z')
    expect(row.cls).toBe(computeEventRow(visitor({ kind: 'inside' }), canaries, '2026-09-12T21:05:00Z').cls)
  })

  it('leaves every other visitor untouched', () => {
    // No poisoner block means the ordinary "inside" sentence, unchanged.
    const row = computeEventRow(
      visitor({ kind: 'inside', tried: ['/admin', '/etc/passwd'] }),
      canaries,
      '2026-09-12T21:05:00Z',
    )
    expect(plainText(row.who)).toContain('browsed')
    expect(row.kind.label).toBe('FROM INSIDE')
  })
})

// #245: one event row must not mix several services' details. A row names a
// port only for one service on one canary; anything else is "mixed".
describe('whoSentence: mixed rows (#245)', () => {
  const NOW = '2026-09-12T22:04:00Z'
  const fleet: Canary[] = ['fig', 'plum', 'kiwi', 'lime', 'pear'].map((name) => ({
    id: name,
    name,
    ...CANARY_BASE,
    lane: 'lan',
    ports: 'ssh 22 · ftp 21 · http 80 · telnet 23',
    status: 'ok',
    last_heartbeat_at: null,
    hits: 0,
  }))
  const on = (...ids: string[]) => ids.map((id) => ({ id, hits: 1 }))
  const who = (v: Visitor, list: Canary[] = fleet) => computeEventRow(v, list, NOW).who
  const text = (v: Visitor, list: Canary[] = fleet) => plainText(who(v, list))
  const IP = '203.0.113.9'
  const many = (n: number) => Array.from({ length: n }, (_, i) => (i === 0 ? 'ftp' : i === 1 ? 'http' : `svc${i}`))

  // Repeat arithmetic as eventRow computes it: span 3 days 2 h = 4440 min over
  // 371 hits -> round(4440 / 370) = 12; Sep 9 -> Sep 12 is 3 days apart, so 4 nights.
  const rep = (o: Partial<Visitor>) =>
    visitor({ kind: 'repeat', first_at: '2026-09-09T20:00:00Z', last_at: '2026-09-12T22:00:00Z', hits: 371, ...o })
  const EVERY = 'every ~12 minutes through the night, four nights running.'

  const inside = (o: Partial<Visitor>) => visitor({ kind: 'inside', tried: ['admin / not-a-password', '/index.html'], ...o })
  const touch = (o: Partial<Visitor>) => visitor({ kind: 'touch', tried: ['root / root'], ...o })

  const mixed: Record<string, Visitor> = {
    insideTwo: inside({ services: ['ftp', 'http'], canaries: on('fig') }),
    insideFourteen: inside({ services: many(14), canaries: on('fig') }),
    insideThree: inside({ services: many(3), canaries: on('fig') }),
    insideThreeCanaries: inside({ services: ['http'], canaries: on('fig', 'plum', 'kiwi') }),
    insideAllCanaries: inside({ services: ['http'], canaries: on('fig', 'plum', 'kiwi', 'lime', 'pear') }),
    insideNothingTried: inside({ services: ['ftp', 'http'], canaries: on('fig'), tried: [] }),
    repeatThree: rep({ services: ['ssh', 'ftp', 'http'], canaries: on('fig') }),
    repeatTwoCanaries: rep({ services: ['ssh'], canaries: on('fig', 'plum') }),
    touchTwo: touch({ services: ['ssh', 'telnet'], canaries: on('fig') }),
    touchTwoNoLogin: touch({ services: ['ssh', 'telnet'], canaries: on('fig'), tried: [] }),
    touchTwoCanaries: touch({ services: ['ssh'], canaries: on('fig', 'plum') }),
  }

  it('from inside, ftp and http on one canary: the mixed form, no port', () => {
    const t = text(mixed.insideTwo)
    expect(t).toBe(`${IP} tried two services on fig — ftp, then http. Last tried /index.html.`)
    expect(t).not.toContain(':21')
    expect(t).not.toContain(':80')
  })

  it('from inside, many services: the count in words up to nine, digits from ten, and how many are left', () => {
    expect(text(mixed.insideFourteen)).toBe(`${IP} tried 14 services on fig — ftp, then http, and 12 more. Last tried /index.html.`)
    expect(text(mixed.insideThree)).toBe(`${IP} tried three services on fig — ftp, then http, and one more. Last tried /index.html.`)
  })

  it('from inside, one service on several canaries: the canary count, "all five" when it is all of them', () => {
    expect(text(mixed.insideThreeCanaries)).toBe(`${IP} tried http on three canaries. Last tried /index.html.`)
    expect(text(mixed.insideAllCanaries)).toBe(`${IP} tried http on all five canaries. Last tried /index.html.`)
  })

  it('from inside, mixed, nothing tried: no "Last tried" and nothing dangling', () => {
    expect(text(mixed.insideNothingTried)).toBe(`${IP} tried two services on fig — ftp, then http.`)
    expect(text(mixed.insideNothingTried)).not.toContain('Last tried')
    const noNames = inside({ services: ['http'], canaries: on('fig', 'plum', 'kiwi'), tried: [] })
    expect(text(noNames)).toBe(`${IP} tried http on three canaries.`)
  })

  it('repeat without a burst: three services on one canary, and one service on two canaries', () => {
    expect(text(mixed.repeatThree)).toBe(`${IP} knocks on three services on fig ${EVERY}`)
    expect(text(mixed.repeatTwoCanaries)).toBe(`${IP} knocks on ssh on two canaries ${EVERY}`)
  })

  it('one touch: two services on one canary, with and without a login name; one service on two canaries', () => {
    expect(text(mixed.touchTwo)).toBe(`${IP} tried two services on fig — ssh, then telnet — as root, and left.`)
    expect(text(mixed.touchTwoNoLogin)).toBe(`${IP} tried two services on fig — ssh, then telnet — and left.`)
    expect(text(mixed.touchTwoCanaries)).toBe(`${IP} tried ssh on two canaries as root, and left.`)
    for (const k of ['touchTwo', 'touchTwoNoLogin', 'touchTwoCanaries']) expect(text(mixed[k])).not.toContain('once')
  })

  it('one service on one canary reads exactly as it does today', () => {
    expect(text(inside({ services: ['http'], canaries: on('fig') }))).toBe(`${IP} browsed fig :80 and tried /index.html.`)
    expect(text(rep({ services: ['ssh'], canaries: on('fig') }))).toBe(`${IP} knocks on fig :22 ${EVERY}`)
    expect(text(touch({ services: ['ssh'], canaries: on('fig') }))).toBe(`${IP} logged in to fig :22 as root, once, and left.`)
  })

  it.each(Object.keys(mixed))('mixed row %s never shows a port', (k) => {
    expect(text(mixed[k])).not.toMatch(/:\d/)
  })

  it('a mixed row with a client still ends "Said it was <client>."', () => {
    for (const k of ['insideTwo', 'repeatThree', 'touchTwo']) {
      const v = { ...mixed[k], latest_client: 'nuclei' }
      expect(text(v).endsWith(' Said it was nuclei.')).toBe(true)
      expect(who(v).find((s) => s.cls === 'client')?.text).toBe('nuclei')
    }
  })

  it('sweep, burst and poisoner rows with several services read as they do today', () => {
    const sweep = visitor({
      kind: 'sweep',
      services: ['ssh', 'http', 'telnet'],
      canaries: on('fig', 'plum'),
      first_at: '2026-09-12T21:55:00Z',
      last_at: '2026-09-12T22:04:00Z',
      hits: 6,
    })
    expect(text(sweep)).toBe(`${IP} walked two canaries in nine minutes — ssh, then http, default passwords.`)
    const burst = rep({
      services: ['ssh', 'http'],
      canaries: on('fig', 'plum'),
      burst: { hits: 300, canary: 'fig', service: 'ssh', until: '2026-09-12T22:00:00Z' },
    })
    expect(text(burst)).toBe(`${IP} tried ssh on fig 300 times in one minute.`)
    const poisoner = inside({
      source_ip: '198.51.100.51',
      services: ['poisoner', 'http'],
      tried: ['llmnr'],
      poisoner: { name: 'fs-lon-02', protocol: 'llmnr', mac: '52:54:00:8a:1c:3d' },
    })
    expect(text(poisoner)).toBe('198.51.100.51 answered for fs-lon-02, a name nobody should answer. llmnr · 52:54:00:8a:1c:3d')
  })

  it('bold: from inside only the last tried value; mixed repeat and one-touch rows have none', () => {
    const bolds = who(mixed.insideTwo).filter((s) => s.bold)
    expect(bolds.map((s) => s.text)).toEqual(['/index.html'])
    expect(who(mixed.insideThreeCanaries).filter((s) => s.bold).map((s) => s.text)).toEqual(['/index.html'])
    for (const k of ['repeatThree', 'repeatTwoCanaries', 'touchTwo', 'touchTwoNoLogin', 'touchTwoCanaries']) {
      expect(who(mixed[k]).filter((s) => s.bold)).toEqual([])
    }
  })
})
