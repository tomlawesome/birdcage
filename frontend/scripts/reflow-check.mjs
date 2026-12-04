#!/usr/bin/env node
// #168 slice S1 (ADR-0018), the real-geometry acceptance check: below
// 1600x1000 the page is a fluid column and the window scrolls. jsdom does
// no layout, so this drives Chromium against the dev fixture scenes
// (/?scene=..., dev server only) at 1280x800, 1280x900 and a few other
// sizes, and asserts, from measured boxes rather than by eye:
//   - no horizontal scrollbar, nothing wider than the window
//   - nothing clipped: html/body/#app do not clip, and the footer's
//     bottom is inside the scrollable height (the window can reach it)
//   - no overlap between tiles, history, events rows, legend and footer
//   - the canary page's THIS AGENT panel is fully visible after scrolling
//     to it, and does not overlap the history thread, legend or footer
//   - the band is drawn at its container's width and "now" is in view
//   - text keeps its size (hero and body font sizes equal the 1600 ones)
//   - tiles are two columns below 1600 wide and four at 1600
// Review fixes (#168): the 1600 canvas needs 1600x1000, so 1920x950 and
// 1600x900 reflow; at 1600x1000 and above nothing overlaps either (rows,
// legend, footer); raw lines opened on every row stay clear, capped at 20
// lines plus an "and N earlier in this range" line; the empty install, the
// "mail off" item, the range chips (also while loading) and a 12-canary
// rail are measured too. Those scenes answer from page.route stubs (the
// same /api shapes the dev fixtures have) so no app code is needed to draw
// a state no fixture scene has.
// Pixel fidelity at 1600x1000 stays with compare:band / compare:door.
//
// Usage: npm run check:reflow   (from frontend/). Exit 0 when every check
// passes, 1 otherwise, with each failure listed.
//
// Stays on chromium.launch() like the other compare scripts: it measures
// layout in the engine the design shots were drawn in; the cross-browser
// bar is e2e/browser.mjs's concern.
import { createServer } from 'vite'
import { chromium } from 'playwright'
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { homedir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const SIZES = [
  { width: 1280, height: 800 },
  { width: 1280, height: 900 },
  { width: 1366, height: 768 },
  { width: 1440, height: 900 },
]
const FLEET_SCENES = ['night', 'history', 'quiet']
const CANARY_SCENES = [
  ['canary-failed', 'canary-iot'],
  ['canary-night', 'canary-iot'],
]
const CANARY_SCENE_NAMES = [
  'canary-quiet', 'canary-failed', 'canary-silent', 'canary-night', 'canary-silent-maintenance',
  'canary-pending', 'canary-agent-out-of-date', 'canary-upgrade-in-progress',
]
const EPS = 1.5

const server = await createServer({ root, server: { port: 0 }, logLevel: 'error' })
await server.listen()
const base = `http://localhost:${server.httpServer.address().port}`
// This host's Playwright can want a Chromium build that is not installed
// while another revision is. Only when the expected binary is missing, fall
// back to the newest installed full Chromium; otherwise launch as usual.
function launchOptions() {
  if (existsSync(chromium.executablePath())) return {}
  const dir = process.env.PLAYWRIGHT_BROWSERS_PATH || join(homedir(), '.cache', 'ms-playwright')
  if (!existsSync(dir)) return {}
  const found = readdirSync(dir)
    .filter((d) => /^chromium-\d+$/.test(d))
    .sort((a, b) => Number(b.slice(9)) - Number(a.slice(9)))
    .map((d) => join(dir, d, 'chrome-linux64', 'chrome'))
    .find((p) => existsSync(p))
  return found ? { executablePath: found } : {}
}
const browser = await chromium.launch(launchOptions())
const failures = []
const fail = (ctx, msg) => failures.push(`${ctx}: ${msg}`)

// Runs in the page. Returns plain measurements; assertions stay out here.
function measure() {
  const rect = (el) => {
    const r = el.getBoundingClientRect()
    return { l: r.left + scrollX, t: r.top + scrollY, r: r.right + scrollX, b: r.bottom + scrollY }
  }
  const vis = (el) => {
    const r = el.getBoundingClientRect()
    return r.width > 0 && r.height > 0
  }
  const doc = document.documentElement
  const cs = (el) => getComputedStyle(el)
  const q = (sel) => [...document.querySelectorAll(sel)].filter(vis)
  const inHistory = (el) => !!el.closest('.history, [aria-label="State history"]')
  const facts = document.querySelector('.facts-col') ?? document.querySelector('.facts')?.parentElement ?? null
  const thread = document.querySelector('.thread-col') ?? document.querySelector('.thread')?.parentElement ?? null
  const svgs = q('main svg').map((s) => ({ ...rect(s), w: s.getBoundingClientRect().width }))
  const nowEl = [...document.querySelectorAll('svg text.now')].find(vis)
  return {
    innerWidth,
    innerHeight,
    scrollWidth: doc.scrollWidth,
    clientWidth: doc.clientWidth,
    scrollHeight: Math.max(doc.scrollHeight, document.body.scrollHeight),
    overflowHidden: ['html', 'body', '#app'].filter((s) => {
      const c = cs(document.querySelector(s))
      return /hidden|clip/.test(c.overflowX + c.overflowY)
    }),
    bodyFont: cs(document.body).fontSize,
    heroFont: document.querySelector('.hero') ? cs(document.querySelector('.hero')).fontSize : null,
    tiles: q('.tiles .tile').map(rect),
    history: q('.history').map(rect),
    rows: q('.row').filter((e) => !inHistory(e)).map(rect),
    legend: q('.legend').map(rect),
    footer: q('footer').map(rect),
    facts: facts && vis(facts) ? rect(facts) : null,
    thread: thread && vis(thread) ? rect(thread) : null,
    bandSvgs: svgs,
    now: nowEl ? rect(nowEl) : null,
  }
}

const hit = (a, b) => a.l < b.r - EPS && a.r > b.l + EPS && a.t < b.b - EPS && a.b > b.t + EPS

function checkCommon(ctx, m, vp) {
  if (m.scrollWidth > m.clientWidth + 1) fail(ctx, `horizontal scrollbar: scrollWidth ${m.scrollWidth} > ${m.clientWidth}`)
  if (m.overflowHidden.length) fail(ctx, `${m.overflowHidden.join(', ')} clip overflow`)
  if (m.footer.length === 0) fail(ctx, 'no footer found')
  for (const f of m.footer) {
    if (f.b > m.scrollHeight + 1) fail(ctx, `footer bottom ${f.b} is past the scrollable height ${m.scrollHeight}`)
    if (f.r > m.innerWidth + 1 || f.l < -1) fail(ctx, `footer is outside the window horizontally (${f.l}..${f.r})`)
  }
  for (const s of m.bandSvgs) {
    if (s.r > m.innerWidth + 1) fail(ctx, `an svg (the band) runs to ${Math.round(s.r)}, past the ${m.innerWidth} window`)
  }
  if (m.now) {
    if (m.now.r > m.innerWidth + 1 || m.now.l < 0) fail(ctx, `"now" is out of view horizontally (${m.now.l}..${m.now.r})`)
  } else fail(ctx, 'no "now" label drawn on the band')
  if (m.bodyFont !== '13.5px') fail(ctx, `body text size changed: ${m.bodyFont}`)
  if (m.heroFont && m.heroFont !== '26px') fail(ctx, `hero text size changed: ${m.heroFont}`)
  void vp
}

function noOverlap(ctx, named) {
  for (let i = 0; i < named.length; i++)
    for (let j = i + 1; j < named.length; j++)
      if (hit(named[i][1], named[j][1])) fail(ctx, `${named[i][0]} overlaps ${named[j][0]}`)
}

// ---- review-fix scenes (page.route stubs) ---------------------------------
const fixture = (name) => JSON.parse(readFileSync(join(root, 'src', 'dev', 'fixtures', `${name}.json`), 'utf8'))
const SESSION = {
  setupRequired: false, ssoAvailable: false, authenticated: true, hasLocalPassword: true, ssoConnected: false,
  mustChangePassword: false, mustEnrolSecondFactor: false, mustEnrolPasskey: false, hasTOTP: true, username: 'avery', role: 'admin',
}
const MAIL_OFF = { configured: false, last_sent_at: null, failing_since: null, last_error: null, pending: 0, suppressed: 0 }

function emptyData() {
  const now = '2026-08-10T09:12:04Z'
  return {
    canaries: { canaries: [] },
    visitors: { visitors: [], next_before: null },
    trace: { now, range: '14d', canaries: [], last_hit: null },
  }
}
// The night fleet with one address that hit 45 more times than the fixture shows.
const EXTRA_HITS = 45
function busyData() {
  const d = fixture('night')
  const ip = d.visitors.visitors[0].source_ip
  const iot = d.trace.canaries.find((c) => c.id === 'canary-iot')
  for (let i = 0; i < EXTRA_HITS; i++) {
    const at = new Date(Date.UTC(2026, 8, 12, 20, 0, 0) + i * 60000).toISOString().replace('.000Z', 'Z')
    iot.hits.push({ at, visitor: ip, kind: 'sweep', service: 'telnet', tried: `root / pw${i}`, client: '' })
  }
  const total = d.trace.canaries.reduce((n, c) => n + c.hits.filter((h) => h.visitor === ip).length, 0)
  return { data: d, total }
}
function twelveData() {
  const d = fixture('quiet')
  const base = d.canaries.canaries
  const tbase = d.trace.canaries
  const canaries = []
  const traces = []
  for (let i = 0; i < 12; i++) {
    const id = `canary-${base[i % 4].lane}-${i + 1}`
    canaries.push({ ...base[i % 4], id, name: id })
    traces.push({ ...tbase[i % 4], id })
  }
  return { ...d, canaries: { canaries }, trace: { ...d.trace, canaries: traces } }
}

/** Answers every /api read from `data`. With `hang`, the three data reads never answer (the loading state). */
async function stub(page, data, { hang = false } = {}) {
  await page.route('**/api/**', (route) => {
    const path = new URL(route.request().url()).pathname
    const ok = (body) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
    if (path === '/api/auth/session') return ok(SESSION)
    if (path === '/api/mail') return ok(MAIL_OFF)
    if (path === '/api/stream') return route.fulfill({ status: 204 })
    if (hang) return // never answered: nothing has loaded yet
    if (path.startsWith('/api/canaries')) return ok(data.canaries)
    if (path.startsWith('/api/visitors')) return ok(data.visitors)
    if (path.startsWith('/api/trace')) return ok(data.trace)
    if (path.startsWith('/api/history'))
      return ok(data.history ?? { range: '14d', since: data.trace.now, until: data.trace.now, periods: [], summary: [] })
    return route.fulfill({ status: 404, body: '{}' })
  })
}

/** Runs in the page: visible boxes (document coordinates) for each named selector. */
function boxesOf(spec) {
  const out = {}
  for (const [name, sel] of Object.entries(spec)) {
    out[name] = [...document.querySelectorAll(sel)]
      .filter((el) => {
        const r = el.getBoundingClientRect()
        return r.width > 0 && r.height > 0
      })
      .filter((el) => !(name === 'rows' && el.closest('.history, [aria-label="State history"]')))
      .filter((el) => name !== 'eventsHeading' || /^events/i.test(el.textContent.trim()))
      .map((el) => {
        const r = el.getBoundingClientRect()
        return { l: r.left + scrollX, t: r.top + scrollY, r: r.right + scrollX, b: r.bottom + scrollY, text: el.textContent.trim().slice(0, 40) }
      })
  }
  const doc = document.documentElement
  out.page = { w: innerWidth, h: innerHeight, sw: doc.scrollWidth, cw: doc.clientWidth, sh: Math.max(doc.scrollHeight, document.body.scrollHeight) }
  out.clip = ['html', 'body', '#app'].filter((s) => /hidden|clip/.test(getComputedStyle(document.querySelector(s)).overflowX + getComputedStyle(document.querySelector(s)).overflowY))
  return out
}
const labelled = (b, names) => names.flatMap((n) => (b[n] ?? []).map((r, i) => [`${n} ${i}`, r]))

function checkFlowBasics(ctx, b) {
  if (b.page.sw > b.page.cw + 1) fail(ctx, `horizontal scrollbar: scrollWidth ${b.page.sw} > ${b.page.cw}`)
  if (b.clip.length) fail(ctx, `${b.clip.join(', ')} clip overflow`)
  if (b.footer.length === 0) fail(ctx, 'no footer found')
  for (const f of b.footer) if (f.b > b.page.sh + 1) fail(ctx, `footer bottom ${Math.round(f.b)} is past the scrollable height ${b.page.sh}`)
}

const EVENT_SPEC = { rows: '.row', raw: '.raw', legend: '.legend', footer: 'footer' }

async function openScene(page, vp, data, opts) {
  await page.setViewportSize(vp)
  await stub(page, data, opts)
  await page.goto(`${base}/`, { waitUntil: 'domcontentloaded' })
}

async function ready(page, sel) {
  await page.waitForSelector(sel, { timeout: 8000 })
  await page.waitForTimeout(250)
}

/** The rail's first entry sits inside the first screen on arrival (page scrolled to the top). */
async function checkRailFirst(ctx, page) {
  await page.evaluate(() => scrollTo(0, 0))
  const r = await page.evaluate(() => {
    const a = document.querySelector('.deck a')
    if (!a) return null
    const b = a.getBoundingClientRect()
    return { t: b.top, b: b.bottom, l: b.left, r: b.right, h: innerHeight, w: innerWidth }
  })
  if (!r) fail(ctx, 'no rail')
  else if (r.t < -1 || r.b > r.h + 1 || r.l < -1 || r.r > r.w + 1)
    fail(ctx, `the rail's first entry is not on the first screen (${Math.round(r.t)}..${Math.round(r.b)} of ${r.h})`)
}

const EMPTY_QUIET = "Nothing yet. The cage has heard no heartbeat and no visitor; the first event here will be a canary's first heartbeat."

/** Round 2 item 3: the empty install as the mock-up draws it. */
async function checkEmptyDetails(ctx, page, checkGap) {
  const f = await page.evaluate(() => {
    const r = (el) => { const b = el.getBoundingClientRect(); return { t: b.top + scrollY, b: b.bottom + scrollY } }
    const lede = document.querySelector('.lede')
    const sub = document.querySelector('main .sub')
    const first = document.querySelector('.steps li')
    const bandEls = [...document.querySelectorAll('main svg line, main svg text')].filter((e) => e.getBoundingClientRect().width > 0 || e.getBoundingClientRect().height > 0)
    const note = [...document.querySelectorAll('main svg text')].find((e) => /the trace runs here/.test(e.textContent))
    const axis = document.querySelector('main svg text.ax')
    const chip = (el) => (el ? { bl: getComputedStyle(el).borderLeftWidth, bg: getComputedStyle(el).backgroundColor, disp: getComputedStyle(el).display } : null)
    const codes = [...document.querySelectorAll('.steps code')]
    const cmd = codes.find((c) => /birdcage settings set/.test(c.textContent))
    const find = (re) => codes.find((c) => re.test(c.textContent))
    const evHeading = [...document.querySelectorAll('main .grp')].find((e) => /^events/i.test(e.textContent.trim()))
    return {
      lede: lede && r(lede),
      sub: sub && r(sub),
      firstStep: first && r(first),
      bandTop: bandEls.length ? Math.min(...bandEls.map((e) => e.getBoundingClientRect().top + scrollY)) : null,
      bandBottom: bandEls.length ? Math.max(...bandEls.map((e) => e.getBoundingClientRect().bottom + scrollY)) : null,
      note: note && { style: getComputedStyle(note).fontStyle, family: getComputedStyle(note).fontFamily },
      axisFamily: axis && getComputedStyle(axis).fontFamily,
      cmd: chip(cmd),
      release: chip(find(/^release_address$/)),
      dockerRun: chip(find(/^docker run$/)),
      heading: evHeading ? evHeading.textContent.trim() : null,
      quiet: document.querySelector('.quiet-line')?.textContent.trim() ?? null,
      body: document.body.textContent,
    }
  })
  if (!f.lede || !f.sub || f.bandTop === null) return fail(ctx, 'lede, headline or band not found')
  if (f.lede.t < f.sub.b - 1) fail(ctx, 'the lede sits above the end of the headline')
  if (f.lede.b > f.bandTop + 1) fail(ctx, `the lede (to ${Math.round(f.lede.b)}) is not above the band (from ${Math.round(f.bandTop)})`)
  if (checkGap && f.firstStep) {
    const gap = f.firstStep.t - f.bandBottom
    if (gap > 120) fail(ctx, `${Math.round(gap)}px between the band's bottom and the first step, want under 120`)
  }
  if (!f.heading || !/^events · none yet$/i.test(f.heading)) fail(ctx, `events heading reads "${f.heading}", want "EVENTS · NONE YET"`)
  if (f.quiet !== EMPTY_QUIET) fail(ctx, `quiet line reads "${f.quiet}"`)
  if (/flat trace/i.test(f.body)) fail(ctx, '"A flat trace is the cage working" shows on an empty install')
  for (const [name, c] of [['release_address', f.release], ['docker run', f.dockerRun]]) {
    if (!c) fail(ctx, `no code chip for ${name}`)
    else if (!f.cmd || c.bl !== f.cmd.bl || c.bg !== f.cmd.bg || c.disp !== f.cmd.disp) fail(ctx, `${name} is not drawn as a code chip like the commands`)
  }
  if (!f.note) fail(ctx, 'no band note')
  else {
    if (f.note.style !== 'italic') fail(ctx, `band note is ${f.note.style}, want italic`)
    if (f.note.family === f.axisFamily) fail(ctx, "band note is set in the axis's mono, want the sans")
  }
}

async function checkChips(ctx, page) {
  const bad = await page.evaluate(() =>
    [...document.querySelectorAll('.ranges button')].map((btn) => {
      const r = btn.getBoundingClientRect()
      const el = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)
      return { label: btn.textContent.trim(), ok: !!el && (el === btn || btn.contains(el)), cover: el ? `${el.tagName}.${el.className}`.slice(0, 40) : 'nothing' }
    }),
  )
  if (bad.length === 0) fail(ctx, 'no range chips found')
  for (const c of bad) if (!c.ok) fail(ctx, `range chip "${c.label}" is covered by ${c.cover}`)
}

try {
  for (const vp of SIZES) {
    const page = await browser.newPage({ viewport: vp })
    const errors = []
    page.on('pageerror', (e) => errors.push(String(e)))

    for (const scene of FLEET_SCENES) {
      const ctx = `${scene} @${vp.width}x${vp.height}`
      await page.goto(`${base}/?scene=${scene}`, { waitUntil: 'networkidle' })
      await page.waitForSelector('.tiles .tile', { timeout: 8000 })
      await page.waitForTimeout(250)
      const m = await page.evaluate(measure)
      checkCommon(ctx, m, vp)
      const cols = new Set(m.tiles.map((t) => Math.round(t.l))).size
      if (cols !== 2 && m.tiles.length >= 3) fail(ctx, `tiles sit in ${cols} columns, want 2 below 1600 wide`)
      const named = [
        ...m.tiles.map((r, i) => [`tile ${i}`, r]),
        ...m.history.map((r, i) => [`history ${i}`, r]),
        ...m.rows.map((r, i) => [`event row ${i}`, r]),
        ...m.legend.map((r, i) => [`legend ${i}`, r]),
        ...m.footer.map((r, i) => [`footer ${i}`, r]),
      ]
      noOverlap(ctx, named)
      for (const t of m.tiles) if (t.r > m.innerWidth + 1) fail(ctx, 'a tile runs past the right edge')
      // The window can scroll to the very bottom and the footer is then fully on screen.
      await page.evaluate(() => scrollTo(0, document.documentElement.scrollHeight))
      const end = await page.evaluate(() => ({
        y: scrollY,
        fb: document.querySelector('footer')?.getBoundingClientRect().bottom ?? 0,
        h: innerHeight,
        sh: document.documentElement.scrollHeight,
      }))
      if (end.sh > end.h + 1 && end.y <= 0) fail(ctx, 'content is taller than the window but the window does not scroll')
      if (end.fb > end.h + 1) fail(ctx, `footer is below the window even scrolled to the end (${end.fb} > ${end.h})`)
    }

    for (const [scene, id] of CANARY_SCENES) {
      const ctx = `${scene} @${vp.width}x${vp.height}`
      await page.goto(`${base}/?scene=${scene}#/canaries/${id}`, { waitUntil: 'networkidle' })
      await page.waitForSelector('.facts', { timeout: 8000 })
      await page.waitForTimeout(250)
      const m = await page.evaluate(measure)
      checkCommon(ctx, m, vp)
      if (!m.facts) fail(ctx, 'THIS AGENT panel not found')
      else {
        if (m.facts.r > m.innerWidth + 1) fail(ctx, `THIS AGENT panel runs past the right edge (${Math.round(m.facts.r)} > ${m.innerWidth})`)
        const named = [
          ['this-agent panel', m.facts],
          ...(m.thread ? [['history thread', m.thread]] : []),
          ...m.legend.map((r, i) => [`legend ${i}`, r]),
          ...m.footer.map((r, i) => [`footer ${i}`, r]),
        ]
        noOverlap(ctx, named)
        // Scrolled to its top the panel is fully on screen, nothing above it hides it.
        await page.evaluate(() => {
          const el = document.querySelector('.facts-col') ?? document.querySelector('.facts').parentElement
          el.scrollIntoView({ block: 'start' })
        })
        const seen = await page.evaluate(() => {
          const el = document.querySelector('.facts-col') ?? document.querySelector('.facts').parentElement
          const r = el.getBoundingClientRect()
          return { t: r.top, b: r.bottom, h: innerHeight, sh: document.documentElement.scrollHeight, y: scrollY }
        })
        const fits = seen.b - seen.t <= seen.h + 1
        const atEnd = seen.y + seen.h >= seen.sh - 1
        if (fits && seen.b > seen.h + 1 && !atEnd) fail(ctx, 'THIS AGENT panel cannot be scrolled fully into view')
        if (seen.t < -1) fail(ctx, 'THIS AGENT panel starts above the page top')
      }
    }

    if (errors.length) fail(`@${vp.width}x${vp.height}`, `page errors: ${errors.join(' | ')}`)
    await page.close()
  }

  // The reference widths: text size at 1600 is the baseline the narrow runs match,
  // and the wide layout keeps its four tile columns.
  const wide = await browser.newPage({ viewport: { width: 1600, height: 1000 } })
  await wide.goto(`${base}/?scene=night`, { waitUntil: 'networkidle' })
  await wide.waitForSelector('.tiles .tile', { timeout: 8000 })
  const w = await wide.evaluate(measure)
  const wcols = new Set(w.tiles.map((t) => Math.round(t.l))).size
  if (wcols !== 4) fail('night @1600x1000', `tiles sit in ${wcols} columns, want 4`)
  if (w.scrollWidth > w.clientWidth + 1) fail('night @1600x1000', 'horizontal scrollbar')
  if (w.bodyFont !== '13.5px' || w.heroFont !== '26px') fail('night @1600x1000', `text sizes ${w.bodyFont}/${w.heroFont}`)
  // ---- #168 review fixes -------------------------------------------------
  // Round 2 item 1: canary pages at 1600x1000 and above overlap nothing.
  {
    const vp = { width: 1600, height: 1000 }
    const page = await browser.newPage({ viewport: vp })
    for (const scene of CANARY_SCENE_NAMES) {
      const ctx = `${scene} @${vp.width}x${vp.height}`
      await page.goto(`${base}/?scene=${scene}#/canaries/canary-iot`, { waitUntil: 'networkidle' })
      await page.waitForSelector('.facts', { timeout: 8000 })
      await page.waitForTimeout(250)
      const b = await page.evaluate(boxesOf, { ledger: '.ledger', thread: '.thread-col', facts: '.facts-col', scan: '.scan-col', legend: '.legend', footer: 'footer' })
      checkFlowBasics(ctx, b)
      noOverlap(ctx, labelled(b, ['ledger', 'thread', 'facts', 'scan', 'legend', 'footer']))
      // When no column reaches 884 (912 minus the 28px gap) the legend keeps its
      // drawn place, y=912, and the page does not scroll.
      const ends = ['ledger', 'thread', 'facts', 'scan'].flatMap((n) => b[n].map((r) => r.b))
      if (b.legend.length && ends.every((e) => e <= 884)) {
        if (Math.abs(b.legend[0].t - 912) > 2) fail(ctx, `legend sits at y=${Math.round(b.legend[0].t)}, drawn at 912`)
        if (b.page.sh > 1000) fail(ctx, `page is ${b.page.sh} tall, want at most 1000`)
      }
    }
    await page.close()
  }

  // 1 + 2: big windows. 1920x950 and 1600x900 reflow; 1600x1000 keeps the
  // canvas but nothing overlaps (footer after, not over, the events).
  for (const vp of [{ width: 1920, height: 950 }, { width: 1600, height: 900 }, { width: 1600, height: 1000 }]) {
    const page = await browser.newPage({ viewport: vp })
    for (const scene of FLEET_SCENES) {
      const ctx = `${scene} @${vp.width}x${vp.height}`
      await page.goto(`${base}/?scene=${scene}`, { waitUntil: 'networkidle' })
      await page.waitForSelector('.tiles .tile', { timeout: 8000 })
      await page.waitForTimeout(250)
      const b = await page.evaluate(boxesOf, EVENT_SPEC)
      checkFlowBasics(ctx, b)
      noOverlap(ctx, labelled(b, ['rows', 'legend', 'footer']))
    }
    await page.close()
  }

  // 2 + 3: raw lines opened on every visitor row.
  const busy = busyData()
  for (const vp of [{ width: 1600, height: 1000 }, { width: 1280, height: 800 }]) {
    for (const [name, data] of [['night', fixture('night')], ['night+45 hits', busy.data]]) {
      const ctx = `raw lines, ${name} @${vp.width}x${vp.height}`
      const page = await browser.newPage({ viewport: vp })
      await openScene(page, vp, data)
      await ready(page, '.row')
      const buttons = page.locator('button.pill[aria-expanded="false"]')
      for (let n = await buttons.count(); n > 0; n = await buttons.count()) await buttons.first().click()
      await page.waitForTimeout(150)
      const b = await page.evaluate(boxesOf, EVENT_SPEC)
      if (b.raw.length === 0) fail(ctx, 'no raw-lines block opened')
      checkFlowBasics(ctx, b)
      await checkRailFirst(ctx, page)
      noOverlap(ctx, labelled(b, ['rows', 'raw', 'legend', 'footer']))
      for (const [n, r] of labelled(b, ['rows', 'raw'])) if (r.t < -1) fail(ctx, `${n} moved above the top of the page (${Math.round(r.t)})`)
      const blocks = await page.evaluate(() => [...document.querySelectorAll('.raw')].map((el) => ({ lines: el.querySelectorAll('.l').length, text: el.textContent })))
      for (const [i, blk] of blocks.entries()) if (blk.lines > 20) fail(ctx, `raw block ${i} shows ${blk.lines} lines, want at most 20`)
      if (name !== 'night') {
        const want = busy.total - 20
        if (!blocks.some((blk) => blk.lines === 20 && new RegExp(`and ${want} earlier in this range`).test(blk.text)))
          fail(ctx, `no block with 20 lines and "and ${want} earlier in this range" (${busy.total} hits)`)
      }
      await page.close()
    }
  }

  // 4: the empty install, nothing enrolled.
  for (const vp of [{ width: 1280, height: 800 }, { width: 1280, height: 600 }]) {
    const ctx = `empty install @${vp.width}x${vp.height}`
    const page = await browser.newPage({ viewport: vp })
    await openScene(page, vp, emptyData())
    await ready(page, '.steps')
    const b = await page.evaluate(boxesOf, { intro: '.lede', steps: '.steps', eventsHeading: 'main .grp', quiet: '.quiet-line', legend: '.legend', footer: 'footer' })
    checkFlowBasics(ctx, b)
    if (b.intro.length === 0) fail(ctx, 'no intro found')
    noOverlap(ctx, labelled(b, ['intro', 'steps', 'eventsHeading', 'quiet', 'legend', 'footer']))
    await checkEmptyDetails(ctx, page, vp.width === 1280 && vp.height === 800)
    await page.close()
  }
  {
    const vp = { width: 1600, height: 1000 }
    const page = await browser.newPage({ viewport: vp })
    await openScene(page, vp, emptyData())
    await ready(page, '.steps')
    await checkEmptyDetails(`empty install @${vp.width}x${vp.height}`, page, false)
    await page.close()
  }

  // 5 + 7: "mail off" clear of the chips, and the chips clickable, loaded and loading.
  for (const vp of [{ width: 1280, height: 800 }, { width: 1600, height: 1000 }]) {
    for (const loading of [false, true]) {
      const ctx = `status strip, ${loading ? 'loading' : 'loaded'} @${vp.width}x${vp.height}`
      const page = await browser.newPage({ viewport: vp })
      await openScene(page, vp, fixture('night'), { hang: loading })
      await ready(page, '.ranges button')
      if (loading) await page.waitForSelector('.status .dim', { timeout: 8000 })
      await checkChips(ctx, page)
      if (!loading) {
        const mail = await page.evaluate(() => {
          const el = [...document.querySelectorAll('.status span')].find((s) => s.textContent.trim() === 'mail off')
          const r = (e) => { const b = e.getBoundingClientRect(); return { l: b.left, t: b.top, r: b.right, b: b.bottom } }
          return el ? { mail: r(el), chips: [...document.querySelectorAll('.ranges button')].map((c) => [c.textContent.trim(), r(c)]) } : null
        })
        if (!mail) fail(ctx, 'no "mail off" item in the strip')
        else for (const [label, c] of mail.chips) if (hit(mail.mail, c)) fail(ctx, `"mail off" overlaps the "${label}" chip`)
      }
      await page.close()
    }
  }

  // 8: twelve canaries, every rail entry reachable (the fixture signs an admin in, so SETTINGS ends the rail, #276).
  for (const vp of [{ width: 1600, height: 1000 }, { width: 1280, height: 800 }]) {
    const ctx = `12 canaries @${vp.width}x${vp.height}`
    const page = await browser.newPage({ viewport: vp })
    await openScene(page, vp, twelveData())
    await ready(page, '.deck a:nth-child(15)')
    const n = await page.locator('.deck a').count()
    await checkRailFirst(ctx, page)
    if (n !== 15) fail(ctx, `rail has ${n} entries, want 15 (the cage, 12 canaries, VISITORS and SETTINGS)`)
    for (let i = 0; i < n; i++) {
      const link = page.locator('.deck a').nth(i)
      await link.evaluate((el) => el.scrollIntoView({ block: 'center', inline: 'center' }))
      const seen = await link.evaluate((el) => {
        const r = el.getBoundingClientRect()
        const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)
        return { name: el.textContent.trim(), t: r.top, b: r.bottom, l: r.left, r: r.right, ok: !!at && (at === el || el.contains(at)), w: innerWidth, h: innerHeight }
      })
      if (seen.t < -1 || seen.b > seen.h + 1 || seen.l < -1 || seen.r > seen.w + 1)
        fail(ctx, `rail entry "${seen.name}" cannot be brought into view (${Math.round(seen.t)}..${Math.round(seen.b)} of ${seen.h})`)
      else if (!seen.ok) fail(ctx, `rail entry "${seen.name}" is covered by something else`)
    }
    await page.close()
  }
} finally {
  await browser.close()
  await server.close()
}

if (failures.length) {
  console.error(`reflow check: ${failures.length} failure(s)`)
  for (const f of failures) console.error(`  FAIL ${f}`)
  process.exit(1)
}
console.log('reflow check: all checks passed')
