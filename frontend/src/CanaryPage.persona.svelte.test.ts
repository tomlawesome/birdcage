// #141 slice 1 (ADR-0019): the canary page's THIS AGENT panel shows the
// persona as a "persona" row, value nas or server (page.facts.persona).
import { render } from '@testing-library/svelte'
import { describe, expect, it } from 'vitest'
import CanaryPage from './CanaryPage.svelte'
import { sceneInput } from './lib/canary/fixtures'

function personaCell(persona: string): string | undefined {
  const input = sceneInput('quiet')
  ;(input.page.facts as unknown as Record<string, unknown>).persona = persona
  const { container } = render(CanaryPage, {
    page: input.page,
    trace: input.trace,
    visitors: input.visitors,
    history: input.history,
    runs: null,
    range: '14d',
  })
  const cells = [...container.querySelectorAll('.facts span')]
  const label = cells.find((c) => c.textContent === 'persona')
  return label?.nextElementSibling?.textContent ?? undefined
}

describe('THIS AGENT names the persona', () => {
  it.each(['nas', 'server'])('shows %s', (persona) => {
    expect(personaCell(persona)).toBe(persona)
  })
})
