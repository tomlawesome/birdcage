// #49 slice 3c-2 (TF10, TF11): the storage rows in the keep-for section, and the links to Settings.
// Written from note 80573 (C24-C27) and the keep-for specification (K28-K30); the words are round 29's gen.py STATES.
import { cleanup, fireEvent } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { stubBrowser } from './door/testkit'
import { FakeEventSource, GIB, ROWS, TODAY_NOW, band, bandLinks, body, boot, item, keepBody, keepScreen, ready, rowOf, sentenceOf, smallOf, startsOf, row } from './App.keep.kit'

beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(TODAY_NOW)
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

const ENV = 'BIRDCAGE_ALERTS_MAX_BYTES'
const WHEN_FULL = `When that is full, old alerts are removed before their 180 days, one-touch visitors first. Change the limit with ${ENV} on the host.`
const KEEP_BROKEN = `Not every alert reaches 180 days while storage is full. Change the limit with ${ENV} on the host.`
const OVER = `Nothing more can be removed. Change the limit with ${ENV} on the host.`
const NO_LIMIT = `Set one with ${ENV} on the host.`
const PROT_SM = 'Nothing is removed at 2 GB; it is where this warning starts. Change it with BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES on the host.'

interface Gauge {
  fill: number
  cls: '' | 'w' | 'r'
  over?: boolean
  mark?: number
}
interface St {
  id: string
  body: Record<string, unknown>
  storage?: { sentence: string; small: string; gauge: Gauge | null }
  prot?: { sentence: string; small: string; gauge: Gauge }
  limit?: number
}
const room = body()
const STATES: St[] = [
  { id: 'room', body: room, storage: { sentence: 'Alerts use 1.2 GB of 20 GB.', small: WHEN_FULL, gauge: { fill: 6, cls: '' } } },
  { id: 'close', body: row('close').body, storage: { sentence: 'Alerts use 17.2 GB of 20 GB.', small: WHEN_FULL, gauge: { fill: 86, cls: 'w' } } },
  { id: 'removed', body: row('removed').body, storage: { sentence: 'Alerts use 18.0 GB of 20 GB. 41,200 removed since 14:02.', small: WHEN_FULL, gauge: { fill: 90, cls: 'w' } } },
  { id: 'keep-broken', body: row('keep-broken').body, storage: { sentence: 'Alerts use 18.0 GB of 20 GB. 312,000 removed since Tue 9 Sep.', small: KEEP_BROKEN, gauge: { fill: 90, cls: 'w' } } },
  { id: 'over', body: row('over').body, storage: { sentence: 'Alerts use 21.4 GB, over the 20 GB limit.', small: OVER, gauge: { fill: 100, cls: 'r', over: true, mark: 93 } } },
  {
    id: 'protected',
    body: row('protected').body,
    storage: { sentence: 'Alerts use 1.2 GB of 20 GB.', small: WHEN_FULL, gauge: { fill: 6, cls: '' } },
    prot: { sentence: 'Protected alerts use 1.7 GB of 2 GB.', small: PROT_SM, gauge: { fill: 84, cls: 'w' } },
  },
  {
    id: 'protected-full',
    body: row('protected-full').body,
    storage: { sentence: 'Alerts use 1.2 GB of 20 GB.', small: WHEN_FULL, gauge: { fill: 6, cls: '' } },
    prot: { sentence: 'Protected alerts use 2.1 GB, over 2 GB.', small: PROT_SM, gauge: { fill: 100, cls: 'w', over: true, mark: 95 } },
  },
  {
    id: 'no-limit',
    body: body({ storage: 'no-limit', used_bytes: Math.round(3.1 * GIB), limit_bytes: 0 }),
    limit: 0,
    storage: { sentence: 'Alerts use 3.1 GB. No size limit.', small: NO_LIMIT, gauge: null },
  },
]

function gauge(r: HTMLElement) {
  return r.querySelector('.mt') as HTMLElement | null
}
function checkGauge(r: HTMLElement, want: Gauge | null) {
  const g = gauge(r)
  if (!want) return expect(g).toBeNull()
  expect(g).not.toBeNull()
  expect(g!.classList.contains('big')).toBe(true)
  expect(g!.classList.contains('w')).toBe(want.cls === 'w')
  expect(g!.classList.contains('r')).toBe(want.cls === 'r')
  expect(g!.classList.contains('ov')).toBe(!!want.over)
  expect(g!.getAttribute('style')).toMatch(new RegExp(`--f:\\s*${want.fill}%`))
  if (want.mark !== undefined) expect(g!.getAttribute('style')).toMatch(new RegExp(`--mark:\\s*${want.mark}%`))
  else expect(g!.getAttribute('style')).not.toMatch(/--mark/)
}

describe('TF10: the storage rows say what is used, per state, and draw the gauge', () => {
  it.each(STATES.map((s) => [s.id, s] as const))('%s', async (_id, s) => {
    const { region } = await keepScreen(keepBody({ limit_bytes: s.limit ?? 20 * GIB }), { storage: s.body })
    const st = rowOf(region, 'storage')
    expect(sentenceOf(st)).toBe(s.storage!.sentence)
    expect(smallOf(st)).toBe(s.storage!.small)
    checkGauge(st, s.storage!.gauge)
    const p = rowOf(region, 'protected')
    if (!s.prot) {
      expect(p).toBeUndefined()
      expect(startsOf(region)).toEqual(['alerts', 'storage', 'mail', 'history'])
      return
    }
    expect(sentenceOf(p)).toBe(s.prot.sentence)
    expect(smallOf(p)).toBe(s.prot.small)
    checkGauge(p, s.prot.gauge)
    expect(startsOf(region)).toEqual(['alerts', 'storage', 'protected', 'mail', 'history'])
  })

  it('the true percentage is drawn in Settings where the top-bar gauge is full (90% when stored state is removed)', async () => {
    const { region } = await keepScreen(keepBody(), { storage: row('removed').body })
    expect(gauge(rowOf(region, 'storage'))!.getAttribute('style')).toMatch(/--f:\s*90%/)
  })

  it('the storage row is there always, even when the top bar shows nothing (room, no-limit)', async () => {
    const { region } = await keepScreen(keepBody(), { storage: room })
    expect(item()).toBeNull()
    expect(rowOf(region, 'storage')).toBeTruthy()
  })

  it('N in the words is the alert period in force', async () => {
    const { region } = await keepScreen(keepBody({ alerts: { days: 30, source: 'saved' } }), { storage: body({ keep_days: 30 }) })
    expect(smallOf(rowOf(region, 'storage'))).toBe(`When that is full, old alerts are removed before their 30 days, one-touch visitors first. Change the limit with ${ENV} on the host.`)
  })

  it('the size limit has no control here: it stays on the host', async () => {
    const { region } = await keepScreen(keepBody(), { storage: room })
    const r = rowOf(region, 'storage')
    expect(r.querySelector('button, input, a')).toBeNull()
    expect(r.querySelector('.sm code')!.textContent).toBe(ENV)
  })
})

describe('TF11: for an admin the item and the bands lead to Settings; for anyone else they do not', () => {
  const states = ROWS.map((r) => [r.id] as const)

  it.each(states)('admin, the cage, %s: the item links to #/settings and the band carries `settings`', async (id) => {
    const r = row(id)
    const server = boot(r.body)
    await ready(server)
    const it_ = item()!
    expect(it_.closest('a')!.getAttribute('href')).toBe('#/settings')
    expect(bandLinks()).toEqual(r.links)
    expect(band()!.querySelector('a[href="#/settings"]')).not.toBeNull()
  })

  it('clicking the item opens Settings', async () => {
    const server = boot(row('close').body)
    await ready(server)
    fireEvent.click(item()!.closest('a')!)
    expect(location.hash).toBe('#/settings')
  })

  it('clicking `settings` in the band opens Settings', async () => {
    const server = boot(row('over').body)
    await ready(server)
    fireEvent.click(band()!.querySelector('a[href="#/settings"]')!)
    expect(location.hash).toBe('#/settings')
  })

  it.each(states)('admin, on Settings itself, %s: the band has no `settings`', async (id) => {
    const r = row(id)
    const { server } = await keepScreen(keepBody(), { storage: r.body })
    await ready(server)
    expect(bandLinks()).toEqual(r.links.filter((l) => l !== 'settings'))
    expect(band()!.querySelector('a[href="#/settings"]')).toBeNull()
  })

  describe.each([['viewer'], ['user']])('%s', (role) => {
    const over = { username: 'wren', role }
    it.each(states)(`the cage, %s: the item is plain text and the band has no \`settings\``, async (id) => {
      const r = row(id)
      const server = boot(r.body, { over })
      await ready(server)
      const it_ = item()!
      expect(it_.closest('a')).toBeNull()
      expect(it_.querySelector('a, button, [role=link], [role=button]')).toBeNull()
      expect(it_.getAttribute('role')).not.toBe('link')
      expect(bandLinks()).toEqual(r.links.filter((l) => l !== 'settings'))
      expect(band()!.querySelector('a[href="#/settings"]')).toBeNull()
    })

    it('the refused Settings page: the band has no `settings` either', async () => {
      const r = row('close')
      const server = boot(r.body, { over, hash: '#/settings' })
      await ready(server)
      expect(bandLinks()).toEqual(['hide'])
    })
  })
})
