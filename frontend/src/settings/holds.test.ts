// #189 slice 2 (specification 4.1, tests 15 and 16): the three small functions the people row uses to say a hold.
// Names are the specification's: browserName, lockOf and clock in settings/holds.ts. Times are ISO strings and the
// local zone is UTC, as in the other tests that name a clock time.
import { describe, expect, it } from 'vitest'
import { browserName, clock, lockOf } from './holds'

const ua = {
  edgeWin: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36 Edg/120.0',
  operaWin: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36 OPR/106.0',
  firefoxWin: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:121.0) Gecko/20100101 Firefox/121.0',
  firefoxLinux: 'Mozilla/5.0 (X11; Linux x86_64; rv:121.0) Gecko/20100101 Firefox/121.0',
  firefoxMac: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:121.0) Gecko/20100101 Firefox/121.0',
  firefoxAndroid: 'Mozilla/5.0 (Android 14; Mobile; rv:121.0) Gecko/121.0 Firefox/121.0',
  chromeWin: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36',
  chromeMac: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36',
  chromeLinux: 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36',
  chromeOS: 'Mozilla/5.0 (X11; CrOS x86_64 14541) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36',
  chromeAndroid: 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Mobile Safari/537.36',
  safariMac: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.2 Safari/605.1.15',
  safariIphone: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.2 Mobile/15E148 Safari/604.1',
  safariIpad: 'Mozilla/5.0 (iPad; CPU OS 17_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.2 Mobile/15E148 Safari/604.1',
}

describe('browserName: "<Browser> on <System>" from the browser\'s own description', () => {
  it.each([
    ['Edge, not Chrome or Safari, though its string says both', ua.edgeWin, 'Edge on Windows'],
    ['Opera, not Chrome or Safari', ua.operaWin, 'Opera on Windows'],
    ['Firefox on Windows', ua.firefoxWin, 'Firefox on Windows'],
    ['Firefox on Linux', ua.firefoxLinux, 'Firefox on Linux'],
    ['Firefox on macOS', ua.firefoxMac, 'Firefox on macOS'],
    ['Firefox on Android', ua.firefoxAndroid, 'Firefox on Android'],
    ['Chrome on Windows, not Safari', ua.chromeWin, 'Chrome on Windows'],
    ['Chrome on macOS, not Safari', ua.chromeMac, 'Chrome on macOS'],
    ['Chrome on Linux', ua.chromeLinux, 'Chrome on Linux'],
    ['Chrome on ChromeOS, not Linux', ua.chromeOS, 'Chrome on ChromeOS'],
    ['Chrome on Android, not Linux and not Safari', ua.chromeAndroid, 'Chrome on Android'],
    ['Safari on macOS', ua.safariMac, 'Safari on macOS'],
    ['Safari on iPhone, not macOS, though its string says Mac OS X', ua.safariIphone, 'Safari on iPhone'],
    ['Safari on iPad, not macOS', ua.safariIpad, 'Safari on iPad'],
  ])('%s', (_what, s, want) => {
    expect(browserName(s)).toBe(want)
  })

  it('a part that is unknown is dropped, the other stays', () => {
    expect(browserName('Mozilla/5.0 (PlayStation 5) Gecko/20100101 Firefox/121.0')).toBe('Firefox')
    expect(browserName('InventedClient (Windows NT 10.0)')).toBe('Windows')
  })

  it.each([[''], ['   '], ['zzz nonsense 123'], ['curl/8.5.0']])('nothing known (%j) is "an unknown browser"', (s) => {
    expect(browserName(s)).toBe('an unknown browser')
  })

  it('no description at all is "an unknown browser"', () => {
    expect(browserName(undefined)).toBe('an unknown browser')
  })

  it.each([ua.firefoxWin, ua.chromeAndroid, ua.safariIphone, 'raw-marker-4411 Firefox/9.0', 'raw-marker-4411 zzz'])('the raw string is never returned, nor a piece of it: %s', (s) => {
    const name = browserName(s)
    expect(name).not.toContain('Mozilla')
    expect(name).not.toContain('raw-marker-4411')
    expect(name).not.toMatch(/\d/)
    expect(name).not.toContain('/')
  })
})

const NOW = '2026-09-05T22:04:31Z'

describe('lockOf: which hold an account is under right now', () => {
  it('disabled wins over locked', () => {
    expect(lockOf({ lockedUntil: '2026-09-05T22:19:00Z', disabledUntil: '2026-09-06T21:47:00Z' }, NOW)).toBe('disabled')
  })
  it('locked alone is locked, disabled alone is disabled', () => {
    expect(lockOf({ lockedUntil: '2026-09-05T22:19:00Z' }, NOW)).toBe('locked')
    expect(lockOf({ disabledUntil: '2026-09-06T21:47:00Z' }, NOW)).toBe('disabled')
  })
  it('a time already past counts as none', () => {
    expect(lockOf({ lockedUntil: '2026-09-05T22:04:00Z' }, NOW)).toBeNull()
    expect(lockOf({ disabledUntil: '2026-09-05T21:00:00Z' }, NOW)).toBeNull()
  })
  it('a past disabled time does not hide a lockout still running, and the other way round', () => {
    expect(lockOf({ lockedUntil: '2026-09-05T22:19:00Z', disabledUntil: '2026-09-05T21:00:00Z' }, NOW)).toBe('locked')
    expect(lockOf({ lockedUntil: '2026-09-05T22:00:00Z', disabledUntil: '2026-09-06T21:47:00Z' }, NOW)).toBe('disabled')
  })
  it('neither time given is none', () => {
    expect(lockOf({}, NOW)).toBeNull()
  })
})

describe('clock: HH:MM today, tomorrow HH:MM, otherwise D Mon HH:MM, in local time', () => {
  it('today', () => {
    expect(clock('2026-09-05T22:19:00Z', NOW)).toBe('22:19')
    expect(clock('2026-09-05T09:05:00Z', NOW)).toBe('09:05')
  })
  it('tomorrow', () => {
    expect(clock('2026-09-06T21:47:00Z', NOW)).toBe('tomorrow 21:47')
    expect(clock('2026-09-06T00:10:00Z', '2026-09-05T23:50:00Z')).toBe('tomorrow 00:10')
  })
  it('later: day without a leading zero, three-letter month', () => {
    expect(clock('2026-09-08T09:15:00Z', NOW)).toBe('8 Sep 09:15')
    expect(clock('2026-09-07T10:00:00Z', NOW)).toBe('7 Sep 10:00')
    expect(clock('2026-10-21T18:30:00Z', NOW)).toBe('21 Oct 18:30')
  })
})
