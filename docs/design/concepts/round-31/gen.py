#!/usr/bin/env python3
"""Round 31: the keep-for settings, the states round 25 left out (#49 "Screen"). AX, more scenes: no new letter.
Round 29's generator is executed without its file-writing part, so the chrome, the settings page, the storage
row and every style and word are the same code. Generates index.html only: one screen, a switcher above it
(owner 124a). Run here: python3 gen.py"""
import json
import os

HERE = os.path.dirname(os.path.abspath(__file__))
R29_PATH = os.path.join(HERE, '..', 'round-29', 'gen.py')
R29 = {'__file__': R29_PATH}
exec(open(R29_PATH).read().split("html = page('Birdcage")[0], R29)  # noqa: S102 -- runs a tracked sibling file at a fixed path, no external input
for _n in ('CSS', 'CSS29', 'scene25', 'page', 'slots', 'settings26', 'P3', 'keep_html', 'STATES', 'R26', 'R25'):
    globals()[_n] = R29[_n]
do, lk, KEEP_FOOT = R25['do'], R25['lk'], R25['KEEP_FOOT']

CSS31 = CSS29 + """
  /* round 31: nothing new but the ticked form of round 25's "keep for good" */
  .kl .opt.on { color: var(--ink); text-decoration: none; }
  .kl .opt.on::before { content: '✓ '; color: var(--now); }
  .kl .refuse { margin: 10px 0 0; }
"""

PROT = 'Protected alerts are not removed by age. They stay until you remove them.'
HIST = 'Finished state periods, self-test runs, revoked keys and tokens, finished enrolments, expired certificates.'
MAILSM = 'Set on the host by <code>BIRDCAGE_MAIL_KEEP_DAYS</code>. Change it there.'
STORE = keep_html(STATES[0][7])  # round 29's "plenty of room" storage row, word for word


def rest(s, days, sm, change=True):
    if not isinstance(days, int):
        s, d = s[:-4], f'<b>{days}</b>'
    else:
        d = f'<b>{days} days</b>'
    return f'<div class="kl"><span class="s">{s} {d}.</span><span>{lk("change") if change else ""}</span><span class="sm">{sm}</span></div>'


def armed(key, s, val, sm, pill, refuse='', good=False):
    box = (f'<label for="keep-{key}">{s[:-4]}</label> <b>for good</b>.' if good else
           f'<label for="keep-{key}">{s}</label> <input id="keep-{key}" class="days foc" type="text" inputmode="numeric" value="{val}"> days')
    r = f'<p class="refuse" role="alert">{refuse}</p>' if refuse else ''
    return (f'<div class="kl arm"><span class="s">{box}'
            f'<label class="opt lk{" on" if good else ""}"><input class="sr" type="checkbox"{" checked" if good else ""}>keep for good</label></span><span></span>'
            f'<span class="sm">{sm}</span><span class="sm" style="grid-column:1/3">{r}{do(pill)}</span></div>')


A, H = 'Alerts are kept for', 'History is kept for'
MAIL = rest('Sent mail is kept for', 30, MAILSM, False)
A_REST, H_REST = rest(A, 180, PROT), rest(H, 365, HIST)
FOOT = f'<div class="kfoot">{KEEP_FOOT}</div>'


def block(alerts=A_REST, history=H_REST):
    return alerts + STORE + MAIL + history + FOOT


# id, the switcher's name, what the owner is asked to check, the keep-for block
ST31 = [
    ('rest', 'At rest', 'Ratified in round 25, with round 29\'s storage row. For comparison; press <q>2</q> onwards for the new states.', block()),
    ('lower', 'Lowering', 'Ratified in round 25: the button says what will be removed. For comparison.',
     block(armed('alerts', A, 30, PROT, 'save — alerts older than 30 days go within the hour'))),
    ('raise', 'Raising', 'New. Going up removes nothing, so the button is a plain <q>save</q>. Is the storage sentence under it worth having?',
     block(armed('alerts', A, 365, PROT + ' Nothing is removed by keeping longer. With the 20 GB limit, storage may fill before 365 days; then old alerts go early.', 'save'))),
    ('good', 'Keep for good', 'New. <q>keep for good</q> is ticked: the number is gone and the sentence reads on. Clear that the 20 GB limit still applies?',
     block(armed('alerts', A, '', PROT + ' Alerts are no longer removed by age. The 20 GB limit still applies: when storage is full, old alerts go, one-touch visitors first.', 'save', good=True))),
    ('good-rest', 'Kept for good, saved', 'New. How the row reads afterwards.',
     block(rest(A, 'for good', 'Nothing is removed by age. When storage is full, old alerts go, one-touch visitors first.'))),
    ('refused', 'Not a number', 'New. A value the cage cannot use: one plain sentence, the field stays open with what was typed.',
     block(armed('alerts', A, '0', PROT, 'save', refuse='Type a whole number of days, from 1 to 3650, or choose keep for good.'))),
    ('history', 'History, lowering', 'New. The second editable row, same form, its own button words.',
     block(history=armed('history', H, 90, HIST, 'save — history older than 90 days goes within the hour'))),
    ('saved', 'Just saved', 'New. After <q>save</q>: the row closes with the new number and one line says what happens next. It goes at the next reading.',
     block(rest(A, 30, PROT + ' <b>Saved.</b> Alerts older than 30 days go within the hour.'))),
    ('host', 'Fixed on the host', 'New. When the host sets the period by environment variable, the row has no <q>change</q>, as sent mail already does.',
     block(rest(A, 180, 'Set on the host by <code>BIRDCAGE_ALERTS_KEEP_DAYS</code>. Change it there. ' + PROT, False))),
]

R29['keep_block'] = lambda armed=False: '<div data-slot="kf"></div>'
R29['R26']['keep_block'] = R29['keep_block']
TAG = 'AX · KEEP FOR · THE STATES LEFT OUT'
scenes = [scene25('settings', 'the settings page', slots(settings26(P3)), TAG)]
DATA = {s[0]: {'check': s[2], 'kf': s[3]} for s in ST31}
SWITCH = ('<div class="sw" role="region" aria-label="mock-up controls">\n'
          '  <div class="swr" role="group" aria-label="state"><span class="swl">State</span>'
          + ''.join(f'<button type="button" data-state="{s[0]}" aria-pressed="false">{i} · {s[1]}</button>' for i, s in enumerate(ST31, 1))
          + '</div>\n  <div class="swr"><p class="swc" aria-live="polite"><b>Check:</b><span id="check"></span></p></div>\n</div>\n')
SCRIPT = """<script>
// Round 31's switcher. The address is #<state>; left and right arrows step through the states.
const DATA = __DATA__;
const ids = Object.keys(DATA);
let state = ids[0];
function show() {
  const d = DATA[state];
  document.querySelector('#check').innerHTML = d.check;
  for (const b of document.querySelectorAll('.sw [data-state]')) b.setAttribute('aria-pressed', b.dataset.state === state);
  document.querySelector('[data-slot=kf]').innerHTML = d.kf;
  history.replaceState(null, '', '#' + state);
}
function go(s) { state = s; show(); }
function fromHash() { const s = location.hash.slice(1); if (DATA[s]) go(s); else show(); }
document.addEventListener('click', (ev) => { const t = ev.target; if (t.dataset && t.dataset.state) go(t.dataset.state); });
document.addEventListener('keydown', (ev) => {
  if (ev.target.tagName === 'INPUT' || (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight')) return;
  go(ids[(ids.indexOf(state) + (ev.key === 'ArrowRight' ? 1 : ids.length - 1)) % ids.length]);
});
window.addEventListener('hashchange', fromHash);
fromHash();
</script>
""".replace('__DATA__', json.dumps(DATA, ensure_ascii=False, indent=1))

html = page('Birdcage · design round 31 · keep for, the states left out', scenes).replace(f'<style>{CSS}</style>', f'<style>{CSS31}</style>')
assert 'round 31: nothing new' in html and 'data-slot="kf"' in html  # noqa: S101 -- build-time self-check in a mock-up generator
html = html.replace('<body>\n', '<body>\n' + SWITCH, 1).replace('</body>', SCRIPT + '</body>', 1)
open(os.path.join(HERE, 'index.html'), 'w').write(html)
print('ok', len(html))
