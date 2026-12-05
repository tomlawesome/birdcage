// Shared helpers for the #282 tests (the cage page when its own figures fail). Test code only.
// Written from docs/design/concepts/round-30/README.md. Decided here (the README names no selectors beyond
// its classes and roles): the tiles are `.tiles`; a drawn event area is `.row` or `.quiet-line`; the top bar is `.status`.
import { screen, waitFor } from '@testing-library/svelte'
import { expect, vi } from 'vitest'
import canaryQuiet from './dev/fixtures/canary-quiet.json'
import { jsonReply } from './door/testkit'
import { FakeEventSource, TODAY_NOW, boot, ready, squash } from './App.storage.kit'

export { FakeEventSource, TODAY_NOW, ready, squash }

import { fails, resetFails, sentenceMock, canaryFooterMock, visitorsMock, componentMock } from './App.failure.mocks'
export { fails, resetFails, sentenceMock, canaryFooterMock, visitorsMock, componentMock }

/** A V8-style error with a stack we control. */
export function boom(kind = 'TypeError', message = 'plain failure', fn = 'computeSentence', file = 'index-B3x9.js:1:20412'): Error {
  const e = new Error(message)
  e.name = kind
  e.stack = `${kind}: ${message}\n    at ${fn} (http://localhost/assets/${file})\n    at other (http://localhost/assets/index-B3x9.js:1:5)`
  return e
}

export const VERSION = '0.2.0'
const withVersion = () => ({ ...canaryQuiet.canaries, canaries: canaryQuiet.canaries.canaries.map((c) => ({ ...c, birdcage_version: VERSION })) })

/** Renders the app on the quiet fixture, at `hash`, with the server's version stamp 0.2.0. */
export async function start(hash = '#/', storage: unknown = { show: null, storage: 'room', protected: 'ok', used_bytes: 1, limit_bytes: 2 ** 34, protected_used_bytes: 1, protected_limit_bytes: 2 ** 31, keep_days: 180, removed: null, removed_since: null }) {
  const server = boot(storage, { hash, routes: { 'GET /api/canaries': () => jsonReply(withVersion()) } })
  await ready(server)
  await waitFor(() => expect(FakeEventSource.instances.length).toBeGreaterThan(0))
  return server
}

/** A new reading arrives by the pushed event; resolves once it has been read. */
export async function reading(server: ReturnType<typeof boot>) {
  const n = server.to('GET', '/api/trace').length
  FakeEventSource.instances[FakeEventSource.instances.length - 1].onmessage?.({ data: '' })
  await vi.waitFor(() => expect(server.to('GET', '/api/trace').length).toBeGreaterThan(n))
  await new Promise((r) => setTimeout(r, 20))
}

export const main = () => screen.getByRole('main')
export const bar = () => document.querySelector('.status') as HTMLElement
export const foot = () => document.querySelector('footer.foot') as HTMLElement
/** Waits for the alert / detail line to exist and returns it (fails the test if it never does). */
export const alertNode = (el: Element) => waitFor(() => { const a = alertIn(el); expect(a).not.toBeNull(); return a! })
export const detailNode = (el: Element) => waitFor(() => { const a = detail(el); expect(a).not.toBeNull(); return a! })
export const alertIn = (el: Element) => el.querySelector('[role="alert"]') as HTMLElement | null
export const drawn = (m: Element) => ({ tiles: !!m.querySelector('.tiles'), events: !!m.querySelector('.row, .quiet-line') })
export const detail = (el: Element) => el.querySelector('.fd') as HTMLElement | null
/** The detail line's words without the button. */
export const detailText = (el: Element) => squash(detail(el)?.textContent).replace(/\s*copy details$/, '')

/** console.error calls this feature made, as [what, error]. */
export const logged = (spy: { mock: { calls: unknown[][] } }) => spy.mock.calls.filter((c) => typeof c[0] === 'string' && (c[0] as string).startsWith('birdcage:'))
export { TODAY_NOW as NOW, canaryQuiet }
