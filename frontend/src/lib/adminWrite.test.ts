// #235: what the operator reads when an admin write fails. The server's own
// detail is never shown; the page maps kinds to its own sentences.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, sendJSON } from './api'
import { writeErrorText, type AdminWrite } from './adminWrite'

afterEach(() => {
  vi.unstubAllGlobals()
})

const PROBLEM_BASE = '/docs/api/errors.md#'
const KINDS: AdminWrite[] = ['selftest', 'maintenance-set', 'maintenance-end']

describe('writeErrorText, 403', () => {
  it('admin-writes-off', () => {
    expect(writeErrorText('selftest', new ApiError('x', 403, 'admin-writes-off', 'server words'))).toBe(
      'Changes are off on this server until BIRDCAGE_PUBLIC_URL is set.',
    )
  })
  it('wrong-address with a public_url', () => {
    const err = new ApiError('x', 403, 'wrong-address', 'server words', { public_url: 'https://birdcage.example.net' })
    expect(writeErrorText('maintenance-set', err)).toBe(
      'Changes only work at https://birdcage.example.net. Open birdcage there and try again.',
    )
  })
  it.each([[{}], [{ public_url: '' }], [{ public_url: 5 }]])('wrong-address without a usable public_url %j', (extra) => {
    expect(writeErrorText('selftest', new ApiError('x', 403, 'wrong-address', '', extra as Record<string, unknown>))).toBe(
      'Changes only work at the address set in BIRDCAGE_PUBLIC_URL.',
    )
  })
  it('any other 403', () => {
    expect(writeErrorText('selftest', new ApiError('x', 403, 'forbidden', ''))).toBe('Not allowed with this account.')
    expect(writeErrorText('selftest', new ApiError('x', 403))).toBe('Not allowed with this account.')
  })
})

describe('writeErrorText, 409', () => {
  it('selftest-not-ready', () => {
    expect(writeErrorText('selftest', new ApiError('x', 409, 'selftest-not-ready', 'server words'))).toBe(
      'This canary has not been heard from yet, so there is nothing to test.',
    )
  })
  it('selftest-no-ports', () => {
    expect(writeErrorText('selftest', new ApiError('x', 409, 'selftest-no-ports', 'server words'))).toBe(
      'This canary has no ports to test.',
    )
  })
  it('any other 409, without "Try again."', () => {
    const want: Record<AdminWrite, string> = {
      selftest: 'Could not queue the self-test.',
      'maintenance-set': 'Could not set maintenance.',
      'maintenance-end': 'Could not end maintenance.',
    }
    for (const k of KINDS) expect(writeErrorText(k, new ApiError('x', 409, 'conflict', ''))).toBe(want[k])
  })
})

describe('writeErrorText, other failures', () => {
  it('keep "Try again."', () => {
    const want: Record<AdminWrite, string> = {
      selftest: 'Could not queue the self-test. Try again.',
      'maintenance-set': 'Could not set maintenance. Try again.',
      'maintenance-end': 'Could not end maintenance. Try again.',
    }
    for (const k of KINDS) {
      expect(writeErrorText(k, new ApiError('x', 500, 'internal-error', ''))).toBe(want[k])
      expect(writeErrorText(k, new Error('network'))).toBe(want[k])
    }
  })
})

describe('ApiError.extra', () => {
  it('defaults to empty', () => {
    expect(new ApiError('x', 500).extra).toEqual({})
  })
  it('sendJSON fills it with the members beyond type, title, status, detail and instance', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(
          JSON.stringify({
            type: PROBLEM_BASE + 'wrong-address',
            title: 'Forbidden',
            status: 403,
            detail: 'd',
            instance: '/i',
            public_url: 'https://birdcage.example.net',
          }),
          { status: 403, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )
    const err = (await sendJSON('POST', '/api/admin/canaries/x/self-test').catch((e: ApiError) => e)) as ApiError
    expect(err.kind).toBe('wrong-address')
    expect(err.extra).toEqual({ public_url: 'https://birdcage.example.net' })
  })
  it('is empty for a plain problem and for a body that is not JSON', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('nope', { status: 500 })))
    const err = (await sendJSON('POST', '/api/x').catch((e: ApiError) => e)) as ApiError
    expect(err.extra).toEqual({})
  })
})
