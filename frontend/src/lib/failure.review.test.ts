// #282 review, rules 1 and 2: where the place of a failure may be read from. Written from the review note.
import { describe, expect, it } from 'vitest'
import { placeOf } from './failure'

const REAL = '    at real (http://localhost/assets/index-B3x9.js:1:20412)'
const SENTENCE = '    at computeSentence (http://localhost/assets/index-B3x9.js:1:20412)'
function err(name: string, message: string, stack: string, nowName = name, nowMessage = message): Error {
  const e = new Error(message)
  e.name = name
  e.stack = stack
  e.name = nowName
  e.message = nowMessage
  return e
}

describe('R1: the place is read only where message text cannot be', () => {
  it('R1a: the name changed after the stack was made: no place', () => {
    const e = err('Error', 'line one', `Error: line one\n    at call_555_0100_now (x.js:1:1)\n${REAL}`, 'CanaryError')
    expect(placeOf(e)).toBeNull()
  })
  it('R1b: the message changed after the stack was made: no place', () => {
    const e = err('Error', 'line one', `Error: line one\n    at call_555_0100_now (x.js:1:1)\n${REAL}`, 'Error', 'a different message')
    expect(placeOf(e)).toBeNull()
  })
  it('R1c: a two-line message whose second line looks like a frame: the real frame', () => {
    const e = err('Error', 'line one\n    at call_555_0100_now (x.js:1:1)', `Error: line one\n    at call_555_0100_now (x.js:1:1)\n${REAL}`)
    expect(placeOf(e)).toBe('real index-B3x9.js:1:20412')
  })
  it('R1d: built-in lines are passed over', () => {
    const e = err('Error', 'm', `Error: m\n    at new RegExp (<anonymous>)\n    at JSON.parse (<anonymous>)\n${SENTENCE}`)
    expect(placeOf(e)).toBe('computeSentence index-B3x9.js:1:20412')
  })
  it('R1e: a line that is neither a frame nor a built-in stops the read', () => {
    const e = err('Error', 'm', `Error: m\nsome words here\n${SENTENCE}`)
    expect(placeOf(e)).toBeNull()
  })
  it('R1f: Firefox form, with and without a native line first', () => {
    const line = 'computeSentence@http://localhost/assets/index-B3x9.js:1:20412'
    expect(placeOf(err('Error', 'm', line))).toBe('computeSentence index-B3x9.js:1:20412')
    expect(placeOf(err('Error', 'm', `map@[native code]\n${line}`))).toBe('computeSentence index-B3x9.js:1:20412')
  })
  it('R1g: a V8 stack whose head does not match: no place, whatever the second line says', () => {
    const e = err('Error', 'm', 'Something else: entirely\nevil_text@host/x.js:1:1\n' + SENTENCE)
    expect(placeOf(e)).toBeNull()
  })
  it('R1h: an empty message: the head is the name alone', () => {
    const e = err('TypeError', '', `TypeError\n${SENTENCE}`)
    expect(placeOf(e)).toBe('computeSentence index-B3x9.js:1:20412')
  })
})

describe('R2: no pattern runs on more than 300 characters', () => {
  it('a valid but over-long first frame gives no place', () => {
    const long = `    at f (http://localhost/${'a/'.repeat(200)}index.js:1:2)`
    expect(long.length).toBeGreaterThan(300)
    expect(placeOf(err('Error', 'm', `Error: m\n${long}`))).toBeNull()
  })
})
