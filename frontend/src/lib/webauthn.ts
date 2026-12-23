// The browser half of a passkey ceremony (issue #8) is gauntlet's shared
// file, ./passkey.ts (issue #343): an exact copy, never edited here. This
// wrapper turns its answers into what the screens expect: the credential's
// JSON, or one CeremonyError whatever the browser's reason.
import {
  createCredential as create,
  getCredential,
  type CreateResult,
  type CreationOptionsJSON,
  type CredentialJSON,
  type GetResult,
  type RequestOptionsJSON,
} from './passkey'

/** Thrown when the browser's prompt did not produce a credential
 * (cancelled, timed out, already set up, no usable passkey, or no WebAuthn
 * here). */
export class CeremonyError extends Error {
  constructor() {
    super('passkey prompt did not complete')
    this.name = 'CeremonyError'
  }
}

function credentialOf(r: CreateResult | GetResult): CredentialJSON {
  if (r.status !== 'done') throw new CeremonyError()
  return r.credential
}

/** navigator.credentials.get() for a begin route's answer; the assertion JSON. */
export const getAssertion = async (begin: unknown): Promise<CredentialJSON> => credentialOf(await getCredential(begin as RequestOptionsJSON))

/** navigator.credentials.create() for register/begin's answer; the credential JSON. */
export const createCredential = async (begin: unknown): Promise<CredentialJSON> => credentialOf(await create(begin as CreationOptionsJSON))
