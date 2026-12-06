// Screenshot every state of index.html, on both pages.
// Usage: node capture.mjs [review-dir]   (from this directory; borrows mikroview's playwright)
// shots/<state>-cage.png and shots/<state>-settings.png: the app's screen alone, 1600 wide, scale 2.
// With a review-dir: the whole window as the owner sees it, switcher included, at scale 1 (not committed).
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';
import { mkdirSync } from 'node:fs';

const here = dirname(fileURLToPath(import.meta.url));
const require = createRequire(join(process.env.HOME, 'projects/mikroview/frontend/package.json'));
const { chromium } = require('playwright');
const url = 'file://' + join(here, 'index.html');
const review = process.argv[2];

const browser = await chromium.launch();
for (const [scale, dir] of review ? [[2, join(here, 'shots')], [1, review]] : [[2, join(here, 'shots')]]) {
  mkdirSync(dir, { recursive: true });
  const page = await browser.newPage({ viewport: { width: 1600, height: 1080 }, deviceScaleFactor: scale });
  await page.goto(url);
  const ids = await page.$$eval('.sw [data-state]', (els) => els.map((e) => e.dataset.state));
  for (const id of ids) {
    for (const pg of ['cage', 'settings']) {
      await page.evaluate(([s, p]) => go(s, p), [id, pg]);
      // Size the window to the page first: a shot that resizes it changed the fallback fonts (round 26).
      const h = await page.evaluate(() => document.documentElement.scrollHeight);
      await page.setViewportSize({ width: 1600, height: Math.max(h, 1080) });
      const out = join(dir, `${id}-${pg}.png`);
      if (scale === 2) await (await page.$(`#${pg}`)).screenshot({ path: out });
      else await page.screenshot({ path: out });
      await page.setViewportSize({ width: 1600, height: 1080 });
      if (scale === 2) console.log(id, pg);
    }
  }
  await page.close();
}
await browser.close();
