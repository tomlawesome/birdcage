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
