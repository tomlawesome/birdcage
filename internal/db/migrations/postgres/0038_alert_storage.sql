-- Issue #49 (data retention), slice 3a: alert_storage, the running total of
-- what alerts take, which the disk budget (slices 3b, 3c) reads.
--
-- Standard pattern: a summary table kept by triggers (a counter cache). It is
-- not a scan of alerts and not the engine's file size (design rev 4, point 2).
--
-- One row, fixed by id = 1 and CHECK (id = 1), so a second row cannot be
-- added. rows and raw_bytes count alerts with protected = 0; the protected_*
-- pair counts the rest. Bytes are octet_length(raw), not characters. CHECKs
-- keep every total at or above zero: a trigger that would push one below zero
-- fails its statement, and so the change that caused it.
--
-- Insert and delete use statement-level triggers with transition tables, so a
-- 500-row batch or prune is one write to the row, not 500. Update is
-- row-level (Postgres allows no transition table on UPDATE OF columns), and
-- only for a change of raw or protected: a fold sets repeats and
-- last_received_at only and writes nothing here. A duplicate insert that
-- stores nothing leaves an empty transition table and writes nothing.
--
-- Concurrent writers queue on the one row's lock for the length of their
-- transaction; the statement-level form keeps that hold to one write.
--
-- The table is filled from alerts as it stands (overwriting any row already
-- there, so it equals a fresh count afterwards), under a lock that keeps
-- writers out until the triggers exist, so no alert is missed or counted
-- twice. CREATE OR REPLACE keeps the migration safe to run again.

-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '10min';

CREATE TABLE IF NOT EXISTS alert_storage (
    id                  BIGINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    rows                BIGINT NOT NULL DEFAULT 0 CHECK (rows >= 0),
    raw_bytes           BIGINT NOT NULL DEFAULT 0 CHECK (raw_bytes >= 0),
    protected_rows      BIGINT NOT NULL DEFAULT 0 CHECK (protected_rows >= 0),
    protected_raw_bytes BIGINT NOT NULL DEFAULT 0 CHECK (protected_raw_bytes >= 0)
);

LOCK TABLE alerts IN SHARE ROW EXCLUSIVE MODE;

INSERT INTO alert_storage (id, rows, raw_bytes, protected_rows, protected_raw_bytes)
SELECT 1,
       COUNT(*) FILTER (WHERE protected = 0),
       COALESCE(SUM(octet_length(raw)) FILTER (WHERE protected = 0), 0),
       COUNT(*) FILTER (WHERE protected <> 0),
       COALESCE(SUM(octet_length(raw)) FILTER (WHERE protected <> 0), 0)
FROM alerts
ON CONFLICT (id) DO UPDATE SET
    rows                = EXCLUDED.rows,
    raw_bytes           = EXCLUDED.raw_bytes,
    protected_rows      = EXCLUDED.protected_rows,
    protected_raw_bytes = EXCLUDED.protected_raw_bytes;

CREATE OR REPLACE FUNCTION alert_storage_after_insert() RETURNS TRIGGER AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM new_alerts) THEN
        RETURN NULL;
    END IF;
    UPDATE alert_storage a SET
        rows                = a.rows + s.r,
        raw_bytes           = a.raw_bytes + s.b,
        protected_rows      = a.protected_rows + s.pr,
        protected_raw_bytes = a.protected_raw_bytes + s.pb
    FROM (
        SELECT COUNT(*) FILTER (WHERE protected = 0) AS r,
               COALESCE(SUM(octet_length(raw)) FILTER (WHERE protected = 0), 0) AS b,
               COUNT(*) FILTER (WHERE protected <> 0) AS pr,
               COALESCE(SUM(octet_length(raw)) FILTER (WHERE protected <> 0), 0) AS pb
        FROM new_alerts
    ) s
    WHERE a.id = 1;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION alert_storage_after_delete() RETURNS TRIGGER AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM old_alerts) THEN
        RETURN NULL;
    END IF;
    UPDATE alert_storage a SET
        rows                = a.rows - s.r,
        raw_bytes           = a.raw_bytes - s.b,
        protected_rows      = a.protected_rows - s.pr,
        protected_raw_bytes = a.protected_raw_bytes - s.pb
    FROM (
        SELECT COUNT(*) FILTER (WHERE protected = 0) AS r,
               COALESCE(SUM(octet_length(raw)) FILTER (WHERE protected = 0), 0) AS b,
               COUNT(*) FILTER (WHERE protected <> 0) AS pr,
               COALESCE(SUM(octet_length(raw)) FILTER (WHERE protected <> 0), 0) AS pb
        FROM old_alerts
    ) s
    WHERE a.id = 1;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION alert_storage_after_update() RETURNS TRIGGER AS $$
DECLARE
    old_p INTEGER := CASE WHEN OLD.protected = 0 THEN 1 ELSE 0 END;
    new_p INTEGER := CASE WHEN NEW.protected = 0 THEN 1 ELSE 0 END;
BEGIN
    UPDATE alert_storage SET
        rows                = rows - old_p + new_p,
        raw_bytes           = raw_bytes - old_p * octet_length(OLD.raw) + new_p * octet_length(NEW.raw),
        protected_rows      = protected_rows - (1 - old_p) + (1 - new_p),
        protected_raw_bytes = protected_raw_bytes - (1 - old_p) * octet_length(OLD.raw)
                                                  + (1 - new_p) * octet_length(NEW.raw)
    WHERE id = 1;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE TRIGGER alert_storage_insert
AFTER INSERT ON alerts
REFERENCING NEW TABLE AS new_alerts
FOR EACH STATEMENT EXECUTE FUNCTION alert_storage_after_insert();

CREATE OR REPLACE TRIGGER alert_storage_delete
AFTER DELETE ON alerts
REFERENCING OLD TABLE AS old_alerts
FOR EACH STATEMENT EXECUTE FUNCTION alert_storage_after_delete();

CREATE OR REPLACE TRIGGER alert_storage_update
AFTER UPDATE OF raw, protected ON alerts
FOR EACH ROW
WHEN (OLD.raw IS DISTINCT FROM NEW.raw OR OLD.protected IS DISTINCT FROM NEW.protected)
EXECUTE FUNCTION alert_storage_after_update();
