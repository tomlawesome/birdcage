-- Issue #49 (data retention), slice 3c-1: the clean-up episode, what the
-- dashboard's "removed since 14:02" counts from (C1 to C7).
--
-- Standard pattern: a per-episode counter opened on first occurrence and
-- closed on recovery (an incident's start time, count and resolve).
--
-- episode_started_at is when the episode opened (RFC 3339, UTC); empty text
-- means no episode is open. episode_removed counts the rows removed since
-- then (audit rows written plus the ledger); episode_max_step is the highest
-- clean-up step reached. A run's first state write opens one; the check that
-- writes 'ok' closes it, leaving the two counts until the next one opens.
--
-- Backfill (C7): a database whose state is not 'ok' is in an episode that
-- began, at the latest, at its last run; its count is the ledger not yet
-- reported. A separate migration from 0039, which test hosts already hold.
ALTER TABLE alert_prune_state ADD COLUMN episode_started_at TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_prune_state ADD COLUMN episode_removed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_prune_state ADD COLUMN episode_max_step INTEGER NOT NULL DEFAULT 0;

UPDATE alert_prune_state SET
    episode_started_at = last_run_at,
    episode_removed = (SELECT COALESCE(SUM(CAST(value AS INTEGER)), 0)
                       FROM json_each(CASE WHEN unreported_removed = '' THEN '{}' ELSE unreported_removed END)),
    episode_max_step = last_step
WHERE id = 1 AND state <> 'ok';
