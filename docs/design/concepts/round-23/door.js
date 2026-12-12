// Round 23: round 22's door, unchanged, with a choice of shock (?shock=now|soft|wave; bars.js draws it, motion.css moves the form).
// ?motion=today still plays round 18's page-switching; ?refused=quiet still leaves the bars alone on a refusal.
const $ = (s) => document.querySelector(s);
const Q = new URLSearchParams(location.search);
const TODAY = Q.get('motion') === 'today', QUIET = Q.get('refused') === 'quiet';
document.body.dataset.shock = TODAY ? 'now' : ({ now: 'now', soft: 'soft', wave: 'wave' }[Q.get('shock')] || 'soft');
const STILL = matchMedia('(prefers-reduced-motion: reduce)').matches || Q.has('t');
const STATES = ['signin', 'refused', 'code', 'locked', 'firstrun', 'choose', 'prove', 'codes', 'expired', 'in'];
const FORM = { signin: '#f-signin', refused: '#f-signin', locked: '#f-signin', code: '#f-code', firstrun: '#f-firstrun', choose: '#f-choose', prove: '#f-prove', codes: '#f-codes', expired: '#f-expired' };
const FOCUS = { signin: '#password', refused: '#password', code: '#code', firstrun: '#setup', prove: '#prove-code', expired: '#again' };
const K = () => document.body.classList.contains('slow') ? 4 : 1;
const wait = (ms) => new Promise((r) => setTimeout(r, STILL ? 0 : ms * K()));
const flush = (el) => el.getBoundingClientRect();
const state = () => document.body.dataset.state;
const focus = (s) => { const f = FOCUS[s] && $(FOCUS[s]); if (f) f.focus({ preventScroll: true }); };
let moving = false;

// Round 18's go(): the state changes in one frame.
function set(next, show = true) {
  document.body.dataset.state = next;
  $('#err').hidden = next !== 'refused'; $('#lock').hidden = next !== 'locked';
  document.querySelectorAll('.proto a[data-go]').forEach((a) => a.classList.toggle('on', a.dataset.go === next));
  if (show) { document.body.classList.toggle('at-door', next !== 'in'); focus(next); }
  history.replaceState(null, '', '#' + next);
}

// ---- the proposed motion -------------------------------------------------------------------------------------------

// The stack is centred as a block, so a taller or shorter form moves the wordmark. Carry it across instead of jumping.
function glide(y0) {
  const stack = $('.stack'); stack.style.transition = 'none'; stack.style.transform = 'none';
  const d = y0 - $('.wm-box').getBoundingClientRect().top;
  stack.style.transform = `translateY(${d}px)`; flush(stack); stack.style.transition = ''; stack.style.transform = '';
}

// One door screen to another: the old form goes, the wordmark glides to its new place, the new form rises in.
async function swap(next) {
  const from = state(), a = $(FORM[from]), b = $(FORM[next]);
  if (STILL || TODAY) return set(next);
  const dim = (s) => s === 'expired' ? .8 : 1;
  if (dim(from) !== dim(next)) { document.body.dataset.shell = 'on'; cage.to({ side: dim(next), mid: dim(next) }, 300).then(() => { if (state() !== 'expired' && state() !== 'in') document.body.dataset.shell = 'off'; }); }
  if (a === b) { // the same form: a message arrives or goes
    const y0 = $('.wm-box').getBoundingClientRect().top; set(next); glide(y0); return;
  }
  a.classList.add('out'); await wait(110);
  const y0 = $('.wm-box').getBoundingClientRect().top;
  b.classList.add('pre'); set(next); a.classList.remove('out');
  glide(y0); flush(b); b.classList.remove('pre');
}

// Refused: the cage takes a shock (bars.js), the form's light dips for a moment, the words fade in, the form makes
// room and the password line flashes once. The words are never red. With ?refused=quiet the bars do nothing.
async function refuse(next = 'refused') {
  if (!TODAY && !STILL) { if (QUIET) cage.rest(); else { cage.shock(); const b = document.body; b.classList.remove('zap'); flush(b); b.classList.add('zap'); setTimeout(() => b.classList.remove('zap'), 800 * K()); } }
  await swap(next);
  const pw = $('#password'); pw.value = ''; pw.classList.remove('flash'); flush(pw); if (!TODAY) pw.classList.add('flash');
}

// A form asks the server: the button dims and a bead climbs each post until the answer comes.
async function ask(form, ms, then) {
  if (moving) return; moving = true;
  const btn = form.querySelector('.submit'), label = btn.textContent;
  form.classList.add('busy');
  if (TODAY) btn.textContent = 'Please wait…';
  else if (!STILL) { const r = btn.getBoundingClientRect(); cage.ask(r.top + r.height / 2); }
  await wait(ms);
  form.classList.remove('busy'); btn.textContent = label;
  await then();
  moving = false;
}
const onward = async (next) => { if (!TODAY && !STILL) cage.rest(); await swap(next); };

// Entering: the posts brighten, the form goes, the dashboard shows between the posts, then the halves part.
async function enter() {
  const b = document.body;
  if (TODAY && !STILL) { b.classList.add('leaving'); await wait(750); set('in'); b.classList.remove('leaving'); return; } // as App.svelte does now
  if (STILL || TODAY) { if (!TODAY) { cage.set({ open: 1, mid: 0 }); b.dataset.shell = 'on'; } return set('in'); }
  cage.rest(); cage.to({ glow: 1 }, 120);
  b.classList.add('leaving'); b.classList.remove('at-door'); b.dataset.shell = 'on'; b.classList.add('lit');
  cage.to({ mid: 0 }, 240, 'out', 130);
  await cage.to({ open: 1 }, 700, 'inout', 110);
  set('in'); cage.set({ glow: 0 }); b.classList.remove('leaving', 'lit');
}

// Closing over the dashboard: signing out (the dark comes with the bars) or the session expiring (the dashboard
// stays, dimmed). The halves come in from the sides, the posts catch, the form rises.
async function close(next) {
  const b = document.body;
  if (STILL || TODAY) {
    if (TODAY) { b.classList.add('cut'); set(next); flush(b); b.classList.remove('cut'); const s = $('.stack'); s.style.animation = 'none'; flush(s); s.style.animation = ''; return; }
    const d = next === 'expired' ? .8 : 1; cage.set({ open: 0, side: d, mid: d }); b.dataset.shell = next === 'expired' ? 'on' : 'off'; return set(next);
  }
  const dim = next === 'expired' ? .8 : 1;
  cage.set({ side: dim, mid: 0, open: 1, glow: 0 }); b.dataset.shell = 'on';
  set(next, false);
  cage.to({ mid: dim }, 300, 'out', 260);
  const shut = cage.to({ open: 0 }, 560, 'out');
  await wait(380); b.classList.add('at-door'); focus(next);
  await shut; cage.to({ glow: .8 }, 90).then(() => cage.to({ glow: 0 }, 380));
  if (next !== 'expired') b.dataset.shell = 'off';
}

// Anywhere to anywhere, for the links along the bottom.
async function go(next) {
  if (moving || next === state()) return; moving = true;
  if (next === 'in') await enter(); else if (state() === 'in') await close(next); else await swap(next);
  moving = false;
}

function qr() { // a placeholder pattern, not a real key
  const c = $('#qr'), x = c.getContext('2d'), N = 29, s = c.width / N; let seed = 7;
  const r = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  x.fillStyle = '#fff'; x.fillRect(0, 0, c.width, c.width); x.fillStyle = '#06080e';
  const eye = (i, j) => i < 8 && j < 8 || i >= N - 8 && j < 8 || i < 8 && j >= N - 8;
  for (let i = 0; i < N; i++) for (let j = 0; j < N; j++) if (!eye(i, j) && r() < .48) x.fillRect(i * s, j * s, s + .5, s + .5);
  for (const [a, b] of [[0, 0], [N - 7, 0], [0, N - 7]]) { x.fillRect(a * s, b * s, 7 * s, 7 * s); x.fillStyle = '#fff'; x.fillRect((a + 1) * s, (b + 1) * s, 5 * s, 5 * s); x.fillStyle = '#06080e'; x.fillRect((a + 2) * s, (b + 2) * s, 3 * s, 3 * s); }
}

addEventListener('DOMContentLoaded', () => {
  qr();
  const b = document.body; if (Q.get('speed') === 'slow') b.classList.add('slow');
  const on = (id, fn) => $(id).addEventListener('submit', (e) => { e.preventDefault(); fn($(id)); });
  // The waits stand in for the server: about what checking a password or a code takes.
  on('#f-signin', (f) => ask(f, 520, () => $('#password').value ? onward('code') : refuse()));
  on('#f-code', (f) => ask(f, 380, enter)); on('#f-firstrun', (f) => ask(f, 520, () => onward('choose'))); on('#f-choose', () => go('prove'));
  on('#f-prove', (f) => ask(f, 380, () => onward('codes'))); on('#f-codes', (f) => ask(f, 300, enter)); on('#f-expired', (f) => ask(f, 520, enter));
  document.querySelectorAll('[data-go]').forEach((a) => a.addEventListener('click', (e) => { e.preventDefault(); go(a.dataset.go); }));
  document.querySelectorAll('.tune a').forEach((a) => {
    const [k, v] = a.dataset.set.split('='); const cur = Q.get(k) ?? a.parentElement.dataset.default; a.classList.toggle('on', cur === v);
    a.addEventListener('click', (e) => {
      e.preventDefault();
      if (k === 'speed') { b.classList.toggle('slow', v === 'slow'); Q.set(k, v); history.replaceState(null, '', '?' + Q + location.hash); a.parentElement.querySelectorAll('a').forEach((o) => o.classList.toggle('on', o === a)); return; }
      Q.set(k, v); location.href = location.pathname + '?' + Q + location.hash;
    });
  });
  if (TODAY) document.querySelectorAll('.tune [data-default="soft"]').forEach((g) => g.hidden = true);

  // Arriving cold.
  const h = location.hash.slice(1), first = STATES.includes(h) ? h : 'signin';
  if (TODAY) return set(first);
  if (first === 'in') { cage.set({ open: 1, mid: 0, grow: 1 }); b.dataset.shell = 'on'; return set('in'); }
  if (first === 'expired') { cage.set({ side: .8, mid: .8, grow: 1 }); b.dataset.shell = 'on'; }
  if (STILL || first === 'expired') return set(first);
  // The door from nothing: the posts rise first, the bars follow outward, the form fades in while they do.
  set(first, false); cage.to({ grow: 1 }, cage.growTime(), 'lin');
  setTimeout(() => { b.classList.add('at-door'); focus(first); }, 140);
});
