// Screenshot every scene of every page in this round.
// Usage: node capture.mjs   (from this directory; borrows mikroview's playwright)
// Each scene is 1600 wide and at least 1000 tall; a taller one is shot whole, the dashed
// fold marking where a 1000 px window ends. Full size at scale 2 to shots/<id>.png,
// and a half-size copy (800 px wide, scale 1) to shots/small/<id>.png for review.
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';
import { readdirSync, mkdirSync } from 'node:fs';

const here = dirname(fileURLToPath(import.meta.url));
const require = createRequire(join(process.env.HOME, 'projects/mikroview/frontend/package.json'));
const { chromium } = require('playwright');

const files = readdirSync(here).filter((f) => /^(direction|shared)-.*\.html$/.test(f));
mkdirSync(join(here, 'shots', 'small'), { recursive: true });

const browser = await chromium.launch();
for (const [scale, dir] of [[2, 'shots'], [0.5, 'shots/small']]) {
  for (const f of files) {
    // A fresh page per file: one long-lived page at scale 0.5 crashed the renderer.
    const page = await browser.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: scale });
    await page.goto('file://' + join(here, f));
    const ids = await page.$$eval('section.scene', (els) => els.map((e) => e.id));
    for (const id of ids) {
      let el = await page.$(`#${id}`);
      // Size the viewport to the scene first: a tall element shot resizes it, and the fallback fonts changed with it.
      const box = await el.boundingBox();
      await page.setViewportSize({ width: Math.ceil(box.width), height: Math.ceil(box.height) });
      el = await page.$(`#${id}`);
      const out = join(here, dir, `${id}.png`);
      await el.screenshot({ path: out });
      console.log(out, Math.ceil(box.height));
    }
    await page.close();
  }
}
await browser.close();
