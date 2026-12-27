# Design round 33 — unlock an account, allow a held sign-in (#189)

Date: 2026-12-27. One direction, BD "the row says why, the door says what
next", sixteen states. Not yet seen by the owner; not built.

## The problem

Birdcage reuses mikroview's sign-in screens (#8, answer 8a) and is to hold a
sign-in from a new browser or country, not only flag it (answer 10b). Two
things are missing before it can: on the settings page an admin cannot see
that an account is locked, disabled or held, nor lift it; and the sign-in
page has no words for a held sign-in and no place to type the escape code
that gets a lone admin back in. The sign-in history page is not part of
this round.

## Format (owner 124a)

One file, `index.html`: a switcher on top, one state at a time, a `Check:`
line per state. The switcher bar is mock-up controls, not part of the
design. The address is `#<state>`, with `/1280` or `/phone` added for a
narrower window; left and right arrows step through the states. States
1 to 10 are the settings page, 11 to 16 the sign-in page ("the door").

## The base: the built screens, frozen

`base/` holds the real frontend as built on this branch, frozen to plain
markup by `base/snap.mjs` (vite and playwright from `frontend/`):
`settings.html` (three people: avery the only admin, ines and bo who can
only look), `settings-panel.html` (a verb's panel open, for its markup),
`door.html` and `door-phone.html` (signed out), and `app.css`. `gen.py`
draws this round's parts into those pages with the build's own classes, so
type, colour and spacing are birdcage's, not redrawn. Round 32's base was
not reused: the scoped class names differ between builds.

Regenerate with `node base/snap.mjs` (only when the built screens change),
then `python3 gen.py`.

## What is drawn

On a person's row, while it holds:

- a pill after the others: `locked`, `sign-in disabled` or `sign-in held`
  in amber; `allowed until 22:14` in ink;
- under the row, one sentence per hold saying why and until when, with the
  verb that lifts it at the right end of that sentence: `unlock` or
  `allow next sign-in`. The row's other verbs have not moved;
- the verb opens the same panel as every other verb: what it does on the
  left, `Your password` and the button on the right;
- afterwards one line on the row says what the person does next.

Neither verb is ever on your own row.

On the door:

- a held sign-in gets its own heading and two short paragraphs over the
  usual account and password fields;
- the passkey step that already exists gains a line for someone without
  their passkey;
- both carry one link, `Have an escape code from birdcage’s log?`, to a
  screen of its own with one field.

## The states (`index.html#<id>`)

| # | id | What it shows |
|---|----|---------------|
| 1 | `locked` | bo locked after wrong passwords: pill, sentence, `unlock` |
| 2 | `disabled` | bo's sign-in disabled after 50 failures in a row |
| 3 | `unlock-ask` | the unlock panel, asking for your password |
| 4 | `unlock-wrong` | the same, your password was wrong |
| 5 | `unlocked` | done: pill and sentence gone, one result line |
| 6 | `held` | ines's sign-in held: pill, sentence, `allow next sign-in` |
| 7 | `allow-ask` | the allow panel, asking for your password |
| 8 | `allowed` | done: `allowed until` pill and the result line |
| 9 | `both` | locked and held at once, with a country shown |
| 10 | `both-unlocked` | unlocked, still held |
| 11 | `door-held` | the door after a held password sign-in |
| 12 | `door-prove` | the passkey way through |
| 13 | `door-escape` | the escape-code screen |
| 14 | `door-escape-wrong` | a wrong escape code |
| 15 | `door-held-sso` | the door after a held SSO sign-in |
| 16 | `door-escape-sso` | the escape link followed after an SSO hold |

## Exact words

Times are the viewer's local time, `HH:MM`, with `tomorrow` or a date in
front when not today. `<name>` is the account name. `<browser>` is a name
worked out from the browser's own description, such as `Firefox on Windows`,
or `an unknown browser`; the raw description is never shown. `, from
<country>` appears only when the server looked one up.

Pills: `locked` · `sign-in disabled` · `sign-in held` ·
`allowed until <time>`.

Sentences on the row:

- `Locked until <time> after too many failed sign-ins. It lifts itself then.`
- `Sign-in disabled until <time> after 50 failed sign-ins in a row. It lifts itself then.`
- `A sign-in was held at <time>: <browser>[, from <country>]. Everything entered was right, then it stopped here.`
- for an account that signs in with SSO only, the last sentence ends
  `The SSO sign-in went through, then stopped here.`

A disabled account shows the disabled pill and sentence only, not the
locked ones as well.

Verbs: `unlock` · `allow next sign-in`.

Unlock panel: heading `Unlock <name>`; note `Ends the lockout now. <name>
signs in with the password and authenticator app they already have.`
(`passkey` or `security key` in place of `authenticator app`, as the row's
pill says); field `Your password`; buttons `cancel` and `unlock`.

Allow panel: heading `Allow <name>’s next sign-in`; notes `Their next
sign-in gets through from any browser or place, once, within ten minutes.
They sign in again themselves.` and `Do this only when you know the held
sign-in was <name>.`; field `Your password`; buttons `cancel` and
`allow next sign-in`.

Either panel, wrong password: `Incorrect password.`

Result lines:

- `Unlocked. <name> can sign in now, with the password and authenticator app they already have.`
- `Unlocked. The held sign-in still has to be allowed.`
- `Allowed. <name>’s next sign-in goes through from any browser or place until <time>, once. They sign in again themselves. After that, a new browser or country is held again.`

Door, held: heading `Your sign-in was held`; `Everything you entered was
right, but birdcage doesn’t recognise this browser or place on your
account, so it stopped here.` (after SSO it starts `Your SSO sign-in went
through, but birdcage doesn’t recognise …`); then `Ask an admin to allow
your next sign-in, then sign in again within ten minutes. Or use a browser
and place you’ve signed in from before.`

Door, passkey: heading `Prove it’s you`; `Your password and code were
right, but birdcage doesn’t recognise this browser or place on your
account. Your passkey settles it.` (after SSO: `Your SSO sign-in went
through, but …`); button `Use your passkey`; underneath `No passkey with
you? Ask an admin to allow your next sign-in, then sign in again within ten
minutes. Or use a browser and place you’ve signed in from before.`

Link on both: `Have an escape code from birdcage’s log?`

Escape screen: heading `Enter the escape code`; `If you’re the only admin
who could act, birdcage wrote a one-time escape code to its log when it
held you, on the line that says “escape code”. It works from this browser
only, for 15 minutes.`; field `escape code`; button `Sign in with the
code`; link `Back to sign in`. Wrong code: `Incorrect code.` Empty field:
`Enter the escape code from birdcage’s log.` Code too old or already used:
the door's existing timed-out line, and back to sign in.

Escape screen after an SSO hold, no field: `Escape codes are only written
for a password sign-in. If you’re the only admin who could act, sign in
with your password; if that is held too, birdcage writes a one-time escape
code to its log.`

## Different from mikroview, and why

- The escape code has a screen of its own; mikroview folds it open under
  the held message. Birdcage's door shows one thing at a time, and a folded
  section would push the form past a phone's height.
- The reason is a sentence on the row with its verb beside it; mikroview
  lists the verbs together. With six verbs on one line the row collided at
  1280, and a verb next to its reason needs no explaining.
- Headings have no full stop, as birdcage's door headings have none.
- Everything else is mikroview's wording with the product's name changed.

## Build notes

- The people list already carries what the row needs: `lockedUntil`,
  `disabledUntil`, `heldSignIn` and `allowedUntil`, each present only while
  it holds.
- The pills are the row's existing pill with an amber edge for the three
  holds; no new colour.
- The door's held and escape screens are the existing form parts; the
  only new style is the spacing between the two paragraphs and the
  smaller line under the passkey button.
- The build specification is kept with the issue, not in this folder.

## Capture

`python3 gen.py && node capture.mjs <folder>` writes 28 pictures: all 16
states at 1600 wide, six settings states at 1280, the six door states at
390. It fails on a page error or on any request leaving the file. All 28
were looked at on 2026-12-27; fixed on the way: the lift verbs collided
with the row's verbs when two holds showed at once (moved to the end of
their sentences), the line under the passkey button was too faint, and the
wrong-code line was caught part-way through its fade at phone width.

The door fits a phone at 390. The settings page has no phone layout today
and is checked down to 1280 only; the switcher says so when asked for a
phone-width settings state.

Not checked: a real phone, a screen reader, Firefox (the capture uses
Chromium), and the words against a running server.

## Owner verdicts

None yet.
