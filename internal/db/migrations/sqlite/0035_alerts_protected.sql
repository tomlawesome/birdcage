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
-- keeps working. Forward-only; a manual DROP COLUMN undoes it.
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
ALTER TABLE alerts ADD COLUMN protected INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_alerts_prune ON alerts(received_at, id) WHERE protected = 0;
CREATE INDEX IF NOT EXISTS idx_alerts_bad_received_at ON alerts(received_at) WHERE received_at NOT LIKE '____-__-__T__:__:__%';
