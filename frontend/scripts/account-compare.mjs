#!/usr/bin/env node
// #276 (ADR-0021): the pixel gate for the account sheets -- the built
// change-password sheet against the round-25 mock-up
// (docs/design/concepts/round-25/direction-ax-menu-and-sheets.html, scene
// #ax-password: the sheet after a refused try). Like door-compare.mjs, both
// sides are rendered here in the same browser, 1600x1000 @2x, reduced
// motion, so no reference file is kept: the mock-up itself is the
// reference. The build is a real Vite dev server in fixture mode
// (?scene=ax-password, avery (admin) signed in); the sheet is opened by
// the menu and refused by the server's own blocked-password answer, which
// is intercepted here. Scene #ax-menu joins when the menu has all its items.
//
// Only the sheet is compared (its box): the dashboard
// behind it is the mock-up's own drawing, which the built page is not
// meant to equal, and the dim covers it.
//
// Exits non-zero above 0.1% differing pixels, or on a page error.
import { createServer } from 'vite'
import { chromium } from 'playwright'
import { PNG } from 'pngjs'
import pixelmatch from 'pixelmatch'
import { mkdirSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..')
const mock = pathToFileURL(join(root, '..', 'docs', 'design', 'concepts', 'round-25', 'direction-ax-menu-and-sheets.html')).href
const outDir = join(root, '.account-compare')
mkdirSync(outDir, { recursive: true })

const VIEWPORT = { width: 1600, height: 1000 }
const SCALE = 2
const THRESHOLD_PCT = 0.1
const BLOCKED = 'that password is on a list of common or breached passwords -- choose a different one'

const server = await createServer({ root, server: { port: 0 } })
await server.listen()
const baseUrl = `http://localhost:${server.httpServer.address().port}`

const browser = await chromium.launch()
const errors = []
const newPage = async () => {
  const page = await browser.newPage({ viewport: VIEWPORT, deviceScaleFactor: SCALE, reducedMotion: 'reduce' })
  page.on('pageerror', (e) => errors.push(String(e)))
  return page
}

let pct = 100
try {
  // The sheet's box, cut out of a whole-window shot on device pixels: the
  // mock-up and the build centre the sheet half a CSS pixel apart (one device
  // pixel), so each is cut at its own rounded box, not at a shared clip.
  const cut = async (page, loc) => {
    const b = await loc.boundingBox()
    const shot = PNG.sync.read(await page.screenshot())
    const x0 = Math.floor(b.x * SCALE)
    const y0 = Math.floor(b.y * SCALE)
    const out = new PNG({ width: Math.round(b.width * SCALE), height: Math.round(b.height * SCALE) })
    PNG.bitblt(shot, out, x0, y0, out.width, out.height, 0, 0)
    return out
  }
  const drawn = await newPage()
  await drawn.goto(`${mock}#ax-password`, { waitUntil: 'load' })
  // The anchor scrolls the scene to a fractional offset; put its top on a whole
  // pixel, as the build's window is, so both centre the sheet on the same pixel.
  await drawn.evaluate(() => {
    const y = document.querySelector('#ax-password').getBoundingClientRect().top
    window.scrollBy(0, y - Math.round(y))
  })
  const reference = await cut(drawn, drawn.locator('#ax-password .sheet'))
  // The scene is the window the sheet is centred in. The mock-up's sheet sits
  // half a CSS pixel above the middle of its 1000 px scene, so the build's
  // window is one pixel shorter: the same centre, to the device pixel.
  const scene = await drawn.locator('#ax-password').boundingBox()
  const built = await newPage()
  await built.setViewportSize({ width: VIEWPORT.width, height: Math.round(scene.height) - 1 })
  await built.route('**/api/auth/password', (route) =>
    route.fulfill({
      status: 400,
      contentType: 'application/problem+json',
      body: JSON.stringify({ type: 'https://example.invalid/problems#invalid-request', title: 'Bad request', status: 400, detail: BLOCKED }),
    }),
  )
  await built.goto(`${baseUrl}/?scene=ax-password`, { waitUntil: 'networkidle' })
  await built.getByRole('button', { name: 'avery (admin)' }).click()
  await built.getByRole('menuitem', { name: 'Change password' }).click()
  const sheet = built.getByRole('dialog', { name: 'Change your password' })
  await sheet.getByLabel('Current password').fill('x'.repeat(12))
  await sheet.getByLabel('New password', { exact: true }).fill('x'.repeat(9))
  await sheet.getByLabel('New password again').fill('x'.repeat(9))
  await sheet.getByRole('button', { name: 'Change password' }).click()
  await sheet.getByRole('alert').waitFor()
  await built.waitForTimeout(250)
  const actual = await cut(built, sheet)

  if (actual.width !== reference.width || actual.height !== reference.height) {
    throw new Error(`ax-password: size mismatch -- built ${actual.width}x${actual.height}, mock-up ${reference.width}x${reference.height}`)
  }
  const { width, height } = actual
  const diff = new PNG({ width, height })
  const diffPixels = pixelmatch(actual.data, reference.data, diff.data, width, height, { threshold: 0.1 })
  pct = (diffPixels / (width * height)) * 100
  writeFileSync(join(outDir, 'ax-password-built.png'), PNG.sync.write(actual))
  writeFileSync(join(outDir, 'ax-password-mockup.png'), PNG.sync.write(reference))
  writeFileSync(join(outDir, 'ax-password-diff.png'), PNG.sync.write(diff))
  console.log(`ax-password: ${pct.toFixed(3)}% differing pixels (${diffPixels} / ${width * height})`)
} finally {
  await browser.close()
  await server.close()
}

if (errors.length > 0) {
  console.error(`\nPage errors: ${errors.join(' | ')}`)
  process.exit(1)
}
if (pct > THRESHOLD_PCT) {
  console.error(`\nAbove the ${THRESHOLD_PCT}% threshold: ax-password`)
  process.exit(1)
}
