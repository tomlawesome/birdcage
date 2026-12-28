# Security policy

Birdcage is in early implementation (the HTTPS ingest submux -- per-canary
bearer tokens, TLS 1.3 -- and the command endpoint have landed; the agent
(#48) and enrolment (#47) have not; see [docs/v1-scope.md](docs/v1-scope.md))
-- this document describes the threat model and hardening it is designed
against, so that model is fixed before code lands rather than retrofitted
around whatever got built first. Update it as implementation reveals
details this can't predict yet.

## Threat model

Birdcage is meaningfully higher-stakes than a read-only tool: it will hold
live service-account credentials (CrowdSec, RouterOS) and, per
[ADR-0001](docs/adr/0001-stack-and-storage.md), is intended to take
automated mitigating action against real infrastructure. Compromise of
birdcage itself is not just an information leak -- it's a path to acting on
your network and firewall.

**A canary that cannot report is a security event, not an availability
one** (issue #45). A honeypot's entire value is a hit landing on the
dashboard; a canary that goes throttled, stops delivering, can't complete
its token rotation, or has a revoked token reused against it, is
indistinguishable from a quiet network unless birdcage says so loudly and
explicitly. Treating that as a mere uptime blip — logged, not surfaced —
lets an attacker who can overwhelm, starve or clone a canary's identity
buy the same silence a stopped agent would, with no operator ever told.
The dashboard surfaces each of these states on the canary's tile and in
the top-level status, ranked against — not below — an active attack.

**Authentication is part of v1** (changed 2026-09-12,
[ADR-0003](docs/adr/0003-mikroview-sidecar.md)): local accounts and
self-hosted-only OIDC, following
[mikroview](https://github.com/tomlawesome/mikroview)'s model. Until
#8 lands, nothing gates
the dashboard, so the network-exposure guidance below is the only control.
This section is rewritten route-by-route when #8 lands.

## Data handling

- **Service-account credentials (CrowdSec, RouterOS) are secrets.** They
  must be supplied via environment variables or Docker/Compose secrets,
  never committed to a config file in the repo, and never logged --
  including in error messages or debug output. Treat a log line containing
  a bearer token or API key as a real leak, not a hypothetical one.
- **Alert and audit data is persisted**, unlike mikroview's in-memory-only
  model -- birdcage's whole purpose is centralized history across
  instances. SQLite and Postgres, both mandatory in v1, selected by
  `DATABASE_URL` (see [ADR-0001](docs/adr/0001-stack-and-storage.md) and
  [docs/configuration.md](docs/configuration.md)). Alert data (source IPs,
  timestamps, targeted services) is not highly sensitive on its own, but a
  SQLite database file should still be kept off any shared/multi-tenant
  filesystem, same guidance as mikroview's `config.yaml`, and a Postgres
  `DATABASE_URL` is itself a credential -- it carries a plaintext password --
  and must be handled with the same care as the CrowdSec/RouterOS secrets
  above (env var or secret, never committed, never logged).
- **The audit log is append-only by convention.** No application code path
  may issue `UPDATE`/`DELETE` against it. This is what makes "birdcage took
  automated action" reviewable and reversible rather than a black box --
  see [ADR-0001](docs/adr/0001-stack-and-storage.md).
- **Canary state history (`canary_state_periods`, issue #56) is written
  only by birdcage's own recorder** (`internal/history`), never from a
  request path, and only from signals that have already been
  authenticated and derived into a health state (`internal/store/health.go`)
  -- an operator or an enrolled canary cannot write a row directly, only
  cause one indirectly by behaving in a way birdcage already classifies.
  A 10-minute collapse window folds a rapidly re-entered state into its
  existing row instead of a new one, bounding how many rows an attacker
  who can pace a signal (crossing the ingest rate limit repeatedly, say)
  can make birdcage write. A gap in which birdcage itself was not
  running is recorded as its own "unobserved" span rather than left to
  read as a healthy period the dashboard never actually watched.
- **The CrowdSec machine password (#4, ADR-0014) is a secret**, and the
  strictest-handled one here: it is read only from a mounted file
  (`BIRDCAGE_CROWDSEC_PASSWORD_FILE`; there is no plain-variable form),
  the LAPI is reached over `https://` only with the certificate fully
  verified, and neither the password, the one-hour token it is exchanged
  for, nor the raw body of any LAPI answer reaches a log line, a printed
  line or an `audit_log` row. It deserves that care because CrowdSec has
  no add-only machine credential: birdcage itself can only add (no
  remove command, route or code), but the credential could delete
  through the LAPI if stolen -- see [docs/configuration.md](docs/configuration.md#crowdsec)
  for the two ways to narrow that.
- **The SMTP account birdcage sends from (issue #55) is a secret**, and
  is handled exactly like the CrowdSec/RouterOS credentials above:
  supplied by file (`BIRDCAGE_MAIL_PASSWORD_FILE`, preferred — see
  [docs/configuration.md](docs/configuration.md#outbound-mail)) or
  environment variable, never committed, and never logged. It is never
  written to the `mail_outbox` table either: a rejected credential can
  come back out of an SMTP server's own error text, so every stored
  error and every log line is scrubbed of the username and password
  first, and the outbox is read back by `GET /api/mail` and shown on the
  dashboard. The connection carrying it is TLS from the first byte
  (port 465) or STARTTLS the operator asked for by name (587), always
  with the server's certificate verified; a server that does not offer
  the upgrade gets nothing rather than a cleartext login, and there is
  no plaintext mode and no skip-verify option anywhere in the
  configuration.
- **The mailbox is outside birdcage's trust boundary**, so a message
  carries a pointer and not a copy. It has a fixed subject naming no
  canary, and a body with no link, no token, no source address and no
  event content — only that a canary presented a revoked credential,
  which one, when, and "open birdcage the way you always do". Anyone who
  can read the operator's mail, or the mail server's logs, or a phone's
  lock screen over their shoulder, therefore learns nothing they could
  act on. The no-link rule is its own control: an alert mail that
  contains a link trains the operator to click links in alert mails,
  which is the delivery mechanism of the phishing message that would
  impersonate this one.
- **Ingest field and rate bounds (issue #233).** A stolen agent token must
  not grow the database without limit. `raw` is kept to 8192 bytes (cut at
  a UTF-8 boundary, with a `[truncated by birdcage]` suffix inside the
  cap); `service` and `source_ip` over 64 bytes and `self_test_marker`
  over the minted length (32 hex characters) are rejected per event; `POST /ingest/scans`
  is capped at 60 requests/minute per canary on top of the shared
  requests/minute cap, answering 429 with `Retry-After`.
- **The mail rate limits are security controls, not tuning.** A token
  conflict is driven by a signal an attacker paces — they choose when
  the stolen credential is presented — so without a bound they would
  choose how much mail birdcage sends, which is an attack on the
  operator's mailbox, on their provider's standing, and on the operator's
  own attention. One message per canary per hour, twenty per hour across
  the fleet, both named constants in `internal/mail`. The same argument
  the 10-minute collapse window makes about row count above. Nothing a
  limit stops is discarded: a suppressed alert is counted against the
  most recent message for that canary, and the next one that goes out
  reports how many were suppressed and since when — a rate limit that
  silently drops what it stops is indistinguishable from a bug.
- **birdcage cannot send mail about its own death.** A process that is
  not running sends nothing, including a message saying it is not
  running, and no amount of care inside this codebase changes that. An
  operator who needs to know birdcage has stopped must watch it from
  outside — their own uptime monitoring, a container restart policy with
  alerting, or a periodic check against the dashboard. This is stated
  rather than worked around deliberately: a self-monitoring heartbeat
  inside the same process would be a feature that appears to cover the
  gap and does not.
- **The ntfy token and the Apprise password (issue #60) are secrets**, read
  only from mounted files (`BIRDCAGE_ALERTS_NTFY_TOKEN_FILE`,
  `BIRDCAGE_ALERTS_APPRISE_PASSWORD_FILE`; there is no plain-variable form).
  They never reach a log line, an API answer, a printed line or an
  `audit_log` row, and neither does `BIRDCAGE_ALERTS_APPRISE_KEY`, which is
  part of the request's address. They are sent over TLS with the certificate
  verified, or over plain `http://` only when the operator sets
  `BIRDCAGE_ALERTS_ALLOW_HTTP=true`, with a warning at each start. No
  redirect is followed, so the token cannot reach a second host.
- **A phone alert leaves birdcage's trust boundary**, so it is a fixed title
  and a fixed text with only times and counts filled in. It never holds an
  IP address, a name, a token or any text from outside. Its link is the
  dashboard's address from `BIRDCAGE_PUBLIC_URL`, never from a request. The
  operator's ntfy server keeps the text on disk, 12 hours by default, and
  Apprise passes it to every service the operator chose. An alert is never
  the record: the audit row is written first, and enrolment answers the same
  way, in the same time, whether the alert server is up, down or not set up.
- **The approval mailbox credential reads one mailbox, and birdcage is
  only the courier.** `BIRDCAGE_APPROVAL_IMAP_*` (see
  [docs/configuration.md](docs/configuration.md#approval-mailbox)) gives
  birdcage read access to one IMAP folder over fully verified TLS, with
  no plaintext mode and no skip-verify switch; prefer the password file
  over the environment variable, as with outbound mail. What that
  credential can do if it leaks is read the administrator's approval
  replies — it cannot send mail, and it cannot approve anything. Whoever
  holds it still cannot authorise an upgrade, because the approval is
  the administrator's own DKIM signature and only their mail provider
  can make one. Birdcage stores the reply byte for byte and carries it;
  every agent runs the same check for itself
  (`internal/agent/approval`), against DNS, on those bytes: exactly one
  valid signature from the pinned address's own domain, no `l=` tag
  leaving part of the body unsigned, `From`/`Subject`/`Date`/
  `Message-ID` all inside what was signed, the subject carrying the
  request's reference, the date inside its window, and the Message-ID
  never accepted before. So a birdcage that has been taken over can
  withhold an approval or invent one; it cannot make an invented one
  verify. `birdcage approval check <file.eml>` runs those same rules by
  hand, which is how an operator confirms their provider's signing works
  before they depend on it.

## Output escaping

Text birdcage did not generate itself -- a canary id, a service name, a
source address, an OpenCanary `raw` field -- comes from a machine we
expect to be attacked, and the stored record of it is evidence: nothing
upstream of output strips, rewrites, or otherwise sanitises it (the same
rule the Mockingbird agent follows for what it forwards). Escaping happens
only at the point that text is displayed, per surface:

- **Dashboard:** every value is rendered through Svelte's own text
  interpolation, never `{@html}`, so HTML/script injection is escaped
  the same way regardless of which field carries attacker-supplied text.
- **CLI (`birdcage canary mint | list | revoke`, and any future
  subcommand):** printed through `internal/term.Escape`, which renders
  C0, DEL, and C1 control characters as literal, visible text (e.g. an
  embedded escape sequence prints as `\x1b`, not as the raw byte) before
  it reaches a terminal, leaving ordinary printable text -- including
  non-ASCII -- untouched. It also escapes the bidirectional formatting
  characters, which reorder how surrounding text *displays* rather than
  moving the cursor: unescaped, they let a canary id read on screen as a
  different id than the one stored (the Trojan Source class,
  CVE-2021-42574). Without this, a crafted canary id or service
  name could hide output lines, overwrite what's already on screen, or
  make a revoked token's status print as active.

## Network exposure

- **Canary ingest — HTTPS**, address and on/off switch via
  `BIRDCAGE_INGEST_ADDR` (unset disables the listener entirely).
  **Bearer-token authenticated, TLS 1.3 minimum, HTTP/1.1 only.** A
  canary's agent (#48) posts batches of events to `POST /ingest/events`
  with `Authorization: Bearer <token>`; missing, unknown and revoked
  tokens all get an identical 401. This listener is on its own
  `*http.Server`, structurally unreachable from every dashboard route
  above and from the dashboard's own auth seam (issue #32). Its serving
  certificate is minted by birdcage's own CA (`BIRDCAGE_CA_DIR`, issue
  #47 slice 1) rather than an operator-supplied file; an unloadable or
  wrongly-permissioned CA directory stops birdcage at startup rather
  than falling back to plaintext. See
  [docs/configuration.md](docs/configuration.md#birdcage_ca_dir) for
  `BIRDCAGE_CA_DIR` and `BIRDCAGE_ADVERTISE_HOST`. Full threat model,
  rotation, and rate limits: issue #32.

  **Mutual TLS (issue #47 slice 3).** The bearer token alone is no longer
  enough: every connection must also present a client certificate issued
  by birdcage's own CA, and that certificate's subject must name the same
  canary the bearer token resolved to. A missing certificate is refused
  at the TLS handshake, before any request is read; a certificate for the
  wrong canary passes the handshake but is refused with the same 401 and
  an `ingest.client_cert_mismatch` audit entry. The enrolment listener
  (below) does not require one -- a canary has no certificate to present
  until `POST /enrol/provision` issues its first one.

  **Agent-made keys, short-lived certificates and cert-bound tokens
  (issue #130, [ADR-0012](docs/adr/0012-scanner-enrolment-proof.md) Part
  B).** Birdcage never holds an agent's private key: the agent generates
  it and sends only a CSR, so a compromise of birdcage's database, logs
  or a captured provision response yields no key -- only the fingerprint
  of what was issued (`client_certs`, checked on every ingest request; a
  certificate not on that record, or revoked, is `401` regardless of its
  signature). Certificates live seven days and the agent renews from
  half-life with a fresh key each time; `canary_tokens.cert_fingerprint`
  binds each bearer token to the certificate it was minted under, so a
  token or a key leaking alone is inert -- both halves are needed
  together, and they age out together.

  **Dual use is detected, never auto-revoked.** Two holders of one
  credential -- a revoked credential still presented, or one live
  certificate seen from two addresses or two agent builds within 60
  seconds -- are flagged (`ingest.cert_conflict`,
  `ingest.credential_dual_use`) and shown on the canary's tile, but
  nothing is revoked automatically: that would let a copied key silence
  the real canary at will. `birdcage canary revoke <canary-id>` is the
  one action that ends both holders, all tokens and all certificates for
  that node, at once (docs/enrolment.md).

  **What a copied key is worth, concretely.** Until it expires (seven
  days at most) or is revoked, it can post as that node and claim its
  pending commands -- nothing more. It cannot change the node's kind,
  reach any other node's data, enrol a node, mint a deploy token, or
  touch the dashboard or an upgrade approval; renewing or rotating with
  the copy cuts the real node off, which is exactly the loud signal
  above.

  **Kind authorisation (issue #106, [ADR-0011](docs/adr/0011-certificate-kind-authorisation.md)).**
  The certificate's subject also carries the agent's kind (honeypot or
  scanner) as a single Organizational Unit value, fixed at issuance, and
  every ingest route declares which kinds may post to it: a honeypot's
  credential cannot post vulnerability findings, and a scanner's cannot
  post honeypot alerts. Both the database's own record of the canary's
  kind and the certificate's OU must agree with the route's allowed set,
  checked independently, so a compromised registry row and a stolen
  certificate each have to defeat a different check. A kind refusal is
  a `403` problem document (`type`, `title`, `status`, and `forbidden` as
  both `detail` and `error`, which ingest answers still carry),
  deliberately not the uniform 401 above --
  the credential is fine, it is simply not this route's -- audited as
  `ingest.kind_refused` (the route disallows this canary's registered
  kind) or `ingest.kind_mismatch` (the certificate's OU is absent,
  carries more than one value, names an unregistered kind, or disagrees
  with the registry). Every certificate issued before this landed
  carries no kind and is refused everywhere; the fix is re-enrolment
  (docs/enrolment.md).
- **Canary enrolment — HTTPS, default `:8444`** (`BIRDCAGE_ENROL_ADDR`;
  starts and stops with the ingest listener). Its own `*http.Server`,
  no client certificate, two routes: `POST /enrol/hello` accepts a
  deploy token minted by `birdcage canary enrol`, and
  `POST /enrol/provision` accepts the enrolment secret that call
  returned. Both credentials are stored only as SHA-256 hashes. A deploy
  token dies at first contact or five minutes after minting, whichever
  comes first; the secret is erased from birdcage at provisioning. Every
  refusal -- unknown, expired, already used -- is the same 401 body, and
  a replayed deploy token is also logged at WARN and audited as
  `enrolment.deploy_token_reuse`, because a second use is the signature
  of a copied command, not a retry. See [docs/enrolment.md](docs/enrolment.md).

  **What enrolment leaves behind (issue #61).** The canary side runs no
  script and no `curl`: the agent does the whole exchange in memory and
  writes only its own state directory (mode 0600, uid 65532). The
  enrolment secret, canary token and client key never appear in a
  command line, an environment variable, a log line or a temp file, and
  the OpenCanary child gets a filtered environment that carries none of
  the agent's inputs. The one accepted exception is the pasted `docker
  run` line itself: the deploy token sits in the operator's shell
  history and in `docker inspect` of that container for as long as
  either exists. What bounds it is that the token is spent at first
  contact and expired within five minutes regardless -- a copy yields a
  dead credential and a loud audit entry -- so clear the history line if
  you like, but nothing live is recoverable from it.
  **The one capability the canary holds (issue #65).** The agent watches
  for port scans itself, from inside the Mockingbird container, because
  OpenCanary's own port-scan module reads iptables log lines and so needs
  firewall rules and a root process -- neither of which that image has or
  should gain. It opens one `AF_PACKET` socket and attaches a kernel
  packet filter to it before the socket receives anything, so the kernel
  discards everything except bare TCP SYNs and UDP datagrams: the box is
  built to attract floods, and that filter is what stops a flood costing
  a syscall per packet. The privilege for this is `cap_net_raw` and
  nothing else, carried as a file capability on the binary so the process
  still runs as uid 65532 with no shell and no route to root; the
  container is run with `--cap-drop ALL --cap-add NET_RAW`. `CAP_NET_RAW`
  permits opening raw and packet sockets and nothing further, and the
  agent only ever reads -- it never sends on that socket. What it can see
  is every frame arriving on the container's own interfaces; what it
  cannot see is any other container, the host, or anything off that
  network segment, and it does not read IPv6, fragmented packets, or
  packet payloads at all -- only the addresses, ports and TCP flags it
  needs to tell a connection attempt from a reply. Omitting the
  capability is supported and safe: detection is off, the agent logs one
  line saying so, and every hit on an emulated service is still reported.
  Note that `--security-opt no-new-privileges` makes the kernel ignore
  file capabilities, so it and port-scan detection are mutually
  exclusive; see [docs/enrolment.md](docs/enrolment.md) for the trade.
- **Dashboard HTTPS — never plain HTTP across a network** (issue #63,
  owner decision: "we must never allow the GUI to run without https in
  some form"). `BIRDCAGE_HTTP_ADDR` (default `:8080`) together with
  `BIRDCAGE_HTTP_TLS_CERT` / `BIRDCAGE_HTTP_TLS_KEY` picks one of four
  modes, decided once at startup by `internal/tlsconfig.Select`:
  (1) **operator-supplied certificate** -- both TLS variables set to PEM
  file paths, serves HTTPS on `BIRDCAGE_HTTP_ADDR` with the same TLS 1.3
  floor and HTTP/1.1-only posture as the canary ingest listener above,
  and reloads the pair whenever either file's mtime changes so a
  renewal needs no restart; (2) **a certificate birdcage mints itself,
  from its own CA** -- the default whenever no certificate is configured
  and the host isn't loopback, including the documented default `:8080`
  (owner decision, 2026-09-20: "We serve a certificate generated from
  birdcage's CA, specifically for the front end unless a user provides
  their own"). The leaf's SANs are `BIRDCAGE_DASHBOARD_HOST` verbatim
  when set, or else this machine's hostname, every non-loopback
  interface IP, and `localhost`/`127.0.0.1`/`::1` -- logged at startup so
  an operator seeing a browser warning can see exactly what the
  certificate covers without guessing. A browser warns until the
  operator installs birdcage's CA (`BIRDCAGE_CA_DIR/ca.pem`; the pin
  logged at startup, `(*ca.CA).Pin()`, is the value to confirm it
  against) -- an install that stays in the clear beats one that never
  happens; (3) **plain HTTP bound strictly to loopback** -- no
  certificate configured and `BIRDCAGE_HTTP_ADDR`'s host is `127.0.0.1`,
  `::1` or `localhost`, or a unix socket (`unix:///path/to.sock`), for a
  reverse proxy in the same network namespace or sharing a volume; kept
  deliberately (owner decision, 2026-09-20) because the line held here
  is "no plaintext over a network", not "no plaintext at all", and
  neither this mode nor the unix socket can put plaintext on one. ACME
  was considered and dropped (owner decision, 2026-09-20): it needs a
  third-party Go module this project has not approved, in service of a
  convenience -- external TLS termination -- that was never the point.
  An address that doesn't parse at all (no port, or a non-absolute
  `unix://` path) refuses to start rather than guessing.
  See [docs/configuration.md](docs/configuration.md#dashboard-tls).

  Everything under `/api/` needs a signed-in session or a read API token
  (issue #8,
  ADR-0016); only the frontend files, which hold the sign-in screen, load
  without one. The gate is the shared auth module gauntlet, and its own
  routes (`/api/auth/*`, `/api/tokens`) sit beside the ones below. A read
  API token reaches only the read-only routes below, never an account or
  token route. See [docs/configuration.md](docs/configuration.md#sign-in).
  What a read-token client can rely on staying stable is in
  [API compatibility](docs/architecture.md#api-compatibility).

  | Route                      | Method | Auth                          |
  | -------------------------- | ------ | ----------------------------- |
  | `/`                        | GET    | none (frontend files)         |
  | `/api/alerts`              | GET    | session or read API token     |
  | `/api/instances`           | GET    | session or read API token     |
  | `/api/stats`               | GET    | session or read API token     |
  | `/api/canaries`            | GET    | session or read API token     |
  | `/api/canaries/{id}`       | GET    | session or read API token     |
  | `/api/canary`              | GET    | session or read API token     |
  | `/api/canaries/{id}/runs`  | GET    | session or read API token     |
  | `/api/scans`               | GET    | session or read API token     |
  | `/api/findings`            | GET    | session or read API token     |
  | `/api/visitors`            | GET    | session or read API token     |
  | `/api/trace`               | GET    | session or read API token     |
  | `/api/stream`              | GET    | session or read API token     |
  | `/api/history`             | GET    | session or read API token     |
  | `/api/mail`                | GET    | session or read API token     |
  | `/api/storage`             | GET    | session or read API token     |
  | `/api/settings/keep`       | GET    | admin session only            |
  | `/api/settings/phone-alerts` | GET  | admin session only            |
  | `/api/settings/sign-in-holds` | GET | admin session only            |

  `/api/findings` is the one to weigh first when deciding who may be
  given an account or a token: it returns every agent's standing findings store (issue
  #109) -- the CVEs present on each scanned host, their state (open,
  operator-accepted, fixed) and the version that fixes them -- which is
  a map of the fleet's weak points to anyone who can fetch it. By default
  it lists open and accepted findings only (`?state=fixed` or `?state=all`
  for the rest), at most 1,000 per page (`?limit=` up to 5,000), with
  `next_cursor` set when more remain (issues #213, #220). `/api/scans`
  is the lesser version of the same exposure: receipts and counts, not
  finding bodies, for every scan birdcage has recorded.
  `/api/settings/keep` (issue #49), `/api/settings/phone-alerts` (issue
  #60) and `/api/settings/sign-in-holds` (issue #189) are the three dashboard
  reads refused to a read API token (404) and to
  any account below admin (403), both RFC 9457 problem+json. The first names
  the keep periods in force and where each was set. The second names the
  alert server's host, the ntfy topic and how sending is going; it never
  holds the token, the password or the Apprise key. The third names the
  accounts that are locked out or disabled now, or have a held sign-in, and
  when; it never holds the browser's text or the country.
  A failed read is a 500 RFC 9457 problem document
  (`application/problem+json`: `type`, `title`, `status`, `detail`).
  `internal/api/api.go`'s `dashboardRouteSpecs` is the list this table
  mirrors, and `TestSecurityDocListsEveryDashboardRoute` fails when a
  route is registered there without a row here.

  The write routes (issue #227, and #49 for protected alerts) are a separate admin surface
  (`internal/api/admin.go`'s `adminRouteSpecs`), not part of the table
  above. They are mounted on the signed-in-session side only, so a read
  API token gets 404 on every one of them, and 403 if a token is somehow
  in the request context. A session must belong to an admin account, send
  `X-Requested-With: birdcage`, and send an `Origin` header matching
  `BIRDCAGE_PUBLIC_URL` -- or, when `Origin` is absent,
  `Sec-Fetch-Site: same-origin` (OWASP CSRF Prevention Cheat Sheet:
  verifying origin with standard headers; Fetch Metadata). Anything else
  is 403. With `BIRDCAGE_PUBLIC_URL` unset there is nothing to match, so
  every admin write is refused (no `Sec-Fetch-Site` fallback); birdcage
  logs a warning at start. Errors are RFC 9457 problem+json, and each write leaves an
  audit row naming the signed-in username.

  | Route                                         | Method | Auth                                                              |
  | --------------------------------------------- | ------ | ----------------------------------------------------------------- |
  | `/api/admin/canaries/{id}/self-test`          | POST   | admin session, `X-Requested-With`, `Origin` or `Sec-Fetch-Site`   |
  | `/api/admin/canaries/{id}/maintenance`        | PUT    | admin session, `X-Requested-With`, `Origin` or `Sec-Fetch-Site`   |
  | `/api/admin/canaries/{id}/maintenance`        | DELETE | admin session, `X-Requested-With`, `Origin` or `Sec-Fetch-Site`   |
  | `/api/admin/alerts/protected`                 | DELETE | admin session, `X-Requested-With`, `Origin` or `Sec-Fetch-Site`, plus the admin's password and a second step in the body |
  | `/api/admin/settings/keep/{kind}`             | PUT    | admin session, `X-Requested-With`, `Origin` or `Sec-Fetch-Site`, plus the admin's password and a second step in the body when the save lowers the period |
  | `/api/admin/phone-alerts/test`                | POST   | admin session, `X-Requested-With`, `Origin` or `Sec-Fetch-Site`   |

  `PUT` takes an optional `{"until": <RFC 3339>}`, at most 7 days ahead
  (default 24 hours), and quiets the canary's health warnings (silent,
  failed self-test) until then; hits are reported exactly as before.
  Maintenance always ends, so a dead canary cannot stay quiet forever.

  `DELETE /api/admin/alerts/protected` is the only way a protected alert is
  removed. It takes `ids` (1 to 1,000) or `before` (a time at least 24 hours
  ago), plus the admin's password and one of an authenticator or recovery
  code or a passkey, checked on that request by the sign-in library's
  step-up. A stolen session alone cannot do it. The request's shape is
  checked first, then the step-up, then the rows. The row it writes
  (`alerts.protected_deleted`) names the admin and the count. A delete of
  500 rows or more also writes a start row with its first batch
  (`alerts.protected_delete_started`), so no protected alert goes without
  a record; a start row with no closing row after it means a delete began
  and did not finish. Once started, a delete finishes even if the admin's
  browser goes away.

  `PUT /api/admin/settings/keep/{kind}` (`alerts`, `mail` or `history`)
  saves a keep period, `{"days": N, "from": D}`, each from 0 (for good) to
  366000; `from` is the period the screen showed. The save is a
  compare-and-set: inside its transaction the row is written only if `from`
  is still the period in force, so a save that lands meanwhile cannot be
  overwritten unseen. A save that removes anything `from` keeps (a shorter
  period, or a number after "for good") also needs the admin's password
  and a second step, checked as for the protected delete; raising, "for
  good" and the same value do not. A period set on the host by its
  variable cannot be saved. Each change writes one `settings.keep_changed`
  row naming the admin, the kind, the old and new periods and the variable.
  Its answers: the guard's refusals (403), an unknown kind (404), another
  method (405), no signed-in account (401) and no step-up on this server
  (503) are RFC 9457 problem+json, as on the other admin routes; a refused
  step-up is the sign-in library's own refusal; and the route's own errors
  are problem documents too, the text in `detail`: 400 `invalid days` (a bad `days` or `from`, or
  any other field), 409 `set on the host`, 409 `changed` (`from` is no
  longer in force; nothing stored), 500 `internal error`.

  `POST /api/admin/phone-alerts/test` (issue #60) sends a test alert on each
  phone alert channel that is set up and answers 200 with what each server
  said: `{"ntfy": {"result", "reason", "status"}, "apprise": {...}}`, where
  `result` is `accepted`, `failed` or `not-set-up` and `reason` is a fixed
  code. It reads no request body, and nothing the alert server wrote is in
  the answer. The addresses come from the host's settings only, so no
  request can choose where birdcage connects. One test every 10 seconds is
  allowed, shared with `birdcage alerts test`; a second one is 429
  `test-alert-too-soon` with `Retry-After`, sends nothing and writes no row.
  The command run while a test is still waiting for its server can send one
  more: the limit counts from the row, which is written when a test ends.
  Each test writes one `phone_alerts.test` row naming the admin and the two
  results. If that row cannot be written the answer is 500, although the
  alert has gone out. With no channel set up nothing is sent, no row is
  written, and both channels answer `not-set-up`.

  `/api/stream` (issue #44) is a server-sent-events connection birdcage
  holds open rather than answering once, so it caps
  total concurrent connections (`internal/stream.Hub`, 256) and drops the
  slowest subscriber's buffer rather than growing it without limit --
  mitigating the connection-exhaustion risk a held-open
  route adds beyond the other routes above (see issue #44's Research
  section for the threat model and CVE search this came from). A dropped
  or refused stream falls back to the dashboard's existing 30s poll,
  which every route above already relies on.
  The HTTPS dashboard listener's plain-HTTP sniffer (`internal/tlssniff`,
  issue #212) caps connections waiting to be identified at 256 the same
  way, and past the cap hands a new connection to the TLS server
  unsniffed rather than refusing it, so a flood of silent connections
  costs plain visitors their http-to-https redirect but never closes
  the dashboard; the server's 5s handshake timeout still bounds each one.

## CI security scanning

Two scanners run in the `lint` stage of `.gitlab-ci.yml`, on every merge
request and on `dev`. Neither is linked into birdcage or shipped in any
image -- both are CI-only tools (`supply-chain/dependency-inventory.md`,
"Approved third-party modules (the ledger)").

- **`lint:govulncheck`** (issue #51) runs `govulncheck ./...` against the
  Go toolchain version `go.mod` names, checking the module graph and the
  standard library against the Go vulnerability database. It fails the
  pipeline on a vulnerability reachable from birdcage's own code; an
  unreachable one is reported in the job log but does not fail it --
  govulncheck's own default, which is what keeps the signal to
  vulnerabilities birdcage's binaries can actually hit rather than every
  advisory anywhere in the dependency graph.
- **`lint:gitleaks`** (issue #28) scans the full git history -- not just
  the working tree -- for generic secrets (private keys, connection
  strings, bespoke tokens) using the released `gitleaks` binary,
  checksum-verified before use. It detects rather than prevents: a
  failure means rotate the credential, not amend the commit. Output is
  always redacted, since this repository is public and an unredacted log
  would republish the secret it just found. It sits behind, not instead
  of, this host's own pre-commit secret gate and GitHub's push
  protection on known provider tokens (see issue #28 for why those two
  do not already cover this).

- **`lint:static-scan`** (issue #199) scans the repository's own code
  with four released binaries, each checksum-pinned by
  `scripts/ensure-<tool>.sh`: `actionlint` and `zizmor` (offline, no
  token) over the GitHub workflow files, `ruff` (security rules only) over
  the Python and `shellcheck` over the shell scripts. gosec runs inside
  `lint:go`, as part of golangci-lint. Each tool first has to fail on a
  planted defect under `scripts/scan-fixtures/`. Existing findings are
  frozen in `supply-chain/scan-ceilings.yml`, a ceiling that only goes
  down; a suppression always carries a reason.

## Recommended deployment hardening

- Install birdcage's CA certificate (`BIRDCAGE_CA_DIR/ca.pem`) in your
  browser's trust store, or supply your own certificate
  (`BIRDCAGE_HTTP_TLS_CERT`/`BIRDCAGE_HTTP_TLS_KEY`) if your organisation
  already has a certificate policy -- either way the dashboard is HTTPS
  by default now (issue #63), so there is nothing to remember to
  configure to avoid plain HTTP; the only choice left is which
  certificate a browser trusts.
- Put it behind a VPN (e.g. WireGuard/Tailscale) if you need to reach it
  from outside that LAN -- the dashboard asks for a sign-in (every
  `/api/` route needs a signed-in session or a read API token), but a
  sign-in screen is not a substitute for keeping it off the open internet.
- Keep CrowdSec/RouterOS credentials in environment variables or secrets,
  not in a config file that might be more widely readable than your
  environment.
- Restrict the RouterOS service account's own permissions to the minimum
  needed for the mitigation actions birdcage actually takes (e.g.
  firewall/address-list write access), not a full admin account -- birdcage
  compromising that account should not mean compromising the router.

## Reporting a vulnerability

This is a small, personally-maintained project without a formal disclosure
program. If you find a security issue, report it privately through GitHub's
vulnerability reporting for this repository:
<https://github.com/tomlawesome/birdcage/security/advisories/new>.
Only the maintainer sees it until a fix is out. Please don't post details
anywhere public first.
