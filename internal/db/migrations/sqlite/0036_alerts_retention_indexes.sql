-- Issue #49 (data retention), slice 1: the indexes the alert prune and its
-- timestamp probe read through, kept apart from 0035's column add so each
-- migration holds one lock-heavy step.
--
-- The age prune is an index-driven keyset batched delete over
-- (received_at, id) of unprotected alerts, ordered the same way, so each
-- batch seeks to its cursor and a run with nothing due reads nothing.
-- idx_alerts_prune is partial on protected = 0, the prune's own predicate:
-- protected old alerts are not in it and are never re-read by any run.
-- idx_alerts_bad_received_at holds only rows whose received_at is not
-- timestamp-shaped (normally none), so the per-run probe that logs them is
-- an index search, not a table scan. Its WHERE text must stay identical to
-- the probe's literal (timestampPattern in internal/store/retention_policy.go).
CREATE INDEX IF NOT EXISTS idx_alerts_prune ON alerts(received_at, id) WHERE protected = 0;
CREATE INDEX IF NOT EXISTS idx_alerts_bad_received_at ON alerts(received_at) WHERE received_at NOT LIKE '____-__-__T__:__:__%';
