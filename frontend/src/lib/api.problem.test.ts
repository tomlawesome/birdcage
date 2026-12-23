// Issue #217: getJSON and sendJSON share one parser that reads a problem
// body's `detail`, falling back to the legacy `{error}` text.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, getJSON, sendJSON } from './api'
import { jsonReply, problem, stubServer } from '../door/testkit'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('a problem+json failure surfaces its detail', () => {
  it('getJSON 400', async () => {
    stubServer({ 'GET /api/alerts': problem('bad-request', 400, 'limit must be an integer') })
    const err = await getJSON('/api/alerts').catch((e: ApiError) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(400)
    expect(err.kind).toBe('bad-request')
    expect(err.detail).toBe('limit must be an integer')
  })

  it('sendJSON 400', async () => {
    stubServer({ 'POST /api/canaries/x': problem('bad-request', 400, 'until must be in the future') })
    const err = await sendJSON('POST', '/api/canaries/x', {}).catch((e: ApiError) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(400)
    expect(err.kind).toBe('bad-request')
    expect(err.detail).toBe('until must be in the future')
  })

  it('both fall back to {error} when the body has no detail', async () => {
    stubServer({
      'GET /api/alerts': jsonReply({ error: 'limit must be an integer' }, 400),
      'POST /api/canaries/x': jsonReply({ error: 'until must be in the future' }, 400),
    })
    const g = await getJSON('/api/alerts').catch((e: ApiError) => e)
    const s = await sendJSON('POST', '/api/canaries/x', {}).catch((e: ApiError) => e)
    expect(g.detail).toBe('limit must be an integer')
    expect(s.detail).toBe('until must be in the future')
  })
})
