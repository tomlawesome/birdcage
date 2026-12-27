// #189 slice 2, fix review F3: a notice line ends at its own time even when every later read fails. A lockout or a
// disable that has run out is gone at the latest one background poll later, and the words ("tomorrow" or not) follow
// the current time. An entry that has not ended stays. A held sign-in carries no end, so it stays.
import { cleanup } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { problem, stubBrowser } from './door/testkit'
import { FakeEventSource, NOW, POLL_MS, acctBand, acctBands, answers, boldOf, disabledHold, heldHold, holdReads, holds, lockedHold, mount } from './App.holds.kit'

beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers()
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

const MIN = 60_000
const fail = () => problem('server-error', 500, 'boom')
/** The first read answers `first`; every read after it fails. Returns once the first is drawn. */
async function failingAfter(first: unknown) {
  const server = mount({ holds: answers(first, fail) })
  await vi.waitFor(() => expect(acctBands().length).toBeGreaterThan(0))
  return server
}
/** Moves the clock on, a poll at a time, so each poll is read (and fails). */
async function passTime(ms: number) {
  for (let left = ms; left > 0; left -= POLL_MS) await vi.advanceTimersByTimeAsync(Math.min(POLL_MS, left))
}

describe('F3: a line ends at its own time though the reads fail', () => {
  it('bo is locked until 22:19; every read after the first fails: after 22:19 the line is gone within one poll', async () => {
    const server = await failingAfter(holds(lockedHold('l1', 'bo')))
    expect(boldOf(acctBand(false))).toBe('bo is locked out until 22:19.')
    await passTime(14 * MIN)
    expect(boldOf(acctBand(false))).toBe('bo is locked out until 22:19.')
    await passTime(MIN + POLL_MS)
    expect(holdReads(server).length).toBeGreaterThan(2)
    expect(acctBand(false)).toBeNull()
    expect(acctBands()).toHaveLength(0)
  })

  it('a disabled sign-in ends the same way', async () => {
    await failingAfter(holds(disabledHold('d1', 'bo', '2026-09-05T22:30:00Z')))
    expect(boldOf(acctBand(true))).toBe('Sign-in as bo is disabled until 22:30.')
    await passTime(27 * MIN)
    expect(acctBand(true)).not.toBeNull()
    await passTime(MIN + POLL_MS)
    expect(acctBand(true)).toBeNull()
  })

  it('a line that has not ended stays; one that has goes while another stays: the lines end one by one', async () => {
    await failingAfter(holds(lockedHold('l1', 'bo'), disabledHold('d1', 'kit')))
    await passTime(16 * MIN)
    expect(acctBand(false)).toBeNull()
    expect(boldOf(acctBand(true))).toBe('Sign-in as kit is disabled until tomorrow 21:47.')
  })

  it('"tomorrow" follows the current time: after midnight the disable is "until 21:47", though the reads fail', async () => {
    await failingAfter(holds(disabledHold('d1', 'bo')))
    expect(boldOf(acctBand(true))).toBe('Sign-in as bo is disabled until tomorrow 21:47.')
    await passTime(2 * 60 * MIN)
    expect(boldOf(acctBand(true))).toBe('Sign-in as bo is disabled until tomorrow 21:47.')
    await passTime(30 * MIN)
    expect(boldOf(acctBand(true))).toBe('Sign-in as bo is disabled until 21:47.')
  })

  it('a held sign-in carries no end: it stays, hours later, though the reads fail', async () => {
    await failingAfter(holds(heldHold('h1', 'ines')))
    await passTime(5 * 60 * MIN)
    expect(boldOf(acctBand(false))).toContain('ines was held')
  })
})
