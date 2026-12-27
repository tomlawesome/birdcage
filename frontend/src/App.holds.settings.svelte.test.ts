// #189 slice 2 (specification 4.1, test 17): the people list says which accounts are locked out, disabled or held,
// and lifts each with the admin's own password. The ten settings states of round 33 (index.html 1 to 10), word for
// word; the verbs' answers (200, 401, 409, 429, 404); nothing on your own row; the list read again when a hold's
// time passes. Words: docs/design/concepts/round-33/README.md "Exact words".
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { TOO_MANY } from './door/messages'
import { jsonReply, problem, stubBrowser } from './door/testkit'
import { ADMIN_PW, AVERY, BO, FakeEventSource, HOLDS, HOLDS_PATH, INES, KIT, NOW, OTHER_VERBS, T_ALLOWED, T_DISABLED, T_LOCKED, USERS_PATH, alertIn, answers, btn, countOf, disabledRow, field, heldRow, holds, lastBtn, lockedHold, lockedRow, row, rowFacts, settings, squash, type, userReads } from './App.holds.kit'

beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  localStorage.clear()
  location.hash = ''
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  onSignedOut(() => {})
  location.hash = ''
})

const BO_PATH = '/api/auth/users/u3'
const INES_PATH = '/api/auth/users/u2'
const NOTE_UNLOCK = 'Ends the lockout now. bo signs in with the password and authenticator app they already have.'
const NOTES_ALLOW = [
  'Their next sign-in gets through from any browser or place, once, within ten minutes. They sign in again themselves.',
  'Do this only when you know the held sign-in was ines.',
]
const STRIP_LOCKED = 'Locked out until 22:19. Too many failed sign-ins. It lifts itself then.'
const STRIP_DISABLED = 'Sign-in disabled until tomorrow 21:47. 50 failed sign-ins in a row. bo cannot sign in with a password until then.'
const STRIP_HELD = 'A sign-in was held at 21:52. Firefox on Windows. Everything entered was right, then it stopped here.'
const STRIP_HELD_PT = 'A sign-in was held at 21:52. Firefox on Windows, from Portugal. Everything entered was right, then it stopped here.'

/** The settings page with these accounts; `holdsBody` is what the band's read answers. */
const open = (users: unknown[], routes: Record<string, any> = {}) => settings(users, { [HOLDS]: answers(holds()), ...routes })

describe('state 1: locked out', () => {
  it('bo has the amber pill, the amber strip with `unlock`, and the section counts it; the other verbs have not moved', async () => {
    const { people } = await open([AVERY, INES, lockedRow(BO)])
    const bo = rowFacts(row(people, 'bo'))
    expect(bo.pills).toEqual(['can only look', 'authenticator app', 'locked out'])
    expect(bo.holdPills).toEqual(['locked out'])
    expect(bo.redPills).toEqual([])
    expect(bo.strips).toEqual([{ text: STRIP_LOCKED, red: false, button: 'unlock' }])
    expect(bo.verbs).toEqual(OTHER_VERBS)
    expect(bo.done).toBeNull()
    expect(countOf(people)).toEqual({ lines: ['1 locked out'], red: false })
  })

  it('other rows show nothing of it', async () => {
    const { people } = await open([AVERY, INES, lockedRow(BO)])
    for (const who of ['avery', 'ines']) {
      const f = rowFacts(row(people, who))
      expect(f.holdPills, who).toEqual([])
      expect(f.strips, who).toEqual([])
    }
  })

  it('a lockout that is already over shows nothing: no pill, no strip, no count', async () => {
    const { people } = await open([AVERY, INES, lockedRow(BO, '2026-09-05T22:04:00Z')])
    const bo = rowFacts(row(people, 'bo'))
    expect(bo.holdPills).toEqual([])
    expect(bo.strips).toEqual([])
    expect(countOf(people)).toBeNull()
  })

  it('no hold anywhere: no count at all', async () => {
    const { people } = await open(THREE_QUIET())
    expect(countOf(people)).toBeNull()
  })
})
const THREE_QUIET = () => [AVERY, INES, BO]

describe('state 2: sign-in disabled', () => {
  it('red pill, red strip with `unlock`, a red count; no locked-out pill or strip as well', async () => {
    const { people } = await open([AVERY, INES, disabledRow(BO)])
    const bo = rowFacts(row(people, 'bo'))
    expect(bo.pills).toEqual(['can only look', 'authenticator app', 'sign-in disabled'])
    expect(bo.redPills).toEqual(['sign-in disabled'])
    expect(bo.strips).toEqual([{ text: STRIP_DISABLED, red: true, button: 'unlock' }])
    expect(countOf(people)).toEqual({ lines: ['1 disabled'], red: true })
    expect(T_DISABLED).toBe('2026-09-06T21:47:00Z')
  })

  it('an account that is both disabled and locked shows the disabled pill and strip only', async () => {
    const { people } = await open([AVERY, INES, disabledRow(lockedRow(BO))])
    const bo = rowFacts(row(people, 'bo'))
    expect(bo.holdPills).toEqual(['sign-in disabled'])
    expect(bo.strips.map((s) => s.red)).toEqual([true])
    expect(countOf(people)).toEqual({ lines: ['1 disabled'], red: true })
  })

  it('a red count when any account is disabled, even with another only locked out', async () => {
    const { people } = await open([AVERY, lockedRow(INES), disabledRow(BO)])
    expect(countOf(people)).toEqual({ lines: ['1 locked out', '1 disabled'], red: true })
  })
})

describe('states 3 and 4: the unlock panel', () => {
  it('state 3: `Unlock bo`, what it does, Your password, cancel and unlock; the strip has no button of its own; sends nothing yet', async () => {
    const { server, people } = await open([AVERY, INES, lockedRow(BO)])
    const r = row(people, 'bo')
    await fireEvent.click(btn(r, 'unlock'))
    const text = squash(r.textContent)
    expect(text).toContain('Unlock bo')
    expect(text).toContain(NOTE_UNLOCK)
    expect(field(r, 'Your password').type).toBe('password')
    expect(btn(r, 'cancel')).toBeTruthy()
    expect(within(r).getAllByRole('button', { name: 'unlock' })).toHaveLength(1)
    expect(lastBtn(r, 'unlock').getAttribute('type')).toBe('submit')
    const f = rowFacts(r)
    expect(f.strips).toEqual([{ text: STRIP_LOCKED, red: false, button: null }])
    expect(f.holdPills).toEqual(['locked out'])
    expect(server.to('POST', BO_PATH + '/unlock')).toHaveLength(0)
    expect(document.activeElement).toBe(field(r, 'Your password'))
  })

  it('cancel closes it and the strip has its button again', async () => {
    const { people } = await open([AVERY, INES, lockedRow(BO)])
    const r = row(people, 'bo')
    await fireEvent.click(btn(r, 'unlock'))
    await fireEvent.click(btn(r, 'cancel'))
    expect(rowFacts(r).strips[0].button).toBe('unlock')
    expect(squash(r.textContent)).not.toContain('Unlock bo')
  })

  it('state 4: a wrong password says `Incorrect password.`, empties the field and puts the focus back in it; nothing is unlocked', async () => {
    const { server, people } = await open([AVERY, INES, lockedRow(BO)], { ['POST ' + BO_PATH + '/unlock']: () => problem('invalid-credentials', 401, 'incorrect password') })
    const r = row(people, 'bo')
    await fireEvent.click(btn(r, 'unlock'))
    await type(field(r, 'Your password'), 'not-the-password')
    await fireEvent.click(lastBtn(r, 'unlock'))
    expect(await alertIn(r)).toBe('Incorrect password.')
    await waitFor(() => expect(field(r, 'Your password').value).toBe(''))
    await waitFor(() => expect(document.activeElement).toBe(field(r, 'Your password')))
    expect(rowFacts(r).holdPills).toEqual(['locked out'])
    expect(server.to('POST', BO_PATH + '/unlock')).toHaveLength(1)
  })
})

describe('the unlock answers', () => {
  const press = async (people: HTMLElement) => {
    const r = row(people, 'bo')
    await fireEvent.click(btn(r, 'unlock'))
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'unlock'))
    return r
  }

  it('state 5, 200: posts {password} to /unlock with the page header, reads the list again; band, count, pill and strip go, one line says what bo signs in with', async () => {
    const reply = { username: 'bo', wasDisabled: false, wasLockedOut: true }
    const { server, people } = await open([[AVERY, INES, lockedRow(BO)], THREE_QUIET()], { ['POST ' + BO_PATH + '/unlock']: () => jsonReply(reply) })
    const reads = userReads(server).length
    await press(people)
    await waitFor(() => expect(rowFacts(row(people, 'bo')).done).not.toBeNull())
    const call = server.to('POST', BO_PATH + '/unlock')[0]
    expect(call.body).toEqual({ password: ADMIN_PW })
    expect(call.headers['x-requested-with']).toBe('birdcage')
    const f = rowFacts(row(people, 'bo'))
    expect(f.done).toBe('Unlocked. bo can sign in now, with the password and authenticator app they already have.')
    expect(f.holdPills).toEqual([])
    expect(f.strips).toEqual([])
    expect(countOf(people)).toBeNull()
    expect(userReads(server).length).toBeGreaterThan(reads)
    expect(within(row(people, 'bo')).queryByLabelText('Your password')).toBeNull()
  })

  it('state 10, 200 with the held sign-in still there: `Unlocked. The held sign-in still has to be allowed.`; the held pill, strip and count stay', async () => {
    const both = heldRow(lockedRow(BO), { country: 'PT' })
    const stillHeld = heldRow(BO, { country: 'PT' })
    const { people } = await open([[AVERY, INES, both], [AVERY, INES, stillHeld]], { ['POST ' + BO_PATH + '/unlock']: () => jsonReply({ username: 'bo', wasDisabled: false, wasLockedOut: true }) })
    await press(people)
    await waitFor(() => expect(rowFacts(row(people, 'bo')).done).not.toBeNull())
    const f = rowFacts(row(people, 'bo'))
    expect(f.done).toBe('Unlocked. The held sign-in still has to be allowed.')
    expect(f.holdPills).toEqual(['sign-in held'])
    expect(f.strips).toEqual([{ text: STRIP_HELD_PT, red: false, button: 'allow next sign-in' }])
    expect(countOf(people)).toEqual({ lines: ['1 sign-in held'], red: false })
  })

  it('401 invalid-credentials: `Incorrect password.`, field emptied and focused, the list not read again', async () => {
    const { server, people } = await open([AVERY, INES, lockedRow(BO)], { ['POST ' + BO_PATH + '/unlock']: () => problem('invalid-credentials', 401, 'incorrect password') })
    const reads = userReads(server).length
    const r = await press(people)
    expect(await alertIn(r)).toBe('Incorrect password.')
    expect(field(r, 'Your password').value).toBe('')
    expect(userReads(server).length).toBe(reads)
  })

  it('429: the page\'s existing too-many line, the panel stays', async () => {
    const { people } = await open([AVERY, INES, lockedRow(BO)], { ['POST ' + BO_PATH + '/unlock']: () => problem('rate-limited', 429, 'too many attempts, try again later') })
    const r = await press(people)
    expect(await alertIn(r)).toBe(TOO_MANY)
    expect(field(r, 'Your password')).toBeTruthy()
  })

  it('409: the server\'s own words, the panel stays', async () => {
    const detail = 'Set a password on your account to unlock others.'
    const { people } = await open([AVERY, INES, lockedRow(BO)], { ['POST ' + BO_PATH + '/unlock']: () => problem('no-local-password', 409, detail) })
    const r = await press(people)
    expect(await alertIn(r)).toBe(detail)
    expect(field(r, 'Your password')).toBeTruthy()
  })

  it('404 (the account is gone): the list is read again and the row with it', async () => {
    const { server, people } = await open([[AVERY, INES, lockedRow(BO)], [AVERY, INES]], { ['POST ' + BO_PATH + '/unlock']: () => problem('not-found', 404, 'no such account') })
    const reads = userReads(server).length
    await press(people)
    await waitFor(() => expect(userReads(server).length).toBeGreaterThan(reads))
    await waitFor(() => expect(within(people).queryByText('bo', { exact: true })).toBeNull())
  })

  it('unlocking a disabled account posts to the same route', async () => {
    const { server, people } = await open([[AVERY, INES, disabledRow(BO)], THREE_QUIET()], { ['POST ' + BO_PATH + '/unlock']: () => jsonReply({ username: 'bo', wasDisabled: true, wasLockedOut: false }) })
    await press(people)
    await waitFor(() => expect(rowFacts(row(people, 'bo')).done).toBe('Unlocked. bo can sign in now, with the password and authenticator app they already have.'))
    expect(server.to('POST', BO_PATH + '/unlock')).toHaveLength(1)
  })
})

describe('states 6 to 8: a held sign-in and the allow panel', () => {
  it('state 6: the amber pill, a strip with when and from what, `allow next sign-in`, and the count', async () => {
    const { people } = await open([AVERY, heldRow(INES), BO])
    const f = rowFacts(row(people, 'ines'))
    expect(f.pills).toEqual(['can only look', 'authenticator app', 'sign-in held'])
    expect(f.strips).toEqual([{ text: STRIP_HELD, red: false, button: 'allow next sign-in' }])
    expect(f.verbs).toEqual(OTHER_VERBS)
    expect(countOf(people)).toEqual({ lines: ['1 sign-in held'], red: false })
  })

  it('the count says `sign-ins held` from two', async () => {
    const { people } = await open([AVERY, heldRow(INES), heldRow(BO)])
    expect(countOf(people)).toEqual({ lines: ['2 sign-ins held'], red: false })
  })

  it('the browser is named, never the raw description, and as text', async () => {
    const marker = 'Mozilla/5.0 (X11; Linux x86_64) InventedBrowser/9.9 <b id="injected">raw-marker</b>'
    const { people } = await open([AVERY, heldRow(INES, { userAgent: marker }), BO])
    const r = row(people, 'ines')
    expect(r.textContent).not.toContain('raw-marker')
    expect(r.textContent).not.toContain('Mozilla')
    expect(rowFacts(r).strips[0].text).toBe('A sign-in was held at 21:52. Linux. Everything entered was right, then it stopped here.')
    expect(document.getElementById('injected')).toBeNull()
  })

  it('a description that says nothing known is `an unknown browser`', async () => {
    const { people } = await open([AVERY, heldRow(INES, { userAgent: '<img src=x onerror=alert(1)> zzz' }), BO])
    const r = row(people, 'ines')
    expect(rowFacts(r).strips[0].text).toBe('A sign-in was held at 21:52. An unknown browser. Everything entered was right, then it stopped here.')
    expect(r.querySelector('img')).toBeNull()
  })

  it('no description given at all is `an unknown browser` too', async () => {
    const { people } = await open([AVERY, heldRow(INES, { userAgent: undefined }), BO])
    expect(rowFacts(row(people, 'ines')).strips[0].text).toContain('An unknown browser')
  })

  it('an account that signs in with SSO only: the last sentence is the SSO one', async () => {
    const sso = { ...INES, hasLocalPassword: false, sso: true }
    const { people } = await open([AVERY, heldRow(sso), BO])
    expect(rowFacts(row(people, 'ines')).strips[0].text).toBe('A sign-in was held at 21:52. Firefox on Windows. The SSO sign-in went through, then stopped here.')
  })

  it('state 7: `Allow ines’s next sign-in`, both notes, Your password, cancel and `allow next sign-in`; no strip button; sends nothing yet', async () => {
    const { server, people } = await open([AVERY, heldRow(INES), BO])
    const r = row(people, 'ines')
    await fireEvent.click(btn(r, 'allow next sign-in'))
    const text = squash(r.textContent)
    expect(text).toContain('Allow ines’s next sign-in')
    for (const n of NOTES_ALLOW) expect(text).toContain(n)
    expect(field(r, 'Your password').type).toBe('password')
    expect(btn(r, 'cancel')).toBeTruthy()
    expect(within(r).getAllByRole('button', { name: 'allow next sign-in' })).toHaveLength(1)
    expect(rowFacts(r).strips).toEqual([{ text: STRIP_HELD, red: false, button: null }])
    expect(server.to('POST', INES_PATH + '/allow-sign-in')).toHaveLength(0)
  })

  it('state 8, 200: posts {password} to /allow-sign-in; the pill says until when, one line says what happens next, the hold is gone', async () => {
    const after = { ...INES, allowedUntil: T_ALLOWED }
    const { server, people } = await open([[AVERY, heldRow(INES), BO], [AVERY, after, BO]], { ['POST ' + INES_PATH + '/allow-sign-in']: () => jsonReply({ username: 'ines', allowedUntil: T_ALLOWED }) })
    const r = row(people, 'ines')
    await fireEvent.click(btn(r, 'allow next sign-in'))
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'allow next sign-in'))
    await waitFor(() => expect(rowFacts(row(people, 'ines')).done).not.toBeNull())
    const call = server.to('POST', INES_PATH + '/allow-sign-in')[0]
    expect(call.body).toEqual({ password: ADMIN_PW })
    expect(call.headers['x-requested-with']).toBe('birdcage')
    const f = rowFacts(row(people, 'ines'))
    expect(f.done).toBe('Allowed. ines’s next sign-in goes through from any browser or place until 22:14, once. They sign in again themselves. After that, a new browser or country is held again.')
    expect(f.pills).toEqual(['can only look', 'authenticator app', 'allowed until 22:14'])
    expect(f.holdPills).toEqual([])
    expect(f.strips).toEqual([])
    expect(countOf(people)).toBeNull()
  })

  it('401, 429, 409 and 404 on allow are said as on unlock', async () => {
    for (const [reply, want] of [
      [() => problem('invalid-credentials', 401, 'incorrect password'), 'Incorrect password.'],
      [() => problem('rate-limited', 429, 'too many attempts, try again later'), TOO_MANY],
      [() => problem('no-local-password', 409, 'Set a password on your account to unlock others.'), 'Set a password on your account to unlock others.'],
    ] as const) {
      const { people } = await open([AVERY, heldRow(INES), BO], { ['POST ' + INES_PATH + '/allow-sign-in']: reply })
      const r = row(people, 'ines')
      await fireEvent.click(btn(r, 'allow next sign-in'))
      await type(field(r, 'Your password'), ADMIN_PW)
      await fireEvent.click(lastBtn(r, 'allow next sign-in'))
      expect(await alertIn(r)).toBe(want)
      cleanup()
    }
  })

  it('404 on allow reads the list again', async () => {
    const { server, people } = await open([[AVERY, heldRow(INES), BO], [AVERY, BO]], { ['POST ' + INES_PATH + '/allow-sign-in']: () => problem('not-found', 404, 'no such account') })
    const reads = userReads(server).length
    const r = row(people, 'ines')
    await fireEvent.click(btn(r, 'allow next sign-in'))
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'allow next sign-in'))
    await waitFor(() => expect(userReads(server).length).toBeGreaterThan(reads))
    await waitFor(() => expect(within(people).queryByText('ines', { exact: true })).toBeNull())
  })
})

describe('state 9: locked out and held at once', () => {
  it('two pills, two strips each with its own button, one count of two lines; the country by name', async () => {
    const { people } = await open([AVERY, INES, heldRow(lockedRow(BO), { country: 'PT' })])
    const f = rowFacts(row(people, 'bo'))
    expect(f.holdPills).toEqual(['locked out', 'sign-in held'])
    expect(f.pills.slice(-2)).toEqual(['locked out', 'sign-in held'])
    expect(f.strips).toEqual([
      { text: STRIP_LOCKED, red: false, button: 'unlock' },
      { text: STRIP_HELD_PT, red: false, button: 'allow next sign-in' },
    ])
    expect(countOf(people)).toEqual({ lines: ['1 locked out', '1 sign-in held'], red: false })
  })

  it('each is lifted on its own: the allow panel leaves the other strip and its button', async () => {
    const { people } = await open([AVERY, INES, heldRow(lockedRow(BO), { country: 'PT' })])
    const r = row(people, 'bo')
    await fireEvent.click(btn(r, 'allow next sign-in'))
    expect(rowFacts(r).strips.map((s) => s.button)).toEqual(['unlock', null])
  })
})

describe('your own row', () => {
  it('never has `unlock` or `allow next sign-in`, whatever the list says of it', async () => {
    const mine = heldRow(lockedRow(AVERY))
    const { people } = await open([mine, INES, BO])
    const r = row(people, 'avery')
    expect(within(r).queryByRole('button', { name: 'unlock' })).toBeNull()
    expect(within(r).queryByRole('button', { name: 'allow next sign-in' })).toBeNull()
    const strips = rowFacts(r).strips
    expect(strips.length).toBe(2)
    expect(strips.every((s) => s.button === null)).toBe(true)
  })

  it('another admin\'s row does have them', async () => {
    const other = { ...INES, role: 'admin' }
    const { people } = await open([AVERY, lockedRow(other), BO])
    expect(rowFacts(row(people, 'ines')).strips[0].button).toBe('unlock')
  })
})

describe('the list is read again when a hold\'s time passes', () => {
  beforeEach(() => {
    vi.useRealTimers()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
  })

  async function openFake(users: unknown[][]) {
    const { mount } = await import('./App.holds.kit')
    location.hash = '#/settings'
    const server = mount({ hash: '#/settings', users: answers(...users), holds: holds() })
    await vi.waitFor(() => expect(screen.queryByRole('region', { name: 'people' })).not.toBeNull())
    await vi.waitFor(() => expect(within(screen.getByRole('region', { name: 'people' })).queryAllByRole('listitem').length).toBeGreaterThan(0))
    return server
  }

  it('the strip and pill are there before the time, and the page asks again after it: the strip and pill go', async () => {
    const server = await openFake([[AVERY, INES, lockedRow(BO)], THREE_QUIET()])
    const people = screen.getByRole('region', { name: 'people' })
    expect(rowFacts(row(people, 'bo')).holdPills).toEqual(['locked out'])
    expect(T_LOCKED).toBe('2026-09-05T22:19:00Z')
    const before = userReads(server).length

    // 22:04:31 now; the lockout ends at 22:19:00: not yet at 22:18.
    await vi.advanceTimersByTimeAsync(13 * 60 * 1000 + 30 * 1000)
    expect(userReads(server).length).toBe(before)
    expect(rowFacts(row(people, 'bo')).holdPills).toEqual(['locked out'])

    // Past it: one more read, and the answer no longer says locked.
    await vi.advanceTimersByTimeAsync(60 * 1000)
    await vi.waitFor(() => expect(userReads(server).length).toBeGreaterThan(before))
    await vi.waitFor(() => expect(rowFacts(row(people, 'bo')).holdPills).toEqual([]))
    expect(rowFacts(row(people, 'bo')).strips).toEqual([])
    expect(countOf(people)).toBeNull()
  })

  it('an answer that still says locked (the clocks differ) does not make the page ask in a loop', async () => {
    const server = await openFake([[AVERY, INES, lockedRow(BO)]])
    await vi.advanceTimersByTimeAsync(16 * 60 * 1000)
    await vi.waitFor(() => expect(userReads(server).length).toBeGreaterThan(1))
    const settled = userReads(server).length
    await vi.advanceTimersByTimeAsync(60 * 1000)
    expect(userReads(server).length).toBeLessThanOrEqual(settled + 1)
  })
})
void HOLDS_PATH
void USERS_PATH
void KIT
void disabledRow
