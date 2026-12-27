-- Issue #235: alerts gains protected_decided, which says whether a binary that
-- knows the protected rule (0035) has decided this row. protected = 0 alone
-- cannot say: it is both "decided, not protected" and "stored by a binary that
-- does not set the mark", and the second kind must not be removed, by age or by
-- size, before it is decided.
--
-- 0 is what an older binary's column-listing INSERT leaves, before an upgrade
-- or during a rollback. store.InsertAlertIfNew always writes 1.
-- store.BackfillProtectedAlerts decides every row still at 0, in batches, at
-- the start of every store.RunRetention, before any alert is removed by age;
-- the disk budget (store.RunDiskBudget) leaves rows at 0 alone.
-- A row at 1 is never decided again, so issue #49's "never recomputed" holds.
--
-- Standard pattern: expand, then backfill, with the state on the row rather
-- than in one database-wide flag. Right after this migration every row is 0,
-- so the first run checks them all once; it only ever adds a mark.
--
-- NOT NULL DEFAULT 0, as 0035: a rolled-back binary's INSERT keeps working.
-- A constant default is metadata-only on Postgres 11 and later: no table
-- rewrite, only a brief ACCESS EXCLUSIVE lock.
-- Forward-only; a manual DROP COLUMN (after dropping 0045's index) undoes it.
--
-- One lock-heavy step per migration: the index is built in
-- 0045_alerts_undecided_index.sql.

-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';
ALTER TABLE alerts ADD COLUMN IF NOT EXISTS protected_decided BIGINT NOT NULL DEFAULT 0;
