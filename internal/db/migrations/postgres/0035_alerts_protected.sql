-- Issue #49 (data retention), slice 1: alerts gains protected, the sticky
-- mark that keeps an alert out of the age-based prune. The rule that sets
-- it is store.ProtectedAlert; ingest computes it once, at insert
-- (internal/ingest/batch.go), and nothing ever recomputes it, so a later
-- BIRDCAGE_INTERNAL_RANGES change or a prune never removes a mark.
--
-- Standard pattern: expand, then backfill. This migration only expands
-- (the column, default 0). Alerts stored before it are marked by a
-- one-off backfill in batches (store.BackfillProtectedAlerts), which
-- store.RunRetention runs before its first prune; it needs the parsed
-- BIRDCAGE_INTERNAL_RANGES, which SQL here cannot see.
--
-- NOT NULL DEFAULT 0, as 0016_alerts_synthetic.sql: INTEGER 0/1 rather
-- than a boolean type, and a rolled-back binary's column-listing INSERT
-- keeps working. A constant default is metadata-only on Postgres 11 and
-- later: no table rewrite, only a brief ACCESS EXCLUSIVE lock. Forward-only;
-- a manual DROP COLUMN undoes it. No index: the prune reads alerts through
-- idx_alerts_received_at and filters.
-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';
ALTER TABLE alerts ADD COLUMN IF NOT EXISTS protected INTEGER NOT NULL DEFAULT 0;
