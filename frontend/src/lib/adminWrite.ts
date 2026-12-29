// #227: the admin writes on a canary -- queue a self-test, set or end
// maintenance. One place for the routes and the operator-facing error
// words, so the canary page, the tiles and the events rows say the same
// thing. Every request goes through sendJSON (CSRF header, and a 401
// reaches the sign-in door through its handler).
import { ApiError, sendJSON } from './api'

export type AdminWrite = 'selftest' | 'maintenance-set' | 'maintenance-end'

export const MAINTENANCE_SET_LABEL = 'mark as maintenance · 24 h'
export const MAINTENANCE_END_LABEL = 'end maintenance ▸'

const FAILED: Record<AdminWrite, string> = {
  selftest: 'Could not queue the self-test.',
  'maintenance-set': 'Could not set maintenance.',
  'maintenance-end': 'Could not end maintenance.',
}

/** Sends the write. The PUT carries no body: the 24 h default is the
 * server's. Rejects with the ApiError sendJSON throws. */
export async function sendAdminWrite(kind: AdminWrite, canaryId: string): Promise<void> {
  const base = `/api/admin/canaries/${encodeURIComponent(canaryId)}`
  if (kind === 'selftest') await sendJSON('POST', `${base}/self-test`)
  else await sendJSON(kind === 'maintenance-set' ? 'PUT' : 'DELETE', `${base}/maintenance`)
}

/** What the operator reads when a write fails. The problem document's
 * own detail is never shown. */
export function writeErrorText(kind: AdminWrite, err: unknown): string {
  if (err instanceof ApiError && err.status === 403) {
    if (err.kind === 'admin-writes-off') return 'Changes are off on this server until BIRDCAGE_PUBLIC_URL is set.'
    if (err.kind === 'wrong-address') {
      const url = err.extra.public_url
      return typeof url === 'string' && url !== ''
        ? `Changes only work at ${url}. Open birdcage there and try again.`
        : 'Changes only work at the address set in BIRDCAGE_PUBLIC_URL.'
    }
    return 'Not allowed with this account.'
  }
  if (err instanceof ApiError && err.status === 409) {
    if (err.kind === 'selftest-not-ready') return 'This canary has not been heard from yet, so there is nothing to test.'
    if (err.kind === 'selftest-no-ports') return 'This canary has no ports to test.'
    return FAILED[kind]
  }
  return `${FAILED[kind]} Try again.`
}
