-- Issue #60: each phone alert channel's last results, so a restart (every
-- upgrade is one) does not clear the notice that alerts are failing.
--
-- One row for each channel, 'ntfy' or 'apprise', written after each alert or
-- test the channel is done with. Times are RFC 3339, UTC. A NULL is not
-- known yet; a NULL last_failure_status means the server gave no answer.
-- failing_since is the first failure since the last success, NULL while the
-- latest send succeeded. last_failure_reason is a fixed code of
-- internal/phonealert, never an error's text or anything secret.
-- revision is the row's version: it goes up by one on every save, and a save
-- lands only if the writer holds the stored one, so results are ordered by it
-- and not by wall time.

-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';

CREATE TABLE IF NOT EXISTS phone_alert_state (
    channel             TEXT NOT NULL PRIMARY KEY,
    last_success_at     TEXT,
    last_failure_at     TEXT,
    last_failure_reason TEXT,
    last_failure_status BIGINT,
    failing_since       TEXT,
    revision            INTEGER NOT NULL
);
