# Design round 26 — the second-step states round 25 left out (#276)

Date: 2026-12-01. Part 1 (slice 2) only; people and keys (slices 3 and 4) are added when their code map arrives.

## The problem

Round 25's "Menu and sheets" (direction AX) is ratified. Building it showed
states the server needs and no scene draws. This round draws them with
round 25's parts only: the same sheet, lead, field, note, refusal sentence,
`cancel` and outlined pill, the passkey rows and their verbs, the settings
page's inline row and amber mark. No new component, no new colour, no AY.
Letters do not advance: this is AX, more scenes.

Same data story: avery (admin), passkeys `this laptop` (added 3 Sep · last
used 2 days ago) and `phone` (added 9 Sep · never used — yet), the sweep
night behind the sheet.

## The ratified base, carried forward

Round 25 AX (ADR-0021). `gen.py` executes round 25's generator without its
file-writing part, so the chrome, the cage page, the sheet and every style
are the same code. Round 26's page adds one rule block: the inline form
inside a sheet (round 25's inline-row look, `.inl`, at the sheet's width,
with round 25's amber `.arm` mark). Existing tokens only; no new colour.

## Scenes

Words in `code` are exact. Each sheet's password field is focused.

Part 1: your second steps (slice 2). The server asks for your password
before each of these changes.

- `auth-start`, "AUTHENTICATOR APP · YOUR PASSWORD FIRST". Opened by the
  menu item `Authenticator app · off`. Title `Authenticator app`. Lead:
  `A six-digit code from an app on your phone, asked for at sign-in after your password.`
  Field `Your password`; `cancel`, pill `Continue`. Next is round 25's scene 4.
- `auth-off-kept`, "AUTHENTICATOR APP · TURNING IT OFF, A PASSKEY REMAINS".
  Title `Turn off the authenticator app`. Lead:
  `This removes the authenticator app from sign-in. Your passkeys will still be asked for.`
  Field `Your password`; `cancel`, pill `Turn off authenticator app`.
- `codes-start`, "NEW RECOVERY CODES · YOUR PASSWORD FIRST". Opened by
  `New recovery codes…`. Title `New recovery codes`. Lead:
  `This makes ten new codes. The old ones stop working at once.`
  Field `Your password`; `cancel`, pill `Make new codes`. Next is round 25's scene 5.
- `passkey-none`, "PASSKEYS · NONE YET". Round 25 scene 3's sheet with no
  passkeys: the same lead, `None yet.` in the `fx` style, `+ add a passkey`,
  the footer `Authenticator app: on` and `new recovery codes…`.
- `passkey-add`, "PASSKEYS · ADDING ONE". Both rows. In place of
  `+ add a passkey`, an inline form with the amber mark at its left edge:
  field `Name` (`work laptop`), field `Your password`, note
  `Your browser will ask for the passkey next.`, `cancel`, pill `Add passkey`.
  The footer stays under it.
- `passkey-rename`, "PASSKEYS · RENAMING ONE". The `phone` row carries the
  amber mark; under it an inline form: field `Name` (`phone`, focused),
  `cancel`, pill `Rename`. No password field. The other row and
  `+ add a passkey` stay.
- `passkey-remove`, "PASSKEYS · REMOVING ONE". The `phone` row carries the
  amber mark; under it the sentence `This passkey will stop signing you in.`
  (lead style), field `Your password`, `cancel`, pill `Remove passkey`.
- `passkey-remove-last`, "PASSKEYS · REMOVING THE ONLY SECOND STEP". One
  passkey (`this laptop`, row marked), footer `Authenticator app: off`.
  Sentence `This is the only second step this account has: removing it signs you out now, and you'll set one up again the next time you sign in.`
  Field `Your password`; `cancel`, pill `Remove passkey`.

Part 2 (people and keys): not yet drawn.

## Capture

`python3 gen.py`; `node capture.mjs` → `shots/<scene>.png` (1600 wide,
scale 2) and `shots/small/<scene>.png` (800 wide). Sixteen shots (eight
scenes, two sizes), every one looked at; all eight scenes are exactly 1000 px
tall, so none passes the fold. Checked: the inline forms sit inside the
520 px sheet, the amber mark shows at the row's left edge, nothing clips or
wraps badly. Nothing needed fixing after looking.

## Owner verdicts
