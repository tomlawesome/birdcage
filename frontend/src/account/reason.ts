import { CHANGE_FAILED } from './messages'

/** The server's reason for a refusal (any status that carries one), made a sentence: " -- " becomes ". ", each
 * sentence starts with a capital and the text ends with a full stop. */
export function reasonSentence(detail: string): string {
  const parts = detail
    .split(' -- ')
    .map((p) => p.trim().replace(/\.+$/, ''))
    .filter(Boolean)
    .map((p) => p[0].toUpperCase() + p.slice(1))
  if (!parts.length) return CHANGE_FAILED
  const end = (p: string) => (/[?!]$/.test(p) ? p : `${p}.`)
  return parts.map(end).join(' ')
}
