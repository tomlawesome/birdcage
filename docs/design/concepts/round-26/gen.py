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
for _n in ('CSS25', 'cage_page', 'sheet', 'fld', 'do', 'note', 'lk', 'verbs', 'PASSKEYS', 'scene25', 'page', 'CSS', 'chrome25', 'SET_HEAD_AX', 'keep_block', 'prow', 'PEOPLE', 'tg', 'seg', 'ADMIN_NOTE', 'GRAFANA_FACT'):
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

AUTH_LEAD = 'A six-digit code from an app on your phone, asked for at sign-in after your password.'
AUTH_OFF_LEAD = 'This removes the authenticator app from sign-in. Your passkeys will still be asked for.'
CODES_NEW_LEAD = 'This makes ten new codes. The old ones stop working at once.'
PK_LEAD = 'A fingerprint, face or device PIN, asked for at sign-in after your password.'
REMOVE_LEAD = 'This passkey will stop signing you in.'
REMOVE_LAST_LEAD = ('This is the only second step this account has: removing it signs you out now, '
                    'and you\'ll set one up again the next time you sign in.')


def pk_row(nm, fx, armed=False):
    return (f'<div class="pk{" arm" if armed else ""}"><span><span class="nm">{nm}</span><span class="fx">{fx}</span></span>'
            f'<span>{verbs("rename", "remove")}</span></div>')


def pk_sheet(rows, mid_for=None, inline='', app='on', add=True):
    """Round 25 scene 3's Passkeys sheet. `rows` is the HTML of the rows; `inline` replaces `+ add a passkey` when given."""
    add_html = inline if inline else (f'<div class="addrow">{lk("+ add a passkey", True)}</div>' if add else '')
    return (f'<p class="lead" style="color:var(--ink-2)">{PK_LEAD}</p>{rows}{add_html}'
            f'<div class="sfoot"><span>Authenticator app: <b>{app}</b></span>{lk("new recovery codes…")}</div>')


def pw_only(lead, confirm):
    return f'<p class="lead">{lead}</p>' + fld('Your password', cls='foc') + do(confirm)


def both_rows(arm_phone=False):
    return pk_row(*PASSKEYS[0]) + pk_row(*PASSKEYS[1], armed=arm_phone)


def scene26(sid):
    if sid == 'auth-start':
        return cage_page() + sheet('Authenticator app', pw_only(AUTH_LEAD, 'Continue'))
    if sid == 'auth-off-kept':
        return cage_page() + sheet('Turn off the authenticator app', pw_only(AUTH_OFF_LEAD, 'Turn off authenticator app'))
    if sid == 'codes-start':
        return cage_page() + sheet('New recovery codes', pw_only(CODES_NEW_LEAD, 'Make new codes'))
    if sid == 'passkey-none':
        return cage_page() + sheet('Passkeys', pk_sheet('<div class="pk"><span class="fx">None yet.</span></div>'))
    if sid == 'passkey-add':
        form = ('<div class="inl-s arm last">' + fld('Name', 'text', value='work laptop') + fld('Your password', cls='foc')
                + note('Your browser will ask for the passkey next.') + do('Add passkey') + '</div>')
        return cage_page() + sheet('Passkeys', pk_sheet(both_rows(), inline=form))
    if sid == 'passkey-rename':
        form = '<div class="inl-s">' + fld('Name', 'text', value='phone', cls='foc') + do('Rename') + '</div>'
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*PASSKEYS[0]) + '<div class="arm">' + pk_row(*PASSKEYS[1]) + form + '</div>'))
    if sid == 'passkey-remove':
        form = ('<div class="inl-s">' + f'<p class="lead">{REMOVE_LEAD}</p>' + fld('Your password', cls='foc') + do('Remove passkey') + '</div>')
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*PASSKEYS[0]) + '<div class="arm">' + pk_row(*PASSKEYS[1]) + form + '</div>'))
    if sid == 'passkey-remove-last':
        form = ('<div class="inl-s">' + f'<p class="lead">{REMOVE_LAST_LEAD}</p>' + fld('Your password', cls='foc') + do('Remove passkey') + '</div>')
        return cage_page() + sheet('Passkeys', pk_sheet('<div class="arm">' + pk_row(*PASSKEYS[0]) + form + '</div>', app='off'))
    raise KeyError(sid)


# (id, plain name, tag). Part 2 scenes are added to the end of this list.
SCENES26 = [
    ('auth-start', 'turning on the authenticator app: your password first', 'AUTHENTICATOR APP · YOUR PASSWORD FIRST'),
    ('auth-off-kept', 'turning off the authenticator app while a passkey remains', 'AUTHENTICATOR APP · TURNING IT OFF, A PASSKEY REMAINS'),
    ('codes-start', 'new recovery codes: your password first', 'NEW RECOVERY CODES · YOUR PASSWORD FIRST'),
    ('passkey-none', 'the Passkeys sheet for an account with none', 'PASSKEYS · NONE YET'),
    ('passkey-add', 'adding a passkey, the inline form open', 'PASSKEYS · ADDING ONE'),
    ('passkey-rename', 'renaming the phone passkey', 'PASSKEYS · RENAMING ONE'),
    ('passkey-remove', 'removing the phone passkey', 'PASSKEYS · REMOVING ONE'),
    ('passkey-remove-last', 'removing the only second step', 'PASSKEYS · REMOVING THE ONLY SECOND STEP'),
]


# ---------------------------------------------------------------- Part 2: people and keys, on round 25's settings page
SEQ = '<span class="said">your own account is under your name, top right</span>'
MARIT_NEW = ('marit', tg('can only look'), 'never signed in — yet', verbs('make admin', 'reset password', 'remove'))
MARIT_ADMIN = ('marit', tg('admin', True) + tg('authenticator app'), 'signed in yesterday',
               verbs('stop being admin', 'reset password', 'clear second steps', 'remove'))


def pform(lead, field='', notes=(), confirm=''):
    f = f'<div class="fields">{field}</div>' if field else ''
    return f'<p class="lead">{lead}</p>{f}' + ''.join(note(n) for n in notes) + do(confirm)


def settings26(people, armed=None, inline='', addrow=True, keys_armed=None, sheet_html=''):
    """Round 25's settings page (ax_settings) with a people list given by the scene.
    `armed` names the person whose row and form carry the amber mark; `armed == '+'` marks the let-in form alone."""
    out = chrome25(page_on='settings') + '  <div class="main">\n' + SET_HEAD_AX + '  <div class="set">\n'
    out += ('   <section class="sec" aria-label="keep for"><div class="sec-h"><span class="lbl">keep for</span>'
            '<span class="hint">how long the cage keeps what it has seen</span></div>' + keep_block() + '</section>\n')
    out += ('   <section class="sec" aria-label="people"><div class="sec-h"><span class="lbl">people</span>'
            '<span class="hint">who may look in, and who may change things</span></div>')
    for p in people:
        row = prow(*p)
        if armed == p[0]:
            out += f'<div class="arm">{row}<div class="inl">{inline}</div></div>'
        else:
            out += row
    if armed == '+':
        out += f'<div class="arm"><div class="inl" style="padding-top:16px">{inline}</div></div>'
    else:
        out += f'<div class="addrow">{lk("+ let someone in", True)}</div>'
    out += ('</section>\n   <section class="sec" aria-label="keys"><div class="sec-h"><span class="lbl">keys</span>'
            '<span class="hint">read-only keys for tools that read the cage; agents get their own at enrolment</span></div>')
    gr = prow('grafana', tg('read-only'), GRAFANA_FACT, lk('revoke'))
    tl = prow('the-laptop', tg('read-only'), 'made just now · never used — yet · expires 12 Sep next year', lk('revoke'))
    if keys_armed:
        out += f'<div class="arm">{gr}<div class="inl">{inline}</div></div>' + tl
    else:
        out += gr + tl
    out += f'<div class="addrow">{lk("+ make a key", True)}</div></section>\n  </div>\n  </div>\n' + sheet_html
    return out


AVERY, INES, BO = PEOPLE['avery'], PEOPLE['ines'], PEOPLE['bo']
P3 = [AVERY, INES, BO]
LETIN_NOTE2 = 'You get a one-time code to give them. They sign in with it, choose their own password, then add a second step.'
ADMIN_CODE = fld('Code from your authenticator app', 'text', ph='123456', cls='m')


def letin26(admin):
    role = seg('role', 'What they may do', ['can only look', 'admin'], 'admin' if admin else 'can only look')
    fields = fld('Their name', 'text', value='marit') + role + fld('Your password', cls='' if admin else 'foc') + (fld('Code from your authenticator app', 'text', ph='123456', cls='m foc') if admin else '')
    if admin:
        fields = fields.replace('type="password" class=""', 'type="password" class="foc"', 1).replace('placeholder="123456" class="m foc"', 'placeholder="123456" class="m"')
    notes = (LETIN_NOTE2, ADMIN_NOTE) if admin else (LETIN_NOTE2,)
    return pform('Let someone in.', fields, notes, 'let them in — marit becomes an admin' if admin else 'let them in')


def code_sheet():
    inner = ('<div class="do start" style="margin-top:0"><span class="onecode">EXAM-PLE0-CODE-0001</span><button class="ghost">Copy code</button></div>'
             '<p class="lead" style="margin:14px 0 0">Give this to them in person or over a call you trust. It stops working in 24 hours or on first use.</p>'
             + note('This is the only time it is shown. They sign in with it, choose their own password, then add a second step. If you lose the code, reset their password.')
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
        return settings26(P3, 'ines', pform("Reset ines's password.", pw,
                          ('Their password stops working now and they are signed out everywhere. You get a one-time code to give them.',), 'confirm — their password stops working'))
    if sid == 'clear-steps':
        return settings26(P3, 'ines', pform("Clear ines's second steps.", pw,
                          ('Their authenticator app, passkeys and recovery codes are removed. They will be asked to add a second step the next time they sign in.',),
                          'confirm — clears their second steps'))
    if sid == 'make-admin-passkey':
        return settings26(P3, 'ines', pform('Make ines an admin.', pw, ('Your browser will ask for your passkey when you confirm.', ADMIN_NOTE), 'confirm — ines becomes an admin'))
    if sid == 'demote':
        av = (AVERY[0], AVERY[1], AVERY[2], SEQ)
        return settings26([av, MARIT_ADMIN, INES, BO], 'marit', pform('Stop marit being an admin.', '',
                          ('They keep their sign-in and can only look. They are signed out everywhere now.',), 'confirm — marit can only look'))
    if sid == 'revoke':
        return settings26(P3, keys_armed=True, inline=pform('Revoke grafana.', '',
                          ('Anything using this key stops reading the cage at once. This cannot be undone.',), 'confirm — the key stops working'))
    raise KeyError(sid)


SCENES26B = [
    ('let-in', 'letting someone in, with a one-time code instead of a first password', 'PEOPLE · LETTING SOMEONE IN (CHANGED FROM ROUND 25)'),
    ('let-in-admin', 'letting an admin in', 'PEOPLE · LETTING AN ADMIN IN'),
    ('let-in-code', 'the one-time code for a new person', 'PEOPLE · THE ONE-TIME CODE FOR A NEW PERSON'),
    ('reset-start', 'resetting a password, your password first', 'PEOPLE · RESETTING A PASSWORD, YOUR PASSWORD FIRST'),
    ('clear-steps', "clearing someone's second steps", "PEOPLE · CLEARING SOMEONE'S SECOND STEPS"),
    ('make-admin-passkey', 'making an admin when your second step is a passkey', 'PEOPLE · MAKING AN ADMIN WHEN YOUR SECOND STEP IS A PASSKEY'),
    ('demote', 'two admins, and stopping one being an admin', 'PEOPLE · TWO ADMINS, AND STOPPING ONE BEING AN ADMIN'),
    ('revoke', 'revoking a key', 'KEYS · REVOKING ONE'),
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
           '<h1>Birdcage <span>· design round 26 · the states round 25 left out (#276)</span></h1>\n'
           '<p>Direction AX, more scenes: the same sheet, field, refusal sentence and amber mark as round 25. Every scene is at drawn size (1600 px wide).</p>\n')
    for head, scs in (('Your second steps', SCENES26), ('People and keys', SCENES26B)):
      out += f'<h1 style="margin-top:56px">{head}</h1>\n'
      for sid, aria, tag in scs:
        out += (f'<figure id="{sid}"><h2>{tag}</h2><figcaption>{aria}<a href="{FNAME}#{sid}">open live ▸</a></figcaption>'
                f'<img loading="lazy" src="shots/{sid}.png" alt="{aria}"></figure>\n')
    return out + '</body>\n</html>\n'


open(os.path.join(HERE, 'index.html'), 'w').write(idx())
print('ok')
