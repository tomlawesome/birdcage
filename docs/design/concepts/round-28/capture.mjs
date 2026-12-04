// Screenshot every state of index.html as the owner sees it: the switcher, the live scene and its "Check:" card.
// Usage: node capture.mjs   (from this directory; borrows mikroview's playwright)
// The window is 1920 wide at scale 1, so the 1600 px scene is shown at its real size; each shot is the whole page.
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';
import { mkdirSync } from 'node:fs';

const here = dirname(fileURLToPath(import.meta.url));
const require = createRequire(join(process.env.HOME, 'projects/mikroview/frontend/package.json'));
const { chromium } = require('playwright');

mkdirSync(join(here, 'shots'), { recursive: true });
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1920, height: 1100 }, deviceScaleFactor: 1 });
await page.goto('file://' + join(here, 'index.html'));
const ids = await page.$$eval('.x-sw button', (els) => els.map((e) => e.dataset.id));
for (const id of ids) {
  await page.click(`.x-sw button[data-id="${id}"]`);
  const h = await page.$eval('.scene.cur', (e) => e.offsetHeight);
  const out = join(here, 'shots', `${id}.png`);
  await page.screenshot({ path: out, fullPage: true });
  console.log(out, h);
}
await browser.close();
