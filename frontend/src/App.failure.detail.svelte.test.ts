// #282 (round 30): the detail line and its copy button. Tests 10 to 13 of the README's "Tests the build needs".
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { stubBrowser } from './door/testkit'
import { alertNode, detailNode, FakeEventSource, NOW, VERSION, alertIn, bar, boom, canaryFooterMock, componentMock, detail, detailText, fails, main, reading, resetFails, sentenceMock, squash, start, visitorsMock } from './App.failure.kit'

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
  Reflect.deleteProperty(navigator, 'clipboard')
  onSignedOut(() => {})
  location.hash = ''
})

const MARKER = 'call 555 0100 now'
const WARNING = 'birdcage failure report (the message may contain text sent by a canary)'

describe('F10: the detail line for a thrown TypeError', () => {
  it('summary: part, kind, place, version and time, in that order, under the second line', async () => {
    fails.sentence = boom('TypeError', 'x', 'computeSentence', 'index-B3x9.js:1:20412')
    await start()
    await waitFor(() => expect(detail(main())).not.toBeNull())
    expect(detailText(main())).toBe(`summary · TypeError · computeSentence index-B3x9.js:1:20412 · birdcage ${VERSION} · since 22:04:31`)
    expect(detail(main())!.textContent).toMatch(/copy details\s*$/)
    expect(screen.getByRole('button', { name: 'copy details' })).toBeTruthy()
    const sub = main().querySelector('.sub')!
    expect(sub.compareDocumentPosition(detail(main())!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })
  it('count: the line sits in the top bar, beside "status not worked out"', async () => {
    fails.status = boom('RangeError', 'x', 'computeStatus', 'index-B3x9.js:1:777')
    await start()
    await waitFor(() => expect(detail(bar())).not.toBeNull())
    expect(detailText(bar())).toBe(`count · RangeError · computeStatus index-B3x9.js:1:777 · birdcage ${VERSION} · since 22:04:31`)
  })
  it('summary and count together: one line each, where each sits', async () => {
    fails.sentence = boom()
    fails.status = boom('RangeError', 'x', 'computeStatus')
    await start()
    await waitFor(() => expect(detail(bar())).not.toBeNull())
    expect(detailText(bar())).toMatch(/^count · RangeError/)
    expect(detailText(main())).toMatch(/^summary · TypeError/)
    expect(document.querySelectorAll('.fd')).toHaveLength(2)
  })
  it('footer: the part is "footer"', async () => {
    fails.footer = boom('Error', 'x', 'computeFooter')
    await start()
    await waitFor(() => expect(document.querySelector('.fd')).not.toBeNull())
    expect(squash(document.querySelector('.fd')!.textContent)).toMatch(/^footer · Error · computeFooter index-B3x9\.js:1:20412 · /)
  })
  it('page: the part is "page", on the level-2 line', async () => {
    fails.tiles = boom('TypeError', 'x', 'Tiles')
    await start()
    await waitFor(() => expect(alertIn(main())).not.toBeNull())
    expect(detailText(main())).toMatch(new RegExp(`^page · TypeError · Tiles index-B3x9\\.js:1:20412 · birdcage ${VERSION.replace('.', '\\.')}`))
  })
})

describe('F11: an error whose name, message and stack carry a marker sentence', () => {
  it('the marker is nowhere in the document; the kind reads Error; the place is left out', async () => {
    const e = new Error(MARKER)
    e.name = MARKER
    e.stack = `${MARKER}: ${MARKER}\n    at ${MARKER} <b>x</b> (http://localhost/assets/${MARKER}.js:1:2)`
    fails.sentence = e
    await start()
    await waitFor(() => expect(detail(main())).not.toBeNull())
    expect(document.body.textContent).not.toContain('call 555 0100')
    expect(document.body.innerHTML).not.toContain('call 555 0100')
    expect(detailText(main())).toBe(`summary · Error · birdcage ${VERSION} · since 22:04:31`)
  })
})

describe('F12: copy details', () => {
  const failing = () => {
    const e = boom('TypeError', `bad input ${MARKER}`, 'computeSentence')
    fails.sentence = e
    return e
  }
  it('writes the report under the warning line, with the message and the stack', async () => {
    const e = failing()
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    await start()
    const b = await screen.findByRole('button', { name: 'copy details' })
    await fireEvent.click(b)
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1))
    const text = writeText.mock.calls[0][0] as string
    expect(text.split('\n')[0]).toBe(WARNING)
    expect(text).toContain(e.message)
    expect(text).toContain(e.stack!)
    expect(text).toContain('summary')
    expect(text).toContain('TypeError')
    expect(text).toContain(VERSION)
    expect(text).toContain('22:04:31')
  })
  it('a refused clipboard leaves the fallback words on the button', async () => {
    failing()
    const writeText = vi.fn().mockRejectedValue(new Error('denied'))
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    await start()
    await fireEvent.click(await screen.findByRole('button', { name: 'copy details' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'could not copy · see the browser console' })).toBeTruthy())
  })
})

describe('F13: the detail line across readings', () => {
  it('stays the same element, and "since" does not move', async () => {
    fails.sentence = boom()
    const server = await start()
    const el = await detailNode(main())
    expect(el).not.toBeNull()
    const before = detailText(main())
    expect(before).toContain('since 22:04:31')
    vi.setSystemTime(new Date(new Date(NOW).getTime() + 5 * 60_000))
    await reading(server)
    await reading(server)
    expect(detail(main())).toBe(el)
    expect(el.isConnected).toBe(true)
    expect(detailText(main())).toBe(before)
  })
})
