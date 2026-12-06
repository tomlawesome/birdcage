const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

/** "3 Sep": the day a passkey was added, in the viewer's own time. */
export function dayMonth(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : `${d.getDate()} ${MONTHS[d.getMonth()]}`
}

/** "just now", "5 min ago", "2 h ago", "3 days ago". */
export function ago(iso: string, now = Date.now()): string {
  const t = new Date(iso).getTime()
  if (Number.isNaN(t)) return ''
  const min = Math.max(0, Math.floor((now - t) / 60000))
  if (min < 1) return 'just now'
  if (min < 60) return `${min} min ago`
  const h = Math.floor(min / 60)
  if (h < 24) return `${h} h ago`
  const days = Math.floor(h / 24)
  return days === 1 ? '1 day ago' : `${days} days ago`
}

/** "just now" for a moment under a minute old (or a clock a little ahead), else "9 Sep": when a key was created. */
export function madeOn(iso: string, now = Date.now()): string {
  const t = new Date(iso).getTime()
  // A clock up to five minutes ahead still reads "just now"; a date further ahead is shown as it is.
  if (!Number.isNaN(t) && now - t < 60000 && t - now <= 300000) return 'just now'
  return dayMonth(iso)
}

/** "9 Sep 2026": a day with its year, for a date that may be far off. */
export function dayMonthYear(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : `${d.getDate()} ${MONTHS[d.getMonth()]} ${d.getFullYear()}`
}
