// #276 slice 4: the admin's API keys (gauntlet v0.4.8 gate/tokens_handler.go, admin only).
import { sendJSON } from './api'

export interface Token {
  id: string
  name: string
  kind: string
  device: string
  createdAt: string
  lastUsedAt?: string
  expiresAt?: string
}
/** The reply to making one: `value` is the secret, in this reply only. */
export interface MadeToken extends Token {
  value: string
}

export async function listTokens(): Promise<Token[]> {
  const r = await sendJSON<{ tokens?: Token[] } | null>('GET', '/api/tokens')
  return r?.tokens ?? []
}

/** `expiresAt` is an RFC 3339 time or "never". */
export const makeToken = (name: string, expiresAt: string, password: string) =>
  sendJSON<MadeToken>('POST', '/api/tokens', { name, expiresAt, password })

export const revokeToken = (id: string) => sendJSON('DELETE', `/api/tokens/${encodeURIComponent(id)}`)
