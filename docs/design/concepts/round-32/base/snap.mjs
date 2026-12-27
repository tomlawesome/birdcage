// Round 32: freeze the built screens as static pages, so the mock-up differs from the build only where it draws something new.
// Run from a frontend/ checkout that has node_modules, with fixture mode's storage answer made settable by ?stg=<json>
// (a one-line change to fetchStorage in a scratch copy; never committed). Usage: node scripts/snap.mjs <out dir>
import { createServer } from 'vite'
import { chromium } from 'playwright'
import { existsSync, mkdirSync, readdirSync, writeFileSync } from 'node:fs'
import { homedir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const out = process.argv[2]
mkdirSync(out, { recursive: true })
const server = await createServer({ root, server: { port: 0 } })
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
const GIB = 1024 ** 3
const stg = (over) => ({ show: null, storage: 'room', protected: 'ok', used_bytes: Math.round(1.2 * GIB), limit_bytes: 20 * GIB,
  protected_used_bytes: Math.round(1.2 * GIB), protected_limit_bytes: 2 * GIB, keep_days: 180, removed: null, removed_since: null, removed_step: null, ...over })
const STG = {
  room: stg({}),
  close: stg({ show: 'close', storage: 'close', used_bytes: Math.ceil(17.2 * GIB) }),
  over: stg({ show: 'over', storage: 'over', used_bytes: Math.round(21.4 * GIB) }),
}
// Round 28's people and keys (avery, ines, bo; grafana, the-laptop), as account-compare.mjs answers them.
const routes = async (pg) => {
  const now = Date.now()
  const user = (id, username, role, over = {}) => ({ id, username, role, createdAt: '2026-08-01T10:00:00Z', hasLocalPassword: true, sso: false, hasTOTP: false, passkeyCount: 0, heldForPasskey: false, ...over })
  const users = [user('u1', 'avery', 'admin', { lastLogin: new Date(now).toISOString() }),
    user('u2', 'ines', 'viewer', { hasTOTP: true, lastLogin: new Date(now - 3 * 3600 * 1000 - 60000).toISOString() }), user('u3', 'bo', 'user')]
  const tok = (id, name, createdAt, lastUsedAt, expiresAt) => ({ id, name, kind: 'api', device: '', createdAt, lastUsedAt, expiresAt })
  const tokens = [tok('t1', 'grafana', '2026-09-09T12:00:00Z', new Date(now - 2 * 3600 * 1000 - 60000).toISOString(), '2027-09-09T12:00:00Z'),
    tok('t2', 'the-laptop', new Date(now).toISOString(), undefined, '2027-09-12T12:00:00Z')]
  const keep = { alerts: { days: 180, source: 'default', variable: 'BIRDCAGE_ALERTS_KEEP_DAYS' }, mail: { days: 30, source: 'host', variable: 'BIRDCAGE_MAIL_KEEP_DAYS' },
    history: { days: 365, source: 'default', variable: 'BIRDCAGE_HISTORY_KEEP_DAYS' }, limit_bytes: 20 * GIB }
  const json = (body) => (r) => r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
  await pg.route('**/api/auth/users', json(users))
  await pg.route('**/api/tokens', json({ tokens }))
  await pg.route('**/api/settings/keep', json(keep))
}
const errors = []
for (const [name, s] of Object.entries(STG)) {
  for (const pageName of ['cage', 'settings']) {
    const pg = await browser.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 1, reducedMotion: 'reduce' })
    pg.on('pageerror', (e) => errors.push(`${name}/${pageName}: ${e}`))
    pg.on('console', (m) => m.type() === 'error' && errors.push(`${name}/${pageName}: ${m.text()}`))
    await routes(pg)
    await pg.goto(`${base}/?scene=ax-password&stg=${encodeURIComponent(JSON.stringify(s))}${pageName === 'settings' ? '#/settings' : ''}`, { waitUntil: 'networkidle' })
    await pg.getByRole('button', { name: 'avery (admin)' }).waitFor()
    await pg.waitForTimeout(600)
    const html = await pg.evaluate(() => {
      for (const c of document.querySelectorAll('canvas')) {
        const img = document.createElement('img')
        img.src = c.toDataURL(); img.className = c.className; img.setAttribute('style', c.getAttribute('style') ?? '')
        img.width = c.clientWidth; img.height = c.clientHeight; c.replaceWith(img)
      }
      const css = [...document.querySelectorAll('style')].map((s) => s.textContent).join('\n')
      for (const e of document.querySelectorAll('script, style, link')) e.remove()
      return { css, body: document.body.innerHTML, n: document.querySelectorAll('img').length }
    })
    writeFileSync(join(out, `${pageName}-${name}.body.html`), html.body)
    if (name === 'room' && pageName === 'cage') writeFileSync(join(out, 'app.css'), html.css)
    writeFileSync(join(out, `${pageName}-${name}.css`), html.css)
    await pg.screenshot({ path: join(out, `${pageName}-${name}.png`), fullPage: true })
    console.log(name, pageName, html.body.length, html.css.length, 'canvases', html.n)
    await pg.close()
  }
}
await browser.close()
await server.close()
if (errors.length) console.log('ERRORS', errors)
