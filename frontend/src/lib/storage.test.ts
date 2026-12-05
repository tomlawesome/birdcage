// #49 slice 3c-1, TF3 (C18): the formats of the alert storage item and band, as pure functions.
// Module: ./storage. Exports: formatUsed, formatLimit, formatCount, formatSince, fillPercent, limitMark.
import { afterEach, describe, expect, it } from 'vitest'
import { fillPercent, formatCount, formatLimit, formatSince, formatUsed, limitMark } from './storage'

const GIB = 2 ** 30
const MIB = 2 ** 20

describe('sizes are 1,024-based', () => {
  it('a used figure from 1 GB has one decimal', () => {
    expect(formatUsed(GIB)).toBe('1.0 GB')
    expect(formatUsed(Math.round(17.2 * GIB))).toBe('17.2 GB')
    expect(formatUsed(18 * GIB)).toBe('18.0 GB')
    expect(formatUsed(Math.round(21.4 * GIB))).toBe('21.4 GB')
  })
  it('a limit is whole when exact, else one decimal', () => {
    expect(formatLimit(20 * GIB)).toBe('20 GB')
    expect(formatLimit(2 * GIB)).toBe('2 GB')
    expect(formatLimit(Math.round(1.5 * GIB))).toBe('1.5 GB')
  })
  it('under 1 GB it is whole MB, for used and limit alike', () => {
    expect(formatUsed(900 * MIB)).toBe('900 MB')
    expect(formatLimit(900 * MIB)).toBe('900 MB')
    expect(formatUsed(128 * MIB)).toBe('128 MB')
  })
})

describe('counts', () => {
  it.each([[41200, '41,200'], [312000, '312,000'], [7, '7'], [1, '1']])('%i reads %s', (n, text) => {
    expect(formatCount(n)).toBe(text)
  })
})

describe('percent and the limit mark', () => {
  it('P is floor(used*100/limit)', () => {
    expect(fillPercent(Math.ceil(17.2 * GIB), 20 * GIB)).toBe(86)
    expect(fillPercent(20 * GIB - 1, 20 * GIB)).toBe(99)
    expect(fillPercent(20 * GIB, 20 * GIB)).toBe(100)
    expect(fillPercent(Math.round(20.6 * GIB), 20 * GIB)).toBe(103)
  })
  it('the limit mark of a gauge over its limit is round(limit*100/used)', () => {
    expect(limitMark(Math.round(21.4 * GIB), 20 * GIB)).toBe(93)
    expect(limitMark(Math.round(2.1 * GIB), 2 * GIB)).toBe(95)
  })
})

describe('the since clock is UTC whatever the zone', () => {
  const zone = process.env.TZ
  afterEach(() => {
    process.env.TZ = zone
  })
  const NOW = '2026-12-05T20:00:00Z'
  it.each(['UTC', 'America/New_York', 'Pacific/Auckland'])('in %s: today is the clock, earlier is the weekday, day and month', (tz) => {
    process.env.TZ = tz
    expect(formatSince('2026-12-05T14:02:00Z', NOW)).toBe('14:02')
    expect(formatSince('2025-09-09T01:00:00Z', NOW)).toBe('Tue 9 Sep')
    expect(formatSince('2025-09-09T23:30:00Z', NOW)).toBe('Tue 9 Sep')
  })
  it('just before UTC midnight the day before is not today', () => {
    expect(formatSince('2026-12-04T23:59:00Z', NOW)).toBe('Fri 4 Dec')
  })
})
