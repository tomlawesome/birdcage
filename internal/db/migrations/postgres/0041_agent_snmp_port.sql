-- Issue #235 (audit PF3-F1): the self-test and the canary page's
-- listening row assumed the SNMP listener is on 161, but an operator can
-- move it with MOCKINGBIRD_SNMP_LISTEN. A healthy canary on another port
-- then showed self_test_failed, and a new one never left pending. The
-- agent now reports the UDP port it really bound on every heartbeat.
--
-- Nullable INTEGER, stored as reported on each heartbeat, and a NULL
-- overwrites, like agent_snmp_up (0031): NULL means no port is known --
-- SNMP off, the bind failed, or the agent predates the field -- and the
-- readers then use 161, so an older agent behaves as before.

-- Bounded waits (squawk): give up rather than queue behind a long transaction.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '10min';

ALTER TABLE agents ADD COLUMN IF NOT EXISTS agent_snmp_port INTEGER;
