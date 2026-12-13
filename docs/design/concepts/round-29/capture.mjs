// Screenshot every state of index.html, on both pages, as the owner sees it: the whole window, switcher
// included, 1600 wide, scale 1. States with a quiet top-bar item are also shot with it on (-quiet).
// Usage: node capture.mjs   (from this directory; borrows mikroview's playwright) -> shots/
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';
import { mkdirSync } from 'node:fs';

const here = dirname(fileURLToPath(import.meta.url));
const require = createRequire(join(process.env.HOME, 'projects/mikroview/frontend/package.json'));
const { chromium } = require('playwright');
const dir = join(here, 'shots');
mkdirSync(dir, { recursive: true });

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1600, height: 1080 }, deviceScaleFactor: 1 });
await page.goto('file://' + join(here, 'index.html'));
const ids = await page.$$eval('.sw [data-state]', (els) => els.map((e) => e.dataset.state));
for (const id of ids) {
  const hasQuiet = await page.evaluate((s) => !!DATA[s].quiet, id);
  for (const q of hasQuiet ? [false, true] : [false]) {
    for (const pg of q ? ['cage'] : ['cage', 'settings']) {
      await page.evaluate(([s, p, qq]) => go(s, p, qq), [id, pg, q]);
      // Size the window to the page first: a shot that resizes it changed the fallback fonts (round 26).
      const h = await page.evaluate(() => document.documentElement.scrollHeight);
      await page.setViewportSize({ width: 1600, height: Math.max(h, 1080) });
      await page.screenshot({ path: join(dir, `${id}-${pg}${q ? '-quiet' : ''}.png`) });
      await page.setViewportSize({ width: 1600, height: 1080 });
      console.log(id, pg, q ? 'quiet' : '');
    }
  }
}
await browser.close();
