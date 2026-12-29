// #221: the canary page loader asks for the canary as a path resource,
// /api/canaries/<id>, not /api/canary?id=<id>.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { fetchCanary } from './api'
import { jsonReply, stubServer } from '../door/testkit'

afterEach(() => vi.unstubAllGlobals())

describe('fetchCanary', () => {
  it('requests /api/canaries/<id> with the range as a query', async () => {
    const server = stubServer({ 'GET /api/canaries/canary-iot': jsonReply({ canary: {}, facts: {}, self_test_runs: [] }) })
    await fetchCanary('canary-iot', '24h')
    expect(server.keys()).toEqual(['GET /api/canaries/canary-iot'])
    expect(server.calls[0].path).toContain('range=24h')
    expect(server.calls[0].path).not.toContain('id=')
  })

  it('escapes the id as a path segment', async () => {
    const server = stubServer({ 'GET /api/canaries/a%20b%2Fc': jsonReply({ canary: {}, facts: {}, self_test_runs: [] }) })
    await fetchCanary('a b/c')
    expect(server.keys()).toEqual(['GET /api/canaries/a%20b%2Fc'])
  })
})
