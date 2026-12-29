// #49 keep-for screen (TFK2, TFK3, TFK4, TFK5): what typing does to an open row, and what is refused.
// Written from the specification (K19-K24); the words are round 31's gen.py (ST31).
import { cleanup, fireEvent, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { jsonReply, problem, session, stubBrowser } from './door/testkit'
import { ADMIN_PW, FakeEventSource, giveProof, keepRoutes, HIST, PROT, RAISE, REFUSED, TODAY_NOW, daysField, goodBox, keepBody, keepScreen, openRow, pillText, putPath, refusalIn, rowOf, sentenceOf, smallOf, typeDays } from './App.keep.kit'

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

describe('TFK2: the pill says what will be removed', () => {
  it('alerts at 180: a lower number says so; a higher, the same, or for good is a plain `save`', async () => {
    const { region } = await keepScreen(keepBody())
    const r = () => rowOf(region, 'alerts')
    await openRow(region, 'alerts')
    expect(pillText(r())).toBe('save')
    typeDays(r(), '30')
    expect(pillText(r())).toBe('save — alerts older than 30 days go within the hour')
    typeDays(r(), '365')
    expect(pillText(r())).toBe('save')
    typeDays(r(), '180')
    expect(pillText(r())).toBe('save')
    typeDays(r(), '179')
    expect(pillText(r())).toBe('save — alerts older than 179 days go within the hour')
    fireEvent.click(goodBox(r()))
    expect(pillText(r())).toBe('save')
  })

  it('history from 365 to 90 says history, with `goes`', async () => {
    const { region } = await keepScreen(keepBody())
    await openRow(region, 'history')
    typeDays(rowOf(region, 'history'), '90')
    expect(pillText(rowOf(region, 'history'))).toBe('save — history older than 90 days goes within the hour')
  })

  it('sent mail lowered says the same form', async () => {
    const { region } = await keepScreen(keepBody())
    await openRow(region, 'mail')
    typeDays(rowOf(region, 'mail'), '10')
    expect(pillText(rowOf(region, 'mail'))).toBe('save — sent mail older than 10 days goes within the hour')
  })

  it('from for good, any number is a lowering; choosing for good again is not', async () => {
    const { region } = await keepScreen(keepBody({ alerts: { days: 0, source: 'saved' } }))
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '30')
    expect(pillText(rowOf(region, 'alerts'))).toBe('save — alerts older than 30 days go within the hour')
    typeDays(rowOf(region, 'alerts'), '')
    fireEvent.click(goodBox(rowOf(region, 'alerts')))
    expect(pillText(rowOf(region, 'alerts'))).toBe('save')
  })
})

describe('TFK3: raising and keeping for good say what follows (8a)', () => {
  it('raising alerts to 365 with a 20 GB limit adds both sentences', async () => {
    const { region } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '365')
    expect(smallOf(rowOf(region, 'alerts'))).toBe(`${PROT} ${RAISE} With the 20 GB limit, storage may fill before 365 days; then old alerts go early.`)
  })

  it('with no limit only the first', async () => {
    const { region } = await keepScreen(keepBody({ limit_bytes: 0 }))
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '365')
    expect(smallOf(rowOf(region, 'alerts'))).toBe(`${PROT} ${RAISE}`)
  })

  it('the limit is worded as the dashboard words sizes (a non-round one has a decimal)', async () => {
    const { region } = await keepScreen(keepBody({ limit_bytes: Math.round(7.5 * 2 ** 30) }))
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '365')
    expect(smallOf(rowOf(region, 'alerts'))).toContain('With the 7.5 GB limit, storage may fill before 365 days; then old alerts go early.')
  })

  it('history and sent mail get the first sentence only, whatever the limit', async () => {
    const { region } = await keepScreen(keepBody())
    await openRow(region, 'history')
    typeDays(rowOf(region, 'history'), '400')
    expect(smallOf(rowOf(region, 'history'))).toBe(`${HIST} ${RAISE}`)
    await openRow(region, 'mail')
    typeDays(rowOf(region, 'mail'), '60')
    expect(smallOf(rowOf(region, 'mail'))).toBe(RAISE)
  })

  it('lowering or the same value adds neither sentence', async () => {
    const { region } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '30')
    expect(smallOf(rowOf(region, 'alerts'))).toBe(PROT)
    typeDays(rowOf(region, 'alerts'), '180')
    expect(smallOf(rowOf(region, 'alerts'))).toBe(PROT)
  })

  it('keep for good with a limit: the sentence reads on, the field goes, both sentences', async () => {
    const { region } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    fireEvent.click(goodBox(rowOf(region, 'alerts')))
    const r = rowOf(region, 'alerts')
    expect(sentenceOf(r).startsWith('Alerts are kept for good.')).toBe(true)
    expect(daysField(r)).toBeNull()
    expect(goodBox(r).checked).toBe(true)
    expect(smallOf(r)).toBe(`${PROT} Alerts are no longer removed by age. The 20 GB limit still applies: when storage is full, old alerts go, one-touch visitors first.`)
  })

  it('keep for good with no limit: the first sentence only', async () => {
    const { region } = await keepScreen(keepBody({ limit_bytes: 0 }))
    await openRow(region, 'alerts')
    fireEvent.click(goodBox(rowOf(region, 'alerts')))
    expect(smallOf(rowOf(region, 'alerts'))).toBe(`${PROT} Alerts are no longer removed by age.`)
  })

  it('keep for good on sent mail and history', async () => {
    const { region } = await keepScreen(keepBody())
    await openRow(region, 'mail')
    fireEvent.click(goodBox(rowOf(region, 'mail')))
    expect(sentenceOf(rowOf(region, 'mail')).startsWith('Sent mail is kept for good.')).toBe(true)
    expect(smallOf(rowOf(region, 'mail'))).toBe('Sent mail is no longer removed by age.')
    await openRow(region, 'history')
    fireEvent.click(goodBox(rowOf(region, 'history')))
    expect(smallOf(rowOf(region, 'history'))).toBe(`${HIST} History is no longer removed by age.`)
  })

  it('unticking brings the field back with the value it last held', async () => {
    const { region } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '90')
    fireEvent.click(goodBox(rowOf(region, 'alerts')))
    expect(daysField(rowOf(region, 'alerts'))).toBeNull()
    fireEvent.click(goodBox(rowOf(region, 'alerts')))
    expect(daysField(rowOf(region, 'alerts'))!.value).toBe('90')
  })
})

describe('TFK4: a number the cage cannot use is refused where it is typed', () => {
  it.each([['empty', ''], ['zero', '0'], ['negative', '-3'], ['with a unit', '30d'], ['a fraction', '1.5'], ['over 366000', '400000']])('%s', async (_n, value) => {
    const { region, server } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), value)
    fireEvent.click(within(rowOf(region, 'alerts')).getByRole('button', { name: /^save/ }))
    const r = await vi.waitFor(() => {
      const row = rowOf(region, 'alerts')
      within(row).getByRole('alert')
      return row
    })
    expect(refusalIn(r)).toBe(REFUSED)
    expect(r.classList.contains('arm')).toBe(true)
    expect(daysField(r)!.value).toBe(value)
    expect(server.calls.filter((c) => c.method === 'PUT')).toHaveLength(0)
  })

  it('366000 and 1 are the ends of the range: accepted, sent', async () => {
    const { region, server } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '366000')
    fireEvent.click(within(rowOf(region, 'alerts')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(server.to('PUT', putPath('alerts'))).toHaveLength(1))
    expect(server.to('PUT', putPath('alerts'))[0].body).toEqual({ days: 366000, from: 180 })
  })

  it('1 is the other end of the range: accepted, sent', async () => {
    const { region, server } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '1')
    fireEvent.input(within(rowOf(region, 'alerts')).getByLabelText('Your password', { selector: 'input' }), { target: { value: ADMIN_PW } })
    fireEvent.input(within(rowOf(region, 'alerts')).getByLabelText('Authenticator code', { selector: 'input' }), { target: { value: '123456' } })
    fireEvent.click(within(rowOf(region, 'alerts')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(server.to('PUT', putPath('alerts'))).toHaveLength(1))
    expect(server.to('PUT', putPath('alerts'))[0].body).toEqual({ days: 1, from: 180, password: ADMIN_PW, code: '123456' })
  })

  it('the refusal clears when the text changes, and the row works again', async () => {
    const { region, server } = await keepScreen(keepBody())
    await openRow(region, 'history')
    typeDays(rowOf(region, 'history'), 'abc')
    fireEvent.click(within(rowOf(region, 'history')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => within(rowOf(region, 'history')).getByRole('alert'))
    typeDays(rowOf(region, 'history'), '400')
    fireEvent.click(within(rowOf(region, 'history')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(server.to('PUT', putPath('history'))).toHaveLength(1))
    expect(server.to('PUT', putPath('history'))[0].body).toEqual({ days: 400, from: 365 })
  })
})

// K24 is parked for the owner (question 12): drop this describe alone if the step-up on lowering is not wanted.
describe('TFK5 step-up: lowering asks for your password and second step', () => {
  it('typing a lower value shows the password and code fields; raising, the same value and for good hide them', async () => {
    const { region } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    const fields = () => ({ pw: within(rowOf(region, 'alerts')).queryByLabelText('Your password', { selector: 'input' }), code: within(rowOf(region, 'alerts')).queryByLabelText('Authenticator code', { selector: 'input' }) })
    expect(fields()).toEqual({ pw: null, code: null })
    typeDays(rowOf(region, 'alerts'), '30')
    expect(fields().pw).not.toBeNull()
    expect(fields().pw!.getAttribute('type')).toBe('password')
    expect(fields().code).not.toBeNull()
    typeDays(rowOf(region, 'alerts'), '365')
    expect(fields()).toEqual({ pw: null, code: null })
    typeDays(rowOf(region, 'alerts'), '30')
    expect(fields().pw).not.toBeNull()
    typeDays(rowOf(region, 'alerts'), '180')
    expect(fields()).toEqual({ pw: null, code: null })
    typeDays(rowOf(region, 'alerts'), '30')
    fireEvent.click(goodBox(rowOf(region, 'alerts')))
    expect(fields()).toEqual({ pw: null, code: null })
  })

  it('with no authenticator app and a passkey, the passkey is the second step: no code field', async () => {
    const { region } = await keepScreen(keepBody(), { over: { hasTOTP: false, passkeys: { count: 1, status: 'ready' } } })
    await openRow(region, 'history')
    typeDays(rowOf(region, 'history'), '90')
    const r = rowOf(region, 'history')
    expect(within(r).queryByLabelText('Your password', { selector: 'input' })).not.toBeNull()
    expect(within(r).queryByLabelText('Authenticator code', { selector: 'input' })).toBeNull()
  })

  it('lowering with the fields empty refuses locally, in People\'s words, and sends nothing', async () => {
    const { region, server } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '30')
    fireEvent.click(within(rowOf(region, 'alerts')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => within(rowOf(region, 'alerts')).getByRole('alert'))
    expect(refusalIn(rowOf(region, 'alerts'))).toBe('Enter your password.')
    fireEvent.input(within(rowOf(region, 'alerts')).getByLabelText('Your password', { selector: 'input' }), { target: { value: ADMIN_PW } })
    fireEvent.click(within(rowOf(region, 'alerts')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(refusalIn(rowOf(region, 'alerts'))).toBe('Enter the code from your app.'))
    expect(server.calls.filter((c) => c.method === 'PUT')).toHaveLength(0)
    expect(daysField(rowOf(region, 'alerts'))!.value).toBe('30')
  })

  it('filled, the request carries days, password and code, and nothing else', async () => {
    const { region, server } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '30')
    fireEvent.input(within(rowOf(region, 'alerts')).getByLabelText('Your password', { selector: 'input' }), { target: { value: ADMIN_PW } })
    fireEvent.input(within(rowOf(region, 'alerts')).getByLabelText('Authenticator code', { selector: 'input' }), { target: { value: '123456' } })
    fireEvent.click(within(rowOf(region, 'alerts')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(server.to('PUT', putPath('alerts'))).toHaveLength(1))
    const put = server.to('PUT', putPath('alerts'))[0]
    expect(put.body).toEqual({ days: 30, from: 180, password: ADMIN_PW, code: '123456' })
    expect(put.headers['x-requested-with']).toBe('birdcage')
  })

  it('raising sends days alone, with no proof', async () => {
    const { region, server } = await keepScreen(keepBody())
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '365')
    fireEvent.click(within(rowOf(region, 'alerts')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(server.to('PUT', putPath('alerts'))).toHaveLength(1))
    expect(server.to('PUT', putPath('alerts'))[0].body).toEqual({ days: 365, from: 180 })
  })

  it('a wrong password or code keeps the row open with the number typed and says the server\'s line', async () => {
    const { region } = await keepScreen(keepBody(), { routes: { ['PUT ' + putPath('alerts')]: problem('invalid-credentials', 401, 'incorrect password or code') } })
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '30')
    fireEvent.input(within(rowOf(region, 'alerts')).getByLabelText('Your password', { selector: 'input' }), { target: { value: 'wrong' } })
    fireEvent.input(within(rowOf(region, 'alerts')).getByLabelText('Authenticator code', { selector: 'input' }), { target: { value: '000000' } })
    fireEvent.click(within(rowOf(region, 'alerts')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(refusalIn(rowOf(region, 'alerts'))).toBe('Incorrect password or code.'))
    expect(rowOf(region, 'alerts').classList.contains('arm')).toBe(true)
    expect(daysField(rowOf(region, 'alerts'))!.value).toBe('30')
  })

  const lower = async (put: Response | (() => Response), over: Record<string, unknown> = {}, k = keepRoutes(keepBody())) => {
    const out = await keepScreen(k, { over, routes: { ['PUT ' + putPath('alerts')]: put } })
    await openRow(out.region, 'alerts')
    typeDays(rowOf(out.region, 'alerts'), '30')
    fireEvent.input(within(rowOf(out.region, 'alerts')).getByLabelText('Your password', { selector: 'input' }), { target: { value: 'wrong' } })
    fireEvent.input(within(rowOf(out.region, 'alerts')).getByLabelText('Authenticator code', { selector: 'input' }), { target: { value: '000000' } })
    fireEvent.click(within(rowOf(out.region, 'alerts')).getByRole('button', { name: /^save/ }))
    return out
  }

  // Spec point 3 (#235): the refusal is not an ended session.
  it('a 401 invalid-credentials: dashboard stays, number stays, fields emptied, session not read again', async () => {
    const { region, server } = await keepScreen(keepBody(), { routes: { ['PUT ' + putPath('alerts')]: () => problem('invalid-credentials', 401, 'incorrect password or code') } })
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '30')
    fireEvent.input(within(rowOf(region, 'alerts')).getByLabelText('Your password', { selector: 'input' }), { target: { value: 'wrong' } })
    fireEvent.input(within(rowOf(region, 'alerts')).getByLabelText('Authenticator code', { selector: 'input' }), { target: { value: '000000' } })
    const sessionReads = server.to('GET', '/api/auth/session').length
    fireEvent.click(within(rowOf(region, 'alerts')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(server.to('PUT', putPath('alerts'))).toHaveLength(1))
    await vi.waitFor(() => expect(refusalIn(rowOf(region, 'alerts'))).toBe('Incorrect password or code.'))
    await new Promise((r) => setTimeout(r, 50))
    expect(region.isConnected).toBe(true)
    expect(rowOf(region, 'alerts').classList.contains('arm')).toBe(true)
    expect(daysField(rowOf(region, 'alerts'))!.value).toBe('30')
    expect((within(rowOf(region, 'alerts')).getByLabelText('Your password', { selector: 'input' }) as HTMLInputElement).value).toBe('')
    expect((within(rowOf(region, 'alerts')).getByLabelText('Authenticator code', { selector: 'input' }) as HTMLInputElement).value).toBe('')
    expect(server.to('GET', '/api/auth/session')).toHaveLength(sessionReads)
  })

  // Spec points 4 and 7: a 403 with a detail is still shown as that detail; sign-in-required still signs out.
  it('a 403 with a detail is shown as that detail, row open', async () => {
    const { region } = await lower(problem('invalid-credentials', 403, 'incorrect password or code'))
    await vi.waitFor(() => expect(refusalIn(rowOf(region, 'alerts'))).toBe('Incorrect password or code.'))
    expect(rowOf(region, 'alerts').classList.contains('arm')).toBe(true)
    expect(daysField(rowOf(region, 'alerts'))!.value).toBe('30')
  })

  it('a 401 sign-in-required signs out: the session is read again and the keep section goes', async () => {
    let reads = 0
    const { region, server } = await keepScreen(keepBody(), {
      routes: {
        ['PUT ' + putPath('alerts')]: () => problem('sign-in-required', 401, 'sign in first'),
        'GET /api/auth/session': () => jsonReply(reads++ === 0 ? session({ authenticated: true, username: 'avery', role: 'admin', hasTOTP: true }) : session({ authenticated: false })),
      },
    })
    await openRow(region, 'alerts')
    typeDays(rowOf(region, 'alerts'), '30')
    giveProof(rowOf(region, 'alerts'))
    fireEvent.click(within(rowOf(region, 'alerts')).getByRole('button', { name: /^save/ }))
    await vi.waitFor(() => expect(server.to('GET', '/api/auth/session').length).toBeGreaterThan(1))
    await vi.waitFor(() => expect(region.isConnected).toBe(false))
  })

  // Spec points 5 and 6: 409 for an SSO-only admin.
  const SSO = 'a local password must be set first'
  it('a 409 conflict whose re-read shows the same number, not from the host: the server\'s detail as a sentence, row open', async () => {
    const { region } = await lower(problem('conflict', 409, SSO))
    await vi.waitFor(() => expect(refusalIn(rowOf(region, 'alerts'))).toBe('A local password must be set first.'))
    expect(rowOf(region, 'alerts').classList.contains('arm')).toBe(true)
    expect(daysField(rowOf(region, 'alerts'))!.value).toBe('30')
  })

  it('a 409 whose re-read shows another number keeps today\'s line', async () => {
    const k = keepRoutes(keepBody())
    const { region } = await lower(() => {
      k.cur.body = keepBody({ alerts: { days: 90, source: 'saved' } })
      return problem('conflict', 409, SSO)
    }, {}, k)
    await vi.waitFor(() => expect(refusalIn(rowOf(region, 'alerts'))).toBe('Not saved: this was changed meanwhile. It now reads 90 days.'))
    expect(rowOf(region, 'alerts').classList.contains('arm')).toBe(true)
  })

  it('a 409 whose re-read shows the host as source keeps today\'s state', async () => {
    const k = keepRoutes(keepBody())
    const { region } = await lower(() => {
      k.cur.body = keepBody({ alerts: { days: 180, source: 'host' } })
      return problem('conflict', 409, SSO)
    }, {}, k)
    await vi.waitFor(() => expect(rowOf(region, 'alerts').classList.contains('arm')).toBe(false))
    expect((rowOf(region, 'alerts').textContent ?? '').replace(/\s+/g, ' ')).toContain('Not saved: this is now set on the host.')
  })
})
