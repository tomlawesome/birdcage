-- Issue #141 (ADR-0019): the persona a canary presents, chosen at enrol
-- (`birdcage agent enrol --persona`). It names a file under
-- build/opencanary/personas/ whose conf the canary's OpenCanary runs and
-- whose port list the canary registers.
--
-- NOT NULL DEFAULT 'nas': every canary and every enrolment session
-- written before this migration ran the one conf the image shipped, which
-- is the nas persona, so the backfill is not a guess. The default also
-- keeps a rolled-back binary's column-listing INSERT working (the same
-- shape as 0013_agent_kinds.sql). Forward-only; a manual DROP COLUMN
-- undoes it.
-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';
ALTER TABLE agents ADD COLUMN IF NOT EXISTS persona TEXT NOT NULL DEFAULT 'nas';
ALTER TABLE enrolment_sessions ADD COLUMN IF NOT EXISTS persona TEXT NOT NULL DEFAULT 'nas';
