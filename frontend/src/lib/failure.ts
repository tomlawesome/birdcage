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
// Built-in code, which names no file: "    at JSON.parse (<anonymous>)",
// "    at new RegExp (<anonymous>)", "    at Array.map (native)".
const V8_BUILTIN = /^\s*at (?:[^()]*? \()?(?:<anonymous>|native)\)?\s*$/
// The same in Firefox / Safari form: "fn@[native code]".
const AT_NATIVE = /^[^@]*@\[native code\]\s*$/
/** No pattern runs on a longer line of an error's text (#282 review, rule 2). */
const MAX_LINE = 300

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
 *  is missing or its name or file fails the pattern (#282 review, rules 1
 *  and 2). Frames are read only where message text cannot be: after a head
 *  that is exactly `name: message` (the name alone when the message is
 *  empty) and a line break, or from the first line when that line is itself
 *  a Firefox / Safari frame. Built-in lines are passed over; the next line
 *  decides, and nothing further down is read. */
export function placeOf(e: unknown): string | null {
  const stack = field(e, 'stack')
  if (!stack) return null
  const name = field(e, 'name')
  const message = field(e, 'message')
  const head = message ? `${name}: ${message}` : name
  let lines: string[]
  if (head && stack.startsWith(`${head}\n`)) {
    lines = stack.slice(head.length + 1).split('\n')
  } else {
    lines = stack.split('\n')
    const first = lines[0]
    if (first.length > MAX_LINE || !(AT_NATIVE.test(first) || AT_FRAME.test(first))) return null
  }
  for (const line of lines) {
    if (line.length > MAX_LINE) return null
    if (V8_BUILTIN.test(line) || AT_NATIVE.test(line)) continue
    const m = V8_FRAME.exec(line) ?? (line.includes('@') ? AT_FRAME.exec(line) : null)
    if (!m) return null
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
  /** Where it failed (placeOf), worked out once when first seen and kept
   *  (#282 review, rule 3); absent reads as no place. */
  place?: string | null
}

/** The detail line's words: part · kind · place · version · since. */
export function detailWords(part: Part, f: Failure, version: string | null | undefined): string {
  const words: string[] = [part, kindOf(f.error)]
  const place = f.place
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
    const f: Failure = { what, error, message, at, since: this.#format(at), place: placeOf(error) }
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
