-- Issue #334: the Docker network the address holder joins on the canary's
-- host (`birdcage agent enrol --network <name>`), kept beside lure_address
-- so `birdcage agent upgrade-command` can print the holder's `--network` and
-- `--ip` again. Without it an upgrade re-creates the holder on Docker's own
-- bridge, where nothing on the LAN can reach the canary.
--
-- Nullable, no default: NULL means none was recorded (every canary and
-- session enrolled before this migration, every scanner, and every canary
-- enrolled without --network), and the holder's line then prints with no
-- network, as before.
-- Adding a nullable column with no default is a metadata-only change.

-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';
ALTER TABLE agents ADD COLUMN IF NOT EXISTS lure_network TEXT;
ALTER TABLE enrolment_sessions ADD COLUMN IF NOT EXISTS lure_network TEXT;
