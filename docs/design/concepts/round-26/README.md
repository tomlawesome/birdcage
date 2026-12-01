# Design round 26 — the second-step states round 25 left out (#276)

Date: 2026-12-01. Part 1 is your second steps (slice 2); Part 2 is people and keys (slices 3 and 4).

## The problem

Round 25's "Menu and sheets" (direction AX) is ratified. Building it showed
states the server needs and no scene draws. This round draws them with
round 25's parts only: the same sheet, lead, field, note, refusal sentence,
`cancel` and outlined pill, the passkey rows and their verbs, the settings
page's inline row and amber mark. No new component, no new colour, no AY.
Letters do not advance: this is AX, more scenes.

Same data story: avery (admin), passkeys `this laptop` (added 3 Sep · last
used 2 days ago) and `phone` (added 9 Sep · never used), the sweep
night behind the sheet.

## The ratified base, carried forward

Round 25 AX (ADR-0021). `gen.py` executes round 25's generator without its
file-writing part, so the chrome, the cage page, the sheet and every style
are the same code. Round 26's page adds one rule block: the inline form
inside a sheet (round 25's inline-row look, `.inl`, at the sheet's width,
with round 25's amber `.arm` mark). Existing tokens only; no new colour.

## Scenes

Words in `code` are exact, as rewritten by the wording pass below. Each
sheet's password field is focused. Sheets say `Password`; the settings
forms say `Your password`, because they act on someone else.

Part 1: your second steps (slice 2). The server asks for your password
before each of these changes.

- `auth-start`. Opened by the menu item `Authenticator app · off`. Title
  `Set up authenticator app`. No lead. Field `Password`; `cancel`, pill
  `Continue`. Next is round 25's scene 4.
- `auth-off-kept`. Title `Turn off authenticator app`. Lead
  `Sign-in will still ask for a passkey.` Field `Password`; `cancel`, pill
  `Turn off`.
- `codes-start`. Opened by `New recovery codes…`. Title
  `New recovery codes`. Lead `Your old codes stop working.` Field
  `Password`; `cancel`, pill `Generate new codes`. Next is round 25's scene 5.
- `passkey-none`. Round 25 scene 3's sheet with no passkeys and no lead:
  `No passkeys.` in the `fx` style, `+ add passkey`, the footer
  `Authenticator app: on` and `new recovery codes…`.
- `passkey-add`. Both rows (`phone` reads `added 9 Sep · never used`). In
  place of `+ add passkey`, an inline form with the amber mark at its left
  edge: field `Name` (`work laptop`), field `Password`, `cancel`, pill
  `Add passkey`. The footer stays under it.
- `passkey-rename`. The `phone` row carries the amber mark; under it field
  `Name` (`phone`, focused), `cancel`, pill `Rename`. No password field.
- `passkey-remove`. The `phone` row carries the amber mark; under it field
  `Password`, `cancel`, pill `Remove passkey`. No sentence.
- `passkey-remove-last`. One passkey (`this laptop`, row marked), footer
  `Authenticator app: off`. Lead
  `This is your only second step. Removing it signs you out, and you add a new one at your next sign-in.`
  Field `Password`; `cancel`, pill `Remove passkey`.

Part 1 after looking: on `passkey-rename`, `passkey-remove` and
`passkey-remove-last` the amber mark runs down the row and its form
together with no hairline between them; `passkey-add` has one hairline
between its form and the footer.

Part 2: people and keys (slices 3 and 4), on round 25's settings page with
its words rewritten: group line `admins only`, headline `Settings`, no
sub-line, no hints beside `keep for`, `people` and `keys`. Keep-for small
print: `Protected alerts stay until you remove them.`,
`Set by BIRDCAGE_MAIL_KEEP_DAYS on the host.`,
`State periods, self-test runs, revoked keys and tokens, enrolments, expired certificates.`,
foot `Clean-up runs hourly.` People are avery (`admin`,
`you · signed in just now`, `the only admin` in place of verbs), ines
(`can only look`, `authenticator app`, `signed in 3 h ago`) and bo
(`can only look`, `never signed in`) unless a scene says otherwise; the add
link is `+ add person`. Keys: grafana
`created 9 Sep · last used 2 h ago · expires 9 Sep 2026`, the-laptop
`created just now · never used · expires 12 Sep 2026`, `+ new key`.

- `let-in`. Replaces round 25's scene 10. Inline form in place of
  `+ add person`: lead `Add person`; `Name` (`marit`); `Role`:
  `can only look` (on) | `admin`; `Your password` (focused); note
  `You get a one-time code to give them.`; `cancel`, pill `add person`.
  No first-password field.
- `let-in-admin`. `admin` chosen; after `Your password` a field
  `Authenticator code` (`123456`, mono); a second note
  `Admins can change settings, people and keys.`; `cancel`, pill
  `add marit as admin`.
- `let-in-code`. Sheet over the settings page (marit listed,
  `can only look`, `never signed in`): title `One-time code for marit`;
  `EXAM-PLE0-CODE-0001`; `Copy`; lead
  `marit signs in with it. Works once, within 24 hours.`; note
  `Not shown again. If it is lost, reset their password.`; pill `Done`.
- `reset-start`. ines's row and form marked: lead `Reset ines's password`;
  `Your password` (focused); note
  `ines is signed out everywhere. You get a one-time code to give them.`;
  `cancel`, pill `reset password`.
- `clear-steps`. Lead `Clear ines's second steps`; `Your password`
  (focused); note
  `Removes their authenticator app, passkeys and recovery codes. They add a new second step at next sign-in.`;
  `cancel`, pill `clear second steps`.
- `make-admin-passkey`. Your second step is a passkey, so there is no code
  field and no sentence about the browser: lead `Make ines an admin`;
  `Your password` (focused); the admin note; `cancel`, pill `make admin`.
- `demote`. Two admins. avery's verbs are replaced by
  `your account is in the menu, top right`; marit (`admin`,
  `authenticator app`, `signed in yesterday`) has
  `revoke admin · reset password · clear second steps · remove`. marit's row
  and form marked: lead `Revoke marit's admin role`; note
  `marit can only look after this, and is signed out everywhere.`; no
  field; `cancel`, pill `revoke admin`.
- `revoke`. grafana's row and form marked: lead `Revoke grafana`; note
  `Anything using this key loses access. This cannot be undone.`; no field;
  `cancel`, pill `revoke key`.

## Capture

`python3 gen.py`; `node capture.mjs` → `shots/<scene>.png` (1600 wide,
scale 2); the capture also writes review-only half-size copies to
`shots/small/`, which are not committed. Sixteen shots, every one looked at. Part 1's scenes and
`let-in-code` are 1000 px tall; the settings scenes with an inline row run
from 1017 to 1169 px, so the dashed fold marks the 1000 px window as in
round 25. Checked: inline forms fit the 520 px sheet and the settings column,
the amber mark shows at the row's left edge, nothing clips or wraps badly.

Fixed after looking: Part 1's passkey rows now share one amber mark with
their form and have no hairline between them; `passkey-add` had two hairlines
with an empty strip between form and footer, now one. Part 2 needed nothing
more after the first capture.

## Wording pass (2026-12-01)

After verdict 119 every string in the 16 scenes was rewritten, round 25's
settings-page words included (overridden in this round's `gen.py`; round 25's
files are untouched). All 16 shots were recaptured and looked at again; the
one-time code's lead wrapped to a lone word and was shortened.

- A label, not a sentence; no sentence where the screen already says it (what a passkey is, what the page is for, what the browser does next).
- One fact before a step that cannot be undone, stated as the outcome; the pill names the action, with no `confirm —` and no aside.
- Usual admin words (`add person`, `Role`, `revoke admin`, `created`), no `— yet`, no "you'll", dates as dates.

## How it is shown (owner 124a)

`index.html` is one screen that works like the real app: the live scene HTML
(not pictures), one state at a time, a small switcher at the top (state names
in plain words, arrow keys also flip, `#scene-id` opens one), and beside it one
line per state saying what to check: the words to read, after verdict 119.
The scene is scaled to fit the window; its fold line stays, its caption tag is
hidden (the switcher names it). `scroll.html` keeps the earlier long page of
pictures for the record. Both are built by `gen.py`; the scenes, their words
and `shots/` are unchanged.

## Owner verdicts

- 2026-12-01, answer 124a (how to show the 16 scenes): "really hard to see what I am supposed to be checking" about the long scrolling page of pictures; chose one screen that works like the real app, with a small switcher at the top to flip between states, one at a time. Read as: `index.html` is that screen, with a "Check:" line per state; the old page stays as `scroll.html`.

- 2026-12-01, question 119 (build all 16 scenes as drawn, including the one-time code for a new person): "119 Looks fine for now. But it's very basic and the wordings are super 'ai' sounding in style with the classic pointless information added by ai." Read as: the scenes and the one-time code are accepted for the build; every piece of wording is rewritten first, plain and with nothing the person does not need, and shown again before it is built.
