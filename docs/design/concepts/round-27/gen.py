#!/usr/bin/env python3
"""Round 27: alert storage on screen (#49 slice 3c). Direction AZ, one direction, eight states.
Round 26's generator is executed without its file-writing part (everything from its `FNAME = ` line on
is left out), as round 26 does with round 25's, so the chrome, the cage page, the settings page and
every style and word are the same code.
Generates index.html only: one screen that works like the app, with a switcher above it that shows one
state at a time and says what to check in it (owner 124a).
Run here: python3 gen.py"""
import json
import os

HERE = os.path.dirname(os.path.abspath(__file__))
R26_PATH = os.path.join(HERE, '..', 'round-26', 'gen.py')
R26 = {'__file__': R26_PATH}
exec(open(R26_PATH).read().split("FNAME = 'direction-ax")[0], R26)  # noqa: S102 -- runs a tracked sibling file at a fixed path, no external input; importing it would re-run its file-writing loop
for _n in ('CSS26', 'CSS', 'cage_page', 'settings26', 'scene25', 'page', 'lk', 'P3', 'R25'):
    globals()[_n] = R26[_n]
keep_line = R25['keep_line']

# Round 27's added styles for the app: the strip's storage item and the notice. Existing tokens only:
# amber is --now (round 25's mark), red is --alarm.
CSS27 = CSS26 + """
  /* round 27: the storage item in the status strip, in the mail item's voice */
  .status .stg.w { color: var(--now); } .status .stg.r { color: var(--alarm); }
  /* round 27: the notice, one row at the top of every page; round 25's mark at its left edge */
  .ntc { position: relative; display: grid; grid-template-columns: 1fr auto; column-gap: 40px; align-items: baseline;
    max-width: 1140px; margin: 0 0 26px; padding: 1px 0 1px 14px; }
  .ntc::before { content: ''; position: absolute; left: 0; top: 3px; bottom: 3px; width: 3px; border-radius: 2px; background: var(--now); }
  .ntc.r::before { background: var(--alarm); }
  .ntc .t { margin: 0; font: 13px/1.55 var(--sans); color: var(--ink-2); }
  .ntc .nb { white-space: nowrap; }
  .ntc .t b { color: var(--ink); font-weight: 600; }
  .ntc .a { white-space: nowrap; }
  [hidden] { display: none !important; }
  .deck span.go27 { cursor: pointer; }

  /* the switcher: mock-up controls above the app, not part of it */
  .sw { width: 1600px; margin: 0 auto; padding: 10px 24px 11px; background: #161d31; border-bottom: 1px solid var(--hair-2); font: 12.5px/1.4 var(--sans); color: var(--ink-2); }
  .sw .swr { display: flex; align-items: center; gap: 6px; }
  .sw .swr + .swr { margin-top: 9px; gap: 14px; }
  .sw .swl { margin-right: 8px; }
  .sw button { background: transparent; border: 1px solid var(--hair-2); border-radius: 5px; color: var(--ink-2); font: 12px var(--sans); padding: 4px 10px; cursor: pointer; white-space: nowrap; }
  .sw button:hover { color: var(--ink); }
  .sw button[aria-pressed="true"] { color: var(--void); background: var(--accent); border-color: var(--accent); font-weight: 600; }
  .sw button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  .sw .swc { flex: 1; margin: 0; font: 15px/1.4 var(--sans); color: var(--ink); }
  .sw .swc b { color: var(--now); font-weight: 600; margin-right: 6px; }
  .sw .swp { display: flex; align-items: center; gap: 6px; }
  body > .scene { margin-bottom: 0; }
"""

ENV = '<code>BIRDCAGE_ALERTS_MAX_BYTES</code>'
ENV_P = '<code>BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES</code>'
WHEN_FULL = f'When that is full, old alerts are removed before their 180 days, one-touch visitors first. Change the limit with {ENV} on the host.'
PROT_SM = f'Nothing is removed at 2 GB; it is where this warning starts. Change it with {ENV_P} on the host.'
MAIL = '<span>mail ok · last 3 h ago</span>'

# id, the switcher's name, what the owner is asked to check, which page the check is about,
# strip item (class, text) or None, notice (red?, html, links) or None, settings lines [(sentence, small print)].
STATES = [
    ('room', 'Plenty of room',
     'With plenty of room the screen says nothing about storage. The figure is only in Settings, under "keep for". Is that enough?',
     'settings', None, None,
     [('Alerts use <b>1.2 GB</b> of 20 GB.', WHEN_FULL)]),
    ('close', 'Getting close',
     'Top right, <q>storage 86%</q>. Is that one item enough, with no warning line yet?',
     'cage', ('', 'storage 86%'), None,
     [('Alerts use <b>17.2 GB</b> of 20 GB.', WHEN_FULL)]),
    ('removed', 'Old alerts removed',
     'The amber line under the top bar. Is it clear what was removed and what was kept?',
     'cage', ('w', 'storage full · 41,200 removed'),
     (False, '<b>Storage reached its 20 GB limit, so 41,200 old alerts have been removed since 14:02.</b> '
             'They were self-tests, and port scans and login attempts from <span class="nb">one-touch</span> visitors. '
             'Each address\'s first alert of every day is kept.', ('settings', 'hide')),
     [('Alerts use <b>18.0 GB</b> of 20 GB. <b>41,200</b> removed since 14:02.', WHEN_FULL)]),
    ('keep-broken', '180 days not kept',
     'Does the amber line make it plain that alerts now go before their 180 days, and what to do about it?',
     'cage', ('w', 'storage full · 180 days not kept'),
     (False, '<b>Storage is full, and alerts are no longer kept for 180 days.</b> 312,000 removed since Tue 9 Sep. '
             'Everything old from one-touch visitors now goes; sweeps, repeats and inside addresses are kept. '
             'Raise the limit to keep more.', ('settings', 'hide')),
     [('Alerts use <b>18.0 GB</b> of 20 GB. <b>312,000</b> removed since Tue 9 Sep.',
       f'Not every alert reaches 180 days while storage is full. Change the limit with {ENV} on the host.')]),
    ('over', 'Over the limit',
     'The red line. Is it clear why storage is still growing and what to do? It has no <q>hide</q>.',
     'cage', ('r', 'storage over limit'),
     (True, '<b>Alert storage is over its 20 GB limit and growing: 21.4 GB.</b> '
            'Alerts from the last 24 hours are never removed, and they alone are over the limit. '
            'Raise the limit, or see who is sending them.', ('visitors', 'settings')),
     [('Alerts use <b>21.4 GB</b>, over the 20 GB limit.',
       f'Nothing more can be removed. Change the limit with {ENV} on the host.')]),
    ('protected', 'Protected alerts 84%',
     'Is the wording about protected alerts clear, here and on the second line in Settings?',
     'cage', ('w', 'protected alerts 84%'),
     (False, '<b>Protected alerts use 1.7 GB of 2 GB.</b> They are never removed automatically. '
             'Make sure the disk has room for them.', ('settings', 'hide')),
     [('Alerts use <b>1.2 GB</b> of 20 GB.', WHEN_FULL),
      ('Protected alerts use <b>1.7 GB</b> of 2 GB.', PROT_SM)]),
    ('protected-full', 'Protected alerts over',
     'Past 2 GB the line stays amber, because nothing is removed and nothing stops. Is amber right?',
     'cage', ('w', 'protected alerts over 2 GB'),
     (False, '<b>Protected alerts have passed 2 GB: 2.1 GB.</b> Nothing is removed. '
             'Make sure the disk has room for them.', ('settings', 'hide')),
     [('Alerts use <b>1.2 GB</b> of 20 GB.', WHEN_FULL),
      ('Protected alerts use <b>2.1 GB</b>, over 2 GB.', PROT_SM)]),
    ('no-limit', 'Postgres, no limit',
     'On Postgres with no limit set there is no warning anywhere. Only Settings says so. Is that right?',
     'settings', None, None,
     [('Alerts use <b>3.1 GB</b>. No size limit.', f'Set one with {ENV} on the host.')]),
]


def notice_html(ntc):
    if not ntc:
        return ''
    red, text, links = ntc
    a = '<span class="dt">·</span>'.join(lk(v) for v in links)
    return (f'<div class="ntc{" r" if red else ""}" role="{"alert" if red else "status"}"><p class="t">{text}</p>'
            f'<span class="a">{a}</span></div>')


def keep_html(lines):
    return ''.join(f'<div class="kl"><span class="s">{s}</span><span></span><span class="sm">{sm}</span></div>' for s, sm in lines)


def slots(html):
    """Marks the three places a state fills: the strip item, the notice, and (settings only) the storage lines."""
    html = html.replace('<span class="who-box">', MAIL + '<span class="stg" data-slot="stg" hidden></span><span class="who-box">', 1)
    return html.replace('  <div class="main">\n', '  <div class="main">\n  <div data-slot="ntc"></div>\n', 1)


R26['keep_block'] = lambda armed=False: (keep_line('alerts') + '<div data-slot="keep"></div>' + keep_line('mail') + keep_line('history')
                                         + f'<div class="kfoot">{R25["KEEP_FOOT"]}</div>')  # settings26 reads keep_block from its own namespace
TAG = 'AZ · STORAGE LINE AND NOTICE'
scenes = [scene25('cage', 'the cage page', slots(cage_page()), TAG + ' · THE CAGE'),
          scene25('settings', 'the settings page', slots(settings26(P3)), TAG + ' · SETTINGS').replace('<section class="scene flow"', '<section hidden class="scene flow"', 1)]

DATA = {s[0]: {'check': s[2], 'page': s[3], 'stg': list(s[4]) if s[4] else None, 'ntc': notice_html(s[5]), 'keep': keep_html(s[6])} for s in STATES}
SWITCH = ('<div class="sw" role="region" aria-label="mock-up controls">\n'
          '  <div class="swr" role="group" aria-label="state"><span class="swl">State</span>'
          + ''.join(f'<button type="button" data-state="{s[0]}" aria-pressed="false">{i} · {s[1]}</button>' for i, s in enumerate(STATES, 1))
          + '</div>\n'
          '  <div class="swr"><p class="swc" aria-live="polite"><b>Check:</b><span id="check"></span></p>'
          '<span class="swp" role="group" aria-label="page"><span>Page</span>'
          '<button type="button" data-page="cage" aria-pressed="true">The cage</button>'
          '<button type="button" data-page="settings" aria-pressed="false">Settings</button></span></div>\n'
          '</div>\n')
SCRIPT = """<script>
// Round 27's switcher. The address is #<state> or #<state>/settings, so every state has a link.
const DATA = __DATA__;
const ids = Object.keys(DATA);
let state = ids[0], pg = DATA[ids[0]].page;
function show() {
  const d = DATA[state];
  document.getElementById('check').innerHTML = d.check;
  for (const b of document.querySelectorAll('.sw [data-state]')) b.setAttribute('aria-pressed', b.dataset.state === state);
  for (const b of document.querySelectorAll('.sw [data-page]')) b.setAttribute('aria-pressed', b.dataset.page === pg);
  for (const s of document.querySelectorAll('section.scene')) s.hidden = s.id !== pg;
  for (const e of document.querySelectorAll('[data-slot=stg]')) { e.hidden = !d.stg; e.className = 'stg ' + (d.stg ? d.stg[0] : ''); e.textContent = d.stg ? d.stg[1] : ''; }
  for (const e of document.querySelectorAll('[data-slot=ntc]')) e.innerHTML = d.ntc;
  // on the settings page itself the notice does not link to settings
  for (const b of document.querySelectorAll('#settings .ntc .lk')) if (b.textContent.trim() === 'settings') { if (b.nextElementSibling) b.nextElementSibling.remove(); else if (b.previousElementSibling) b.previousElementSibling.remove(); b.remove(); }
  for (const e of document.querySelectorAll('[data-slot=keep]')) e.innerHTML = d.keep;
  history.replaceState(null, '', '#' + state + (pg === 'settings' ? '/settings' : ''));
}
function go(s, p) { state = s; pg = p; show(); }
function fromHash() {
  const [s, p] = location.hash.slice(1).split('/');
  if (DATA[s]) go(s, p === 'settings' ? 'settings' : (p === 'cage' ? 'cage' : DATA[s].page)); else show();
}
document.addEventListener('click', (ev) => {
  const t = ev.target;
  if (t.dataset && t.dataset.state) return go(t.dataset.state, DATA[t.dataset.state].page);
  if (t.dataset && t.dataset.page) return go(state, t.dataset.page);
  const txt = t.textContent.trim();
  if (t.closest('.deck') && txt === 'THE CAGE') return go(state, 'cage');
  if (t.closest('.deck') && txt === 'SETTINGS') return go(state, 'settings');
  if (t.closest('.ntc') && txt === 'settings') return go(state, 'settings');
  if (t.closest('.ntc') && txt === 'hide') t.closest('.ntc').remove();
});
document.addEventListener('keydown', (ev) => {
  if (ev.target.tagName === 'INPUT' || (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight')) return;
  const n = ids[(ids.indexOf(state) + (ev.key === 'ArrowRight' ? 1 : ids.length - 1)) % ids.length];
  go(n, DATA[n].page);
});
for (const s of document.querySelectorAll('.deck span')) if (/^(THE CAGE|SETTINGS)$/.test(s.textContent.trim())) s.classList.add('go27');
window.addEventListener('hashchange', fromHash);
fromHash();
</script>
""".replace('__DATA__', json.dumps(DATA, ensure_ascii=False, indent=1))

html = page('Birdcage · design round 27 · alert storage on screen', scenes).replace(f'<style>{CSS}</style>', f'<style>{CSS27}</style>')
html = html.replace('<body>\n', '<body>\n' + SWITCH, 1).replace('</body>', SCRIPT + '</body>', 1)
open(os.path.join(HERE, 'index.html'), 'w').write(html)
print('ok', len(html))
