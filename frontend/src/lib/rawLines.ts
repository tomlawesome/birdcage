// #168 S4's raw lines, shared by the cage page's event rows and the
// visitors page's dossier (#257): every trace hit whose visitor is this
// address, newest first, with the canary it landed on and that canary's
// port for the service.
import type { Canary, TraceHit, TraceResponse } from './types'
import { portForService } from './sentence'

export interface RawLine {
  hit: TraceHit
  from: string
  port: string | null
}

/** At most this many of an address's newest hits are drawn; the rest are
 *  counted in one "and N earlier in this range" line (RawLines, Events). */
export const RAW_MAX = 20

export function rawLinesFor(trace: TraceResponse, canaries: Canary[], ip: string): RawLine[] {
  const ports = new Map(canaries.map((c) => [c.id, c.ports]))
  return trace.canaries
    .flatMap((tc) => tc.hits.filter((h) => h.visitor === ip).map((hit) => ({ hit, from: tc.id, port: portForService(ports.get(tc.id) ?? '', hit.service) })))
    .sort((a, b) => (a.hit.at < b.hit.at ? 1 : a.hit.at > b.hit.at ? -1 : 0))
}

/** A burst (#49): the fold row and up to four older lines kept whole with it,
 *  oldest first, and how many more the fold row stands for. */
export interface RawBlock {
  lines: RawLine[]
  /** `repeats - 1` events counted but not kept. */
  more: number
  /** When the last of them arrived (the fold row's last_received_at). */
  until: string
  /** The whole burst: `repeats + 4`. */
  hits: number
}

export type RawEntry = { line: RawLine } | { block: RawBlock }

export interface RawModel {
  entries: RawEntry[]
  /** Whole lines drawn (a block's five count as five). */
  drawn: number
  /** Whole lines left out by the cap. */
  earlier: number
  /** Blocks (bursts) among the lines left out by the cap. */
  earlierBursts: number
  /** Set when the panel is one block of five whole lines and nothing else. */
  pure: RawBlock | null
}

/** Events kept whole before a fold row: the store folds the fifth row of a
 *  60-second window (internal/ingest/fold.go's foldWhole), so four precede it. */
const BLOCK_OLDER = 4
const BLOCK_SPAN_MS = 60_000

/** Groups newest-first lines into entries: a fold row (repeats above 1) takes
 *  up to four older lines of the same canary, service and port, no more than
 *  60 s before it, into one block that sits where the fold row sat. Then at
 *  most RAW_MAX whole lines are drawn, stopping before a block that does not fit (it and all older ones are
 *  counted as earlier, bursts among them in earlierBursts). */
export function rawModelFor(all: RawLine[]): RawModel {
  const taken = new Set<RawLine>()
  const blockOf = new Map<RawLine, RawLine[]>()
  for (const fold of all) {
    if ((fold.hit.repeats ?? 1) <= 1 || taken.has(fold)) continue
    const t = Date.parse(fold.hit.at)
    const older = all
      .filter(
        (l) =>
          l !== fold &&
          !taken.has(l) &&
          (l.hit.repeats ?? 1) <= 1 &&
          l.from === fold.from &&
          l.hit.service === fold.hit.service &&
          l.port === fold.port &&
          Date.parse(l.hit.at) <= t &&
          t - Date.parse(l.hit.at) <= BLOCK_SPAN_MS,
      )
      .slice(0, BLOCK_OLDER)
    taken.add(fold)
    older.forEach((l) => taken.add(l))
    blockOf.set(fold, older)
  }
  const entries: RawEntry[] = []
  let drawn = 0
  let total = 0
  let blocks = 0
  let earlierBursts = 0
  let full = false
  for (const l of all) {
    const older = blockOf.get(l)
    if (!older && taken.has(l)) continue
    const size = older ? older.length + 1 : 1
    total += size
    if (full || drawn + size > RAW_MAX) {
      full = true
      if (older) earlierBursts++
      continue
    }
    drawn += size
    if (older) {
      blocks++
      const reps = l.hit.repeats ?? 1
      entries.push({ block: { lines: [...older].reverse().concat(l), more: reps - 1, until: l.hit.last_received_at ?? l.hit.at, hits: reps + BLOCK_OLDER } })
    } else entries.push({ line: l })
  }
  const only = entries.length === 1 ? entries[0] : null
  return { entries, drawn, earlier: total - drawn, earlierBursts, pure: blocks === 1 && only && 'block' in only && only.block.lines.length === 5 && total === drawn ? only.block : null }
}
