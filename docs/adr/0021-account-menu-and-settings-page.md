# ADR-0021: Your account in the name-chip menu, the cage's settings on one page

**Status:** Accepted (owner decision 117a, 2026-11-30, on #276)
**Date:** 2026-11-30
**Relates to:** #276 (account screens), #49 (keep-for periods on a screen),
ADR-0016 (sign-in with gauntlet), ADR-0017 (the sign-in door), ADR-0018
(only pages that exist), ADR-0020 (the Visitors page), round 25
(`docs/design/concepts/round-25/`).

## Context

The server already serves every account job (gauntlet's routes under
`/api/auth/` and `/api/tokens`): change your password, set up and remove
second steps, list, add, change and remove people, make and revoke keys.
None had a screen, so each needed a hand-made request. The keep-for
periods (#49) had no screen either. Round 25 drew the same sixteen scenes
two ways: a menu with sheets, or one settings page showing one thing at a
time.

## Decision

1. **Your own account lives in the name-chip menu.** Its items are
   `Change password`, `Authenticator app · on|off`, `Passkeys · N`,
   `New recovery codes…` and `Sign out`. Each opens a sheet, the About
   dialog's, centred over the dimmed dashboard. Everyone who is signed in
   has the menu.
2. **Admins get `SETTINGS` at the end of the deck.** One page, one column,
   three sections in this order: `keep for`, `people`, `keys`. (Phone alerts became a fourth section in design round 32.) Each thing
   is a one-line row with its verbs on the right; a verb opens an inline
   row under its row, never a sheet. Someone who can only look has no
   `SETTINGS` entry and the page is refused to them.
3. **Two kinds of people on screen:** `admin` and `can only look`.
   Gauntlet's `user` and `viewer` both read `can only look`; new people
   are made `viewer`. Making or promoting an admin asks for your password
   and a code from your second step.
4. **Keys are read-only keys.** Agents get their own at enrolment and are
   not offered here. A key lasts one year unless `never` is chosen, and
   is shown once.
5. **What cannot be done says so.** The last admin cannot be removed or
   made `can only look`; you cannot remove or reset yourself. A quiet
   sentence stands where the verb would be; no disabled button.
6. **Keep for is three sentences** (alerts, sent mail, history). A period
   fixed on the host by its environment variable is plain text saying
   where it is set. Lowering one arms a confirm that says what will go.
7. **The look of a change.** Errors are ink text with `role="alert"`. A
   dangerous confirm is an outlined pill whose label states the
   consequence. The one row being changed carries the amber `--now` mark
   at its left edge. No new colour.
8. **A second step the server does not offer is not listed.** Passkey
   routes answer 404 unless `BIRDCAGE_PUBLIC_URL` is set; then the menu
   has no `Passkeys` item, and `docs/configuration.md` says how to turn
   them on. No dead item.
9. **Not in this decision:** sessions, sign-in history, unlock and held
   sign-ins (#189).
   *Note, 2026-12-27: unlock and held sign-ins are decided in #189; see
   the amendment in ADR-0016.*

The build ports from
`docs/design/concepts/round-25/direction-ax-menu-and-sheets.html`.
Dropped: one settings page for everyone with a list and a dossier
(direction AY).

## Consequences

- No new server route is expected; the screens call the routes that
  exist. Anything a screen turns up missing is filed, not worked round.
- `SETTINGS` joins the deck, which ADR-0018 kept it off until it existed.
  The deck's and the name-chip menu's pixel baselines move.
- The pixel gate gains the round's scenes: the menu, each sheet, the
  settings page at rest, one armed row, and what someone who can only
  look sees.
- The About sheet stops sending people to the host for these settings.
