// #282 review, rule 5, a child that fails in an effect. Written from the review note.
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { stubBrowser } from './door/testkit'
import { row } from './App.storage.kit'
import { alertNode, detailNode, detailText, detail, FakeEventSource, NOW, alertIn, boom, bar, canaryFooterMock, componentMock, fails, foot, main, reading, resetFails, sentenceMock, squash, start, visitorsMock } from './App.failure.kit'

vi.mock('./lib/sentence', async (o) => (await import('./App.failure.mocks')).sentenceMock((await o()) as never))
vi.mock('./lib/canary/sentence', async (o) => (await import('./App.failure.mocks')).canaryFooterMock((await o()) as never))
vi.mock('./lib/visitors', async (o) => (await import('./App.failure.mocks')).visitorsMock((await o()) as never))
vi.mock('./Tiles.svelte', async () => ({ default: (await import('./test/EffectThrower.svelte')).default }))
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

describe('R5: a child that fails in an effect, after it has drawn', () => {
  it('the same line, the same node, one log, and since does not move', async () => {
    fails.tiles = boom('TypeError', 'in an effect', 'effect')
    const server = await start()
    const a = await alertNode(main())
    expect(squash(a.textContent)).toContain('the cage page could not be drawn · retrying in 30 s')
    await waitFor(() => expect(since(main())).toBe(SINCE0))
    later(5)
    await reading(server)
    later(10)
    await reading(server)
    expect(alertIn(main())).toBe(a)
    expect(pageLogs()).toHaveLength(1)
    expect(since(main())).toBe(SINCE0)
    expect(detail(main())).not.toBeNull()
  })
})

