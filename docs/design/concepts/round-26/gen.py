#!/usr/bin/env python3
"""Round 26: the second-step states round 25 left out (#276). Direction AX only, more scenes.
Round 25's generator is executed without its file-writing part (everything from its
`for letter, name, fname, fn, _ in DIRS` loop on is left out), as round 25 does with round 19's,
so the chrome, the cage page, the sheet and every style are the same code.
Generates direction-ax-the-states-left-out.html and index.html.
Run here: python3 gen.py"""
import os

HERE = os.path.dirname(os.path.abspath(__file__))
R25_PATH = os.path.join(HERE, '..', 'round-25', 'gen.py')
R25 = {'__file__': R25_PATH}
exec(open(R25_PATH).read().split('for letter, name, fname, fn, _ in DIRS')[0], R25)  # noqa: S102 -- runs a tracked sibling file at a fixed path, no external input; importing it would re-run its file-writing loop
for _n in ('CSS25', 'cage_page', 'sheet', 'fld', 'do', 'note', 'lk', 'verbs', 'scene25', 'page', 'CSS', 'chrome25', 'keep_block', 'prow', 'tg', 'seg'):
    globals()[_n] = R25[_n]

# Round 26's only added style: the inline form inside a sheet, round 25's inline-row look (.inl) at the sheet's width.
# Existing tokens only; the amber mark is round 25's .arm.
CSS26 = CSS25 + """
  /* round 26: an inline row inside a sheet; .arm draws the amber mark 14 px left of the row, inside the sheet's 30 px padding */
  .sheet .inl-s { padding: 14px 0 4px; border-bottom: 1px solid var(--hair); }
  .sheet .inl-s.last { border-bottom: 0; }
  .sheet .arm > .pk { border-bottom: 0; }
  .sheet .arm > .pk + .inl-s { padding-top: 4px; }
  .sheet .arm::before { top: 8px; bottom: 8px; }
  .sheet .inl-s .fld { width: 300px; }
  .sheet .inl-s .do { margin-top: 16px; margin-bottom: 14px; }
  .sheet .inl-s .lead { margin: 0 0 14px; }
  .sheet .inl-s .note { margin: 0; }
  .sheet .pk.arm::before { top: 8px; bottom: 8px; }
"""

# Wording pass (2026-12-01, after verdict 119): every string a scene shows is set here, round 25's included.
# Round 25's keep-for words are replaced in its namespace, where keep_block reads them.
R25['KEEP'] = [('alerts', 'Alerts are kept for', 180, 'Protected alerts stay until you remove them.', True),
               ('mail', 'Sent mail is kept for', 30, 'Set by <code>BIRDCAGE_MAIL_KEEP_DAYS</code> on the host.', False),
               ('history', 'History is kept for', 365, 'State periods, self-test runs, revoked keys and tokens, enrolments, expired certificates.', True)]
R25['KEEP_FOOT'] = 'Clean-up runs hourly.'
PASSKEYS = [('this laptop', 'added 3 Sep · last used 2 days ago'), ('phone', 'added 9 Sep · never used')]
AUTH_OFF_LEAD = 'Sign-in will still ask for a passkey.'
CODES_NEW_LEAD = 'Your old codes stop working.'
REMOVE_LAST_LEAD = 'This is your only second step. Removing it signs you out, and you add a new one at your next sign-in.'
ADMIN_NOTE = 'Admins can change settings, people and keys.'
GRAFANA_FACT = 'created 9 Sep · last used 2 h ago · expires 9 Sep 2026'
SET_HEAD = ('  <div class="grp"><b>admins only</b></div>\n'
            '  <div class="hero">Settings</div>\n')
PEOPLE = {
    'avery': ('avery', tg('admin', True), 'you · signed in just now', '<span class="said">the only admin</span>'),
    'ines': ('ines', tg('can only look') + tg('authenticator app'), 'signed in 3 h ago', verbs('make admin', 'reset password', 'clear second steps', 'remove')),
    'bo': ('bo', tg('can only look'), 'never signed in', verbs('make admin', 'reset password', 'remove')),
}


def pk_row(nm, fx, armed=False):
    return (f'<div class="pk{" arm" if armed else ""}"><span><span class="nm">{nm}</span><span class="fx">{fx}</span></span>'
            f'<span>{verbs("rename", "remove")}</span></div>')


def pk_sheet(rows, mid_for=None, inline='', app='on', add=True):
    """Round 25 scene 3's Passkeys sheet. `rows` is the HTML of the rows; `inline` replaces `+ add a passkey` when given."""
    add_html = inline if inline else (f'<div class="addrow">{lk("+ add passkey", True)}</div>' if add else '')
    return (f'{rows}{add_html}'
            f'<div class="sfoot"><span>Authenticator app: <b>{app}</b></span>{lk("new recovery codes…")}</div>')


def pw_only(lead, confirm):
    return (f'<p class="lead">{lead}</p>' if lead else '') + fld('Password', cls='foc') + do(confirm)


def both_rows(arm_phone=False):
    return pk_row(*PASSKEYS[0]) + pk_row(*PASSKEYS[1], armed=arm_phone)


def scene26(sid):
    if sid == 'auth-start':
        return cage_page() + sheet('Set up authenticator app', pw_only('', 'Continue'))
    if sid == 'auth-off-kept':
        return cage_page() + sheet('Turn off authenticator app', pw_only(AUTH_OFF_LEAD, 'Turn off'))
    if sid == 'codes-start':
        return cage_page() + sheet('New recovery codes', pw_only(CODES_NEW_LEAD, 'Generate new codes'))
    if sid == 'passkey-none':
        return cage_page() + sheet('Passkeys', pk_sheet('<div class="pk"><span class="fx">No passkeys.</span></div>'))
    if sid == 'passkey-add':
        form = ('<div class="inl-s arm last">' + fld('Name', 'text', value='work laptop') + fld('Password', cls='foc')
                + do('Add passkey') + '</div>')
        return cage_page() + sheet('Passkeys', pk_sheet(both_rows(), inline=form))
    if sid == 'passkey-rename':
        form = '<div class="inl-s">' + fld('Name', 'text', value='phone', cls='foc') + do('Rename') + '</div>'
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*PASSKEYS[0]) + '<div class="arm">' + pk_row(*PASSKEYS[1]) + form + '</div>'))
    if sid == 'passkey-remove':
        form = ('<div class="inl-s">' + fld('Password', cls='foc') + do('Remove passkey') + '</div>')
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*PASSKEYS[0]) + '<div class="arm">' + pk_row(*PASSKEYS[1]) + form + '</div>'))
    if sid == 'passkey-remove-last':
        form = ('<div class="inl-s">' + f'<p class="lead">{REMOVE_LAST_LEAD}</p>' + fld('Password', cls='foc') + do('Remove passkey') + '</div>')
        return cage_page() + sheet('Passkeys', pk_sheet('<div class="arm">' + pk_row(*PASSKEYS[0]) + form + '</div>', app='off'))
    raise KeyError(sid)


# (id, plain name, tag). Part 2 scenes are added to the end of this list.
SCENES26 = [
    ('auth-start', 'authenticator app: password before setup', 'AUTHENTICATOR APP · PASSWORD FIRST'),
    ('auth-off-kept', 'authenticator app: turn off, a passkey remains', 'AUTHENTICATOR APP · TURN OFF, PASSKEY REMAINS'),
    ('codes-start', 'new recovery codes: password first', 'RECOVERY CODES · PASSWORD FIRST'),
    ('passkey-none', 'passkeys: none', 'PASSKEYS · NONE'),
    ('passkey-add', 'passkeys: add', 'PASSKEYS · ADD'),
    ('passkey-rename', 'passkeys: rename', 'PASSKEYS · RENAME'),
    ('passkey-remove', 'passkeys: remove', 'PASSKEYS · REMOVE'),
    ('passkey-remove-last', 'passkeys: remove the only second step', 'PASSKEYS · REMOVE THE ONLY SECOND STEP'),
]


# ---------------------------------------------------------------- Part 2: people and keys, on round 25's settings page
SEQ = '<span class="said">your account is in the menu, top right</span>'
MARIT_NEW = ('marit', tg('can only look'), 'never signed in', verbs('make admin', 'reset password', 'remove'))
MARIT_ADMIN = ('marit', tg('admin', True) + tg('authenticator app'), 'signed in yesterday',
               verbs('revoke admin', 'reset password', 'clear second steps', 'remove'))


def pform(lead, field='', notes=(), confirm=''):
    f = f'<div class="fields">{field}</div>' if field else ''
    return f'<p class="lead">{lead}</p>{f}' + ''.join(note(n) for n in notes) + do(confirm)


def settings26(people, armed=None, inline='', addrow=True, keys_armed=None, sheet_html=''):
    """Round 25's settings page (ax_settings) with a people list given by the scene.
    `armed` names the person whose row and form carry the amber mark; `armed == '+'` marks the let-in form alone."""
    out = chrome25(page_on='settings') + '  <div class="main">\n' + SET_HEAD + '  <div class="set">\n'
    out += ('   <section class="sec" aria-label="keep for"><div class="sec-h"><span class="lbl">keep for</span></div>' + keep_block() + '</section>\n')
    out += ('   <section class="sec" aria-label="people"><div class="sec-h"><span class="lbl">people</span></div>')
    for p in people:
        row = prow(*p)
        if armed == p[0]:
            out += f'<div class="arm">{row}<div class="inl">{inline}</div></div>'
        else:
            out += row
    if armed == '+':
        out += f'<div class="arm"><div class="inl" style="padding-top:16px">{inline}</div></div>'
    else:
        out += f'<div class="addrow">{lk("+ add person", True)}</div>'
    out += ('</section>\n   <section class="sec" aria-label="keys"><div class="sec-h"><span class="lbl">keys</span></div>')
    gr = prow('grafana', tg('read-only'), GRAFANA_FACT, lk('revoke'))
    tl = prow('the-laptop', tg('read-only'), 'created just now · never used · expires 12 Sep 2026', lk('revoke'))
    if keys_armed:
        out += f'<div class="arm">{gr}<div class="inl">{inline}</div></div>' + tl
    else:
        out += gr + tl
    out += f'<div class="addrow">{lk("+ new key", True)}</div></section>\n  </div>\n  </div>\n' + sheet_html
    return out


AVERY, INES, BO = PEOPLE['avery'], PEOPLE['ines'], PEOPLE['bo']
P3 = [AVERY, INES, BO]
LETIN_NOTE2 = 'You get a one-time code to give them.'


def letin26(admin):
    role = seg('role', 'Role', ['can only look', 'admin'], 'admin' if admin else 'can only look')
    fields = fld('Name', 'text', value='marit') + role + fld('Your password', cls='' if admin else 'foc') + (fld('Authenticator code', 'text', ph='123456', cls='m foc') if admin else '')
    if admin:
        fields = fields.replace('type="password" class=""', 'type="password" class="foc"', 1).replace('placeholder="123456" class="m foc"', 'placeholder="123456" class="m"')
    notes = (LETIN_NOTE2, ADMIN_NOTE) if admin else (LETIN_NOTE2,)
    return pform('Add person', fields, notes, 'add marit as admin' if admin else 'add person')


def code_sheet():
    inner = ('<div class="do start" style="margin-top:0"><span class="onecode">EXAM-PLE0-CODE-0001</span><button class="ghost">Copy</button></div>'
             '<p class="lead" style="margin:14px 0 0">marit signs in with it. Works once, within 24 hours.</p>'
             + note('Not shown again. If it is lost, reset their password.')
             + '<div class="do"><button class="go">Done</button></div>')
    return sheet('One-time code for marit', inner)


def scene26b(sid):
    pw = fld('Your password', cls='foc')
    if sid == 'let-in':
        return settings26(P3, '+', letin26(False))
    if sid == 'let-in-admin':
        return settings26(P3, '+', letin26(True))
    if sid == 'let-in-code':
        return settings26(P3 + [MARIT_NEW], sheet_html=code_sheet())
    if sid == 'reset-start':
        return settings26(P3, 'ines', pform("Reset ines's password", pw,
                          ('ines is signed out everywhere. You get a one-time code to give them.',), 'reset password'))
    if sid == 'clear-steps':
        return settings26(P3, 'ines', pform("Clear ines's second steps", pw,
                          ('Removes their authenticator app, passkeys and recovery codes. They add a new second step at next sign-in.',),
                          'clear second steps'))
    if sid == 'make-admin-passkey':
        return settings26(P3, 'ines', pform('Make ines an admin', pw, (ADMIN_NOTE,), 'make admin'))
    if sid == 'demote':
        av = (AVERY[0], AVERY[1], AVERY[2], SEQ)
        return settings26([av, MARIT_ADMIN, INES, BO], 'marit', pform("Revoke marit's admin role", '',
                          ('marit can only look after this, and is signed out everywhere.',), 'revoke admin'))
    if sid == 'revoke':
        return settings26(P3, keys_armed=True, inline=pform('Revoke grafana', '',
                          ('Anything using this key loses access. This cannot be undone.',), 'revoke key'))
    raise KeyError(sid)


SCENES26B = [
    ('let-in', 'people: add person (replaces round 25 scene 10)', 'PEOPLE · ADD PERSON (REPLACES ROUND 25 SCENE 10)'),
    ('let-in-admin', 'people: add an admin', 'PEOPLE · ADD AN ADMIN'),
    ('let-in-code', 'people: one-time code for a new person', 'PEOPLE · ONE-TIME CODE FOR A NEW PERSON'),
    ('reset-start', 'people: reset password', 'PEOPLE · RESET PASSWORD'),
    ('clear-steps', 'people: clear second steps', 'PEOPLE · CLEAR SECOND STEPS'),
    ('make-admin-passkey', 'people: make admin, your second step is a passkey', 'PEOPLE · MAKE ADMIN, YOUR SECOND STEP IS A PASSKEY'),
    ('demote', 'people: two admins, revoke admin', 'PEOPLE · TWO ADMINS, REVOKE ADMIN'),
    ('revoke', 'keys: revoke', 'KEYS · REVOKE'),
]

FNAME = 'direction-ax-the-states-left-out.html'
html = page('Birdcage · round 26 · AX · the states left out',
            [scene25(sid, aria, scene26(sid), tag) for sid, aria, tag in SCENES26] + [scene25(sid, aria, scene26b(sid), tag) for sid, aria, tag in SCENES26B]).replace(f'<style>{CSS}</style>', f'<style>{CSS26}</style>')
open(os.path.join(HERE, FNAME), 'w').write(html)


def idx():
    css = """
  body { margin: 0; padding: 40px; background: #06080e; color: #e9eefb; font: 15px/1.5 system-ui, sans-serif; }
  h1 { font-size: 20px; margin: 0 0 6px; } h1 span { color: #9db8e8; }
  p { color: #97a4c4; max-width: 80ch; }
  figure { margin: 44px 0 0; } h2 { font: 600 13px ui-monospace, monospace; color: #9db8e8; margin: 0 0 2px; }
  figcaption { color: #97a4c4; font-size: 14px; margin-bottom: 8px; } figcaption a { color: #97a4c4; margin-left: 10px; text-decoration: none; }
  img { display: block; width: 1600px; max-width: none; height: auto; border: 1px solid rgba(160,185,230,.26); }
"""
    out = (f'<!doctype html>\n<html lang="en">\n<head>\n<meta charset="utf-8">\n<title>Birdcage · design round 26</title>\n<style>{css}</style>\n</head>\n<body>\n'
           '<h1>Birdcage <span>· design round 26 · states round 25 left out (#276)</span></h1>\n'
           '<p>Menu and sheets (AX), 16 more scenes. Wording rewritten 1 Dec after verdict 119. Shots are full size, 1600 px wide.</p>\n')
    for head, scs in (('Your second steps', SCENES26), ('People and keys', SCENES26B)):
      out += f'<h1 style="margin-top:56px">{head}</h1>\n'
      for sid, aria, tag in scs:
        out += (f'<figure id="{sid}"><h2>{tag}</h2><figcaption>{aria}<a href="{FNAME}#{sid}">open live ▸</a></figcaption>'
                f'<img loading="lazy" src="shots/{sid}.png" alt="{aria}"></figure>\n')
    return out + '</body>\n</html>\n'


open(os.path.join(HERE, 'index.html'), 'w').write(idx())
print('ok')
