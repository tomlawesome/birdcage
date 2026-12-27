#!/usr/bin/env python3
"""Round 33: accounts that cannot sign in (#189). Direction BD "the row says why, the door says what next".
The screens are not redrawn: base/ holds the built settings page and the built door frozen from the running app
(base/snap.mjs), with the app's own style sheet. This file adds only what is new: on the people rows the hold
pills, the sentence saying why, the `unlock` and `allow next sign-in` verbs with their panel and their answer;
on the door the held screen, the passkey way through and the escape-code screen. Since the owner's verdict of
2026-12-27 (65c) a hold is a tinted strip on the row with a button, and a band under the top bar on every page.
Generates index.html only: one screen that works like the app, a switcher above it (owner 124a).
Run here: python3 gen.py"""
import json
import os
import re

HERE = os.path.dirname(os.path.abspath(__file__))


def base(name):
    return open(os.path.join(HERE, 'base', name)).read()


APP_CSS = base('app.css')
BODIES = {'settings': base('settings.html').strip(), 'cage': base('cage.html').strip(), 'door': base('door.html').strip(), 'door-phone': base('door-phone.html').strip()}
# The build's scoped class name for the people section, read from the frozen page so the new parts take the app's own rules.
H = re.search(r'class="people setkit (svelte-\w+)"', BODIES['settings']).group(1)
# The same for the app shell, whose band under the top bar this round reuses.
H_APP = re.search(r'class="ntc-live (svelte-\w+)"', BODIES['cage']).group(1)

# Round 33's added styles. Existing tokens only: amber is --now.
CSS33 = """
/* round 33, people: a hold is the band's own look on the row: amber, or red for a disabled sign-in */
.people .tg.h { color: var(--now); border-color: color-mix(in srgb, var(--now) 60%, transparent); background: color-mix(in srgb, var(--now) 13%, transparent); }
.people .tg.h.r { color: var(--alarm); border-color: color-mix(in srgb, var(--alarm) 65%, transparent); background: color-mix(in srgb, var(--alarm) 14%, transparent); }
.people .hold { grid-column: 1 / -1; position: relative; display: flex; align-items: center; justify-content: space-between; gap: 24px;
  margin-top: 11px; padding: 9px 12px 9px 17px; background: color-mix(in srgb, var(--now) 7%, transparent);
  border-top: 1px solid color-mix(in srgb, var(--now) 22%, transparent); border-bottom: 1px solid color-mix(in srgb, var(--now) 22%, transparent); }
.people .hold::before { content: ''; position: absolute; left: 0; top: -1px; bottom: -1px; width: 3px; background: var(--now); }
.people .hold.r { background: color-mix(in srgb, var(--alarm) 9%, transparent); border-color: color-mix(in srgb, var(--alarm) 30%, transparent); }
.people .hold.r::before { background: var(--alarm); }
.people .hold + .hold { margin-top: 6px; }
.people .why { margin: 0; max-width: 640px; font: 13px/1.5 var(--sans); color: var(--ink-2); }
.people .why b { font-weight: 600; color: var(--ink); margin-right: 4px; }
/* the verb that lifts a hold is a button at the right end of the strip that names it */
.people .hold .ghost { color: var(--ink); border-color: color-mix(in srgb, var(--now) 60%, transparent); }
.people .hold.r .ghost { border-color: color-mix(in srgb, var(--alarm) 65%, transparent); }
.people .done { grid-column: 1 / -1; margin: 8px 0 0; max-width: 640px; font: 13px/1.5 var(--sans); color: var(--ink-2); }
.people .done b { font-weight: 600; color: var(--ink); }
/* the section's label counts the holds, so the section is found while scrolling */
.hcnt { display: block; margin-top: 9px; font: 11px/1.5 var(--mono); color: var(--now); }
.hcnt.r { color: var(--alarm); }
/* round 33: two bands touch, each keeping its own mark (round 32's rule) */
.ntc + .ntc, .ntc + .ntc-live > .ntc { margin-top: 25px; }
/* round 33, the door: the held screen's two paragraphs, the quiet note under the passkey button */
.door .f-held .subtitle + .subtitle { margin-top: -8px; }
.door .f-held .subtitle:last-of-type { margin-bottom: 10px; }
/* A still drawing: the refusal is shown arrived, not part-way through its fade. */
.door .error { animation: none; }
.door .f-code .aside { text-wrap: balance; margin: 10px 0 0; font-size: 12px; line-height: 1.5; color: var(--ink-2); text-align: center; }
"""

c = f' {H}'  # every element of the people section carries the scoped class


def tag(text, cls=''):
    return f'<span class="tg{c}{(" " + cls) if cls else ""}">{text}</span>'


def verbs(names):
    return f'<span class="dt{c}">·</span>'.join(f'<button type="button" class="lk{c}">{n}</button>' for n in names)


def person(name, role, facts, said='', vb=(), tags=(), why=(), done='', panel=''):
    """One person: the kit's row. Pills beside the name, the facts under it, then what holds the account, in ink.
    why is pairs: the sentence, and the verb that lifts it. A disabled sign-in is drawn red.
    While a verb's panel is open its strip has no button: the panel's own button is the one to press."""
    pills = tag('admin', 'a') if role == 'admin' else tag('can only look')
    pills += tag('authenticator app') + ''.join(tags)
    right = f'<span class="said{c}">{said}</span>' if said else verbs(vb)
    # each hold: its sentence at the left, the verb that lifts it at the right
    lines = ''.join(f'<div class="hold{c}{" r" if w.startswith("<b>Sign-in disabled") else ""}"><p class="why{c}">{w}</p>{f'<button type="button" class="ghost{c}">{v}</button>' if v else ""}</div>' for w, v in why)
    if done:
        lines += f'<p class="done{c}" role="status">{done}</p>'
    row = (f'<div class="pr{c}"><span class="{H}"><span class="id{c}"><span class="nm{c}">{name}</span>{pills}</span>'
           f'<span class="fx{c}">{facts}</span></span><span class="vb{c}">{right}</span>{lines}</div>')
    return f'<li class="{H}{" open" if panel else ""}">{row}{panel}</li>'


def ask(lead, notes, button, refusal='', typed=False):
    """The open row's form, as every verb has it: what will happen at the left; you, and the button, at the right."""
    ns = ''.join(f'<p class="note{c}">{n}</p>' for n in notes)
    val = ' value="correct horse"' if typed else ''
    r = f'<p class="refuse{c}" role="alert">{refusal}</p>' if refusal else ''
    return (f'<div class="keys{c}" role="presentation"><form class="frm2{c}" novalidate><div class="{H}"><p class="lead{c}">{lead}</p>{ns}</div>'
            f'<div class="you{c}"><label class="fld"><span class="lb">Your password</span><input type="password" autocomplete="current-password"{val}></label>'
            f'{r}<div class="do{c}"><button type="button" class="lk{c}">cancel</button> <button type="submit" class="go{c}">{button}</button></div></div></form></div>')


def people(*rows):
    return f'<ul class="{H}">{"".join(rows)}</ul>'


AVERY = person('avery', 'admin', 'you · signed in just now', said='the only admin')
OTHER = ['make admin', 'reset password', 'clear second steps', 'remove']
INES = person('ines', 'viewer', 'signed in 3 h ago', vb=OTHER)
BO = person('bo', 'viewer', 'signed in 1 day ago', vb=OTHER)

LOCKED = '<b>Locked out until 22:19.</b> Too many failed sign-ins. It lifts itself then.'
DISABLED = '<b>Sign-in disabled until tomorrow 21:47.</b> 50 failed sign-ins in a row. bo cannot sign in with a password until then.'
HELD = '<b>A sign-in was held at 21:52.</b> Firefox on Windows. Everything entered was right, then it stopped here.'
HELD_PT = '<b>A sign-in was held at 21:52.</b> Firefox on Windows, from Portugal. Everything entered was right, then it stopped here.'
T_LOCKED, T_DISABLED, T_HELD = tag('locked out', 'h'), tag('sign-in disabled', 'h r'), tag('sign-in held', 'h')
T_ALLOWED = tag('allowed until 22:14', 'a')

UNLOCK_NOTE = 'Ends the lockout now. bo signs in with the password and authenticator app they already have.'
ALLOW_NOTES = ['Their next sign-in gets through from any browser or place, once, within ten minutes. They sign in again themselves.',
               'Do this only when you know the held sign-in was ines.']


U, A = 'unlock', 'allow next sign-in'


def bo(tags=(T_LOCKED,), why=((LOCKED, U),), **kw):
    return person('bo', 'viewer', 'signed in 1 day ago', vb=OTHER, tags=tags, why=why, **kw)


def ines(tags=(T_HELD,), why=((HELD, A),), **kw):
    return person('ines', 'viewer', 'signed in 3 h ago', vb=OTHER, tags=tags, why=why, **kw)


# The band under the top bar: the app's own markup, as storage uses it. Admins only.
def band(bold, rest='', red=False, hide=False, link='people'):
    a = f'<a class="lk {H_APP}" href="#/settings">{link}</a>'
    if hide:
        a += f'<span class="dt {H_APP}">·</span><button type="button" class="lk {H_APP}">hide</button>'
    role = ' role="alert"' if red else ''
    return ('r' if red else 'a', f'<div class="ntc {H_APP}{" r" if red else ""}"{role}><p class="t {H_APP}"><b class="{H_APP}">{bold}</b> {rest}</p> '
            f'<span class="a {H_APP}">{a}</span></div>')


B_LOCKED = band('bo is locked out until 22:19.', 'Too many failed sign-ins. It lifts itself then.')
B_DISABLED = band('Sign-in as bo is disabled until tomorrow 21:47.', '50 failed sign-ins in a row. It lifts itself then.', red=True)
B_HELD = band('A sign-in as ines was held at 21:52.', 'The password and second step were right, from a browser birdcage has not seen on the account.', hide=True)
B_BOTH = band('bo is locked out until 22:19, and a sign-in as bo was held at 21:52.')
B_HELD_BO = band('A sign-in as bo was held at 21:52.', 'The password and second step were right, from a browser birdcage has not seen on the account.', hide=True)
B_SEVERAL = band('bo and kit are locked out, and a sign-in as ines was held.')
B_MANY = band('4 accounts are locked out.', 'Too many failed sign-ins on each. Someone may be guessing passwords.')
B_STORAGE = ('a', band('Alert storage is 86% full: 17.2 GB of 20 GB.', f'When it is full, old alerts are removed before their 180 days, <span class="nb {H_APP}">one-touch</span> visitors first.',
                       hide=True, link='settings')[1])


# The door. Each screen is the form between the bars; the wordmark and the bars are the build's.
def door_input(ph, kind='text', val=''):
    v = f' value="{val}"' if val else ''
    return f'<label><span class="sr-only">{ph}</span><input type="{kind}" placeholder="{ph}"{v}></label>'


ADVICE = 'Ask an admin to allow your next sign-in, then sign in again within ten minutes. Or use a browser and place you’ve signed in from before.'
WHY_PW = 'Everything you entered was right, but birdcage doesn’t recognise this browser or place on your account, so it stopped here.'
WHY_SSO = 'Your SSO sign-in went through, but birdcage doesn’t recognise this browser or place on your account, so it stopped here.'
ESCAPE_LINK = '<button type="button" class="link">Have an escape code from birdcage’s log?</button>'
ESCAPE_PW = ('If you’re the only admin who could act, birdcage wrote a one-time escape code to its log when it held you, '
             'on the line that says “escape code”. It works from this browser only, for 15 minutes.')
ESCAPE_SSO = ('Escape codes are only written for a password sign-in. If you’re the only admin who could act, sign in with your password; '
              'if that is held too, birdcage writes a one-time escape code to its log.')
BACK = '<button type="button" class="link">Back to sign in</button>'


def door_held(why, sso=False):
    tail = '<div class="divider" style="width:260px"><span>or</span></div> <a class="sso" style="width:260px" href="#">Sign in with SSO</a>' if sso else ''
    return (f'<form class="f-wide f-held" novalidate><h1>Your sign-in was held</h1><p class="subtitle">{why}</p><p class="subtitle">{ADVICE}</p>'
            f'{door_input("account")}{door_input("password", "password")}<button class="submit">Enter</button>{tail}{ESCAPE_LINK}</form>')


def door_escape(note, field=True, val='', msg=''):
    m = f'<p class="error" role="alert">{msg}</p>' if msg else ''
    f = (f'<label><span class="sr-only">escape code</span><input class="code-field" style="letter-spacing:.08em;font-size:14px" placeholder="escape code" value="{val}"></label>'
         f'{m}<button class="submit">Sign in with the code</button>') if field else ''
    return f'<form class="f-wide" novalidate><h1>Enter the escape code</h1><p class="subtitle">{note}</p>{f}{BACK}</form>'


DOOR_PROVE = ('<form class="f-code" novalidate><h1>Prove it’s you</h1>'
              '<p class="subtitle">Your password and code were right, but birdcage doesn’t recognise this browser or place on your account. Your passkey settles it.</p>'
              '<button type="button" class="submit">Use your passkey</button>'
              f'<p class="aside">No passkey with you? {ADVICE}</p>{ESCAPE_LINK}</form>')

# id, the switcher's name, what the owner is asked to check, the page, what is drawn on it.
STATES = [
    ('locked', 'Locked',
     'bo typed a wrong password too often. Seen at a glance in three places: the band under the top bar, the count beside <q>people</q>, and an amber strip on the row with an <q>unlock</q> button.',
     'settings', people(AVERY, INES, bo())),
    ('disabled', 'Sign-in disabled',
     '50 wrong passwords in a row: the grave one, a day long. The same three places, in red.',
     'settings', people(AVERY, INES, bo(tags=(T_DISABLED,), why=((DISABLED, U),)))),
    ('unlock-ask', 'Unlock: your password',
     'After <q>unlock</q>: the same panel as every other verb. It says what unlocking does and asks for your own password.',
     'settings', people(AVERY, INES, bo(why=((LOCKED, ''),), panel=ask('Unlock bo', [UNLOCK_NOTE], 'unlock')))),
    ('unlock-wrong', 'Unlock: wrong password',
     'Your password was wrong. Nothing is unlocked; the field is empty again.',
     'settings', people(AVERY, INES, bo(why=((LOCKED, ''),), panel=ask('Unlock bo', [UNLOCK_NOTE], 'unlock', refusal='Incorrect password.')))),
    ('unlocked', 'Unlocked',
     'Done: the band, the count, the pill and the strip are gone, and one line says what bo signs in with.',
     'settings', people(AVERY, INES, person('bo', 'viewer', 'signed in 1 day ago', vb=OTHER,
                                           done='<b>Unlocked.</b> bo can sign in now, with the password and authenticator app they already have.'))),
    ('held', 'Sign-in held',
     'ines signed in correctly from a browser birdcage has not seen on her account, and was stopped. Amber: the band, the count, and a strip on the row saying when and from what, with its button.',
     'settings', people(AVERY, ines(), BO)),
    ('allow-ask', 'Allow: your password',
     'After <q>allow next sign-in</q>: what it does, a reminder to check it was her, and your own password.',
     'settings', people(AVERY, ines(why=((HELD, ''),), panel=ask('Allow ines’s next sign-in', ALLOW_NOTES, 'allow next sign-in', typed=True)), BO)),
    ('allowed', 'Allowed until',
     'Done: a pill counts the ten minutes, and the line says what ines does next. Both go when she signs in or the time is up.',
     'settings', people(AVERY, person('ines', 'viewer', 'signed in 3 h ago', vb=OTHER, tags=(T_ALLOWED,),
                                      done='<b>Allowed.</b> ines’s next sign-in goes through from any browser or place until 22:14, once. '
                                           'They sign in again themselves. After that, a new browser or country is held again.'), BO)),
    ('both', 'Locked and held',
     'Both at once, on a server that looks up countries: two pills, two strips, two buttons, one band. Each is lifted on its own.',
     'settings', people(AVERY, INES, bo(tags=(T_LOCKED, T_HELD), why=((LOCKED, U), (HELD_PT, A))))),
    ('both-unlocked', 'Unlocked, still held',
     'After unlocking that account: the line says the held sign-in still has to be allowed.',
     'settings', people(AVERY, INES, bo(tags=(T_HELD,), why=((HELD_PT, A),),
                                        done='<b>Unlocked.</b> The held sign-in still has to be allowed.'))),
    ('cage-locked', 'Main page: locked',
     'An admin who is not on the settings page. The band is on every page; <q>people</q> goes straight to bo’s row. People who can only look never see it.',
     'cage', ''),
    ('cage-disabled', 'Main page: disabled',
     'The grave one is red, as storage over its limit is, and is announced at once to a screen reader.',
     'cage', ''),
    ('cage-held', 'Main page: held',
     'A held sign-in waits for you to decide, so it can be hidden once seen; a new one shows again.',
     'cage', ''),
    ('cage-several', 'Main page: several, with storage',
     'Three accounts and the storage band: accounts never take more than one amber line, under the bands that were there first.',
     'cage', ''),
    ('cage-guessing', 'Main page: passwords being guessed',
     'Someone works through every account. Past two names the line counts; the red line is on top. It does not blink: a lockout lasts minutes and each one is longer.',
     'cage', ''),
    ('door-held', 'Door: held',
     'What ines sees: her password and code were right and she is not in. It says why, what to do, and offers the escape code under the form.',
     'door', door_held(WHY_PW)),
    ('door-prove', 'Door: passkey',
     'The same sign-in on an account that has a passkey: the passkey lets it through with no admin. Under it, what to do without one.',
     'door', DOOR_PROVE),
    ('door-escape', 'Door: escape code',
     'After <q>Have an escape code…</q>: a screen of its own, for the only admin. The code is in the log on the host.',
     'door', door_escape(ESCAPE_PW)),
    ('door-escape-wrong', 'Door: wrong code',
     'A wrong escape code: the door’s usual line, and the field is empty again.',
     'door', door_escape(ESCAPE_PW, msg='Incorrect code.')),
    ('door-held-sso', 'Door: held after SSO',
     'Held after signing in through SSO: the first sentence changes, and the SSO button stays.',
     'door', door_held(WHY_SSO, sso=True)),
    ('door-escape-sso', 'Door: escape after SSO',
     'No code is written for an SSO sign-in, so there is no field: it says to sign in with the password first.',
     'door', door_escape(ESCAPE_SSO, field=False)),
]

# What each state shows under the top bar, and beside the section's label.
BANDS = {
    'locked': [B_LOCKED], 'unlock-ask': [B_LOCKED], 'unlock-wrong': [B_LOCKED], 'disabled': [B_DISABLED],
    'held': [B_HELD], 'allow-ask': [B_HELD], 'both': [B_BOTH], 'both-unlocked': [B_HELD_BO],
    'cage-locked': [B_LOCKED], 'cage-disabled': [B_DISABLED], 'cage-held': [B_HELD],
    'cage-several': [B_STORAGE, B_SEVERAL], 'cage-guessing': [B_DISABLED, B_MANY],
}
COUNTS = {
    'locked': ('1 locked out', ''), 'unlock-ask': ('1 locked out', ''), 'unlock-wrong': ('1 locked out', ''), 'disabled': ('1 disabled', 'r'),
    'held': ('1 sign-in held', ''), 'allow-ask': ('1 sign-in held', ''), 'both': ('1 locked out<br>1 sign-in held', ''), 'both-unlocked': ('1 sign-in held', ''),
}
DATA = {s[0]: {'check': s[2], 'page': s[3], 'html': s[4], 'bands': BANDS.get(s[0], []), 'count': COUNTS.get(s[0])} for s in STATES}
SWITCH = ('<div class="sw" role="region" aria-label="mock-up controls">\n'
          '  <div class="swr" role="group" aria-label="state"><span class="swl">State</span>'
          + ''.join(f'<button type="button" data-state="{s[0]}" aria-pressed="false">{i} · {s[1]}</button>' for i, s in enumerate(STATES, 1))
          + '</div>\n'
          '  <div class="swr"><p class="swc" aria-live="polite"><b>Check:</b><span id="check"></span></p>'
          '<span class="swp" role="group" aria-label="width"><span>Width</span>'
          '<button type="button" data-width="wide" aria-pressed="true">Desktop</button>'
          '<button type="button" data-width="mid" aria-pressed="false">1280</button>'
          '<button type="button" data-width="phone" aria-pressed="false">Phone 390</button></span></div>\n'
          '  <div class="swr" id="note" hidden><p class="swn">At 390 wide the settings and main pages have no phone layout: they are checked down to 1280. '
          'The collisions here are in today\'s page, not in what this round adds. The door does fit a phone.</p></div>\n'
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
// Round 33's switcher. The address is #<state>, with /1280 or /phone added for a narrower window.
// Left and right arrows step through the states.
const DATA = __DATA__;
const BODIES = __BODIES__;
const CSS = __CSS__;
const ids = Object.keys(DATA);
const frame = document.getElementById('app');
let state = ids[0], width = 'wide';
function show() {
  const d = DATA[state];
  const door = d.page === 'door';
  // The door is drawn wide or at 390; it has no 1280 of its own.
  const w = door && width === 'mid' ? 'wide' : width;
  document.getElementById('check').innerHTML = d.check;
  for (const b of document.querySelectorAll('.sw [data-state]')) b.setAttribute('aria-pressed', b.dataset.state === state);
  for (const b of document.querySelectorAll('.sw [data-width]')) b.setAttribute('aria-pressed', b.dataset.width === w);
  const base = { wide: 1000, mid: 800, phone: 844 }[w];
  const pg = door ? (w === 'phone' ? 'door-phone' : 'door') : d.page;
  frame.className = w === 'wide' ? '' : w;
  document.getElementById('note').hidden = !(w === 'phone' && !door);
  frame.style.height = base + 'px';
  const doc = frame.contentDocument;
  doc.open();
  doc.write('<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">'
    + '<title>Birdcage</title><style>' + CSS + '</style></head><body>' + BODIES[pg] + '</body></html>');
  doc.close();
  if (door) doc.querySelector('.door form').outerHTML = d.html;
  else if (pg === 'settings') doc.querySelector('.people ul').outerHTML = d.html;
  if (!door) {
    // Amber lines go in the status region that is always in the page. A red line is an alert: above the
    // amber ones when both show, else where the build puts red today, straight before main.
    const live = doc.querySelector('.ntc-live');
    const of = (k) => d.bands.filter((b) => b[0] === k).map((b) => b[1]).join('');
    live.insertAdjacentHTML('beforeend', of('a'));
    live.insertAdjacentHTML(of('a') ? 'beforebegin' : 'afterend', of('r'));
    if (d.count && pg === 'settings') doc.querySelector('section[aria-label="people"] .lbl')
      .insertAdjacentHTML('afterend', '<span class="hcnt ' + d.count[1] + '">' + d.count[0] + '</span>');
  }
  doc.addEventListener('click', (ev) => { if (ev.target.closest('a, button')) ev.preventDefault(); });
  doc.addEventListener('submit', (ev) => ev.preventDefault());
  if (!door) frame.style.height = Math.max(base, doc.documentElement.scrollHeight) + 'px';
  history.replaceState(null, '', '#' + state + ({ wide: '', mid: '/1280', phone: '/phone' }[w]));
}
function go(s, w) { state = s; if (w) width = w; show(); }
function fromHash() {
  const [s, w] = location.hash.slice(1).split('/');
  if (DATA[s]) go(s, w === 'phone' ? 'phone' : (w === '1280' ? 'mid' : 'wide')); else show();
}
document.addEventListener('click', (ev) => {
  const t = ev.target;
  if (t.dataset && t.dataset.state) return go(t.dataset.state);
  if (t.dataset && t.dataset.width) return go(state, t.dataset.width);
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


SCRIPT = SCRIPT.replace('__CSS__', js(APP_CSS + CSS33)).replace('__BODIES__', js(BODIES)).replace('__DATA__', js(DATA))

html = ('<!doctype html>\n<html lang="en">\n<head>\n<meta charset="utf-8">\n'
        '<title>Birdcage · design round 33 · accounts that cannot sign in</title>\n'
        f'<style>{SHELL_CSS}</style>\n</head>\n<body>\n{SWITCH}'
        '<iframe id="app" title="Birdcage, the mock-up"></iframe>\n'
        f'{SCRIPT}</body>\n</html>\n')
assert 'round 33, people' in html and not re.search(r'https?://(?!www\.w3\.org)', html)  # noqa: S101 -- build-time self-check in a mock-up generator: no outside address
open(os.path.join(HERE, 'index.html'), 'w').write(html)
print('ok', len(html))
