# Design round 33 — unlock an account, allow a held sign-in (#189)

Date: 2026-12-27, revised the same day after the owner's verdict 65c. One
direction, BD "the row says why, the door says what next", twenty-one
states. Approved by the owner on 2026-12-27 (66a), as drawn; not built yet.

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
1 to 10 are the settings page, 11 to 15 the main page, 16 to 21 the
sign-in page ("the door").

## The base: the built screens, frozen

`base/` holds the real frontend as built on this branch, frozen to plain
markup by `base/snap.mjs` (vite and playwright from `frontend/`):
`settings.html` (three people: avery the only admin, ines and bo who can
only look), `settings-panel.html` (a verb's panel open, for its markup),
`cage.html` (the main page of the same scene), `door.html` and `door-phone.html` (signed out), and `app.css`. `gen.py`
draws this round's parts into those pages with the build's own classes, so
type, colour and spacing are birdcage's, not redrawn. Round 32's base was
not reused: the scoped class names differ between builds.

Regenerate with `node base/snap.mjs` (only when the built screens change),
then `python3 gen.py`.

## What is drawn

**How grave each hold is, and the weight it gets.**

| Hold | What it means | Weight |
|---|---|---|
| sign-in disabled | 50 wrong passwords in a row; nobody gets in with that password for a day. Not a slip of the hand. | Red, as storage over its limit is. Announced at once to a screen reader. Cannot be hidden. |
| sign-in held | The password and second step were right, from a browser or country not seen on the account. Usually the person on a new device; it waits until an admin decides. | Amber. Can be hidden once seen; a new held sign-in shows again. |
| locked out | Five wrong passwords in a minute. Lifts itself: minutes at first, longer each time, an hour at most. | Amber. Cannot be hidden; it goes by itself. |

**On every page, for admins: a band under the top bar.** The storage
band's own markup and colours. It names the account and says until when,
and `people` at its right end goes to the settings page with that person's
row in view. Accounts never take more than one amber line and one red
line, however many are affected: up to two names are written out, more are
counted (`4 accounts are locked out.`). A red line sits above amber ones;
among amber lines, accounts come last, under storage and phone alerts.
People who can only look never see the band.

**On the settings page**, while a hold lasts:

- the band, as on every page;
- beside the section's label `people`, a count in the hold's colour
  (`1 locked out`), so the section is found while scrolling;
- on the row, a filled pill after the others: `locked out` or
  `sign-in held` in amber, `sign-in disabled` in red; `allowed until 22:14`
  in ink;
- under the row, one strip per hold in the band's look: a coloured edge, a
  tint, the fact in bold and the reason after it, and a button at its right
  end that lifts it: `unlock` or `allow next sign-in`. The row's other
  verbs have not moved;
- the button opens the same panel as every other verb: what it does on the
  left, `Your password` and the button on the right. While the panel is
  open the strip has no button of its own;
- afterwards the band, count, pill and strip go, and one line on the row
  says what the person does next.

Neither button is ever on your own row.

**Not used: the account menu.** It is closed until opened, so it cannot
tell anyone anything at a glance, and it holds only your own account's
things.

**Passwords being guessed** (state 15). Lockouts last minutes and each is
longer than the last, so the band does not blink: over some hours one
account's line changes about ten times, then turns red and stays for a day.
Across many accounts the amber line becomes a count and says `Someone may
be guessing passwords.` The page asks the server twice a minute, so a gap
of seconds between two lockouts is not drawn.

**On the door:**

- a held sign-in gets its own heading and two short paragraphs over the
  usual account and password fields;
- the passkey step that already exists gains a line for someone without
  their passkey;
- both carry one link, `Have an escape code from birdcage’s log?`, to a
  screen of its own with one field.

## The states (`index.html#<id>`)

| # | id | What it shows |
|---|----|---------------|
| 1 | `locked` | bo locked out: band, count, pill, strip with `unlock` |
| 2 | `disabled` | bo's sign-in disabled after 50 failures: the same in red |
| 3 | `unlock-ask` | the unlock panel, asking for your password |
| 4 | `unlock-wrong` | the same, your password was wrong |
| 5 | `unlocked` | done: everything gone but one result line |
| 6 | `held` | ines's sign-in held: band, count, pill, strip with `allow next sign-in` |
| 7 | `allow-ask` | the allow panel, asking for your password |
| 8 | `allowed` | done: `allowed until` pill and the result line |
| 9 | `both` | locked out and held at once, with a country shown |
| 10 | `both-unlocked` | unlocked, still held |
| 11 | `cage-locked` | main page: the amber band for a lockout |
| 12 | `cage-disabled` | main page: the red band |
| 13 | `cage-held` | main page: a held sign-in, with `hide` |
| 14 | `cage-several` | main page: three accounts in one line, under the storage band |
| 15 | `cage-guessing` | main page: one account disabled, four locked out |
| 16 | `door-held` | the door after a held password sign-in |
| 17 | `door-prove` | the passkey way through |
| 18 | `door-escape` | the escape-code screen |
| 19 | `door-escape-wrong` | a wrong escape code |
| 20 | `door-held-sso` | the door after a held SSO sign-in |
| 21 | `door-escape-sso` | the escape link followed after an SSO hold |

## Exact words

Times are the viewer's local time, `HH:MM`, with `tomorrow` or a date in
front when not today. `<name>` is the account name. `<browser>` is a name
worked out from the browser's own description, such as `Firefox on Windows`,
or `an unknown browser`; the raw description is never shown. `, from
<country>` appears only when the server looked one up.

Pills: `locked out` · `sign-in disabled` · `sign-in held` ·
`allowed until <time>`.

Count beside `people`, one line per kind that applies: `<n> locked out` ·
`<n> disabled` · `<n> sign-in held` (`<n> sign-ins held` from two).

Strips on the row, the first sentence in bold:

- `Locked out until <time>.` `Too many failed sign-ins. It lifts itself then.`
- `Sign-in disabled until <time>.` `50 failed sign-ins in a row. <name> cannot sign in with a password until then.`
- `A sign-in was held at <time>.` `<browser>[, from <country>]. Everything entered was right, then it stopped here.`
- for an account that signs in with SSO only, the last sentence is
  `The SSO sign-in went through, then stopped here.`

A disabled account shows the disabled pill and strip only, not the
locked-out ones as well.

Bands, the first sentence in bold, then the links:

- `<name> is locked out until <time>.` `Too many failed sign-ins. It lifts itself then.` — `people`
- `Sign-in as <name> is disabled until <time>.` `50 failed sign-ins in a row. It lifts itself then.` — `people` (red)
- `A sign-in as <name> was held at <time>.` `The password and second step were right, from a browser birdcage has not seen on the account.` — `people` · `hide`
  (with a country looked up: `from a browser or country birdcage has not seen …`; after SSO: `The SSO sign-in went through, from a browser …`)
- one account, both: `<name> is locked out until <time>, and a sign-in as <name> was held at <time>.` — `people`
- two or three accounts in the amber line, no times: `bo and kit are locked out, and a sign-in as ines was held.` — `people`
- more than two of a kind: `<n> accounts are locked out.` `Too many failed sign-ins on each. Someone may be guessing passwords.` ·
  `<n> sign-ins were held.` · red: `Sign-in to <n> accounts is disabled.` `50 failed sign-ins in a row on each.`

`hide` is offered only when the amber line is about held sign-ins alone.
It hides those held sign-ins in that browser; a later one shows again.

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
- The reason is a strip on the row with its button in it; mikroview lists
  the verbs together. With six verbs on one line the row collided at 1280,
  and a button next to its reason needs no explaining.
- The band on every page and the count beside `people` are birdcage's own
  (owner, 65c); mikroview has neither.
- Headings have no full stop, as birdcage's door headings have none.
- Everything else is mikroview's wording with the product's name changed.

## Build notes

- The people list already carries what the row needs: `lockedUntil`,
  `disabledUntil`, `heldSignIn` and `allowedUntil`, each present only while
  it holds. The band needs a small answer of its own; the build
  specification says where it comes from.
- No new colour: amber is `--now`, red is `--alarm`, in the band's own
  mixes. The strip is the band's rule set at the row's width; the button is
  the kit's `ghost` with a coloured edge.
- Two bands need the one rule round 32 added so they touch.
- A red line is an alert and sits outside the amber status region; when
  amber lines show too it goes above that region.
- `people` on the band goes to `#/settings`, scrolls the row into view and
  puts the focus on its lift button.
- The door's held and escape screens are the existing form parts; the
  only new style is the spacing between the two paragraphs and the
  smaller line under the passkey button.
- The build specification is kept with the issue, not in this folder.

## Capture

`python3 gen.py && node capture.mjs <folder>` writes 36 pictures: all 21
states at 1600 wide, nine at 1280, the six door states at 390. It fails on
a page error or on any request leaving the file. All 36 were looked at on
2026-12-27 after the revision. Fixed on the way, first drawing: the lift
verbs collided with the row's verbs when two holds showed at once, the
line under the passkey button was too faint, and the wrong-code line was
caught part-way through its fade. Fixed in the revision: with a panel open
the strip and the panel both showed the same button; the strip's is now
left out.

The door fits a phone at 390. The settings and main pages have no phone
layout today and are checked down to 1280 only; the switcher says so. On
the main page at 1280 the chart is a frozen picture and does not reflow in
this mock-up; only the bands are to be judged there.

Not checked: a real phone, a screen reader, Firefox (the capture uses
Chromium), and the words against a running server.

## Owner verdicts

- 2026-12-27, answer 65c, on the first drawing: "It's just not very
  obvious. A locked account is a big deal." Nothing else was criticised
  and nothing was approved. Revised the same day: the band on every page,
  the count beside `people`, the filled pills, the strip with a button, and
  red for a disabled sign-in.
- 2026-12-27, answer 66a, on the revision: approved as drawn.
