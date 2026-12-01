-- Issue #49 (data retention), slice 3b: what the alert disk budget keeps
-- between runs (ADR-0022).
--
-- alert_source_marks: outside addresses that have earned a later clean-up
-- step by sweeping (two canaries in 15 minutes) or repeating (one canary on
-- three UTC days). A mark is never removed: deleting the rows that earned it
-- does not lower it.
--
-- alert_prune_cursors: one row per clean-up step (and per pass of step 5),
-- the last (received_at, id) it judged, so a run reads only what it has not
-- judged yet. The cursor moves in the same transaction as the batch's deletes.
--
-- alert_prune_state: one row, the state the screen will need: when the last
-- run began, the last step it reached, the state word, the protected-store
-- warning level, and when each warning was last written (empty text = never).
-- It also holds the count ledger (B30): unreported_removed is a JSON object of
-- clean-up step to rows removed and not yet in an audit row (empty text when
-- none), and unreported_before the counted size before the first of them. A
-- batch adds to it in its own transaction; writing the audit row reports it
-- and empties it in one transaction, so a kill loses no count (a transactional
-- outbox).
--
-- idx_alerts_prune_synthetic serves step 1, which reads only synthetic rows.
-- idx_alerts_source_day answers "is there an earlier row of this address on
-- this UTC day" with one seek (B24) and pages an address's rows in day order
-- (B27); an expression index for a range seek. It adds about 40 bytes a row.
-- The migration runner applies each file in one transaction, which rules out
-- CREATE INDEX CONCURRENTLY (see 0036); the timeouts bound the build.

-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '10min';

CREATE TABLE IF NOT EXISTS alert_source_marks (
    source_ip TEXT PRIMARY KEY,
    rule      TEXT NOT NULL CHECK (rule IN ('sweep', 'repeat')),
    marked_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS alert_prune_cursors (
    step             TEXT PRIMARY KEY,
    last_received_at TEXT NOT NULL,
    last_id          BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS alert_prune_state (
    id                BIGINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    state             TEXT NOT NULL DEFAULT 'ok'
                      CHECK (state IN ('ok', 'trimming', 'keep period not held', 'over budget')),
    last_run_at       TEXT NOT NULL DEFAULT '',
    last_step         INTEGER NOT NULL DEFAULT 0,
    last_exceeded_at  TEXT NOT NULL DEFAULT '',
    protected_level   INTEGER NOT NULL DEFAULT 0,
    last_protected_at TEXT NOT NULL DEFAULT '',
    unreported_removed TEXT NOT NULL DEFAULT '',
    unreported_before  BIGINT NOT NULL DEFAULT 0
);

INSERT INTO alert_prune_state (id) VALUES (1) ON CONFLICT (id) DO NOTHING;

-- squawk-ignore require-concurrent-index-creation
CREATE INDEX IF NOT EXISTS idx_alerts_prune_synthetic ON alerts(received_at, id) WHERE synthetic = 1 AND protected = 0;

-- squawk-ignore require-concurrent-index-creation
CREATE INDEX IF NOT EXISTS idx_alerts_source_day ON alerts(source_ip, substr(received_at, 1, 10), id);
