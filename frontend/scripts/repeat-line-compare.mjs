#!/usr/bin/env node
// #49 (the repeat line): the pixel gate for a burst's open raw-lines block
// and its mark, against round 25's own mock-up
// (docs/design/concepts/round-25/shared-repeat-line.html, scene
// #repeat-line). Both sides are rendered here in the same browser at the
// mock-up's scene width (1600 wide, 1000 high @2x: the mock-up is a fixed
// 1600 px canvas, and the app lays its row out the same way from that width),
// so no reference files are kept: the mock-up is the reference.
//
// Three checks, on the demo scene `?scene=repeat-line` (203.0.113.250, ssh on
// canary-lan, 1,500 times, 22:03:31 to 22:04:29, and the ordinary 192.0.2.23
// row), with the burst row's raw lines opened:
//   a. the burst's open block (.raw) is the same size as the mock-up's and
//      differs from it by no more than 2% of its pixels (pixelmatch, threshold
//      0.1 -- the figures canary-compare.mjs and visitors-compare.mjs use).
//      A block of another size is a failure, never a looser threshold: if the
//      mock-up page lays its row out at another width than the app does at
//      this viewport, report it.
//   b. the mark's text is `×1,500 in 60 s` and it sits to the left of the
//      `raw lines` button on the same row.
//   c. nothing below the open block overlaps it (rows, legend, footer).
//
// Usage: node scripts/repeat-line-compare.mjs     (from frontend/)
import { createServer } from 'vite'
import { chromium } from 'playwright'
import { PNG } from 'pngjs'
import pixelmatch from 'pixelmatch'
import { mkdirSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const root = join(here, '..')
const mockUrl = pathToFileURL(join(root, '..', 'docs', 'design', 'concepts', 'round-25', 'shared-repeat-line.html')).href
const outDir = join(root, '.repeat-line-compare')
mkdirSync(outDir, { recursive: true })

const VIEWPORT = { width: 1600, height: 1000 }
const SCALE = 2
const THRESHOLD_PCT = 2
const BURST_IP = '203.0.113.250'
const MARK = '×1,500 in 60 s'

const failures = []
const fail = (msg) => {
  failures.push(msg)
  console.error(`FAIL: ${msg}`)
}

const server = await createServer({ root, server: { port: 0 } })
await server.listen()
const baseUrl = `http://localhost:${server.httpServer.address().port}`

const browser = await chromium.launch()
const errors = []
try {
  // The mock-up's burst block: the first .raw of the scene.
  const mock = await browser.newPage({ viewport: VIEWPORT, deviceScaleFactor: SCALE })
  mock.on('pageerror', (e) => errors.push(`mock-up: ${e}`))
  await mock.goto(mockUrl, { waitUntil: 'load' })
  const mockRaw = mock.locator('#repeat-line .raw').first()
  await mockRaw.scrollIntoViewIfNeeded()
  const mockBox = await mockRaw.boundingBox()
  const mockBuf = await mockRaw.screenshot()

  // The build.
  const page = await browser.newPage({ viewport: VIEWPORT, deviceScaleFactor: SCALE })
  page.on('pageerror', (e) => errors.push(`build: ${e}`))
  await page.goto(`${baseUrl}/?scene=repeat-line`, { waitUntil: 'networkidle' })
  const burstRow = page.locator('.row', { hasText: BURST_IP })
  await burstRow.waitFor({ timeout: 5000 })
  const rawButton = burstRow.getByRole('button', { name: /^raw lines/ })
  await rawButton.click()
  await page.waitForSelector('.raw', { timeout: 5000 })
  await page.waitForTimeout(250)

  // (b) the mark: its text, and its place before "raw lines" on the row.
  const mark = burstRow.locator('.acts > *', { hasText: /^\s*×/ })
  if ((await mark.count()) !== 1) fail(`the burst row has ${await mark.count()} marks, want 1`)
  else {
    const text = (await mark.innerText()).trim()
    if (text !== MARK) fail(`the mark reads ${JSON.stringify(text)}, want ${JSON.stringify(MARK)}`)
    const m = await mark.boundingBox()
    const b = await rawButton.boundingBox()
    if (m.x + m.width > b.x + 0.5) fail(`the mark (right edge ${m.x + m.width}) is not left of the raw lines button (left edge ${b.x})`)
    if (Math.abs(m.y + m.height / 2 - (b.y + b.height / 2)) > 4) fail('the mark and the raw lines button are not on the same line')
    if (await burstRow.getByText('already blocked').count()) fail('the burst row still draws "already blocked"')
  }

  // (a) the block against the mock-up's.
  const raw = page.locator('.raw').first()
  const box = await raw.boundingBox()
  const buf = await raw.screenshot()
  const actual = PNG.sync.read(buf)
  const reference = PNG.sync.read(mockBuf)
  writeFileSync(join(outDir, 'burst-actual.png'), buf)
  writeFileSync(join(outDir, 'burst-reference.png'), mockBuf)
  if (actual.width !== reference.width || actual.height !== reference.height) {
    fail(
      `the burst block is ${box.width}x${box.height} css px, the mock-up's is ${mockBox.width}x${mockBox.height}: not the same size, so not compared ` +
        `(the mock-up page lays its row out at ${mockBox.width} px wide; the threshold is not loosened to cover this)`,
    )
  } else {
    const diff = new PNG({ width: actual.width, height: actual.height })
    const px = pixelmatch(actual.data, reference.data, diff.data, actual.width, actual.height, { threshold: 0.1 })
    const pct = (px / (actual.width * actual.height)) * 100
    writeFileSync(join(outDir, 'burst-diff.png'), PNG.sync.write(diff))
    console.log(`burst block: ${pct.toFixed(3)}% differing pixels (${px} / ${actual.width * actual.height})`)
    if (pct > THRESHOLD_PCT) fail(`the burst block differs from the mock-up by ${pct.toFixed(3)}%, above the ${THRESHOLD_PCT}% threshold`)
  }

  // (c) nothing below the open block overlaps it.
  const rects = await page.evaluate(() => {
    const r = (el) => {
      const b = el.getBoundingClientRect()
      return { top: b.top + scrollY, bottom: b.bottom + scrollY, left: b.left, right: b.right }
    }
    const blocks = [...document.querySelectorAll('.raw')].map(r)
    const others = [
      ...[...document.querySelectorAll('.row')].map((el) => ({ name: `row "${(el.textContent ?? '').slice(0, 30)}"`, ...r(el) })),
      ...[...document.querySelectorAll('.legend')].map((el) => ({ name: 'legend', ...r(el) })),
      ...[...document.querySelectorAll('footer')].map((el) => ({ name: 'footer', ...r(el) })),
    ]
    return { burst: blocks[0], others }
  })
  if (!rects.burst) fail('no open raw-lines block on the page')
  else {
    for (const o of rects.others) {
      const horizontal = o.left < rects.burst.right && o.right > rects.burst.left
      const vertical = o.top < rects.burst.bottom - 1 && o.bottom > rects.burst.top + 1
      if (horizontal && vertical) {
        fail(`${o.name} (${Math.round(o.top)}..${Math.round(o.bottom)}) overlaps the burst block (${Math.round(rects.burst.top)}..${Math.round(rects.burst.bottom)})`)
      }
    }
  }
} finally {
  await browser.close()
  await server.close()
}

if (errors.length > 0) {
  console.error(`\nPage errors: ${errors.join(' | ')}`)
  process.exit(1)
}
if (failures.length > 0) process.exit(1)
