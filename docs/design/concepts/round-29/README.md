# Design round 29 — alert storage, bolder and calmer (#49, slice 3c)

Date: 2026-12-01. One direction, BA "gauge and band", eight states. It
redraws round 27 (AZ) after the owner's verdict on it.

## The verdict this round answers

Owner, 2026-12-01, on round 27: "storage close to limit should be bolder and
again I think this could be more elegant."

## Format (owner 124a)

One file, `index.html`: one screen that works like the app, a switcher on
top, one state at a time, a `Check:` line per state. The switcher bar is
mock-up controls, not part of the design. The address is `#<state>/<page>`,
with `/quiet` added for the quiet item; left and right arrows step through
the states. In the app `THE CAGE` and `SETTINGS` in the rail, the storage
item in the top bar, and `settings` and `hide` in the band, work.

## The ratified base, carried forward

Round 25 AX (ADR-0021) with round 26's wording, by executing round 26's
generator as round 27 did. Round 27's eight states, data story (avery, the
sweep night of Fri 12 Sep, a 20 GB limit, 2 GB for protected alerts), the
Settings sentences and their small print are carried over word for word.
Existing tokens only: amber is `--now`, red is `--alarm`.

## What changed from round 27, and why

- **A gauge.** One small bar that fills towards the limit, drawn the same way
  in the top bar (44 px) and in Settings (220 px, right of the figure, with a
  tick at 80% where the warning starts). Over the limit it is full with the
  limit marked inside it. Round 27 said everything in words; the gauge lets
  the top bar say less and still show more.
- **Getting close is a warning now.** From 80% the top-bar item is amber with
  its gauge, and there is a band. Round 27 showed plain grey `storage 86%`
  and nothing else.
- **The notice became a band.** One line directly under the top bar, edge to
  edge, tinted, with round 25's 3 px mark at the window's left edge and the
  links under the top bar's right end. It belongs to the top bar, not to the
  page, so it sits the same on every page. Round 27's notice was a paragraph
  of up to two lines inside the page column, above the page's own heading.
- **Shorter words.** Every band is one line at 1600. The top-bar item for
  "old alerts removed" is `storage full`; the count is in the band and in
  Settings. State 4's band lost one clause.
- **The top-bar item goes to Settings** when pressed.

Kept: amber bands have `hide` (this browser; the item stays), the red one
does not; one band at a time, the most serious; no `settings` link on the
Settings page; someone who can only look sees the item and the band without
the `settings` link.

## States

| # | State | Top bar | Band | Settings gauge |
|---|---|---|---|---|
| 1 | Plenty of room (under 80%) | none (quiet: `storage ▭ 6%`) | none | grey, 6% |
| 2 | Getting close (from 80%) | amber `storage ▭ 86%` | amber | amber, 86% |
| 3 | Old alerts removed | amber `storage ▭ full` | amber | amber, 90% |
| 4 | 180 days not kept | amber `storage ▭ full · 180 days not kept` | amber | amber, 90% |
| 5 | Over the limit | red `storage ▭ over limit` | red, no `hide` | red, over |
| 6 | Protected alerts 84% | amber `protected ▭ 84%` | amber | second row amber, 84% |
| 7 | Protected alerts over | amber `protected ▭ over 2 GB` | amber | second row amber, over |
| 8 | Postgres, no limit | none (quiet: `storage 3.1 GB`) | none | no gauge |

Bands (bold sentence first):

- 2: `Alert storage is 86% full: 17.2 GB of 20 GB.` `When it is full, old alerts are removed before their 180 days, one-touch visitors first.` Links `settings · hide`. New.
- 3: `Storage is full, so 41,200 old alerts have been removed since 14:02.` `They were self-tests, and port scans and login attempts from one-touch visitors. Each address's first alert of every day is kept.`
- 4: `Storage is full, and alerts are no longer kept for 180 days.` `312,000 removed since Tue 9 Sep; sweeps, repeats and inside addresses are kept. Raise the limit to keep more.`
- 5, 6, 7: as round 27.

## Still open: states 1 and 8

The owner has not decided whether the top bar shows storage when all is well.
The page shows nothing there, and the `Quiet item` button in the switcher
shows the other choice: `storage ▭ 6%` in the top bar's own grey, and
`storage 3.1 GB` with no gauge where there is no limit. In `gen.py` it is the
sixth field of a state, so the build can take either.

## Capture

`python3 gen.py`; `node capture.mjs` → `shots/<state>-<page>.png`, the whole
window with the switcher, 1600 wide, scale 1; `-quiet` for states 1 and 8.
Eighteen shots, every one looked at.

Fixed after looking: the top-bar gauge was 36 px, where 86% and full looked
alike; it is 44 px. Checked: the longest top-bar item (state 4) fits beside
the mail item and the range chips; no band wraps; the Settings gauge lines
up with the `change` links' column; nothing below moves except down by the
band's height.

## Owner verdicts

None yet.

## Addendum 2026-12-06: band words by clean-up step (audit #292, P-F4, P-F5)

Owner decision 14a. The mock-up and `gen.py` are unchanged; the build adds
these words beside them. State 4's rest named sweeps and repeats as kept at
every step, which is false once clean-up reaches step 5 or 6 (P-F4). The
route now sends `removed_step`, and state 4's rest follows it:

- step 4: `…; sweeps, repeats and inside addresses are kept. Raise the limit to keep more.` (as above)
- step 5: `…; inside addresses are kept. Raise the limit to keep more.`
- step 6, or a missing or unknown step: `…; only protected alerts and the last 24 hours are kept. Raise the limit to keep more.`

The hide key carries the step (`keep-broken@{since}@{step}`), so a hidden
band comes back when a later step is reached.

State 5's rest left open whether protected alerts count towards the limit
(P-F5); they do not. It now reads: `Protected alerts are not counted in this
limit. Alerts from the last 24 hours are never removed, and they alone are
over it. Raise the limit, or see who is sending them.`
