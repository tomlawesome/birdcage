// The bars, round 24. Round 22's, with one thing changed: how the shock spreads out across the bars (?spread=now|even|ease).
//   now  -- round 22's, as built in #261: a bar turns red from top to bottom the moment the front touches it.
//   even -- the same speed, but the front is a circle with a soft edge: red, heat and the shaking grow in along each bar.
//   ease -- that, and the front is quick off the posts and slows as it goes.
// even and ease also draw the shock with less work (see LEAN below): a frame in the middle of the built shock costs about
// five times a resting frame, which is enough to make a browser drop frames just as the shock spreads.
// Everything else is round 22's: the stage (window.cage), sparsest signals, about three in ten running down, the shock itself.
// `?motion=today` keeps round 18's behaviour for comparison: as frequent as now, all upward.
(() => {
  const c = document.querySelector('#bars'), x = c.getContext('2d');
  const STILL = matchMedia('(prefers-reduced-motion: reduce)').matches;
  const q = new URLSearchParams(location.search), FROZEN = q.has('t') ? +q.get('t') : null, TODAY = q.get('motion') === 'today';
  // seconds between signals: the least, and how much more at most. now = round 18 (about 1 s apart on average); sparser about 1.5 s; sparse about 2 s.
  const [GAP0, GAP1] = { now: [.35, 2.6], sparser: [.5, 3.9], sparse: [.7, 5.2] }[TODAY ? 'now' : q.get('pulses') || 'sparse'] || [.7, 5.2];
  const DOWN = TODAY ? 0 : .3; // the share of signals that run down
  const HOLD_AT = q.has('hold') ? +q.get('hold') / 1000 : null; // ?hold=300 stops the shock 300 ms in, for shot.mjs
  const SPREAD = TODAY ? 'now' : ({ now: 'now', even: 'even', ease: 'ease' }[q.get('spread')] || 'ease');
  let seed = 20261115; const rnd = () => { seed |= 0; seed = seed + 0x6D2B79F5 | 0; let t = Math.imul(seed ^ seed >>> 15, 1 | seed); t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t; return ((t ^ t >>> 14) >>> 0) / 4294967296; };
  const COL = [[57, 135, 229], [25, 158, 112], [232, 176, 90], [215, 106, 158]], RED = [236, 72, 80], AMBER = [232, 176, 90], VOID = '6,8,14';
  const GAP = 210, STEP = 46, PULSE = 130, RISE = 2.6;
  let W, H, D, bars = [], pulses = [], next = .6, open = 0, T = 0;
  function size() {
    D = Math.min(devicePixelRatio || 1, 2); W = innerWidth; H = innerHeight; c.width = W * D; c.height = H * D; bars = [];
    for (let n = 0; W / 2 - GAP - n * STEP > -2; n++) { bars.push({ id: bars.length, x: W / 2 - GAP - n * STEP, side: -1, n, ph: rnd() * 9, sp: .05 + rnd() * .06, k: Math.floor(rnd() * 4) }); bars.push({ id: bars.length, x: W / 2 + GAP + n * STEP, side: 1, n, ph: rnd() * 9, sp: .05 + rnd() * .06, k: Math.floor(rnd() * 4) }); }
  }

  // ---- the stage -------------------------------------------------------------------------------------------------
  // open: 0 shut .. 1 the halves fully apart.  side / mid: how dark the dark is outside / between the posts.
  // glow: the posts, 0 as drawn .. 1 bright.  grow: 0 no bars yet .. 1 all risen.  bead: how strongly beads show.
  const S = { open: 0, mid: 1, side: 1, glow: 0, grow: FROZEN != null || STILL || TODAY ? 1 : 0, bead: 0 }; // door.js raises the bars
  const EASE = { lin: (t) => t, out: (t) => 1 - (1 - t) ** 3, inout: (t) => t < .5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2 };
  const K = () => document.body.classList.contains('slow') ? 4 : 1;
  const GROW_LAG = .03, GROW_ONE = .55;
  let tweens = [], beads = [], shock = null, asking = false, beadY = 0, nextBead = 0, B = 0;
  const drop = (k) => { tweens = tweens.filter((t) => t.k !== k || (t.res(), false)); };
  window.cage = {
    _draw: () => draw(), // for timing a frame from outside (round 24's README, "What a frame costs")
    set(v) { for (const k in v) { drop(k); S[k] = v[k]; } if (FROZEN != null || STILL) draw(); },
    // Move stage values there over ms; resolves when they arrive. Still: at once.
    to(v, ms, ease = 'out', delay = 0) {
      if (FROZEN != null || STILL) { this.set(v); return Promise.resolve(); }
      return Promise.all(Object.keys(v).map((k) => new Promise((res) => { drop(k); tweens.push({ k, to: v[k], t0: performance.now() + delay * K(), dur: ms * K(), ease: EASE[ease], res }); })));
    },
    growTime: () => (GROW_LAG * Math.max(...bars.map((b) => b.n)) + GROW_ONE) * 1000,
    ask(y) { asking = true; beadY = y; nextBead = B; this.set({ bead: 1 }); },   // beads climb the posts from height y
    rest() { asking = false; return this.to({ bead: 0 }, 180); },               // answered: no more beads
    // Refused: the cage takes a shock. It starts on the posts at the button's height and runs out through every bar.
    shock() {
      asking = false; this.set({ bead: 0 }); const y = beadY || H / 2, far = Math.max(...bars.map((b) => b.n));
      const arcs = [{ side: -1, n: 0, y: y - 30, t: 0, life: .11 }, { side: 1, n: 0, y: y + 24, t: .02, life: .11 }];
      for (let i = 0; i < 22; i++) { const n = Math.floor(Math.random() ** 1.5 * far), ay = Math.max(20, Math.min(H - 20, y + (Math.random() - .5) * H * 1.1)); arcs.push({ side: Math.random() < .5 ? -1 : 1, n, y: ay, t: arr(Math.hypot(n * STEP, ay - y)) + Math.random() * .25, life: .06 + Math.random() * .08 }); }
      const embers = []; // each spark throws a few embers that fall and go out
      for (const a of arcs) for (let k = 0; k < 4; k++) embers.push({ a, dx: (Math.random() - .5) * STEP, vx: (Math.random() - .5) * 170, vy: -40 - Math.random() * 170, t: a.t + Math.random() * a.life, life: .35 + Math.random() * .45 });
      shock = { t0: B, y, far, arcs, embers }; rB = -1;
      pulses = pulses.filter((p) => p.stop != null || head(p) < H - 30); // one only just setting off never gets going
      for (const p of pulses) { // every signal in flight is stopped where it is, as the shock reaches it
        const h = head(p); if (h < 30 || h > H - 30 || (p.stop != null && T >= p.tc)) continue;
        p.stop = h; p.tc = T + arr(Math.hypot(p.bar.n * STEP, (p.down ? H - h : h) - y)) * K();
      }
      next = Math.max(next, T + (SPREAD === 'ease' ? 2.45 : 2.2) * K()); // and nothing new until the cage is lit again
    },
  };
  const BEAD = 700, BEAD_LEN = 90, BEAD_EVERY = .55; // px a second, px long, seconds apart
  // The shock. FRONT: how fast it spreads, px a second. A bar is thrown about hardest as the front passes, then
  // trembles and settles. Red arrives with the front and drains back from the far edge to the posts, which go last.
  const FRONT = 2600, HOT = [255, 226, 214];
  // Round 24: how the front spreads. arr(d): seconds for it to get d px from the strike. reach(t): how far it has got.
  // now, even: a steady 2600 px a second. ease: quick off the posts, then slowing: 900 px (the far corners) in 0.55 s.
  const EASE_D = 900, EASE_T = .55, EASE_P = 1.6, EDGE = 150, LATE = SPREAD === 'ease' ? .25 : 0;
  const arr = (d) => SPREAD === 'ease' ? EASE_T * (d / EASE_D) ** EASE_P : d / FRONT;
  const reach = (t) => t <= 0 ? 0 : SPREAD === 'ease' ? EASE_D * (t / EASE_T) ** (1 / EASE_P) : FRONT * t;
  const sm = (t) => t <= 0 ? 0 : t >= 1 ? 1 : t * t * (3 - 2 * t);
  // even, ease: a soft edge runs EDGE px ahead of the front. 0: not touched yet .. 1: the front is here, at full strength.
  // So every point peaks at the moment it does as built, and the strike is at full strength in the first frame.
  let rB = -1, rV = 0; const reachNow = () => { if (rB !== B) { rB = B; rV = reach(B - shock.t0); } return rV; }; // worked out once a frame
  const edge = (d) => SPREAD === 'now' ? 1 : sm((reachNow() + EDGE - d) / EDGE);
  // even, ease: the same picture for a little less work (LEAN). As built, a bar in the shock is a jagged line of 300 points
  // drawn four times over: its own light, its colour, the red glow, the red. Here it is drawn twice: the glow, then one line
  // with the light, the colour and the red folded into its colours.
  const LEAN = SPREAD !== 'now', BASE = [160, 185, 230];
  const dFar = (b) => Math.hypot(b.n * STEP, Math.max(shock.y, H - shock.y)); // the furthest point of a bar from the strike
  const drainOf = (b) => .62 + LATE + (shock.far - b.n) * .024 + (b.n === 0 ? .14 : 0);
  const merged = (b) => { if (!LEAN || !shock || b.n === 0) return false; const t = B - shock.t0; return reachNow() + EDGE > b.n * STEP && t < drainOf(b) + .5; }; // the red is on this bar
  const sn = (i, j) => hsh(i, j) * 2 - 1;
  const fall = (f) => f < .7 ? 1 - .25 * f / .7 : .75 - .2 * (f - .7) / .3; // the red is fainter lower down, as built
  function jolt(b, y) {
    const d = Math.hypot(b.n * STEP, y - shock.y), v0 = B - shock.t0 - arr(d), u = Math.max(0, v0); if (SPREAD === 'now' ? v0 <= 0 : reachNow() + EDGE <= d) return 0;
    const A = (34 * Math.exp(-u * 5.5) + 5 * Math.exp(-u * 1.7)) * (1 - .4 * Math.min(1, d / 900)) * edge(d); if (A < .25) return 0;
    const tb = Math.floor(B * 22); let v = A * (.7 * sn(Math.floor(y / 12) + b.id * 31, tb) + .3 * sn(Math.floor(y / DY) + b.id * 57 + 977, tb + 5));
    if (b.n === 0) v *= .07; else if (b.n === 1 && v * b.side < 0) v = Math.max(-30, Math.min(30, v)); // the posts only quiver; nothing crosses into the form
    return v;
  }
  const calm = (b) => { const u = B - shock.t0 - arr(b.n * STEP); return SPREAD === 'now' ? u <= 0 || u > 1.9 : reachNow() + EDGE <= b.n * STEP || u > 2.6; }; // not reached yet, or settled: the bar is straight
  function redOf(b) { // [how red, how white-hot] this bar is now
    const t = B - shock.t0, ua = t - b.n * STEP / FRONT; if (ua <= 0) return [0, 0];
    const drain = .62 + (shock.far - b.n) * .024 + (b.n === 0 ? .14 : 0);
    return [Math.min(1, ua / .03) * (t < drain ? 1 : Math.max(0, 1 - (t - drain) / .5)), Math.max(0, 1 - ua / .1)];
  }
  // even, ease: the same at one height on a bar, so the red grows as a circle and its edge slides along each bar.
  function redAt(b, y) {
    const t = B - shock.t0, d = Math.hypot(b.n * STEP, y - shock.y), u = t - arr(d), e = edge(d); if (e <= 0) return [0, 0];
    const drain = drainOf(b);
    return [e * (t < drain ? 1 : Math.max(0, 1 - (t - drain) / .5)), Math.min(1, Math.max(0, 1 - (u + EDGE / FRONT) / .1))]; // white-hot in the soft edge, red by the time the front is here
  }
  // The shock knocks the cage's own light out. A bar stays dim after the red has left it, then flickers back on,
  // the bars nearest the posts first.
  const DIM = .26;
  function lit(b) {
    if (!shock || b.n === 0) return 1; const t = B - shock.t0;
    if (SPREAD === 'now') { if (t - b.n * STEP / FRONT <= 0) return 1; }
    else if (reachNow() < dFar(b)) return 1; // even, ease: not until the whole bar is red
    const u = t - (1.25 + LATE + b.n * .04 + hsh(b.id, 7) * .12); if (u < 0) return DIM; if (u > .22) return 1;
    return hsh(b.id * 3, Math.floor(B * 28)) < .25 + u * 3 ? 1 : DIM;
  }
  function stage(now, dt) {
    for (const t of tweens) { if (now < t.t0) continue; t.from ??= S[t.k]; const u = t.dur ? Math.min(1, (now - t.t0) / t.dur) : 1; S[t.k] = t.from + (t.to - t.from) * t.ease(u); if (u >= 1) { t.done = true; t.res(); } }
    tweens = tweens.filter((t) => !t.done);
    if (shock && B - shock.t0 > 2.8 + LATE) shock = null;
    B += dt / K();
    if (asking && B >= nextBead) { beads.push({ t0: B }); nextBead = B + BEAD_EVERY; }
    beads = beads.filter((b) => beadY - (B - b.t0) * BEAD > -BEAD_LEN && (asking || S.bead > 0));
  }
  const top = (b) => { if (S.grow >= 1) return 0; const u = (S.grow * cage.growTime() / 1000 - b.n * GROW_LAG) / GROW_ONE; return H * (1 - EASE.out(Math.max(0, Math.min(1, u)))); };
  const mix = (a, b, u) => a.map((v, i) => Math.round(v + (b[i] - v) * u));

  // ---- round 18, unchanged ---------------------------------------------------------------------------------------
  function step(dt) {
    T += dt;
    if (T >= next) {
      const free = bars.filter((b) => b.n > 0 && !pulses.some((p) => p.bar === b));
      if (free.length) pulses.push(newPulse(free[Math.floor(rnd() * free.length)]));
      next = T + GAP0 + rnd() * rnd() * GAP1;
    }
    pulses = pulses.filter((p) => p.stop != null ? T - p.tc < HOLD : T - p.t0 < RISE + 2.2);
  }
  // About one pulse in four is caught: it stops dead part-way up, the bar is cut there and pulses red, then mends.
  // A signal that runs down is the same thing upside down: head() and p.stop are measured from the bottom for it.
  const my = (p, y) => p.down ? H - y : y;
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
  const newPulse = (bar) => { const p = { bar, col: COL[Math.floor(rnd() * 4)], t0: T, id: Math.floor(rnd() * 1e4), tr: [trace(REACH), trace(REACH), trace(REACH)] }; if (rnd() < .27) { p.stop = H * (.2 + rnd() * .5); p.tc = T + (H + 20 - p.stop) / (H + PULSE + 40) * RISE; } if (DOWN) p.down = rnd() < DOWN; return p; };
  function part(p, k, y) { // what pulse p does at height y to a bar k places away from its own
    y = my(p, y); const d = y - head(p) - k * LAG; if (d <= 0) return 0;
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
  function path(b, ps, y0, y1, P, step) { const c = P || x, bx = b.x + b.side * open, any = ps && ps.length, sh = shock && !calm(b); if (!P) x.beginPath(); if (!any && !sh) { c.moveTo(bx, y0); c.lineTo(bx, y1); return; } y0 = Math.floor(y0 / DY) * DY; const dy = step || DY; for (let y = y0; y <= y1 + DY; y += dy) { const X = bx + (any ? off(b, ps, y) : 0) + (sh ? jolt(b, y) : 0); if (y === y0) c.moveTo(X, y); else c.lineTo(X, y); } }
  function draw() {
    x.setTransform(D, 0, 0, D, 0, 0); x.clearRect(0, 0, W, H); x.lineCap = 'butt'; x.lineJoin = 'miter';
    // round 21: the dark is painted here, either side of the posts and between them, so it parts with the bars
    const L = W / 2 - GAP - open, R = W / 2 + GAP + open;
    if (!TODAY) {
      if (S.side > 0 && L > 0) { x.fillStyle = `rgba(${VOID},${S.side})`; x.fillRect(0, 0, L, H); x.fillRect(R, 0, W - R, H); }
      if (S.mid > 0) { const l = Math.max(0, L), r = Math.min(W, R); x.fillStyle = `rgba(${VOID},${S.mid})`; x.fillRect(l, 0, r - l, H); }
    }
    if (shock) { // a red bloom behind the bars, out from each post; it reaches in between the posts too, behind the form
      const t = B - shock.t0, a = .3 * Math.exp(-t * (SPREAD === 'ease' ? 2 : 2.4)) * (SPREAD === 'now' ? Math.min(1, t / .04) : sm(t / .06)), M = (L + R) / 2, rad = SPREAD === 'now' ? 620 : Math.min(620, 160 + EDGE + reachNow()); // even, ease: the bloom grows with the front
      if (a > .004) for (const [cx, x0, w] of [[L, 0, M], [R, M, W - M]]) { const g = x.createRadialGradient(cx, shock.y, 0, cx, shock.y, rad); g.addColorStop(0, `rgba(${RED},${a})`); g.addColorStop(.5, `rgba(${RED},${a * .35})`); g.addColorStop(1, `rgba(${RED},0)`); x.fillStyle = g; x.fillRect(x0, 0, w, H); }
    }
    const base = x.createLinearGradient(0, 0, 0, H); base.addColorStop(0, 'rgba(160,185,230,.42)'); base.addColorStop(.7, 'rgba(160,185,230,.10)'); base.addColorStop(1, 'rgba(160,185,230,.04)');
    for (const b of bars) {
      const p = near(b), y0 = top(b); if (y0 >= H) continue;
      if (b.n === 0) { // round 21: the posts can glow
        const g = S.glow; x.shadowColor = `rgba(232,176,90,${.45 + .5 * g})`; x.shadowBlur = 14 + 18 * g; x.strokeStyle = g ? `rgb(${mix(AMBER, [255, 240, 210], g)})` : '#e8b05a'; x.lineWidth = 1.5 + .7 * g; path(b, null, y0, H); x.stroke(); x.shadowBlur = 0; continue;
      }
      const P = shock ? new Path2D() : null; b.P = P; // one outline for a bar per frame while the shock is on
      b.m = !!P && merged(b); if (b.m) { path(b, p, y0, H, P); continue; } // drawn once, further down, with the red folded in
      x.globalAlpha = lit(b); x.strokeStyle = base; x.lineWidth = 1.5; path(b, p, y0, H, P); P ? x.stroke(P) : x.stroke();
      const yy = H * (.5 + .62 * Math.sin(T * b.sp * 2.2 + b.ph)), a = .22 + .68 * Math.max(0, Math.sin(T * b.sp * 1.3 + b.ph * 2.1)) ** 2, cc = COL[b.k];
      const g = x.createLinearGradient(0, yy - 200, 0, yy + 200); g.addColorStop(0, `rgba(${cc},0)`); g.addColorStop(.5, `rgba(${cc},${a})`); g.addColorStop(1, `rgba(${cc},0)`);
      x.strokeStyle = g; P ? x.stroke(P) : x.stroke(); x.globalAlpha = 1; x.lineJoin = 'miter';
    }
    for (const p of pulses) { // the disturbed stretch takes the pulse's colour, on its own bar and fainter on the neighbours
      const h = head(p); if (h > H) continue;
      for (const b of bars) {
        if (b.side !== p.bar.side || b.n === 0) continue; const k = Math.abs(b.n - p.bar.n); if (k > 2) continue;
        const y0 = Math.max(0, h + k * LAG), y1 = Math.min(H, y0 + 560); if (y1 <= y0) continue;
        const g = x.createLinearGradient(0, my(p, h + k * LAG), 0, my(p, h + k * LAG + 560)), a = [.85, .5, .28][k] * live(p); g.addColorStop(0, `rgba(${p.col},${a})`); g.addColorStop(.45, `rgba(${p.col},${a * .7})`); g.addColorStop(1, `rgba(${p.col},0)`);
        x.strokeStyle = g; x.lineWidth = k ? 1.2 : 1.5; path(b, near(b), Math.min(my(p, y0), my(p, y1)), Math.max(my(p, y0), my(p, y1))); x.stroke();
      }
    }
    for (const p of pulses) { // the pulse itself, following the bar
      const h = head(p), f = live(p); if (h < -PULSE - 10 || f <= 0) continue; const col = ca(p) > 0 ? RED : p.col;
      const g = x.createLinearGradient(0, my(p, h), 0, my(p, h + PULSE)); g.addColorStop(0, `rgba(${col},0)`); g.addColorStop(.04, `rgba(255,255,255,${.95 * f})`); g.addColorStop(.3, `rgba(${col},${.95 * f})`); g.addColorStop(1, `rgba(${col},0)`);
      x.shadowColor = `rgba(${col},.9)`; x.shadowBlur = 9; x.strokeStyle = g; x.lineWidth = 1.8; { const a = my(p, Math.max(0, h)), c2 = my(p, Math.min(H, h + PULSE)); path(p.bar, near(p.bar), Math.min(a, c2), Math.max(a, c2)); } x.stroke(); x.shadowBlur = 0;
    }
    if (S.bead > 0) for (const bd of beads) for (const b of bars) { // round 21: the bead on the posts while the server is asked
      if (b.n !== 0) continue; const h = beadY - (B - bd.t0) * BEAD, f = S.bead, y0 = Math.max(0, h), y1 = Math.min(beadY, h + BEAD_LEN); if (y1 <= y0) continue;
      const g = x.createLinearGradient(0, h, 0, h + BEAD_LEN); g.addColorStop(0, `rgba(${AMBER},0)`); g.addColorStop(.06, `rgba(255,255,255,${.95 * f})`); g.addColorStop(.35, `rgba(255,222,160,${.9 * f})`); g.addColorStop(1, `rgba(${AMBER},0)`);
      x.shadowColor = `rgba(${AMBER},${.9 * f})`; x.shadowBlur = 10; x.strokeStyle = g; x.lineWidth = 2.2; path(b, null, y0, y1); x.stroke(); x.shadowBlur = 0;
    }
    for (const p of pulses) { // caught: the cut, the red beat, the mend
      const a = ca(p); if (a <= 0) continue;
      const bx = p.bar.x + p.bar.side * open + (shock ? jolt(p.bar, my(p, p.stop)) : 0), y = my(p, p.stop);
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
    if (shock) {
      const t = B - shock.t0;
      for (const b of bars) { // the bars go white-hot as the front passes, then red; the red drains back to the posts
        const y0 = top(b); if (y0 >= H) continue;
        if (SPREAD !== 'now') { // coloured height by height: the front is a circle, and its soft edge shows on every bar it is crossing
          if (b.n === 0 || !b.P) { // the posts, as built but for the colouring
            const g = x.createLinearGradient(0, 0, 0, H); let rm = 0, wm = 0;
            for (let i = 0; i <= 28; i++) { const [r, w] = redAt(b, H * i / 28); rm = Math.max(rm, r); wm = Math.max(wm, w * r); g.addColorStop(i / 28, `rgba(${mix(RED, HOT, w)},${r * fall(i / 28)})`); }
            if (rm <= 0) continue;
            x.shadowColor = `rgba(${RED},${.9 * rm})`; x.shadowBlur = 20; x.strokeStyle = g; x.lineWidth = 2 + .8 * wm; path(b, null, y0, H); x.stroke(); x.shadowBlur = 0; continue;
          }
          if (!b.m) continue;
          // One line for the bar. At each height: its own light (as the first loop above draws it), its colour, then the red, laid over each other.
          const Lt = lit(b), yc = H * (.5 + .62 * Math.sin(T * b.sp * 2.2 + b.ph)), ca = .22 + .68 * Math.max(0, Math.sin(T * b.sp * 1.3 + b.ph * 2.1)) ** 2, cc = COL[b.k];
          const g = x.createLinearGradient(0, 0, 0, H), gl = x.createLinearGradient(0, 0, 0, H); let rm = 0, wm = 0;
          for (let i = 0; i <= 28; i++) {
            const f = i / 28, [r, w] = redAt(b, H * f), cr = mix(RED, HOT, w);
            const ab = (f < .7 ? .42 - .32 * f / .7 : .10 - .06 * (f - .7) / .3) * Lt, ac = ca * Math.max(0, 1 - Math.abs(H * f - yc) / 200) * Lt, ar = r * fall(f);
            const A = 1 - (1 - ab) * (1 - ac) * (1 - ar), kb = ab * (1 - ac) * (1 - ar), kc = ac * (1 - ar);
            g.addColorStop(f, `rgba(${A > 0 ? BASE.map((v, j) => Math.round((v * kb + cc[j] * kc + cr[j] * ar) / A)) : BASE},${A})`);
            gl.addColorStop(f, `rgba(${RED},${.15 * r + .2 * w * r})`); rm = Math.max(rm, r); wm = Math.max(wm, w * r);
          }
          x.lineJoin = 'bevel';
          if (rm > .02) { x.strokeStyle = gl; x.lineWidth = 7; x.stroke(b.P); }
          x.strokeStyle = g; x.lineWidth = 1.5 + .8 * wm; x.stroke(b.P); x.lineJoin = 'miter'; continue;
        }
        const [r, w] = redOf(b); if (r <= 0) continue;
        const col = mix(RED, HOT, w), g = x.createLinearGradient(0, 0, 0, H); g.addColorStop(0, `rgba(${col},${r})`); g.addColorStop(.7, `rgba(${col},${.75 * r})`); g.addColorStop(1, `rgba(${col},${.55 * r})`);
        if (b.n === 0 || !b.P) { x.shadowColor = `rgba(${RED},${.9 * r})`; x.shadowBlur = 20; x.strokeStyle = g; x.lineWidth = 2 + .8 * w; path(b, null, y0, H); x.stroke(); x.shadowBlur = 0; continue; }
        x.lineJoin = 'round'; x.strokeStyle = `rgba(${RED},${.15 * r + .2 * w})`; x.lineWidth = 7; x.stroke(b.P); // a soft glow, cheaper than a shadow on every bar
        x.lineJoin = 'miter'; x.strokeStyle = g; x.lineWidth = 1.5 + .8 * w; x.stroke(b.P);
      }
      const tb = Math.floor(B * 30);
      for (const [i, a] of shock.arcs.entries()) { // sparks jump from one bar to the next
        if (t < a.t || t > a.t + a.life) continue; const b0 = bars[a.n * 2 + (a.side > 0 ? 1 : 0)], b1 = bars[(a.n + 1) * 2 + (a.side > 0 ? 1 : 0)]; if (!b0 || !b1) continue;
        const x0 = b0.x + b0.side * open + jolt(b0, a.y), x1 = b1.x + b1.side * open + jolt(b1, a.y); x.beginPath(); x.moveTo(x0, a.y);
        for (let k = 1; k < 6; k++) x.lineTo(x0 + (x1 - x0) * k / 6, a.y + 9 * sn(i * 13 + k, tb)); x.lineTo(x1, a.y + 5 * sn(i * 13 + 7, tb));
        x.shadowColor = `rgba(${RED},1)`; x.shadowBlur = 12; x.strokeStyle = `rgba(${HOT},.95)`; x.lineWidth = 1.3; x.stroke(); x.shadowBlur = 0;
      }
      for (const e of shock.embers) {
        const u = t - e.t; if (u < 0 || u > e.life) continue; const b0 = bars[e.a.n * 2 + (e.a.side > 0 ? 1 : 0)]; if (!b0) continue;
        const f = 1 - u / e.life; x.fillStyle = `rgba(${mix(RED, HOT, f)},${f})`; x.fillRect(b0.x + b0.side * (open + STEP / 2) + e.dx + e.vx * u, e.a.y + e.vy * u + 520 * u * u, 1.8, 1.8);
      }
    }
  }
  size(); addEventListener('resize', size);
  const st = () => document.body.dataset.state;
  if (FROZEN != null || STILL) { if (!STILL) for (let i = 0; i < FROZEN * 60; i++) step(1 / 60); else T = 20; open = TODAY ? (st() === 'in' ? W : 0) : S.open * W / 2; document.body.dataset.down = pulses.filter((p) => p.down && head(p) > 80 && head(p) < H - 200 && p.stop == null).length + ' ' + pulses.filter((p) => !p.down && head(p) > 80 && head(p) < H - 200 && p.stop == null).length; document.body.dataset.caught = pulses.filter((p) => p.stop != null).map((p) => (T - p.tc).toFixed(2)).join(' '); const d0 = draw; draw = () => { open = TODAY ? (st() === 'in' ? W : 0) : S.open * W / 2; d0(); }; draw(); addEventListener('resize', draw); return; }
  let last = performance.now(), t0open = null;
  (function loop(now) {
    const raw = (now - last) / 1000, dt = Math.min(.05, raw); last = now;
    if (shock && HOLD_AT != null && B - shock.t0 >= HOLD_AT - 1e-6) document.body.dataset.held = 1; // for the camera: the shock stops here
    else { step(dt); stage(now, Math.min(.25, raw)); if (shock && HOLD_AT != null) B = Math.min(B, shock.t0 + HOLD_AT); } // the stage keeps to the clock on a slow machine
    if (!TODAY) open = S.open * W / 2;
    else if (st() === 'in' || document.body.classList.contains('leaving')) { t0open ??= now; const u = Math.min(1, (now - t0open) / (700 * K())); open = (W / 2) * (u < .5 ? 4 * u * u * u : 1 - Math.pow(-2 * u + 2, 3) / 2); } else { t0open = null; open = 0; }
    draw(); requestAnimationFrame(loop);
  })(last);
})();
