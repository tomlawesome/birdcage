// #60 slice 3: every reason code of a phone alert send, to its exact sentence (specification 5.1 as the owner's
// round-32 drawing words it for the screen: lower case, no full stop, the channel's own words where they differ).
import { describe, expect, it } from 'vitest'
import { phoneReason } from './phoneAlerts'

const SAME_FOR_BOTH: [string, string][] = [
  ['not-set-up', 'not set up'],
  ['name-not-found', "the server's name was not found"],
  ['cannot-connect', 'could not connect to the server'],
  ['timed-out', 'the server did not answer in 10 seconds'],
  ['certificate-not-trusted', "the server's certificate is not trusted"],
  ['redirected', 'the server redirected; set its final address'],
  ['not-found', 'the server has nothing at this address'],
  ['rate-limited', 'the server is limiting how often birdcage may send'],
  ['server-error', 'the server had an error'],
  ['service-failed', 'Apprise reported a failed service, or no service has the tag'],
]

describe('phoneReason: code to sentence', () => {
  it.each(SAME_FOR_BOTH)('%s is "%s" for ntfy and for Apprise', (code, text) => {
    expect(phoneReason('ntfy', code as never, null)).toBe(text)
    expect(phoneReason('apprise', code as never, null)).toBe(text)
  })

  it('token-refused: ntfy speaks of the token and the topic', () => {
    expect(phoneReason('ntfy', 'token-refused', 403)).toBe('the token was refused, or may not write to this topic')
  })

  it('token-refused: Apprise speaks of the user name or password', () => {
    expect(phoneReason('apprise', 'token-refused', 401)).toBe('the user name or password was refused')
  })

  it('refused-status names the status', () => {
    expect(phoneReason('ntfy', 'refused-status', 502)).toBe('the server refused with status 502')
    expect(phoneReason('apprise', 'refused-status', 418)).toBe('the server refused with status 418')
  })

  it('covers all twelve codes, with a different sentence for each', () => {
    const codes = [...SAME_FOR_BOTH.map(([c]) => c), 'token-refused', 'refused-status']
    expect(codes).toHaveLength(12)
    const said = codes.map((c) => phoneReason('ntfy', c as never, 500))
    expect(new Set(said).size).toBe(12)
  })

  it('no sentence ends in a full stop or starts with a capital (the screen adds both where it needs them), except Apprise by name', () => {
    for (const [c] of [...SAME_FOR_BOTH, ['token-refused'], ['refused-status']]) {
      for (const ch of ['ntfy', 'apprise'] as const) {
        const s = phoneReason(ch, c as never, 500)
        expect(s).not.toMatch(/\.$/)
        expect(s).toMatch(/^([a-z]|Apprise )/)
      }
    }
  })
})
