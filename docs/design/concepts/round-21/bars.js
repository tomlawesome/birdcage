// The bars, round 21. Still, they are round 18's: the same numbers, the same drawing and the same order of random
// draws, so `?t=N` gives round 18's frame. New is the stage that door.js moves (window.cage): how far the two halves
// stand apart, the dark behind them (painted here, so it moves in step with the bars), the amber posts' glow, the
// bead that climbs the posts while the server is asked, a cut on the posts, and the bars rising on a cold load.
// `?motion=today` keeps round 18's behaviour for comparison.
(() => {
  const c = document.querySelector('#bars'), x = c.getContext('2d');
  const STILL = matchMedia('(prefers-reduced-motion: reduce)').matches;
  const q = new URLSearchParams(location.search), FROZEN = q.has('t') ? +q.get('t') : null, TODAY = q.get('motion') === 'today';
  let seed = 20261115; const rnd = () => { seed |= 0; seed = seed + 0x6D2B79F5 | 0; let t = Math.imul(seed ^ seed >>> 15, 1 | seed); t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t; return ((t ^ t >>> 14) >>> 0) / 4294967296; };
  const COL = [[57, 135, 229], [25, 158, 112], [232, 176, 90], [215, 106, 158]], RED = [236, 72, 80], AMBER = [232, 176, 90], VOID = '6,8,14';
  const GAP = 210, STEP = 46, PULSE = 130, RISE = 2.6;
  let W, H, D, bars = [], pulses = [], next = .6, open = 0, T = 0;
  function size() {
    D = Math.min(devicePixelRatio || 1, 2); W = innerWidth; H = innerHeight; c.width = W * D; c.height = H * D; bars = [];
    for (let n = 0; W / 2 - GAP - n * STEP > -2; n++) { bars.push({ x: W / 2 - GAP - n * STEP, side: -1, n, ph: rnd() * 9, sp: .05 + rnd() * .06, k: Math.floor(rnd() * 4) }); bars.push({ x: W / 2 + GAP + n * STEP, side: 1, n, ph: rnd() * 9, sp: .05 + rnd() * .06, k: Math.floor(rnd() * 4) }); }
  }

  // ---- the stage -------------------------------------------------------------------------------------------------
  // open: 0 shut .. 1 the halves fully apart.  side / mid: how dark the dark is outside / between the posts.
  // glow: the posts, 0 as drawn .. 1 bright.  grow: 0 no bars yet .. 1 all risen.  bead: how strongly beads show.
  const S = { open: 0, mid: 1, side: 1, glow: 0, grow: FROZEN != null || STILL || TODAY ? 1 : 0, bead: 0 }; // door.js raises the bars
  const EASE = { lin: (t) => t, out: (t) => 1 - (1 - t) ** 3, inout: (t) => t < .5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2 };
  const K = () => document.body.classList.contains('slow') ? 4 : 1;
  const GROW_LAG = .03, GROW_ONE = .55;
  let tweens = [], beads = [], cuts = [], asking = false, beadY = 0, nextBead = 0, B = 0;
  const drop = (k) => { tweens = tweens.filter((t) => t.k !== k || (t.res(), false)); };
  window.cage = {
    set(v) { for (const k in v) { drop(k); S[k] = v[k]; } if (FROZEN != null || STILL) draw(); },
    // Move stage values there over ms; resolves when they arrive. Still: at once.
    to(v, ms, ease = 'out', delay = 0) {
      if (FROZEN != null || STILL) { this.set(v); return Promise.resolve(); }
      return Promise.all(Object.keys(v).map((k) => new Promise((res) => { drop(k); tweens.push({ k, to: v[k], t0: performance.now() + delay * K(), dur: ms * K(), ease: EASE[ease], res }); })));
    },
    growTime: () => (GROW_LAG * Math.max(...bars.map((b) => b.n)) + GROW_ONE) * 1000,
    ask(y) { asking = true; beadY = y; nextBead = B; this.set({ bead: 1 }); },   // beads climb the posts from height y
    rest() { asking = false; return this.to({ bead: 0 }, 180); },               // answered: no more beads
    shock() { asking = false; this.set({ bead: 0 }); shockT = B; },             // refused: red runs out through every bar from the posts, and back
    cut() { asking = false; const y = Math.max(H * .14, beads.length ? beadY - (B - beads[beads.length - 1].t0) * BEAD : beadY - 60); this.set({ bead: 0 }); for (const b of bars) if (b.n === 0) cuts.push({ bar: b, stop: y, tc: T }); },
  };
  const BEAD = 700, BEAD_LEN = 90, BEAD_EVERY = .55; // px a second, px long, seconds apart
  let shockT = -1e9; const SHOCK_LAG = .011; // seconds later for each bar further from the form
  const shockAt = (b) => { const u = B - shockT - b.n * SHOCK_LAG; return u <= 0 ? 0 : u < .05 ? u / .05 : u < .15 ? 1 : Math.max(0, 1 - (u - .15) / .55) ** 2; };
  function stage(now, dt) {
    for (const t of tweens) { if (now < t.t0) continue; t.from ??= S[t.k]; const u = t.dur ? Math.min(1, (now - t.t0) / t.dur) : 1; S[t.k] = t.from + (t.to - t.from) * t.ease(u); if (u >= 1) { t.done = true; t.res(); } }
    tweens = tweens.filter((t) => !t.done);
    B += dt / K();
    if (asking && B >= nextBead) { beads.push({ t0: B }); nextBead = B + BEAD_EVERY; }
    beads = beads.filter((b) => beadY - (B - b.t0) * BEAD > -BEAD_LEN && (asking || S.bead > 0));
    cuts = cuts.filter((p) => T - p.tc < HOLD);
  }
  const top = (b) => { if (S.grow >= 1) return 0; const u = (S.grow * cage.growTime() / 1000 - b.n * GROW_LAG) / GROW_ONE; return H * (1 - EASE.out(Math.max(0, Math.min(1, u)))); };
  const mix = (a, b, u) => a.map((v, i) => Math.round(v + (b[i] - v) * u));

  // ---- round 18, unchanged ---------------------------------------------------------------------------------------
  function step(dt) {
    T += dt;
    if (T >= next) {
      const free = bars.filter((b) => b.n > 0 && !pulses.some((p) => p.bar === b));
      if (free.length) pulses.push(newPulse(free[Math.floor(rnd() * free.length)]));
      next = T + .35 + rnd() * rnd() * 2.6;
    }
    pulses = pulses.filter((p) => p.stop != null ? T - p.tc < HOLD : T - p.t0 < RISE + 2.2);
  }
  // About one pulse in four is caught: it stops dead part-way up, the bar is cut there and pulses red, then mends.
  const head = (p) => { const h = H + 20 - (T - p.t0) / RISE * (H + PULSE + 40); return p.stop != null ? Math.max(h, p.stop) : h; };
  const ca = (p) => p.stop == null ? -1 : T - p.tc; // seconds since it was caught
  const live = (p) => { const a = ca(p); return a <= 0 ? 1 : Math.max(0, 1 - a / .4); };
  const HOLD = 2.7;
  const DY = 3, REACH = 62, NEAR = [1, .34, .13], LAG = 26;
  const hsh = (i, j) => { const v = Math.sin(i * 127.1 + j * 311.7) * 43758.5453; return v - Math.floor(v); };
  function trace(big) {
    const n = Math.ceil((innerHeight + 400) / DY), a = new Float32Array(n); let burst = 0, sign = 1, hold = 0;
    for (let i = 0; i < n; i++) {
      if (burst <= 0 && rnd() < .07) burst = 3 + Math.floor(rnd() * rnd() * 26);
      if (burst > 0) {
        burst--; if (hold > 0) { hold--; a[i] = a[i - 1] || 0; continue; }
        sign = rnd() < .72 ? -sign : sign; a[i] = sign * (3 + Math.pow(rnd(), 3.2) * big); if (rnd() < .22) a[i] = 0; if (rnd() < .18) hold = 1 + Math.floor(rnd() * 3);
      } else a[i] = rnd() < .1 ? (rnd() - .5) * 5 : 0;
    }
    return a;
  }
  const newPulse = (bar) => { const p = { bar, col: COL[Math.floor(rnd() * 4)], t0: T, id: Math.floor(rnd() * 1e4), tr: [trace(REACH), trace(REACH), trace(REACH)] }; if (rnd() < .27) { p.stop = H * (.2 + rnd() * .5); p.tc = T + (H + 20 - p.stop) / (H + PULSE + 40) * RISE; } return p; };
  function part(p, k, y) { // what pulse p does at height y to a bar k places away from its own
    const d = y - head(p) - k * LAG; if (d <= 0) return 0;
    const env = Math.min(1, d / 5) * (d < 240 ? 1 : Math.max(0, 1 - (d - 240) / 320)); if (env <= 0) return 0;
    const i = Math.max(0, Math.floor((y + 120) / DY)), v = p.tr[k][i] || 0; if (!v) return 0;
    return v * NEAR[k] * env * live(p) * (.45 + 1.0 * hsh(i + p.id + k * 97, Math.floor(T * 13)));
  }
  const near = (b) => b.n === 0 ? [] : pulses.filter((p) => p.bar.side === b.side && Math.abs(p.bar.n - b.n) <= 2);
  function off(b, ps, y) {
    let v = 0; for (const p of ps) v += part(p, Math.abs(p.bar.n - b.n), y);
    v = Math.max(-REACH, Math.min(REACH, v));
    if (b.n === 1 && v * b.side < 0) v = Math.max(-36, Math.min(36, v)); // never across the amber posts into the form
    return v;
  }
  function path(b, ps, y0, y1) { const bx = b.x + b.side * open; x.beginPath(); if (!ps || !ps.length) { x.moveTo(bx, y0); x.lineTo(bx, y1); return; } y0 = Math.floor(y0 / DY) * DY; for (let y = y0; y <= y1 + DY; y += DY) { const X = bx + off(b, ps, y); if (y === y0) x.moveTo(X, y); else x.lineTo(X, y); } }
  function draw() {
    x.setTransform(D, 0, 0, D, 0, 0); x.clearRect(0, 0, W, H); x.lineCap = 'butt'; x.lineJoin = 'miter';
    // round 21: the dark is painted here, either side of the posts and between them, so it parts with the bars
    const L = W / 2 - GAP - open, R = W / 2 + GAP + open;
    if (!TODAY) {
      if (S.side > 0 && L > 0) { x.fillStyle = `rgba(${VOID},${S.side})`; x.fillRect(0, 0, L, H); x.fillRect(R, 0, W - R, H); }
      if (S.mid > 0) { const l = Math.max(0, L), r = Math.min(W, R); x.fillStyle = `rgba(${VOID},${S.mid})`; x.fillRect(l, 0, r - l, H); }
    }
    const base = x.createLinearGradient(0, 0, 0, H); base.addColorStop(0, 'rgba(160,185,230,.42)'); base.addColorStop(.7, 'rgba(160,185,230,.10)'); base.addColorStop(1, 'rgba(160,185,230,.04)');
    for (const b of bars) {
      const p = near(b), y0 = top(b); if (y0 >= H) continue;
      if (b.n === 0) { // round 21: the posts can glow
        const g = S.glow; x.shadowColor = `rgba(232,176,90,${.45 + .5 * g})`; x.shadowBlur = 14 + 18 * g; x.strokeStyle = g ? `rgb(${mix(AMBER, [255, 240, 210], g)})` : '#e8b05a'; x.lineWidth = 1.5 + .7 * g; path(b, null, y0, H); x.stroke(); x.shadowBlur = 0; continue;
      }
      x.strokeStyle = base; x.lineWidth = 1.5; path(b, p, y0, H); x.stroke();
      const yy = H * (.5 + .62 * Math.sin(T * b.sp * 2.2 + b.ph)), a = .22 + .68 * Math.max(0, Math.sin(T * b.sp * 1.3 + b.ph * 2.1)) ** 2, cc = COL[b.k];
      const g = x.createLinearGradient(0, yy - 200, 0, yy + 200); g.addColorStop(0, `rgba(${cc},0)`); g.addColorStop(.5, `rgba(${cc},${a})`); g.addColorStop(1, `rgba(${cc},0)`);
      x.strokeStyle = g; path(b, p, y0, H); x.stroke();
    }
    for (const p of pulses) { // the disturbed stretch takes the pulse's colour, on its own bar and fainter on the neighbours
      const h = head(p); if (h > H) continue;
      for (const b of bars) {
        if (b.side !== p.bar.side || b.n === 0) continue; const k = Math.abs(b.n - p.bar.n); if (k > 2) continue;
        const y0 = Math.max(0, h + k * LAG), y1 = Math.min(H, y0 + 560); if (y1 <= y0) continue;
        const g = x.createLinearGradient(0, h + k * LAG, 0, h + k * LAG + 560), a = [.85, .5, .28][k] * live(p); g.addColorStop(0, `rgba(${p.col},${a})`); g.addColorStop(.45, `rgba(${p.col},${a * .7})`); g.addColorStop(1, `rgba(${p.col},0)`);
        x.strokeStyle = g; x.lineWidth = k ? 1.2 : 1.5; path(b, near(b), y0, y1); x.stroke();
      }
    }
    for (const p of pulses) { // the pulse itself, following the bar
      const h = head(p), f = live(p); if (h < -PULSE - 10 || f <= 0) continue; const col = ca(p) > 0 ? RED : p.col;
      const g = x.createLinearGradient(0, h, 0, h + PULSE); g.addColorStop(0, `rgba(${col},0)`); g.addColorStop(.04, `rgba(255,255,255,${.95 * f})`); g.addColorStop(.3, `rgba(${col},${.95 * f})`); g.addColorStop(1, `rgba(${col},0)`);
      x.shadowColor = `rgba(${col},.9)`; x.shadowBlur = 9; x.strokeStyle = g; x.lineWidth = 1.8; path(p.bar, near(p.bar), Math.max(0, h), Math.min(H, h + PULSE)); x.stroke(); x.shadowBlur = 0;
    }
    if (S.bead > 0) for (const bd of beads) for (const b of bars) { // round 21: the bead on the posts while the server is asked
      if (b.n !== 0) continue; const h = beadY - (B - bd.t0) * BEAD, f = S.bead, y0 = Math.max(0, h), y1 = Math.min(beadY, h + BEAD_LEN); if (y1 <= y0) continue;
      const g = x.createLinearGradient(0, h, 0, h + BEAD_LEN); g.addColorStop(0, `rgba(${AMBER},0)`); g.addColorStop(.06, `rgba(255,255,255,${.95 * f})`); g.addColorStop(.35, `rgba(255,222,160,${.9 * f})`); g.addColorStop(1, `rgba(${AMBER},0)`);
      x.shadowColor = `rgba(${AMBER},${.9 * f})`; x.shadowBlur = 10; x.strokeStyle = g; x.lineWidth = 2.2; path(b, null, y0, y1); x.stroke(); x.shadowBlur = 0;
    }
    for (const p of pulses.concat(cuts)) { // caught: the cut, the red beat, the mend
      const a = ca(p); if (a <= 0) continue;
      const bx = p.bar.x + p.bar.side * open, y = p.stop;
      const beat = Math.exp(-a * 1.25) * (.5 + .5 * Math.cos(a * 15)) + .22 * Math.max(0, 1 - a / HOLD), A = Math.min(1, beat) * Math.min(1, (HOLD - a) / .5);
      const gap = 8 * (a < .1 ? a / .1 : a < 1.7 ? 1 : Math.max(0, 1 - (a - 1.7) / .8));
      const g = x.createLinearGradient(0, y - 190, 0, y + 190); g.addColorStop(0, `rgba(${RED},0)`); g.addColorStop(.5, `rgba(${RED},${A})`); g.addColorStop(1, `rgba(${RED},0)`);
      x.shadowColor = `rgba(${RED},${A})`; x.shadowBlur = 12; x.strokeStyle = g; x.lineWidth = 1.8; x.beginPath(); x.moveTo(bx, y - 190); x.lineTo(bx, y + 190); x.stroke(); x.shadowBlur = 0;
      if (gap > .3) {
        x.clearRect(bx - 5, y - gap, 10, gap * 2);
        if (!TODAY) { x.fillStyle = `rgba(${VOID},${Math.max(S.side, bx > L && bx < R ? S.mid : 0)})`; x.fillRect(bx - 5, y - gap, 10, gap * 2); }
        x.strokeStyle = `rgba(${RED},${Math.min(1, .35 + A)})`; x.lineWidth = 1.5; x.beginPath(); x.moveTo(bx - 5, y - gap); x.lineTo(bx + 5, y - gap); x.moveTo(bx - 5, y + gap); x.lineTo(bx + 5, y + gap); x.stroke();
      }
    }
    if (B - shockT < 2) for (const b of bars) { // round 21, refused=shock: the whole cage goes red and comes back
      const s = shockAt(b), y0 = top(b); if (s <= 0 || y0 >= H) continue;
      const g = x.createLinearGradient(0, 0, 0, H); g.addColorStop(0, `rgba(${RED},${.95 * s})`); g.addColorStop(.7, `rgba(${RED},${.6 * s})`); g.addColorStop(1, `rgba(${RED},${.4 * s})`);
      if (b.n === 0) { x.shadowColor = `rgba(${RED},${.9 * s})`; x.shadowBlur = 16; }
      x.strokeStyle = g; x.lineWidth = b.n === 0 ? 1.9 : 1.5; path(b, b.n === 0 ? null : near(b), y0, H); x.stroke(); x.shadowBlur = 0;
    }
  }
  size(); addEventListener('resize', size);
  const st = () => document.body.dataset.state;
  if (FROZEN != null || STILL) { if (!STILL) for (let i = 0; i < FROZEN * 60; i++) step(1 / 60); else T = 20; open = TODAY ? (st() === 'in' ? W : 0) : S.open * W / 2; document.body.dataset.caught = pulses.filter((p) => p.stop != null).map((p) => (T - p.tc).toFixed(2)).join(' '); const d0 = draw; draw = () => { open = TODAY ? (st() === 'in' ? W : 0) : S.open * W / 2; d0(); }; draw(); addEventListener('resize', draw); return; }
  let last = performance.now(), t0open = null;
  (function loop(now) {
    const dt = Math.min(.05, (now - last) / 1000); last = now; step(dt); stage(now, dt);
    if (!TODAY) open = S.open * W / 2;
    else if (st() === 'in' || document.body.classList.contains('leaving')) { t0open ??= now; const u = Math.min(1, (now - t0open) / (700 * K())); open = (W / 2) * (u < .5 ? 4 * u * u * u : 1 - Math.pow(-2 * u + 2, 3) / 2); } else { t0open = null; open = 0; }
    draw(); requestAnimationFrame(loop);
  })(last);
})();
