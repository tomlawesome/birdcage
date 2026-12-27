// Test kit for the Visitors page (#257, ADR-0020). Not a test file: the
// route-level fetch mock that records every request, and the round-20 data.
import { screen } from '@testing-library/svelte'
import { vi } from 'vitest'
import night from './dev/fixtures/night.json'
import quiet from './dev/fixtures/canary-quiet.json'
import type { Visitor } from './lib/types'

const signedIn = { setupRequired: false, ssoAvailable: false, authenticated: true, hasLocalPassword: true, ssoConnected: false, mustChangePassword: false, mustEnrolSecondFactor: false, mustEnrolPasskey: false, hasTOTP: true, username: 'avery', role: 'admin' }

export const nightVisitors = night.visitors.visitors as Visitor[]
export const SWEEP = nightVisitors[0] // 203.0.113.42, still arriving
export const REPEAT = nightVisitors[1] // 198.51.100.7, 221 hits

export type VisitorsReply = { visitors: Visitor[]; next_cursor: string | null; total?: number }
export interface Mock {
  calls: { url: string; method: string }[]
  visitorUrls: () => URL[]
}

/** Stubs fetch. `visitors` answers /api/visitors (a function sees the URL, so
 * a test can serve pages or ranges); everything else is the night scene. */
export function stubApi(visitors: VisitorsReply | ((u: URL) => VisitorsReply) = night.visitors as VisitorsReply, trace: unknown = night.trace, role = 'admin'): Mock {
  const calls: Mock['calls'] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push({ url, method: (init?.method ?? 'GET').toUpperCase() })
      const reply = (body: unknown) => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(body) })
      if (url === '/api/auth/session') return reply({ ...signedIn, role })
      if (url.startsWith('/api/visitors')) return reply(typeof visitors === 'function' ? visitors(new URL(url, 'http://x')) : visitors)
      if (url.startsWith('/api/canaries')) return reply(night.canaries)
      if (url.startsWith('/api/trace')) return reply(trace)
      if (url.startsWith('/api/history')) return reply(quiet.history ?? { events: [] })
      return reply(night.mail)
    }),
  )
  return { calls, visitorUrls: () => calls.filter((c) => c.url.startsWith('/api/visitors')).map((c) => new URL(c.url, 'http://x')) }
}

/** The list entries: options in a listbox, or buttons carrying aria-pressed. */
export function entries(): HTMLElement[] {
  const main = screen.getByRole('main', { name: 'visitors' })
  const opts = [...main.querySelectorAll<HTMLElement>('[role="option"]')]
  return opts.length ? opts : [...main.querySelectorAll<HTMLElement>('button[aria-pressed]')]
}
export const isPicked = (e: HTMLElement) => e.getAttribute('aria-selected') === 'true' || e.getAttribute('aria-pressed') === 'true'
export const pickedIp = () => entries().find(isPicked)?.textContent?.match(/\d+\.\d+\.\d+\.\d+/)?.[0]
export const squash = (s: string | null | undefined) => (s ?? '').replace(/\s+/g, ' ').trim()
