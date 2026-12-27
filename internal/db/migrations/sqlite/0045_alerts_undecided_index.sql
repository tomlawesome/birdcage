-- Issue #235: the index the start of every retention run reads undecided alerts
-- through, kept apart from 0044's column add so each migration holds one
-- lock-heavy step.
--
-- It is partial on protected_decided = 0. Once the first run after the upgrade
-- has decided every row it is empty, so the hourly check reads nothing. It is
-- on received_at so marking goes oldest first, and so the disk budget can ask
-- for the oldest undecided alert, which it never goes past.
CREATE INDEX IF NOT EXISTS idx_alerts_undecided ON alerts(received_at, id) WHERE protected_decided = 0;
