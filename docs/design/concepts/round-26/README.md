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

Part 1 after looking: on `passkey-rename`, `passkey-remove` and
`passkey-remove-last` the amber mark runs down the row and its form
together with no hairline between them; `passkey-add` has one hairline
between its form and the footer.

Part 2: people and keys (slices 3 and 4), on round 25's settings page
(`ax_settings`'s rows, verbs, inline rows and amber mark). People are avery
(admin, this is you), ines (can only look, authenticator app, signed in 3 h
ago) and bo (can only look, never signed in — yet) unless a scene says
otherwise.

- `let-in`, "PEOPLE · LETTING SOMEONE IN (CHANGED FROM ROUND 25)". Replaces
  round 25's scene 10. Inline form under `+ let someone in`: lead
  `Let someone in.`; `Their name` (`marit`); `What they may do`:
  `can only look` (on) | `admin`; `Your password` (focused); note
  `You get a one-time code to give them. They sign in with it, choose their own password, then add a second step.`;
  `cancel`, pill `let them in`. No first-password field.
- `let-in-admin`, "PEOPLE · LETTING AN ADMIN IN". `admin` chosen; after
  `Your password` a field `Code from your authenticator app` (`123456`,
  mono); the note is followed by `An admin can change settings, people and keys, run self-tests and set maintenance windows.`;
  `cancel`, pill `let them in — marit becomes an admin`.
- `let-in-code`, "PEOPLE · THE ONE-TIME CODE FOR A NEW PERSON". Sheet over the
  settings page (marit listed, `can only look`, `never signed in — yet`):
  title `One-time code for marit`; `EXAM-PLE0-CODE-0001`; `Copy code`; lead
  `Give this to them in person or over a call you trust. It stops working in 24 hours or on first use.`;
  note `This is the only time it is shown. They sign in with it, choose their own password, then add a second step. If you lose the code, reset their password.`;
  pill `Done`.
- `reset-start`, "PEOPLE · RESETTING A PASSWORD, YOUR PASSWORD FIRST". ines's
  row and form marked: lead `Reset ines's password.`; `Your password`
  (focused); note `Their password stops working now and they are signed out everywhere. You get a one-time code to give them.`;
  `cancel`, pill `confirm — their password stops working`.
- `clear-steps`, "PEOPLE · CLEARING SOMEONE'S SECOND STEPS". Lead
  `Clear ines's second steps.`; `Your password` (focused); note
  `Their authenticator app, passkeys and recovery codes are removed. They will be asked to add a second step the next time they sign in.`;
  `cancel`, pill `confirm — clears their second steps`.
- `make-admin-passkey`, "PEOPLE · MAKING AN ADMIN WHEN YOUR SECOND STEP IS A PASSKEY".
  Lead `Make ines an admin.`; `Your password` (focused); no code field;
  `Your browser will ask for your passkey when you confirm.`, then the admin
  note; `cancel`, pill `confirm — ines becomes an admin`.
- `demote`, "PEOPLE · TWO ADMINS, AND STOPPING ONE BEING AN ADMIN". avery's
  verbs are replaced by `your own account is under your name, top right`;
  marit (`admin`, `authenticator app`, `signed in yesterday`) has `stop being admin · reset password · clear second steps · remove`.
  marit's row and form marked: lead `Stop marit being an admin.`; note
  `They keep their sign-in and can only look. They are signed out everywhere now.`;
  no field; `cancel`, pill `confirm — marit can only look`.
- `revoke`, "KEYS · REVOKING ONE". grafana's row and form marked: lead
  `Revoke grafana.`; note `Anything using this key stops reading the cage at once. This cannot be undone.`;
  no field; `cancel`, pill `confirm — the key stops working`.

## Capture

`python3 gen.py`; `node capture.mjs` → `shots/<scene>.png` (1600 wide,
scale 2); the capture also writes review-only half-size copies to
`shots/small/`, which are not committed. Sixteen shots, every one looked at. Part 1's scenes and
`let-in-code` are 1000 px tall; the settings scenes with an inline row run
from 1057 to 1209 px, so the dashed fold marks the 1000 px window as in
round 25. Checked: inline forms fit the 520 px sheet and the settings column,
the amber mark shows at the row's left edge, nothing clips or wraps badly.

Fixed after looking: Part 1's passkey rows now share one amber mark with
their form and have no hairline between them; `passkey-add` had two hairlines
with an empty strip between form and footer, now one. Part 2 needed nothing
more after the first capture.

## Owner verdicts

- 2026-12-01, question 119 (build all 16 scenes as drawn, including the one-time code for a new person): "119 Looks fine for now. But it's very basic and the wordings are super 'ai' sounding in style with the classic pointless information added by ai." Read as: the scenes and the one-time code are accepted for the build; every piece of wording is rewritten first, plain and with nothing the person does not need, and shown again before it is built.
