// #276 slice 1, S5: the 400 sentence rule. The builder creates
// frontend/src/account/reason.ts exporting reasonSentence(detail: string): string.
import { describe, expect, it } from 'vitest'
import { reasonSentence } from './reason'

describe('reasonSentence (#276 S5)', () => {
  it('turns the blocked-password detail into the drawn two sentences', () => {
    expect(reasonSentence('that password is on a list of common or breached passwords -- choose a different one')).toBe(
      'That password is on a list of common or breached passwords. Choose a different one.',
    )
  })

  it('capitalises and ends the same-as-current detail with a full stop', () => {
    expect(reasonSentence('the new password is the same as the current one')).toBe('The new password is the same as the current one.')
  })

  it('does not double a full stop already there', () => {
    expect(reasonSentence('that password is too short.')).toBe('That password is too short.')
  })

  it('handles the too-close-to-username detail', () => {
    expect(reasonSentence('that password is too close to the username or the product\'s name -- choose a different one')).toBe(
      'That password is too close to the username or the product\'s name. Choose a different one.',
    )
  })

  it('falls back when the detail is empty', () => {
    expect(reasonSentence('')).toBe('Could not change the password. Try again.')
  })

  it('falls back when the detail is only blanks', () => {
    expect(reasonSentence('   ')).toBe('Could not change the password. Try again.')
  })

  // #276 S10: a reason keeps its own ending.
  it('does not add a full stop after a question mark', () => {
    expect(reasonSentence('is that right?')).toBe('Is that right?')
  })

  it('does not add a full stop after an exclamation mark', () => {
    expect(reasonSentence('stop!')).toBe('Stop!')
  })

  it('keeps a question mark that ends the first of two sentences', () => {
    expect(reasonSentence('is that right? -- try again')).toBe('Is that right? Try again.')
  })
})
