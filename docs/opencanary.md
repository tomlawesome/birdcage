# How birdcage uses OpenCanary

Mockingbird, the agent image, runs upstream
[OpenCanary](https://github.com/thinkst/opencanary) unmodified and reads
its log. This page records which parts we rely on, which parts we
deliberately do not use, and why -- so a reader knows what is a choice
and what is an accident, and that nothing is sent upstream. Owner, 2026-09-23: no tracker issue for this; the
record lives here.

## What we use

- The emulated services and their log lines: ssh, ftp, http, redis
  (telnet and mysql parse, but are off, below), smb (the parse of `logdata`, `internal/store/visitor.go`
  `triedFor`). snmp alerts come from the agent's own UDP listener, not an OpenCanary module (`snmp.enabled` is false; table below).
  The self-test grades of proof (#46)
  rest on those lines carrying the probe's marker. The http flags
  `log_unimplemented_method_requests` and `log_redirect_request` (both
  true in `build/opencanary/opencanary.conf`) make HEAD, OPTIONS and other
  non-GET/POST requests (logtype 3002) and redirects (3003) show as http
  alerts.
- The log file, tailed by the agent (`internal/agent/tailer`) with a
  saved position, so a canary restart loses nothing.

## Modules switched off

Telnet, mysql, mssql, rdp, sip and tftp are off in every lure persona and
in the baked conf (ADR-0019, #141) until Shrike, our OpenCanary fork
(#178), can make them tell the truth. The telnet module always sends
Cisco IOS's login prompt; mysql only accepts a banner for MySQL 3 to 6 and
mssql only SQL Server 2008 R2 to 2014, all out of support; and no real
host runs ten unrelated services on one address, which is itself a tell.
rdp, sip and tftp are off because no persona runs them. The `nas` persona
serves 21, 22 and 80 (plus smb from the SMB lure); `server` adds redis.

## What we route round, and why

| OpenCanary piece | What we do instead | Why | Where decided |
|---|---|---|---|
| `llmnr` module | The agent sends the bait queries itself | The module imports scapy (not in the image) and its send needs a raw socket, which uid 65532 cannot open; one failure kills its timer for good. Listening alone catches nothing. | #85, #86 |
| `smb` module (reads Samba's `full_audit` file) | The agent tails the audit file with its own tailer and parse | The module starts at end-of-file (a blind window on every restart), picks fields by fixed index (a shifted line gives wrong values, not an error), and only matches lines that went through syslog, so a syslog daemon has to ride along. | #78 note, #87 |
| Start-up lines (logtype 1000-1006, service `base`) | Acked on ingest, never stored or counted, and never parsed for content | They are OpenCanary announcing its own modules, not visitors; before #117 a fresh canary showed ~11 hits of nothing. #65 (closed) turned out not to read them for "which modules started": a module that fails to start and one that starts fine both log through the same logtype (`LOG_BASE_MSG`, `opencanary.tac`'s `start_mod`) with nothing but free text telling them apart, so #65 instead added an independent TCP-dial readiness check (`internal/agent/readiness`) that never looks at this log at all. Nothing currently reads these lines for any purpose. | #117, #65 |
| `full_audit:success = open` (upstream wiki) | `close` | On SMB2 the open message carries an extra field ahead of the path. | #78 note |
| `snmp` module | The agent's own UDP listener (`internal/agent/snmp`) parses the request itself, at the same logtype (13001) | Needs scapy, which isn't in the image's dependency closure -- the same reasoning #85 found for llmnr, applied to snmp by the same issue | #85, #88 |

## Nothing goes upstream

Birdcage will never submit a pull request to OpenCanary (owner,
2026-09-23). Where its behaviour does not suit us, we route round it in
our own code, as the table above records; we do not patch, fork or
carry changes to it.

## Still to do

A review, at some point, of what else in how we run OpenCanary is
low-hanging fruit for our own use -- configuration we inherit by default,
modules we leave on without a reason, log fields we ignore. Tracked as #122 (owner, 2026-09-23).
