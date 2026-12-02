# Design round 25 — account screens, keep-for settings and the repeat line (#276, #49)

Date: 2026-11-30. #276 asks what a signed-in person can do with their own
account after the door (password, second steps, recovery codes) and what
an admin can do with people and keys. #49 asks for the keep-for periods
on a screen, and for a burst of repeats to fold in raw lines (slice 2).
Birdcage has no account screen and no settings page today: the name-chip
menu holds only `Sign out`, and the About sheet sends settings to the host.

Letters run on from round 24's AW: AX, AY.

## The problem

The design is decided; this round draws it two ways so the owner can pick
the shape. The one call: **do account and admin screens live in a menu and
sheets (mikroview's way), or on one settings page that shows one thing at
a time (the Visitors page's way)?** Everything else is shared.

## The ratified base, carried forward

Round 19's generator is executed by `gen.py` without its file-writing
loop, as round 20's is, so the status strip, the range chips, the
sideways deck, the event row, raw lines and the cage page are the same
code, not a redrawing. Carried unchanged: dark only, `app.css` tokens,
system fonts, mono for data and sans for prose, amber only for "now".
The forms are the door's (round 18 AN, `frontend/src/door/`): labels over
underlined inputs and one outlined pill. The name-chip menu is the built
one (`docs/design/sign-in-screens.md`, owner 28a). AY's list and dossier
are round 20 AR's (ADR-0020). No new colour.

## Shared by both directions

1. **Two kinds of people only:** `admin` and `can only look`. Gauntlet's
   `user` and `viewer` both read `can only look`; new ones are made as
   `viewer`. The chip reads `avery (admin)` / `ines (can only look)`.
2. **An admin can be made on the screen**, because birdcage has no
   command for it. Making or promoting one asks for your password and a
   code from your authenticator app (or a passkey).
3. **Keys are read-only keys only.** Agents get their own tokens at
   enrolment; this screen never offers those. A key lasts one year
   unless `never` is chosen.
4. **The last admin** cannot be removed or made `can only look`; you
   cannot remove or reset yourself. A quiet sentence stands where the
   verb would be.
5. **Keep for** is three sentences. A period fixed on the host by its
   environment variable is plain text saying where it is set. Lowering a
   period arms a confirm that says what will go.
6. **Not drawn:** sessions, sign-in history, unlock and held sign-ins
   (#189).
7. **The look of a change:** errors are ink text with `role="alert"`;
   a dangerous confirm is an outlined pill whose label states the
   consequence; the one row being changed carries the amber `--now` mark
   at its left edge, where an event row carries its kind colour.

## Directions

| Letter | Name | What is different |
|-------:|------|-------------------|
| AX | **Menu and sheets** | Your own account is in the name-chip menu (`Change password`, `Authenticator app · on`, `Passkeys · 2`, `New recovery codes…`, `Sign out`); each item opens a sheet, the About dialog's, centred over the dimmed dashboard. Admins get `SETTINGS` at the end of the deck: one column, `keep for`, `people`, `keys`, one-line rows with verbs on the right that open an inline row under the row. A non-admin has the menu and no settings. |
| AY | **One thing at a time** | No sheets. The menu holds `your account` and `Sign out`; everyone gets `SETTINGS`. The page is the Visitors page's: a list on the left grouped `you`, `the cage`, `people`, `keys`; the chosen entry's dossier on the right, a headline sentence, plain facts as sentences, verbs, and each verb's form opened in place under them. A non-admin sees only `you`. |

## Scenes

Both files, ids `ax-<scene>` and `ay-<scene>`:
1 `menu` · 2 `password` (after a refused try) · 3 `steps` (second steps at
rest) · 4 `authenticator` (set up) · 5 `codes` (shown once) · 6 `last-step`
(turning off your only second step) · 7 `keep` · 8 `keep-lower` (alerts
180 → 30, armed) · 9 `people` · 10 `let-in` · 11 `make-admin` · 12 `remove`
· 13 `reset-code` · 14 `keys` (just after making one) · 15 `make-key` ·
16 `viewer` (what ines sees).

One shared page, `shared-repeat-line.html`, scene `repeat-line`: the cage
page's event row for 203.0.113.250 trying ssh on canary-lan 1,500 times in
one minute, a quiet `×1,500 in 60 s` pill, raw lines open with the first
five lines of the burst whole and one quiet line under them: "and 1,495
more like it, until 22:04:29. Their payloads were not kept." Under it, an
ordinary row (192.0.2.23 from inside) with its raw lines, unchanged.

Where the two directions show different content, not only layout:

- AY scene 9 chooses ines, so avery's "the last admin" sentence is not on
  screen; AY's list says `this is you · the last admin` instead, and the
  full sentence is in avery's dossier.
- AY's keys list shows grafana as `last used 2 h ago`; its full facts
  line is AX's row only. AY's the-laptop dossier adds two fact sentences
  (it can read, changes nothing; made by avery, never used — yet).
- Scene 6 needs an account whose only second step is the app: AY's
  dossier shows `passkeys: None yet.` there; AX's sheet does not show
  passkeys at all.
- Scene 5: a sheet has no other way out; AY dims and disables the list
  and the rest of the dossier while the codes are shown, but the chrome
  stays live.
- AY scene 16 says, under ines's one-entry list, "The cage's settings,
  people and keys are an admin's to change." AX's non-admin simply has
  no `SETTINGS` on the deck.

## Data story additions

Unchanged: the sweep night Fri 12 Sep 22:04:31, the four canaries, admin
avery. Added: `ines` (can only look, authenticator app, signed in 3 h
ago), `bo` (can only look, never signed in), `marit` (being let in).
Keys `grafana` (made Tue 9 Sep, last used 2 h ago, expires 9 Sep next
year) and `the-laptop` (just made). Avery's passkeys `this laptop` (added
3 Sep, last used 2 days ago) and `phone` (added 9 Sep, never used). On
the shared page 203.0.113.250 comes back tonight, 22:03:31–22:04:29, so
the status strip reads `5 visitors` there. Every value that looks like a
secret is a placeholder: the key `example-key-shown-once-0000-0000`, the
codes `EXAM-PLE0-0001` to `-0010`, the one-time code `EXAM-PLE0-CODE`,
the secret `EXAMPLEEXAMPLE23`, and a made-up square pattern for the QR.

## Capture

`python3 gen.py`; `node capture.mjs` → `shots/<scene>.png` (1600 wide,
scale 2) and `shots/small/<scene>.png` (800 wide). Thirty-three shots,
every one looked at, and AX's menu compared with round 20's chrome.
Scenes are 1000 px tall except AX's inline-row scenes (up to 1118) and two
AY scenes (up to 1050); the dashed fold marks the 1000 px window.

Fixed after looking: the shared scene's kind bars fell to the scene's
left edge (static rows; made relative, as round 20 did); the fold's
sideways label sat on the amber mark of armed rows, so it now lies along
the fold line at the right (mock-up furniture only); sheet leads sat
6 px above their fields; `Copy all` and the one-time code were pushed to
the sheet's right edge; the burst row's time caption wrapped to three
lines; AY's the-laptop dossier was a headline and nothing else.

## Owner verdicts

2026-11-30, shown the index with three small pictures, the owner said they
were "hard to see on those tiny screenshots". The index was rebuilt to show
every scene at drawn size, the two directions one above the other
(207c2c2). Asked again which direction for the account and settings
screens, the owner answered:

> 117a

- **Menu and sheets (AX): ratified.** Your own account opens from the name
  chip as a sheet over the dimmed dashboard; admins get one settings page
  (keep for, people, keys) with verbs that open inline rows.
- **One thing at a time (AY): dropped.**

Asked next whether to build the repeat line as drawn, the owner answered:

> 118a

- **The repeat line: ratified as drawn.** A folded burst's row carries a
  quiet `×N in 60 s` mark; its raw lines show the first five whole, then
  one line saying how many more there were, until when, and that their
  payloads were not kept. An ordinary row does not change. Built under
  #49.
