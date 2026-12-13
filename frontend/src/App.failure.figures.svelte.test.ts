// #282 (round 30): one figure of the cage page fails alone. Tests 1 to 5 of the README's "Tests the build needs".
import { cleanup, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { stubBrowser } from './door/testkit'
import { row } from './App.storage.kit'
import { alertNode, detailNode, FakeEventSource, NOW, alertIn, boom, bar, canaryFooterMock, componentMock, drawn, fails, foot, logged, main, reading, resetFails, sentenceMock, squash, start, visitorsMock } from './App.failure.kit'

vi.mock('./lib/sentence', async (o) => (await import('./App.failure.mocks')).sentenceMock((await o()) as never))
vi.mock('./lib/canary/sentence', async (o) => (await import('./App.failure.mocks')).canaryFooterMock((await o()) as never))
vi.mock('./lib/visitors', async (o) => (await import('./App.failure.mocks')).visitorsMock((await o()) as never))
vi.mock('./Tiles.svelte', async (o) => (await import('./App.failure.mocks')).componentMock((await o()) as never, 'tiles'))
void [sentenceMock, canaryFooterMock, visitorsMock, componentMock]

let spy: ReturnType<typeof vi.spyOn>
beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  localStorage.clear()
  location.hash = ''
  resetFails()
  spy = vi.spyOn(console, 'error').mockImplementation(() => {})
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  onSignedOut(() => {})
  location.hash = ''
})

const HERO = 'The summary could not be worked out.'
const SUB = 'Everything below is still live. The summary is tried again with each reading.'

describe('F1: the sentence throws', () => {
  it('both level-1 lines sit in one alert; the page below and the shell stay; the footer is empty', async () => {
    fails.sentence = boom()
    await start()
    const m = main()
    const a = await alertNode(m)
    expect(a).not.toBeNull()
    expect(squash(a.querySelector('.hero')?.textContent)).toBe(HERO)
    expect(squash(a.querySelector('.sub')?.textContent)).toBe(SUB)
    expect(squash(m.textContent)).not.toContain('listening for the cage')
    expect(drawn(m)).toEqual({ tiles: true, events: true })
    expect(squash(bar().textContent)).toMatch(/phoning home|agents/)
    expect(squash(bar().textContent)).not.toContain('status not worked out')
    expect(screen.getByRole('navigation', { name: 'Pages' })).toBeTruthy()
    expect(squash(foot().textContent)).toBe('')
  })
})

describe('F2: the next reading where it does not throw', () => {
  it('the sentence is back and the alert is gone', async () => {
    fails.sentence = boom()
    const server = await start()
    await waitFor(() => expect(alertIn(main())).not.toBeNull())
    fails.sentence = null
    await reading(server)
    await waitFor(() => expect(alertIn(main())).toBeNull())
    expect(squash(main().textContent)).not.toContain(HERO)
    expect(squash(main().querySelector('.hero')?.textContent)).not.toBe('')
    expect(squash(foot().textContent)).not.toBe('')
  })
})

describe('F3: two failing readings in a row', () => {
  it('the alert is the same node, and the error is logged once with the thrown error', async () => {
    const e = boom()
    fails.sentence = e
    const server = await start()
    const first = await alertNode(main())
    expect(first).not.toBeNull()
    await reading(server)
    await reading(server)
    expect(alertIn(main())).toBe(first)
    expect(first.isConnected).toBe(true)
    const calls = logged(spy)
    expect(calls).toHaveLength(1)
    expect(calls[0][0]).toBe('birdcage: the summary failed')
    expect(calls[0][1]).toBe(e)
  })
})

describe('F4: the count throws', () => {
  it('the top bar says so; chips, mail, storage item and account menu stay; the page draws; the group line is quiet', async () => {
    fails.status = boom('TypeError', 'x', 'computeStatus')
    await start('#/', row('close').body)
    await waitFor(() => expect(squash(bar().textContent)).toContain('status not worked out'))
    expect(bar().querySelector('.dim')?.textContent).toContain('status not worked out')
    expect(screen.getByRole('button', { name: '24 h' })).toBeTruthy()
    expect(squash(bar().textContent)).toMatch(/mail/)
    expect(bar().querySelector('.stg')).not.toBeNull()
    expect(screen.getByRole('button', { name: /^avery \(/ })).toBeTruthy()
    expect(bar().querySelector('.vl')).toBeNull()
    const m = main()
    expect(squash(m.textContent)).not.toContain('listening for the cage')
    expect(drawn(m)).toEqual({ tiles: true, events: true })
    expect(squash(m.querySelector('.head .grp')?.textContent)).toBe('the cage · sat 5 sep · 22:04:31')
    expect(logged(spy).map((c) => c[0])).toEqual(['birdcage: the status failed'])
  })
})

describe('F5: the footer throws', () => {
  it('the footer is empty, the page is otherwise normal, no alert, one log', async () => {
    const e = boom('TypeError', 'x', 'computeFooter')
    fails.footer = e
    const server = await start()
    await waitFor(() => expect(main().querySelector('.hero')).not.toBeNull())
    await reading(server)
    const m = main()
    expect(squash(foot().textContent)).toBe('')
    expect(alertIn(m)).toBeNull()
    expect(squash(m.querySelector('.hero')?.textContent)).not.toContain('could not be worked out')
    expect(drawn(m)).toEqual({ tiles: true, events: true })
    expect(squash(bar().textContent)).not.toContain('status not worked out')
    const calls = logged(spy)
    expect(calls).toHaveLength(1)
    expect(calls[0]).toEqual(['birdcage: the footer failed', e])
  })
})
