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
const EPS = 1.5

const server = await createServer({ root, server: { port: 0 }, logLevel: 'error' })
await server.listen()
const base = `http://localhost:${server.httpServer.address().port}`
const browser = await chromium.launch()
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
