# Design round 20 — the Visitors page (#257)

Date: 2026-11-27. The owner's verdict 85a (round 19, ADR-0018) took
Visitors, Audit log and Settings out of the chrome until each had a read
API, and said Visitors comes back first, with its own round.
`GET /api/visitors` exists (`internal/api/handlers.go`,
`internal/store/visitor.go`): one entry per address in the range, newest
last-seen first, with kind, first and last seen, hits, hits per canary,
services, what it tried, what it said it was, and `still_arriving`.

Letters run on from round 19's AP: AQ, AR, AS.

## The problem

#257 says what the page must do: an admin sees every address that has
touched a canary in the chosen range, newest first — what it tried,
which canaries, how often, when it was first and last seen; one click
from the cage page's status strip ("N visitors") and from the rail; read
from the API, so the page and the CLI see the same list.

The cage page's events (ADR-0004 §5) are already one row per visitor
with a sentence and a `raw lines` expander. The one call this round is:
**what does a page of its own show that the cage's event rows do not,
and how?** Three directions answer it; everything else is shared.

## The ratified base, carried forward

Round 19's generator is executed by `gen.py` without its file-writing
loop, so the shell (ADR-0004, round 6 M), the canary page (round 7 O)
and the reflow (ADR-0018) are the same code, not a redrawing. In
particular, unchanged:

- Identity: free chrome on the void, wordmark, range chips top right,
  sideways deck on the right edge, sentences as interface, colour as
  meaning (lane colours identify canaries, kind colours identify
  visitors, green means ok, amber only ever means "now"), mono for data
  and sans for prose.
- The reflowed column: words keep their size, sections follow in flow,
  the window scrolls (ADR-0018 §1). Every scene is 1600 wide with a
  dashed line where a 1000 px window ends.
- The event row: time, kind word with its glyph, sentence with the
  address in mono and lane-coloured dots for the canaries, pills only
  for things that work. `raw lines` opens in place under its row: the
  agent's own lines, time · canary · service · what (ADR-0018 §4).
- "the cage", everywhere; the deck lists the cage and its canaries; no
  glyph before the visitors count (ADR-0018 §2, §5).

No new colour this round.

## Shared by every direction

- **The way in.** Two, both one click: the count in the status strip
  (`4 visitors`, dotted-underlined as a link on the cage page; a chip
  like the range chips when the page is open) and `VISITORS` on the
  rail, set a little apart under the cage and its canaries. Both keep
  the range chips as set. The rail entry is the first page on the deck
  since round 19 pruned it, and the only one until the audit log and
  settings have read APIs.
- **The words at the top.** The same grp line, hero sentence and
  paragraph on every direction: `visitors · fri 12 sep · 14 d · 4
  addresses · newest first`; "Four addresses in a fortnight — one is
  walking the cage right now."; what the list is and that nothing here
  blocks or clears.
- **Order.** Newest last-seen first, as the API returns it. Paging by
  `next_before` when a range holds more than the API's page: an
  `older ▸` pill under the last row. Not drawn — the data story never
  reaches it — but recorded here so the build does not invent a second
  mechanism.
- **90 days and the cage's age.** The cage was enrolled on Wed 12 Aug
  (the audit log's "enrolment provisioned"). At 90 d, fifty-nine of the
  days are before the cage existed: every time strip hatches them and
  marks the day the cage went up, so an empty left half is never read
  as a quiet one.
- **The empty list** is a sentence, not a table with no rows: "No
  address has touched a canary in fourteen days." in `--ok`, why that is
  the cage working, and where to look instead (widen the range; older
  than 90 days is kept and the CLI reads it from the same API).
- **Clients.** What a visitor said it was (`latest_client`) is shown as
  "said it was", never trusted as identity.

## Directions

| Letter | Name | What is different |
|-------:|------|-------------------|
| AQ | **The register** · facts in columns | One line per address, the facts in columns under a header row: last seen, address, kind, canaries with hits per canary, hits, first seen, what it tried (three, then "+N more") and what it said it was. The kind bar and `raw lines` are the event row's. Scannable; sortable by the build later without a redesign. |
| AR | **One address at a time** · list and dossier | A compact list on the left (address, kind, last seen, hits, dots); the picked address's dossier on the right: the address large, the cage page's sentence, a four-lane picture of *which canary, when, how often* across the range with the brink at the right edge, the facts in a grid, then `raw lines`. Deepest per address; one address at a time. |
| AS | **The rows, continued** · the cage's events with their facts | The cage page's event rows verbatim, so the two pages are the same rows; each grows a second line of facts (first, last, dots with counts, services, tried, said it was) and a small linear *when* strip at the right, the brink at its right edge. The cage page shows the newest few of these; this page shows them all. |

Recommendation: **AS** for the page the issue describes — it keeps the
cage and visitors pages the same object seen at two depths, which is
what "one click from the status strip" promises — with AR's four-lane
picture as the feature idea to carry into a per-address view later (the
API already has everything it needs). AQ is the right shape if the owner
wants the page to be a working table first and a report second.

## Scenes

Every direction proves the same four, in `direction-<letter>-*.html`,
ids `<letter>-night`, `-ninety`, `-quiet`, `-wayin`:

1. **The sweep night, 14 d.** Four addresses; the sweep's `raw lines`
   open. The repeat's `already blocked` statement is kept from round 19.
2. **The whole life of the cage, 90 d.** Eight addresses, the four from
   the fortnight on top unchanged; the strips hatch the days before 12
   Aug. AR picks the oldest, 203.0.113.250, to show a dossier that is
   not the sweep.
3. **The quiet day.** Nothing to list.
4. **The way in.** The cage page with the status-strip count and the
   rail entry ringed: identical in every direction.

## Data story

Rounds 1–7 and 19, unchanged: the sweep night Fri 12 Sep 22:04:31
(203.0.113.42 walking all four canaries; 198.51.100.7 on canary-iot
:445 every twenty minutes; 192.0.2.23 from inside on canary-lan :80;
192.0.2.88 anonymous ftp on canary-srv once); the quiet day Sat 5 Sep;
admin avery. Added for the 90-day scene, all inside the cage's life
(enrolled Wed 12 Aug 09:45) and all documentation-range addresses:

- 198.51.100.77 · one touch · read the canary-guest telnet banner once,
  Mon 24 Aug 02:12.
- 203.0.113.9 · sweep · twelve ssh tries across canary-lan, -srv and
  -guest in thirteen minutes, Wed 19 Aug 23:40–23:52, router and camera
  defaults, `SSH-2.0-Go`.
- 192.0.2.140 · from inside · mysql root with no password on canary-srv,
  three times in 31 s, Thu 13 Aug 10:05, `MySQL Workbench 8`.
- 203.0.113.250 · repeat · canary-lan :22, 46 knocks over six days from
  Wed 12 Aug 14:02 (five hours after enrolment) to Tue 18 Aug, `libssh
  0.9`.

What each address tried and what it said it was are invented to fit the
existing sentences (libssh2 1.11 for the sweep, Firefox for the inside
browse, curl for the anonymous ftp, Windows SMB2 for the repeat).

Dataviz validator (`validate_palette.js`, dark, surface `#06080e`): the
lane palette passes all five checks; the kind palette passes CVD
separation (worst adjacent ΔE 10.7), the normal-vision floor (16.0),
chroma and contrast, and fails only the lightness band — the four kind
colours sit brighter than the band wants. They are ADR-0004's, every
kind mark carries its word and glyph, and no colour changes this round.

## Capture

`python3 gen.py`; `node capture.mjs` → `shots/<scene>.png`. Twelve
shots, all inspected. Fixed this round: AS's facts line collided with
round 19's canary-page `.facts` grid and rendered as two columns
(renamed); the per-address strips drew the brink over the sweep's ticks,
so a visitor seen only in the last minutes showed nothing (ticks now sit
on the brink); the "way in" rings missed their targets; the fold label
sat on the (i) button; AS's kind bars fell to the scene's left edge
under the reflow's static rows; "5 days · 6 days" on the repeat row.

## Owner verdicts

- 2026-11-27, decision 108: direction AR, "One address at a time".
  AR is accepted: the build ports from `direction-ar-dossier.html`
  (list on the left, the picked address's dossier on the right with the
  four-lane when picture, the facts grid and raw lines). AQ (the
  register) and AS (the rows, continued) are dropped; AQ leaves behind
  the idea of a sortable facts table, AS the per-row when strip, both
  as feature ideas for later. The shared proposals (the two ways in,
  newest last-seen first, hatched pre-enrolment days, the empty list as
  a sentence) go with AR. Recorded in
  `docs/adr/0020-visitors-page-one-address-at-a-time.md`.
