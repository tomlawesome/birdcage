// Round 33: freeze the built screens as static pages, so the mock-up differs from the build only where it draws something new.
// The settings page in fixture mode (scene ax-password, round 28's people and keys) with one verb panel open, the cage page of the same scene, and the door
// (signed out: the sign-in form between the bars), wide and at 390.
// Nothing in frontend/ is changed: the storage answer is added to the fixture on its way to the page.
// Needs frontend/ with its packages installed (npm ci). Usage: node snap.mjs   (from this directory) -> the files beside it
import { createRequire } from 'node:module'
import { existsSync, readdirSync, writeFileSync } from 'node:fs'
import { homedir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const out = dirname(fileURLToPath(import.meta.url))
const root = join(out, '../../../../../frontend')
const require = createRequire(join(root, 'package.json'))
const { createServer } = await import(pathToFileURL(require.resolve('vite')).href)
const { chromium } = require('playwright')
const server = await createServer({ root, server: { port: 0 }, logLevel: 'error' })
await server.listen()
const base = `http://localhost:${server.httpServer.address().port}`
function launchOptions() {
  if (existsSync(chromium.executablePath())) return {}
  const dir = join(homedir(), '.cache', 'ms-playwright')
  const found = readdirSync(dir).filter((d) => /^chromium-\d+$/.test(d)).sort((a, b) => Number(b.slice(9)) - Number(a.slice(9)))
    .map((d) => join(dir, d, 'chrome-linux64', 'chrome')).find((p) => existsSync(p))
  return found ? { executablePath: found } : {}
}
const browser = await chromium.launch(launchOptions())
const json = (body, status = 200) => (r) => r.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })
const errors = []

async function freeze(pg, name, css = false) {
  await pg.waitForTimeout(700)
  const html = await pg.evaluate(() => {
    for (const c of document.querySelectorAll('canvas')) {
      const img = document.createElement('img')
      img.src = c.toDataURL(); img.className = c.className; img.setAttribute('style', c.getAttribute('style') ?? '')
      img.width = c.clientWidth; img.height = c.clientHeight; c.replaceWith(img)
    }
    for (const i of document.querySelectorAll('input')) if (i.value) i.setAttribute('value', i.value)
    const css = [...document.querySelectorAll('style')].map((s) => s.textContent).join('\n')
    for (const e of document.querySelectorAll('script, style, link')) e.remove()
    return { css, body: document.body.innerHTML }
  })
  writeFileSync(join(out, `${name}.html`), html.body)
  if (css) writeFileSync(join(out, css), html.css)
  console.log(name, html.body.length, html.css.length)
}
const open = async (w, h) => {
  const pg = await browser.newPage({ viewport: { width: w, height: h }, deviceScaleFactor: 1, reducedMotion: 'reduce' })
  pg.on('pageerror', (e) => errors.push(String(e)))
  return pg
}

// The settings page: round 28's people and keys, as round 32 froze them, and the same with a verb panel open.
{
  const now = Date.now()
  const user = (id, username, role, over = {}) => ({ id, username, role, createdAt: '2026-08-01T10:00:00Z', hasLocalPassword: true, sso: false, hasTOTP: false, passkeyCount: 0, heldForPasskey: false, ...over })
  const users = [user('u1', 'avery', 'admin', { hasTOTP: true, lastLogin: new Date(now).toISOString() }),
    user('u2', 'ines', 'viewer', { hasTOTP: true, lastLogin: new Date(now - 3 * 3600 * 1000 - 60000).toISOString() }),
    user('u3', 'bo', 'viewer', { hasTOTP: true, lastLogin: new Date(now - 26 * 3600 * 1000).toISOString() })]
  const tok = (id, name, createdAt, lastUsedAt, expiresAt) => ({ id, name, kind: 'api', device: '', createdAt, lastUsedAt, expiresAt })
  const tokens = [tok('t1', 'grafana', '2026-09-09T12:00:00Z', new Date(now - 2 * 3600 * 1000 - 60000).toISOString(), '2027-09-09T12:00:00Z'),
    tok('t2', 'the-laptop', new Date(now).toISOString(), undefined, '2027-09-12T12:00:00Z')]
  const GIB = 1024 ** 3
  const keep = { alerts: { days: 180, source: 'default', variable: 'BIRDCAGE_ALERTS_KEEP_DAYS' }, mail: { days: 30, source: 'host', variable: 'BIRDCAGE_MAIL_KEEP_DAYS' },
    history: { days: 365, source: 'default', variable: 'BIRDCAGE_HISTORY_KEEP_DAYS' }, limit_bytes: 20 * GIB }
  const routes = async (pg) => {
  await pg.route('**/api/auth/users', json(users))
  await pg.route('**/api/tokens', json({ tokens }))
  await pg.route('**/api/settings/keep', json(keep))
  // Fixture mode answers storage from the scene's own file, which has none: give it round 32's (plenty of room).
  const storage = { show: null, storage: 'room', protected: 'ok', used_bytes: Math.round(1.2 * GIB), limit_bytes: 20 * GIB,
    protected_used_bytes: Math.round(1.2 * GIB), protected_limit_bytes: 2 * GIB, keep_days: 180, removed: null, removed_since: null, removed_step: null }
  await pg.route('**/dev/fixtures/*.json*', async (r) => {
    const res = await r.fetch()
    const js = await res.text()
    // The page reads the module's named exports, so the answer goes in as one more.
    if (/export const storage\b/.test(js)) throw new Error('the scene has a storage answer of its own now')
    await r.fulfill({ response: res, body: 'export const storage = ' + JSON.stringify(storage) + ';\n' + js })
  })
  }
  const pg = await open(1600, 1000)
  await routes(pg)
  await pg.goto(`${base}/?scene=ax-password#/settings`, { waitUntil: 'networkidle' })
  await pg.getByRole('button', { name: 'avery (admin)' }).waitFor()
  await freeze(pg, 'settings', 'app.css')
  await pg.locator('button[data-verb="remove"][data-id="u3"]').click()
  await freeze(pg, 'settings-panel')
  await pg.close()
  // The cage page, for the band under the top bar.
  const cage = await open(1600, 1000)
  await routes(cage)
  await cage.goto(`${base}/?scene=ax-password`, { waitUntil: 'networkidle' })
  await cage.getByRole('button', { name: 'avery (admin)' }).waitFor()
  await freeze(cage, 'cage')
  await cage.close()
}

// The door, signed out. No fixture scene: the session answer is routed.
const signedOut = { setupRequired: false, ssoAvailable: false, authenticated: false, hasLocalPassword: false, ssoConnected: false,
  mustChangePassword: false, mustEnrolSecondFactor: false, mustEnrolPasskey: false, hasTOTP: false }
for (const [tag, w, h] of [['', 1600, 1000], ['-phone', 390, 844]]) {
  const pg = await open(w, h)
  await pg.route('**/api/**', json({ type: 'about:blank', status: 401 }, 401))
  await pg.route('**/api/auth/session', json(signedOut))
  await pg.goto(`${base}/`, { waitUntil: 'networkidle' })
  await pg.getByPlaceholder('account').waitFor()
  await freeze(pg, `door${tag}`)
  await pg.close()
}
await browser.close()
await server.close()
if (errors.length) { console.error('ERRORS', errors); process.exit(1) }
