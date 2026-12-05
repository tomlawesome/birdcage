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
-- Every write of them is made under the budget's advisory lock.
--
-- Backfill (C7): a database whose state is not 'ok' is in an episode that
-- began, at the latest, at its last run; its count is the ledger not yet
-- reported. A separate migration from 0039, which test hosts already hold.

-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '10min';

ALTER TABLE alert_prune_state ADD COLUMN IF NOT EXISTS episode_started_at TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_prune_state ADD COLUMN IF NOT EXISTS episode_removed BIGINT NOT NULL DEFAULT 0;
ALTER TABLE alert_prune_state ADD COLUMN IF NOT EXISTS episode_max_step BIGINT NOT NULL DEFAULT 0;

UPDATE alert_prune_state SET
    episode_started_at = last_run_at,
    episode_removed = (SELECT COALESCE(SUM(e.value::bigint), 0)
                       FROM jsonb_each_text(COALESCE(NULLIF(unreported_removed, ''), '{}')::jsonb) AS e),
    episode_max_step = last_step
WHERE id = 1 AND state <> 'ok';
