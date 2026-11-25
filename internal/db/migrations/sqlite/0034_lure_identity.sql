-- Issue #141 (ADR-0019): the hostname and address a canary's lure conf was
-- rendered with at enrol (`--hostname`, `--address`), stored so
-- `birdcage agent upgrade-command` can render the same conf again instead of
-- letting an upgraded canary fall back to the image's baked placeholders.
--
-- Nullable, no default: NULL means none was recorded (every canary and
-- session enrolled before this migration, and every scanner). For a honeypot
-- the upgrade command then refuses until given --hostname and --address,
-- which it records here, once, in the transaction that mints the token. Adding a nullable
-- column with no default is a metadata-only change on Postgres.
ALTER TABLE agents ADD COLUMN lure_hostname TEXT;
ALTER TABLE agents ADD COLUMN lure_address TEXT;
ALTER TABLE enrolment_sessions ADD COLUMN lure_hostname TEXT;
ALTER TABLE enrolment_sessions ADD COLUMN lure_address TEXT;
