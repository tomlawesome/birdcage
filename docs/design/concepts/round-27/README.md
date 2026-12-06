# Design round 27 — alert storage on screen (#49, slice 3c)

Date: 2026-12-01. One direction, AZ "storage line and notice", eight states.

## The problem

Slice 3b gives the server a size limit for alerts and a clean-up that removes
the least important old alerts when it is reached (ADR-0022). Nothing on
screen says so yet. The plan (design rev 4): a line in the status strip, and
notices. The notice is a new part of the screen.

## Format (owner 124a)

2026-12-01, answer 124a: one screen that works like the real app, with a
small switcher at the top to flip between states, one state at a time; next
to the switcher each state shows one short line saying what the owner is
asked to check in it. The owner's words: hard to see what they're supposed
to be checking. Before that, the same day: long scrolling pages of mock-up
pictures are "horrible".

So this round is one file, `index.html`. The switcher bar above the app is
mock-up controls, not part of the design. The address is `#<state>` or
`#<state>/settings`; left and right arrows step through the states. In the
app itself `THE CAGE` and `SETTINGS` in the rail, and `settings` and `hide`
in a notice, work.

## The ratified base, carried forward

Round 25 AX (ADR-0021) with round 26's wording. `gen.py` executes round 26's
generator without its file-writing part, so the chrome, the cage page, the
settings page and every style and word are the same code. Added: two rule
blocks (the strip item's two colours; the notice). Existing tokens only:
amber is `--now`, round 25's mark; red is `--alarm`. The strip also shows the
mail item the built app has (`mail ok · last 3 h ago`), so its real width is
judged.

Same data story: avery (admin), the sweep night of Fri 12 Sep. New figures:
a 20 GB limit for alerts (a quarter of an 80 GB disk), 2 GB for protected
alerts.

## The design

Three places, each with one job. Words are the operator's: "storage" and
"limit", never "budget".

- **The strip** gets one item after the mail item, only when there is
  something to know. Plain below the limit, amber when alerts have been
  removed or protected alerts are filling up, red when over the limit.
- **A notice**: one row at the top of the main column on every page, a 3 px
  mark at its left edge, a bold first sentence saying what happened, then what
  went and what to do, and links at the right. Only when alerts have been
  removed or space is running out. Amber notices have `hide` (this browser;
  the strip item stays, and the notice returns if the state gets worse). The
  red one cannot be hidden. One notice at a time, the most serious. On the
  settings page the notice has no `settings` link. Someone who can only look
  sees the strip item and the notice without the `settings` link.
- **Settings, keep for** always has the figure, in a row under
  `Alerts are kept for 180 days.`, with where the limit is changed. A second
  row for protected alerts appears only while they are being warned about.

## States

Words in `code` are exact.

| # | State | Strip | Notice | Settings row |
|---|---|---|---|---|
| 1 | Plenty of room (under 80%) | none | none | `Alerts use 1.2 GB of 20 GB.` |
| 2 | Getting close (from 80%) | `storage 86%` | none | `Alerts use 17.2 GB of 20 GB.` |
| 3 | Old alerts removed (state `trimming`) | amber `storage full · 41,200 removed` | amber | `Alerts use 18.0 GB of 20 GB. 41,200 removed since 14:02.` |
| 4 | 180 days not kept (state `keep period not held`) | amber `storage full · 180 days not kept` | amber | `Alerts use 18.0 GB of 20 GB. 312,000 removed since Tue 9 Sep.` |
| 5 | Over the limit (state `over budget`) | red `storage over limit` | red, no `hide` | `Alerts use 21.4 GB, over the 20 GB limit.` |
| 6 | Protected alerts 84% | amber `protected alerts 84%` | amber | adds `Protected alerts use 1.7 GB of 2 GB.` |
| 7 | Protected alerts over | amber `protected alerts over 2 GB` | amber | adds `Protected alerts use 2.1 GB, over 2 GB.` |
| 8 | Postgres, no limit (owner 120a) | none | none | `Alerts use 3.1 GB. No size limit.` |

Notices:

- 3: `Storage reached its 20 GB limit, so 41,200 old alerts have been removed since 14:02.`
  `They were self-tests, and port scans and login attempts from one-touch visitors. Each address's first alert of every day is kept.`
  Links `settings · hide`.
- 4: `Storage is full, and alerts are no longer kept for 180 days.`
  `312,000 removed since Tue 9 Sep. Everything old from one-touch visitors now goes; sweeps, repeats and inside addresses are kept. Raise the limit to keep more.`
  Links `settings · hide`. This is the wording for clean-up step 4; steps 5
  and 6 need their own second sentence.
- 5: `Alert storage is over its 20 GB limit and growing: 21.4 GB.`
  `Alerts from the last 24 hours are never removed, and they alone are over the limit. Raise the limit, or see who is sending them.`
  Links `visitors · settings`.
- 6: `Protected alerts use 1.7 GB of 2 GB.`
  `They are never removed automatically. Make sure the disk has room for them.`
- 7: `Protected alerts have passed 2 GB: 2.1 GB.`
  `Nothing is removed. Make sure the disk has room for them.`

Settings small print:

- rows 1 to 3, 6, 7: `When that is full, old alerts are removed before their 180 days, one-touch visitors first. Change the limit with BIRDCAGE_ALERTS_MAX_BYTES on the host.`
- row 4: `Not every alert reaches 180 days while storage is full. Change the limit with BIRDCAGE_ALERTS_MAX_BYTES on the host.`
- row 5: `Nothing more can be removed. Change the limit with BIRDCAGE_ALERTS_MAX_BYTES on the host.`
- protected row: `Nothing is removed at 2 GB; it is where this warning starts. Change it with BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES on the host.`
- row 8: `Set one with BIRDCAGE_ALERTS_MAX_BYTES on the host.`

## What the build needs that slice 3b does not store

- "Getting close" is not a stored state: the screen works it out as 80% or
  more of the limit, the figure the protected warning already uses.
- The count and the "since" time in states 3 and 4: rows removed since the
  state last left `ok`, and when that was. The audit rows hold the counts.

## Capture

`python3 gen.py`; `node capture.mjs [review-dir]` → `shots/<state>-cage.png`
and `shots/<state>-settings.png`, the app's screen alone, 1600 wide, scale 2.
With a review-dir the whole window, switcher included, at scale 1 (not
committed). Sixteen shots, every one looked at at scale 1.

Fixed after looking: the switcher was empty because its class names (`row`,
`cap`) were ones the app's styles already use; the notice broke `one-touch`
across two lines; a notice on the settings page linked to settings; the
protected row repeated the sentence above it. Checked: the strip's longest
item (`storage full · 180 days not kept`) fits beside the mail item and the
range chips; no notice runs past two lines; the settings page's extra rows
push nothing into anything.

## Owner verdicts

None yet.
