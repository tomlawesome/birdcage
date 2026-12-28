# Birdcage architecture

## System context

```mermaid
flowchart LR
    canary1["OpenCanary node A"]
    canary2["OpenCanary node B"]
    canaryN["OpenCanary node N..."]
    birdcage["Birdcage application"]
    db[("SQLite or Postgres")]
    browser["Browser dashboard"]
    crowdsec["CrowdSec LAPI"]
    ntfy["ntfy server (operator's own)"]
    apprise["Apprise API server (operator's own, optional)"]
    routeros["RouterOS (service account)"]
    mikroview["mikroview (separate app)"]
    idp["OIDC provider (Authentik)"]

    canary1 -->|"HTTPS (agent, #48)"| birdcage
    canary2 -->|"HTTPS (agent, #48)"| birdcage
    canaryN -->|"HTTPS (agent, #48)"| birdcage
    birdcage <-->|"SQL"| db
    browser <-->|"HTTPS"| birdcage
    birdcage -->|"HTTPS, machine credential, add-only (ADR-0014)"| crowdsec
    birdcage -->|"HTTPS, access token, phone alerts (#60)"| ntfy
    birdcage -->|"HTTPS, optional login, phone alerts (#60)"| apprise
    birdcage -->|"REST API"| routeros
    birdcage -->|"read-only API token, lookback query"| mikroview
    browser <-->|"OIDC"| idp
    birdcage <-->|"OIDC"| idp
```

Each OpenCanary instance's own agent (#48, not yet landed) tails its
node's syslog-formatted OpenCanary output locally and posts batches of
events to birdcage's HTTPS ingest listener (issue #32, landed), bearer-
token authenticated per canary -- birdcage never polls, since OpenCanary
has no query API. See issue #1
for how nodes get configured to point at their birdcage instance at
install time.

Ingest bounds (#233): `raw` is truncated at 8192 bytes (UTF-8 safe, suffix
` [truncated by birdcage]`); `service` and `source_ip` over 64 bytes and `self_test_marker`
over 32 characters are rejected per event; `POST /ingest/scans` is limited
to 60/minute per canary (429 plus `Retry-After`), in addition to the shared
3,000 requests/minute and 60,000 events/minute caps.

## Application boundaries

| Boundary | Responsibility | Status |
| --- | --- | --- |
| Ingestion bridge | HTTPS listener authenticating a canary's agent by bearer token, normalizing posted batches into `alerts` | Landed (#32); the canary-side agent that posts to it is #48, not yet implemented |
| Storage | Persist alerts and the audit log (SQLite and Postgres, both mandatory in v1, selected by `DATABASE_URL`; Postgres 18 is the supported and tested version, moving to each new major as it ships and CI proves it) | Landed with #2/#7; see [ADR-0001](adr/0001-stack-and-storage.md) and [docs/configuration.md](configuration.md) |
| Dashboard | Multi-instance alert view, filtering, canary registry/heartbeats, visitors grouped by source and the trace | API landed (#3, #34, #35); UI pending |
| Analysis | Turn raw alert volume into an actionable signal | Not yet defined -- #6 |
| CrowdSec integration | Place a permanent ban in the CrowdSec Local API on an operator's request (`birdcage crowdsec add`), add-only, over the stdlib; no automatic trigger until #6 | Landed with #4; see [ADR-0014](adr/0014-crowdsec-permanent-ban-publisher.md) |
| Phone alerts | Send a fixed-text alert to the operator's phone, through their own ntfy or Apprise API server, for the few events that cannot wait (`internal/phonealert`). Best effort, from a queue in memory: the audit log is the record. The first event is a reused deploy token | Landed with #60; see [docs/configuration.md](configuration.md#phone-alerts) |
| RouterOS mitigation | Apply firewall/address-list changes via a service account | Not yet implemented -- #5 |
| Audit log | Append-only record of every automated action taken | Write path landed (`internal/audit`); every CrowdSec outcome is a row (#4), RouterOS follows with #5 |
| Auth | Local accounts, OIDC, sessions, API/ingest tokens -- copied model from mikroview | Landed with #8: sign-in through gauntlet (`internal/auth`); see [ADR-0016](adr/0016-sign-in-with-gauntlet.md) |

## Data model

Tables designed alongside the issue that needed them, rather than fixed in
advance:

- **`alerts`**: `instance_id`, `source_ip`, `dest_port`, `service`, `raw`,
  `received_at`, `repeats`, `last_received_at`. One row per OpenCanary hit
  (#2), except that once a source repeats itself, the extra events are
  folded into a counter row: `repeats` is how many events the row stands
  for, and `last_received_at` is the time of the last one folded in. Add
  up `repeats` rather than counting rows.
- **`alert_storage`**: one row, the running count of what `alerts` takes
  (rows and raw bytes, unprotected and protected apart), kept by triggers
  (#49).
- **`alert_source_marks`**, **`alert_prune_cursors`**, **`alert_prune_state`**:
  what the alert disk budget keeps between runs: addresses marked sweep or
  repeat, each step's cursor, and the one-row state (#49, ADR-0022).
- **`audit_log`**: `action`, `target`, `reason`, `triggered_by`,
  `created_at`. One row per automated action birdcage takes. Append-only by
  convention and by a database trigger -- the application layer must never
  issue `UPDATE`/`DELETE` against it.
- **`phone_alert_state`**: `channel`, `last_success_at`, `last_failure_at`,
  `last_failure_reason`, `last_failure_status`, `failing_since`. One row for
  each phone alert channel that has sent, so a failure still shows after a
  restart (#60). The queue itself is only in memory.
- **`agents`**: the registry of enrolled nodes (#34; renamed from
  `canaries` in #107 once ADR-0009 gave a node a kind -- a canary is one
  kind, not the category) -- `id` (the same value `alerts.instance_id`
  carries), `name`, `lane`, `kind`, `ports`, `heartbeat_interval_s`,
  `enrolled_at`, `last_heartbeat_at`.
- **`heartbeats`**: `agent_id`, `at`. One row per phone-home over the
  ingest listener's authenticated `POST /ingest/heartbeat` (#32, #106;
  the dashboard's own unauthenticated `POST /api/heartbeat` was removed
  in #135), pruned to the last 24h on insert (#34).

Accounts, sessions and tokens follow mikroview's shapes (ADR-0003); their
storage is designed with #8.

## API compatibility

The dashboard API at `/api/` has no version in its path, on purpose.
Instead:

- Within a minor release (v0.3.x) changes are additive only: new routes,
  new fields, new optional parameters.
- A removal or rename is announced in `CHANGELOG.md` one minor release
  ahead, and the old name keeps working for that release. The current
  example: v0.3.0 replaces `next_before`/`before=` and `truncated` with
  `next_cursor`/`cursor=` (see [docs/api/paging.md](api/paging.md)) and
  keeps the old names until v0.4.0 (#311, drop the one-release API compatibility shims).
- Read-token users should parse only the fields they need, pin those field
  names, and ignore unknown fields.
- Errors follow [docs/api/errors.md](api/errors.md) (RFC 9457 problem
  documents).

## Deployment and branching

See [ADR-0002](adr/0002-gitflow-branching.md) for the `dev` -> `preview` ->
`main` branch/promotion model, and mikroview's `Dockerfile`
(`tomlawesome/mikroview`) for the distroless multi-stage container pattern
birdcage's own `Dockerfile` is expected to follow once implementation
starts. Birdcage ships as two container images of its own -- Birdcage and
Mockingbird -- and is deployed independently of mikroview, not in its
compose stack; see
[ADR-0008](adr/0008-container-only-distribution-and-two-images.md).
