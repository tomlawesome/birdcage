// #257: the dev-only fixture scenes and the visitors read's `before` page.
// Vitest runs with import.meta.env.DEV on, so ?scene= selects a fixture.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, fetchCanary, fetchCanaryRuns, fetchHistory, fetchMail, fetchVisitors, fixtureRange, inFixtureMode } from './api'
import { jsonReply, stubServer } from '../door/testkit'

const scene = (name: string | null) => history.replaceState(null, '', name ? `/?scene=${name}` : '/')

afterEach(() => {
  scene(null)
  vi.unstubAllGlobals()
})

describe('fixture scenes', () => {
  it('no scene means no fixture mode and no forced range', () => {
    expect(inFixtureMode()).toBe(false)
    expect(fixtureRange()).toBeNull()
  })

  it('an unknown scene name is ignored', () => {
    scene('no-such-scene')
    expect(inFixtureMode()).toBe(false)
  })

  it('the ninety-day visitors scene opens with the 90 d chip; the other scenes keep the default', () => {
    scene('visitors-ninety')
    expect(inFixtureMode()).toBe(true)
    expect(fixtureRange()).toBe('90d')
    scene('visitors-sweep')
    expect(inFixtureMode()).toBe(true)
    expect(fixtureRange()).toBeNull()
  })

  it.each([['visitors-sweep', 4], ['visitors-ninety', 8], ['visitors-quiet', 0]])('%s answers the visitors read from its fixture, and has no older page', async (name, count) => {
    scene(name)
    const page = await fetchVisitors('14d')
    expect(page.visitors).toHaveLength(count)
    expect(await fetchVisitors('14d', false, 'cursor')).toEqual({ visitors: [], next_cursor: null, next_before: null })
  })

  it('a fixture without history, mail or runs answers as nothing recorded rather than failing', async () => {
    scene('visitors-quiet')
    const h = await fetchHistory('90d')
    expect(h).toMatchObject({ range: '90d', periods: [], summary: [] })
    expect(h.since).toBe(h.until)
    expect(await fetchMail()).toEqual({ configured: false, last_sent_at: null, failing_since: null, last_error: null, pending: 0, suppressed: 0 })
    expect(await fetchCanaryRuns('nobody')).toEqual({ runs: [], next_cursor: null })
  })

  it('a canary missing from the fixture is a 404 ApiError, as a real one would be', async () => {
    scene('visitors-quiet')
    const err = await fetchCanary('nobody').catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(404)
  })
})

describe('fetchVisitors against a server', () => {
  it('asks for the range alone on the first page', async () => {
    const server = stubServer({ 'GET /api/visitors': jsonReply({ visitors: [], next_cursor: null }) })
    await fetchVisitors('90d')
    expect(server.calls[0].path).toBe('/api/visitors?range=90d')
  })

  it('the older page sends the previous page next_cursor, URL-encoded', async () => {
    const server = stubServer({ 'GET /api/visitors': jsonReply({ visitors: [], next_cursor: null }) })
    await fetchVisitors('14d', false, 'eyJ2IjoxfQ==')
    expect(server.calls[0].path).toBe('/api/visitors?range=14d&cursor=eyJ2IjoxfQ%3D%3D')
  })
})
