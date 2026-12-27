// #257: the Visitors page, written from /tmp/bc-257-spec.md (ADR-0020, round
// 20 direction AR) alone. Every statement in the spec's sections 1-6 is a test.
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import { computeEventRow } from './lib/sentence/eventRow'
import night from './dev/fixtures/night.json'
import type { Canary, Visitor } from './lib/types'
import { entries, isPicked, nightVisitors, pickedIp, REPEAT, squash, stubApi, SWEEP, type VisitorsReply } from './visitorsKit'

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
/** Cheap lookups for the 1000-row tests: Testing Library role queries work out accessibility for every row, and waitFor repeats them. These read the same things from the DOM directly. */
const mainNow = () => document.querySelector<HTMLElement>('main[aria-label="visitors"]')!
const rowsNow = () => {
  const m = mainNow()
  const opts = m.querySelectorAll('[role="option"]')
  return opts.length ? opts : m.querySelectorAll('button[aria-pressed]')
}
const buttonText = (re: RegExp | string) => [...document.querySelectorAll('button')].find((b) => (typeof re === 'string' ? squash(b.textContent) === re : re.test(b.textContent ?? ''))) as HTMLElement | undefined
const olderBtn = () => buttonText(/older ▸/) ?? null
const dossierHeading = (ip: string) => [...mainNow().querySelectorAll('h1, h2, h3')].find((h) => h.textContent?.includes(ip))
async function openPageCheap() {
  location.hash = '#/visitors'
  const r = render(App)
  await waitFor(() => expect(mainNow() && rowsNow().length + (document.body.textContent ?? '').split('No address has').length - 1).toBeGreaterThan(0))
  return r
}
const none = { visitors: [], next_cursor: null }
const olderPill = () => screen.queryByRole('button', { name: /older ▸/ })

/** A small model of the server: an ordered array, served by `limit` (default
 * page 3) and by `cursor` (an offset, opaque to the page) as the real API
 * does, with the total of the whole array. */
function server(rows: () => Visitor[], o: { page?: number; total?: () => number } = {}) {
  return (u: URL): VisitorsReply => {
    const all = rows()
    const limit = Number(u.searchParams.get('limit')) || o.page || 3
    const start = u.searchParams.has('cursor') ? Number(u.searchParams.get('cursor')) : 0
    const more = start + limit < all.length
    return { visitors: all.slice(start, start + limit), total: o.total ? o.total() : all.length, next_cursor: more ? String(start + limit) : null }
  }
}
const six = () => Array.from({ length: 6 }, (_, i) => mk(10 + i, { last_at: `2026-09-12T${String(20 - i).padStart(2, '0')}:00:00Z` }))
const ipsListed = () => entries().map((e) => e.textContent?.match(/\d+\.\d+\.\d+\.\d+/)?.[0])
const limits = (m: { visitorUrls: () => URL[] }, from = 0) => m.visitorUrls().slice(from).map((u) => u.searchParams.get('limit'))
function streamEvents() {
  const h: { fire?: () => void } = {}
  vi.stubGlobal('EventSource', class { set onmessage(f: () => void) { h.fire = f } close() {} })
  return h
}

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

  it('"older ▸" shows while fewer addresses are loaded than the total; it asks for a bigger window with the same range and no cursor, and lists every row once', async () => {
    const rows = six()
    const m = stubApi(server(() => rows))
    await openPage()
    expect(entries()).toHaveLength(3)
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(6))
    const asked = m.visitorUrls().find((u) => u.searchParams.has('limit'))!
    expect(asked.searchParams.get('limit')).toBe('103') // loaded 3 + 100
    expect(asked.searchParams.get('range')).toBe('14d')
    expect(m.visitorUrls().some((u) => u.searchParams.has('cursor') || u.searchParams.has('before'))).toBe(false)
    expect(ipsListed()).toEqual(rows.map((v) => v.source_ip))
    expect(olderPill()).toBeNull()
  })

  it('after "older ▸" the group line, hero and footer count the total; the header drops "of"', async () => {
    const rows = six().slice(0, 5)
    stubApi(server(() => rows))
    await openPage()
    expect(squash(main().textContent)).toMatch(/3 of 5 addresses · newest first · pick one/)
    expect(squash(main().textContent)).toMatch(/visitors · .* · 5 addresses/)
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(5))
    expect(squash(main().textContent)).toMatch(/5 addresses · newest first · pick one/)
    expect(squash(main().textContent)).not.toMatch(/of 5 addresses/)
    expect(squash(main().textContent)).toMatch(/Five addresses in (a fortnight|fourteen days)/i)
    expect(squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent)).toMatch(/5 addresses in/)
  })

  it('no "older ▸" when the rows loaded equal the total', async () => {
    stubApi()
    await openPage()
    expect(olderPill()).toBeNull()
  })

  it('no "older ▸" at once when the first page holds every address', async () => {
    stubApi(server(() => six().slice(0, 3)))
    await openPage()
    expect(entries()).toHaveLength(3)
    expect(olderPill()).toBeNull()
  })

  it('the total comes from the reply: 3 rows of 250 read "250" in the hero, group line, footer, header and strip', async () => {
    stubApi({ visitors: nightVisitors.slice(0, 3), total: 250, next_cursor: null })
    await openPage()
    const t = squash(main().textContent)
    expect(t).toMatch(/Two hundred and fifty addresses in (a fortnight|fourteen days)/i)
    expect(t).toMatch(/visitors · .* · 250 addresses/)
    expect(t).toContain('3 of 250 addresses · newest first · pick one')
    expect(squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent)).toMatch(/250 addresses in/)
    expect(screen.getByText(/250 visitors/)).toBeTruthy()
  })

  it('guard: a reply with no total counts the rows', async () => {
    stubApi({ visitors: nightVisitors.slice(0, 3), next_cursor: null })
    await openPage()
    const t = squash(main().textContent)
    expect(t).toMatch(/visitors · .* · 3 addresses · newest first/)
    expect(t).not.toMatch(/ of 3 addresses/)
    expect(screen.getByText(/3 visitors/)).toBeTruthy()
  })

  it('the cage page strip also reads the total', async () => {
    stubApi({ visitors: nightVisitors.slice(0, 3), total: 250, next_cursor: null })
    location.hash = ''
    render(App)
    expect(await screen.findByRole('link', { name: /250 visitors/ })).toBeTruthy()
  })

  // #357: the cage page's hero, footer and events heading read the range's
  // total, like the strip does. Rows that are not arriving, so rule 3 and the
  // plain footer apply.
  describe('the cage page counts the total (#357)', () => {
    const calm = () => nightVisitors.slice(0, 3).map((v) => ({ ...v, still_arriving: false }))
    const cageText = () => {
      const heading = [...document.querySelectorAll('.grp')].map((e) => squash(e.textContent)).find((t) => t.startsWith('events'))
      return {
        strip: squash(screen.getByRole('status', { name: 'Status' }).textContent),
        hero: squash(document.querySelector('.hero')?.textContent),
        foot: squash(screen.getByRole('contentinfo', { name: 'Summary' }).textContent),
        heading: heading ?? '',
      }
    }
    const openCage = async () => {
      location.hash = ''
      render(App)
      await screen.findByRole('link', { name: /visitors/ })
      await waitFor(() => expect(cageText().heading).toMatch(/visitors/))
    }

    it('3 rows, total 250: strip, hero, footer and heading', async () => {
      stubApi({ visitors: calm(), total: 250, next_cursor: null })
      await openCage()
      const t = cageText()
      expect(t.strip).toContain('250 visitors')
      expect(t.hero).toContain('250 visitors in the')
      expect(t.foot).toContain('250 visitors')
      expect(t.heading).toContain('3 of 250 visitors')
    })

    it('a reply with no total: strip, hero, footer and heading count the rows', async () => {
      stubApi({ visitors: calm(), next_cursor: null })
      await openCage()
      const t = cageText()
      expect(t.strip).toContain('3 visitors')
      expect(t.hero).toContain('Three visitors')
      expect(t.foot).toContain('three visitors')
      expect(t.heading).toContain('3 visitors')
      expect(t.heading).not.toContain(' of ')
    })

    it('a range change with the second reply held back: all four keep the first reply, then all four show two', async () => {
      stubApi({ visitors: calm(), total: 250, next_cursor: null })
      const base = globalThis.fetch
      let release: (() => void) | undefined
      vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
        if (url.startsWith('/api/visitors') && url.includes('range=24h')) {
          return new Promise((resolve) => {
            release = () => resolve({ ok: true, status: 200, json: () => Promise.resolve({ visitors: calm().slice(0, 2), total: 2, next_cursor: null }) } as Response)
          })
        }
        return base(url, init)
      })
      await openCage()
      await fireEvent.click(screen.getByRole('button', { name: '24 h' }))
      await waitFor(() => expect(release).toBeDefined())
      const held = cageText()
      expect(held.strip).toContain('250 visitors')
      expect(held.hero).toContain('250 visitors in the')
      expect(held.foot).toContain('250 visitors')
      expect(held.heading).toContain('3 of 250 visitors')
      release?.()
      await waitFor(() => expect(cageText().strip).toContain('2 visitors'))
      const done = cageText()
      expect(done.hero).toContain('Two visitors')
      expect(done.foot).toContain('two visitors')
      expect(done.heading).toContain('2 visitors')
      expect(done.heading).not.toContain(' of ')
    })

    it('a failed poll after a good one: the figures stay', async () => {
      let fail = false
      const ev = streamEvents()
      stubApi({ visitors: calm(), total: 250, next_cursor: null })
      const base = globalThis.fetch
      const seen: string[] = []
      vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
        if (fail && url.startsWith('/api/visitors')) {
          seen.push(url)
          return Promise.resolve({ ok: false, status: 500, json: () => Promise.resolve({}) } as Response)
        }
        return base(url, init)
      })
      await openCage()
      fail = true
      ev.fire?.()
      await waitFor(() => expect(seen.length).toBeGreaterThan(0))
      const t = cageText()
      expect(t.strip).toContain('250 visitors')
      expect(t.hero).toContain('250 visitors in the')
      expect(t.heading).toContain('3 of 250 visitors')
    })
  })

  it('seam (#235): a refresh after "older ▸" still lists the address the newcomer pushed off page one', async () => {
    let rows = six()
    const ev = streamEvents()
    stubApi(server(() => rows))
    await openPage()
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(6))
    const third = rows[2].source_ip
    rows = [mk(99, { last_at: '2026-09-12T22:10:00Z' }), ...rows]
    ev.fire?.()
    await waitFor(() => expect(entries()).toHaveLength(7))
    expect(ipsListed()).toEqual(rows.map((v) => v.source_ip))
    expect(ipsListed()).toContain(third)
  })

  it('every poll after "older ▸" carries the same limit, and never a cursor', async () => {
    const rows = six()
    const ev = streamEvents()
    const m = stubApi(server(() => rows))
    await openPage()
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(6))
    const from = m.visitorUrls().length
    ev.fire?.()
    await waitFor(() => expect(m.visitorUrls().length).toBeGreaterThan(from))
    ev.fire?.()
    await waitFor(() => expect(m.visitorUrls().length).toBeGreaterThan(from + 1))
    expect(new Set(limits(m, from))).toEqual(new Set(['103']))
    expect(m.visitorUrls().some((u) => u.searchParams.has('cursor'))).toBe(false)
  })

  it('the first request carries no limit', async () => {
    const m = stubApi(server(() => six()))
    await openPage()
    expect(limits(m)[0]).toBeNull()
  })

  it('addresses tied on last_at at the page boundary are both listed after "older ▸"', async () => {
    const tie = '2026-09-12T17:00:00Z'
    const rows = six().map((v, i) => (i === 2 || i === 3 ? { ...v, last_at: tie } : v))
    stubApi(server(() => rows))
    await openPage()
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(6))
    expect(ipsListed()).toContain(rows[2].source_ip)
    expect(ipsListed()).toContain(rows[3].source_ip)
  })

  it('changing the range sends the next request with no limit', async () => {
    const m = stubApi(server(() => six()))
    await openPage()
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(6))
    const from = m.visitorUrls().length
    await fireEvent.click(screen.getByRole('button', { name: '24 h' }))
    await waitFor(() => expect(m.visitorUrls().slice(from).some((u) => u.searchParams.get('range') === '24h')).toBe(true))
    const first = m.visitorUrls().slice(from).find((u) => u.searchParams.get('range') === '24h')!
    expect(first.searchParams.has('limit')).toBe(false)
    await waitFor(() => expect(entries()).toHaveLength(3))
  })

  it('going to the cage and back sends no limit, and the list starts at the default page again', async () => {
    const m = stubApi(server(() => six()))
    await openPage()
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(entries()).toHaveLength(6))
    const from = m.visitorUrls().length
    location.hash = '#/'
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    await screen.findByRole('main', { name: 'the cage' })
    location.hash = '#/visitors'
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    await waitFor(() => expect(main()).toBeTruthy())
    await waitFor(() => expect(entries()).toHaveLength(3))
    expect(limits(m, from).every((l) => l === null)).toBe(true)
  })

  // #357 (finding P), rewritten: the old test asserted the fault. Past 1000 the pill stays.
  it('1000 loaded of 1200: "older ▸" is there, header "1000 of 1200 addresses"', async () => {
    const rows = Array.from({ length: 1000 }, (_, i) => mk(i, { source_ip: `198.51.${Math.floor(i / 250)}.${(i % 250) + 1}`, last_at: '2026-09-12T10:00:00Z' }))
    stubApi(server(() => rows, { page: 1000, total: () => 1200 }))
    await openPageCheap()
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    expect(olderBtn()).not.toBeNull()
    expect(squash(mainNow().textContent)).toContain('1000 of 1200 addresses · newest first · pick one')
  }, 30000)

  it('no "older ▸" when next_cursor is null and total equals the rows', async () => {
    stubApi({ visitors: nightVisitors, total: 4, next_cursor: null })
    await openPage()
    expect(olderPill()).toBeNull()
  })
})

// #357 (finding P): past 1000 rows "older ▸" reads cursor pages and keeps them
// beside the refreshed window. Tests are written from the ruling alone.
describe('reach past 1000 addresses (#357)', () => {
  const SLOW = 120000
  const T0 = Date.parse('2026-09-12T20:00:00Z')
  // Newest first, distinct last_at, unique addresses: the server's order.
  const ipOf = (i: number) => `198.51.${Math.floor(i / 250)}.${(i % 250) + 1}`
  const big = (n = 1200): Visitor[] => Array.from({ length: n }, (_, i) => mk(i, { source_ip: ipOf(i), last_at: new Date(T0 - i * 10000).toISOString().replace('.000Z', 'Z') }))
  /** The server: no limit and no cursor reads a window of 1000; a cursor with no limit reads the default page of 100. */
  function tailServer(rows: () => Visitor[]) {
    return (u: URL): VisitorsReply => {
      const all = rows()
      const cursor = u.searchParams.get('cursor')
      const limit = Number(u.searchParams.get('limit')) || (cursor ? 100 : 1000)
      const start = cursor ? Number(cursor) : 0
      return { visitors: all.slice(start, start + limit), total: all.length, next_cursor: start + limit < all.length ? String(start + limit) : null }
    }
  }
  const cursored = (m: { visitorUrls: () => URL[] }) => m.visitorUrls().filter((u) => u.searchParams.has('cursor'))
  const listed = () => [...rowsNow()].map((e) => e.textContent?.match(/\d+\.\d+\.\d+\.\d+/)?.[0])
  const header = () => squash(mainNow().textContent)
  /** A fetch that answers `held` requests only when told to, and `failing` ones with a 500. */
  function gate(match: (url: string) => boolean) {
    const base = globalThis.fetch
    const g = { held: [] as (() => void)[], fail: false, seen: [] as string[] }
    vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
      if (!match(url)) return base(url, init)
      g.seen.push(url)
      if (g.fail) return Promise.resolve({ ok: false, status: 500, json: () => Promise.resolve({}) } as Response)
      return new Promise((resolve) => g.held.push(() => resolve(base(url, init) as unknown as Response)))
    })
    return g
  }

  it('reach: a click at 1000 reads the window cursor, no limit; a second click reads the next cursor; all 1200 once; a kept address opens its dossier', async () => {
    const rows = big()
    const m = stubApi(tailServer(() => rows))
    await openPageCheap()
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    await fireEvent.click(olderBtn()!)
    await waitFor(() => expect(rowsNow()).toHaveLength(1100))
    expect(cursored(m)).toHaveLength(1)
    expect(cursored(m)[0].searchParams.get('cursor')).toBe('1000')
    expect(cursored(m)[0].searchParams.has('limit')).toBe(false)
    expect(header()).toContain('1100 of 1200 addresses · newest first · pick one')
    await fireEvent.click(olderBtn()!)
    await waitFor(() => expect(rowsNow()).toHaveLength(1200))
    expect(cursored(m).map((u) => u.searchParams.get('cursor'))).toEqual(['1000', '1100'])
    expect(listed()).toEqual(rows.map((v) => v.source_ip))
    expect(header()).toContain('1200 addresses · newest first · pick one')
    expect(header()).not.toMatch(/of 1200 addresses/)
    expect(olderBtn()).toBeNull()
    await fireEvent.click(rowsNow()[1150])
    expect(pickedIp()).toBe(rows[1150].source_ip)
    expect(dossierHeading(rows[1150].source_ip)).toBeTruthy()
  }, SLOW)

  it('refresh after a tail read: no drop at the seam, no double for a kept address, polls carry no cursor and re-read no tail page', async () => {
    let rows = big()
    const ev = streamEvents()
    const m = stubApi(tailServer(() => rows))
    await openPageCheap()
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    await fireEvent.click(olderBtn()!)
    await waitFor(() => expect(rowsNow()).toHaveLength(1100))
    const former1000th = rows[999].source_ip
    // A new address arrives; the refresh follows.
    const fresh = mk(9001, { source_ip: '198.51.100.250', last_at: '2026-09-12T22:02:00Z' })
    rows = [fresh, ...rows]
    const from = m.visitorUrls().length
    ev.fire?.()
    await waitFor(() => expect(rowsNow()).toHaveLength(1101))
    expect(listed()).toEqual(rows.slice(0, 1101).map((v) => v.source_ip))
    expect(listed()).toContain(former1000th)
    expect(new Set(listed()).size).toBe(1101)
    // A kept address is seen again with new figures: listed once, at the top.
    const again = { ...rows[1050], hits: 999, last_at: '2026-09-12T22:03:00Z' }
    rows = [again, ...rows.filter((v) => v.source_ip !== again.source_ip)]
    ev.fire?.()
    await waitFor(() => expect(listed()[0]).toBe(again.source_ip))
    expect(listed()).toEqual(rows.slice(0, 1101).map((v) => v.source_ip))
    expect(new Set(listed()).size).toBe(1101)
    expect(rowsNow()[0].textContent).toContain('999 hits')
    // Polls: no cursor, never a larger limit than 1000, and no tail page read again.
    const polls = m.visitorUrls().slice(from)
    expect(polls.length).toBeGreaterThanOrEqual(2)
    expect(polls.some((u) => u.searchParams.has('cursor'))).toBe(false)
    expect(polls.every((u) => [null, '1000'].includes(u.searchParams.get('limit')))).toBe(true)
    expect(cursored(m)).toHaveLength(1)
  }, SLOW)

  it('cage and back, and a range change: the default page again; a tail reply landing after the range changed is not shown', async () => {
    const rows = big()
    const m = stubApi((u) => (u.searchParams.get('range') === '24h' ? { visitors: rows.slice(0, 3), total: 3, next_cursor: null } : tailServer(() => rows)(u)))
    await openPageCheap()
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    await fireEvent.click(olderBtn()!)
    await waitFor(() => expect(rowsNow()).toHaveLength(1100))
    const from = m.visitorUrls().length
    location.hash = '#/'
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    await waitFor(() => expect(document.querySelector('main[aria-label="the cage"]')).toBeTruthy())
    location.hash = '#/visitors'
    window.dispatchEvent(new HashChangeEvent('hashchange'))
    await waitFor(() => expect(mainNow()).toBeTruthy())
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    const back = m.visitorUrls().slice(from)
    expect(back.some((u) => u.searchParams.has('limit') || u.searchParams.has('cursor'))).toBe(false)
    // A tail read held back while the range changes.
    const g = gate((u) => u.startsWith('/api/visitors') && u.includes('cursor='))
    await fireEvent.click(olderBtn()!)
    await waitFor(() => expect(g.held).toHaveLength(1))
    await fireEvent.click(buttonText('24 h')!)
    await waitFor(() => expect(rowsNow()).toHaveLength(3))
    const first = m.visitorUrls().find((u) => u.searchParams.get('range') === '24h')!
    expect(first.searchParams.has('limit')).toBe(false)
    expect(first.searchParams.has('cursor')).toBe(false)
    g.held.forEach((release) => release())
    await new Promise((r) => setTimeout(r, 50))
    expect(rowsNow()).toHaveLength(3)
    expect(olderBtn()).toBeNull()
  }, SLOW)

  it('a failed tail read adds nothing, the pill stays, and the next click sends the same cursor', async () => {
    const rows = big()
    const m = stubApi(tailServer(() => rows))
    await openPageCheap()
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    const g = gate((u) => u.startsWith('/api/visitors') && u.includes('cursor='))
    g.fail = true
    await fireEvent.click(olderBtn()!)
    await waitFor(() => expect(g.seen).toHaveLength(1))
    await new Promise((r) => setTimeout(r, 50))
    expect(rowsNow()).toHaveLength(1000)
    expect(olderBtn()).not.toBeNull()
    g.fail = false
    await fireEvent.click(olderBtn()!)
    await waitFor(() => expect(g.held).toHaveLength(1))
    g.held.forEach((release) => release())
    await waitFor(() => expect(rowsNow()).toHaveLength(1100))
    expect(g.seen).toHaveLength(2)
    // The failed read never reaches the recorder (the gate answers it); both asked for the same cursor.
    expect(g.seen.map((u) => new URL(u, 'http://x').searchParams.get('cursor'))).toEqual(['1000', '1000'])
    expect(cursored(m).map((u) => u.searchParams.get('cursor'))).toEqual(['1000'])
  }, SLOW)

  // R1 of "After the fix review": a click before the new range's list has landed sends no cursor.
  it('R1: after a range change with its reply held, "older ▸" sends no cursor; when the reply lands the list is exactly its rows', async () => {
    const rows = big()
    const m = stubApi((u) => (u.searchParams.get('range') === '24h' ? { visitors: rows.slice(0, 3), total: 3, next_cursor: null } : tailServer(() => rows)(u)))
    await openPageCheap()
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    const g = gate((u) => u.startsWith('/api/visitors') && u.includes('range=24h'))
    await fireEvent.click(buttonText('24 h')!)
    await waitFor(() => expect(g.held).toHaveLength(1))
    const pill = olderBtn()
    if (pill) await fireEvent.click(pill)
    await new Promise((r) => setTimeout(r, 50))
    // The gate answers these requests before the recorder sees them: look at what it saw.
    expect(g.seen.filter((u) => u.includes('cursor='))).toEqual([])
    expect(cursored(m)).toHaveLength(0)
    g.held.forEach((release) => release())
    await waitFor(() => expect(rowsNow()).toHaveLength(3))
    expect(listed()).toEqual(rows.slice(0, 3).map((v) => v.source_ip))
    expect(cursored(m)).toHaveLength(0)
  }, SLOW)

  // R2: the hero judges "still arriving" on the window, not on kept rows.
  it('R2: a kept row marked still arriving does not make the hero say an address is walking the cage', async () => {
    const rows = big().map((v, i) => (i === 1050 ? { ...v, still_arriving: true } : v))
    stubApi(tailServer(() => rows))
    await openPageCheap()
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    await fireEvent.click(olderBtn()!)
    await waitFor(() => expect(rowsNow()).toHaveLength(1100))
    expect(listed()).toContain(rows[1050].source_ip)
    expect(squash(document.querySelector('.hero')?.textContent)).not.toContain('walking the cage')
    expect(squash(document.querySelector('[aria-label="Summary"]')!.textContent)).not.toContain('still arriving')
  }, SLOW)

  // R3: a refresh whose window is entirely newer than everything held drops the kept rows.
  it('R3: a refresh whose 1000 rows are all newer than every row held restarts the list from that window', async () => {
    const old = big()
    const fresh = Array.from({ length: 1200 }, (_, i) => mk(i, { source_ip: ipOf(5000 + i), last_at: new Date(Date.parse('2026-09-12T22:00:00Z') - i * 1000).toISOString().replace('.000Z', 'Z') }))
    let rows = old
    const ev = streamEvents()
    const m = stubApi(tailServer(() => rows))
    await openPageCheap()
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    await fireEvent.click(olderBtn()!)
    await waitFor(() => expect(rowsNow()).toHaveLength(1100))
    rows = [...fresh, ...old]
    ev.fire?.()
    await waitFor(() => expect(listed()[0]).toBe(fresh[0].source_ip))
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    expect(listed()).toEqual(fresh.slice(0, 1000).map((v) => v.source_ip))
    expect(olderBtn()).not.toBeNull()
    await fireEvent.click(olderBtn()!)
    await waitFor(() => expect(rowsNow()).toHaveLength(1100))
    expect(cursored(m).at(-1)!.searchParams.get('cursor')).toBe('1000')
    expect(cursored(m).at(-1)!.searchParams.has('limit')).toBe(false)
    expect(listed()).toEqual(rows.slice(0, 1100).map((v) => v.source_ip))
    expect(new Set(listed()).size).toBe(1100)
  }, SLOW)

  it('two clicks while one tail read is under way send one request', async () => {
    const rows = big()
    const m = stubApi(tailServer(() => rows))
    await openPageCheap()
    await waitFor(() => expect(rowsNow()).toHaveLength(1000))
    const g = gate((u) => u.startsWith('/api/visitors') && u.includes('cursor='))
    const pill = olderBtn()!
    await fireEvent.click(pill)
    await fireEvent.click(pill)
    await waitFor(() => expect(g.seen).toHaveLength(1))
    await new Promise((r) => setTimeout(r, 50))
    expect(g.seen).toHaveLength(1)
    g.held.forEach((release) => release())
    await waitFor(() => expect(rowsNow()).toHaveLength(1100))
    expect(cursored(m)).toHaveLength(1)
  }, SLOW)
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
    // #235 point 4: the page does not know the keep period, so the line says nothing about 90 days or what is kept.
    expect(t).toContain('The list is empty because the range is; change it above.')
    const line = squash(main().querySelector('.quiet-line')?.textContent)
    expect(line).toBe('The list is empty because the range is; change it above.')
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
    const m = stubApi(server(() => nightVisitors))
    await openPage()
    await fireEvent.click(entries()[2])
    await fireEvent.click(within(main()).getByRole('button', { name: /raw lines/ }))
    await fireEvent.click(screen.getByRole('button', { name: /older ▸/ }))
    await waitFor(() => expect(m.visitorUrls().some((u) => u.searchParams.has('limit'))).toBe(true))
    expect(m.calls.filter((c) => c.method !== 'GET')).toEqual([])
    const allowed = /^\/api\/(visitors|trace|canaries|history|mail|storage|auth\/session|canary|settings\/(phone-alerts|sign-in-holds)$)/
    expect(m.calls.filter((c) => !allowed.test(c.url))).toEqual([])
  })
})
