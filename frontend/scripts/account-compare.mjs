#!/usr/bin/env node
// #276 (ADR-0021): the pixel gate for the account sheets. The built Passkeys
// sheet (empty) and authenticator set-up sheet are compared with round 28's
// mock-up (docs/design/concepts/round-28/index.html, scenes #passkey-none and
// #auth-start). Round 28 draws no change-password scene, so that sheet has no
// mock-up to be held to: the owner approved it as built (decision 3a,
// 2026-12-05, Refs #276), and it is an owned scene, 'password-sheet', compared
// with a stored reference captured from this build
// (docs/design/concepts/round-28/shots/o-build-password-sheet.png, as
// canary-compare.mjs keeps o-build-*.png). `--update`, or a missing
// reference, rewrites it instead of comparing; recapture only after looking
// at the result. Its place (top on the fixed line 208 px down, P4) and the
// 390x700 phone checks stay. Like door-compare.mjs, the mock-up scenes are
// rendered here in the same browser, 1600x1000 @2x, reduced motion, so no
// reference file is kept for them: the mock-up itself is the reference. The build is a real Vite
// dev server in fixture mode (?scene=ax-password, avery (admin) signed in);
// each sheet is opened by the menu.
//
// Round 28's other scenes are compared too: the codes and turn-off sheets, a passkey's remove form, and
// the people and keys sections of the settings page (at rest, and with the reset-password / revoke row
// armed), each section's box cut on its own. The name-chip menu is not drawn open in round 28, and nothing
// in it is drawn for someone who can only look, so neither is compared. Scenes over the threshold sit in
// NON_BLOCKING below (empty since #289): printed, not failing.
//
// Round 32 (#60, phone alerts) is compared too: the `phone alerts` section of the settings page and the amber
// notice under the top bar (alone, and under the storage band), in the states the round draws that the build can
// show, from the fixture scenes `phone-*` (dev/fixtures/phone-alerts.json). The test verb's states (sending,
// accepted, one failed, too soon, no public address) press the real verb against a stubbed answer. The round's
// mock-up draws inside a frame, so its boxes are cut from the frame. The page of each state is the one the mock-up
// opens it on, except where both are compared.
//
// Only the sheet is compared (its box): the dashboard behind it is the
// mock-up's own drawing, which the built page is not meant to equal.
//
// Exits non-zero above 0.1% differing pixels, or on a page error.
import { createServer } from 'vite'
import { chromium } from 'playwright'
import { PNG } from 'pngjs'
import pixelmatch from 'pixelmatch'
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { homedir } from 'node:os'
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
const update = process.argv.includes('--update')
const passwordRef = join(root, '..', 'docs', 'design', 'concepts', 'round-28', 'shots', 'o-build-password-sheet.png')
// Scenes measured over the threshold: printed, not failing. Each names its measured % and why.
// Empty since #289: passkey-remove (the build lacked `rename`) is now blocking. The threshold is not raised.
const NON_BLOCKING = []

const server = await createServer({ root, server: { port: 0 } })
await server.listen()
const baseUrl = `http://localhost:${server.httpServer.address().port}`

// This host's Playwright can want a Chromium build that is not installed while another
// revision is: only when the expected binary is missing, use the newest installed one.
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
    // boundingBox() is relative to the window; the full-page shot starts at the page top, so add the scroll.
    const b = await loc.boundingBox()
    const [sx, sy] = await page.evaluate(() => [window.scrollX, window.scrollY])
    const shot = PNG.sync.read(await page.screenshot({ fullPage: true }))
    const x0 = Math.floor((b.x + sx) * SCALE)
    const y0 = Math.floor((b.y + sy) * SCALE)
    const out = new PNG({ width: Math.round(b.width * SCALE), height: Math.round(b.height * SCALE) })
    PNG.bitblt(shot, out, x0, y0, out.width, out.height, 0, 0)
    return out
  }
  // Mock-up scenes: the shell lays the scene out at scale 1 when its window is
  // wide enough for the 1600 px stage plus the side note.
  const drawn = await newPage({ width: 2000, height: 1100 })
  const DAY = 24 * 3600 * 1000
  // The people and keys round 28 draws on its settings scenes (avery, ines, bo; grafana, the-laptop).
  const settingsRoutes = async (pg) => {
    const now = Date.now()
    const user = (id, username, role, over = {}) => ({ id, username, role, createdAt: '2026-08-01T10:00:00Z', hasLocalPassword: true, sso: false, hasTOTP: false, passkeyCount: 0, heldForPasskey: false, ...over })
    const users = [
      user('u1', 'avery', 'admin', { lastLogin: new Date(now).toISOString() }),
      user('u2', 'ines', 'viewer', { hasTOTP: true, lastLogin: new Date(now - 3 * 3600 * 1000 - 60000).toISOString() }),
      user('u3', 'bo', 'user'),
    ]
    const tok = (id, name, createdAt, lastUsedAt, expiresAt) => ({ id, name, kind: 'api', device: '', createdAt, lastUsedAt, expiresAt })
    const tokens = [
      tok('t1', 'grafana', '2026-09-09T12:00:00Z', new Date(now - 2 * 3600 * 1000 - 60000).toISOString(), '2026-09-09T12:00:00Z'),
      tok('t2', 'the-laptop', new Date(now).toISOString(), undefined, '2026-09-12T12:00:00Z'),
    ]
    await pg.route('**/api/auth/users', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(users) }))
    await pg.route('**/api/tokens', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ tokens }) }))
  }
  const twoPasskeys = (pg) =>
    pg.route('**/api/auth/passkeys', (route) =>
      route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify([
          { id: 'p1', name: 'this laptop', createdAt: '2026-09-03T12:00:00Z', lastUsedAt: new Date(Date.now() - 2 * DAY - 3600000).toISOString() },
          { id: 'p2', name: 'phone', createdAt: '2026-09-09T12:00:00Z', lastUsedAt: null },
        ]),
      }),
    )
  // One scene: `mockSel` is the box cut from the mock-up's scene, `builtLoc` the box cut from the build.
  const compare = async ({ name, scene, mockSel, fixture, prepare, open, builtLoc }) => {
    await drawn.goto(`${mock}#${scene}`, { waitUntil: 'load' })
    // The shell's header leaves the scene at a fractional offset; shift the page so its top
    // is on a whole pixel, as the build's window is, so text sits on the same
    // device pixels on both sides.
    await drawn.evaluate((sel) => {
      window.scrollTo(0, 0)
      document.body.style.marginTop = '0px'
      const y = document.querySelector(sel).getBoundingClientRect().top
      document.body.style.marginTop = `${Math.round(y) - y}px`
    }, mockSel)
    await drawn.waitForTimeout(100)
    const reference = await cut(drawn, drawn.locator(mockSel))
    const built = await newPage()
    await prepare(built)
    await built.goto(`${baseUrl}/?scene=${fixture}`, { waitUntil: 'networkidle' })
    await built.getByRole('button', { name: 'avery (admin)' }).waitFor()
    await open(built)
    const box = builtLoc(built)
    await box.waitFor()
    await built.waitForTimeout(250)
    // The same whole-pixel top for the build's box as for the mock-up's: a section below fractional
    // line heights (the hero's 31.2 px) would otherwise sit a fraction off and its text rasterise differently.
    await box.evaluate((el) => {
      document.body.style.marginTop = '0px'
      const y = el.getBoundingClientRect().top
      document.body.style.marginTop = `${Math.round(y) - y}px`
    })
    await built.waitForTimeout(100)
    const actual = await cut(built, box)
    judge(name, reference, actual)
  }
  // The two cut boxes of one scene: the same size, then pixel by pixel.
  const judge = (name, reference, actual) => {
    const { width, height } = actual
    if (width !== reference.width || height !== reference.height) {
      console.log(`${name}: size mismatch -- built ${width}x${height}, mock-up ${reference.width}x${reference.height}`)
      writeFileSync(join(outDir, `${name}-built.png`), PNG.sync.write(actual))
      writeFileSync(join(outDir, `${name}-mockup.png`), PNG.sync.write(reference))
      pcts[name] = Infinity
      return
    }
    const diff = new PNG({ width, height })
    const diffPixels = pixelmatch(actual.data, reference.data, diff.data, width, height, { threshold: 0.1 })
    const p = (diffPixels / (width * height)) * 100
    writeFileSync(join(outDir, `${name}-built.png`), PNG.sync.write(actual))
    writeFileSync(join(outDir, `${name}-mockup.png`), PNG.sync.write(reference))
    writeFileSync(join(outDir, `${name}-diff.png`), PNG.sync.write(diff))
    console.log(`${name}: ${p.toFixed(3)}% differing pixels (${diffPixels} / ${width * height})`)
    pcts[name] = p
  }
  const sheetOf = (id, title) => ({ mockSel: `#${id} .sheet`, builtLoc: (pg) => pg.getByRole('dialog', { name: title }) })
  const menuTo = (item) => async (pg) => {
    await pg.getByRole('button', { name: 'avery (admin)' }).click()
    await pg.getByRole('menuitem', { name: item }).click()
  }
  const noPasskeys = (pg) => pg.route('**/api/auth/passkeys', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }))

  await compare({ name: 'passkey-none', scene: 'passkey-none', fixture: 'ax-password', prepare: noPasskeys, open: menuTo(/^Passkeys/), ...sheetOf('passkey-none', 'Passkeys') })
  await compare({ name: 'auth-start', scene: 'auth-start', fixture: 'ax-totp-off', prepare: noPasskeys, open: menuTo(/^Authenticator app/), ...sheetOf('auth-start', 'Set up authenticator app') })
  await compare({ name: 'codes-start', scene: 'codes-start', fixture: 'ax-password', prepare: noPasskeys, open: menuTo(/^New recovery codes/), ...sheetOf('codes-start', 'New recovery codes') })
  await compare({ name: 'auth-off-kept', scene: 'auth-off-kept', fixture: 'ax-passkeys', prepare: twoPasskeys, open: menuTo(/^Authenticator app/), ...sheetOf('auth-off-kept', 'Turn off authenticator app') })
  await compare({
    name: 'passkey-remove',
    scene: 'passkey-remove',
    fixture: 'ax-passkeys',
    prepare: twoPasskeys,
    open: async (pg) => {
      await menuTo(/^Passkeys/)(pg)
      const d = pg.getByRole('dialog', { name: 'Passkeys' })
      await d.getByText('phone', { exact: true }).waitFor()
      await d.getByRole('button', { name: /^remove/ }).nth(1).click()
    },
    ...sheetOf('passkey-remove', 'Passkeys'),
  })

  // The settings page (round 28 draws it only with a row armed, so "at rest" is each section's
  // box taken from the scene where that section is not the armed one). Only the section's box
  // is compared: the dashboard behind it is the mock-up's own drawing.
  const gotoSettings = async (pg) => {
    await pg.evaluate(() => (location.hash = '#/settings'))
    await pg.getByRole('region', { name: 'people' }).getByRole('listitem').first().waitFor()
    await pg.getByRole('region', { name: 'keys' }).getByRole('listitem').first().waitFor()
  }
  // Round 28 draws keys as the last section; with the phone alerts section (round 32) below it, the next section's
  // top hairline falls on the box's last row. These two scenes cut keys with nothing below, as drawn.
  const keysLast = async (pg) => {
    await gotoSettings(pg)
    await pg.evaluate(() => (document.querySelector('section.sec[aria-label="phone alerts"]').style.display = 'none'))
  }
  const section = (scene, label) => ({ mockSel: `#${scene} section.sec[aria-label="${label}"]`, builtLoc: (pg) => pg.getByRole('region', { name: label }) })
  await compare({ name: 'settings-people-rest', scene: 'revoke', fixture: 'ax-password', prepare: settingsRoutes, open: gotoSettings, ...section('revoke', 'people') })
  await compare({ name: 'settings-keys-rest', scene: 'reset-start', fixture: 'ax-password', prepare: settingsRoutes, open: keysLast, ...section('reset-start', 'keys') })
  await compare({
    name: 'settings-keys-revoke',
    scene: 'revoke',
    fixture: 'ax-password',
    prepare: settingsRoutes,
    open: async (pg) => {
      await keysLast(pg)
      await pg.getByRole('region', { name: 'keys' }).getByRole('button', { name: 'revoke' }).first().click()
    },
    ...section('revoke', 'keys'),
  })
  await compare({
    name: 'settings-people-reset',
    scene: 'reset-start',
    fixture: 'ax-password',
    prepare: settingsRoutes,
    open: async (pg) => {
      await gotoSettings(pg)
      const ines = pg.getByRole('region', { name: 'people' }).getByRole('listitem').filter({ hasText: 'ines' })
      await ines.getByRole('button', { name: 'reset password' }).click()
    },
    ...section('reset-start', 'people'),
  })

  // Round 32 (#60): the phone alerts section and the notice.
  const mock32 = pathToFileURL(join(root, '..', 'docs', 'design', 'concepts', 'round-32', 'index.html')).href
  const frame32 = drawn.frameLocator('#app')
  // The box that holds every match, cut out of a whole-window shot on device pixels, as `cut` does.
  const unionOf = async (loc) => {
    let box = null
    for (const l of await loc.all()) {
      const b = await l.boundingBox()
      if (!b) continue
      box = box ? { x: Math.min(box.x, b.x), y: Math.min(box.y, b.y), right: Math.max(box.right, b.x + b.width), bottom: Math.max(box.bottom, b.y + b.height) } : { x: b.x, y: b.y, right: b.x + b.width, bottom: b.y + b.height }
    }
    return { x: box.x, y: box.y, width: box.right - box.x, height: box.bottom - box.y }
  }
  // The mock-up draws inside a frame, and text in it is placed by the frame's own coordinates. So the frame is put on
  // a whole pixel, the box is cut where it falls, and its fraction of a pixel (`phase`) is returned; the build is
  // then moved so its box falls on the same fraction, and text sits on the same device pixels on both sides.
  const cutUnion = async (page, loc, phase) => {
    await page.evaluate(() => {
      window.scrollTo(0, 0)
      document.body.style.marginTop = '0px'
      const f = document.querySelector('#app')
      if (f) {
        const y = f.getBoundingClientRect().top
        document.body.style.marginTop = `${Math.round(y) - y}px`
      }
    })
    if (phase !== undefined) {
      const y = (await unionOf(loc)).y
      await page.evaluate((d) => (document.body.style.marginTop = `${d}px`), (((phase - y) % 1) + 1) % 1)
    }
    await page.waitForTimeout(100)
    const b = await unionOf(loc)
    const [sx, sy] = await page.evaluate(() => [window.scrollX, window.scrollY])
    const shot = PNG.sync.read(await page.screenshot({ fullPage: true }))
    const out = new PNG({ width: Math.round(b.width * SCALE), height: Math.round(b.height * SCALE) })
    PNG.bitblt(shot, out, Math.floor((b.x + sx) * SCALE), Math.floor((b.y + sy) * SCALE), out.width, out.height, 0, 0)
    out.phase = b.y - Math.floor(b.y)
    return out
  }
  const SECTION32 = 'section.sec[aria-label="phone alerts"]'
  const BANDS32 = '.ntc'
  const json = (status, body, type = 'application/json') => ({ status, contentType: type, body: JSON.stringify(body) })
  const problem32 = (status, kind, detail) => json(status, { type: `https://docs.example.invalid/errors.md#${kind}`, title: kind, status, detail }, 'application/problem+json')
  const none = { result: 'not-set-up', reason: 'not-set-up', status: null }
  const accepted = { result: 'accepted', reason: null, status: 200 }
  const answered = (ntfy, apprise = none) => json(200, { ntfy, apprise })
  const onPage = { cage: async () => {}, settings: gotoSettings }
  const phoneScene = async ({ name, state, scene, page, sel, test, hold }) => {
    await drawn.goto(`${mock32}#${state}/${page}`, { waitUntil: 'load' })
    await drawn.waitForTimeout(200)
    const reference = await cutUnion(drawn, frame32.locator(sel))
    const built = await newPage()
    await settingsRoutes(built)
    let release
    const held = new Promise((r) => (release = r))
    if (test) {
      await built.route('**/api/admin/phone-alerts/test', async (r) => {
        if (hold) await held
        await r.fulfill(test)
      })
    }
    await built.goto(`${baseUrl}/?scene=${scene}`, { waitUntil: 'networkidle' })
    await built.getByRole('button', { name: 'avery (admin)' }).waitFor()
    await onPage[page](built)
    if (page === 'settings') await built.getByRole('region', { name: 'phone alerts' }).getByRole('listitem').first().waitFor()
    if (test) {
      await built.getByRole('button', { name: 'send a test alert' }).click()
      await built.getByRole('region', { name: 'phone alerts' }).getByText(hold ? 'sending…' : /^(ntfy|Apprise): |^Wait a few|^Changes are off/).first().waitFor()
    }
    await built.locator(sel).first().waitFor()
    await built.waitForTimeout(250)
    judge(name, reference, await cutUnion(built, built.locator(sel), reference.phase))
    release()
    await built.close()
  }
  const answer = answered(accepted)
  await phoneScene({ name: 'phone-off', state: 'off', scene: 'phone-off', page: 'settings', sel: SECTION32 })
  await phoneScene({ name: 'phone-new', state: 'new', scene: 'phone-new', page: 'settings', sel: SECTION32 })
  await phoneScene({ name: 'phone-ok', state: 'ok', scene: 'phone-ok', page: 'settings', sel: SECTION32 })
  await phoneScene({ name: 'phone-failing-section', state: 'failing', scene: 'phone-failing', page: 'settings', sel: SECTION32 })
  await phoneScene({ name: 'phone-failing-band', state: 'failing', scene: 'phone-failing', page: 'cage', sel: BANDS32 })
  await phoneScene({ name: 'phone-one-of-two-section', state: 'one-of-two', scene: 'phone-one-of-two', page: 'settings', sel: SECTION32 })
  await phoneScene({ name: 'phone-one-of-two-band', state: 'one-of-two', scene: 'phone-one-of-two', page: 'settings', sel: BANDS32 })
  await phoneScene({ name: 'phone-both-section', state: 'both', scene: 'phone-both', page: 'settings', sel: SECTION32 })
  await phoneScene({ name: 'phone-both-band', state: 'both', scene: 'phone-both', page: 'cage', sel: BANDS32 })
  await phoneScene({ name: 'phone-test-sending', state: 'test-sending', scene: 'phone-ok', page: 'settings', sel: SECTION32, test: answer, hold: true })
  await phoneScene({ name: 'phone-test-accepted', state: 'test-accepted', scene: 'phone-test-moved', page: 'settings', sel: SECTION32, test: answer })
  await phoneScene({
    name: 'phone-test-failed-section',
    state: 'test-failed',
    scene: 'phone-test-failed',
    page: 'settings',
    sel: SECTION32,
    test: answered(accepted, { result: 'failed', reason: 'token-refused', status: 401 }),
  })
  await phoneScene({
    name: 'phone-test-failed-band',
    state: 'test-failed',
    scene: 'phone-test-failed',
    page: 'settings',
    sel: BANDS32,
    test: answered(accepted, { result: 'failed', reason: 'token-refused', status: 401 }),
  })
  await phoneScene({ name: 'phone-test-wait', state: 'test-wait', scene: 'phone-test-moved', page: 'settings', sel: SECTION32, test: problem32(429, 'test-alert-too-soon', 'wait a few seconds') })
  await phoneScene({ name: 'phone-no-address', state: 'no-address', scene: 'phone-ok', page: 'settings', sel: SECTION32, test: problem32(403, 'admin-writes-off', 'off') })
  await phoneScene({ name: 'phone-with-storage', state: 'with-storage', scene: 'phone-with-storage', page: 'cage', sel: BANDS32 })
  await phoneScene({ name: 'phone-with-storage-over', state: 'with-storage-over', scene: 'phone-with-storage-over', page: 'cage', sel: BANDS32 })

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

  // Owned scene (owner decision 3a, 2026-12-05): the sheet's box against its stored reference.
  const actualSheet = await cut(wide, wsheet)
  if (update || !existsSync(passwordRef)) {
    writeFileSync(passwordRef, PNG.sync.write(actualSheet))
    console.log(`password-sheet: reference written to ${passwordRef} (${actualSheet.width}x${actualSheet.height})`)
  } else {
    const ref = PNG.sync.read(readFileSync(passwordRef))
    writeFileSync(join(outDir, 'password-sheet-built.png'), PNG.sync.write(actualSheet))
    if (ref.width !== actualSheet.width || ref.height !== actualSheet.height) {
      console.log(`password-sheet: size mismatch -- built ${actualSheet.width}x${actualSheet.height}, reference ${ref.width}x${ref.height}`)
      pcts['password-sheet'] = Infinity
    } else {
      const diff = new PNG({ width: ref.width, height: ref.height })
      const n = pixelmatch(actualSheet.data, ref.data, diff.data, ref.width, ref.height, { threshold: 0.1 })
      const p = (n / (ref.width * ref.height)) * 100
      writeFileSync(join(outDir, 'password-sheet-diff.png'), PNG.sync.write(diff))
      console.log(`password-sheet: ${p.toFixed(3)}% differing pixels (${n} / ${ref.width * ref.height})`)
      pcts['password-sheet'] = p
    }
  }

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
const over = Object.entries(pcts).filter(([k, v]) => v > THRESHOLD_PCT && !NON_BLOCKING.includes(k)).map(([k]) => k)
for (const k of NON_BLOCKING) if (pcts[k] > THRESHOLD_PCT) console.log(`non-blocking: ${k} at ${Number.isFinite(pcts[k]) ? pcts[k].toFixed(3) + '%' : 'size mismatch'}`)
if (over.length > 0) {
  console.error(`\nAbove the ${THRESHOLD_PCT}% threshold: ${over.join(', ')}`)
  process.exit(1)
}
