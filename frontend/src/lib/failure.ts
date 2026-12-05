// #282 (design round 30): what the cage page shows when its own working-out
// throws. This module turns a caught error into the words the page may show
// (the detail line) and the report `copy details` puts on the clipboard.
//
// The security rule is the point of this file: an error's message can quote
// the input that broke it, and that input can be text a canary sent. So the
// detail line never carries the message, and every other part of it passes a
// fixed allowlist or a narrow pattern first; anything else is left out.

/** Which failure line a detail line sits under (fixed words). */
export type Part = 'summary' | 'count' | 'footer' | 'page'

/** The error names the detail line may show; anything else reads `Error`. */
export const KINDS = ['Error', 'TypeError', 'RangeError', 'SyntaxError', 'ReferenceError', 'URIError', 'EvalError', 'AggregateError'] as const

const FN = /^[\w$.<>]{1,60}$/
const FILE = /^[\w.-]{1,80}$/
const VERSION = /^[\w.+-]{1,40}$/
// V8 / WebKit-style frame: "    at fn (url:line:col)" or "    at url:line:col".
const V8_FRAME = /^\s*at (?:(.*?) \()?(.+?):(\d{1,9}):(\d{1,9})\)?\s*$/
// Firefox / Safari-style frame: "fn@url:line:col".
const AT_FRAME = /^(.*?)@(.+?):(\d{1,9}):(\d{1,9})\s*$/

function field(e: unknown, key: 'name' | 'message' | 'stack'): string {
  if (e === null || (typeof e !== 'object' && typeof e !== 'function')) return ''
  try {
    const v = (e as Record<string, unknown>)[key]
    return typeof v === 'string' ? v : ''
  } catch {
    return ''
  }
}

/** The thrown value's message, as the console and the clipboard get it. */
export function messageOf(e: unknown): string {
  if (e instanceof Error || (e !== null && typeof e === 'object')) return field(e, 'message')
  try {
    return String(e)
  } catch {
    return ''
  }
}

/** The error's name when it is one of KINDS, else `Error`. */
export function kindOf(e: unknown): string {
  const name = field(e, 'name')
  return (KINDS as readonly string[]).includes(name) ? name : 'Error'
}

/** "fn file:line:col" from the first stack frame, or null when the frame
 *  is missing or its name or file fails the pattern. */
export function placeOf(e: unknown): string | null {
  let stack = field(e, 'stack')
  if (!stack) return null
  // V8 starts the stack with "name: message"; a message can hold newlines
  // and so a made-up frame. Skip that head before looking for the first one.
  const name = field(e, 'name')
  const message = field(e, 'message')
  const head = message ? `${name}: ${message}` : name
  if (head && stack.startsWith(head)) stack = stack.slice(head.length)
  const lines = stack.split('\n')
  for (const line of lines) {
    const m = V8_FRAME.exec(line) ?? (line.includes('@') ? AT_FRAME.exec(line) : null)
    if (!m) continue
    // The first frame decides: it is shown whole or not at all.
    const fn = m[1] ?? ''
    const file = m[2].split(/[/\\]/).pop() ?? ''
    if (!FN.test(fn) || !FILE.test(file)) return null
    return `${fn} ${file}:${m[3]}:${m[4]}`
  }
  return null
}

/** The server's version stamp, only when it matches the pattern. */
export function safeVersion(v: string | null | undefined): string | null {
  return typeof v === 'string' && VERSION.test(v) ? v : null
}

/** One failure as the page keeps it: the first error seen, and when. */
export interface Failure {
  what: string
  error: unknown
  message: string
  /** When it was first seen, ISO. */
  at: string
  /** The same, in the page's clock form ("22:04:31"). */
  since: string
}

/** The detail line's words: part · kind · place · version · since. */
export function detailWords(part: Part, f: Failure, version: string | null | undefined): string {
  const words: string[] = [part, kindOf(f.error)]
  const place = placeOf(f.error)
  if (place) words.push(place)
  const v = safeVersion(version)
  if (v) words.push(`birdcage ${v}`)
  words.push(`since ${f.since}`)
  return words.join(' · ')
}

export const REPORT_HEAD = 'birdcage failure report (the message may contain text sent by a canary)'

/** The whole report for the clipboard: message and stack in full. */
export function report(part: Part, f: Failure, version: string | null | undefined): string {
  const name = field(f.error, 'name')
  const kind = kindOf(f.error)
  const lines = [
    REPORT_HEAD,
    `part: ${part}`,
    `kind: ${kind}`,
    ...(name && name !== kind ? [`name: ${name}`] : []),
    `message: ${f.message}`,
    `version: ${version ?? 'unknown'}`,
    `since: ${f.since} (${f.at})`,
    'stack:',
    field(f.error, 'stack') || '(none)',
  ]
  return lines.join('\n')
}

/**
 * Remembers what has failed, so each distinct what-and-message is logged
 * once (`console.error('birdcage: <what> failed', error)`) and keeps the
 * time it was first seen until it clears or its message changes.
 */
export class FailureLog {
  #seen = new Map<string, Failure>()
  #clock: () => Date
  #format: (iso: string) => string

  constructor(format: (iso: string) => string, clock: () => Date = () => new Date()) {
    this.#format = format
    this.#clock = clock
  }

  /** Records a failure of `what`; returns the record (the same object while it lasts). */
  failed(what: string, error: unknown): Failure {
    const message = messageOf(error)
    const known = this.#seen.get(what)
    if (known && known.message === message) return known
    const at = this.#clock().toISOString()
    const f: Failure = { what, error, message, at, since: this.#format(at) }
    this.#seen.set(what, f)
    console.error(`birdcage: ${what} failed`, error)
    return f
  }

  /** `what` worked: the next failure of it is new. */
  cleared(what: string): void {
    this.#seen.delete(what)
  }

  /** Runs `fn`; a throw is recorded and comes back as `{ ok: false }`. */
  attempt<T>(what: string, fn: () => T): { ok: true; value: T } | { ok: false; fail: Failure } {
    try {
      const value = fn()
      this.cleared(what)
      return { ok: true, value }
    } catch (error) {
      return { ok: false, fail: this.failed(what, error) }
    }
  }
}
