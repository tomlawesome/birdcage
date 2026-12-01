-- Issue #49 (data retention), slice 3a: alert_storage, the running total of
-- what alerts take, which the disk budget (slices 3b, 3c) reads.
--
-- Standard pattern: a summary table kept by triggers (a counter cache). It is
-- not a scan of alerts and not the engine's file size (design rev 4, point 2).
--
-- One row, fixed by id = 1 and CHECK (id = 1), so a second row cannot be
-- added. rows and raw_bytes count alerts with protected = 0; the protected_*
-- pair counts the rest. Bytes are the encoded length of raw, not characters.
-- CHECKs keep every total at or above zero: a trigger that would push one
-- below zero fails its statement, and so the change that caused it.
--
-- The triggers run inside the statement that changes alerts, so a rolled-back
-- change leaves the totals as they were. They fire on insert (a duplicate that
-- stores nothing does not), on delete, and on an update that lists raw or
-- protected and really changes one. A fold sets repeats and last_received_at
-- only, so it writes nothing here.
--
-- The table is filled from alerts as it stands, overwriting any row already
-- there, so after the migration it equals a fresh count.
CREATE TABLE IF NOT EXISTS alert_storage (
    id                  INTEGER PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    rows                INTEGER NOT NULL DEFAULT 0 CHECK (rows >= 0),
    raw_bytes           INTEGER NOT NULL DEFAULT 0 CHECK (raw_bytes >= 0),
    protected_rows      INTEGER NOT NULL DEFAULT 0 CHECK (protected_rows >= 0),
    protected_raw_bytes INTEGER NOT NULL DEFAULT 0 CHECK (protected_raw_bytes >= 0)
);

INSERT INTO alert_storage (id, rows, raw_bytes, protected_rows, protected_raw_bytes)
SELECT 1,
       COUNT(*) FILTER (WHERE protected = 0),
       COALESCE(SUM(LENGTH(CAST(raw AS BLOB))) FILTER (WHERE protected = 0), 0),
       COUNT(*) FILTER (WHERE protected <> 0),
       COALESCE(SUM(LENGTH(CAST(raw AS BLOB))) FILTER (WHERE protected <> 0), 0)
FROM alerts WHERE true
ON CONFLICT (id) DO UPDATE SET
    rows                = excluded.rows,
    raw_bytes           = excluded.raw_bytes,
    protected_rows      = excluded.protected_rows,
    protected_raw_bytes = excluded.protected_raw_bytes;

CREATE TRIGGER IF NOT EXISTS alert_storage_insert
AFTER INSERT ON alerts
BEGIN
    UPDATE alert_storage SET
        rows                = rows + (NEW.protected = 0),
        raw_bytes           = raw_bytes + (NEW.protected = 0) * LENGTH(CAST(NEW.raw AS BLOB)),
        protected_rows      = protected_rows + (NEW.protected <> 0),
        protected_raw_bytes = protected_raw_bytes + (NEW.protected <> 0) * LENGTH(CAST(NEW.raw AS BLOB))
    WHERE id = 1;
END;

CREATE TRIGGER IF NOT EXISTS alert_storage_delete
AFTER DELETE ON alerts
BEGIN
    UPDATE alert_storage SET
        rows                = rows - (OLD.protected = 0),
        raw_bytes           = raw_bytes - (OLD.protected = 0) * LENGTH(CAST(OLD.raw AS BLOB)),
        protected_rows      = protected_rows - (OLD.protected <> 0),
        protected_raw_bytes = protected_raw_bytes - (OLD.protected <> 0) * LENGTH(CAST(OLD.raw AS BLOB))
    WHERE id = 1;
END;

CREATE TRIGGER IF NOT EXISTS alert_storage_update
AFTER UPDATE OF raw, protected ON alerts
WHEN OLD.raw IS NOT NEW.raw OR OLD.protected IS NOT NEW.protected
BEGIN
    UPDATE alert_storage SET
        rows                = rows - (OLD.protected = 0) + (NEW.protected = 0),
        raw_bytes           = raw_bytes - (OLD.protected = 0) * LENGTH(CAST(OLD.raw AS BLOB))
                                        + (NEW.protected = 0) * LENGTH(CAST(NEW.raw AS BLOB)),
        protected_rows      = protected_rows - (OLD.protected <> 0) + (NEW.protected <> 0),
        protected_raw_bytes = protected_raw_bytes - (OLD.protected <> 0) * LENGTH(CAST(OLD.raw AS BLOB))
                                                  + (NEW.protected <> 0) * LENGTH(CAST(NEW.raw AS BLOB))
    WHERE id = 1;
END;
