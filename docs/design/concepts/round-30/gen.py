#!/usr/bin/env python3
"""Round 30: the cage page when its own figures fail (#282). Direction BB "say it where it failed", four states.
Round 29's generator is executed without its file-writing part, so the chrome, the cage page, the storage
band and every style and word are the same code. The data story is unchanged (avery, the sweep night of
Fri 12 Sep); what changes is what the page shows when working out its figures throws.
Generates index.html only: one screen that works like the app, a switcher above it (owner 124a).
Run here: python3 gen.py"""
import json
import os

HERE = os.path.dirname(os.path.abspath(__file__))
R29_PATH = os.path.join(HERE, '..', 'round-29', 'gen.py')
R29 = {'__file__': R29_PATH}
exec(open(R29_PATH).read().split("html = page('Birdcage")[0], R29)  # noqa: S102 -- runs a tracked sibling file at a fixed path, no external input; importing it would rewrite round 29's page
for _n in ('CSS', 'CSS29', 'cage_page', 'scene25', 'page', 'slots', 'notice_html', 'stg', 'STATES'):
    globals()[_n] = R29[_n]

# Round 30 adds one rule to the app, .hero .w. .state-line is the app's own (App.svelte): the hero's place, the sub's type.
CSS30 = CSS29 + """
  /* round 30: the waiting and error line the app already has, at the hero's place; amber is --now, as round 29 */
  .state-line { margin: 22px 0 0; font: 13px/1.55 var(--sans); color: var(--ink-2); }
  .status .sd { color: var(--ink-3); }
  .hero .w { color: var(--now); }
  .main.line { min-height: 880px; }
  .fd { margin: 6px 0 0; font: 10.5px/1.5 var(--mono); color: var(--ink-3); white-space: nowrap; }
  .fd .lk { font: 10.5px var(--mono); color: var(--ink-3); margin-left: 14px; }
  .status .fd { position: absolute; right: 0; top: 100%; margin: 4px 0 0; }
"""

GRP = 'the cage · fri 12 sep · <span class="r">1 flagged</span> · 232 hits today'
HERO = '<b class="r">One address is walking the cage.</b>'
SUB = ('<span class="ip">203.0.113.42</span> has reached <b>all four canaries in nine minutes</b> — ssh, then mysql, '
       'default passwords — and is still arriving. Three more visitors in the fortnight.')
STATUS = '<span><span class="dot"></span>LIVE · 4 canaries</span><span class="flag">⚑ <b>1</b></span><span class="vl">4 visitors</span>'

# The words this round decides.
F_HERO = '<span class="w">The summary could not be worked out.</span>'
F_SUB = ('Everything below is still live. The summary is tried again with each reading.')
F_STATUS = '<span class="sd">status not worked out</span>'
V = 'birdcage 0.2.0 · since 22:04:31'


def fd(part, kind, where=''):
    where = f' · {where}' if where else ''
    return f'<p class="fd">{part} · {kind}{where} · {V}<button type="button" class="lk">copy details</button></p>'


FD_SUMMARY = fd('summary', 'TypeError', 'computeSentence index-B3x9.js:1:20412')
FD_COUNT = fd('count', 'RangeError', 'computeStatus index-B3x9.js:1:18903')
FD_PAGE = fd('page', 'TypeError', 'drawTiles index-B3x9.js:1:31877')
F_LINE = 'the cage page could not be drawn · retrying in 30 s'

CLOSE = next(s for s in STATES if s[0] == 'close')  # round 29's "getting close" storage state, word for word

# id, the switcher's name, what the owner is asked to check, the head (grp, hero, sub) or None for the one
# line, the top bar's count, the storage item and band (round 29's) or None.
ST30 = [
    ('normal', 'As it is today',
     'The cage page with nothing wrong, for comparison. Step right to see what replaces the red sentence when it cannot be worked out.',
     (GRP, HERO, SUB), STATUS, None),
    ('summary', 'Summary fails',
     'The sentence gives way to an amber line and a plain one; the trace, the canaries and the top bar stay. Is it plain what happened and that the rest can be trusted?',
     (GRP, F_HERO, F_SUB), STATUS, None),
    ('summary-count', 'Summary and count fail',
     'The same, when the top bar\'s count fails too: <q>status not worked out</q>, top right, in place of <q>LIVE · 4 canaries</q>.',
     ('the cage · fri 12 sep · 22:04:31', F_HERO, F_SUB), F_STATUS + FD_COUNT, None),
    ('page', 'Page cannot be drawn',
     'The last resort: one line where the sentence would be. The top bar, the rail and the storage line still work. Is the line enough?',
     None, STATUS, CLOSE),
]


def head_html(head):
    if head is None:
        return f'<div role="alert"><p class="state-line">{F_LINE}</p>{FD_PAGE}</div>'
    grp, hero, sub = head
    alert = ' role="alert"' if hero == F_HERO else ''
    return f'<div class="grp">{grp}</div><div{alert}><div class="hero">{hero}</div><div class="sub">{sub}</div>{FD_SUMMARY}</div>'


def slots30(html):
    """Marks the places a state fills, on top of round 29's: the head, the top bar's count, and the page body."""
    head = f'  <div class="grp">{GRP}</div>\n  <div class="hero">{HERO}</div>\n  <div class="sub">{SUB}</div>\n'
    assert head in html and STATUS in html  # noqa: S101 -- a build-time self-check in a mock-up generator, never shipped
    html = html.replace(head, '  <div data-slot="head"></div>\n<div data-slot="body">', 1)
    html = html.replace('  </div>\n  <div class="fold">', '  </div></div>\n  <div class="fold">', 1)
    return html.replace(STATUS, '<span data-slot="count" style="display:contents"></span>', 1)


TAG = 'BB · SAY IT WHERE IT FAILED'
scenes = [scene25('cage', 'the cage page', slots30(slots(cage_page())), TAG + ' · THE CAGE')]

DATA = {s[0]: {'check': s[2], 'head': head_html(s[3]), 'line': s[3] is None, 'count': s[4],
               'stg': list(s[5][4]) if s[5] else None, 'ntc': notice_html(s[5][6]) if s[5] else ''} for s in ST30}
SWITCH = ('<div class="sw" role="region" aria-label="mock-up controls">\n'
          '  <div class="swr" role="group" aria-label="state"><span class="swl">State</span>'
          + ''.join(f'<button type="button" data-state="{s[0]}" aria-pressed="false">{i} · {s[1]}</button>' for i, s in enumerate(ST30, 1))
          + '</div>\n'
          '  <div class="swr"><p class="swc" aria-live="polite"><b>Check:</b><span id="check"></span></p></div>\n'
          '</div>\n')
SCRIPT = """<script>
// Round 30's switcher. The address is #<state>; left and right arrows step through the states.
const DATA = __DATA__;
const ids = Object.keys(DATA);
let state = ids[0];
const one = (s) => document.querySelector(s);
function show() {
  const d = DATA[state];
  one('#check').innerHTML = d.check;
  for (const b of document.querySelectorAll('.sw [data-state]')) b.setAttribute('aria-pressed', b.dataset.state === state);
  one('[data-slot=head]').innerHTML = d.head;
  one('[data-slot=body]').hidden = d.line;
  one('.main').classList.toggle('line', d.line);
  one('[data-slot=count]').innerHTML = d.count;
  const e = one('[data-slot=stg]');
  e.hidden = !d.stg; e.className = 'stg ' + (d.stg ? d.stg[0] : ''); e.innerHTML = d.stg ? d.stg[1] : '';
  one('[data-slot=ntc]').innerHTML = d.ntc;
  history.replaceState(null, '', '#' + state);
}
function go(s) { state = s; show(); }
function fromHash() { const s = location.hash.slice(1); if (DATA[s]) go(s); else show(); }
document.addEventListener('click', (ev) => {
  const t = ev.target;
  if (t.dataset && t.dataset.state) return go(t.dataset.state);
  if (t.closest('.ntc') && t.textContent.trim() === 'hide') t.closest('.ntc').remove();
});
document.addEventListener('keydown', (ev) => {
  if (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight') return;
  go(ids[(ids.indexOf(state) + (ev.key === 'ArrowRight' ? 1 : ids.length - 1)) % ids.length]);
});
window.addEventListener('hashchange', fromHash);
fromHash();
</script>
""".replace('__DATA__', json.dumps(DATA, ensure_ascii=False, indent=1))

html = page('Birdcage · design round 30 · the cage page when its figures fail', scenes).replace(f'<style>{CSS}</style>', f'<style>{CSS30}</style>')
assert 'round 30: the waiting' in html  # noqa: S101 -- a build-time self-check in a mock-up generator, never shipped
html = html.replace('<body>\n', '<body>\n' + SWITCH, 1).replace('</body>', SCRIPT + '</body>', 1)
open(os.path.join(HERE, 'index.html'), 'w').write(html)
print('ok', len(html))
