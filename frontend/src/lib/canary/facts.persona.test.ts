// #141 slice 1 (ADR-0019): the THIS AGENT column names the persona. The
// builder's names: `facts.persona` on the page payload (GET /api/canary)
// and a row labelled "persona" whose value is that string.
import { describe, expect, it } from 'vitest'
import { sceneInput } from './fixtures'
import { factRows } from './facts'

const personaRow = (persona: string) => {
  const input = sceneInput('quiet')
  ;(input.page.facts as unknown as Record<string, unknown>).persona = persona
  return factRows(input).find((r) => r.label === 'persona')
}

describe('the persona fact', () => {
  it('a nas canary says nas', () => {
    expect(personaRow('nas')?.value).toBe('nas')
  })

  it('a server canary says server', () => {
    expect(personaRow('server')?.value).toBe('server')
  })
})

// #235 point 8: the persona row is for a honeypot only; a scanner (nightjar) has none, whatever the server sends.
describe('the persona row is only for a honeypot (#235)', () => {
  const rowsOf = (kind: 'honeypot' | 'scanner', persona: string) => {
    const input = sceneInput('quiet')
    input.page.facts.kind = kind
    ;(input.page.facts as unknown as Record<string, unknown>).persona = persona
    return factRows(input)
  }

  it('a scanner has no persona row, even when the server sends nas', () => {
    expect(rowsOf('scanner', 'nas').map((r) => r.label)).not.toContain('persona')
  })

  it('a scanner shows no persona row for server either, and keeps its kind row', () => {
    const rows = rowsOf('scanner', 'server')
    expect(rows.map((r) => r.label)).not.toContain('persona')
    expect(rows.find((r) => r.label === 'kind')?.value).toBe('scanner')
  })

  it('control: a honeypot keeps its persona row', () => {
    expect(rowsOf('honeypot', 'nas').find((r) => r.label === 'persona')?.value).toBe('nas')
  })
})
