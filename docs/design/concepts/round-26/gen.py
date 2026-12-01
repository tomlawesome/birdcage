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
for _n in ('CSS25', 'cage_page', 'sheet', 'fld', 'do', 'note', 'lk', 'verbs', 'PASSKEYS', 'scene25', 'page', 'CSS'):
    globals()[_n] = R25[_n]

# Round 26's only added style: the inline form inside a sheet, round 25's inline-row look (.inl) at the sheet's width.
# Existing tokens only; the amber mark is round 25's .arm.
CSS26 = CSS25 + """
  /* round 26: an inline row inside a sheet; .arm draws the amber mark 14 px left of the row, inside the sheet's 30 px padding */
  .sheet .inl-s { padding: 14px 0 4px; border-bottom: 1px solid var(--hair); }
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
        form = ('<div class="inl-s arm">' + fld('Name', 'text', value='work laptop') + fld('Your password', cls='foc')
                + note('Your browser will ask for the passkey next.') + do('Add passkey') + '</div>')
        return cage_page() + sheet('Passkeys', pk_sheet(both_rows(), inline=form))
    if sid == 'passkey-rename':
        form = '<div class="inl-s">' + fld('Name', 'text', value='phone', cls='foc') + do('Rename') + '</div>'
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*PASSKEYS[0]) + pk_row(*PASSKEYS[1], armed=True) + form))
    if sid == 'passkey-remove':
        form = ('<div class="inl-s">' + f'<p class="lead">{REMOVE_LEAD}</p>' + fld('Your password', cls='foc') + do('Remove passkey') + '</div>')
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*PASSKEYS[0]) + pk_row(*PASSKEYS[1], armed=True) + form))
    if sid == 'passkey-remove-last':
        form = ('<div class="inl-s">' + f'<p class="lead">{REMOVE_LAST_LEAD}</p>' + fld('Your password', cls='foc') + do('Remove passkey') + '</div>')
        return cage_page() + sheet('Passkeys', pk_sheet(pk_row(*PASSKEYS[0], armed=True) + form, app='off'))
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

FNAME = 'direction-ax-the-states-left-out.html'
html = page('Birdcage · round 26 · AX · the states left out',
            [scene25(sid, aria, scene26(sid), tag) for sid, aria, tag in SCENES26]).replace(f'<style>{CSS}</style>', f'<style>{CSS26}</style>')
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
    for sid, aria, tag in SCENES26:
        out += (f'<figure id="{sid}"><h2>{tag}</h2><figcaption>{aria}<a href="{FNAME}#{sid}">open live ▸</a></figcaption>'
                f'<img loading="lazy" src="shots/{sid}.png" alt="{aria}"></figure>\n')
    return out + '</body>\n</html>\n'


open(os.path.join(HERE, 'index.html'), 'w').write(idx())
print('ok')
