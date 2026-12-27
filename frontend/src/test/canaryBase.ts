import type { Canary } from '../lib/types'

/** The fields GET /api/canaries always sends that a hand-built test canary
 * would otherwise have to repeat; spread it into a literal. */
export const CANARY_BASE: Pick<Canary, 'kind' | 'persona' | 'enrolled_at' | 'birdcage_version' | 'maintenance_until'> = {
  kind: 'honeypot',
  persona: 'nas',
  enrolled_at: '2026-09-01T09:00:00Z',
  birdcage_version: '0.3.0',
  maintenance_until: null,
}
