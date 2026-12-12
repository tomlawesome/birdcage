// node shot.mjs [now|even|ease...]  -- retakes shots/ from the design host.
// One strip for each way of spreading. Every frame is a fresh run of the page stopped at that moment (?hold=), because the
// shock is too quick to photograph as it plays on a busy machine. Times are from the moment the answer comes back.
// Stills cannot show smoothness: they are here to catch things drawn wrong. The live page is the thing to judge.
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { mkdirSync } from 'node:fs';
const require = createRequire(join(process.env.HOME, 'projects/mikroview/frontend/package.json'));
const { chromium } = require('playwright');
const PAGE = 'http://127.0.0.1:8317/concepts/round-24/direction-aw-shock-spread.html';
const only = process.argv.slice(2);
const b = await chromium.launch();
const HIDE = '.proto,.tune{display:none!important}';
mkdirSync('shots', { recursive: true });

async function strip(name, shots, per = 4) {
  const p = await b.newPage({ viewport: { width: per * 484 + 4, height: 100 }, deviceScaleFactor: 1 });
  await p.setContent(`<body style="margin:0;background:#111;display:grid;grid-template-columns:repeat(${per},480px);gap:4px;padding:4px;font:12px monospace;color:#ccc">${shots.map(([t, d]) => `<figure style="margin:0"><img src="data:image/jpeg;base64,${d}" style="width:480px;display:block"><figcaption>${t}</figcaption></figure>`).join('')}</body>`);
  await p.screenshot({ path: `shots/${name}.jpg`, type: 'jpeg', quality: 84, fullPage: true }); await p.close();
}

for (const mode of ['now', 'even', 'ease']) {
  if (only.length && !only.includes(mode)) continue;
  const shots = [], errs = [];
  for (const t of [20, 50, 90, 140, 200, 280, 400, 600]) {
    const p = await b.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 }); p.on('pageerror', (e) => errs.push(e.message)); p.on('console', (m) => m.type() === 'error' && errs.push(m.text()));
    await p.goto(`${PAGE}?spread=${mode}&hold=${t}#signin`); await p.addStyleTag({ content: HIDE }); await p.waitForTimeout(1500); await p.press('#password', 'Enter');
    await p.waitForFunction(() => document.body.dataset.held, null, { timeout: 60000 }); await p.waitForTimeout(700);
    shots.push([`${mode} · ${t} ms`, (await p.screenshot({ type: 'jpeg', quality: 80 })).toString('base64')]); await p.close();
  }
  await strip(`spread-${mode}`, shots); console.log(mode, errs.length ? 'ERRORS ' + errs.join(' | ') : 'ok');
}
await b.close();
