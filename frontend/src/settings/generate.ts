// A password for an account nobody will type it into (#276 slice 3): the person signs in with a one-time
// code and chooses their own. Made from the browser's random source, handed to the one request that
// creates the account, and never logged, stored or shown.
const ALPHABET = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789' // 56 signs, no look-alikes
const LENGTH = 28 // about 162 bits
const LIMIT = 224 // the largest multiple of 56 in a byte: bytes at or over it are dropped, so no sign is likelier

/** `avoid` is the new account's name: the server refuses a password that contains it, so one that does is made again. */
export function newPassword(avoid = ''): string {
  const bad = avoid.trim().toLowerCase()
  for (;;) {
    const out: string[] = []
    const bytes = new Uint8Array(64)
    while (out.length < LENGTH) {
      crypto.getRandomValues(bytes)
      for (const b of bytes) if (b < LIMIT && out.length < LENGTH) out.push(ALPHABET[b % ALPHABET.length])
    }
    const pw = out.join('')
    if (!bad || !pw.toLowerCase().includes(bad)) return pw
  }
}
