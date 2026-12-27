-- Issue #235: the index the start of every retention run reads undecided alerts
-- through, kept apart from 0044's column add so each migration holds one
-- lock-heavy step.
--
-- It is partial on protected_decided = 0. Once the first run after the upgrade
-- has decided every row it is empty, so the hourly check reads nothing. It is
-- on received_at so marking goes oldest first, and so the disk budget can see
-- whether an undecided alert is old enough that it must remove nothing yet.
--
-- A plain CREATE INDEX for the reason 0036 gives (the runner applies each file
-- in one transaction): writes to alerts wait for the build, reads continue. It
-- runs once, at start-up, before the listeners open; a failure leaves the
-- migration unapplied and it is retried at the next start.
-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '10min';
-- squawk-ignore require-concurrent-index-creation
CREATE INDEX IF NOT EXISTS idx_alerts_undecided ON alerts(received_at, id) WHERE protected_decided = 0;
