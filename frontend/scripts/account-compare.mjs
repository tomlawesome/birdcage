#!/usr/bin/env node
// #276 (ADR-0021): the pixel gate for the account sheets. The built Passkeys
// sheet (empty) and authenticator set-up sheet are compared with round 28's
// mock-up (docs/design/concepts/round-28/index.html, scenes #passkey-none and
// #auth-start); round 28 draws no change-password scene, so that sheet is
// checked for place only: its top on the fixed line 208 px down (P4), plus
// the 390x700 phone checks. Like door-compare.mjs, both sides are rendered
// here in the same browser, 1600x1000 @2x, reduced motion, so no reference
// file is kept: the mock-up itself is the reference. The build is a real Vite
// dev server in fixture mode (?scene=ax-password, avery (admin) signed in);
// each sheet is opened by the menu.
//
// Only the sheet is compared (its box): the dashboard behind it is the
// mock-up's own drawing, which the built page is not meant to equal.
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
const mock = pathToFileURL(join(root, '..', 'docs', 'design', 'concepts', 'round-28', 'index.html')).href
const outDir = join(root, '.account-compare')
mkdirSync(outDir, { recursive: true })

const VIEWPORT = { width: 1600, height: 1000 }
const SCALE = 2
const THRESHOLD_PCT = 0.1

const server = await createServer({ root, server: { port: 0 } })
await server.listen()
const baseUrl = `http://localhost:${server.httpServer.address().port}`

const browser = await chromium.launch()
const errors = []
const newPage = async (viewport = VIEWPORT) => {
  const page = await browser.newPage({ viewport, deviceScaleFactor: SCALE, reducedMotion: 'reduce' })
  page.on('pageerror', (e) => errors.push(String(e)))
  return page
}

const pcts = {}
const failures = []
const check = (name, ok, detail) => {
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}: ${detail}`)
  if (!ok) failures.push(`${name}: ${detail}`)
}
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
  // Mock-up scenes: the shell lays the scene out at scale 1 when its window is
  // wide enough for the 1600 px stage plus the side note.
  const drawn = await newPage({ width: 2000, height: 1100 })
  const compare = async (name, sceneId, fixture, openBuilt, builtSheet) => {
    await drawn.goto(`${mock}#${sceneId}`, { waitUntil: 'load' })
    // The shell's header leaves the scene at a fractional offset; shift the page so its top
    // is on a whole pixel, as the build's window is, so text sits on the same
    // device pixels on both sides.
    await drawn.evaluate((id) => {
      window.scrollTo(0, 0)
      document.body.style.marginTop = '0px'
      const y = document.querySelector(`#${id} .sheet`).getBoundingClientRect().top
      document.body.style.marginTop = `${Math.round(y) - y}px`
    }, sceneId)
    await drawn.waitForTimeout(100)
    const reference = await cut(drawn, drawn.locator(`#${sceneId} .sheet`))
    const built = await newPage()
    await built.route('**/api/auth/passkeys', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }))
    await built.goto(`${baseUrl}/?scene=${fixture}`, { waitUntil: 'networkidle' })
    await built.getByRole('button', { name: 'avery (admin)' }).click()
    await openBuilt(built)
    const sheet = builtSheet(built)
    await sheet.waitFor()
    await built.waitForTimeout(250)
    const actual = await cut(built, sheet)
    if (actual.width !== reference.width || actual.height !== reference.height) {
      throw new Error(`${name}: size mismatch -- built ${actual.width}x${actual.height}, mock-up ${reference.width}x${reference.height}`)
    }
    const { width, height } = actual
    const diff = new PNG({ width, height })
    const diffPixels = pixelmatch(actual.data, reference.data, diff.data, width, height, { threshold: 0.1 })
    const p = (diffPixels / (width * height)) * 100
    writeFileSync(join(outDir, `${name}-built.png`), PNG.sync.write(actual))
    writeFileSync(join(outDir, `${name}-mockup.png`), PNG.sync.write(reference))
    writeFileSync(join(outDir, `${name}-diff.png`), PNG.sync.write(diff))
    console.log(`${name}: ${p.toFixed(3)}% differing pixels (${diffPixels} / ${width * height})`)
    pcts[name] = p
    return built
  }
  await compare(
    'passkey-none',
    'passkey-none',
    'ax-password',
    (pg) => pg.getByRole('menuitem', { name: /^Passkeys/ }).click(),
    (pg) => pg.getByRole('dialog', { name: 'Passkeys' }),
  )
  await compare(
    'auth-start',
    'auth-start',
    'ax-totp-off',
    (pg) => pg.getByRole('menuitem', { name: /^Authenticator app/ }).click(),
    (pg) => pg.getByRole('dialog', { name: 'Set up authenticator app' }),
  )

  // Place (round 28, "The sheet"): the change-password sheet hangs from a fixed
  // line, 208 px down, wherever the window's middle is.
  const wide = await newPage()
  await wide.goto(`${baseUrl}/?scene=ax-password`, { waitUntil: 'networkidle' })
  await wide.getByRole('button', { name: 'avery (admin)' }).click()
  await wide.getByRole('menuitem', { name: 'Change password' }).click()
  const wsheet = wide.getByRole('dialog', { name: 'Change your password' })
  await wsheet.waitFor()
  await wide.waitForTimeout(250)
  const top = (await wsheet.boundingBox()).y
  check('ax-password top on the fixed line at 1600x1000', Math.abs(top - 208) <= 1, `sheet top is ${top.toFixed(2)} px down (want 208, allowed 1 px)`)

  // On a phone-sized window the sheet fits, with a margin; what does not fit
  // scrolls inside the sheet.
  const MARGIN = 8
  const small = { width: 390, height: 700 }
  const phone = await newPage(small)
  await phone.route('**/api/auth/password', (route) => route.abort())
  await phone.goto(`${baseUrl}/?scene=ax-password`, { waitUntil: 'networkidle' })
  await phone.getByRole('button', { name: 'avery (admin)' }).click()
  await phone.getByRole('menuitem', { name: 'Change password' }).click()
  const psheet = phone.getByRole('dialog', { name: 'Change your password' })
  await psheet.waitFor()
  const sb = await psheet.boundingBox()
  const room = {
    left: sb.x,
    top: sb.y,
    right: small.width - (sb.x + sb.width),
    bottom: small.height - (sb.y + sb.height),
  }
  check(
    'ax-password inside a 390x700 window',
    Object.values(room).every((v) => v >= MARGIN),
    `room left ${room.left.toFixed(1)}, top ${room.top.toFixed(1)}, right ${room.right.toFixed(1)}, bottom ${room.bottom.toFixed(1)} px (at least ${MARGIN} each)`,
  )
  const outside = []
  for (const name of ['Current password', 'New password', 'New password again']) {
    const ib = await psheet.getByLabel(name, { exact: true }).boundingBox()
    if (ib.x < sb.x || ib.x + ib.width > sb.x + sb.width) outside.push(`${name} spans ${ib.x.toFixed(1)}..${(ib.x + ib.width).toFixed(1)}`)
  }
  check('ax-password inputs inside the sheet at 390 wide', outside.length === 0, outside.length === 0 ? `all three within ${sb.x.toFixed(1)}..${(sb.x + sb.width).toFixed(1)}` : `${outside.join('; ')} (sheet ${sb.x.toFixed(1)}..${(sb.x + sb.width).toFixed(1)})`)
  await psheet.evaluate((el) => {
    for (const e of [el, ...el.querySelectorAll('*')]) if (e.scrollHeight > e.clientHeight) e.scrollTop = e.scrollHeight
  })
  const reach = []
  for (const name of ['Change password', 'cancel']) {
    const bb = await psheet.getByRole('button', { name, exact: true }).boundingBox()
    const inside = bb.x >= 0 && bb.y >= 0 && bb.x + bb.width <= small.width && bb.y + bb.height <= small.height
    if (!inside) reach.push(`${name} at ${bb.x.toFixed(1)},${bb.y.toFixed(1)} size ${bb.width.toFixed(1)}x${bb.height.toFixed(1)}`)
  }
  check('ax-password pill and cancel reachable at 390x700', reach.length === 0, reach.length === 0 ? 'both inside the window after scrolling the sheet to its end' : `outside the window: ${reach.join('; ')}`)
} finally {
  await browser.close()
  await server.close()
}

if (errors.length > 0) {
  console.error(`\nPage errors: ${errors.join(' | ')}`)
  process.exit(1)
}
if (failures.length > 0) {
  console.error(`\nPlace checks failed: ${failures.join(' | ')}`)
  process.exit(1)
}
const over = Object.entries(pcts).filter(([, v]) => v > THRESHOLD_PCT).map(([k]) => k)
if (over.length > 0) {
  console.error(`\nAbove the ${THRESHOLD_PCT}% threshold: ${over.join(', ')}`)
  process.exit(1)
}
