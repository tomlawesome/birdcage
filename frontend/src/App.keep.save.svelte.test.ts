// #49 keep-for screen (TFK6, TFK7): what a save does, and what a failed one says.
// Written from the specification (K25, K26); the words are round 31's gen.py (ST31) and K26.
// Lowering saves fill the step-up fields when the row shows them (K24 is parked), so these hold either way.
import { cleanup, fireEvent, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { deferred, jsonReply, problem, stubBrowser } from './door/testkit'
import { FakeEventSource, HIST, KEEP_ROUTE, NOT_ANSWERED, NOW_ON_HOST, PROT, TODAY_NOW, daysField, giveProof, goodBox, keepBody, keepRoutes, keepScreen, openRow, push, putPath, refusalIn, rowOf, sentenceOf, smallOf, typeDays, type Kind } from './App.keep.kit'

beforeEach(() => {
  stubBrowser()
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(TODAY_NOW)
  localStorage.clear()
  location.hash = ''
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  onSignedOut(() => {})
  location.hash = ''
})

const GOOD_A = 'Nothing is removed by age. When storage is full, old alerts go, one-touch visitors first.'
const save = (region: HTMLElement, kind: Kind) => fireEvent.click(within(rowOf(region, kind)).getByRole('button', { name: /^save/ }))
async function saved(region: HTMLElement, server: { to: (m: string, p: string) => unknown[] }, kind: Kind, value: string) {
  await openRow(region, kind)
  typeDays(rowOf(region, kind), value)
  giveProof(rowOf(region, kind))
  save(region, kind)
  await vi.waitFor(() => expect(server.to('PUT', putPath(kind))).toHaveLength(1))
  await vi.waitFor(() => expect(rowOf(region, kind).classList.contains('arm')).toBe(false))
}

describe('TFK6: after a save the row closes with the new value and says what happens next', () => {
  it('a lowering: the new number, then the saved line in the small print', async () => {
    const { region, server } = await keepScreen(keepBody())
    await saved(region, server, 'alerts', '30')
    const r = rowOf(region, 'alerts')
    expect(sentenceOf(r)).toBe('Alerts are kept for 30 days.')
    expect(smallOf(r)).toBe(`${PROT} Saved. Alerts older than 30 days go within the hour.`)
    expect(r.querySelector('.sm b')!.textContent).toBe('Saved.')
    expect(server.to('PUT', putPath('alerts'))[0]).toMatchObject({ body: expect.objectContaining({ days: 30 }) })
  })

  it('the line goes at the next reading (a stream message), not on a timer', async () => {
    const { region, server } = await keepScreen(keepBody())
    await saved(region, server, 'alerts', '30')
    await vi.advanceTimersByTimeAsync(0)
    expect(smallOf(rowOf(region, 'alerts'))).toContain('Saved.')
    push(FakeEventSource)
    await vi.waitFor(() => expect(smallOf(rowOf(region, 'alerts'))).toBe(PROT))
    expect(sentenceOf(rowOf(region, 'alerts'))).toBe('Alerts are kept for 30 days.')
  })

  it('a raise: `Saved.` alone', async () => {
    const { region, server } = await keepScreen(keepBody())
    await saved(region, server, 'alerts', '365')
    expect(sentenceOf(rowOf(region, 'alerts'))).toBe('Alerts are kept for 365 days.')
    expect(smallOf(rowOf(region, 'alerts'))).toBe(`${PROT} Saved.`)
    expect(server.to('PUT', putPath('alerts'))[0]).toMatchObject({ body: { days: 365 } })
  })

  it('history lowered says `goes`; sent mail lowered says `Sent mail`', async () => {
    const { region, server } = await keepScreen(keepBody())
    await saved(region, server, 'history', '90')
    expect(smallOf(rowOf(region, 'history'))).toBe(`${HIST} Saved. History older than 90 days goes within the hour.`)
    await saved(region, server, 'mail', '10')
    expect(smallOf(rowOf(region, 'mail'))).toBe('Saved. Sent mail older than 10 days goes within the hour.')
  })

  it('keep for good: sends 0, the row reads on, `Saved.` alone', async () => {
    const { region, server } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    fireEvent.click(goodBox(rowOf(region, 'alerts')))
    save(region, 'alerts')
    await vi.waitFor(() => expect(server.to('PUT', putPath('alerts'))).toHaveLength(1))
    expect(server.to('PUT', putPath('alerts'))[0]).toMatchObject({ body: { days: 0 } })
    await vi.waitFor(() => expect(sentenceOf(rowOf(region, 'alerts'))).toBe('Alerts are kept for good.'))
    expect(rowOf(region, 'alerts').classList.contains('arm')).toBe(false)
    expect(smallOf(rowOf(region, 'alerts'))).toBe(`${GOOD_A} Saved.`)
  })

  it('only the saved row says Saved', async () => {
    const { region, server } = await keepScreen(keepBody())
    await saved(region, server, 'history', '90')
    expect(smallOf(rowOf(region, 'alerts'))).toBe(PROT)
    expect(smallOf(rowOf(region, 'mail'))).toBe('')
  })

  it('the row draws from the server\'s answer, not from what was typed', async () => {
    // the server keeps 45 (say, another admin saved at the same time)
    const k = keepRoutes(keepBody())
    k.routes['PUT ' + putPath('alerts')] = () => {
      k.cur.body = keepBody({ alerts: { days: 45, source: 'saved' } })
      return jsonReply(k.cur.body)
    }
    const { region, server } = await keepScreen(k)
    await saved(region, server, 'alerts', '30')
    await vi.waitFor(() => expect(sentenceOf(rowOf(region, 'alerts'))).toBe('Alerts are kept for 45 days.'))
  })
})

describe('TFK7: a save that did not happen says so and stays open', () => {
  const stay = async (routes: Record<string, any>, line: string) => {
    const { region, server } = await keepScreen(keepBody(), { routes })
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '365')
    const before = server.to('GET', KEEP_ROUTE).length
    save(region, 'alerts')
    await vi.waitFor(() => expect(refusalIn(rowOf(region, 'alerts'))).toBe(line))
    const r = rowOf(region, 'alerts')
    expect(r.classList.contains('arm')).toBe(true)
    expect(daysField(r)!.value).toBe('365')
    expect(smallOf(r)).not.toContain('Saved.')
    // and the section is read again
    await vi.waitFor(() => expect(server.to('GET', KEEP_ROUTE).length).toBeGreaterThan(before))
    expect(rowOf(region, 'alerts').classList.contains('arm')).toBe(true)
    expect(daysField(rowOf(region, 'alerts'))!.value).toBe('365')
  }

  it('a 500', async () => {
    await stay({ ['PUT ' + putPath('alerts')]: () => new Response('{"error":"internal error"}', { status: 500 }) }, NOT_ANSWERED)
  })
  it('the network failing', async () => {
    await stay({ ['PUT ' + putPath('alerts')]: () => Promise.reject(new TypeError('Failed to fetch')) }, NOT_ANSWERED)
  })
  it('a 409: this is now set on the host', async () => {
    await stay({ ['PUT ' + putPath('alerts')]: () => jsonReply({ error: 'set on the host' }, 409) }, NOW_ON_HOST)
  })
  it('a 409 problem document says the same words', async () => {
    await stay({ ['PUT ' + putPath('alerts')]: () => problem('conflict', 409, 'set on the host') }, NOW_ON_HOST)
  })

  it('a lowering that fails keeps the number typed too', async () => {
    const { region, server } = await keepScreen(keepBody(), { routes: { ['PUT ' + putPath('history')]: () => new Response('{"error":"internal error"}', { status: 500 }) } })
    await openRow(region, 'history')
    typeDays(rowOf(region, 'history'), '90')
    giveProof(rowOf(region, 'history'))
    save(region, 'history')
    await vi.waitFor(() => expect(refusalIn(rowOf(region, 'history'))).toBe(NOT_ANSWERED))
    expect(daysField(rowOf(region, 'history'))!.value).toBe('90')
    expect(server.to('PUT', putPath('history'))).toHaveLength(1)
  })
})

// #235 point 7: two quick saves. The form keeps a save in flight from being followed by another (`busy` guards submit
// and disables the pill), so an earlier answer can never arrive after a later save's. This shows it cannot start.
describe('#235: a second save cannot start while one is running', () => {
  it('alerts is saving; history\'s pill is disabled and sends nothing; the first answer is the state shown', async () => {
    const gate = deferred<Response>()
    const k = keepRoutes(keepBody(), { alerts: () => gate.promise })
    const { region, server } = await keepScreen(k)
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '365')
    save(region, 'alerts')
    await vi.waitFor(() => expect(server.to('PUT', putPath('alerts'))).toHaveLength(1))

    await openRow(region, 'history')
    typeDays(rowOf(region, 'history'), '400')
    const pill = within(rowOf(region, 'history')).getByRole('button', { name: /^save/ }) as HTMLButtonElement
    expect(pill.disabled).toBe(true)
    save(region, 'history')
    await vi.advanceTimersByTimeAsync(0)
    expect(server.to('PUT', putPath('history'))).toHaveLength(0)

    k.cur.body = keepBody({ alerts: { days: 365, source: 'saved' } })
    gate.resolve(jsonReply(k.cur.body))
    await vi.waitFor(() => expect(sentenceOf(rowOf(region, 'alerts'))).toBe('Alerts are kept for 365 days.'))
    expect(server.to('PUT', putPath('history'))).toHaveLength(0)
  })

  it('control: once the first answer is in, the second save goes out and both rows show the newest state', async () => {
    const k = keepRoutes(keepBody())
    const { region, server } = await keepScreen(k)
    await saved(region, server, 'alerts', '365')
    await openRow(region, 'history')
    typeDays(rowOf(region, 'history'), '400')
    save(region, 'history')
    await vi.waitFor(() => expect(server.to('PUT', putPath('history'))).toHaveLength(1))
    await vi.waitFor(() => expect(rowOf(region, 'history').classList.contains('arm')).toBe(false))
    expect(sentenceOf(rowOf(region, 'alerts'))).toBe('Alerts are kept for 365 days.')
    expect(sentenceOf(rowOf(region, 'history'))).toBe('History is kept for 400 days.')
  })
})

// #235 point 7 (second half): the re-read that follows a save may answer after a later save's answer; it must not
// put the older state back over it.
describe('#235: a late re-read does not replace a later save\'s answer', () => {
  function setup() {
    const rereads: ReturnType<typeof deferred<Response>>[] = []
    const putHistory = deferred<Response>()
    const k = keepRoutes(keepBody(), { history: () => putHistory.promise })
    let gets = 0
    k.routes['GET ' + KEEP_ROUTE] = () => {
      gets++
      if (gets === 1) return jsonReply(k.cur.body)
      const d = deferred<Response>()
      rereads.push(d)
      return d.promise
    }
    return { k, rereads, putHistory }
  }
  const older = () => keepBody({ alerts: { days: 365, source: 'saved' } })
  const newest = () => keepBody({ alerts: { days: 365, source: 'saved' }, history: { days: 400, source: 'saved' } })

  it('the first re-read answers with the older state after the second save was answered: the rows keep the second', async () => {
    const { k, rereads, putHistory } = setup()
    const { region, server } = await keepScreen(k)
    await saved(region, server, 'alerts', '365')
    await vi.waitFor(() => expect(rereads).toHaveLength(1))
    await openRow(region, 'history')
    typeDays(rowOf(region, 'history'), '400')
    save(region, 'history')
    await vi.waitFor(() => expect(server.to('PUT', putPath('history'))).toHaveLength(1))
    putHistory.resolve(jsonReply(newest()))
    rereads[0].resolve(jsonReply(older()))
    await vi.advanceTimersByTimeAsync(0)
    await vi.waitFor(() => expect(rowOf(region, 'history').classList.contains('arm')).toBe(false))
    expect(sentenceOf(rowOf(region, 'alerts'))).toBe('Alerts are kept for 365 days.')
    expect(sentenceOf(rowOf(region, 'history'))).toBe('History is kept for 400 days.')
  })

  it('control: a re-read with nothing newer in between is applied', async () => {
    const { k, rereads } = setup()
    const { region, server } = await keepScreen(k)
    await saved(region, server, 'alerts', '365')
    await vi.waitFor(() => expect(rereads).toHaveLength(1))
    rereads[0].resolve(jsonReply(keepBody({ alerts: { days: 200, source: 'saved' } })))
    await vi.waitFor(() => expect(sentenceOf(rowOf(region, 'alerts'))).toBe('Alerts are kept for 200 days.'))
  })
})
