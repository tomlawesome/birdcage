// #276, #49: the step-up the settings page asks for before a sensitive action (OWASP "re-authentication for
// sensitive features"): your password and your second step, entered again. People and the keep-for rows share it.
import { sendJSON } from '../lib/api'
import { getAssertion } from '../lib/webauthn'

/** A passkey is the proof only for an admin whose second step is a passkey alone. */
export const passkeyOnly = (hasTOTP: boolean, passkeys: number) => !hasTOTP && passkeys > 0

/** Your second step, entered again: the typed code, or the passkey's answer. */
export async function secondStep(byPasskey: boolean, code: string): Promise<{ code: string } | { assertion: unknown }> {
  if (!byPasskey) return { code: code.trim() }
  const options = await sendJSON('POST', '/api/auth/step-up/passkey/begin')
  return { assertion: await getAssertion(options) }
}
