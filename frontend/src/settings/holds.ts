// #189: how the people rows and the notice say a locked, disabled or held account (round 33's words).

/** How many accounts are under each hold. */
export interface HoldCounts {
  locked: number
  disabled: number
  held: number
}

const BROWSERS: [RegExp, string][] = [
  [/\bEdg(e|A|iOS)?\//, 'Edge'],
  [/\b(OPR|Opera)\b/, 'Opera'],
  [/\b(Firefox|FxiOS)\//, 'Firefox'],
  [/\b(Chrome|CriOS)\//, 'Chrome'],
  [/\bSafari\//, 'Safari'],
]
const SYSTEMS: [RegExp, string][] = [
  [/\biPhone\b/, 'iPhone'],
  [/\biPad\b/, 'iPad'],
  [/\bAndroid\b/, 'Android'],
  [/\bWindows\b/, 'Windows'],
  [/\bCrOS\b/, 'ChromeOS'],
  [/\b(Macintosh|Mac OS X)\b/, 'macOS'],
  [/\bLinux\b/, 'Linux'],
]

/** "Firefox on Windows", from the browser's own description. Only names from the two lists above are ever
 * returned, never a piece of the description; a part that is not known is dropped. */
export function browserName(ua?: string): string {
  const find = (list: [RegExp, string][]) => list.find(([re]) => re.test(ua ?? ''))?.[1]
  return [find(BROWSERS), find(SYSTEMS)].filter(Boolean).join(' on ') || 'an unknown browser'
}

/** Whether an ISO time is still to come; a missing or unreadable one is not. */
export const ahead = (time: string | undefined, now: string) => time !== undefined && Date.parse(time) > Date.parse(now)

/** The hold that keeps an account out right now: disabled wins over locked, a time already past counts as none. */
export function lockOf(p: { lockedUntil?: string; disabledUntil?: string }, now: string): 'disabled' | 'locked' | null {
  if (ahead(p.disabledUntil, now)) return 'disabled'
  return ahead(p.lockedUntil, now) ? 'locked' : null
}

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

/** A time in the viewer's own zone: `22:19` today, `tomorrow 21:47`, otherwise `8 Sep 09:15`. */
export function clock(time: string, now: string): string {
  const t = new Date(time)
  const n = new Date(now)
  const two = (x: number) => String(x).padStart(2, '0')
  const at = `${two(t.getHours())}:${two(t.getMinutes())}`
  const same = (d: Date) => d.toDateString() === t.toDateString()
  if (same(n)) return at
  if (same(new Date(n.getFullYear(), n.getMonth(), n.getDate() + 1))) return `tomorrow ${at}`
  return `${t.getDate()} ${MONTHS[t.getMonth()]} ${at}`
}

/** `, from Portugal` for a country code the server looked up, '' for none or one that is not a code. */
export function fromCountry(code?: string): string {
  if (!code || !/^[A-Z]{2}$/.test(code)) return ''
  return `, from ${new Intl.DisplayNames(['en'], { type: 'region' }).of(code) ?? code}`
}
