// node cost.mjs [firefox|chromium] [hold ms]  -- what drawing one frame costs, at rest and that far into the shock.
// The page's own draw, run 3 times in a row and flushed, least of 4 goes: a busy machine only ever adds time, so the
// least is the figure. Only the ratio between the two means anything; the times are this machine's.
import { createRequire } from 'node:module';
import { join } from 'node:path';
const require = createRequire(join(process.env.HOME, 'projects/mikroview/frontend/package.json'));
const pw = require('playwright');
const [kind = 'firefox', hold = '200'] = process.argv.slice(2), page = 'round-24/direction-aw-shock-spread.html', key = 'spread', modes = 'now;even;ease';
const b = await pw[kind].launch();
const time = (p) => p.evaluate(() => { const c = document.querySelector('#bars').getContext('2d'); let best = 1e9; for (let k = 0; k < 4; k++) { const t = performance.now(); for (let i = 0; i < 3; i++) { cage._draw(); c.getImageData(0, 0, 1, 1); } best = Math.min(best, (performance.now() - t) / 3); } return best; });
for (const mode of modes.split(';')) {
  const p = await b.newPage({ viewport: { width: 1920, height: 1080 }, deviceScaleFactor: 1 });
  await p.goto(`http://127.0.0.1:8317/concepts/${page}${page.includes('?') ? '&' : '?'}${key}=${mode}&hold=${hold}#signin`);
  await p.waitForTimeout(3000); const rest = await time(p);
  await p.press('#password', 'Enter');
  await p.waitForFunction(() => document.body.dataset.held, null, { timeout: 60000 }); await p.waitForTimeout(300);
  const held = await time(p);
  console.log(kind, mode.padEnd(36), `| ms to draw a frame at rest ${rest.toFixed(1)} | ${hold} ms into the shock ${held.toFixed(1)} | ${(held / rest).toFixed(1)}x`);
  await p.close();
}
await b.close();
