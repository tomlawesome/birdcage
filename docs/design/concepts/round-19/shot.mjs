// node shot.mjs [scene...]  -- retakes shots/ from the design host.
// Each transition is played at quarter speed and photographed as it goes; the caption on a frame is the time it
// would be at full speed. `stills` checks that every resting screen is pixel-for-pixel round 18's.
import { createRequire } from 'node:module';
import { join } from 'node:path';
const require = createRequire(join(process.env.HOME, 'projects/mikroview/frontend/package.json'));
const { chromium } = require('playwright');
const HOST = 'http://127.0.0.1:8317/concepts';
const PAGE = `${HOST}/round-19/direction-ao-door-motion.html`;
const only = process.argv.slice(2);
const b = await chromium.launch();
const HIDE = '.proto,.tune{display:none!important}';

// name, query, where it starts, what the person does, how long it runs at full speed (ms), frames
const type = (sel, v) => async (p) => { await p.fill(sel, v); await p.press(sel, 'Enter'); };
const go = (s) => (p) => p.evaluate((s) => { go(s); }, s);
const SCENES = [
  ['1-arrive', '', null, null, 1100, 8],
  ['2-password-accepted', '', 'signin', type('#password', 'correct horse'), 1100, 8],
  ['3-refused', '', 'signin', type('#password', ''), 1500, 8],
  ['3c-refused-shock', 'refused=shock', 'signin', type('#password', ''), 1500, 8],
  ['3b-refused-caught', 'refused=caught', 'signin', type('#password', ''), 1900, 8],
  ['4-enter', '', 'code', type('#code', '123456'), 1300, 8],
  ['5-sign-out', '', 'in', go('signin'), 1100, 8],
  ['6-expire', '', 'in', go('expired'), 1100, 8],
  ['7-resume', '', 'expired', type('#again', 'correct horse'), 1500, 8],
  ['8-first-run-steps', '', 'firstrun', go('choose'), 600, 8],
  ['today-2-password-accepted', 'motion=today', 'signin', type('#password', 'correct horse'), 1100, 8],
  ['today-4-enter', 'motion=today', 'code', type('#code', '123456'), 1300, 8],
  ['today-5-sign-out', 'motion=today', 'in', go('signin'), 1100, 8],
];

async function strip(name, shots) {
  const p = await b.newPage({ viewport: { width: 1936, height: 100 }, deviceScaleFactor: 1 });
  await p.setContent(`<body style="margin:0;background:#111;display:grid;grid-template-columns:repeat(4,480px);gap:4px;padding:4px;font:12px monospace;color:#ccc">${shots.map(([t, d]) => `<figure style="margin:0"><img src="data:image/jpeg;base64,${d}" style="width:480px;display:block"><figcaption style="padding:3px 2px">${t} ms</figcaption></figure>`).join('')}</body>`);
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

if (!only.length || only.includes('stills')) {
  // Two builds of the same picture differ by a rounding step here and there; more than that is a real difference.
  const cmp = await b.newPage();
  for (const [st, t] of [['signin', 12], ['signin', 12.75], ['signin', 14], ['refused', 12], ['code', 9], ['firstrun', 10], ['choose', 14], ['prove', 20], ['codes', 30], ['expired', 24], ['locked', 17], ['in', 5]]) {
    const snap = async (url) => { const p = await b.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 }); await p.goto(url); await p.addStyleTag({ content: HIDE }); await p.waitForTimeout(1300); const s = await p.screenshot({ type: 'png' }); await p.close(); return 'data:image/png;base64,' + s.toString('base64'); };
    const a = await snap(`${HOST}/round-18/direction-an-bars-all-screens.html?t=${t}#${st}`), c = await snap(`${PAGE}?t=${t}#${st}`);
    const [max, over] = await cmp.evaluate(async ([a, c]) => {
      const px = async (u) => { const i = new Image(); i.src = u; await i.decode(); const k = new OffscreenCanvas(i.width, i.height).getContext('2d'); k.drawImage(i, 0, 0); return k.getImageData(0, 0, i.width, i.height).data; };
      const A = await px(a), C = await px(c); let max = 0, over = 0;
      for (let i = 0; i < A.length; i += 4) { const d = Math.max(Math.abs(A[i] - C[i]), Math.abs(A[i + 1] - C[i + 1]), Math.abs(A[i + 2] - C[i + 2])); if (d > max) max = d; if (d > 6) over++; }
      return [max, over];
    }, [a, c]);
    console.log('still', st, t, over > 4 ? 'DIFFERS' : 'same as round 18', `(largest step ${max} of 255; ${over} pixels past 6)`);
  }
}
await b.close();
