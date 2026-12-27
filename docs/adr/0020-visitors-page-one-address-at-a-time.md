# ADR-0020: The Visitors page shows one address at a time

**Status:** Accepted (owner decision 108, 2026-11-27, on #257)
**Date:** 2026-11-27
**Relates to:** #257 (Visitors page), ADR-0018 (only pages that exist),
ADR-0004 (the dashboard shell), round 20 (`docs/design/concepts/round-20/`).

## Context

ADR-0018 removed Visitors from the rail until it had a read API and said it
would return first, with its own design round. `GET /api/visitors` exists:
one entry per source address in the chosen range, newest last-seen first,
with kind, first and last seen, hits, hits per canary, services, what it
tried, what it said it was and whether it is still arriving. Round 20 asked
what a page of its own shows beyond the cage page's event rows.

## Decision

1. **A list and a dossier.** The page is two columns. Left: every address
   in the range, newest last-seen first — address, kind word, last seen (or
   "still arriving"), hits and a lane-coloured dot per canary touched. Right:
   the picked address's dossier — the address large, the cage page's own
   sentence for it, a four-lane picture (one lane per canary, in its colour)
   with a tick per hit across the range and the brink at the right edge, a
   facts grid (first seen, last seen, hits over how long, services, canaries
   with hits each, what it tried, what it said it was), then `raw lines`
   expanding in place under it as on the cage page.
2. **Two ways in, one click each.** The count in the cage page's status
   strip (`N visitors`) is a link; `VISITORS` returns to the rail under the
   cage and its canaries. Both keep the range chips as set. Audit log and
   settings stay off the rail (ADR-0018).
3. **Range and age.** The page uses the shell's range chips. When the range
   reaches back before the cage was enrolled, the picture hatches those
   days and marks the day the cage went up, so an empty left half is never
   read as a quiet one.
4. **The empty list** is a sentence in `--ok` saying nothing has touched a
   canary in the range and that this is the cage working, with where to
   look instead (widen the range; older is kept and the CLI reads the same
   API). No empty table.
5. **Nothing here acts.** The page reports; it blocks and clears nothing.
   What a visitor said it was is shown as a claim, never as identity.

The build ports from `docs/design/concepts/round-20/direction-ar-dossier.html`.
Dropped and kept as feature ideas: a sortable facts table (AQ) and a per-row
when strip on the cage's events (AS).

## Consequences

- The build adds no new API field of its own; paging uses `next_before`. The
  picture reads `enrolled_at` from `GET /api/canaries`.
  (Note, 2026-12-11: paging now uses `next_cursor` and `cursor=`, per #220;
  `next_before` stays one release.)
- The pixel gate gains the page's scenes: many addresses, one picked, empty.
- The cage page's status strip and rail change; their baselines move.
