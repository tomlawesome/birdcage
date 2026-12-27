# ADR-0022: The alert disk budget: whole rows, a running total, a one-minute timer

**Status:** Accepted (design rev 4, 2026-12-01, on #49)
**Date:** 2026-12-01
**Relates to:** #49 (data retention), slice 3a (the running total,
`alert_storage`), ADR-0021, `docs/configuration.md` ("Keeping the alerts under
a disk budget").

## Context

The keep periods (#49 slice 1) remove alerts by age. A flood inside one keep
period can still fill the disk. Design rev 3 (2026-11-27) set an order in which
alerts go when a size budget is passed. Rev 4 re-measured it (SQLite, through
the real ingest path, 100,000 rows from the repository's OpenCanary fixtures)
and found three things under it did not hold. The order itself stands (owner
107a: least important first; 109a and 111a: protected alerts are never removed
or trimmed).

## Decision

1. **Whole rows only; detail is never trimmed.** Rev 3's steps 1 and 4 removed
   only the detail and kept the row. Measured, that frees nothing on SQLite (the
   file's used pages did not change), the detail is under half a row (348 of 730
   bytes), and the column cannot be set to NULL without rebuilding the table.
   There is no "payload removed" state.
2. **The size is a running total the database keeps**, the same on both
   engines (slice 3a): a one-row summary kept by triggers (a counter cache),
   counted as rows x 400 + detail bytes, protected and unprotected apart.
   Rev 3 measured SQLite's used pages and Postgres's relation size; the
   Postgres figure never goes down after a delete, so the clean-up would never
   see itself succeed. The total is exact, costs one read, and counts every path
   that adds or removes an alert.
3. **A one-minute timer in the server, not the ingest path.** Rev 3 ran the
   clean-up "in the ingest transaction"; no such transaction exists. The check
   runs beside the hourly age-based run and never slows ingest. Under the
   budget it is one read and no write.
4. **What a row is, is decided when the clean-up reads it**, in Go, from the row
   itself, with the visitor list's own functions (`triedForFound`, `isInside`,
   `isSweep`, `isRepeat`). No new column on `alerts`, nothing to backfill. Each
   step keeps a stored cursor (the last `received_at` and id it judged, in
   `alert_prune_cursors`), moved in the same transaction as the batch's deletes,
   so a run reads only rows it has not judged and a kill leaves no half batch.
5. **A burst alone does not earn a later step.** Otherwise the size of a flood
   would protect the flood. A sweep (two canaries in 15 minutes) or a repeat
   (one canary on three UTC days) does, and once an address has earned either it
   keeps it: `alert_source_marks`, never removed.
6. **Rev 3's "a key that moved in the last hour is live" rule is dropped.** A
   fold row counts only for its own 60 seconds, so no row older than 24 hours
   can have moved in the last hour; the 24-hour rule covers it.

The order, oldest first within a step, each step used up before the next, a run
ending at 90% of the budget (high and low watermarks), nothing under 24 hours
old, nothing protected and nothing not yet checked for protection
(`protected_decided = 0`, #235) ever removed (all three conditions in every
DELETE statement itself, beside B33's timestamp condition):

1. synthetic rows;
2. outside one-off addresses, nothing tried, except each address's first row of
   each UTC day and rows carrying a count;
3. the same, where something was tried;
4. what 2 and 3 left;
5. outside addresses marked sweep or repeat, in the same three passes;
6. every unprotected row left (inside addresses; rows earlier steps passed).

From step 4 the keep period is no longer being held and the state says so. If
every step is used up and the size is still over, nothing more is removed,
writing continues, and the state is `over budget` (owner 111a).

Patterns: high and low watermarks (journald, Elasticsearch disk watermarks);
priority-tiered retention (Arkime, Prometheus); batched deletes in short
transactions with a stored keyset cursor (the age-based clean-up's shape).

**Record.** A run that removed anything writes one `alerts.size_pruned` audit
row in the transaction of its last batch (or, when the 20-second limit ends the
run, in one small closing transaction). The state the screen will need is one
row, `alert_prune_state` (last run, last step, `ok`, `trimming`, `keep period
not held`, `over budget`, the protected-store level). Going over budget with
nothing left to remove, or while the clean-up is waiting for unchecked alerts,
writes `alerts.budget_exceeded` and a WARN, once a day while it lasts. Protected
alerts are warned about at 80% and 100% of their own size setting
(`alerts.protected_store_warning`), never removed. On Postgres the batches of two
server processes take turns through one advisory lock.

**Settings.** `BIRDCAGE_ALERTS_MAX_BYTES` (SQLite default: a quarter of the disk
the database file is on, at least 512 MB; Postgres: no default, the budget is
off until set, because the server cannot see a Postgres server's disk; owner
120a) and `BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES`
(a tenth of the budget, at least 128 MB; 0 when the budget is off, so no
protected-store warnings and no band unless it is set).

## What this replaces in rev 3

Detail-only trimming and its "payload removed" state; measuring the engine's
file or relation size; running inside the ingest transaction; the burst as a
reason to keep a row; the "moved in the last hour" rule.

## Consequences

- Space freed on SQLite is reused inside the file, not given back: the file
  settles at its peak. The budget counts data held, not file size.
- Per-row figure on Postgres is not yet measured; the 400-byte overhead is the
  SQLite measurement.
- The Postgres default budget is none (owner 120a): the start-up line says the
  budget is off.
- The route (`GET /api/storage`) and the dashboard storage item and band exist
  (slice 3c); the work also shows in the audit log and the server log.
- The route also sends `removed_step`: the highest clean-up step reached in
  the open episode, null when none is open, as `removed` and `removed_since`
  are. The keep-broken band words what is still kept at that step (4: sweeps,
  repeats and inside addresses; 5: inside addresses; 6, or anything else:
  only protected alerts and the last 24 hours), and its hide key carries the
  step, so a hidden band comes back when a later step is reached (audit #292,
  P-F4, owner 14a).
- The budget, and so the `over` state, counts unprotected alerts only;
  protected alerts have their own limit. The over band says so (P-F5).

## Addendum: the review of the first build (rules B23 to B38, 2026-12-01)

Measured on 216,000 rows of one address (30 days, 5 rows a minute), the first
build held the one SQLite connection for seconds: the first-of-the-day check
sat in the page read and cost 1.5 s for ten rows, and judging an address read
all its rows in one statement. What changed, inside the same design:

- **Every statement is bounded.** No page or DELETE returns more than 500 rows,
  no judge page more than 1,000, each found by an index seek from its cursor
  (new index `idx_alerts_source_day ON alerts(source_ip, substr(received_at, 1,
  10), id)`, an expression index for a range seek; 500 rows in 1 ms against
  1.5 s). Each runs under a deadline (default 5 s) and a statement that passes
  it fails the batch.
- **The first-of-the-day check is a guard condition in the DELETE itself**, as
  the 24-hour and protected guards are, so it holds whatever changed since the
  read; the page read filters only on what its index holds and skips what the
  stage does not take in Go.
- **A batch is optimistic concurrency**: read and judge outside any
  transaction, then one short transaction takes the lock, checks the stored
  cursor is the one read (otherwise it writes nothing and starts again), deletes
  and moves the cursor.
- **Judging is keyset pages of at most 1,000 rows** in `(UTC day, id)` order,
  each its own statement with the connection released between pages, on the
  first and last hit per canary and 10-minute span (the same `isSweep` and
  `isRepeat` answer the same on those points), stopping at the first yes.
- **A count ledger, committed with each batch and drained by the audit row** (a
  transactional outbox): `alert_prune_state.unreported_removed` and
  `unreported_before`. Rows removed equal the audit rows plus the ledger at every
  instant, a kill included. A failed or cancelled run makes one closing attempt;
  the next minute's check writes what is left, marked incomplete. Slice 2b's
  start row is not used: it cannot say how many rows went after a kill.
- The budget check waits for the totals recount; rows whose `received_at` is not
  a timestamp are never removed; the last step reported is the step of the last
  batch executed; the disk size on Linux is blocks times fragment size.

## Addendum: alerts not yet checked for protection (#235, 2026-12-27)

An alert stored by an older version carries no decision on whether it is
protected until the hourly run has checked it. The DELETE never removes such a
row. That alone is not enough: the stored cursors only move forward, so a run
that walked past unchecked rows would never come back for them in their own
step, and the order would collapse to oldest first. A run that stopped at the
oldest unchecked row instead (the first build) emptied every step on the older
part while less valuable rows sat untouched on the newer part. So the clean-up
fails closed: while any alert older than 24 hours is unchecked, a check that
finds the size over the budget starts no run and moves no cursor. It sets the
state to `over budget` and writes `alerts.budget_exceeded` and a WARN saying it
is waiting, at once and once a day while it lasts. If checking keeps failing,
nothing is removed by size and the disk can fill; the hourly ERROR for the
failed check says why.
