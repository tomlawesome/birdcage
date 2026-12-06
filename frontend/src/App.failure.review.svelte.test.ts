// #282 review, rules 3 to 5 (and 6, the once-only log). Written from the review note.
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { stubBrowser } from './door/testkit'
import { row } from './App.storage.kit'
import { alertNode, detailNode, detailText, detail, FakeEventSource, NOW, alertIn, boom, bar, canaryFooterMock, componentMock, fails, foot, main, reading, resetFails, sentenceMock, squash, start, visitorsMock } from './App.failure.kit'

vi.mock('./lib/sentence', async (o) => (await import('./App.failure.mocks')).sentenceMock((await o()) as never))
vi.mock('./lib/canary/sentence', async (o) => (await import('./App.failure.mocks')).canaryFooterMock((await o()) as never))
vi.mock('./lib/visitors', async (o) => (await import('./App.failure.mocks')).visitorsMock((await o()) as never))
vi.mock('./Tiles.svelte', async (o) => (await import('./App.failure.mocks')).componentMock((await o()) as never, 'tiles'))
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


const PAGE = 'birdcage: the page failed'
const pageLogs = () => (console.error as unknown as { mock: { calls: unknown[][] } }).mock.calls.filter((c) => c[0] === PAGE)
const later = (min: number) => vi.setSystemTime(new Date(new Date(NOW).getTime() + min * 60_000))
const since = (el: Element) => detailText(el).match(/since (\S+)$/)?.[1]
const SINCE0 = '22:04:31'

describe('R3: the place is worked out once', () => {
  it('a stack changed later does not change the shown place', async () => {
    const e = boom('TypeError', 'same message', 'computeSentence', 'index-B3x9.js:1:20412')
    fails.sentence = e
    const server = await start()
    await detailNode(main())
    await waitFor(() => expect(detailText(main())).toContain('computeSentence index-B3x9.js:1:20412'))
    e.stack = `TypeError: same message\n    at other (http://localhost/assets/index-Z1.js:2:3)`
    await reading(server)
    await reading(server)
    expect(detailText(main())).toContain('computeSentence index-B3x9.js:1:20412')
    expect(detailText(main())).not.toContain('index-Z1.js')
  })
})

describe('R4: a page that draws clears the page failure', () => {
  it('R4a: away to a page that draws and back: a new failure, logged again, with a new since', async () => {
    fails.tiles = boom('TypeError', 'same', 'Tiles')
    await start()
    await alertNode(main())
    await waitFor(() => expect(since(main())).toBe(SINCE0))
    expect(pageLogs()).toHaveLength(1)
    location.hash = '#/visitors'
    const v = await screen.findByRole('main', { name: 'visitors' })
    await waitFor(() => expect(squash(v.textContent)).toMatch(/\d+ addresses/))
    later(5)
    location.hash = '#/'
    await alertNode(main())
    await waitFor(() => expect(since(main())).toBe('22:09:31'))
    expect(pageLogs()).toHaveLength(2)
  })
  it('R4b: a range change on a page that still fails keeps the since and logs nothing more', async () => {
    fails.tiles = boom('TypeError', 'same', 'Tiles')
    await start()
    await alertNode(main())
    await waitFor(() => expect(since(main())).toBe(SINCE0))
    later(5)
    await fireEvent.click(screen.getByRole('button', { name: '24 h' }))
    await new Promise((r) => setTimeout(r, 150))
    await alertNode(main())
    expect(since(main())).toBe(SINCE0)
    expect(pageLogs()).toHaveLength(1)
  })
})

describe('R6: three failing readings, one log', () => {
  it('a child that throws while drawing is logged once', async () => {
    fails.tiles = boom('TypeError', 'same', 'Tiles')
    const server = await start()
    await alertNode(main())
    await reading(server)
    await reading(server)
    await reading(server)
    expect(pageLogs()).toHaveLength(1)
  })
})
