// #168 slice S3: the empty install. With no canaries enrolled the page
// draws the band's axis and brink with no lines, a one-line note, three
// numbered steps, and nothing else of the cage (no tiles, no state
// history). Copy is from direction-ap-reflow-pruned.html, scene ap-empty.
import { render, screen, within } from '@testing-library/svelte'
import { afterEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import quiet from './dev/fixtures/quiet.json'

const signedIn = { setupRequired: false, ssoAvailable: false, authenticated: true, hasLocalPassword: true, ssoConnected: false, mustChangePassword: false, mustEnrolSecondFactor: false, mustEnrolPasskey: false, hasTOTP: true, username: 'avery', role: 'admin' }
const NOW = '2026-08-10T09:12:04Z'
const mail = { configured: false, last_sent_at: null, failing_since: null, last_error: null, pending: 0, suppressed: 0 }

function stub(kind: 'empty' | 'one') {
  const canaries = kind === 'empty' ? [] : quiet.canaries.canaries.slice(0, 1)
  const trace = kind === 'empty' ? { now: NOW, range: '14d', canaries: [], last_hit: null } : { ...quiet.trace, canaries: quiet.trace.canaries.slice(0, 1) }
  const visitors = kind === 'empty' ? { visitors: [], next_before: null } : quiet.visitors
  const history = { range: '14d', since: '2026-07-27T09:12:04Z', until: NOW, periods: [], summary: [] }
  vi.stubGlobal(
    'fetch',
    vi.fn((path: string) => {
      const ok = (body: unknown) => Promise.resolve({ ok: true, status: 200, json: async () => body })
      if (path === '/api/auth/session') return ok(signedIn)
      if (path.startsWith('/api/canaries')) return ok({ canaries })
      if (path.startsWith('/api/visitors')) return ok(visitors)
      if (path.startsWith('/api/trace')) return ok(trace)
      if (path.startsWith('/api/history')) return ok(history)
      if (path.startsWith('/api/mail')) return ok(mail)
      return Promise.reject(new Error(`unexpected fetch: ${path}`))
    }),
  )
}

afterEach(() => vi.unstubAllGlobals())

const COMMANDS = [
  'birdcage settings set admin_approval_address "ops@example.net"',
  'release_address',
  'BIRDCAGE_ADVERTISE_HOST=birdcage.example.net',
  'birdcage agent enrol --name canary-lan --lane lan',
]

describe('the empty install (#168 S3): nothing enrolled', () => {
  it('draws the band axis and brink with no lines, and the one-line note', async () => {
    stub('empty')
    render(App)
    const band = await screen.findByRole('img', { name: /The trace/ })
    expect(screen.getByText(/the trace runs here once a canary phones home/)).toBeTruthy()
    expect(band.querySelector('.brink')).toBeTruthy()
    expect(band.querySelector('.ax.now')).toBeTruthy()
    expect(band.textContent).toContain('14 d')
    expect(band.textContent).toContain('1 h')
    // nothing but axis ticks and the brink is a line; no paths, marks or drops
    for (const l of Array.from(band.querySelectorAll('line'))) {
      expect(l.classList.contains('brink') || l.classList.contains('axt')).toBe(true)
    }
    expect(band.querySelectorAll('path, rect, circle')).toHaveLength(0)
  })

  it('shows an enrol command the Go side accepts: --address is required for a honeypot (#258 PF2-F1)', async () => {
    stub('empty')
    render(App)
    await screen.findByRole('img', { name: /The trace/ })
    const enrol = Array.from(document.querySelectorAll('code'))
      .map((c) => c.textContent ?? '')
      .find((t) => t.includes('birdcage agent enrol'))
    expect(enrol).toBeTruthy()
    expect(enrol).toMatch(/--address\s+\S+/)
  })

  it('shows three numbered steps with their commands', async () => {
    stub('empty')
    render(App)
    await screen.findByText(/the trace runs here once a canary phones home/)
    for (const c of COMMANDS) expect(screen.getByText(c, { exact: false })).toBeTruthy()
    const step = (c: string) => screen.getByText(c, { exact: false }).closest('li')
    const first = step(COMMANDS[0])
    const second = step(COMMANDS[2])
    const third = step(COMMANDS[3])
    expect(first && second && third).toBeTruthy()
    const list = first!.parentElement!
    expect(list.tagName).toBe('OL')
    expect(second!.parentElement).toBe(list)
    expect(third!.parentElement).toBe(list)
    expect(within(list as HTMLElement).getAllByRole('listitem')).toHaveLength(3)
    expect(Array.from(list.children)).toEqual([first, second, third])
    expect(first!.textContent).toContain('release_address')
  })

  it('draws no tiles and no state history', async () => {
    stub('empty')
    render(App)
    await screen.findByText(/the trace runs here once a canary phones home/)
    expect(document.querySelector('.tiles .tile')).toBeNull()
    expect(screen.queryByLabelText('State history')).toBeNull()
    expect(screen.queryByText(/state history/i)).toBeNull()
  })

  it('says NOTHING ENROLLED in the status strip and the cage is empty, not quiet in the footer', async () => {
    stub('empty')
    render(App)
    const strip = await screen.findByRole('status', { name: 'Status' })
    await screen.findByText(/the trace runs here once a canary phones home/)
    expect(strip.textContent).toContain('NOTHING ENROLLED')
    expect(screen.getByRole('contentinfo', { name: 'Summary' }).textContent).toContain('the cage is empty, not quiet')
  })

  it('reads "0 visitors" in the status strip with no glyph (#168 review fix 6)', async () => {
    stub('empty')
    render(App)
    const strip = await screen.findByRole('status', { name: 'Status' })
    await screen.findByText(/the trace runs here once a canary phones home/)
    expect(strip.textContent).toMatch(/(^|\D)0 visitors/)
    expect(strip.textContent).not.toContain('\u25ce')
    expect(document.body.textContent).not.toContain('\u25ce')
  })

  it('the events section reads "EVENTS · NONE YET" with the first-heartbeat line, never "a flat trace" (#168 round 2)', async () => {
    stub('empty')
    render(App)
    await screen.findByText(/the trace runs here once a canary phones home/)
    const main = screen.getByRole('main')
    expect(main.textContent).toMatch(/events · none yet/i)
    expect(main.textContent).toContain("Nothing yet. The cage has heard no heartbeat and no visitor; the first event here will be a canary's first heartbeat.")
    expect(document.body.textContent).not.toMatch(/flat trace/i)
  })

  it('release_address and docker run in the step notes are code elements (#168 round 2)', async () => {
    stub('empty')
    render(App)
    await screen.findByText(/the trace runs here once a canary phones home/)
    const codes = Array.from(document.querySelectorAll('.steps code')).map((c) => c.textContent)
    expect(codes).toContain('release_address')
    expect(codes).toContain('docker run')
  })

  it('the lede sits after the headline and before the band in document order (#168 round 2)', async () => {
    stub('empty')
    render(App)
    await screen.findByText(/the trace runs here once a canary phones home/)
    const lede = document.querySelector('.lede')!
    const sub = document.querySelector('main .sub')!
    const band = screen.getByRole('img', { name: /The trace/ })
    expect(sub.compareDocumentPosition(lede) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(lede.compareDocumentPosition(band) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('never says an empty history is the cage working', async () => {
    stub('empty')
    render(App)
    await screen.findByText(/the trace runs here once a canary phones home/)
    expect(screen.queryByText(/An empty history is the cage working/)).toBeNull()
    expect(document.body.textContent).not.toContain('An empty history is the cage working')
  })
})

describe('the empty install (#168 S3): one canary enrolled', () => {
  it('shows none of the empty-install elements', async () => {
    stub('one')
    render(App)
    await screen.findAllByText(/canary-lan/)
    expect(screen.queryByText(/the trace runs here once a canary phones home/)).toBeNull()
    expect(screen.queryByText('birdcage agent enrol', { exact: false })).toBeNull()
    expect(screen.queryByText('BIRDCAGE_ADVERTISE_HOST', { exact: false })).toBeNull()
    expect(screen.queryByRole('list')?.tagName).not.toBe('OL')
    expect(screen.getByRole('status', { name: 'Status' }).textContent).not.toContain('NOTHING ENROLLED')
    expect(screen.getByRole('contentinfo', { name: 'Summary' }).textContent).not.toContain('the cage is empty, not quiet')
    expect(document.querySelector('.tiles .tile')).toBeTruthy()
  })
})
