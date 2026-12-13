# Design round 28 — the account screens' look (#276)

Date: 2026-12-01. Direction AX, round 26's 16 states plus one, redrawn.
Letters do not advance.

## The problem

Owner verdict 123 on round 26: "It's ok.. but I think Fable can do better
aesthetically if I'm honest. The wording is good." So every word stays and
the look is redone: layout, spacing, hierarchy, type, and how sheets and
rows sit in the dashboard.

## The ratified base, carried forward

Round 25 AX (ADR-0021) with round 26's wording. `gen.py` executes round 26's
generator without its file-writing part, so the chrome, the cage page, the
tokens and the words are the same code. On every run `check_words()`
compares each of the 16 scenes with round 26's file: the same words, the
same number of times. Only the separators (`·`, and the `|` in the role
choice) are not counted. Existing tokens only; no new colour.

Not drawn on round 27's settings page (the storage row, #49), which is not
ratified yet; the two meet at the build.

## What changed, and why

- **One row shape.** A passkey, a person, a key and a keep-for line are all
  a name line with the facts under it and the verbs at the right, centred
  on the pair. Round 26 had three shapes; people and keys were a four-column
  table on a 1140 px line, the verbs far from the name.
- **The settings page** names each section in the left margin and sets its
  rows in one 812 px column (1000 px with the margin). Facts are the
  dashboard's small mono, as on a canary's tile.
- **An open row is one panel** holding the row and its form, the amber mark
  on its edge. In a sheet the panel is cut in (darker); on the page it is
  raised, like a canary's tile. Round 26's mark floated beside loose fields.
- **The button has one place.** In a sheet: bottom right, on the field's
  edge. On the page: the form's right side is always "you" (your password,
  your code, the button), under the verb that opened it; the left side says
  what will happen. `Add person` puts name and role at the left.
- **The sheet** is 480 px, fields run its full width so title, field and
  button share both edges; `esc · close` is a key cap on the title's line;
  a warning sits under the title as part of the heading; the foot
  (`Authenticator app: on`) is a darker band across the bottom edge. It
  hangs from a fixed line (208 px down) instead of the window's centre, so
  the title does not move when a row opens. The dashboard behind is dimmed
  a little less and blurred 2 px.
- **Small parts.** The pill keeps its outline and gets a light fill; a
  focused field's label takes the accent; underlines on verbs are thinner;
  the role choice is a two-part switch; the one-time code sits in a well
  with `Copy` inside it; `No passkeys.` is set in the sheet's body type.

## The new state (gauntlet v0.4.8, #281)

Within five minutes of a password sign-in, setting up an authenticator app
or adding a passkey does not ask for the password again.

- `passkey-add-fresh`: the add panel with `Name` only, `cancel`,
  `Add passkey`. No new words.
- `Set up authenticator app`: its password sheet is skipped and the menu
  item opens round 25's scene 4 (the QR sheet) directly, so there is nothing
  new to draw; the state's "Check:" line says so.

## What the build must know

- The sheet is one component, so the built change-password sheet (slice 1)
  takes the new width, position, title, key cap and button. Its pixel gate
  (P4: centre within 1 px of the window's centre) changes to the fixed top
  line, and its baseline is retaken, once this round is ratified.
- `.lk`, `.go`, `.fld` and the dim are shared with round 25's other scenes
  (keep-for's armed row, new key): they take the same styles.

## How it is shown (owner 124a)

`index.html`: one screen, the live scene HTML, one state at a time, the
switcher on top (arrow keys flip, `#scene-id` opens one) and one "Check:"
line per state, this round about the look. The fold mark keeps to the
margin right of the column so it never rules through a row.

## Capture

`python3 gen.py`; `node capture.mjs` → `shots/<state>.png`, the whole page
in a 1920 px window at scale 1. Seventeen shots, every one looked at. The
sheet states are 1000 px tall; the settings states run to 1180 px.

Fixed after looking: the dim hid the dashboard (lightened); people's names
were too heavy in bold mono (500); `No passkeys.` was lost in 11 px mono;
in `Add person` the two sides' labels did not line up; the fold line ruled
through a key's row (moved to the margin).

## Owner verdicts

None yet.
