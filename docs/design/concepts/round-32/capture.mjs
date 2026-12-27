// Screenshot the states of index.html as the owner sees them: the whole window, switcher included,
// 1600 wide, scale 1. Every state on the settings page, the cage page where the band shows, and the
// main states in a 1280 window, the narrowest the pages are checked at. Two more at 390, for the record:
// the pages have no phone layout, so those show today's collisions with the new parts in them.
// Usage: node capture.mjs [out dir]   (from this directory; borrows mikroview's playwright) -> shots/
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { dirname, join, resolve } from 'node:path';
import { mkdirSync } from 'node:fs';

const here = dirname(fileURLToPath(import.meta.url));
const require = createRequire(join(process.env.HOME, 'projects/mikroview/frontend/package.json'));
const { chromium } = require('playwright');
const dir = process.argv[2] ? resolve(process.argv[2]) : join(here, 'shots');
mkdirSync(dir, { recursive: true });

const MID = ['off/settings', 'ok/settings', 'failing/cage', 'failing/settings', 'both/cage', 'both/settings', 'test-failed/settings', 'no-address/settings', 'with-storage/cage', 'with-storage-over/cage'];
const PHONE = ['failing/cage', 'failing/settings'];

// Playwright's own build when it is there, else the one this host has.
const fallback = join(process.env.HOME, '.cache/ms-playwright/chromium-1248/chrome-linux64/chrome');
const browser = await chromium.launch().catch(() => chromium.launch({ executablePath: fallback }));
const page = await browser.newPage({ viewport: { width: 1600, height: 1080 }, deviceScaleFactor: 1 });
const errors = [];
page.on('pageerror', (e) => errors.push(String(e)));
page.on('request', (r) => { if (!r.url().startsWith('file:') && !r.url().startsWith('about:')) errors.push('outside request: ' + r.url()); });
await page.goto('file://' + join(here, 'index.html'));
const states = await page.evaluate(() => Object.entries(DATA).map(([id, d]) => [id, !!d.band]));
const shots = [];
for (const [id, band] of states) {
  shots.push([id, 'settings', 'wide']);
  if (band) shots.push([id, 'cage', 'wide']);
}
for (const s of MID) shots.push([...s.split('/'), 'mid']);
for (const s of PHONE) shots.push([...s.split('/'), 'phone']);
for (const [id, pg, w] of shots) {
  await page.evaluate(([s, p, ww]) => go(s, p, ww), [id, pg, w]);
  // Size the window to the page first: a shot that resizes it changed the fallback fonts (round 26).
  const h = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width: 1600, height: Math.max(h, 1080) });
  await page.evaluate(([s, p, ww]) => go(s, p, ww), [id, pg, w]);
  const name = `${id}-${pg}${{ wide: '', mid: '-1280', phone: '-phone' }[w]}`;
  await page.screenshot({ path: join(dir, `${name}.png`) });
  await page.setViewportSize({ width: 1600, height: 1080 });
  console.log(name);
}
await browser.close();
if (errors.length) { console.error(errors.join('\n')); process.exit(1); }
