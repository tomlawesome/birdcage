#!/usr/bin/env node
// #257 (ADR-0020): the pixel gate for the Visitors page -- the three round-20
// direction-AR scenes: the sweep night (four addresses at 14 d, the sweep
// picked), the ninety-day view (eight addresses, 203.0.113.250 picked) and
// the quiet day (nothing to list). Same shape as canary-compare.mjs: a real
// Vite dev server in fixture mode (?scene=visitors-<name>), 1600x1000 @2x,
// pixelmatch against the reference, non-zero above 2% differing pixels.
//
// Written before the page exists, so it fails now on purpose: a reference
// that is missing is an error here, never silently written. Capture them
// with --update only after looking at the result.
//
// Usage: node scripts/visitors-compare.mjs            (from frontend/)
//        node scripts/visitors-compare.mjs --update   (recapture references)
import { createServer } from 'vite'
import { chromium } from 'playwright'
import { PNG } from 'pngjs'
import pixelmatch from 'pixelmatch'
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..')
const shotsDir = join(root, '..', 'docs', 'design', 'concepts', 'round-20', 'shots')
const outDir = join(root, '.visitors-compare')
mkdirSync(outDir, { recursive: true })

const SCENES = ['sweep', 'ninety', 'quiet']
const VIEWPORT = { width: 1600, height: 1000 }
const SCALE = 2
const THRESHOLD_PCT = 2
const update = process.argv.includes('--update')

const server = await createServer({ root, server: { port: 0 } })
await server.listen()
const baseUrl = `http://localhost:${server.httpServer.address().port}`

const browser = await chromium.launch()
const page = await browser.newPage({ viewport: VIEWPORT, deviceScaleFactor: SCALE })
const consoleErrors = []
page.on('pageerror', (e) => consoleErrors.push(String(e)))

const results = []
try {
  for (const scene of SCENES) {
    await page.goto(`${baseUrl}/?scene=visitors-${scene}#/visitors`, { waitUntil: 'networkidle' })
    // The ledger is the last block to settle (the page's own read lands
    // after the three fleet ones); wait for it, then let the last paint
    // land the way the band comparison does.
    await page.waitForSelector('main[aria-label="visitors"]', { timeout: 5000 })
    if (scene === 'ninety') await page.getByText('203.0.113.250').first().click()
    await page.waitForTimeout(250)

    const actualBuf = await page.screenshot()
    const referencePath = join(shotsDir, `visitors-${scene}.png`)
    if (!update && !existsSync(referencePath)) {
      console.error(`${scene}: no reference at ${referencePath} -- the gate does not write its own baseline`)
      process.exitCode = 1
      continue
    }
    if (update) {
      writeFileSync(referencePath, actualBuf)
      console.log(`${scene}: reference written to ${referencePath}`)
      continue
    }

    const actualPng = PNG.sync.read(actualBuf)
    const referencePng = PNG.sync.read(readFileSync(referencePath))
    if (actualPng.width !== referencePng.width || actualPng.height !== referencePng.height) {
      throw new Error(
        `${scene}: size mismatch -- actual ${actualPng.width}x${actualPng.height}, reference ${referencePng.width}x${referencePng.height}`,
      )
    }

    const { width, height } = actualPng
    const diffPng = new PNG({ width, height })
    const diffPixels = pixelmatch(actualPng.data, referencePng.data, diffPng.data, width, height, { threshold: 0.1 })
    const pct = (diffPixels / (width * height)) * 100

    writeFileSync(join(outDir, `${scene}-actual.png`), PNG.sync.write(actualPng))
    writeFileSync(join(outDir, `${scene}-diff.png`), PNG.sync.write(diffPng))
    results.push({ scene, pct, diffPixels, total: width * height })
    console.log(`${scene}: ${pct.toFixed(3)}% differing pixels (${diffPixels} / ${width * height})`)
  }
} finally {
  await browser.close()
  await server.close()
}

// A page error is a failure even when the pixels agree: a component that
// threw after painting is not a page that works.
if (consoleErrors.length > 0) {
  console.error(`\nPage errors: ${consoleErrors.join(' | ')}`)
  process.exit(1)
}

const failed = results.filter((r) => r.pct > THRESHOLD_PCT)
if (failed.length > 0) {
  console.error(`\nAbove the ${THRESHOLD_PCT}% threshold: ${failed.map((r) => r.scene).join(', ')}`)
  process.exit(1)
}
