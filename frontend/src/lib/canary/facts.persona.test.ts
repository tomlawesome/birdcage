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
