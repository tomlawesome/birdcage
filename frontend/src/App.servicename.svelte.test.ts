// #279, S-F1: a canary-supplied service name with pattern characters must not
// leave the cage page stuck on "listening for the cage…".
import { cleanup, render, screen, waitFor } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from './App.svelte'
import type { Visitor } from './lib/types'
import { squash, stubApi } from './visitorsKit'

beforeEach(() => vi.stubGlobal('EventSource', undefined))
afterEach(() => {
  cleanup()
  location.hash = ''
  vi.unstubAllGlobals()
})

describe('S-F1: the cage page with a service named "("', () => {
  it('draws the visitor line instead of staying on "listening for the cage"', async () => {
    const touch = {
      source_ip: '203.0.113.9',
      kind: 'touch',
      first_at: '2026-09-12T22:03:28Z',
      last_at: '2026-09-12T22:04:29Z',
      hits: 1,
      canaries: [{ id: 'canary-lan', hits: 1 }],
      services: ['('],
      tried: [],
      clients: [],
      latest_client: '',
      still_arriving: false,
    } as Visitor
    stubApi({ visitors: [touch], next_before: null })
    location.hash = '#/'
    render(App)
    const main = await screen.findByRole('main', { name: 'the cage' })
    await waitFor(() => expect(squash(main.textContent)).toContain('203.0.113.9 touched canary-lan, once.'))
    expect(squash(main.textContent)).not.toContain('listening for the cage')
  })
})
