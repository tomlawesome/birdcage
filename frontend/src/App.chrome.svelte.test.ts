// Issue #168 slice S2 (ADR-0018): the pruned chrome and the naming. No tab
// row; the rail lists "the cage" then one entry per canary; the names
// Visitors / Audit log / Settings / THE TRACE appear nowhere in the chrome;
// the status strip says "N visitors" with no glyph; the (i) button opens an
// about sheet. Written from the spec, against the rendered DOM.
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import quiet from './dev/fixtures/canary-quiet.json'
import outOfDate from './dev/fixtures/canary-agent-out-of-date.json'

const signedIn = { setupRequired: false, ssoAvailable: false, authenticated: true, hasLocalPassword: true, ssoConnected: false, mustChangePassword: false, mustEnrolSecondFactor: false, mustEnrolPasskey: false, hasTOTP: true, username: 'avery', role: 'admin' }

type Fx = typeof quiet
function stubFetch(fixture: Fx = quiet, role = 'admin') {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url === '/api/auth/session') return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve({ ...signedIn, role }) })
      // #221: the canary page reads /api/canaries/<id>.
      const body = /^\/api\/canaries\/[^/?]+(\?|$)/.test(url)
        ? (fixture.canary as Record<string, unknown>)['canary-iot']
        : url.startsWith('/api/canaries')
          ? fixture.canaries
          : url.startsWith('/api/visitors')
            ? fixture.visitors
            : url.startsWith('/api/trace')
              ? fixture.trace
              : url.startsWith('/api/history')
                ? fixture.history
                : fixture.mail
      return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(body) })
    }),
  )
}

beforeEach(() => {
  location.hash = ''
  vi.stubGlobal('EventSource', undefined)
})
afterEach(() => {
  location.hash = ''
  vi.unstubAllGlobals()
})

const ids = (fx: Fx) => (fx.canaries as { canaries: { id: string }[] }).canaries.map((c) => c.id)

/** The rail: the navigation landmark that holds "the cage". */
function rail(container: HTMLElement): HTMLElement {
  const navs = Array.from(container.querySelectorAll('nav')).filter((n) => /the cage/.test(n.textContent ?? ''))
  expect(navs.length).toBe(1)
  return navs[0] as HTMLElement
}
const entriesOf = (r: HTMLElement) => Array.from(r.querySelectorAll<HTMLElement>('a, button'))

async function ready(container: HTMLElement) {
  await waitFor(() => expect(container.querySelector('.tiles')).toBeTruthy())
}

describe('no tab row, one rail (#168 S2)', () => {
  it('draws no Sections tab row', async () => {
    stubFetch()
    const { container } = render(App)
    await ready(container)
    expect(screen.queryByRole('navigation', { name: 'Sections' })).toBeNull()
    expect(container.querySelector('.tabs')).toBeNull()
  })

  it('for someone who can only look the rail ends at VISITORS: the cage, one entry per canary, visitors, no settings (#276)', async () => {
    stubFetch(quiet, 'viewer')
    const { container } = render(App)
    await ready(container)
    const names = entriesOf(rail(container)).map((e) => e.textContent?.trim().toLowerCase())
    expect(names).toEqual(['the cage', ...ids(quiet), 'visitors'])
  })

  it('for an admin SETTINGS follows VISITORS at the end of the rail (#276)', async () => {
    stubFetch(quiet, 'admin')
    const { container } = render(App)
    await ready(container)
    await waitFor(() => expect(entriesOf(rail(container)).at(-1)?.textContent?.trim().toLowerCase()).toBe('settings'))
    const names = entriesOf(rail(container)).map((e) => e.textContent?.trim().toLowerCase())
    expect(names).toEqual(['the cage', ...ids(quiet), 'visitors', 'settings'])
  })

  it('clicking a canary entry opens that canary page', async () => {
    stubFetch()
    const { container } = render(App)
    await ready(container)
    const entry = entriesOf(rail(container)).find((e) => e.textContent?.trim() === 'canary-iot')!
    await fireEvent.click(entry)
    await waitFor(() => expect(location.hash).toBe('#/canaries/canary-iot'))
    await waitFor(() => expect(screen.getByRole('main', { name: 'canary-iot' })).toBeTruthy())
  })

  it('clicking "the cage" from a canary page returns to the cage', async () => {
    location.hash = '#/canaries/canary-iot'
    stubFetch()
    const { container } = render(App)
    await waitFor(() => expect(screen.getByRole('main', { name: 'canary-iot' })).toBeTruthy())
    const entry = entriesOf(rail(container)).find((e) => e.textContent?.trim() === 'the cage')!
    await fireEvent.click(entry)
    await waitFor(() => expect(screen.getByRole('main', { name: 'the cage' })).toBeTruthy())
  })
})

describe('names that are gone (#168 S2)', () => {
  it('for someone who can only look, Audit log, Settings and THE TRACE are in no button, link or navigation; Visitors only as the rail entry (#257, #276)', async () => {
    stubFetch(quiet, 'viewer')
    const { container } = render(App)
    await ready(container)
    for (const el of container.querySelectorAll('nav, nav *, button, a')) {
      const own = (el.textContent ?? '').trim()
      if (el.tagName !== 'NAV' && own.length > 40) continue
      if (/^visitors$/i.test(own) && el.getAttribute('href') === '#/visitors') continue
      expect(own).not.toMatch(/^(visitors|audit log|settings|the trace)$/i)
    }
    for (const nav of container.querySelectorAll('nav')) {
      expect(nav.textContent).not.toMatch(/audit log|settings|the trace/i)
    }
    expect(screen.queryByRole('navigation', { name: 'Views' })).toBeNull()
  })

  it('THE TRACE appears nowhere on the page, on the cage or a canary page', async () => {
    stubFetch()
    const { container } = render(App)
    await ready(container)
    expect(document.body.textContent).not.toMatch(/THE TRACE/i)
  })

  it('the canary page crumb/name never says THE TRACE either', async () => {
    location.hash = '#/canaries/canary-iot'
    stubFetch()
    render(App)
    await waitFor(() => expect(screen.getByRole('main', { name: 'canary-iot' })).toBeTruthy())
    expect(document.body.textContent).not.toMatch(/THE TRACE/i)
  })
})

describe('the status strip (#168 S2)', () => {
  it('reads "N visitors" with no glyph', async () => {
    stubFetch()
    const { container } = render(App)
    await ready(container)
    const strip = screen.getByRole('status', { name: 'Status' })
    expect(strip.textContent).toMatch(/\d+ visitors/)
    expect(document.body.textContent).not.toContain('◎')
    expect(strip.textContent).not.toContain('◎')
  })
})

describe('the about sheet (#168 S2)', () => {
  it('is closed until the (i) button is pressed', async () => {
    stubFetch()
    const { container } = render(App)
    await ready(container)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('opens with the version, how to read the page, and where the audit log and settings live', async () => {
    stubFetch(outOfDate as unknown as Fx)
    const { container } = render(App)
    await ready(container)
    await fireEvent.click(screen.getByRole('button', { name: 'About birdcage' }))
    const sheet = await screen.findByRole('dialog', { name: /about birdcage/i })
    const text = sheet.textContent ?? ''
    // The one existing version field: birdcage_version on /api/canaries.
    // (No image-digest field exists in the API types today.)
    expect(text).toContain('0.1.1+edc3691a')
    expect(text).toMatch(/how to read/i)
    expect(text).toMatch(/audit log/i)
    expect(text).toMatch(/settings/i)
    expect(text).toContain('birdcage settings set')
  })

  // #235 point 2: Visitors is on the dashboard now (its own page); the section keeps the rest word for word.
  it('"what is not on the dashboard yet" no longer names Visitors, and keeps the audit log and settings', async () => {
    stubFetch()
    const { container } = render(App)
    await ready(container)
    await fireEvent.click(screen.getByRole('button', { name: 'About birdcage' }))
    const sheet = await screen.findByRole('dialog', { name: /about birdcage/i })
    const heading = [...sheet.querySelectorAll('h3')].find((h) => /not on the dashboard yet/i.test(h.textContent ?? ''))
    expect(heading).toBeTruthy()
    const section: string[] = []
    for (let e = heading!.nextElementSibling; e && e.tagName !== 'H3'; e = e.nextElementSibling) section.push(e.textContent?.replace(/\s+/g, ' ').trim() ?? '')
    const text = section.join(' ')
    expect(text).not.toMatch(/visitors/i)
    expect(text).not.toContain('every address that touched a canary')
    expect(text).toContain('Audit log — every admin action is written, append-only, to the database. Nothing reads it back yet.')
    expect(text).toContain('Settings — set on the host with birdcage settings set and the environment (docs/configuration.md).')
  })

  it('a close button dismisses it', async () => {
    stubFetch()
    const { container } = render(App)
    await ready(container)
    await fireEvent.click(screen.getByRole('button', { name: 'About birdcage' }))
    const sheet = await screen.findByRole('dialog')
    await fireEvent.click(within(sheet).getByRole('button', { name: /close/i }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('Escape dismisses it', async () => {
    stubFetch()
    const { container } = render(App)
    await ready(container)
    await fireEvent.click(screen.getByRole('button', { name: 'About birdcage' }))
    await screen.findByRole('dialog')
    await fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })
})
