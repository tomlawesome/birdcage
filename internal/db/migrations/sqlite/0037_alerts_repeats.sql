-- Issue #49 (data retention), slice 2: alerts gains repeats and
-- last_received_at, so one row can stand for a run of repeated events.
-- Ingest stores the first few events of a key whole and folds the rest into
-- the counter row (internal/ingest/fold.go): repeats goes up by one and
-- last_received_at is set to the folded event's receive time.
--
-- repeats is how many events the row stands for: 1 for every row stored
-- before this migration and for every row nothing was folded into.
-- last_received_at is NULL until an event is folded into the row; it is
-- stored as received_at is (RFC 3339, UTC).
--
-- Standard pattern: expand only. Both columns are additive and old rows read
-- correctly with the defaults, so there is no backfill. NOT NULL DEFAULT 1,
-- as 0035's protected: a rolled-back binary's column-listing INSERT keeps
-- working. No index: the fold is an update by (instance_id, event_id), which
-- the unique index already serves. Forward-only; a manual DROP COLUMN undoes
-- it.
ALTER TABLE alerts ADD COLUMN repeats INTEGER NOT NULL DEFAULT 1;
ALTER TABLE alerts ADD COLUMN last_received_at TEXT;
