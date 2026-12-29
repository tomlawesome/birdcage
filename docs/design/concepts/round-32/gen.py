#!/usr/bin/env python3
"""Round 32: phone alerts (#60). Direction BC "a fourth section and a band".
The screens are not redrawn: base/ holds the built cage and settings pages frozen from the running app
(base/snap.mjs), with the app's own style sheet. This file adds only what is new: the `phone alerts`
section after `keys`, and the amber band while sending fails.
Generates index.html only: one screen that works like the app, a switcher above it (owner 124a).
Run here: python3 gen.py"""
import json
import os
import re

HERE = os.path.dirname(os.path.abspath(__file__))


def base(name):
    return open(os.path.join(HERE, 'base', name)).read()


APP_CSS = base('app.css')
BODIES = {p: {v: base(f'{p}-{v}.html').strip() for v in ('room', 'close', 'over')} for p in ('cage', 'settings')}
# The build's scoped class names, read from the frozen pages so the new parts take the app's own rules.
H_APP = re.search(r'class="ntc (svelte-\w+)"', BODIES['cage']['close']).group(1)
H_SET = re.search(r'class="sec (svelte-\w+)"', BODIES['settings']['room']).group(1)

# Round 32's added styles. Existing tokens only: amber is --now.
CSS32 = """
/* round 32: the phone alerts section. Rows are the settings kit's .pr, as people and keys use it. */
.phone .tg.f { color: var(--now); border-color: color-mix(in srgb, var(--now) 45%, transparent); }
.phone .why { display: block; margin-top: 7px; font: 13px/1.5 var(--sans); color: var(--ink); }
.phone .hint { display: block; margin-top: 4px; font: 12px/1.5 var(--sans); color: var(--ink-2); }
.phone .hint code, .phone .res code { font: 11.5px var(--mono); }
.phone .why + .fx { margin-top: 5px; }
.phone .fx { line-height: 1.5; }
.phone .res { margin: 8px 0 0; font: 13px/1.5 var(--sans); color: var(--ink-2); }
.phone .res + .res { margin-top: 2px; }
.phone .res.refuse { color: var(--ink); }
/* the last row: what sends an alert at the left, the test verb at the right, its answer under the sentence */
.phone .tst { align-items: start; border-bottom: 0; }
.phone .tst .hint { margin-top: 0; }
/* round 32: two bands touch, each keeping its own mark */
.ntc + .ntc, .ntc + .ntc-live > .ntc { margin-top: 25px; }
"""

NTFY_HOST = 'ntfy.example.com · topic birdcage-alerts'
APPRISE_HOST = 'apprise.example.com'
REFUSED = 'the token was refused, or may not write to this topic'
NO_ANSWER = 'the server did not answer in 10 seconds'
PASSWORD = 'the user name or password was refused'  # noqa: S105 -- made-up text drawn in the mock-up, not a credential
FOOT = 'An alert is sent when a deploy token is used a second time.'


def cap(s):
    return s[0].upper() + s[1:]


def chan(name, pill, facts='', why='', hint='', cls=''):
    """One channel: the kit's row. Name and state at the top, what is wrong under it, the facts last."""
    w = f'<span class="why">{why}</span>' if why else ''
    h = f'<span class="hint">{hint}</span>' if hint else ''
    f = f'<span class="fx">{facts}</span>' if facts else ''
    return (f'<li><div class="pr"><span><span class="id"><span class="nm">{name}</span>'
            f'<span class="tg {cls}">{pill}</span></span>{w}{h}{f}</span><span class="vb"></span></div></li>')


def code(*names):
    c = [f'<code>{n}</code>' for n in names]
    return (', '.join(c[:-1]) + ' and ' + c[-1]) if len(c) > 1 else c[0]


NTFY_OFF = chan('ntfy', 'off', hint='Set it up with ' + code('BIRDCAGE_ALERTS_NTFY_URL', 'BIRDCAGE_ALERTS_NTFY_TOPIC', 'BIRDCAGE_ALERTS_NTFY_TOKEN_FILE') + ' on the host.')
APPRISE_OFF = chan('Apprise', 'off', hint='Set it up with ' + code('BIRDCAGE_ALERTS_APPRISE_URL', 'BIRDCAGE_ALERTS_APPRISE_KEY') + ' on the host.')


def on(name, host, last):
    return chan(name, 'on', f'{host} · {last}', cls='a')


def failing(name, host, since, reason, dropped, last):
    d = f' {dropped} alert{"" if dropped == 1 else "s"} dropped in the last 24 hours.' if dropped else ''
    return chan(name, 'failing', f'{host} · {last}', why=f'Failing since {since}: {reason}.{d}', cls='f')


VERB = '<button type="button" class="lk">send a test alert</button>'


def res(text, refuse=False):
    return f'<p class="res refuse" role="alert">{text}</p>' if refuse else f'<p class="res">{text}</p>'


def section(rows, test, answer=''):
    return (f'<section class="sec {H_SET}" aria-label="phone alerts"><div class="sec-h {H_SET}"><span class="lbl {H_SET}">phone alerts</span></div>'
            f'<div class="sec-b {H_SET}"><div class="phone setkit"><ul>{"".join(rows)}</ul>'
            f'<div class="pr tst"><span><span class="hint">{FOOT}</span>{answer}</span><span class="vb">{test}</span></div></div></div></section>')


def band(bold, rest):
    """The app's own band markup. __LINK__ is `settings`, left out on the settings page as the storage band does."""
    return (f'<div class="ntc {H_APP}"><p class="t {H_APP}"><b class="{H_APP}">{bold}</b> {rest}</p> '
            f'<span class="a {H_APP}">__LINK__</span></div>')


LINK = f'<a class="lk {H_APP}" href="#/settings">settings</a>'
B_NTFY = band('Phone alerts to ntfy have been failing since 14:02.', cap(REFUSED) + '.')
B_BOTH = band('Phone alerts have been failing since Thu 10 Sep.', f'ntfy: {REFUSED}. Apprise: {NO_ANSWER}.')
B_APPRISE = band('Phone alerts to Apprise have been failing since 22:04.', cap(PASSWORD) + '.')

NTFY_OK = on('ntfy', NTFY_HOST, 'last alert accepted 21:40')
NTFY_BAD = failing('ntfy', NTFY_HOST, '14:02', REFUSED, 2, 'last alert accepted Thu 10 Sep')
APPRISE_OK = on('Apprise', APPRISE_HOST, 'last alert accepted 21:40')
APPRISE_BAD = failing('Apprise', APPRISE_HOST, 'Thu 10 Sep', NO_ANSWER, 3, 'last alert accepted Tue 8 Sep')
ACCEPTED = 'ntfy: Accepted by the server; check your phone.'

# id, the switcher's name, what the owner is asked to check, the page it opens on, the storage state the
# frozen page is in (room, close, over), the band or None, the section.
STATES = [
    ('off', 'Both off',
     'The new section, last on the page, before anything is set up. Each row says which settings turn it on. No button that cannot work.',
     'settings', 'room', None,
     section([NTFY_OFF, APPRISE_OFF], '<span class="said">Nothing to test: no channel is set up.</span>')),
    ('new', 'ntfy on, nothing sent',
     'ntfy is set up and has never sent. The row reads like a key: name, state, then the facts.',
     'settings', 'room', None,
     section([on('ntfy', NTFY_HOST, 'no alert sent yet'), APPRISE_OFF], VERB)),
    ('ok', 'ntfy on, last accepted',
     'The ordinary day: the last alert was accepted at 21:40.',
     'settings', 'room', None, section([NTFY_OK, APPRISE_OFF], VERB)),
    ('failing', 'ntfy failing',
     'Sending fails. An amber line under the top bar on every page, and the row says why and how many alerts were lost. Press <q>Settings</q> on the right for the row.',
     'cage', 'room', B_NTFY, section([NTFY_BAD, APPRISE_OFF], VERB)),
    ('one-of-two', 'One of two failing',
     'ntfy fails while Apprise still delivers. The line names the channel, so it does not claim that no alert gets through.',
     'settings', 'room', B_NTFY, section([NTFY_BAD, APPRISE_OK], VERB)),
    ('both', 'Both failing',
     'Both channels fail: one line, each channel with its own reason, since the earlier of the two times.',
     'cage', 'room', B_BOTH, section([NTFY_BAD, APPRISE_BAD], VERB)),
    ('test-sending', 'Test: sending',
     'Just after <q>send a test alert</q> is pressed: the words take the button\'s place for up to 10 seconds.',
     'settings', 'room', None,
     section([NTFY_OK, APPRISE_OFF], '<span class="said" aria-busy="true">sending…</span>')),
    ('test-accepted', 'Test: accepted',
     'The server took it. One line under the button; the row\'s time has moved to now.',
     'settings', 'room', None,
     section([on('ntfy', NTFY_HOST, 'last alert accepted 22:04'), APPRISE_OFF], VERB, res(ACCEPTED))),
    ('test-failed', 'Test: one failed',
     'Both channels on; ntfy took it, Apprise refused. A failed test counts as a failed send, so the row and the amber line follow at once.',
     'settings', 'room', B_APPRISE,
     section([on('ntfy', NTFY_HOST, 'last alert accepted 22:04'),
              failing('Apprise', APPRISE_HOST, '22:04', PASSWORD, 0, 'last alert accepted 21:40')],
             VERB, res(ACCEPTED) + res(f'Apprise: {cap(PASSWORD)}.', True))),
    ('test-wait', 'Test: too soon',
     'Pressed again inside 10 seconds. Nothing is sent.',
     'settings', 'room', None,
     section([on('ntfy', NTFY_HOST, 'last alert accepted 22:04'), APPRISE_OFF], VERB, res('Wait a few seconds, then try again.', True))),
    ('no-address', 'No public address',
     'This server has no <q>BIRDCAGE_PUBLIC_URL</q>, so the button is refused like every other change. The second sentence is new: the command on the host still works.',
     'settings', 'room', None,
     section([NTFY_OK, APPRISE_OFF], VERB, res('Changes are off on this server until BIRDCAGE_PUBLIC_URL is set. <code>birdcage alerts test</code> on the host still works.', True))),
    ('with-storage', 'With the storage line',
     'Storage is 86% full and ntfy is failing: two amber lines, storage first. Only the storage line has <q>hide</q>.',
     'cage', 'close', B_NTFY, section([NTFY_BAD, APPRISE_OFF], VERB)),
    ('with-storage-over', 'With storage over its limit',
     'The red storage line stays on top; the phone alerts line is amber under it.',
     'cage', 'over', B_NTFY, section([NTFY_BAD, APPRISE_OFF], VERB)),
]

DATA = {s[0]: {'check': s[2], 'page': s[3], 'stg': s[4], 'band': s[5], 'sec': s[6]} for s in STATES}
SWITCH = ('<div class="sw" role="region" aria-label="mock-up controls">\n'
          '  <div class="swr" role="group" aria-label="state"><span class="swl">State</span>'
          + ''.join(f'<button type="button" data-state="{s[0]}" aria-pressed="false">{i} · {s[1]}</button>' for i, s in enumerate(STATES, 1))
          + '</div>\n'
          '  <div class="swr"><p class="swc" aria-live="polite"><b>Check:</b><span id="check"></span></p>'
          '<span class="swp" role="group" aria-label="page"><span>Page</span>'
          '<button type="button" data-page="cage" aria-pressed="true">The cage</button>'
          '<button type="button" data-page="settings" aria-pressed="false">Settings</button></span>'
          '<span class="swp" role="group" aria-label="width"><span>Width</span>'
          '<button type="button" data-width="wide" aria-pressed="true">Desktop</button>'
          '<button type="button" data-width="mid" aria-pressed="false">1280</button>'
          '<button type="button" data-width="phone" aria-pressed="false">Phone 390</button></span></div>\n'
          '  <div class="swr" id="note" hidden><p class="swn">At 390 wide the built pages have no phone layout: they are checked down to 1280. '
          'The collisions here are in today\'s pages, not in what this round adds.</p></div>\n'
          '</div>\n')

# The switcher's own look (round 29's), on the outer page. The app is in the frame under it.
SHELL_CSS = """
  :root { --void: #06080e; --hair-2: rgba(160,185,230,.26); --ink: #e9eefb; --ink-2: #97a4c4; --accent: #9db8e8; --now: #e8b05a;
    --sans: system-ui, -apple-system, 'Segoe UI', sans-serif; color-scheme: dark; }
  * { box-sizing: border-box; }
  html, body { margin: 0; background: #020308; }
  .sw { width: 1600px; margin: 0 auto; padding: 10px 24px 11px; background: #161d31; border-bottom: 1px solid var(--hair-2); font: 12.5px/1.4 var(--sans); color: var(--ink-2); }
  .sw .swr { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .sw .swr + .swr { margin-top: 9px; gap: 14px; flex-wrap: nowrap; }
  .sw .swl { margin-right: 8px; }
  .sw button { background: transparent; border: 1px solid var(--hair-2); border-radius: 5px; color: var(--ink-2); font: 12px var(--sans); padding: 4px 9px; cursor: pointer; white-space: nowrap; }
  .sw button:hover { color: var(--ink); }
  .sw button[aria-pressed="true"] { color: var(--void); background: var(--accent); border-color: var(--accent); font-weight: 600; }
  .sw button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  .sw .swc { flex: 1; margin: 0; font: 15px/1.4 var(--sans); color: var(--ink); }
  .sw .swc b { color: var(--now); font-weight: 600; margin-right: 6px; }
  .sw .swp { display: flex; align-items: center; gap: 6px; }
  #app { display: block; margin: 0 auto; border: 0; width: 1600px; height: 1000px; background: var(--void); }
  #app.mid { width: 1280px; margin-top: 18px; margin-bottom: 18px; outline: 1px solid var(--hair-2); }
  #app.phone { width: 390px; margin-top: 18px; margin-bottom: 18px; outline: 1px solid var(--hair-2); }
  .sw .swn { margin: 0; color: var(--now); }
  [hidden] { display: none !important; }
"""

SCRIPT = """<script>
// Round 32's switcher. The address is #<state>/<page>, with /1280 or /phone added for a narrower window.
// Left and right arrows step through the states.
const DATA = __DATA__;
const BODIES = __BODIES__;
const CSS = __CSS__;
const LINK = __LINKJS__;
const ids = Object.keys(DATA);
const frame = document.getElementById('app');
let state = ids[0], pg = DATA[ids[0]].page, width = 'wide';
function show() {
  const d = DATA[state];
  document.getElementById('check').innerHTML = d.check;
  for (const b of document.querySelectorAll('.sw [data-state]')) b.setAttribute('aria-pressed', b.dataset.state === state);
  for (const b of document.querySelectorAll('.sw [data-page]')) b.setAttribute('aria-pressed', b.dataset.page === pg);
  for (const b of document.querySelectorAll('.sw [data-width]')) b.setAttribute('aria-pressed', b.dataset.width === width);
  const base = { wide: 1000, mid: 800, phone: 844 }[width];
  frame.className = width === 'wide' ? '' : width;
  document.getElementById('note').hidden = width !== 'phone';
  frame.style.height = base + 'px';
  const doc = frame.contentDocument;
  doc.open();
  doc.write('<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">'
    + '<title>Birdcage</title><style>' + CSS + '</style></head><body>' + BODIES[pg][d.stg] + '</body></html>');
  doc.close();
  if (d.band) {
    // Under the storage line when both show. A red storage line sits outside the status region, so the
    // phone alerts line gets a status region of its own after it.
    const html = d.band.replace('__LINK__', pg === 'settings' ? '' : LINK);
    const live = doc.querySelector('.ntc-live');
    const red = doc.querySelector('.ntc.r');
    if (red) {
      const own = live.cloneNode(false);
      own.innerHTML = html;
      red.after(own);
    } else live.insertAdjacentHTML('beforeend', html);
  }
  if (pg === 'settings') doc.querySelector('main .sec').parentNode.insertAdjacentHTML('beforeend', d.sec);
  doc.addEventListener('click', (ev) => {
    const a = ev.target.closest('a');
    if (!a) return;
    ev.preventDefault();
    const h = a.getAttribute('href');
    if (h === '#/settings') go(state, 'settings');
    if (h === '#/') go(state, 'cage');
  });
  frame.style.height = Math.max(base, doc.documentElement.scrollHeight) + 'px';
  history.replaceState(null, '', '#' + state + '/' + pg + ({ wide: '', mid: '/1280', phone: '/phone' }[width]));
}
function go(s, p, w) { state = s; pg = p || DATA[s].page; if (w) width = w; show(); }
function fromHash() {
  const [s, p, w] = location.hash.slice(1).split('/');
  if (DATA[s]) go(s, p === 'settings' || p === 'cage' ? p : DATA[s].page, w === 'phone' ? 'phone' : (w === '1280' ? 'mid' : 'wide')); else show();
}
document.addEventListener('click', (ev) => {
  const t = ev.target;
  if (t.dataset && t.dataset.state) return go(t.dataset.state);
  if (t.dataset && t.dataset.page) return go(state, t.dataset.page);
  if (t.dataset && t.dataset.width) return go(state, pg, t.dataset.width);
});
document.addEventListener('keydown', (ev) => {
  if (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight') return;
  go(ids[(ids.indexOf(state) + (ev.key === 'ArrowRight' ? 1 : ids.length - 1)) % ids.length]);
});
window.addEventListener('hashchange', fromHash);
fromHash();
</script>
"""


def js(v):
    # "</" would end the script element the data sits in.
    return json.dumps(v, ensure_ascii=False).replace('</', '<\\/')


SCRIPT = (SCRIPT.replace('__LINKJS__', js(LINK)).replace('__CSS__', js(APP_CSS + CSS32))
          .replace('__BODIES__', js(BODIES)).replace('__DATA__', js(DATA)))

html = ('<!doctype html>\n<html lang="en">\n<head>\n<meta charset="utf-8">\n'
        '<title>Birdcage · design round 32 · phone alerts</title>\n'
        f'<style>{SHELL_CSS}</style>\n</head>\n<body>\n{SWITCH}'
        '<iframe id="app" title="Birdcage, the mock-up"></iframe>\n'
        f'{SCRIPT}</body>\n</html>\n')
assert 'round 32: the phone alerts section' in html and not re.search(r'https?://(?!www\.w3\.org)', html)  # noqa: S101 -- build-time self-check in a mock-up generator: no outside address
open(os.path.join(HERE, 'index.html'), 'w').write(html)
print('ok', len(html))
