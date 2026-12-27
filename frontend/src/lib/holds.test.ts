// #189 slice 2 (specification 4.3, test 18a): lib/holds.ts turns the list of holds into at most one red and one amber
// line, in the words of round 33 (docs/design/concepts/round-33/README.md "Exact words", gen.py B_* lines).
// The function is holdsNotice(holds, now, hidden); its shape is in tmp-0/seams-189-2.md.
// Where the drawing is silent (two disabled accounts; two accounts in one kind) the tests check what the
// specification says -- names up to two, a count from three, no time unless the line is about one account -- not
// invented words.
import { describe, expect, it } from 'vitest'
import { holdsNotice } from './holds'
import type { SignInHold } from './types'

const NOW = '2026-09-05T22:04:31Z'
const locked = (username: string, until = '2026-09-05T22:19:00Z'): SignInHold => ({ id: 'id-' + username, username, kind: 'locked', until }) as SignInHold
const disabled = (username: string, until = '2026-09-06T21:47:00Z'): SignInHold => ({ id: 'id-' + username, username, kind: 'disabled', until }) as SignInHold
const held = (username: string, extra: Record<string, unknown> = {}, at = '2026-09-05T21:52:00Z'): SignInHold => ({ id: 'id-' + username, username, kind: 'held', at, ...extra }) as SignInHold
const notice = (list: SignInHold[], hidden: { id: string; at: string }[] = []) => holdsNotice(list, NOW, hidden)

const PW = 'The password and second step were right, from a browser birdcage has not seen on the account.'
const TIME = /\d\d:\d\d/

describe('one account, one hold: the drawn lines', () => {
  it('locked out: amber, no hide', () => {
    const n = notice([locked('bo')])
    expect(n.red).toBeNull()
    expect(n.amber).toMatchObject({ bold: 'bo is locked out until 22:19.', rest: 'Too many failed sign-ins. It lifts itself then.', hide: false })
  })

  it('disabled: red, no hide, tomorrow named', () => {
    const n = notice([disabled('bo')])
    expect(n.amber).toBeNull()
    expect(n.red).toMatchObject({ bold: 'Sign-in as bo is disabled until tomorrow 21:47.', rest: '50 failed sign-ins in a row. It lifts itself then.', hide: false })
  })

  it('held: amber, with hide, hiding that one sign-in by id and time', () => {
    const n = notice([held('ines')])
    expect(n.red).toBeNull()
    expect(n.amber).toMatchObject({ bold: 'A sign-in as ines was held at 21:52.', rest: PW, hide: true })
    expect(n.amber!.hides).toEqual([{ id: 'id-ines', at: '2026-09-05T21:52:00Z' }])
  })

  it('held with a country looked up: "a browser or country"', () => {
    expect(notice([held('ines', { country: true })]).amber).toMatchObject({
      bold: 'A sign-in as ines was held at 21:52.',
      rest: 'The password and second step were right, from a browser or country birdcage has not seen on the account.',
      hide: true,
    })
  })

  it('held after SSO: "The SSO sign-in went through, from a browser ..."', () => {
    expect(notice([held('ines', { sso: true })]).amber).toMatchObject({
      bold: 'A sign-in as ines was held at 21:52.',
      rest: 'The SSO sign-in went through, from a browser birdcage has not seen on the account.',
    })
  })

  it('held after SSO with a country: both changes together (composed from the two drawn variants)', () => {
    expect(notice([held('ines', { sso: true, country: true })]).amber!.rest).toBe('The SSO sign-in went through, from a browser or country birdcage has not seen on the account.')
  })

  it('a held sign-in on an earlier day names the day, as every time here does', () => {
    expect(notice([held('ines', {}, '2026-09-03T10:00:00Z')]).amber!.bold).toBe('A sign-in as ines was held at 3 Sep 10:00.')
  })
})

describe('one account, two holds', () => {
  it('locked and held: one line about both, with both times, and no hide', () => {
    const n = notice([held('bo'), locked('bo')])
    expect(n.red).toBeNull()
    expect(n.amber).toMatchObject({ bold: 'bo is locked out until 22:19, and a sign-in as bo was held at 21:52.', hide: false })
    expect(n.amber!.hides).toEqual([])
  })
})

describe('several accounts: names up to two, a count from three, times only for one account', () => {
  it('locked bo and kit with a held sign-in on ines, as drawn: no times', () => {
    const n = notice([held('ines'), locked('bo'), locked('kit')])
    expect(n.red).toBeNull()
    expect(n.amber).toMatchObject({ bold: 'bo and kit are locked out, and a sign-in as ines was held.', hide: false })
    expect(n.amber!.bold + n.amber!.rest).not.toMatch(TIME)
  })

  it('four accounts locked out: a count and the guessing line, as drawn', () => {
    const n = notice([locked('ash'), locked('bo'), locked('cy'), locked('kit')])
    expect(n.amber).toMatchObject({ bold: '4 accounts are locked out.', rest: 'Too many failed sign-ins on each. Someone may be guessing passwords.', hide: false })
  })

  it('three accounts locked out is already a count', () => {
    expect(notice([locked('ash'), locked('bo'), locked('kit')]).amber!.bold).toBe('3 accounts are locked out.')
  })

  it('two accounts locked out are named, with no time and no count', () => {
    const line = notice([locked('bo'), locked('kit')]).amber!
    const text = line.bold + ' ' + line.rest
    expect(text).toContain('bo')
    expect(text).toContain('kit')
    expect(text).not.toMatch(TIME)
    expect(text).not.toMatch(/\b2 accounts/)
  })

  it('three held sign-ins: a count, and hide, hiding all three', () => {
    const n = notice([held('ash'), held('bo'), held('kit')])
    expect(n.amber).toMatchObject({ bold: '3 sign-ins were held.', hide: true })
    expect(n.amber!.hides.map((h) => h.id).sort()).toEqual(['id-ash', 'id-bo', 'id-kit'])
  })

  it('two held sign-ins on two accounts: both named, no time, hide offered', () => {
    const line = notice([held('ines'), held('kit')]).amber!
    const text = line.bold + ' ' + line.rest
    expect(text).toContain('ines')
    expect(text).toContain('kit')
    expect(text).not.toMatch(TIME)
    expect(line.hide).toBe(true)
  })

  it('three accounts disabled: red, a count, no time', () => {
    const n = notice([disabled('ash'), disabled('bo'), disabled('kit')])
    expect(n.amber).toBeNull()
    expect(n.red).toMatchObject({ bold: 'Sign-in to 3 accounts is disabled.', rest: '50 failed sign-ins in a row on each.', hide: false })
  })

  it('two accounts disabled: red, both named, no time, no hide', () => {
    const line = notice([disabled('bo'), disabled('kit')]).red!
    const text = line.bold + ' ' + line.rest
    expect(text).toContain('bo')
    expect(text).toContain('kit')
    expect(text).not.toMatch(TIME)
    expect(line.hide).toBe(false)
  })
})

describe('both colours at once', () => {
  it('one account disabled and four locked out: a red line and an amber line, as drawn (state 15)', () => {
    const n = notice([disabled('bo'), locked('ash'), locked('cy'), locked('kit'), locked('wren')])
    expect(n.red).toMatchObject({ bold: 'Sign-in as bo is disabled until tomorrow 21:47.', rest: '50 failed sign-ins in a row. It lifts itself then.' })
    expect(n.amber).toMatchObject({ bold: '4 accounts are locked out.', rest: 'Too many failed sign-ins on each. Someone may be guessing passwords.' })
  })

  it('never more than one line of each colour, however many holds and accounts', () => {
    const many: SignInHold[] = []
    for (let i = 0; i < 12; i++) many.push(disabled('d' + i), locked('l' + i), held('h' + i))
    const n = notice(many)
    expect(n.red).not.toBeNull()
    expect(n.amber).not.toBeNull()
    expect(Object.keys(n).sort()).toEqual(['amber', 'red'])
  })

  it('a disabled account that also has a held sign-in: red for the first, amber for the second', () => {
    const n = notice([disabled('bo'), held('bo')])
    expect(n.red!.bold).toBe('Sign-in as bo is disabled until tomorrow 21:47.')
    expect(n.amber!.bold).toBe('A sign-in as bo was held at 21:52.')
  })
})

describe('nothing to say', () => {
  it('no holds: no lines', () => {
    expect(notice([])).toEqual({ red: null, amber: null })
  })
})

describe('hide', () => {
  it('is offered only when the amber line is about held sign-ins alone', () => {
    expect(notice([held('ines')]).amber!.hide).toBe(true)
    expect(notice([locked('bo')]).amber!.hide).toBe(false)
    expect(notice([held('ines'), locked('bo')]).amber!.hide).toBe(false)
    expect(notice([disabled('bo')]).red!.hide).toBe(false)
    expect(notice([disabled('bo'), held('ines')]).red!.hide).toBe(false)
    expect(notice([disabled('bo'), held('ines')]).amber!.hide).toBe(true)
  })

  it('a hidden sign-in is left out of the line', () => {
    const n = notice([held('ines')], [{ id: 'id-ines', at: '2026-09-05T21:52:00Z' }])
    expect(n).toEqual({ red: null, amber: null })
  })

  it('a newer held sign-in on the same account shows again, and says its own time', () => {
    const hiddenOld = [{ id: 'id-ines', at: '2026-09-05T21:52:00Z' }]
    const n = notice([held('ines', {}, '2026-09-05T22:01:00Z')], hiddenOld)
    expect(n.amber).toMatchObject({ bold: 'A sign-in as ines was held at 22:01.', hide: true })
  })

  it('a held sign-in on another account shows, though the first is hidden', () => {
    const n = notice([held('ines'), held('kit')], [{ id: 'id-ines', at: '2026-09-05T21:52:00Z' }])
    expect(n.amber).toMatchObject({ bold: 'A sign-in as kit was held at 21:52.', hide: true })
  })

  it('a hidden held sign-in leaves a lockout line that is about the lockout alone, and with no hide', () => {
    const n = notice([held('bo'), locked('bo')], [{ id: 'id-bo', at: '2026-09-05T21:52:00Z' }])
    expect(n.amber).toMatchObject({ bold: 'bo is locked out until 22:19.', rest: 'Too many failed sign-ins. It lifts itself then.', hide: false })
  })

  it('a hidden entry that no longer matches any hold changes nothing', () => {
    const n = notice([locked('bo')], [{ id: 'id-gone', at: '2026-09-01T00:00:00Z' }])
    expect(n.amber!.bold).toBe('bo is locked out until 22:19.')
  })
})
