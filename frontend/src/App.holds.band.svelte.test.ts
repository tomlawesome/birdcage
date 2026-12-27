// #189 slice 2 (specification 4.3, test 18b): the notice under the top bar about locked, disabled and held accounts,
// on every page, for an admin only. Words: round 33 (README "Exact words", index.html states 11 to 15). The words of
// each line are pinned in lib/holds.test.ts; here are the places, colours, regions, hide, the reads and the landing.
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { deferred, jsonReply, problem, stubBrowser } from './door/testkit'
import { FakeEventSource, NOW, ADMIN_PW, AVERY, BACKGROUND, BO, HIDDEN_KEY, HOLDS, INES, KIT, POLL_MS, T_HELD, acctBand, acctBands, allBands, answers, before, boldOf, btn, disabledHold, field, heldHold, heldRow, holdReads, holds, lastBtn, ready, linksOf, lockedHold, lockedRow, mount, row, textOf, type, userReads } from './App.holds.kit'
import { PA, apprise, failing, ntfy, status, T_TODAY } from './App.phonealerts.kit'
import { body, storageRow } from './App.holds.kit'

beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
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

const HELD_INES = holds(heldHold('h1', 'ines'))
const LOCKED_BO = holds(lockedHold('l1', 'bo'))
const appears = (red?: boolean) => waitFor(() => expect(acctBand(red)).not.toBeNull(), { timeout: 5000 })
/** Waits for the first read and for the page to have had time to draw it. */
async function quiet(server: Parameters<typeof holdReads>[0]) {
  await vi.waitFor(() => expect(holdReads(server).length).toBeGreaterThan(0))
  await new Promise((r) => setTimeout(r, 20))
}

describe('who gets it', () => {
  it('an admin, on the overview, sees the amber line for a lockout, with `people` and no `hide`', async () => {
    mount({ holds: LOCKED_BO })
    await appears(false)
    expect(boldOf(acctBand())).toBe('bo is locked out until 22:19.')
    expect(textOf(acctBand())).toBe('bo is locked out until 22:19. Too many failed sign-ins. It lifts itself then.')
    expect(linksOf(acctBand()!)).toEqual(['people'])
  })

  it.each([['viewer'], ['user']])('a %s gets nothing, and the holds route is never asked for, however long the page stays open', async (role) => {
    vi.useRealTimers()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
    const server = mount({ over: { username: 'wren', role }, holds: LOCKED_BO })
    await vi.advanceTimersByTimeAsync(POLL_MS * 3)
    expect(holdReads(server)).toHaveLength(0)
    expect(acctBands()).toHaveLength(0)
  })

  it('nothing held: no band', async () => {
    const server = mount({ holds: holds() })
    await quiet(server)
    expect(acctBands()).toHaveLength(0)
  })

  it('it is on every page, the settings page included', async () => {
    for (const hash of ['#/', '#/settings', '#/visitors', '#/history']) {
      mount({ hash, holds: LOCKED_BO })
      await appears(false)
      expect(acctBands(), hash).toHaveLength(1)
      cleanup()
      location.hash = ''
    }
  })
})

describe('at most one red line and one amber line', () => {
  it('a disabled account and a lockout: one red, one amber, each in its colour', async () => {
    mount({ holds: holds(disabledHold('d1', 'bo'), lockedHold('l1', 'kit'), heldHold('h1', 'ines')) })
    await appears(true)
    await appears(false)
    expect(acctBands()).toHaveLength(2)
    expect(boldOf(acctBand(true))).toBe('Sign-in as bo is disabled until tomorrow 21:47.')
    expect(boldOf(acctBand(false))).toBe('kit is locked out, and a sign-in as ines was held.')
    expect(before(acctBand(true)!, acctBand(false)!)).toBe(true)
  })

  it('two accounts are named; from three, a count', async () => {
    mount({ holds: holds(lockedHold('a', 'ash'), lockedHold('b', 'bo')) })
    await appears(false)
    expect(boldOf(acctBand())).toContain('ash')
    expect(boldOf(acctBand())).toContain('bo')
    cleanup()
    mount({ holds: holds(lockedHold('a', 'ash'), lockedHold('b', 'bo'), lockedHold('c', 'cy'), lockedHold('k', 'kit')) })
    await appears(false)
    expect(boldOf(acctBand())).toBe('4 accounts are locked out.')
    expect(textOf(acctBand())).toContain('Someone may be guessing passwords.')
  })

  it('many holds still make no more than two bands', async () => {
    const many: unknown[] = []
    for (let i = 0; i < 9; i++) many.push(disabledHold('d' + i, 'd' + i), lockedHold('l' + i, 'l' + i), heldHold('h' + i, 'h' + i))
    mount({ holds: holds(...many) })
    await appears(true)
    await appears(false)
    expect(acctBands()).toHaveLength(2)
  })
})

describe('where it sits among the other bands, and how it is announced', () => {
  const BAD_PHONE = status(ntfy(failing(T_TODAY, 'token-refused', { status: 403 })))
  const bandOf = (re: RegExp) => allBands().find((b) => re.test(b.querySelector('.t')?.textContent ?? ''))
  const phone = () => bandOf(/^Phone alerts/)
  const storage = () => bandOf(/torage/)

  it('red: the storage band, then the accounts line; amber: the phone alerts line, then the accounts line, under them', async () => {
    mount({ holds: holds(disabledHold('d1', 'bo'), heldHold('h1', 'ines')), storage: storageRow('over').body, routes: { [PA]: () => jsonReply(BAD_PHONE) } })
    await appears(true)
    await appears(false)
    await waitFor(() => expect(phone()).toBeTruthy())
    const order = [storage()!, acctBand(true)!, phone()!, acctBand(false)!]
    for (let i = 0; i < order.length - 1; i++) expect(before(order[i], order[i + 1]), String(i)).toBe(true)
  })

  it('amber storage, phone alerts, then accounts, all amber, in that order', async () => {
    mount({ holds: HELD_INES, storage: storageRow('close').body, routes: { [PA]: () => jsonReply(BAD_PHONE) } })
    await appears(false)
    await waitFor(() => expect(phone()).toBeTruthy())
    const order = [storage()!, phone()!, acctBand(false)!]
    for (let i = 0; i < order.length - 1; i++) expect(before(order[i], order[i + 1]), String(i)).toBe(true)
  })

  it('it coexists: hiding the storage band leaves it', async () => {
    mount({ holds: LOCKED_BO, storage: storageRow('close').body })
    await appears(false)
    await fireEvent.click(within(storage()!).getByRole('button', { name: 'hide' }))
    await waitFor(() => expect(storage()).toBeUndefined())
    expect(acctBand(false)).not.toBeNull()
  })

  it('red is an alert; amber is a status region that was in the page before it filled', async () => {
    const d = deferred<Response>()
    const server = mount({ holds: () => d.promise as never })
    await ready(server)
    const regions = Array.from(document.querySelectorAll('[role="status"]'))
    expect(regions.length).toBeGreaterThan(0)
    d.resolve(jsonReply(holds(disabledHold('d1', 'bo'), lockedHold('l1', 'kit'))))
    await appears(true)
    await appears(false)
    expect(acctBand(true)!.closest('[role="alert"]')).not.toBeNull()
    expect(acctBand(true)!.closest('[role="status"]')).toBeNull()
    const live = acctBand(false)!.closest('[role="status"]')
    expect(live).not.toBeNull()
    expect(regions).toContain(live)
    expect(acctBand(false)!.closest('[role="alert"]')).toBeNull()
  })

  it('an amber line arriving later fills the same region node', async () => {
    vi.useRealTimers()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
    const server = mount({ holds: answers(holds(), LOCKED_BO) })
    await vi.waitFor(() => expect(holdReads(server).length).toBeGreaterThan(0))
    await ready(server)
    await vi.advanceTimersByTimeAsync(0)
    const regions = Array.from(document.querySelectorAll('[role="status"]'))
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await vi.waitFor(() => expect(acctBand(false)).not.toBeNull())
    expect(regions).toContain(acctBand(false)!.closest('[role="status"]'))
  })
})

describe('hide', () => {
  it('a held-only line has `hide`; pressing it removes the line and remembers it in the browser by id and time', async () => {
    mount({ holds: HELD_INES })
    await appears(false)
    expect(linksOf(acctBand()!)).toEqual(['people', 'hide'])
    await fireEvent.click(within(acctBand()!).getByRole('button', { name: 'hide' }))
    await waitFor(() => expect(acctBand()).toBeNull())
    expect(JSON.parse(localStorage.getItem(HIDDEN_KEY)!)).toEqual([{ id: 'h1', at: T_HELD }])
  })

  it('it stays hidden after a reload and through a later read of the same hold', async () => {
    localStorage.setItem(HIDDEN_KEY, JSON.stringify([{ id: 'h1', at: T_HELD }]))
    const server = mount({ holds: HELD_INES })
    await quiet(server)
    expect(acctBands()).toHaveLength(0)
  })

  it('a new held sign-in on the same account brings the band back', async () => {
    localStorage.setItem(HIDDEN_KEY, JSON.stringify([{ id: 'h1', at: T_HELD }]))
    mount({ holds: holds(heldHold('h1', 'ines', '2026-09-05T22:01:00Z')) })
    await appears(false)
    expect(boldOf(acctBand())).toBe('A sign-in as ines was held at 22:01.')
  })

  it('a hold on another account is shown though ines\'s is hidden', async () => {
    localStorage.setItem(HIDDEN_KEY, JSON.stringify([{ id: 'h1', at: T_HELD }]))
    mount({ holds: holds(heldHold('h1', 'ines'), heldHold('h2', 'kit')) })
    await appears(false)
    expect(boldOf(acctBand())).toBe('A sign-in as kit was held at 21:52.')
  })

  it('a hold that arrives on a later read comes up though an earlier one is hidden', async () => {
    vi.useRealTimers()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
    localStorage.setItem(HIDDEN_KEY, JSON.stringify([{ id: 'h1', at: T_HELD }]))
    mount({ holds: answers(HELD_INES, holds(heldHold('h1', 'ines'), heldHold('h2', 'kit', '2026-09-05T22:10:00Z'))) })
    await vi.advanceTimersByTimeAsync(0)
    expect(acctBands()).toHaveLength(0)
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await vi.waitFor(() => expect(acctBand(false)).not.toBeNull())
    expect(boldOf(acctBand())).toBe('A sign-in as kit was held at 22:10.')
  })

  it.each([
    ['locked out', LOCKED_BO, false],
    ['disabled', holds(disabledHold('d1', 'bo')), true],
    ['locked and held on one account', holds(lockedHold('l1', 'bo'), heldHold('h1', 'bo')), false],
  ])('%s: never hideable, and a stored hide for the held sign-in does not hide the lockout', async (_what, h, red) => {
    localStorage.setItem(HIDDEN_KEY, JSON.stringify([{ id: 'h1', at: T_HELD }]))
    mount({ holds: h })
    await appears(red)
    expect(linksOf(acctBand()!)).toEqual(['people'])
    expect(within(acctBand()!).queryByRole('button', { name: 'hide' })).toBeNull()
  })

  it('a hide stored for the held sign-in leaves a lockout on the same account showing, still without `hide`', async () => {
    localStorage.setItem(HIDDEN_KEY, JSON.stringify([{ id: 'l1', at: T_HELD }]))
    mount({ holds: holds(heldHold('l1', 'bo'), lockedHold('l1', 'bo')) })
    await appears(false)
    expect(boldOf(acctBand())).toBe('bo is locked out until 22:19.')
  })
})

describe('what the page does with the text it shows', () => {
  it('the same answer again leaves the band\'s nodes and text untouched', async () => {
    vi.useRealTimers()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
    mount({ holds: answers(LOCKED_BO, LOCKED_BO, LOCKED_BO) })
    await vi.waitFor(() => expect(acctBand(false)).not.toBeNull())
    const band = acctBand(false)!
    const t = band.querySelector('.t')!
    const bold = band.querySelector('.t b')!
    const seen: MutationRecord[] = []
    const mo = new MutationObserver((r) => seen.push(...r))
    mo.observe(band.closest('[role="status"]') ?? band.parentElement!, { childList: true, subtree: true, characterData: true })
    await vi.advanceTimersByTimeAsync(POLL_MS * 2)
    await Promise.resolve()
    seen.push(...mo.takeRecords())
    mo.disconnect()
    expect(acctBand(false)).toBe(band)
    expect(band.querySelector('.t')).toBe(t)
    expect(band.querySelector('.t b')).toBe(bold)
    expect(seen).toHaveLength(0)
  })

  it('a changed answer is drawn', async () => {
    vi.useRealTimers()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
    mount({ holds: answers(LOCKED_BO, holds(lockedHold('l1', 'bo'), lockedHold('l2', 'kit'))) })
    await vi.waitFor(() => expect(acctBand(false)).not.toBeNull())
    const first = boldOf(acctBand())
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await vi.waitFor(() => expect(boldOf(acctBand())).not.toBe(first))
  })

  it('names and times are text, not markup', async () => {
    mount({ holds: holds(lockedHold('l1', '<i id="injected">x</i>')) })
    await appears(false)
    expect(document.getElementById('injected')).toBeNull()
    expect(boldOf(acctBand())).toContain('<i id="injected">x</i>')
  })
})

describe('a read that fails', () => {
  const afterFirst = async (second: () => Response) => {
    vi.useRealTimers()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
    const server = mount({ holds: answers(LOCKED_BO, second) })
    await vi.waitFor(() => expect(acctBand(false)).not.toBeNull())
    const text = textOf(acctBand())
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await vi.waitFor(() => expect(holdReads(server).length).toBeGreaterThanOrEqual(2))
    await vi.advanceTimersByTimeAsync(10)
    return text
  }

  it('an error answer keeps the last answer on the page, and no error band appears', async () => {
    const text = await afterFirst(() => problem('server-error', 500, 'boom'))
    expect(textOf(acctBand())).toBe(text)
    expect(acctBands()).toHaveLength(1)
    expect(allBands()).toHaveLength(1)
  })

  it('an answer that is not JSON keeps it too', async () => {
    const text = await afterFirst(() => new Response('<html>nope</html>', { status: 200, headers: { 'content-type': 'text/html' } }))
    expect(textOf(acctBand())).toBe(text)
  })

  it('an answer with no `holds` keeps it too', async () => {
    const text = await afterFirst(() => jsonReply({ other: true }))
    expect(textOf(acctBand())).toBe(text)
  })

  it('a first read that fails draws nothing and no error', async () => {
    const server = mount({ holds: () => problem('server-error', 500, 'boom') })
    await quiet(server)
    expect(allBands()).toHaveLength(0)
    expect(screen.queryByText(/boom/)).toBeNull()
  })
})

describe('the reads', () => {
  beforeEach(() => {
    vi.useRealTimers()
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
  })

  it('the first read is asked for as a person would; every poll after it is marked as a background read', async () => {
    const server = mount({ holds: LOCKED_BO })
    await vi.waitFor(() => expect(holdReads(server).length).toBe(1))
    expect(holdReads(server)[0].headers[BACKGROUND]).toBeUndefined()
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await vi.waitFor(() => expect(holdReads(server).length).toBe(2))
    expect(holdReads(server)[1].headers[BACKGROUND]).toBe('1')
    await vi.advanceTimersByTimeAsync(POLL_MS)
    await vi.waitFor(() => expect(holdReads(server).length).toBe(3))
    expect(holdReads(server)[2].headers[BACKGROUND]).toBe('1')
  })

  it('one read in each 30 seconds: no doubling, on the overview or after moving to another page', async () => {
    const server = mount({ holds: LOCKED_BO })
    await vi.waitFor(() => expect(holdReads(server).length).toBe(1))
    await vi.advanceTimersByTimeAsync(POLL_MS * 4 + 500)
    expect(holdReads(server).length).toBe(5)
    location.hash = '#/visitors'
    await vi.advanceTimersByTimeAsync(0)
    const at = holdReads(server).length
    await vi.advanceTimersByTimeAsync(POLL_MS * 4)
    expect(holdReads(server).length - at).toBeGreaterThanOrEqual(3)
    expect(holdReads(server).length - at).toBeLessThanOrEqual(5)
  })

  it('the poll stops when the page is taken down (unmounted); a real sign-out is tested in App.holds.session.svelte.test.ts', async () => {
    const server = mount({ holds: LOCKED_BO })
    await vi.waitFor(() => expect(holdReads(server).length).toBe(1))
    cleanup()
    const at = holdReads(server).length
    await vi.advanceTimersByTimeAsync(POLL_MS * 3)
    expect(holdReads(server).length).toBe(at)
  })

  it('a people verb that succeeds makes the band read again at once', async () => {
    const reply = { username: 'bo', wasDisabled: false, wasLockedOut: true }
    const server = mount({
      hash: '#/settings',
      holds: answers(LOCKED_BO, holds()),
      users: answers([AVERY, INES, lockedRow(BO)], [AVERY, INES, BO]),
      routes: { 'POST /api/auth/users/u3/unlock': () => jsonReply(reply) },
    })
    const people = await screen.findByRole('region', { name: 'people' })
    await within(people).findAllByRole('listitem')
    await vi.waitFor(() => expect(acctBand(false)).not.toBeNull())
    const reads = holdReads(server).length
    const r = row(people, 'bo')
    await fireEvent.click(btn(r, 'unlock'))
    await type(field(r, 'Your password'), ADMIN_PW)
    await fireEvent.click(lastBtn(r, 'unlock'))
    await vi.waitFor(() => expect(holdReads(server).length).toBeGreaterThan(reads))
    await vi.waitFor(() => expect(acctBand(false)).toBeNull())
    expect(userReads(server).length).toBeGreaterThan(1)
  })
})

describe('the `people` link', () => {
  let scrolled: Element[]
  beforeEach(() => {
    scrolled = []
    Element.prototype.scrollIntoView = function (this: Element) {
      scrolled.push(this)
    }
  })
  afterEach(() => {
    delete (Element.prototype as any).scrollIntoView
  })

  it('from another page: opens settings, the first held row is scrolled to and its lift button has the focus', async () => {
    mount({ hash: '#/', holds: holds(lockedHold('l1', 'bo'), heldHold('h1', 'ines')), users: [AVERY, heldRow(INES), lockedRow(BO)] })
    await appears(false)
    await fireEvent.click(within(acctBand()!).getByRole('link', { name: 'people' }))
    expect(location.hash).toBe('#/settings')
    const people = await screen.findByRole('region', { name: 'people' })
    await waitFor(() => expect(within(people).queryAllByRole('listitem').length).toBeGreaterThan(0))
    const first = row(people, 'ines')
    await waitFor(() => expect(scrolled).toContain(first))
    await waitFor(() => expect(document.activeElement).toBe(within(first).getByRole('button', { name: 'allow next sign-in' })))
  })

  it('a locked account is landed on at its `unlock` button', async () => {
    mount({ hash: '#/', holds: LOCKED_BO, users: [AVERY, INES, lockedRow(BO)] })
    await appears(false)
    await fireEvent.click(within(acctBand()!).getByRole('link', { name: 'people' }))
    const people = await screen.findByRole('region', { name: 'people' })
    await waitFor(() => expect(within(people).queryAllByRole('listitem').length).toBeGreaterThan(0))
    await waitFor(() => expect(document.activeElement).toBe(within(row(people, 'bo')).getByRole('button', { name: 'unlock' })))
  })

  it('already on settings: the same click scrolls and focuses again', async () => {
    mount({ hash: '#/settings', holds: LOCKED_BO, users: [AVERY, INES, lockedRow(BO)] })
    const people = await screen.findByRole('region', { name: 'people' })
    await within(people).findAllByRole('listitem')
    await appears(false)
    ;(document.activeElement as HTMLElement | null)?.blur()
    scrolled.length = 0
    await fireEvent.click(within(acctBand()!).getByRole('link', { name: 'people' }))
    await waitFor(() => expect(scrolled).toContain(row(people, 'bo')))
    await waitFor(() => expect(document.activeElement).toBe(within(row(people, 'bo')).getByRole('button', { name: 'unlock' })))
  })

  it('it is a link to #/settings', async () => {
    mount({ holds: LOCKED_BO })
    await appears(false)
    expect(within(acctBand()!).getByRole('link', { name: 'people' }).getAttribute('href')).toBe('#/settings')
  })
})
void HOLDS
void KIT
void apprise
void body
