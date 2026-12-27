// Screenshot the states of index.html as the owner sees them: the whole window, switcher included,
// 1600 wide, scale 1. Every state wide; the main settings states in a 1280 window, the narrowest the
// settings page is checked at; the main door states at 390, which the door does support.
// Usage: node capture.mjs [out dir]   (from this directory; uses frontend's playwright, after npm ci there) -> shots/
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { dirname, join, resolve } from 'node:path';
import { existsSync, mkdirSync, readdirSync } from 'node:fs';

const here = dirname(fileURLToPath(import.meta.url));
const require = createRequire(join(here, '../../../../frontend/package.json'));
const { chromium } = require('playwright');
const dir = process.argv[2] ? resolve(process.argv[2]) : join(here, 'shots');
mkdirSync(dir, { recursive: true });

const MID = ['locked', 'disabled', 'unlock-ask', 'unlocked', 'allow-ask', 'allowed', 'both', 'cage-several', 'cage-guessing'];
const PHONE = ['door-held', 'door-prove', 'door-escape', 'door-escape-wrong', 'door-held-sso', 'door-escape-sso'];

// Playwright's own build when it is there, else the newest one this host has.
function launchOptions() {
  if (existsSync(chromium.executablePath())) return {};
  const cache = join(process.env.HOME, '.cache/ms-playwright');
  const found = readdirSync(cache).filter((d) => /^chromium-\d+$/.test(d)).sort((a, b) => Number(b.slice(9)) - Number(a.slice(9)))
    .map((d) => join(cache, d, 'chrome-linux64', 'chrome')).find((p) => existsSync(p));
  return found ? { executablePath: found } : {};
}
const browser = await chromium.launch(launchOptions());
const page = await browser.newPage({ viewport: { width: 1600, height: 1080 }, deviceScaleFactor: 1 });
const errors = [];
page.on('pageerror', (e) => errors.push(String(e)));
page.on('request', (r) => { if (!r.url().startsWith('file:') && !r.url().startsWith('about:') && !r.url().startsWith('data:')) errors.push('outside request: ' + r.url()); });
await page.goto('file://' + join(here, 'index.html'));
const states = await page.evaluate(() => Object.keys(DATA));
const shots = [...states.map((id) => [id, 'wide']), ...MID.map((id) => [id, 'mid']), ...PHONE.map((id) => [id, 'phone'])];
for (const [id, w] of shots) {
  await page.evaluate(([s, ww]) => go(s, ww), [id, w]);
  // Size the window to the page first: a shot that resizes it changed the fallback fonts (round 26).
  const h = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width: 1600, height: Math.max(h, 1080) });
  await page.evaluate(([s, ww]) => go(s, ww), [id, w]);
  const name = `${id}${{ wide: '', mid: '-1280', phone: '-phone' }[w]}`;
  await page.screenshot({ path: join(dir, `${name}.png`) });
  await page.setViewportSize({ width: 1600, height: 1080 });
  console.log(name);
}
await browser.close();
if (errors.length) { console.error(errors.join('\n')); process.exit(1); }
