// #257: the Visitors page, written from /tmp/bc-257-spec.md (ADR-0020, round
// 20 direction AR) alone. Every statement in the spec's sections 1-6 is a test.
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import { computeEventRow } from './lib/sentence/eventRow'
import night from './dev/fixtures/night.json'
import type { Canary, Visitor } from './lib/types'
import { entries, isPicked, nightVisitors, pickedIp, REPEAT, squash, stubApi, SWEEP } from './visitorsKit'

beforeEach(() => vi.stubGlobal('EventSource', undefined))
afterEach(() => {
  cleanup()
  location.hash = ''
  vi.unstubAllGlobals()
})

const main = () => screen.getByRole('main', { name: 'visitors' })
async function openPage(hash = '#/visitors') {
  location.hash = hash
  const r = render(App)
  await waitFor(() => expect(entries().length + (document.body.textContent ?? '').split('No address has').length - 1).toBeGreaterThan(0))
  return r
}
const none = { visitors: [], next_cursor: null }
const mk = (i: number, over: Partial<Visitor> = {}): Visitor => ({ ...SWEEP, source_ip: `198.51.100.${i}`, still_arriving: false, kind: 'repeat', last_at: `2026-09-12T${String(21 - (i % 20)).padStart(2, '0')}:00:00Z`, ...over })

describe('route and ways in (section 2)', () => {
  it('#/visitors fills main, named "visitors"', async () => {
    stubApi()
    await openPage()
    expect(main()).toBeTruthy()
    expect(document.querySelector('.tiles')).toBeNull()
  })

  it('the cage status strip shows "N visitors" as a link to #/visitors', async () => {
    stubApi()
    location.hash = ''
    render(App)
    const link = await screen.findByRole('link', { name: /4 visitors/ })
    expect(link.getAttribute('href')).toBe('#/visitors')
  })

  it('"0 visitors" is a link too', async () => {
    stubApi(none)
    render(App)
    const link = await screen.findByRole('link', { name: /0 visitors/ })
    expect(link.getAttribute('href')).toBe('#/visitors')
  })

  it('on #/visitors the same slot is a chip, not a link', async () => {
    stubApi()
    await openPage()
    expect(screen.queryByRole('link', { name: /4 visitors/ })).toBeNull()
    expect(screen.getByText(/4 visitors/)).toBeTruthy()
  })

  it('rail for someone who can only look: VISITORS last, on at #/visitors; THE CAGE not on; no Audit or Settings', async () => {
    stubApi(undefined, undefined, 'viewer')
    await openPage()
    const nav = screen.getByRole('navigation', { name: 'Pages' })
    const links = [...nav.querySelectorAll('a')]
    const v = links.find((a) => /^visitors$/i.test(squash(a.textContent)))!
    expect(v.getAttribute('href')).toBe('#/visitors')
    expect(links.indexOf(v)).toBe(links.length - 1)
    expect(v.classList.contains('on')).toBe(true)
    expect(links.find((a) => /^the cage$/i.test(squash(a.textContent)))!.classList.contains('on')).toBe(false)
    expect(nav.textContent).not.toMatch(/audit|settings/i)
  })

  it('rail for an admin: SETTINGS follows VISITORS, nothing after it, no Audit (#276)', async () => {
    stubApi()
    await openPage()
    const nav = screen.getByRole('navigation', { name: 'Pages' })
    await waitFor(() => expect([...nav.querySelectorAll('a')].at(-1)?.getAttribute('href')).toBe('#/settings'))
    const links = [...nav.querySelectorAll('a')]
    const v = links.findIndex((a) => /^visitors$/i.test(squash(a.textContent)))
    expect(v).toBe(links.length - 2)
    expect(/^settings$/i.test(squash(links[v + 1].textContent))).toBe(true)
    expect(nav.textContent).not.toMatch(/audit/i)
  })

  it('both ways in keep the 90 d range', async () => {
    for (const way of ['strip', 'rail']) {
      const m = stubApi()
      render(App)
      await screen.findByRole('main', { name: 'the cage' })
      await fireEvent.click(await screen.findByRole('button', { name: '90 d' }))
      await waitFor(() => expect(m.calls.some((c) => c.url.includes('range=90d'))).toBe(true))
      const before = m.calls.length
      const link = way === 'strip' ? within(await screen.findByRole('status', { name: 'Status' })).getByRole('link', { name: /visitors/i }) : screen.getByRole('navigation', { name: 'Pages' }).querySelector<HTMLElement>('a[href="#/visitors"]')!
      await fireEvent.click(link)
      location.hash = '#/visitors'
      window.dispatchEvent(new HashChangeEvent('hashchange'))
      await waitFor(() => expect(m.calls.slice(before).some((c) => c.url.startsWith('/api/visitors') && c.url.includes('range=90d'))).toBe(true))
      expect(screen.getByRole('button', { name: '90 d' }).classList.contains('on')).toBe(true)
      cleanup()
      location.hash = ''
      vi.unstubAllGlobals()
      vi.stubGlobal('EventSource', undefined)
    }
  })

  it('changing the chip refetches with the new range and drops a pick that is no longer listed', async () => {
    const m = stubApi((u) => (u.searchParams.get('range') === '24h' ? { visitors: [REPEAT], next_cursor: null } : (night.visitors as never)))
    await openPage()
    await fireEvent.click(entries()[0]) // SWEEP
    await fireEvent.click(screen.getByRole('button', { name: '24 h' }))
    await waitFor(() => expect(m.visitorUrls().some((u) => u.searchParams.get('range') === '24h')).toBe(true))
    await waitFor(() => expect(entries()).toHaveLength(1))
    expect(pickedIp()).toBe(REPEAT.source_ip)
  })

  it('browser back returns to the cage with the same range', async () => {
    stubApi()
    location.hash = '#/'
    render(App)
    await screen.findByRole('main', { name: 'the cage' })
    await fireEvent.click(screen.getByRole('button', { name: '90 d' }))
    location.hash = '#/visitors'
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    await waitFor(() => expect(main()).toBeTruthy())
    location.hash = '#/'
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    await screen.findByRole('main', { name: 'the cage' })
    expect(screen.getByRole('button', { name: '90 d' }).classList.contains('on')).toBe(true)
  })
})

describe('the words at the top (section 3)', () => {
  it('group line, hero (arriving), paragraph, footer', async () => {
    stubApi()
    await openPage()
    const t = squash(main().textContent)
    expect(t).toMatch(/visitors · sat 12 sep · 14 d · 4 addresses · newest first/i)
    expect(t).toMatch(/Four addresses in (a fortnight|fourteen days) — one is walking the cage right now\./i)
    expect(t).toContain('raw lines opens what the canaries logged, verbatim')
    expect(t).toContain('Nothing here blocks or clears: birdcage reports, mikroview acts.')
    expect(squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent)).toMatch(/4 addresses in (a fortnight|fourteen days)/i)
    expect(squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent)).toContain('one still arriving')
  })

  it('arriving clause is in --alarm', async () => {
    stubApi()
    await openPage()
    const clause = [...main().querySelectorAll('*')].find((e) => squash(e.textContent) === 'one is walking the cage right now.')
    expect(clause).toBeTruthy()
    expect(clause!.classList.contains('r')).toBe(true)
  })

  it('none arriving: plain sentence with no walking clause', async () => {
    stubApi({ visitors: [{ ...SWEEP, still_arriving: false }, REPEAT], next_cursor: null })
    await openPage()
    const t = squash(main().textContent)
    expect(t).toMatch(/Two addresses in (a fortnight|fourteen days)\./i)
    expect(t).not.toContain('walking the cage')
    expect(squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent)).not.toContain('still arriving')
  })

  it('one address: singular', async () => {
    stubApi({ visitors: [REPEAT], next_cursor: null })
    await openPage()
    const t = squash(main().textContent)
    expect(t).toMatch(/1 address · newest first/i)
    expect(t).toMatch(/One address in (a fortnight|fourteen days)\./i)
  })

  it('ninety days reads "ninety days"', async () => {
    stubApi()
    await openPage()
    await fireEvent.click(screen.getByRole('button', { name: '90 d' }))
    await waitFor(() => expect(squash(main().textContent)).toMatch(/in ninety days/i))
  })

  it('zero: hero in --ok, no "newest first", footer "nothing to list"', async () => {
    stubApi(none)
    await openPage()
    const t = squash(main().textContent)
    expect(t).toMatch(/visitors · sat 12 sep · 14 d · 0 addresses/i)
    expect(t).not.toMatch(/0 addresses · newest first/)
    expect(t).toMatch(/No address has touched a canary in (a fortnight|fourteen days)\./)
    const hero = [...main().querySelectorAll('.hero *')].find((e) => /^No address has touched/.test(squash(e.textContent)))
    expect(hero?.classList.contains('ok')).toBe(true)
    expect(squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent)).toContain('nothing to list · quiet is the cage working')
  })
})

describe('the list (section 4)', () => {
  it('one entry per visitor, API order, never re-sorted', async () => {
    const scrambled = [nightVisitors[2], nightVisitors[0], nightVisitors[3], nightVisitors[1]]
    stubApi({ visitors: scrambled, next_cursor: null })
    await openPage()
    expect(entries().map((e) => e.textContent?.match(/\d+\.\d+\.\d+\.\d+/)?.[0])).toEqual(scrambled.map((v) => v.source_ip))
  })

  it('entry text: ip, kind glyph and word, last seen, hits, lane counts; header line', async () => {
    stubApi()
    await openPage()
    const [a, b, c, d] = entries().map((e) => squash(e.textContent))
    expect(a).toContain('✱ SWEEP')
    expect(a).toContain('still arriving')
    expect(a).toContain('7 hits')
    expect(b).toContain('✱ REPEAT')
    expect(b).toContain('21:59')
    expect(b).toContain('221 hits')
    expect(c).toContain('✱ FROM INSIDE')
    expect(c).toContain('19:11')
    expect(d).toContain('▲ ONE TOUCH')
    expect(d).toMatch(/yesterday 03:18/)
    expect(squash(main().textContent)).toContain('4 addresses · newest first · pick one')
  })

  it('last seen older than yesterday reads "ddd d mon HH:MM"', async () => {
    stubApi({ visitors: [{ ...REPEAT, last_at: '2026-09-07T10:19:10Z' }], next_cursor: null })
    await openPage()
    expect(squash(entries()[0].textContent)).toMatch(/mon 7 sep 10:19/i)
  })

  it('exactly one picked: the first on load, with the ▸ mark', async () => {
    stubApi()
    await openPage()
    expect(entries().filter(isPicked)).toHaveLength(1)
    expect(pickedIp()).toBe(SWEEP.source_ip)
    expect(entries()[0].textContent).toContain('▸')
    await fireEvent.click(entries()[1])
    expect(pickedIp()).toBe(REPEAT.source_ip)
    expect(entries().filter(isPicked)).toHaveLength(1)
  })

  it('arrow keys move the pick and the dossier follows', async () => {
    stubApi()
    await openPage()
    entries()[0].focus()
    await fireEvent.keyDown(entries()[0], { key: 'ArrowDown' })
    expect(pickedIp()).toBe(REPEAT.source_ip)
    expect(screen.getByRole('heading', { name: new RegExp(REPEAT.source_ip) })).toBeTruthy()
    await fireEvent.keyDown(entries()[1], { key: 'ArrowUp' })
    expect(pickedIp()).toBe(SWEEP.source_ip)
  })

  it('"older ▸" appears only with next_cursor, fetches cursor=<next_cursor> with the same range, appends without duplicates, then goes', async () => {
    const page1 = Array.from({ length: 3 }, (_, i) => mk(10 + i, { last_at: `2026-09-12T1${i}:00:00Z` }))
    const page2 = [page1[2], mk(20, { last_at: '2026-09-11T09:00:00Z' }), mk(21, { last_at: '2026-09-11T08:00:00Z' })]
    const m = stubApi((u) => (u.searchParams.get('cursor') ? { visitors: page2, next_cursor: null } : { visitors: page1, next_cursor: page1[2].last_at }))
    await openPage()
    expect(entries()).toHaveLength(3)
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(5))
    const paged = m.visitorUrls().find((u) => u.searchParams.has('cursor'))!
    expect(paged.searchParams.get('cursor')).toBe(page1[2].last_at)
    expect(paged.searchParams.get('range')).toBe('14d')
    const ips = entries().map((e) => e.textContent?.match(/\d+\.\d+\.\d+\.\d+/)?.[0])
    expect(ips).toEqual(['198.51.100.10', '198.51.100.11', '198.51.100.12', '198.51.100.20', '198.51.100.21'])
    expect(screen.queryByRole('button', { name: /older ▸/ })).toBeNull()
  })

  it('after "older ▸" the group line, hero and footer all count every loaded address', async () => {
    const page1 = Array.from({ length: 3 }, (_, i) => mk(10 + i, { last_at: `2026-09-12T1${i}:00:00Z` }))
    const page2 = [mk(20, { last_at: '2026-09-11T09:00:00Z' }), mk(21, { last_at: '2026-09-11T08:00:00Z' })]
    stubApi((u) => (u.searchParams.get('cursor') ? { visitors: page2, next_cursor: null } : { visitors: page1, next_cursor: page1[2].last_at }))
    await openPage()
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(5))
    expect(squash(main().textContent)).toMatch(/5 addresses · newest first/)
    expect(squash(main().textContent)).toMatch(/Five addresses in (a fortnight|fourteen days)/i)
    expect(squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent)).toMatch(/5 addresses in/)
  })

  it('no "older ▸" when next_cursor is null', async () => {
    stubApi()
    await openPage()
    expect(screen.queryByRole('button', { name: /older ▸/ })).toBeNull()
  })
})

describe('the dossier (section 5)', () => {
  it('heading: ip, kind word, still arriving', async () => {
    stubApi()
    await openPage()
    const h = screen.getByRole('heading', { name: new RegExp(SWEEP.source_ip) })
    expect(squash(h.textContent)).toMatch(/203\.0\.113\.42.*SWEEP.*still arriving/i)
  })

  it('the sentence is the one the cage page renders for the same visitor', async () => {
    stubApi()
    await openPage()
    const row = computeEventRow(SWEEP, night.canaries.canaries as Canary[], night.trace.now)
    const words = squash(row.who.map((s) => s.text).join(''))
    expect(squash(main().textContent)).toContain(words)
    cleanup()
    location.hash = ''
    render(App)
    await waitFor(() => expect([...document.querySelectorAll('.row .who')].map((e) => squash(e.textContent)).some((t) => t.includes(words))).toBe(true))
  })

  it('facts grid: first/last seen, hits over span, services, canaries, tried, said it was', async () => {
    stubApi({ visitors: [{ ...SWEEP, clients: ['libssh2 1.11'], latest_client: 'libssh2 1.11' }], next_cursor: null })
    await openPage()
    const t = squash(main().textContent)
    expect(t).toMatch(/first seen 21:55:39/i)
    expect(t).toMatch(/last seen 22:04:31/i)
    expect(t).toMatch(/hits 7 over 8 min/i)
    expect(t).toContain('ssh · mysql · telnet')
    expect(t).toContain('canary-lan × 2')
    expect(t).toContain('canary-guest × 2')
    expect(t).toContain(SWEEP.tried.join(' · '))
    expect(t).toMatch(/said it was libssh2 1\.11/i)
  })

  it('span words: once, seconds, hours, days; distinct days under a day', async () => {
    const at = (a: string, b: string, hits: number) => ({ ...REPEAT, first_at: a, last_at: b, hits, latest_client: '' })
    const cases: [Visitor, RegExp][] = [
      [at('2026-09-12T20:00:00Z', '2026-09-12T20:00:00Z', 1), /hits 1 over once/i],
      [at('2026-09-12T20:00:00Z', '2026-09-12T20:00:40Z', 5), /over 40 s/],
      [at('2026-09-12T10:00:00Z', '2026-09-12T13:00:00Z', 5), /over 3 h/],
      [at('2026-08-12T10:00:00Z', '2026-08-18T10:00:00Z', 46), /over 6 days/],
      [at('2026-09-11T23:50:00Z', '2026-09-12T00:10:00Z', 5), /over 20 min · 2 distinct days/],
    ]
    for (const [v, re] of cases) {
      stubApi({ visitors: [v], next_cursor: null })
      await openPage()
      expect(squash(main().textContent)).toMatch(re)
      cleanup()
      location.hash = ''
      vi.unstubAllGlobals()
      vi.stubGlobal('EventSource', undefined)
    }
  })

  it('"said it was" row is omitted when latest_client is empty; never styled as identity', async () => {
    stubApi({ visitors: [{ ...REPEAT, latest_client: '' }], next_cursor: null })
    await openPage()
    expect(squash(main().textContent)).not.toMatch(/said it was/i)
  })

  it('poisoner: "answered as <name> · <protocol> · <mac>" above what it tried', async () => {
    stubApi({ visitors: [{ ...REPEAT, poisoner: { name: 'FILESRV', protocol: 'llmnr', mac: 'aa:bb:cc:dd:ee:ff' } }], next_cursor: null })
    await openPage()
    const t = squash(main().textContent)
    expect(t).toContain('answered as FILESRV · llmnr · aa:bb:cc:dd:ee:ff')
    expect(t.indexOf('answered as')).toBeLessThan(t.toLowerCase().lastIndexOf('what it tried'))
  })

  it('poisoner without a mac omits the mac part', async () => {
    stubApi({ visitors: [{ ...REPEAT, poisoner: { name: 'FILESRV', protocol: 'nbns', mac: '' } }], next_cursor: null })
    await openPage()
    expect(squash(main().textContent)).toMatch(/answered as FILESRV · nbns(?! ·)/)
  })

  it('raw lines toggles in place; the newest line is last_at; no other pill', async () => {
    stubApi()
    await openPage()
    const btn = within(main()).getByRole('button', { name: /raw lines ▸/ })
    await fireEvent.click(btn)
    expect(btn.textContent).toContain('▾')
    const lines = main().querySelectorAll('.raw .l')
    expect(lines.length).toBeGreaterThan(0)
    expect(squash(lines[0].textContent)).toContain('22:04:31')
    await fireEvent.click(btn)
    expect(main().querySelector('.raw')).toBeNull()
    // Gap 2: no "already blocked" anywhere; the footer never says "blocked".
    expect(squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent)).not.toMatch(/blocked/i)
    expect(squash(main().textContent)).not.toMatch(/already blocked/i)
    const pills = [...main().querySelectorAll('.pill')].map((p) => squash(p.textContent))
    expect(pills.filter((p) => !/^raw lines/.test(p))).toEqual([])
  })

  it('the dossier actions hold exactly one button, raw lines (gap 2)', async () => {
    stubApi()
    await openPage()
    const heading = screen.getByRole('heading', { name: new RegExp(SWEEP.source_ip) })
    const dossier = (heading.closest('section, article, aside, div') as HTMLElement).parentElement as HTMLElement
    const buttons = [...dossier.querySelectorAll('button')].filter((b) => !b.matches('[role="option"], [aria-pressed]') && !b.closest('[role="listbox"]'))
    expect(buttons.map((b) => squash(b.textContent).replace(/ [▸▾]$/, ''))).toEqual(['raw lines'])
  })

  it('the footer never contains "blocked", with or without an arriving address', async () => {
    for (const v of [nightVisitors, [REPEAT], []]) {
      stubApi({ visitors: v, next_cursor: null })
      await openPage()
      expect(squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent)).not.toMatch(/blocked/i)
      cleanup()
      location.hash = ''
      vi.unstubAllGlobals()
      vi.stubGlobal('EventSource', undefined)
    }
  })
})

describe('states (section 6)', () => {
  it('empty: no list, no dossier, no column header; the italic line', async () => {
    stubApi(none)
    await openPage()
    expect(entries()).toHaveLength(0)
    expect(main().querySelector('h2, [role="listbox"]')).toBeNull()
    const t = squash(main().textContent)
    expect(t).not.toContain('pick one')
    expect(t).toContain('The list is empty because the range is; change it above. Older than 90 days is kept, not shown')
    expect(screen.getByText(/0 visitors/)).toBeTruthy()
  })

  it('an unreachable API says so in the footer slot, not a spinner in main', async () => {
    stubApi()
    vi.stubGlobal('fetch', vi.fn((url: string) => Promise.resolve(url === '/api/auth/session' ? { ok: true, status: 200, json: () => Promise.resolve({ authenticated: true, setupRequired: false, role: 'admin', username: 'avery' }) } : { ok: false, status: 500, json: () => Promise.resolve({}) })))
    location.hash = '#/visitors'
    render(App)
    await waitFor(() => expect(squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent)).toMatch(/cannot|could not|unreachable|failed/i))
    expect(main().querySelector('[role="progressbar"], .spinner')).toBeNull()
  })

  it('live: a stream event refreshes the list in place and the pick is kept by address', async () => {
    let onmessage: (() => void) | undefined
    vi.stubGlobal('EventSource', class { set onmessage(f: () => void) { onmessage = f } close() {} })
    let served = night.visitors as never as { visitors: Visitor[]; next_cursor: null }
    const m = stubApi(() => served)
    await openPage()
    await fireEvent.click(entries()[1])
    const before = m.visitorUrls().length
    served = { visitors: [mk(99, { last_at: '2026-09-12T22:10:00Z' }), ...served.visitors], next_cursor: null }
    onmessage?.()
    await waitFor(() => expect(entries()).toHaveLength(5))
    expect(m.visitorUrls().length).toBeGreaterThan(before)
    expect(pickedIp()).toBe(REPEAT.source_ip)
  })
})

describe('the page never writes (section 1)', () => {
  it('load, pick, expand and page make only GETs, to the reads the dashboard needs', async () => {
    const m = stubApi((u) => (u.searchParams.get('cursor') ? none : { visitors: nightVisitors, next_cursor: nightVisitors[3].last_at }))
    await openPage()
    await fireEvent.click(entries()[2])
    await fireEvent.click(within(main()).getByRole('button', { name: /raw lines/ }))
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(m.visitorUrls().some((u) => u.searchParams.has('cursor'))).toBe(true))
    expect(m.calls.filter((c) => c.method !== 'GET')).toEqual([])
    const allowed = /^\/api\/(visitors|trace|canaries|history|mail|storage|auth\/session|canary|settings\/(phone-alerts|sign-in-holds)$)/
    expect(m.calls.filter((c) => !allowed.test(c.url))).toEqual([])
  })
})
