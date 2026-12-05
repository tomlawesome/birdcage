// #282 (round 30): the detail line's parsing and the failure log, the branches the App tests do not reach.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { FailureLog, REPORT_HEAD, detailWords, kindOf, messageOf, placeOf, report, safeVersion, type Failure } from './failure'

const err = (name: string, message: string, stack: string) => Object.assign(new Error(message), { name, stack })
const fail = (error: unknown): Failure => ({ what: 'the summary', error, message: messageOf(error), at: '2026-09-05T22:04:31.000Z', since: '22:04:31' })

describe('kindOf', () => {
  it('keeps an allowlisted name and reads anything else as Error', () => {
    expect(kindOf(err('AggregateError', 'x', ''))).toBe('AggregateError')
    expect(kindOf(err('DOMException', 'x', ''))).toBe('Error')
    expect(kindOf('a string')).toBe('Error')
    expect(kindOf(null)).toBe('Error')
  })
})

describe('placeOf', () => {
  it('reads a V8 frame', () => {
    expect(placeOf(err('TypeError', 'm', 'TypeError: m\n    at f.g (https://h/assets/a-1.js:12:34)'))).toBe('f.g a-1.js:12:34')
  })
  it('reads a Firefox frame', () => {
    expect(placeOf(err('TypeError', 'm', 'computeSentence@https://h/assets/index-B3x9.js:1:20412\n'))).toBe('computeSentence index-B3x9.js:1:20412')
  })
  it('leaves out an anonymous first frame rather than looking further', () => {
    expect(placeOf(err('Error', 'm', 'Error: m\n    at https://h/a.js:1:2\n    at named (https://h/a.js:3:4)'))).toBeNull()
  })
  it('leaves out a file whose last path part fails the pattern', () => {
    expect(placeOf(err('Error', 'm', 'Error: m\n    at f (https://h/a.js?v=1:1:2)'))).toBeNull()
  })
  it('does not take a frame spelled inside the message', () => {
    const message = 'bad\n    at spoofed (evil.js:1:1)'
    expect(placeOf(err('Error', message, `Error: ${message}\n    at https://h/a.js:1:2`))).toBeNull()
  })
  it('gives nothing for a value with no stack', () => {
    expect(placeOf('thrown string')).toBeNull()
    expect(placeOf(err('Error', 'm', ''))).toBeNull()
  })
})

describe('safeVersion', () => {
  it('passes a plain stamp and drops anything else', () => {
    expect(safeVersion('0.2.0+dev-1')).toBe('0.2.0+dev-1')
    expect(safeVersion('0.2.0 call now')).toBeNull()
    expect(safeVersion('x'.repeat(41))).toBeNull()
    expect(safeVersion(undefined)).toBeNull()
  })
})

describe('detailWords and report', () => {
  it('a thrown string: kind Error, no place, no message on the line, all of it in the report', () => {
    const f = fail('secret words')
    expect(detailWords('page', f, 'bad version!')).toBe('page · Error · since 22:04:31')
    const r = report('page', f, '0.2.0')
    expect(r.split('\n')[0]).toBe(REPORT_HEAD)
    expect(r).toContain('message: secret words')
  })
})

describe('FailureLog', () => {
  afterEach(() => vi.restoreAllMocks())
  it('logs once per what-and-message, again when the message changes or after it cleared', () => {
    const spy = vi.spyOn(console, 'error').mockImplementation(() => {})
    let now = new Date('2026-09-05T22:04:31Z')
    const log = new FailureLog((iso) => iso.slice(11, 19), () => now)
    const a = log.failed('the footer', new Error('one'))
    now = new Date('2026-09-05T22:09:31Z')
    expect(log.failed('the footer', new Error('one'))).toBe(a)
    expect(spy).toHaveBeenCalledTimes(1)
    const b = log.failed('the footer', new Error('two'))
    expect(b.since).toBe('22:09:31')
    expect(spy).toHaveBeenCalledTimes(2)
    expect(log.attempt('the footer', () => 1)).toEqual({ ok: true, value: 1 })
    log.failed('the footer', new Error('two'))
    expect(spy).toHaveBeenCalledTimes(3)
    expect(spy.mock.calls[2][0]).toBe('birdcage: the footer failed')
  })
})
