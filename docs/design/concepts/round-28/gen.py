#!/usr/bin/env python3
"""Round 28: the account screens' look (#276). Direction AX, round 26's states and words, redrawn.
Round 26's generator is executed without its file-writing part (everything from its `FNAME =` line on is
left out), so the chrome, the cage page, the tokens and every word come from the same code. This round
adds one rule block (CSS28) and lays the same parts out again; no word is typed here that round 26 does
not show, which `check_words()` proves on every run.
Generates index.html: the live scenes one at a time with a switcher (owner 124a).
Run here: python3 gen.py"""
import collections
import os
import re

HERE = os.path.dirname(os.path.abspath(__file__))
R26_PATH = os.path.join(HERE, '..', 'round-26', 'gen.py')
R26 = {'__file__': R26_PATH}
exec(open(R26_PATH).read().split("FNAME = 'direction-ax")[0], R26)  # noqa: S102 -- runs a tracked sibling file at a fixed path, no external input; importing it would re-run its file-writing part
for _n in ('CSS', 'CSS25', 'cage_page', 'chrome25', 'sheet', 'fld', 'do', 'note', 'lk', 'verbs', 'tg', 'scene25', 'page', 'keep_block',
           'PASSKEYS', 'AUTH_OFF_LEAD', 'CODES_NEW_LEAD', 'REMOVE_LAST_LEAD', 'ADMIN_NOTE', 'GRAFANA_FACT', 'SET_HEAD', 'LETIN_NOTE2',
           'AVERY', 'INES', 'BO', 'MARIT_NEW', 'MARIT_ADMIN', 'SEQ', 'SCENES26', 'SCENES26B'):
    globals()[_n] = R26[_n]

# Round 28's only added styles. Existing tokens only; no new colour (the washes are --accent and --void at an alpha).
CSS28 = CSS25 + """
  /* ---- round 28: the look. One row shape everywhere, one way to open a row, one place for the button. ---- */

  /* verbs: a quieter underline, so four in a row do not rule the line */
  .lk { text-decoration-thickness: 1px; text-decoration-color: rgba(157,184,232,.32); text-underline-offset: 4px; }
  .dt { margin: 0 9px; }
  /* the one button: the door's outlined pill, given enough presence to be found first */
  .go { padding: 8px 22px; font: 600 13px var(--sans); letter-spacing: .01em; border-color: rgba(157,184,232,.55); background: rgba(157,184,232,.08); }
  .do { gap: 20px; }
  .ghost { padding: 6px 14px; font-size: 12px; }

  /* fields: the door's kit, larger type, the focused one named by its label as well as its line */
  .fld { gap: 2px; }
  .fld .lb { font: 12px var(--sans); color: var(--ink-2); }
  .fld input { padding: 7px 0 8px; font: 15px var(--sans); }
  .fld input.m { font: 15px var(--mono); }
  .fld input.foc { border-bottom-color: var(--accent); box-shadow: 0 1px 0 var(--accent); }
  .fld:has(input.foc) .lb { color: var(--accent); }
  /* role: a two-part switch in place of two words and a bar */
  .seg .opts { gap: 0; padding: 0; margin-top: 7px; border: 1px solid var(--hair-2); border-radius: 999px; width: max-content; font: 12px var(--mono); overflow: hidden; }
  .seg label { padding: 5px 14px; border: 0; }
  .seg label.on { border: 0; color: var(--ink); background: rgba(157,184,232,.16); }

  /* the sheet: hung from a fixed line so its title stays put while it grows; edges shared by title, fields and button */
  .dim.about-dim { background: rgba(6,8,14,.66); backdrop-filter: blur(2px); }
  .sheet.acct { top: 208px; transform: translateX(-50%); width: 480px; padding: 28px 32px 28px; border-radius: 12px; overflow: hidden;
    box-shadow: 0 30px 90px rgba(0,0,0,.6), inset 0 1px 0 rgba(233,238,251,.05); }
  .sheet.acct h2 { margin: 0 0 22px; font: 600 18px/1.3 var(--sans); letter-spacing: -.005em; }
  .sheet.acct .x { top: 28px; right: 32px; font: 10.5px/1.5 var(--mono); color: var(--ink-2); border: 1px solid var(--hair-2); border-radius: 5px; padding: 1px 7px; }
  .sheet.acct h2 + .lead { margin-top: -10px; }
  .sheet.acct .lead { margin: 0 0 22px; font: 13.5px/1.55 var(--sans); color: var(--ink); }
  .sheet.acct .fld { width: 100%; margin-bottom: 18px; }
  .sheet.acct .do { margin-top: 28px; }
  .sheet.acct .fld + .do { margin-top: 10px; }
  .sheet.acct .note { margin: 8px 0 0; }
  /* rows in a sheet: a list under the title, verbs centred on the pair of lines */
  .sheet .pkl { margin-top: -8px; border-top: 1px solid var(--hair); }
  .sheet .pk { align-items: center; padding: 13px 0; }
  .sheet .pk .nm { font: 14px var(--sans); } .sheet .pk .fx { margin-top: 3px; }
  .sheet .pk > .fx { margin: 0; font: 13px var(--sans); }
  .sheet .addrow { padding: 14px 0 0; }
  /* the sheet's foot: a band across the bottom edge, the account's other second step */
  .sheet .sfoot { margin: 24px -32px -28px; padding: 14px 32px 15px; border-top: 1px solid var(--hair); background: rgba(6,8,14,.38); align-items: baseline; }

  /* the thing being changed: one inset panel holding the row and its form, the amber mark on its edge.
     In a sheet the panel is cut into the surface; on a page it is raised off it, like a canary's tile. */
  .open { position: relative; border: 1px solid var(--hair-2); border-radius: 8px; }
  .open::before { content: ''; position: absolute; left: -1px; top: 12px; bottom: 12px; width: 3px; border-radius: 2px; background: var(--now); }
  .open > .pk, .open > .pr { border-bottom: 0; }
  .sheet .open { margin: -1px -16px 0; padding: 0 15px; background: rgba(6,8,14,.5); }
  .sheet .open.new { margin-top: 14px; padding-top: 16px; }
  .sheet .open .frm { padding: 4px 0 16px; }
  .sheet .open .frm .fld:last-of-type { margin-bottom: 0; }
  .sheet.acct .open .do { margin-top: 20px; }
  .sheet .open .lead { margin: 0 0 18px; }

  /* the one-time code: set in a well, its Copy inside the same edge */
  .codebox { display: flex; align-items: center; justify-content: space-between; padding: 14px 14px 14px 18px; border: 1px solid var(--hair-2); border-radius: 8px; background: rgba(6,8,14,.5); }
  .codebox .onecode { font: 20px var(--mono); letter-spacing: .08em; }
  .sheet.acct .codebox + .lead { margin: 18px 0 0; }

  /* the settings page: the section's name in the margin, its rows in one measured column */
  .set { max-width: 1000px; margin-top: 24px; }
  .sec { display: grid; grid-template-columns: 188px minmax(0, 1fr); margin-top: 0; padding-bottom: 30px; }
  .sec-h { border: 0; border-top: 1px solid var(--hair-2); padding: 17px 0 0; }
  .sec-b { border-top: 1px solid var(--hair-2); }
  .kl { align-items: center; padding: 14px 0; }
  .kl .s { font: 14.5px var(--sans); } .kl > span:nth-child(2) { grid-row: 1 / 3; grid-column: 2; }
  .kl .sm { margin-top: 2px; }
  .kfoot { margin-top: 14px; }
  /* a person or a key: the name and what they are, then the facts under it; verbs at the right, as in a sheet */
  .pr { grid-template-columns: minmax(0, 1fr) auto; column-gap: 24px; align-items: center; padding: 13px 0; }
  .pr .id { display: flex; align-items: center; gap: 12px; }
  .pr .nm { font: 500 13.5px var(--mono); }
  .pr .tg { margin-right: 0; } .pr .id .tg + .tg { margin-left: -6px; }
  .pr .fx { display: block; margin-top: 4px; font: 11px var(--mono); color: var(--ink-2); }
  .addrow { padding: 14px 0 0; }
  .set .open { margin: -1px -20px 0; padding: 0 19px; background: var(--raised); }
  .set .open.new { margin-top: 14px; }
  .set .open + .pr, .set .open + .addrow { border-top: 0; }
  /* an open form on the page: what will happen at the left; you, and the button, at the right, under the verb that opened it */
  .frm2 { display: grid; grid-template-columns: minmax(0, 1fr) 280px; column-gap: 56px; padding: 6px 0 20px; }
  .open.new .frm2 { padding-top: 18px; }
  .frm2 .lead { margin: 0; font: 600 14px/1.4 var(--sans); color: var(--ink); }
  .frm2 .note { margin: 6px 0 0; max-width: 400px; }
  .frm2 .note + .note { margin-top: 2px; }
  .frm2 .fields { margin: 16px 0 16px; gap: 36px; align-items: flex-start; }
  .frm2 .fld { width: 100%; } .frm2 .fields .fld { width: 232px; } .frm2 .fields .seg { width: auto; }
  .frm2 .you { display: flex; flex-direction: column; gap: 16px; }
  .frm2.tall .you { padding-top: 36px; }
  .frm2 .you .do { margin-top: auto; padding-top: 8px; justify-content: flex-end; }
"""


def pk_row(nm, fx):
    return (f'<div class="pk"><span><span class="nm">{nm}</span><span class="fx">{fx}</span></span>'
            f'<span>{verbs("rename", "remove")}</span></div>')


def pk_sheet(rows, app='on', add=True, tail=''):
    """The Passkeys sheet: the rows as a list, `+ add passkey` or the open add form, and the foot as a band."""
    add_html = f'<div class="addrow">{lk("+ add passkey", True)}</div>' if add else ''
    return (f'<div class="pkl">{rows}</div>{add_html}{tail}'
            f'<div class="sfoot"><span>Authenticator app: <b>{app}</b></span>{lk("new recovery codes…")}</div>')


def opened(row, form, new=False):
    return f'<div class="open{" new" if new else ""}">{row}<div class="frm">{form}</div></div>'


def pw_only(lead, confirm):
    return (f'<p class="lead">{lead}</p>' if lead else '') + fld('Password', cls='foc') + do(confirm)


def scene28(sid):
    this, phone = PASSKEYS
    if sid == 'auth-start':
        return cage_page() + sheet('Set up authenticator app', pw_only('', 'Continue'))
    if sid == 'auth-off-kept':
        return cage_page() + sheet('Turn off authenticator app', pw_only(AUTH_OFF_LEAD, 'Turn off'))
    if sid == 'codes-start':
        return cage_page() + sheet('New recovery codes', pw_only(CODES_NEW_LEAD, 'Generate new codes'))
    if sid == 'passkey-none':
        return cage_page() + sheet('Passkeys', pk_sheet('<div class="pk"><span class="fx">No passkeys.</span></div>'))
    if sid == 'passkey-add':
        form = fld('Name', 'text', value='work laptop') + fld('Password', cls='foc') + do('Add passkey')
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*this) + pk_row(*phone), add=False, tail=opened('', form, new=True)))
    if sid == 'passkey-add-fresh':
        form = fld('Name', 'text', value='work laptop', cls='foc') + do('Add passkey')
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*this) + pk_row(*phone), add=False, tail=opened('', form, new=True)))
    if sid == 'passkey-rename':
        form = fld('Name', 'text', value='phone', cls='foc') + do('Rename')
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*this) + opened(pk_row(*phone), form)))
    if sid == 'passkey-remove':
        form = fld('Password', cls='foc') + do('Remove passkey')
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*this) + opened(pk_row(*phone), form)))
    if sid == 'passkey-remove-last':
        form = f'<p class="lead">{REMOVE_LAST_LEAD}</p>' + fld('Password', cls='foc') + do('Remove passkey')
        return cage_page() + sheet('Passkeys', pk_sheet(opened(pk_row(*this), form), app='off'))
    raise KeyError(sid)


# ---------------------------------------------------------------- people and keys, on the settings page
def prow(nm, pills, fx, vb):
    return (f'<div class="pr"><span><span class="id"><span class="nm">{nm}</span>{pills}</span><span class="fx">{fx}</span></span>'
            f'<span class="vb">{vb}</span></div>')


def seg(name, label, opts, on):
    o = ''.join(f'<label class="{"on" if x == on else ""}"><input class="sr" type="radio" name="{name}"{" checked" if x == on else ""}>{x}</label>' for x in opts)
    return f'<fieldset class="seg fld"><legend class="lb">{label}</legend><div class="opts">{o}</div></fieldset>'


def form2(lead, notes, confirm, you='', fields=''):
    """Left: what will happen (the heading, any fields about the other person, the notes). Right: you (password, code) and the button."""
    f = f'<div class="fields">{fields}</div>' if fields else ''
    return (f'<div class="frm2{" tall" if fields else ""}"><div><p class="lead">{lead}</p>{f}' + ''.join(note(n) for n in notes) + '</div>'
            f'<div class="you">{you}{do(confirm)}</div></div>')


def settings28(people, armed=None, inline='', keys_armed=False, sheet_html=''):
    out = chrome25(page_on='settings') + '  <div class="main">\n' + SET_HEAD + '  <div class="set">\n'
    out += ('   <section class="sec" aria-label="keep for"><div class="sec-h"><span class="lbl">keep for</span></div><div class="sec-b">'
            + keep_block() + '</div></section>\n')
    out += '   <section class="sec" aria-label="people"><div class="sec-h"><span class="lbl">people</span></div><div class="sec-b">'
    for p in people:
        row = prow(*p)
        out += f'<div class="open">{row}{inline}</div>' if armed == p[0] else row
    if armed == '+':
        out += f'<div class="open new">{inline}</div>'
    else:
        out += f'<div class="addrow">{lk("+ add person", True)}</div>'
    out += '</div></section>\n   <section class="sec" aria-label="keys"><div class="sec-h"><span class="lbl">keys</span></div><div class="sec-b">'
    gr = prow('grafana', tg('read-only'), GRAFANA_FACT, lk('revoke'))
    tl = prow('the-laptop', tg('read-only'), 'created just now · never used · expires 12 Sep 2026', lk('revoke'))
    out += (f'<div class="open">{gr}{inline}</div>' if keys_armed else gr) + tl
    out += f'<div class="addrow">{lk("+ new key", True)}</div></div></section>\n  </div>\n  </div>\n' + sheet_html
    return out


P3 = [AVERY, INES, BO]


def letin28(admin):
    about = fld('Name', 'text', value='marit') + seg('role', 'Role', ['can only look', 'admin'], 'admin' if admin else 'can only look')
    you = fld('Your password', cls='foc') + (fld('Authenticator code', 'text', ph='123456', cls='m') if admin else '')
    notes = (LETIN_NOTE2, ADMIN_NOTE) if admin else (LETIN_NOTE2,)
    return form2('Add person', notes, 'add marit as admin' if admin else 'add person', you=you, fields=about)


def code_sheet():
    inner = ('<div class="codebox"><span class="onecode">EXAM-PLE0-CODE-0001</span><button class="ghost">Copy</button></div>'
             '<p class="lead">marit signs in with it. Works once, within 24 hours.</p>'
             + note('Not shown again. If it is lost, reset their password.')
             + '<div class="do"><button class="go">Done</button></div>')
    return sheet('One-time code for marit', inner)


def scene28b(sid):
    pw = fld('Your password', cls='foc')
    if sid == 'let-in':
        return settings28(P3, '+', letin28(False))
    if sid == 'let-in-admin':
        return settings28(P3, '+', letin28(True))
    if sid == 'let-in-code':
        return settings28(P3 + [MARIT_NEW], sheet_html=code_sheet())
    if sid == 'reset-start':
        return settings28(P3, 'ines', form2("Reset ines's password", ('ines is signed out everywhere. You get a one-time code to give them.',),
                                            'reset password', you=pw))
    if sid == 'clear-steps':
        return settings28(P3, 'ines', form2("Clear ines's second steps",
                                            ('Removes their authenticator app, passkeys and recovery codes. They add a new second step at next sign-in.',),
                                            'clear second steps', you=pw))
    if sid == 'make-admin-passkey':
        return settings28(P3, 'ines', form2('Make ines an admin', (ADMIN_NOTE,), 'make admin', you=pw))
    if sid == 'demote':
        av = (AVERY[0], AVERY[1], AVERY[2], SEQ)
        return settings28([av, MARIT_ADMIN, INES, BO], 'marit', form2("Revoke marit's admin role",
                          ('marit can only look after this, and is signed out everywhere.',), 'revoke admin'))
    if sid == 'revoke':
        return settings28(P3, keys_armed=True, inline=form2('Revoke grafana', ('Anything using this key loses access. This cannot be undone.',), 'revoke key'))
    raise KeyError(sid)


# ---------------------------------------------------------------- index.html: one state at a time (owner 124a)
# (id, name in the switcher, what to check). This round the checks are about the look; the words are round 26's.
STATES = [
    ('Your second steps', [
        ('auth-start', 'Set up authenticator app', 'the sheet as an object: the title, the field and the button share its left and right edges, and it hangs from a fixed line instead of floating in the middle. Signed in with your password less than five minutes ago, this sheet is skipped.'),
        ('auth-off-kept', 'Turn off authenticator app', 'the warning sits under the title as part of the heading, in full white, with the field a clear step below it.'),
        ('codes-start', 'New recovery codes', 'the button: still the outlined pill, now with a light fill so it is the first thing found.'),
        ('passkey-none', 'No passkeys', 'the empty sheet does not look broken: one quiet line, the add link, and the foot as a darker band across the bottom edge.'),
        ('passkey-add', 'Add a passkey', 'the add form as one inset panel with the amber mark on its edge, under the two rows; the title has not moved from the last state.'),
        ('passkey-add-fresh', 'Add a passkey, just signed in', 'new state (gauntlet v0.4.8): signed in with your password less than five minutes ago, so the panel asks for the name only. Does it still look whole with one field?'),
        ('passkey-rename', 'Rename a passkey', 'the row and its form are one panel: the row you clicked is still there, the field opens under it, the other row stays quiet.'),
        ('passkey-remove', 'Remove a passkey', 'the same panel with a password field: rename and remove look like one family.'),
        ('passkey-remove-last', 'Remove the last passkey', 'the warning inside the panel: readable at this width, three lines, not crowding the field.'),
    ]),
    ('People and keys', [
        ('let-in', 'Add person', 'the page: section names in the left margin, rows in one narrower column; each person is a name line with the facts under it. The form: them at the left, your password and the button at the right.'),
        ('let-in-admin', 'Add an admin', 'the role switch (was two words and a bar) and the code field under your password: the right side is always "you", the button at its foot.'),
        ('let-in-code', 'One-time code', 'the code set in its own dark well with Copy inside it, and the sheet over the new settings page.'),
        ('reset-start', 'Reset password', 'the row lifts into a panel, like a canary\'s tile: what happens at the left, your password and the button at the right, under the verb you clicked.'),
        ('clear-steps', 'Clear second steps', 'a two-line note: it wraps at a readable width and stays level with the field beside it.'),
        ('make-admin-passkey', 'Make admin', 'the same panel with a one-line note; compare its height with the last two states.'),
        ('demote', 'Revoke admin', 'a panel with no field: heading and note at the left, the button alone at the right. Four people fit above the fold.'),
        ('revoke', 'Revoke key', 'keys use the same row and the same panel as people.'),
    ]),
]
ORDER = [i for _, g in STATES for i, _, _ in g]
BUILD = {sid: scene28 for sid, _, _ in SCENES26} | {sid: scene28b for sid, _, _ in SCENES26B} | {'passkey-add-fresh': scene28}
ARIA = {sid: (aria, tag) for sid, aria, tag in SCENES26 + SCENES26B} | {
    'passkey-add-fresh': ('passkeys: add, within five minutes of a password sign-in', 'PASSKEYS · ADD, JUST SIGNED IN')}
if [i for i in ORDER if i != 'passkey-add-fresh'] != [i for i, _, _ in SCENES26 + SCENES26B]:
    raise SystemExit('states out of step with round 26')

SWITCH_CSS = """
  /* the switcher (owner 124a): furniture around the live scenes, not part of the design */
  body { padding-top: 0; }
  .x-sw { position: sticky; top: 0; z-index: 100; background: var(--raised); border-bottom: 1px solid var(--hair-2); padding: 10px 16px 8px; font: 13px/1.4 var(--sans); }
  .x-sw .x-ttl { color: var(--ink-2); margin: 0 0 6px; } .x-sw .x-ttl b { color: var(--ink); }
  .x-sw .x-row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 4px; }
  .x-sw .x-gl { color: var(--ink-3); font: 11px var(--mono); letter-spacing: .08em; text-transform: uppercase; width: 130px; flex: none; }
  .x-sw button { font: 13px var(--sans); color: var(--ink-2); background: transparent; border: 1px solid var(--hair-2); border-radius: 14px; padding: 3px 11px; cursor: pointer; white-space: nowrap; }
  .x-sw button:hover { color: var(--ink); } .x-sw button.on { color: var(--void); background: var(--accent); border-color: var(--accent); }
  .x-wrap { display: flex; align-items: flex-start; }
  .x-view { flex: 1; min-width: 0; overflow: hidden; }
  .x-stage { width: 1600px; transform-origin: 0 0; }
  .x-stage .scene { display: none; margin: 0; border-bottom: 0; } .x-stage .scene.cur { display: block; }
  .x-stage .tag { display: none; }
  /* the fold mark keeps to the margin right of the column, so it never rules through a row */
  .x-stage .fold { left: 1110px; }
  .x-chk { flex: none; width: 270px; position: sticky; top: 112px; padding: 18px 20px; margin: 16px 16px 0 0; border: 1px solid var(--hair-2); border-radius: 8px; background: var(--raised); font: 14px/1.5 var(--sans); }
  .x-chk h2 { margin: 0 0 8px; font: 600 11px var(--mono); letter-spacing: .08em; text-transform: uppercase; color: var(--accent); }
  .x-chk p { margin: 0; color: var(--ink); } .x-chk .x-n { margin-top: 12px; color: var(--ink-3); font: 11px var(--mono); }
"""
SWITCH_JS = """
(function () {
  var ids = [].map.call(document.querySelectorAll('.x-sw button'), function (b) { return b.dataset.id; });
  var stage = document.querySelector('.x-stage'), view = document.querySelector('.x-view');
  function fit() {
    var cur = stage.querySelector('.scene.cur'); if (!cur) return;
    document.querySelector('.x-chk').style.top = (document.querySelector('.x-sw').offsetHeight + 12) + 'px';
    var k = Math.min(1, view.clientWidth / 1600);
    stage.style.transform = 'scale(' + k + ')';
    view.style.height = (cur.offsetHeight * k) + 'px';
  }
  function show(id, push) {
    if (ids.indexOf(id) < 0) id = ids[0];
    [].forEach.call(document.querySelectorAll('.scene'), function (s) { s.classList.toggle('cur', s.id === id); });
    [].forEach.call(document.querySelectorAll('.x-sw button'), function (b) { b.classList.toggle('on', b.dataset.id === id); });
    [].forEach.call(document.querySelectorAll('.x-chk [data-for]'), function (e) { e.hidden = e.dataset.for !== id; });
    document.querySelector('.x-chk .x-n').textContent = (ids.indexOf(id) + 1) + ' of ' + ids.length;
    if (push) history.replaceState(null, '', '#' + id);
    fit();
  }
  document.querySelector('.x-sw').addEventListener('click', function (e) { if (e.target.dataset.id) show(e.target.dataset.id, true); });
  document.addEventListener('keydown', function (e) {
    var i = ids.indexOf(location.hash.slice(1)); if (i < 0) i = 0;
    if (e.key === 'ArrowRight' || e.key === 'ArrowDown') { show(ids[Math.min(i + 1, ids.length - 1)], true); e.preventDefault(); }
    if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') { show(ids[Math.max(i - 1, 0)], true); e.preventDefault(); }
  });
  window.addEventListener('resize', fit); window.addEventListener('hashchange', function () { show(location.hash.slice(1)); });
  show(location.hash.slice(1));
})();
"""


def words(scene_html):
    """Every word a scene shows, as a bag: text between tags, plus what the fields hold. Separators (· |) are not words."""
    held = re.findall(r'(?:value|placeholder)="([^"]*)"', scene_html)
    text = re.sub(r'<svg.*?</svg>', ' ', scene_html, flags=re.S)
    text = re.sub(r'<[^>]+>', ' ', text) + ' ' + ' '.join(held)
    return collections.Counter(w for w in re.split(r'[\s·|]+', text) if w)


def check_words(scenes):
    """Round 26's words, exactly: each of its 16 scenes shows the same bag of words here."""
    old = open(os.path.join(HERE, '..', 'round-26', 'direction-ax-the-states-left-out.html')).read()
    for sid, _, _ in SCENES26 + SCENES26B:
        was = words('<' + old.split(f'<section class="scene flow" id="{sid}"')[1].split('<section class="scene flow"')[0].split('<script')[0].split('</body>')[0])
        now = words(scenes[sid])
        if was != now:
            raise SystemExit(f'{sid}: words differ from round 26: lost {was - now}, added {now - was}')
    # the new state shows nothing passkey-add does not
    if words(scene28('passkey-add-fresh')) - words(scene28('passkey-add')):
        raise SystemExit('passkey-add-fresh shows a word passkey-add does not')


def switcher():
    scenes = {sid: scene25(sid, ARIA[sid][0], BUILD[sid](sid), ARIA[sid][1]) for sid in ORDER}
    check_words(scenes)
    sw = ('<div class="x-sw"><p class="x-ttl"><b>Birdcage · design round 28</b> · the account screens\' look · same words as round 26 · '
          'one state at a time · arrow keys also flip</p>\n')
    chk = ''
    for head, items in STATES:
        sw += f'<div class="x-row"><span class="x-gl">{head}</span>' + ''.join(f'<button type="button" data-id="{i}">{n}</button>' for i, n, _ in items) + '</div>\n'
        chk += ''.join(f'<div data-for="{i}" hidden><h2>{n}</h2><p>Check: {c}</p></div>\n' for i, n, c in items)
    sw += '</div>\n'
    head = page('Birdcage · design round 28', []).split('<body>')[0].replace(f'<style>{CSS}</style>', f'<style>{CSS28}{SWITCH_CSS}</style>')
    return (head + '<body>\n' + sw + '<div class="x-wrap"><div class="x-view"><div class="x-stage">\n' + '\n'.join(scenes[s] for s in ORDER) + '\n</div></div>\n'
            '<aside class="x-chk" aria-live="polite">\n' + chk + '<p class="x-n"></p></aside></div>\n<script>' + SWITCH_JS + '</script>\n</body>\n</html>\n')


open(os.path.join(HERE, 'index.html'), 'w').write(switcher())
print('ok')
