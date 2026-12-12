// #49 keep-for screen (TFK1, TFK8): the rows at rest, and opening and closing them.
// Written from the specification; the words are round 31's gen.py (ST31) and round 25's KEEP / KEEP_FOOT.
import { cleanup, fireEvent, within } from '@testing-library/svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { onSignedOut } from './lib/api'
import { stubBrowser } from './door/testkit'
import { FOOT, FakeEventSource, HIST, PROT, TODAY_NOW, VAR, changeButton, daysField, keepBody, keepRows, keepScreen, openRow, putPath, rowOf, sentenceOf, smallOf, startsOf, type Kind } from './App.keep.kit'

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
const HOST = (k: Kind) => `Set on the host by ${VAR[k]}. Change it there.`

interface Case {
  name: string
  kind: Kind
  over: Record<string, unknown>
  sentence: string
  bold: string
  change: boolean
  small: string
  limit?: number
}
const cases: Case[] = [
  { name: 'alerts, default', kind: 'alerts', over: { days: 180, source: 'default' }, sentence: 'Alerts are kept for 180 days.', bold: '180 days', change: true, small: PROT },
  { name: 'alerts, saved', kind: 'alerts', over: { days: 30, source: 'saved' }, sentence: 'Alerts are kept for 30 days.', bold: '30 days', change: true, small: PROT },
  { name: 'alerts, host', kind: 'alerts', over: { days: 90, source: 'host' }, sentence: 'Alerts are kept for 90 days.', bold: '90 days', change: false, small: `${HOST('alerts')} ${PROT}` },
  { name: 'alerts, for good, with a limit', kind: 'alerts', over: { days: 0, source: 'saved' }, sentence: 'Alerts are kept for good.', bold: 'for good', change: true, small: GOOD_A },
  { name: 'alerts, for good, no limit', kind: 'alerts', over: { days: 0, source: 'saved' }, sentence: 'Alerts are kept for good.', bold: 'for good', change: true, small: 'Nothing is removed by age.', limit: 0 },
  { name: 'alerts, default, no limit', kind: 'alerts', over: { days: 180, source: 'default' }, sentence: 'Alerts are kept for 180 days.', bold: '180 days', change: true, small: PROT, limit: 0 },
  { name: 'mail, default', kind: 'mail', over: { days: 30, source: 'default' }, sentence: 'Sent mail is kept for 30 days.', bold: '30 days', change: true, small: '' },
  { name: 'mail, saved', kind: 'mail', over: { days: 10, source: 'saved' }, sentence: 'Sent mail is kept for 10 days.', bold: '10 days', change: true, small: '' },
  { name: 'mail, host', kind: 'mail', over: { days: 30, source: 'host' }, sentence: 'Sent mail is kept for 30 days.', bold: '30 days', change: false, small: HOST('mail') },
  { name: 'mail, for good', kind: 'mail', over: { days: 0, source: 'saved' }, sentence: 'Sent mail is kept for good.', bold: 'for good', change: true, small: 'Nothing is removed by age.' },
  { name: 'history, default', kind: 'history', over: { days: 365, source: 'default' }, sentence: 'History is kept for 365 days.', bold: '365 days', change: true, small: HIST },
  { name: 'history, saved', kind: 'history', over: { days: 90, source: 'saved' }, sentence: 'History is kept for 90 days.', bold: '90 days', change: true, small: HIST },
  { name: 'history, host', kind: 'history', over: { days: 365, source: 'host' }, sentence: 'History is kept for 365 days.', bold: '365 days', change: false, small: `${HOST('history')} ${HIST}` },
  { name: 'history, for good', kind: 'history', over: { days: 0, source: 'saved' }, sentence: 'History is kept for good.', bold: 'for good', change: true, small: 'Nothing is removed by age.' },
]

describe('TFK1: each row at rest says what is in force, and where it came from', () => {
  it.each(cases.map((c) => [c.name, c] as const))('%s', async (_n, c) => {
    const { region } = await keepScreen(keepBody({ [c.kind]: c.over, ...(c.limit !== undefined ? { limit_bytes: c.limit } : {}) }))
    const r = rowOf(region, c.kind)
    expect(sentenceOf(r)).toBe(c.sentence)
    expect(r.querySelector('.s b')!.textContent!.trim()).toBe(c.bold)
    expect(smallOf(r)).toBe(c.small)
    expect(changeButton(r) !== null).toBe(c.change)
    expect(r.classList.contains('arm')).toBe(false)
    expect(daysField(r)).toBeNull()
  })

  it('a host-set row draws the variable name in <code>', async () => {
    const { region } = await keepScreen(keepBody({ history: { source: 'host' } }))
    expect(rowOf(region, 'history').querySelector('.sm code')!.textContent).toBe(VAR.history)
  })

  it('the three periods come from one answer: the host one has no change, the others do', async () => {
    const { region } = await keepScreen(keepBody({ mail: { days: 14, source: 'host' }, history: { days: 0, source: 'saved' } }))
    expect(changeButton(rowOf(region, 'alerts'))).not.toBeNull()
    expect(changeButton(rowOf(region, 'mail'))).toBeNull()
    expect(changeButton(rowOf(region, 'history'))).not.toBeNull()
  })

  it('the section sits above People and Keys, rows in order (alerts, storage, sent mail, history), then the foot line', async () => {
    const { main, region } = await keepScreen(keepBody())
    const sections = Array.from(main.querySelectorAll('section[aria-label]')).map((s) => s.getAttribute('aria-label'))
    expect(sections.slice(0, 3)).toEqual(['keep for', 'people', 'keys'])
    expect(startsOf(region)).toEqual(['alerts', 'storage', 'mail', 'history'])
    expect(squashFoot(region)).toBe(FOOT)
    const foot = region.querySelector('.kfoot')!
    const last = keepRows(region).at(-1)!
    expect(last.compareDocumentPosition(foot) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('nothing is sent while the rows are only looked at', async () => {
    const { server } = await keepScreen(keepBody())
    expect(server.calls.filter((c) => c.method !== 'GET')).toHaveLength(0)
  })
})
const squashFoot = (region: HTMLElement) => (region.querySelector('.kfoot')?.textContent ?? '').replace(/\s+/g, ' ').trim()

describe('TFK8: one row open at a time; Escape and cancel close it unsaved', () => {
  it('change opens the row: amber mark, a text field holding the days, `keep for good`, cancel and the pill', async () => {
    const { region } = await keepScreen(keepBody())
    const r = await openRow(region, 'alerts')
    expect(r.classList.contains('arm')).toBe(true)
    const f = daysField(r)!
    expect(f.getAttribute('inputmode')).toBe('numeric')
    expect(f.value).toBe('180')
    expect(document.activeElement).toBe(f)
    expect(within(r).getByRole('checkbox', { name: 'keep for good' })).toBeTruthy()
    expect(within(r).getByRole('button', { name: 'cancel' })).toBeTruthy()
    expect(within(r).getByRole('button', { name: /^save/ })).toBeTruthy()
    expect(changeButton(r)).toBeNull()
  })

  it('a row kept for good opens with an empty field', async () => {
    const { region } = await keepScreen(keepBody({ alerts: { days: 0, source: 'saved' } }))
    const r = await openRow(region, 'alerts')
    expect(daysField(r)!.value).toBe('')
  })

  it('opening a second row closes the first unsaved', async () => {
    const { region, server } = await keepScreen(keepBody())
    const a = await openRow(region, 'alerts')
    fireEvent.input(daysField(a)!, { target: { value: '30' } })
    const h = await openRow(region, 'history')
    expect(h.classList.contains('arm')).toBe(true)
    const again = rowOf(region, 'alerts')
    expect(again.classList.contains('arm')).toBe(false)
    expect(sentenceOf(again)).toBe('Alerts are kept for 180 days.')
    expect(keepRows(region).filter((r) => r.classList.contains('arm'))).toHaveLength(1)
    expect(server.calls.filter((c) => c.method === 'PUT')).toHaveLength(0)
    // and the first row, opened again, holds the saved value, not what was typed
    const a2 = await openRow(region, 'alerts')
    expect(daysField(a2)!.value).toBe('180')
  })

  it('Escape in the field closes the row unsaved', async () => {
    const { region, server } = await keepScreen(keepBody())
    const r = await openRow(region, 'alerts')
    fireEvent.input(daysField(r)!, { target: { value: '30' } })
    fireEvent.keyDown(daysField(r)!, { key: 'Escape' })
    await vi.waitFor(() => expect(rowOf(region, 'alerts').classList.contains('arm')).toBe(false))
    expect(sentenceOf(rowOf(region, 'alerts'))).toBe('Alerts are kept for 180 days.')
    expect(server.to('PUT', putPath('alerts'))).toHaveLength(0)
  })

  it('cancel closes the row unsaved', async () => {
    const { region, server } = await keepScreen(keepBody())
    const r = await openRow(region, 'history')
    fireEvent.input(daysField(r)!, { target: { value: '90' } })
    fireEvent.click(within(r).getByRole('button', { name: 'cancel' }))
    await vi.waitFor(() => expect(rowOf(region, 'history').classList.contains('arm')).toBe(false))
    expect(sentenceOf(rowOf(region, 'history'))).toBe('History is kept for 365 days.')
    expect(server.to('PUT', putPath('history'))).toHaveLength(0)
  })
})
