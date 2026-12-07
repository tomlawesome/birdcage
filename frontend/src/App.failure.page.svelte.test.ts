// #282 (round 30): the page cannot be drawn (level 2). Tests 6 to 9 of the README's "Tests the build needs".
import { cleanup, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { stubBrowser } from './door/testkit'
import { row } from './App.storage.kit'
import { alertNode, detailNode, FakeEventSource, NOW, alertIn, boom, bar, canaryFooterMock, componentMock, fails, foot, main, reading, resetFails, sentenceMock, squash, start, visitorsMock } from './App.failure.kit'

vi.mock('./lib/sentence', async (o) => (await import('./App.failure.mocks')).sentenceMock((await o()) as never))
vi.mock('./lib/canary/sentence', async (o) => (await import('./App.failure.mocks')).canaryFooterMock((await o()) as never))
vi.mock('./lib/visitors', async (o) => (await import('./App.failure.mocks')).visitorsMock((await o()) as never))
vi.mock('./Tiles.svelte', async (o) => (await import('./App.failure.mocks')).componentMock((await o()) as never, 'tiles'))
vi.mock('./CanaryPage.svelte', async (o) => (await import('./App.failure.mocks')).componentMock((await o()) as never, 'canaryPage'))
void [sentenceMock, canaryFooterMock, visitorsMock, componentMock]

beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(NOW)
  localStorage.clear()
  location.hash = ''
  resetFails()
  vi.spyOn(console, 'error').mockImplementation(() => {})
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  onSignedOut(() => {})
  location.hash = ''
})

const CAGE = 'the cage page could not be drawn · retrying in 30 s'
const OTHER = 'this page could not be drawn · retrying in 30 s'

describe('F6: a child (Tiles) throws while drawing', () => {
  it('the cage line is an alert in main; the shell stays; other pages draw; the cage tries again', async () => {
    fails.tiles = boom('TypeError', 'x', 'Tiles')
    await start('#/', row('close').body)
    const a = await alertNode(main())
    expect(a).not.toBeNull()
    expect(squash(a.textContent)).toContain(CAGE)
    expect(a.closest('main')).not.toBeNull()
    expect(squash(main().textContent)).not.toContain('listening for the cage')
    expect(bar()).not.toBeNull()
    expect(screen.getByRole('button', { name: /^avery \(/ })).toBeTruthy()
    expect(screen.getByRole('navigation', { name: 'Pages' })).toBeTruthy()
    expect(bar().querySelector('.stg')).not.toBeNull()
    expect(document.querySelector('.ntc')).not.toBeNull()

    location.hash = '#/visitors'
    const v = await screen.findByRole('main', { name: 'visitors' })
    await waitFor(() => expect(squash(v.textContent)).toMatch(/\d+ addresses?/))
    expect(squash(v.textContent)).not.toContain('could not be drawn')
    location.hash = '#/settings'
    const s = await screen.findByRole('main', { name: 'settings' })
    expect(squash(s.textContent)).not.toContain('could not be drawn')
    expect(squash(s.textContent)).not.toBe('')

    fails.tiles = null
    location.hash = '#/'
    await waitFor(() => expect(main().querySelector('.tiles')).not.toBeNull())
    expect(alertIn(main())).toBeNull()
  })
})

describe('F7: level 2 clears on the next reading', () => {
  it('once the child stops throwing, the page is drawn again with no reload', async () => {
    fails.tiles = boom()
    const server = await start()
    await waitFor(() => expect(squash(alertIn(main())?.textContent)).toContain(CAGE))
    fails.tiles = null
    await reading(server)
    await waitFor(() => expect(main().querySelector('.tiles')).not.toBeNull())
    expect(alertIn(main())).toBeNull()
    expect(squash(main().textContent)).not.toContain('could not be drawn')
  })
  it('while the child still throws, a reading leaves the one line (same node)', async () => {
    fails.tiles = boom()
    const server = await start()
    const a = await alertNode(main())
    await reading(server)
    expect(alertIn(main())).toBe(a)
  })
})

describe('F8: the thrown message appears nowhere', () => {
  const marker = 'call 555 0100'
  const msg = () => new Error(`<b>${marker}</b>`)
  it('level 1', async () => {
    fails.sentence = msg()
    await start()
    await waitFor(() => expect(alertIn(main())).not.toBeNull())
    expect(document.body.textContent).not.toContain(marker)
    expect(document.body.innerHTML).not.toContain(marker)
  })
  it('level 2', async () => {
    fails.tiles = msg()
    await start()
    await waitFor(() => expect(alertIn(main())).not.toBeNull())
    expect(document.body.textContent).not.toContain(marker)
    expect(document.body.innerHTML).not.toContain(marker)
    expect(foot()).not.toBeNull()
  })
})

describe('F9: a canary page whose child throws', () => {
  it('shows the "this page" line as an alert, with the shell around it', async () => {
    fails.canaryPage = boom('TypeError', 'x', 'CanaryPage')
    await start('#/canaries/canary-iot')
    const m = await screen.findByRole('main', { name: 'canary-iot' })
    const a = await alertNode(m)
    expect(squash(a.textContent)).toContain(OTHER)
    expect(squash(a.textContent)).not.toContain(CAGE)
    expect(bar()).not.toBeNull()
    expect(screen.getByRole('navigation', { name: 'Pages' })).toBeTruthy()
  })
})
