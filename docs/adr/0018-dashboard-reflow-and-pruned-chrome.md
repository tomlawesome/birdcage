# ADR-0018: The dashboard reflows, and its chrome offers only pages that exist

**Status:** Accepted (owner verdicts 2026-11-24 on #168: 84 "Reflow", 85a, 86a)
**Date:** 2026-11-24
**Relates to:** #168 (dashboard feels unfinished), ADR-0004 (the dashboard
shell and its palette), round 19 (`docs/design/concepts/round-19/`).

## Context

Every page was drawn on a fixed 1600x1000 canvas with scrolling turned off,
so any smaller window clipped it. The rail and tabs offered Visitors, Audit
log and Settings pages that did not exist, several buttons did nothing, and
a new install showed an almost blank screen.

## Decision

1. **Reflow.** Below 1600x1000 the page becomes a fluid column and the
   window scrolls. Words keep their size; the band is redrawn at the
   window's width; tiles wrap to two columns. Scaling the whole page was
   rejected: below about 1100 wide the type is too small to read.
2. **Only pages that exist.** The tab row goes. The rail lists the cage and
   its canaries. Visitors, Audit log and Settings return only once each has
   a read API, each with its own design round; Visitors comes first.
3. **The empty install.** The band's axis and brink are drawn with no
   lines, with three numbered steps and their commands (the two addresses,
   the advertise host, `birdcage agent enrol`). No tiles or state history
   when there is nothing to show. Status strip `NOTHING ENROLLED`; footer
   "the cage is empty, not quiet".
4. **Buttons.** "run the self-test now" and "mark as maintenance" are real
   (#227). "raw lines" expands in place under its row. "lookback in
   mikroview" stays behind `MIKROVIEW_LINKS_LIVE`. "which device?" and
   "clear with a note" are not drawn until wired. The (i) button opens an
   about sheet: version, image digest, how to read the page, and where
   visitors, the audit log and settings live today.
5. **Naming.** "the cage" everywhere; the rail never says THE TRACE. The
   visitors glyph is dropped; the count reads `0 visitors`.

The build ports from `docs/design/concepts/round-19/direction-ap-reflow-pruned.html`.

## Consequences

- The pixel gate's scenes need new baselines for the reflowed layout.
- Admins read the audit log and settings from the command line until their
  pages exist.
