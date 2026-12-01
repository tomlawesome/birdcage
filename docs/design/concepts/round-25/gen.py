#!/usr/bin/env python3
"""Round 25: account screens after sign-in (#276), keep-for settings and the repeat line (#49).
The shell (ADR-0004), the reflow (ADR-0018) and the Visitors page's list and dossier (ADR-0020)
are carried forward verbatim by executing round 19's generator without its file-writing loop,
as round 20 does. Two directions draw the same sixteen scenes on the same data:
AX "menu and sheets" (mikroview's way) and AY "one thing at a time" (the Visitors page's way).
One shared scene, the folded repeat line, does not depend on the direction.
Generates direction-ax-menu-and-sheets.html, direction-ay-one-thing-at-a-time.html,
shared-repeat-line.html and index.html.
Run here: python3 gen.py"""
import os
import re

HERE = os.path.dirname(os.path.abspath(__file__))
R19 = {}
exec(open(os.path.join(HERE, '..', 'round-19', 'gen.py')).read().split('for letter, name, fname, scenes in')[0], R19)  # noqa: S102 -- runs a tracked sibling file at a fixed path, no external input; importing it would re-run its file-writing loop
for _n in ('NIGHT_DAY', 'lane', 'NIGHT_HITS', 'set_width', 'trace', 'axis', 'BAND', 'CSS', 'STATUS', 'night_tiles',
           'EVENTS_NIGHT', 'dots', 'page', 'NIGHT_SUB'):
    globals()[_n] = R19[_n]

# ---------------------------------------------------------------- chrome: round 20's, plus the name-chip menu and SETTINGS on the deck
CSS25 = CSS + """
  /* round 20's reflowed scene, carried */
  .scene.flow { width: 1600px; min-height: 1000px; height: auto; }
  .flow .fold { top: 1000px; }
  /* mock-up furniture only: the fold's label lies along the line at the right, clear of the amber mark at the column's edge */
  .flow .fold span { left: auto; right: 64px; bottom: 5px; writing-mode: horizontal-tb; }
  .flow .row { position: relative; } .flow .main { padding: 70px 80px 48px 54px; }
  .flow .deck { top: 50%; }
  .deck .pg { margin-top: 14px; }
  .status .vl { color: var(--ink); text-decoration: underline dotted var(--accent); text-underline-offset: 3px; }
  button.ibtn { background: none; padding: 0; cursor: pointer; }
  h2.tag { margin: 0; font-weight: 400; z-index: 25; }
  .sr { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

  /* round 25: the name chip is a button; its menu is the built one (sign-in-screens.md, owner 28a) */
  .status .who-box { position: relative; }
  .status button.who { background: none; font: inherit; cursor: pointer; }
  .status button.who[aria-expanded="true"] { color: var(--ink); border-color: var(--accent); }
  .status .menu { position: absolute; top: calc(100% + 6px); right: 0; z-index: 10; min-width: 100%; background: var(--raised);
    border: 1px solid var(--hair-2); border-radius: 6px; padding: 4px; white-space: nowrap; }
  .status .menu button { display: block; width: 100%; text-align: left; background: none; border: none; border-radius: 4px; padding: 4px 8px; color: var(--ink-2); font: inherit; cursor: pointer; }
  .status .menu button:hover, .status .menu button.f { color: var(--ink); background: var(--hair-2); }
  .status .menu hr { border: 0; border-top: 1px solid var(--hair-2); margin: 4px 2px; }

  /* words and verbs */
  .tg { display: inline-block; font: 10.5px/1.5 var(--mono); color: var(--ink-2); border: 1px solid var(--hair-2); border-radius: 999px; padding: 0 8px; margin-right: 6px; white-space: nowrap; }
  .tg.a { color: var(--ink); }
  .lk { background: none; border: 0; padding: 0; font: 12.5px var(--sans); color: var(--ink-2); text-decoration: underline; text-decoration-color: rgba(157,184,232,.45);
    text-underline-offset: 3px; cursor: pointer; white-space: nowrap; }
  .lk:hover { color: var(--ink); }
  .lk.add { color: var(--accent); text-decoration: none; }
  .dt { color: var(--ink-3); margin: 0 7px; }
  .said { font: italic 12.5px var(--sans); color: var(--ink-2); }
  .lbl { font: 600 9.5px var(--mono); letter-spacing: .16em; color: var(--ink-2); text-transform: uppercase; }

  /* the door's form kit, in the dashboard: labels over underlined inputs, one outlined pill */
  .fields { display: flex; gap: 34px; align-items: flex-end; flex-wrap: wrap; }
  .fld { display: flex; flex-direction: column; gap: 3px; width: 236px; }
  .fld .lb { font: 11.5px var(--sans); color: var(--ink-2); }
  .fld input, input.days { background: transparent; border: 0; border-bottom: 1px solid var(--hair-2); border-radius: 0; color: var(--ink); padding: 6px 2px; font: 13.5px var(--sans); }
  .fld input::placeholder { color: var(--ink-2); opacity: .55; }
  .fld input.m { font: 14px var(--mono); letter-spacing: .2em; }
  .fld input.foc, input.days.foc { border-bottom-color: var(--accent); }
  .seg { border: 0; padding: 0; margin: 0; min-width: 0; }
  .seg .opts { display: flex; gap: 6px; align-items: baseline; padding: 6px 0 5px; font: 12.5px var(--mono); color: var(--ink-2); }
  .seg label { cursor: pointer; padding: 0 2px 2px; }
  .seg label.on { color: var(--ink); border-bottom: 1px solid var(--accent); }
  .seg .bar { color: var(--ink-3); }
  .note { margin: 12px 0 0; font: 12px/1.55 var(--sans); color: var(--ink-2); max-width: 660px; }
  .refuse { margin: 12px 0 0; font: 13px/1.5 var(--sans); color: var(--ink); }
  .do { display: flex; gap: 22px; align-items: center; margin-top: 16px; }
  .go { background: transparent; border: 1px solid var(--hair-2); color: var(--accent); font: 600 12.5px var(--sans); letter-spacing: .03em; border-radius: 999px; padding: 5px 22px; cursor: pointer; white-space: nowrap; }
  .go:hover { border-color: var(--accent); }
  .ghost { background: transparent; border: 1px solid var(--hair-2); border-radius: 5px; color: var(--ink-2); font: 11.5px var(--sans); padding: 4px 12px; cursor: pointer; }
  .lead { margin: 0 0 12px; font: 13.5px var(--sans); color: var(--ink); }
  .val { font: 13px var(--mono); color: var(--ink); background: rgba(6,8,14,.6); border: 1px solid var(--hair-2); border-radius: 5px; padding: 4px 10px; letter-spacing: .02em; }
  .codes { display: grid; grid-template-columns: repeat(2, max-content); gap: 7px 40px; padding: 14px 24px; border: 1px solid var(--hair-2); border-radius: 6px;
    background: rgba(6,8,14,.6); font: 13px var(--mono); color: var(--ink); letter-spacing: .04em; width: max-content; }
  .qrw { display: flex; gap: 24px; align-items: center; margin: 4px 0 16px; }
  .qr { width: 132px; height: 132px; background: #fff; border-radius: 6px; padding: 8px; flex: none; }
  .qr svg { display: block; width: 100%; height: 100%; }
  .cap { font: 600 9.5px var(--mono); letter-spacing: .14em; color: var(--ink-2); text-transform: uppercase; }
  .secret { display: block; margin-top: 4px; font: 14px var(--mono); color: var(--ink); letter-spacing: .08em; }
  .onecode { font: 22px var(--mono); color: var(--ink); letter-spacing: .1em; }

  /* the one thing being changed right now: the amber mark, nothing else is amber */
  .arm { position: relative; }
  .arm::before { content: ''; position: absolute; left: -14px; top: 10px; bottom: 10px; width: 3px; border-radius: 2px; background: var(--now); }

  /* focus and motion */
  .lk:focus-visible, .go:focus-visible, .ghost:focus-visible, .status button:focus-visible, .seg label:focus-within, .sheet .x:focus-visible, .li:focus-visible {
    outline: 1px solid var(--accent); outline-offset: 3px; }
  .fld input:focus-visible, input.days:focus-visible { outline: none; border-bottom-color: var(--accent); }
  @media (prefers-reduced-motion: reduce) { *, *::before, *::after { animation: none !important; transition: none !important; } }

  /* the sheets (AX): the About dialog's sheet, centred */
  .sheet.acct { left: 50%; top: 50%; bottom: auto; transform: translate(-50%, -50%); width: 520px; padding: 24px 30px 24px; }
  .sheet.acct h2 { margin: 0 0 14px; font: 600 17px var(--sans); letter-spacing: 0; color: var(--ink); }
  .sheet.acct .x { background: none; border: 0; padding: 0; cursor: pointer; }
  .sheet.acct .fld { width: 300px; margin-bottom: 14px; }
  .sheet.acct .do { justify-content: flex-end; margin-top: 22px; }
  .sheet.acct .note { margin-top: 4px; }
  .sheet.acct .refuse { margin: 0 0 14px; }
  .sheet.acct .lead { margin: 0 0 14px; }
  .sheet.acct .do.start, .do.start { justify-content: flex-start; margin-top: 14px; }
  .sheet .pk { display: grid; grid-template-columns: 1fr auto; align-items: baseline; padding: 10px 0; border-bottom: 1px solid var(--hair); }
  .sheet .pk .nm { font: 13px var(--sans); color: var(--ink); } .sheet .pk .fx { display: block; font: 11px var(--mono); color: var(--ink-2); margin-top: 2px; }
  .sheet .sfoot { margin-top: 18px; padding-top: 12px; border-top: 1px solid var(--hair-2); display: flex; justify-content: space-between; font: 12.5px var(--sans); color: var(--ink-2); }
  .sheet .sfoot b { color: var(--ink); font-weight: 600; }

  /* AX: the settings page, one column */
  .set { max-width: 1140px; margin-top: 18px; }
  .sec { margin-top: 30px; }
  .sec-h { display: flex; align-items: baseline; gap: 16px; padding-bottom: 8px; border-bottom: 1px solid var(--hair-2); }
  .sec-h .hint { font: italic 12.5px var(--sans); color: var(--ink-2); }
  .pr { display: grid; grid-template-columns: 120px 260px 1fr auto; column-gap: 18px; align-items: baseline; padding: 12px 0; border-bottom: 1px solid var(--hair); }
  .pr .nm { font: 500 13px var(--mono); color: var(--ink); }
  .pr .fx { font: 12.5px var(--sans); color: var(--ink-2); }
  .pr .vb { display: flex; align-items: baseline; justify-content: flex-end; }
  .inl { padding: 4px 0 18px 138px; border-bottom: 1px solid var(--hair); }
  .inl .do { margin-top: 18px; }
  .addrow { padding: 12px 0 2px; }
  .kl { display: grid; grid-template-columns: 1fr auto; column-gap: 18px; align-items: baseline; padding: 12px 0; border-bottom: 1px solid var(--hair); }
  .kl .s { font: 14px var(--sans); color: var(--ink); } .kl .s b { font-weight: 650; }
  .kl .sm { grid-column: 1; margin-top: 3px; font: 12px/1.5 var(--sans); color: var(--ink-2); } .kl .sm code { font-size: 11.5px; }
  input.days { width: 56px; text-align: center; font: 15px var(--mono); padding: 2px; margin: 0 4px; }
  .kl .opt { margin-left: 18px; }
  .kfoot { margin-top: 12px; font: 12px var(--sans); color: var(--ink-2); }

  /* AY: the Visitors page's list and dossier */
  .two25 { display: grid; grid-template-columns: 330px 1fr; column-gap: 60px; margin-top: 26px; align-items: start; }
  .list25 .lh { padding: 18px 0 7px; border-bottom: 1px solid var(--hair-2); }
  .list25 .lh:first-child { padding-top: 0; }
  .list25 .li { position: relative; display: grid; grid-template-columns: 1fr auto; row-gap: 1px; align-items: baseline; padding: 8px 34px 8px 14px; margin-left: -14px; border-bottom: 1px solid var(--hair); }
  .list25 .li.sel { background: var(--raised); border-radius: 0 8px 8px 0; border-bottom-color: transparent; }
  .list25 .li.sel::after { content: '▸'; position: absolute; right: 12px; top: 50%; transform: translateY(-50%); color: var(--accent); font: 12px var(--mono); }
  .li .nm { font: 12.5px var(--mono); color: var(--ink); } .li .tg { margin: 0; }
  .li .mt { grid-column: 1 / 3; font: 10.5px var(--mono); color: var(--ink-2); }
  .li.add .nm { font: 12.5px var(--sans); color: var(--accent); }
  .list25 .lfoot { margin-top: 14px; font: italic 12px/1.5 var(--sans); color: var(--ink-2); }
  .dos { max-width: 900px; }
  .dos h3.hd { margin: 0; font: 500 24px var(--mono); color: var(--ink); letter-spacing: -.01em; }
  .dos h3.hd .tg { font-size: 11px; vertical-align: 5px; margin-left: 14px; }
  .dos .say { margin-top: 8px; font: 14px/1.55 var(--sans); color: var(--ink); }
  .dos .gh { margin-top: 24px; padding-bottom: 7px; border-bottom: 1px solid var(--hair-2); }
  .dos .ln { display: flex; gap: 14px; align-items: baseline; padding: 10px 0; border-bottom: 1px solid var(--hair); font: 13px/1.5 var(--sans); color: var(--ink-2); }
  .dos .ln .nm { font: 13px var(--mono); color: var(--ink); min-width: 104px; }
  .dos .ln .s { color: var(--ink); } .dos .ln .s b { font-weight: 650; }
  .dos .ln .vb { margin-left: auto; display: flex; align-items: baseline; }
  .dos .ln .sm { display: block; font: 12px/1.5 var(--sans); color: var(--ink-2); margin-top: 2px; }
  .dos .verbs { margin-top: 16px; display: flex; align-items: baseline; }
  .dos .form { padding: 16px 0 18px; border-bottom: 1px solid var(--hair); }
  .dos .form.top { margin-top: 18px; border-top: 1px solid var(--hair); }
  .dos .facts25 { margin-top: 14px; }
  .dos .facts25 p { margin: 0; padding: 7px 0; border-bottom: 1px solid var(--hair); font: 13px/1.5 var(--sans); color: var(--ink-2); }
  .dim-out { opacity: .32; }

  /* the shared scene: the repeat line (#49 slice 2) */
  .pill.cnt { color: var(--ink-2); font-family: var(--mono); font-weight: 500; }
  .raw .fold25 { padding: 3px 0 2px 24px; font: italic 12px/1.6 var(--sans); color: var(--ink-2); }
  .raw .fold25::before { content: '⋯'; font-style: normal; color: var(--ink-3); margin-right: 10px; }
  .cap25 { margin-top: 40px; }
"""

LANES = list(lane)


def esc(s):
    return s.replace('&', '&amp;').replace('<', '&lt;').replace('>', '&gt;').replace('"', '&quot;')


def lk(v, add=False):
    return f'<button type="button" class="lk{" add" if add else ""}">{v}</button>'


def verbs(*vs):
    return '<span class="dt">·</span>'.join(lk(v) for v in vs)


def tg(t, a=False):
    return f'<span class="tg{" a" if a else ""}">{t}</span>'


def fld(label, kind='password', value='', ph='', cls='', fid=None):
    v = f' value="{esc(value)}"' if value else ''
    p = f' placeholder="{ph}"' if ph else ''
    return f'<label class="fld"><span class="lb">{label}</span><input type="{kind}"{v}{p} class="{cls}"></label>'


def seg(name, label, opts, on):
    o = '<span class="bar">|</span>'.join(
        f'<label class="{"on" if x == on else ""}"><input class="sr" type="radio" name="{name}"{" checked" if x == on else ""}>{x}</label>' for x in opts)
    return f'<fieldset class="seg fld"><legend class="lb">{label}</legend><div class="opts">{o}</div></fieldset>'


def do(confirm, cancel=True):
    return f'<div class="do">{lk("cancel") if cancel else ""}<button class="go">{confirm}</button></div>'


def refuse(t):
    return f'<p class="refuse" role="alert">{t}</p>'


def note(t):
    return f'<p class="note">{t}</p>'


def qr_svg(n=25):
    """A plain made-up square pattern with three corner squares. Not an encoding of anything."""
    out, seed = [], 7

    def finder(x, y):
        return (f'<rect x="{x}" y="{y}" width="7" height="7"/><rect x="{x+1}" y="{y+1}" width="5" height="5" fill="#fff"/>'
                f'<rect x="{x+2}" y="{y+2}" width="3" height="3"/>')
    for y in range(n):
        for x in range(n):
            if (x < 8 and y < 8) or (x >= n-8 and y < 8) or (x < 8 and y >= n-8):
                continue
            seed = (seed * 1103515245 + 12345) & 0x7fffffff
            if (seed >> 16) % 5 < 2:
                out.append(f'<rect x="{x}" y="{y}" width="1" height="1"/>')
    return (f'<svg viewBox="0 0 {n} {n}" shape-rendering="crispEdges" fill="#06080e" role="img" aria-label="a made-up pattern standing in for the setup code">'
            + finder(0, 0) + finder(n-7, 0) + finder(0, n-7) + ''.join(out) + '</svg>')


CODES = [f'EXAM-PLE0-{i:04d}' for i in range(1, 11)]
KEY_VALUE = 'example-key-shown-once-0000-0000'
SECRET = 'EXAMPLEEXAMPLE23'  # noqa: S105 -- a made-up value drawn in the mock-up's set-up sheet, not a credential

# ---------------------------------------------------------------- chrome
MENU_AX = ['Change password', 'Authenticator app · on', 'Passkeys · 2', 'New recovery codes…']
MENU_AX_INES = ['Change password', 'Authenticator app · on', 'Passkeys · 0', 'New recovery codes…']
MENU_AY = ['your account']


def menu(items):
    b = ''.join(f'<button role="menuitem"{" class=f" if i == 0 else ""}>{t}</button>' for i, t in enumerate(items))
    return f'<div class="menu" role="menu" aria-label="account">{b}<hr role="separator"><button role="menuitem">Sign out</button></div>'


def chrome25(who='avery (admin)', page_on='cage', settings=True, menu_items=None, visitors=4):
    """Round 20's chrome: range chips, status, the name chip; the deck lists the cage, its canaries, VISITORS and, new, SETTINGS."""
    rg = ''.join(f'<span{" class=on" if r == "14 d" else ""}>{r}</span>' for r in ['15 m', '1 h', '24 h', '14 d', '90 d'])
    st = STATUS['night'].replace('<span>4 visitors</span>', f'<span class="vl">{visitors} visitors</span>')
    open_ = menu_items is not None
    chip = (f'<span class="who-box"><button class="who" aria-haspopup="menu" aria-expanded="{"true" if open_ else "false"}">{who}</button>'
            + (menu(menu_items) if open_ else '') + '</span>')
    items = [f'<span{" class=on" if page_on == "cage" else ""}>THE CAGE</span>'] + \
            [f'<span class="k-{c}">canary-{c}</span>' for c in LANES] + \
            [f'<span class="pg{" on" if page_on == "visitors" else ""}">VISITORS</span>']
    if settings:
        items.append(f'<span class="pg{" on" if page_on == "settings" else ""}">SETTINGS</span>')
    return (f'  <div class="wordmark">BIRD<em>CAGE</em></div>\n'
            f'  <div class="status"><div class="ranges">{rg}</div>{st}{chip}</div>\n'
            f'  <nav class="deck" aria-label="Pages">{"".join(items)}</nav>\n')


def cage_page(**kw):
    """The cage page on the sweep night, as round 20's way-in scene draws it, without the callouts."""
    set_width(1520)
    parts, top = trace(NIGHT_HITS)
    y0 = top - 20
    parts.append(axis(BAND[-1]+42, NIGHT_DAY))
    h = BAND[-1] + 62 - y0
    band = f'<svg class="band" viewBox="0 {y0:.0f} 1600 {h:.0f}" aria-hidden="true">' + '\n'.join(parts) + '</svg>'
    body = chrome25(**kw) + '  <div class="main">\n'
    body += '  <div class="grp">the cage · fri 12 sep · <span class="r">1 flagged</span> · 232 hits today</div>\n'
    body += '  <div class="hero"><b class="r">One address is walking the cage.</b></div>\n'
    body += f'  <div class="sub">{NIGHT_SUB}</div>\n'
    return body + band + night_tiles() + '  </div>\n'


def sheet(title, inner, closable=True):
    tid = 't-' + re.sub(r'[^a-z]+', '-', title.lower()).strip('-')
    x = '<button class="x" aria-label="close">esc · close</button>' if closable else ''
    return (f'  <div class="dim about-dim" role="presentation"></div>\n'
            f'  <div class="sheet acct" role="dialog" aria-modal="true" aria-labelledby="{tid}">{x}'
            f'<h2 id="{tid}">{title}</h2>{inner}</div>\n')


# ---------------------------------------------------------------- the words both directions share
PW_REFUSAL = 'That password is on a list of common or breached passwords. Choose a different one.'
PW_NOTE = 'Everywhere else this account is signed in will be signed out. You\'ll stay signed in here.'
TOTP_LEAD = 'Scan this with your authenticator app, or type the secret in by hand.'
TOTP_NOTE = 'When the setup is finished, this account is signed out everywhere else. You\'ll stay signed in here.'
CODES_LEAD = ('Ten recovery codes. Each works once, in place of a code or a passkey, if you lose them. '
              'Save them somewhere safe now: this is the only time they are shown.')
LAST_LEAD = ('This removes the second step at sign-in. It is the only one this account has: turning it off signs you out now, '
             'and you\'ll set one up again the next time you sign in.')
TOTP_ON = 'An authenticator app is protecting sign-in on this account.'
PASSKEYS = [('this laptop', 'added 3 Sep · last used 2 days ago'), ('phone', 'added 9 Sep · never used — yet')]
LAST_ADMIN = 'the last admin: make another admin before changing this one'
ADMIN_NOTE = 'An admin can change settings, people and keys, run self-tests and set maintenance windows.'
LETIN_NOTE = 'They will be asked to add a second step the first time they sign in.'
RESET_GIVE = 'Give this to them in person or over a call you trust. It stops working in 24 hours or on first use.'
RESET_SMALL = ('This is the only time it is shown. Their old password has already stopped working and they have been signed out everywhere. '
               'If you lose the code, reset again.')
KEY_NOTE = 'Shown once. Birdcage keeps only its fingerprint, so copy it now.'
KEY_SMALL = 'A key can read. It cannot change anything.'
GRAFANA_FACT = 'made Tue 9 Sep · last used 2 h ago · expires 9 Sep next year'
KEEP = [('alerts', 'Alerts are kept for', 180, 'Protected alerts are not removed by age. They stay until you remove them.', True),
        ('mail', 'Sent mail is kept for', 30, 'Set on the host by <code>BIRDCAGE_MAIL_KEEP_DAYS</code>. Change it there.', False),
        ('history', 'History is kept for', 365, 'Finished state periods, self-test runs, revoked keys and tokens, finished enrolments, expired certificates.', True)]
KEEP_FOOT = 'Clean-up runs every hour. Each run that removes anything is written to the audit log.'


def pw_form(stack):
    f = fld('Current password', value='xxxxxxxxxxxx') + fld('New password', value='xxxxxxxxx', cls='foc') + fld('New password again', value='xxxxxxxxx')
    return (f if stack else f'<div class="fields">{f}</div>'), refuse(PW_REFUSAL), note(PW_NOTE)


def totp_block():
    return (f'<p class="lead">{TOTP_LEAD}</p>'
            f'<div class="qrw"><div class="qr">{qr_svg()}</div><div><span class="cap">Secret</span><span class="secret">{SECRET}</span></div></div>')


def codes_block():
    return (f'<p class="lead">{CODES_LEAD}</p><div class="codes" aria-label="ten recovery codes">' + ''.join(f'<span>{c}</span>' for c in CODES) + '</div>'
            '<div class="do start"><button class="ghost">Copy all</button></div>')


def keep_line(key, armed=False, ay=False):
    k, s, d, sm, editable = next(x for x in KEEP if x[0] == key)
    if armed:
        line = (f'<div class="kl arm"><span class="s"><label for="keep-{k}">{s}</label> <input id="keep-{k}" class="days foc" type="text" inputmode="numeric" value="30"> days'
                f'<label class="opt lk"><input class="sr" type="checkbox">keep for good</label></span><span></span>'
                f'<span class="sm">{sm}</span>'
                f'<span class="sm" style="grid-column:1/3">{do("save — alerts older than 30 days go within the hour")}</span></div>')
        return line
    v = lk('change') if editable else ''
    return f'<div class="kl"><span class="s">{s} <b>{d} days</b>.</span><span>{v}</span><span class="sm">{sm}</span></div>'


def keep_block(armed=False):
    return keep_line('alerts', armed) + keep_line('mail') + keep_line('history') + f'<div class="kfoot">{KEEP_FOOT}</div>'


# ---------------------------------------------------------------- AX: menu and sheets
SET_HEAD_AX = ('  <div class="grp">settings · fri 12 sep · <b>admins only</b></div>\n'
               '  <div class="hero">How long the cage keeps things, who may look in, and which keys may read.</div>\n'
               '  <div class="sub">Every change here is written to the audit log. Your own password and second steps are under your name, top right.</div>\n')

PEOPLE = {
    'avery': ('avery', tg('admin', True), 'this is you · signed in just now', f'<span class="said">{LAST_ADMIN}</span>'),
    'ines': ('ines', tg('can only look') + tg('authenticator app'), 'signed in 3 h ago', verbs('make admin', 'reset password', 'clear second steps', 'remove')),
    'bo': ('bo', tg('can only look'), 'never signed in — yet', verbs('make admin', 'reset password', 'remove')),
}


def prow(nm, pills, fx, vb, armed=False):
    return f'<div class="pr{" arm" if armed else ""}"><span class="nm">{nm}</span><span>{pills}</span><span class="fx">{fx}</span><span class="vb">{vb}</span></div>'


def make_admin_form():
    return (f'<p class="lead">Make ines an admin.</p><div class="fields">{fld("Your password", value="xxxxxxxxxxxx")}'
            f'{fld("Code from your authenticator app", "text", ph="123456", cls="m foc")}</div>{note(ADMIN_NOTE)}{do("confirm — ines becomes an admin")}')


def remove_form():
    return f'<p class="lead">Remove bo.</p><div class="fields">{fld("Your password", cls="foc")}</div>{do("confirm — signs them out for good")}'


def letin_form():
    return (f'<p class="lead">Let someone in.</p><div class="fields">{fld("Their name", "text", value="marit")}'
            f'{fld("A first password — they change it", value="xxxxxxxxxxxx", cls="foc")}{seg("role", "What they may do", ["can only look", "admin"], "can only look")}</div>'
            f'{note(LETIN_NOTE)}{do("let them in")}')


def makekey_form():
    return (f'<p class="lead">Make a read-only key.</p><div class="fields">{fld("Name it — grafana, the-laptop", "text", value="the-laptop")}'
            f'{seg("life", "How long it lasts", ["one year", "never"], "one year")}{fld("Your password", cls="foc")}</div>'
            f'{note(KEY_SMALL)}{do("make it")}')


def reset_code_block(in_sheet):
    head = '' if in_sheet else '<p class="lead">One-time code for ines</p>'
    return (f'{head}<div class="do start" style="margin-top:0"><span class="onecode">EXAM-PLE0-CODE</span><button class="ghost">Copy code</button></div>'
            f'<p class="lead" style="margin:14px 0 0">{RESET_GIVE}</p>{note(RESET_SMALL)}'
            f'<div class="do"{"" if in_sheet else ""}><button class="go">Done</button></div>')


def ax_settings(state=None):
    armed_keep = state == 'keep-lower'
    out = chrome25(page_on='settings') + '  <div class="main">\n' + SET_HEAD_AX + '  <div class="set">\n'
    out += ('   <section class="sec" aria-label="keep for"><div class="sec-h"><span class="lbl">keep for</span>'
            '<span class="hint">how long the cage keeps what it has seen</span></div>' + keep_block(armed_keep) + '</section>\n')
    # people
    out += ('   <section class="sec" aria-label="people"><div class="sec-h"><span class="lbl">people</span>'
            '<span class="hint">who may look in, and who may change things</span></div>')
    for p in ('avery', 'ines', 'bo'):
        nm, pills, fx, vb = PEOPLE[p]
        if state == 'make-admin' and p == 'ines':
            out += f'<div class="arm">{prow(nm, pills, fx, vb)}<div class="inl">{make_admin_form()}</div></div>'
        elif state == 'remove' and p == 'bo':
            out += f'<div class="arm">{prow(nm, pills, fx, vb)}<div class="inl">{remove_form()}</div></div>'
        else:
            out += prow(nm, pills, fx, vb)
    if state == 'let-in':
        out += f'<div class="arm"><div class="inl" style="padding-top:16px">{letin_form()}</div></div>'
    else:
        out += f'<div class="addrow">{lk("+ let someone in", True)}</div>'
    out += '</section>\n'
    # keys
    out += ('   <section class="sec" aria-label="keys"><div class="sec-h"><span class="lbl">keys</span>'
            '<span class="hint">read-only keys for tools that read the cage; agents get their own at enrolment</span></div>')
    out += prow('grafana', tg('read-only'), GRAFANA_FACT, lk('revoke'))
    if state == 'keys':
        out += (f'<div class="arm">{prow("the-laptop", tg("read-only"), f"<span class=val>{KEY_VALUE}</span>", lk("copy") + "<span class=dt>·</span>" + lk("done"))}'
                f'<div class="inl" style="padding-top:0">{note(KEY_NOTE).replace("margin: 12px", "margin: 0")}</div></div>')
        out += f'<div class="addrow">{lk("+ make a key", True)}</div>'
    elif state == 'make-key':
        out += f'<div class="arm"><div class="inl" style="padding-top:16px">{makekey_form()}</div></div>'
    else:
        out += prow('the-laptop', tg('read-only'), 'made just now · never used — yet · expires 12 Sep next year', lk('revoke'))
        out += f'<div class="addrow">{lk("+ make a key", True)}</div>'
    out += '</section>\n  </div>\n  </div>\n'
    return out


def ax_scene(sid):
    if sid == 'menu':
        return cage_page(menu_items=MENU_AX)
    if sid == 'password':
        f, r, n = pw_form(True)
        return cage_page() + sheet('Change your password', f + r + n + do('Change password'))
    if sid == 'steps':
        rows_ = ''.join(f'<div class="pk"><span><span class="nm">{nm}</span><span class="fx">{fx}</span></span><span>{verbs("rename", "remove")}</span></div>' for nm, fx in PASSKEYS)
        inner = (f'<p class="lead" style="color:var(--ink-2)">A fingerprint, face or device PIN, asked for at sign-in after your password.</p>{rows_}'
                 f'<div class="addrow">{lk("+ add a passkey", True)}</div>'
                 f'<div class="sfoot"><span>Authenticator app: <b>on</b></span>{lk("new recovery codes…")}</div>')
        return cage_page() + sheet('Passkeys', inner)
    if sid == 'authenticator':
        inner = totp_block() + fld('Code from the app', 'text', ph='123456', cls='m foc') + note(TOTP_NOTE) + do('Confirm')
        return cage_page() + sheet('Authenticator app', inner)
    if sid == 'codes':
        return cage_page() + sheet('Recovery codes', codes_block() + '<div class="do"><button class="go">I have saved these</button></div>', closable=False)
    if sid == 'last-step':
        inner = f'<p class="lead">{LAST_LEAD}</p>' + fld('Your password', cls='foc') + do('Turn off authenticator app')
        return cage_page() + sheet('Turn off the authenticator app', inner)
    if sid == 'keep':
        return ax_settings()
    if sid == 'reset-code':
        return ax_settings() + sheet('One-time code for ines', reset_code_block(True))
    if sid == 'people':
        return ax_settings()
    if sid == 'viewer':
        return cage_page(who='ines (can only look)', settings=False, menu_items=MENU_AX_INES)
    return ax_settings(sid)


# ---------------------------------------------------------------- AY: one thing at a time
def li(nm, pill, mt, sel=False, add=False):
    return (f'<div class="li{" sel" if sel else ""}{" add" if add else ""}" role="option" aria-selected="{"true" if sel else "false"}" tabindex="{0 if sel else -1}">'
            f'<span class="nm">{nm}</span>{pill}' + (f'<span class="mt">{mt}</span>' if mt else '') + '</div>')


def ay_list(sel, viewer=False, made=True):
    you = 'ines' if viewer else 'avery'
    yt = tg('can only look') if viewer else tg('admin', True)
    ym = 'password · authenticator app' if viewer else 'password · authenticator app · 2 passkeys'
    out = '<div class="list25" role="listbox" aria-label="settings">'
    out += '<div class="lh lbl">you</div>' + li(you, yt, ym, sel == 'you')
    if viewer:
        return out + '<div class="lfoot">The cage\'s settings, people and keys are an admin\'s to change.</div></div>'
    out += '<div class="lh lbl">the cage</div>' + li('keep for', '', 'alerts 180 d · sent mail 30 d · history 365 d', sel == 'keep')
    out += '<div class="lh lbl">people</div>'
    out += li('avery', tg('admin', True), 'this is you · the last admin', sel == 'p-avery')
    out += li('ines', tg('can only look'), 'signed in 3 h ago', sel == 'ines')
    out += li('bo', tg('can only look'), 'never signed in — yet', sel == 'bo')
    out += li('+ let someone in', '', '', sel == 'let-in', add=True)
    out += '<div class="lh lbl">keys</div>'
    out += li('grafana', tg('read-only'), 'last used 2 h ago', sel == 'grafana')
    if made:
        out += li('the-laptop', tg('read-only'), 'made just now · shown once', sel == 'the-laptop')
    out += li('+ make a key', '', '', sel == 'make-key', add=True)
    return out + '</div>'


def ay_you(state=None, viewer=False):
    name = 'ines' if viewer else 'avery'
    pill = tg('can only look') if viewer else tg('admin', True)
    pks = [] if (viewer or state == 'last-step') else PASSKEYS
    if viewer:
        say = 'ines can only look. Signed in 3 hours ago. Authenticator app on.'
    elif state == 'last-step':
        say = 'avery is an admin. Signed in just now. Authenticator app on; no passkeys.'
    else:
        say = 'avery is an admin. Signed in just now. Authenticator app on; two passkeys.'
    out = f'<div class="dos"><h3 class="hd">{name}{pill}</h3><div class="say">{say}</div>'
    dim = ' dim-out' if state == 'codes' else ''
    # password
    out += f'<div class="gh lbl{dim}">password</div>'
    if state == 'password':
        f, r, n = pw_form(False)
        out += f'<div class="ln"><span class="s">A password, then a second step, every sign-in.</span></div>'
        out += f'<div class="form arm" role="group" aria-label="change your password"><p class="lead">Change your password.</p>{f}{r}{n}{do("Change password")}</div>'
    else:
        out += f'<div class="ln{dim}"><span class="s">A password, then a second step, every sign-in.</span><span class="vb">{lk("change…")}</span></div>'
    # second steps
    out += f'<div class="gh lbl{dim}">second steps</div>'
    if state == 'authenticator':
        out += '<div class="ln"><span class="nm">authenticator</span><span class="s">No authenticator app yet.</span></div>'
        out += (f'<div class="form arm" role="group" aria-label="set up an authenticator app">{totp_block()}'
                f'{fld("Code from the app", "text", ph="123456", cls="m foc")}{note(TOTP_NOTE)}{do("Confirm")}</div>')
    elif state == 'last-step':
        out += f'<div class="ln"><span class="nm">authenticator</span><span class="s">{TOTP_ON}</span></div>'
        out += (f'<div class="form arm" role="group" aria-label="turn off the authenticator app"><p class="lead">{LAST_LEAD}</p>'
                f'<div class="fields">{fld("Your password", cls="foc")}</div>{do("Turn off authenticator app")}</div>')
    else:
        out += f'<div class="ln{dim}"><span class="nm">authenticator</span><span class="s">{TOTP_ON}</span><span class="vb">{lk("turn off")}</span></div>'
    for nm, fx in pks:
        out += f'<div class="ln{dim}"><span class="nm">{nm}</span><span>passkey · {fx}</span><span class="vb">{verbs("rename", "remove")}</span></div>'
    if not pks:
        out += f'<div class="ln{dim}"><span class="nm">passkeys</span><span>None yet.</span></div>'
    out += f'<div class="ln{dim}" style="border-bottom:0">{lk("+ add a passkey", True)}</div>'
    # recovery codes
    out += '<div class="gh lbl">recovery codes</div>'
    if state == 'codes':
        out += '<div class="ln"><span class="s">A new set replaces the old one the moment it is shown.</span></div>'
        out += f'<div class="form arm" role="group" aria-label="your new recovery codes">{codes_block()}<div class="do"><button class="go">I have saved these</button></div></div>'
    else:
        out += f'<div class="ln"><span class="s">Ten codes, each working once, for when your second steps are lost.</span><span class="vb">{lk("new recovery codes…")}</span></div>'
    return out + '</div>'


def ay_keep(armed=False):
    out = ('<div class="dos"><h3 class="hd">keep for</h3><div class="say">How long the cage keeps what it has seen. '
           'Alerts 180 days, sent mail 30 days, history 365 days.</div><div class="facts25">')
    out += keep_block(armed)
    return out + '</div></div>'


def ay_person(p, state=None):
    if p == 'ines':
        out = (f'<div class="dos"><h3 class="hd">ines{tg("can only look")}</h3>'
               '<div class="say">ines can only look. Signed in 3 hours ago. Authenticator app on.</div><div class="facts25">'
               '<p>Sees everything on the dashboard; changes nothing.</p><p>Second steps: an authenticator app. No passkeys.</p></div>')
        vb = verbs('make admin', 'reset password', 'clear second steps', 'remove')
    else:
        out = (f'<div class="dos"><h3 class="hd">bo{tg("can only look")}</h3>'
               '<div class="say">bo can only look. Never signed in — yet.</div><div class="facts25">'
               '<p>Sees everything on the dashboard; changes nothing.</p><p>No second step yet: one is asked for at the first sign-in.</p></div>')
        vb = verbs('make admin', 'reset password', 'remove')
    out += f'<div class="verbs">{vb}</div>'
    if state == 'make-admin':
        out += f'<div class="form top arm" role="group" aria-label="make ines an admin">{make_admin_form()}</div>'
    elif state == 'remove':
        out += f'<div class="form top arm" role="group" aria-label="remove bo">{remove_form()}</div>'
    elif state == 'reset-code':
        out += f'<div class="form top arm" role="group" aria-label="one-time code for ines">{reset_code_block(False)}</div>'
    return out + '</div>'


LEAD_LETIN = '<p class="lead">Let someone in.</p>'
LEAD_KEY = '<p class="lead">Make a read-only key.</p>'


def ay_letin():
    return ('<div class="dos"><h3 class="hd">let someone in</h3><div class="say">A new person can only look, unless you choose admin.</div>'
            f'<div class="form top arm" role="group" aria-label="let someone in">{letin_form().replace(LEAD_LETIN, "")}</div></div>')


def ay_keys(state):
    if state == 'keys':
        return (f'<div class="dos"><h3 class="hd">the-laptop{tg("read-only")}</h3>'
                '<div class="say">the-laptop can read. Made just now; expires 12 Sep next year.</div>'
                f'<div class="facts25"><p>{KEY_SMALL}</p><p>Made by avery, Fri 12 Sep 22:04. Never used — yet.</p></div>'
                f'<div class="form top arm" role="group" aria-label="the new key, shown once"><div class="do" style="margin-top:0"><span class="val">{KEY_VALUE}</span>'
                f'{lk("copy")}<span class="dt" style="margin:0 -14px">·</span>{lk("done")}</div>{note(KEY_NOTE)}</div>'
                f'<div class="verbs">{lk("revoke")}</div></div>')
    return ('<div class="dos"><h3 class="hd">make a key</h3><div class="say">A key lets a tool read the cage: a dashboard, a script on the-laptop.</div>'
            f'<div class="form top arm" role="group" aria-label="make a key">{makekey_form().replace(LEAD_KEY, "")}</div></div>')


SET_HEAD_AY = ('  <div class="grp">settings · fri 12 sep · <b>avery</b></div>\n'
               '  <div class="hero">Your account, how long the cage keeps things, who may look in, and which keys may read.</div>\n'
               '  <div class="sub">Pick one on the left; it opens on the right. Every change here is written to the audit log.</div>\n')
SET_HEAD_AY_VIEWER = ('  <div class="grp">settings · fri 12 sep · <b>ines</b></div>\n'
                      '  <div class="hero">Your account.</div>\n'
                      '  <div class="sub">Your password and your second steps. Every change here is written to the audit log.</div>\n')


def ay_page(sel, right, viewer=False, made=True, dim_list=False):
    who = 'ines (can only look)' if viewer else 'avery (admin)'
    out = chrome25(who=who, page_on='settings') + '  <div class="main">\n' + (SET_HEAD_AY_VIEWER if viewer else SET_HEAD_AY)
    lst = ay_list(sel, viewer, made)
    if dim_list:
        lst = lst.replace('<div class="list25"', '<div class="list25 dim-out" inert')
    return out + f'  <div class="two25">{lst}{right}</div>\n  </div>\n'


def ay_scene(sid):
    if sid == 'menu':
        return cage_page(menu_items=MENU_AY)
    if sid in ('password', 'authenticator', 'last-step'):
        return ay_page('you', ay_you(sid))
    if sid == 'steps':
        return ay_page('you', ay_you())
    if sid == 'codes':
        return ay_page('you', ay_you('codes'), dim_list=True)
    if sid == 'keep':
        return ay_page('keep', ay_keep())
    if sid == 'keep-lower':
        return ay_page('keep', ay_keep(True))
    if sid == 'people':
        return ay_page('ines', ay_person('ines'))
    if sid == 'let-in':
        return ay_page('let-in', ay_letin())
    if sid in ('make-admin', 'reset-code'):
        return ay_page('ines', ay_person('ines', sid))
    if sid == 'remove':
        return ay_page('bo', ay_person('bo', 'remove'))
    if sid == 'keys':
        return ay_page('the-laptop', ay_keys('keys'))
    if sid == 'make-key':
        return ay_page('make-key', ay_keys('make-key'), made=False)
    if sid == 'viewer':
        return ay_page('you', ay_you(viewer=True), viewer=True)
    raise KeyError(sid)


# ---------------------------------------------------------------- the scenes, same ids in both directions
SCENES = [
    ('menu', 'the cage page, the name-chip menu open', 'THE MENU'),
    ('password', 'changing your password, after a refused try', 'CHANGE PASSWORD · REFUSED'),
    ('steps', 'your second steps at rest', 'SECOND STEPS'),
    ('authenticator', 'setting up an authenticator app', 'AUTHENTICATOR APP · SET UP'),
    ('codes', 'ten recovery codes, shown once', 'RECOVERY CODES · SHOWN ONCE'),
    ('last-step', 'turning off your only second step (drawn for an account with no passkeys)', 'THE ONLY SECOND STEP'),
    ('keep', 'keep-for settings at rest', 'KEEP FOR'),
    ('keep-lower', 'alerts lowered from 180 to 30 days, armed', 'KEEP FOR · LOWERING'),
    ('people', 'the people at rest', 'PEOPLE'),
    ('let-in', 'letting someone in', 'LET SOMEONE IN'),
    ('make-admin', 'making ines an admin', 'MAKE ADMIN'),
    ('remove', 'removing bo', 'REMOVE'),
    ('reset-code', 'the one-time code after reset password on ines', 'RESET PASSWORD · THE CODE'),
    ('keys', 'keys, just after making one', 'KEYS · SHOWN ONCE'),
    ('make-key', 'making a key', 'MAKE A KEY'),
    ('viewer', 'what ines sees: she can only look', 'WHAT INES SEES'),
]
FOLD = '  <div class="fold"><span>1000 px · the window\'s bottom edge · the rest scrolls</span></div>\n'


def scene25(sid, caption, body, tag):
    return (f'<section class="scene flow" id="{sid}" aria-labelledby="{sid}-c">\n{body}{FOLD}'
            f'  <button class="ibtn" aria-label="about birdcage">i</button>\n  <h2 class="tag" id="{sid}-c">{tag}</h2>\n</section>')


def write(fname, title, scenes):
    html = page(title, scenes).replace(f'<style>{CSS}</style>', f'<style>{CSS25}</style>')
    open(os.path.join(HERE, fname), 'w').write(html)


DIRS = [('ax', 'Menu and sheets', 'direction-ax-menu-and-sheets.html', ax_scene,
         'Your own account lives in the name-chip menu; each item opens a sheet over the dimmed dashboard. Admins get a settings page, one column: keep for, people, keys, with verbs that open inline rows.'),
        ('ay', 'One thing at a time', 'direction-ay-one-thing-at-a-time.html', ay_scene,
         'No sheets. Everyone gets a settings page shaped like the Visitors page: a list on the left (you, the cage, people, keys), one dossier on the right, its forms opened in place.')]

for letter, name, fname, fn, _ in DIRS:
    sc = []
    for i, (sid, aria, tag) in enumerate(SCENES, 1):
        sc.append(scene25(f'{letter}-{sid}', aria, fn(sid), f'{letter.upper()} · {name.upper()} · SCENE {i} · {tag}'))
    write(fname, f'Birdcage · round 25 · {letter.upper()} · {name}', sc)


# ---------------------------------------------------------------- the shared scene: the repeat line (#49 slice 2)
def raw25(lines, fold=None, more=''):
    ls = ''.join(f'<div class="l"><span>{t}</span><span class="c-{c}">canary-{c}</span><span class="g">{s}</span><b>{w}</b></div>' for t, c, s, w in lines)
    return f'  <div class="raw">{ls}' + (f'<div class="fold25">{fold}</div>' if fold else '') + f'<div class="more">{more}</div></div>\n'


def repeat_scene():
    burst = [('22:03:31', 'lan', 'ssh :22', 'login root / •••'), ('22:03:31', 'lan', 'ssh :22', 'login admin / •••'),
             ('22:03:31', 'lan', 'ssh :22', 'login root / •••'), ('22:03:32', 'lan', 'ssh :22', 'login ubuntu / •••'),
             ('22:03:32', 'lan', 'ssh :22', 'login admin / •••')]
    body = chrome25(visitors=5) + '  <div class="main">\n'
    body += '  <div class="grp">the cage · fri 12 sep · events · 14 days · <b>5 visitors</b> · newest first</div>\n'
    body += '  <div class="hero">A burst is five lines and a count.</div>\n'
    body += ('  <div class="sub">The cage page\'s event row for a visitor that knocked 1,500 times in a minute, its raw lines open. '
             'The first five lines of a burst are kept whole; the rest are counted, not listed. The rest of the page is unchanged.</div>\n')
    body += '  <div class="grp ev-h">a burst · folded</div>\n'
    body += (f'  <div class="row k-rp"><div class="t">22:04:29<small>1 min burst</small></div><div class="kind">✱ REPEAT<small>1,500× · 1 of 4</small></div>'
             f'<div class="who"><span class="ip">203.0.113.250</span> tried ssh on <b>canary-lan</b> {dots(["lan"])} 1,500 times in one minute.</div>'
             '<div class="acts"><span class="pill quiet cnt">×1,500 in 60 s</span><button class="pill open" style="background:var(--raised)">raw lines ▾</button></div></div>\n')
    body += raw25(burst, 'and 1,495 more like it, until 22:04:29. Their payloads were not kept.',
                  '1,500 hits · the first five of the burst, whole · what the canary logged, verbatim')
    body += '  <div class="grp ev-h cap25">an ordinary row · no burst, nothing folded, nothing new</div>\n'
    k, t, kd, who, _ = EVENTS_NIGHT[2]
    body += (f'  <div class="row {k}"><div class="t">{t}</div><div class="kind">{kd}</div><div class="who">{who}</div>'
             '<div class="acts"><button class="pill open" style="background:var(--raised)">raw lines ▾</button></div></div>\n')
    body += raw25([('19:11:22', 'lan', 'http :80', 'GET /admin'), ('19:11:04', 'lan', 'http :80', 'GET /')], None,
                  '2 lines · this address\'s hits in the chosen range, newest first · what the canary logged, verbatim')
    return body + '  </div>\n'


write('shared-repeat-line.html', 'Birdcage · round 25 · the repeat line',
      [scene25('repeat-line', 'the repeat line: a burst folded to five lines and a count, and an ordinary row unchanged', repeat_scene(),
               'SHARED · THE REPEAT LINE — a burst folded to five lines and a count; an ordinary row, unchanged')])


# ---------------------------------------------------------------- index
def idx():
    css = """
  body { margin: 0; padding: 40px; background: #06080e; color: #e9eefb; font: 15px/1.5 system-ui, sans-serif; }
  h1 { font-size: 20px; margin: 0 0 6px; } h1 span { color: #9db8e8; }
  h2.calls { font-size: 15px; margin: 28px 0 6px; color: #97a4c4; }
  p { color: #97a4c4; max-width: 80ch; }
  ul { color: #97a4c4; max-width: 80ch; padding-left: 22px; } ul b { color: #e9eefb; }
  .grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 28px; margin-top: 28px; }
  .dir h2 { font-size: 16px; margin: 0 0 4px; } .dir h2 small { color: #97a4c4; font-weight: 400; font-family: ui-monospace, monospace; font-size: 12px; margin-left: 8px; }
  .dir p { font-size: 13.5px; margin: 0 0 12px; }
  .dir img { width: 100%; display: block; margin-bottom: 12px; border-bottom: 1px solid rgba(160,185,230,.26); }
  .dir a { display: block; color: #9db8e8; text-decoration: none; font: 13px ui-monospace, monospace; padding: 3px 0; }
  .dir .one { font-weight: 600; margin-bottom: 4px; }
  h2.pairs { font-size: 18px; margin: 56px 0 4px; }
  .pair { margin-top: 44px; } .pair h3 { font-size: 16px; margin: 0 0 10px; } .pair h3 span { color: #97a4c4; font-weight: 400; }
  .pair figure { margin: 0 0 22px; } .pair figcaption { font: 600 13px ui-monospace, monospace; color: #9db8e8; margin-bottom: 6px; }
  .pair figcaption a { color: #97a4c4; font-weight: 400; text-decoration: none; margin-left: 10px; }
  .pair img { display: block; width: 100%; max-width: 1600px; height: auto; border: 1px solid rgba(160,185,230,.26); }
"""
    out = (f'<!doctype html>\n<html lang="en">\n<head>\n<meta charset="utf-8">\n<title>Birdcage · design round 25</title>\n<style>{css}</style>\n</head>\n<body>\n'
           '<h1>Birdcage <span>· design round 25 · account screens, keep-for settings and the repeat line (#276, #49)</span></h1>\n'
           '<p>What a signed-in person can do with their own account, what an admin can do with people, keys and how long the cage keeps things, '
           'and how a burst of 1,500 knocks reads in raw lines. The shell, the deck, the event row and the Visitors page\'s list and dossier are carried forward unchanged. '
           'Two directions draw the same sixteen scenes on the same data; one scene is shared.</p>\n'
           '<h2 class="calls">Shared by both</h2>\n<ul>\n'
           '  <li><b>Two kinds of people:</b> <code>admin</code> and <code>can only look</code>. An admin can be made here, with your password and a code.</li>\n'
           '  <li><b>Keys are read-only keys only;</b> one year unless <code>never</code>.</li>\n'
           '  <li><b>The last admin</b> and <b>you</b> cannot be removed or reset: a quiet sentence stands where the verb would be.</li>\n'
           '  <li><b>Keep for</b> is three sentences; a period fixed on the host says where it is set; lowering one arms a confirm that says what goes.</li>\n'
           '</ul>\n<div class="grid">\n')
    for letter, name, fname, _, one in DIRS:
        out += (f'  <div class="dir">\n    <h2>{name}<small>{letter.upper()}</small></h2>\n    <p>{one}</p>\n'
                f'    <a class="one" href="{fname}">{fname} ▸</a>\n')
        for i, (sid, aria, _) in enumerate(SCENES, 1):
            out += f'    <a href="{fname}#{letter}-{sid}">scene {i} · {aria}</a>\n'
        out += '  </div>\n'
    out += ('  <div class="dir">\n    <h2>The repeat line<small>shared</small></h2>\n'
            '    <p>Not a direction: the same in both. A burst keeps its first five raw lines whole and counts the rest in one quiet line; an ordinary row does not change.</p>\n'
            '    <a class="one" href="shared-repeat-line.html">shared-repeat-line.html ▸</a>\n'
            '    <a href="shared-repeat-line.html#repeat-line">the repeat line · a burst folded, and an ordinary row</a>\n  </div>\n')
    out += ('</div>\n<h2 class="pairs">Every scene, full size, one direction above the other</h2>\n'
            '<p>Each picture is the real mock-up at its drawn size (1600 px wide; narrower windows shrink it). "open live" goes to the page itself.</p>\n')
    for i, (sid, aria, _) in enumerate(SCENES, 1):
        out += f'<div class="pair">\n  <h3>Scene {i} <span>· {aria}</span></h3>\n'
        for letter, name, fname, _, _ in DIRS:
            out += (f'  <figure><figcaption>{name}<a href="{fname}#{letter}-{sid}">open live ▸</a></figcaption>'
                    f'<img loading="lazy" src="shots/{letter}-{sid}.png" alt="{name}: {aria}"></figure>\n')
        out += '</div>\n'
    out += ('<div class="pair">\n  <h3>The repeat line <span>· shared by both</span></h3>\n'
            '  <figure><figcaption>A burst folded, and an ordinary row<a href="shared-repeat-line.html#repeat-line">open live ▸</a></figcaption>'
            '<img loading="lazy" src="shots/repeat-line.png" alt="The repeat line: five raw lines and a count"></figure>\n</div>\n')
    return out + '</body>\n</html>\n'


open(os.path.join(HERE, 'index.html'), 'w').write(idx())
print('ok')
