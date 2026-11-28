-- Issue #49 (data retention), slice 1: alerts gains protected, the sticky
-- mark that keeps an alert out of the age-based prune. The rule that sets
-- it is store.ProtectedAlert; ingest computes it once, at insert
-- (internal/ingest/batch.go), and nothing ever recomputes it, so a later
-- BIRDCAGE_INTERNAL_RANGES change or a prune never removes a mark.
--
-- Standard pattern: expand, then backfill. The column is the expand step
-- (default 0). Alerts stored before it are marked by a one-off backfill in
-- batches (store.BackfillProtectedAlerts), which store.RunRetention runs
-- before its first prune; it needs the parsed BIRDCAGE_INTERNAL_RANGES,
-- which SQL here cannot see.
--
-- NOT NULL DEFAULT 0, as 0016_alerts_synthetic.sql: INTEGER 0/1 rather
-- than a boolean type, and a rolled-back binary's column-listing INSERT
-- keeps working. A constant default is metadata-only on
-- Postgres 11 and later: no table rewrite, only a brief ACCESS EXCLUSIVE lock. Forward-only; a manual DROP COLUMN undoes it.
--
-- Indexes: the age prune is an index-driven keyset batched delete over
-- (received_at, id) of unprotected alerts, ordered the same way, so each
-- batch seeks to its cursor and a run with nothing due reads nothing.
-- idx_alerts_prune is partial on protected = 0, the prune's own predicate:
-- protected old alerts are not in it and are never re-read by any run.
-- idx_alerts_bad_received_at holds only rows whose received_at is not
-- timestamp-shaped (normally none), so the per-run probe that logs them is
-- an index search, not a table scan. Its WHERE text must stay identical to
-- the probe's literal (timestampPattern in internal/store/retention_policy.go).
-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '10min';
ALTER TABLE alerts ADD COLUMN IF NOT EXISTS protected INTEGER NOT NULL DEFAULT 0;
-- The migration runner applies each file in one transaction, which rules out
-- CREATE INDEX CONCURRENTLY; 0030_retention_indexes.sql builds its indexes the
-- same plain way. The build blocks alerts writes for its duration, bounded by
-- the timeouts above (a failure leaves the migration unapplied, retried at the
-- next start). It runs once, at start-up, before the listeners open.
-- squawk-ignore require-concurrent-index-creation
CREATE INDEX IF NOT EXISTS idx_alerts_prune ON alerts(received_at, id) WHERE protected = 0;
-- squawk-ignore require-concurrent-index-creation
CREATE INDEX IF NOT EXISTS idx_alerts_bad_received_at ON alerts(received_at) WHERE received_at NOT LIKE '____-__-__T__:__:__%';
