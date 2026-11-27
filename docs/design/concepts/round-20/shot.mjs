// node shot.mjs [scene...]  -- retakes shots/ from the design host.
// Each transition is played at quarter speed and photographed as it goes; the caption on a frame is the time it
// would be at full speed. The shock is too quick for that on a busy machine: each of its frames is a fresh run
// stopped at that moment (?hold=). `density` and `directions` photograph the resting door.
import { createRequire } from 'node:module';
import { join } from 'node:path';
const require = createRequire(join(process.env.HOME, 'projects/mikroview/frontend/package.json'));
const { chromium } = require('playwright');
const HOST = 'http://127.0.0.1:8317/concepts';
const PAGE = `${HOST}/round-20/direction-ap-door-motion.html`;
const only = process.argv.slice(2);
const b = await chromium.launch();
const HIDE = '.proto,.tune{display:none!important}';

// name, query, where it starts, what the person does, how long it runs at full speed (ms), frames, first frame (ms)
const type = (sel, v) => async (p) => { await p.fill(sel, v); await p.press(sel, 'Enter'); };
const go = (s) => (p) => p.evaluate((s) => { go(s); }, s);
const SCENES = [
  ['1-arrive', '', null, null, 1100, 8],
  ['2-password-accepted', '', 'signin', type('#password', 'correct horse'), 1100, 8],
  ['3b-refused-quiet', 'refused=quiet', 'signin', type('#password', ''), 1500, 8],
  ['4-enter', '', 'code', type('#code', '123456'), 1300, 8],
  ['5-sign-out', '', 'in', go('signin'), 1100, 8],
  ['6-expire', '', 'in', go('expired'), 1100, 8],
  ['7-resume', '', 'expired', type('#again', 'correct horse'), 1500, 8],
  ['8-first-run-steps', '', 'firstrun', go('choose'), 600, 8],
  ['today-2-password-accepted', 'motion=today', 'signin', type('#password', 'correct horse'), 1100, 8],
  ['today-4-enter', 'motion=today', 'code', type('#code', '123456'), 1300, 8],
  ['today-5-sign-out', 'motion=today', 'in', go('signin'), 1100, 8],
];

async function strip(name, shots, per = 4) {
  const p = await b.newPage({ viewport: { width: per * 484 + 4, height: 100 }, deviceScaleFactor: 1 });
  await p.setContent(`<body style="margin:0;background:#111;display:grid;grid-template-columns:repeat(${per},480px);gap:4px;padding:4px;font:12px monospace;color:#ccc">${shots.map(([t, d]) => `<figure style="margin:0"><img src="data:image/jpeg;base64,${d}" style="width:480px;display:block"><figcaption style="padding:3px 2px">${typeof t === 'number' ? t + ' ms' : t}</figcaption></figure>`).join('')}</body>`);
  await p.screenshot({ path: `shots/${name}.jpg`, type: 'jpeg', quality: 84, fullPage: true }); await p.close();
}

for (const [name, q, start, act, ms, n] of SCENES) {
  if (only.length && !only.includes(name)) continue;
  const p = await b.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  const errs = []; p.on('pageerror', (e) => errs.push(e.message)); p.on('console', (m) => m.type() === 'error' && errs.push(m.text()));
  await p.addInitScript((css) => addEventListener('DOMContentLoaded', () => { const s = document.createElement('style'); s.textContent = css; document.head.append(s); }), HIDE);
  const url = `${PAGE}?speed=slow${q ? '&' + q : ''}#${start ?? 'signin'}`;
  if (start) { await p.goto(url); await p.waitForTimeout(start === 'in' || start === 'expired' ? 600 : 5200); } // let the arrival finish
  const t0 = Date.now(); if (start) await act(p); else await p.goto(url, { waitUntil: 'commit' });
  const shots = [];
  for (let i = 0; i < n; i++) {
    const due = (i + (start ? 0.5 : 0.35)) * ms * 4 / n; const lag = due - (Date.now() - t0); if (lag > 0) await p.waitForTimeout(lag);
    const at = Date.now() - t0; shots.push([Math.round(at / 4), (await p.screenshot({ type: 'jpeg', quality: 80 })).toString('base64')]);
  }
  await p.close(); await strip(name, shots);
  console.log(name, errs.length ? 'ERRORS ' + errs.join(' | ') : 'ok');
}

// the shock, in two strips: the strike, then the cage settling. Times are from the moment the answer comes back.
for (const [name, at] of [['3-refused-shock', [20, 60, 110, 170, 240, 320, 420, 550]], ['3-refused-shock-after', [700, 900, 1100, 1300, 1500, 1750, 2000, 2500]]]) {
  if (only.length && !only.includes(name)) continue;
  const shots = [], errs = [];
  for (const t of at) {
    const p = await b.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 }); p.on('pageerror', (e) => errs.push(e.message));
    await p.goto(`${PAGE}?hold=${t}#signin`); await p.addStyleTag({ content: HIDE }); await p.waitForTimeout(1500); await p.press('#password', 'Enter');
    await p.waitForFunction(() => document.body.dataset.held, null, { timeout: 60000 }); await p.waitForTimeout(700);
    shots.push([`${t} ms`, (await p.screenshot({ type: 'jpeg', quality: 80 })).toString('base64')]); await p.close();
  }
  await strip(name, shots); console.log(name, errs.length ? 'ERRORS ' + errs.join(' | ') : 'ok');
}

if (!only.length || only.includes('density')) { // the resting door at each signal density, the same moment in each
  const shots = [];
  for (const d of ['now', 'sparser', 'sparse']) for (const t of [14, 31]) {
    const p = await b.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 }); await p.goto(`${PAGE}?t=${t}&pulses=${d}#signin`); await p.addStyleTag({ content: HIDE }); await p.waitForTimeout(900);
    shots.push([`${d} at ${t} s`, (await p.screenshot({ type: 'jpeg', quality: 80 })).toString('base64')]); await p.close();
  }
  await strip('9-density', shots, 2); console.log('9-density ok');
}
if (!only.length || only.includes('directions')) { // the resting door half a second apart, at a moment with a signal going each way
  const p = await b.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 }); let t = 12;
  for (; t < 90; t += .5) { await p.goto(`${PAGE}?t=${t}#signin`); const [d, u] = (await p.evaluate(() => document.body.dataset.down)).split(' ').map(Number); if (d && u) break; }
  const shots = [];
  for (let i = 0; i < 4; i++) { await p.goto(`${PAGE}?t=${t + i * .4}#signin`); await p.addStyleTag({ content: HIDE }); await p.waitForTimeout(500); shots.push([`${(i * .4).toFixed(1)} s`, (await p.screenshot({ type: 'jpeg', quality: 80 })).toString('base64')]); }
  await p.close(); await strip('9b-directions', shots); console.log('9b-directions ok at', t);
}
await b.close();
