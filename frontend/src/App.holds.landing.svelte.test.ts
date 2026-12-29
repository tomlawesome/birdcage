// #189 slice 2, fix review F1: `people` on a notice line lands on an account THAT LINE names. Where a line names
// several accounts, or only counts them, it lands on the first of the accounts it covers, in the ranking the
// settings page uses (disabled, then held, then locked; then by name). What a person sees and presses: the line, the
// `people` link, and which button has the focus on the settings page.
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { stubBrowser } from './door/testkit'
import { AVERY, BO, FakeEventSource, HIDDEN_KEY, INES, KIT, NOW, T_HELD, acctBand, boldOf, disabledHold, disabledRow, heldHold, heldRow, holds, lockedHold, lockedRow, mount, row } from './App.holds.kit'

let scrolled: Element[]
beforeEach(() => {
  stubBrowser()
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  localStorage.clear()
  location.hash = ''
  scrolled = []
  Element.prototype.scrollIntoView = function (this: Element) {
    scrolled.push(this)
  }
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  onSignedOut(() => {})
  location.hash = ''
  delete (Element.prototype as any).scrollIntoView
})

const line = (red: boolean) => waitFor(() => expect(acctBand(red)).not.toBeNull(), { timeout: 5000 })
/** Presses `people` on the red or the amber line and waits for the settings page's list. */
async function pressPeople(red: boolean) {
  await line(red)
  await fireEvent.click(within(acctBand(red)!).getByRole('link', { name: 'people' }))
  const people = await screen.findByRole('region', { name: 'people' })
  await waitFor(() => expect(within(people).queryAllByRole('listitem').length).toBeGreaterThan(0))
  return people
}
const focusIs = (people: HTMLElement, who: string, button: string) =>
  waitFor(() => expect(document.activeElement).toBe(within(row(people, who)).getByRole('button', { name: button })))

describe('F1: `people` lands on an account the line names', () => {
  it('case A: ines\'s held sign-in is hidden, bo is locked out; the line names bo only, and bo\'s `unlock` has the focus', async () => {
    localStorage.setItem(HIDDEN_KEY, JSON.stringify([{ id: 'h1', at: T_HELD }]))
    mount({ holds: holds(heldHold('h1', 'ines'), lockedHold('l1', 'bo')), users: [AVERY, heldRow(INES), lockedRow(BO)] })
    await line(false)
    expect(boldOf(acctBand(false))).toBe('bo is locked out until 22:19.')
    const people = await pressPeople(false)
    await waitFor(() => expect(scrolled).toContain(row(people, 'bo')))
    await focusIs(people, 'bo', 'unlock')
    expect(scrolled).not.toContain(row(people, 'ines'))
  })

  describe('case B: bo is disabled (red line), ines is held (amber line)', () => {
    const open = () => mount({ holds: holds(disabledHold('d1', 'bo'), heldHold('h1', 'ines')), users: [AVERY, heldRow(INES), disabledRow(BO)] })

    it('the red line lands on bo\'s `unlock` (this already holds today)', async () => {
      open()
      const people = await pressPeople(true)
      await focusIs(people, 'bo', 'unlock')
    })

    it('the amber line lands on ines\'s `allow next sign-in`', async () => {
      open()
      const people = await pressPeople(false)
      await waitFor(() => expect(scrolled).toContain(row(people, 'ines')))
      await focusIs(people, 'ines', 'allow next sign-in')
    })
  })

  it('a line that only counts accounts lands on the first of the accounts it covers, by name, not on a disabled account of the red line', async () => {
    mount({
      holds: holds(disabledHold('d1', 'bo'), lockedHold('l1', 'kit'), lockedHold('l2', 'ines'), lockedHold('l3', 'avery2')),
      users: [AVERY, lockedRow(INES), disabledRow(BO), lockedRow(KIT), lockedRow({ ...INES, id: 'u5', username: 'avery2' })],
    })
    await line(false)
    expect(boldOf(acctBand(false))).toBe('3 accounts are locked out.')
    const people = await pressPeople(false)
    await focusIs(people, 'avery2', 'unlock')
  })

  it('a line that names two kinds lands on the held account first, as the settings page ranks them', async () => {
    mount({
      holds: holds(disabledHold('d1', 'bo'), lockedHold('l1', 'kit'), heldHold('h1', 'ines')),
      users: [AVERY, heldRow(INES), disabledRow(BO), lockedRow(KIT)],
    })
    await line(false)
    expect(boldOf(acctBand(false))).toBe('kit is locked out, and a sign-in as ines was held.')
    const people = await pressPeople(false)
    await focusIs(people, 'ines', 'allow next sign-in')
  })
})
