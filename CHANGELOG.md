# Changelog

What changed in each release of birdcage, for the people who run it.
Newest first. The format follows [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/),
and the version numbers follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Changed

- Anyone part-way through signing in when you upgrade has to start again,
  once (#361).

### Security

- The sign-in library, gauntlet, is now 0.4.13 (#361). Resetting an
  account, setting its password or signing out everywhere now also ends
  sign-ins that are under way and requests still being answered, and
  removes a second step that was not finished being set up.

## [0.3.0] - 2026-12-28

### Added

- `BIRDCAGE_PASSWORD_LIST_UPDATES=on` turns on a daily fetch of updates
  to the common-password list (#247). Off, the list shipped inside the
  release is used, and it changes only when you upgrade. Any value other
  than `on` or `off` is refused at start-up.
- Every list route now pages the same way (#220). Send `limit` and
  `cursor`; each answer carries `next_cursor`, a string to send back as
  `cursor` for the next page, or `null` on the last page. This now covers
  `/api/alerts`, `/api/visitors`, `/api/findings`, `/api/scans` and
  `/api/canaries/{id}/runs`, which had four different styles before. A
  `limit` above the route's largest is cut down to it. The defaults are 100
  (largest 1000) for alerts and visitors, 1000 (largest 5000) for findings
  and scans, and 50 (largest 500) for scan runs. Rows that share a time no
  longer get skipped or shown twice between pages. See `docs/api/paging.md`.
- One canary's page is now `GET /api/canaries/{id}`, with the same body
  `GET /api/canary?id=` gave (#221).
- `since` and `until` on `/api/alerts` now accept times with fractional
  seconds, such as `2026-01-02T15:04:05.123456789Z` (#220).
- `docs/architecture.md` now says what the API promises to keep stable:
  `/api/` has no version in its path, a minor release only adds things, and
  a removal is announced in this file one minor release ahead. If you read
  the API with a read token, pin the field names you use and ignore the
  ones you do not know (#223).
- `birdcage agent enrol` takes `--network <name>`, the Docker network that
  gives the canary its own address on your LAN (#334). The address holder's
  command then prints with `--network` and `--ip`, ready to run, so you no
  longer edit it by hand. birdcage records the network, and `birdcage agent
  upgrade-command` prints it again. For a canary you already have, add
  `--network <name>` to `agent upgrade-command` once, at its next upgrade.
  The upgrade block checks that network on the canary's host, and stops
  before removing anything if it is missing or does not take the address.
  Until you use the flag, both commands print what they did before. See
  `docs/enrolment.md`.
- `birdcage auth reseal` rewrites sign-in data in the old sealed format
  into the current one, after you type `reseal` to confirm. It is only for
  a database from before 0.2.1 that you upgraded or restored yourself
  (#313).
- Birdcage can now alert your phone (#60). Set
  `BIRDCAGE_ALERTS_NTFY_URL`, `BIRDCAGE_ALERTS_NTFY_TOPIC` and
  `BIRDCAGE_ALERTS_NTFY_TOKEN_FILE` to send to an ntfy server you run;
  `BIRDCAGE_ALERTS_APPRISE_URL` and `BIRDCAGE_ALERTS_APPRISE_KEY` add an
  Apprise API server. The first alert is a deploy token used a second time
  during enrolment. Nothing is sent until you set a channel up, and a
  half-set channel stops the start. Settings has a `send a test alert`
  action, and `birdcage alerts test` does the same from the host. While
  sending fails, admins see a notice. See `docs/configuration.md`, "Phone
  alerts", which also says how to lock down the ntfy server first.
- Admins have `unlock` and `allow next sign-in` under `SETTINGS` (#189).
  `unlock` ends a lockout or a disabled sign-in. `allow next sign-in`
  lets a held sign-in through, once, within ten minutes. Both ask for
  your own password and are never offered on your own row. A band under
  the top bar tells admins of a lockout or a held sign-in.
- The sign-in page has a screen for a held sign-in and an escape-code
  screen for the only admin (#189). `birdcage auth forget-browsers
  <account>` makes an account forget its remembered browsers and
  countries, so its next sign-in is not held. See "A sign-in from a new
  browser or country is held" in `docs/configuration.md`.

### Changed

- **Check before upgrading if you are the only admin.** A sign-in from a
  browser or country birdcage has not seen on the account is now held,
  not only recorded (#189). With a passkey you get through yourself;
  otherwise an admin allows your next sign-in under `SETTINGS`. If you
  are the only admin, see "A sign-in from a new browser or country is
  held" in `docs/configuration.md` before upgrading.
- **Check before upgrading from 0.2.0 or older.** birdcage now refuses
  sign-in data in the old sealed format, the one releases before 0.2.1
  wrote. If you have run 0.2.1, your data was already rewritten and there
  is nothing to do. If you upgrade straight from 0.2.0 or older, or put
  back a database backup made by one, birdcage refuses to start, leaves
  the sign-in data as it was, and tells you to run `birdcage auth reseal`
  once in a one-off container. By then it has already updated the
  database's tables, so going back to the older release needs the backup
  you took before upgrading. Upgrading through 0.2.1 first avoids the step. This stops
  someone who can write to the database, but does not have the key, from
  putting back sign-in data from before 0.2.1. It does not stop a newer
  old copy being put back. See "Sign-in data in the old format" in
  `docs/configuration.md` (#313).
- Four new problem kinds for scripts that call the API:
  `admin-writes-off` and `wrong-address` (403, the second with a
  `public_url` member), `selftest-not-ready` and `selftest-no-ports`
  (409). See `docs/api/errors.md` (#235).
- birdcage no longer fetches updates to its common-password list unless
  `BIRDCAGE_PASSWORD_LIST_UPDATES=on` is set. Before, it fetched them
  whenever it had a data folder (#247).
- **Breaking for scripts that call the API.** Every failure under `/api/`
  and `/ingest/` is now an RFC 9457 problem document, sent as
  `application/problem+json`. Before, the dashboard's read routes answered
  `{"error": "..."}`. Now they answer `type`, `title`, `status` and
  `detail`, as the admin routes already did, so read `detail` where you
  read `error`. This includes the plain-text 405
  for a wrong method, which is now a problem with an `Allow` header, and the
  404 for an unknown path. Sign-in routes (`/api/auth/*`, `/api/tokens`)
  keep their own problem types and `/enrol/*` keeps `{"error": ...}`. See
  `docs/api/errors.md` (#217).
- **Breaking for scripts that call the API.** `POST
  /api/auth/users/{id}/unlock` now needs the calling admin's own password,
  sent as `{"password": "..."}`. It used to take no body, and a call
  without one is now a 400. An admin with no password of their own, who
  signs in only through SSO, is refused with a 409 (#189).
- **Breaking for scripts that call the API.** `GET /api/scans` no longer
  returns every scan ever recorded. It returns the newest 1000, or `limit`
  of them up to 5000, and `next_cursor` says whether more remain. A script
  that read the whole list must follow `next_cursor` (#219).
- **Breaking for scripts that call the API.** `limit` on `/api/alerts` and
  `/api/visitors` must now be a whole number of 1 or more. A `limit` of 0
  or a negative number used to give the default page and is now a 400
  (#220).
- `/api/canaries/{id}/runs` used to return a fixed 50 runs; it now returns
  50 unless you ask for another `limit`, and pages with `next_cursor`
  (#220).
- A canary is now named `canary` in query strings: `/api/alerts?canary=`
  and `/api/findings?canary=`. The old names still work for one more
  release (see Deprecated) (#221).
- Dashboard JSON answers now carry `Cache-Control: no-store` and
  `X-Content-Type-Options: nosniff`, so a browser or proxy does not keep
  private data. The app's own files under `/assets/` are cached for a year
  (`immutable`), and the page itself is always rechecked (`no-cache`)
  (#218).

### Fixed

- An upgrade block pasted in a directory you cannot write to no longer
  removes a canary's lures before it fails. It now checks that it can write
  `opencanary.conf` first, and stops with nothing removed if not (#235).
- Small screen faults (#235): the new recovery codes sheet cannot be closed
  while the codes are being made; a visitor's span reads "1 day" and whole
  days rounded down; an empty visitors list no longer mentions 90 days;
  changing a password after an administrator reset it shows the server's
  reason instead of the identity-provider sentence; a keep-periods form
  whose first read failed asks again at the next refresh; a scanner no
  longer shows a persona; and an address's open raw lines stay open when a
  refresh brings a later hit.
- The visitors page now says how many addresses touched a canary in the
  range, not just how many it has loaded, and "older" keeps the whole list
  you opened up to date on every refresh instead of dropping an address
  (#235). `/api/visitors` gains `total`.
- The cage page now says how many addresses are in the range, not how many
  rows it holds (at most 100), in the summary, the footer and the events
  heading ("100 of 250 visitors") (#357).
- The visitors page reaches every address in the range again: past 1000,
  "older" reads on page by page, as it did in 0.2.1 (#357).
- Release mirroring copies every image's version and attestation tags
  and checks every `latest` before it moves any public `latest`, so a
  failure part-way no longer leaves the public registry with a mix of old
  and new `latest` tags (#235).
- A refused admin change on the canary page now says why: changes are
  off until `BIRDCAGE_PUBLIC_URL` is set, or birdcage must be opened at
  that address. Before, it said "Not allowed with this account." (#235)
- A self-test on a canary that has not been heard from yet, or has no
  ports, now says so; other refusals no longer suggest trying again
  (#235).
- The weekly staleness check no longer makes a pinned version wait out
  the 3-day quiet period when a newer release fixes a known advisory
  against it (#308).
- CI: the ceiling check compares a branch with where it left its
  target, so a ceiling the target lowered since no longer fails a branch
  that left it alone; the tool download scripts set connect, total-time
  and size limits on every download (#235).
- The self-test and the canary page use the SNMP port the agent actually
  bound, so a listener moved with `MOCKINGBIRD_SNMP_LISTEN` no longer
  fails its self-test; an SNMP listener that failed to bind or stopped
  shows as not answering. Upgrade birdcage before its agents: an older
  birdcage refuses heartbeats carrying the new `snmp_port` field (#235).
- An event row no longer names one port when the visitor touched
  several services or canaries; it names the services and the canary
  count instead (#245).
- A wrong password or code when you shorten how long data is kept now
  says so and keeps the number you typed. Before, the dashboard loaded
  again with no explanation. An admin with no password of their own is now
  told that one is needed (#235).
- A canary tile in maintenance no longer has the critical outline (#235).
- The queued self-test poll sends no requests while the tab is hidden and
  resumes when it is visible again (#235).
- A scan that birdcage refuses as too large (more than 10,000 findings,
  for example) is no longer sent again every cycle for ever. nightjar now
  reports it once as a failed scan, whose reason says what birdcage
  refused (#235).
- The first-admin setup code is written to the log only once every port
  birdcage listens on is open. A start that fails because a port is
  already in use no longer prints a code (#235).
- Text that birdcage shortens to a limit (a scan's database refresh error
  and a failed scan's reason) is now cut between characters. A cut through
  an accented letter or other multi-byte character left text that a
  Postgres database refuses, so a good scan could be answered with a
  server error (#235).
- Starting birdcage, or running `birdcage auth reset`, with a sign-in key
  file other than the one the accounts were sealed under now says what to
  do: put the original key file back, or restore the database together with
  its key file. Before, it suggested a setting birdcage does not have.
  Sign-in data from before 0.2.1 is refused before the key is tried (see
  above); `birdcage auth reseal` with the wrong key file there still says a
  store "did not decrypt" (#350).
- When `BIRDCAGE_PUBLIC_URL` is set but passkeys cannot work there, the
  start-up log now says so and why: an IP address, a host name that is not
  a full domain name, or an address that is not https (#350).
- Going back to an older birdcage on the same database and then upgrading
  again no longer loses alerts that should be kept for good. Alerts the
  older version stored are now checked at the next hourly run, before any
  alert is removed by age, and the disk budget never removes an alert that
  has not been checked. The first run after this upgrade checks every stored
  alert once, which can take a while on a large database; until it has, the
  disk budget removes nothing, and says so in the audit log if the alerts
  are over the budget. That check uses the inside ranges set now, so if you
  widened `BIRDCAGE_INTERNAL_RANGES` since an alert arrived, the alert may
  become protected; no alert loses its protection. An admin can remove
  protected alerts with `DELETE /api/admin/alerts/protected` (#235).

### Deprecated

These old forms still work in this release and are removed in the next
minor release. Move to the new form now.

- `GET /api/canary?id=<id>`: use `GET /api/canaries/<id>` (#221).
- `before=` on `/api/alerts` and `/api/visitors`, and the `next_before`
  field they answer with: use `cursor` and `next_cursor` (#220).
- `truncated` on `/api/findings`: it is `true` exactly when `next_cursor`
  is not `null`, so read `next_cursor`. `/api/scans` answers with it too,
  for the same one release only (#219, #220).
- `instance=` on `/api/alerts` and `agent_id=` on `/api/findings`: use
  `canary=`. birdcage logs a warning the first time one is used, and
  sending both names with different values is a 400 (#221).
- The `error` member on `/ingest/` failures, kept so agents one release
  behind still read it: read `detail` instead (#217).

### Security

- An approval mail with a malformed header is now refused, and the reason
  says so (#360). Mail programs write well-formed headers, so a normal
  reply is not affected.
- The honeypot image now carries urllib3 2.8.1, which fixes
  CVE-2026-141412, CVE-2026-141413, CVE-2026-141414 and CVE-2026-141415.
- The Postgres driver is now pgx v5.14.1, which fixes four advisories
  (GHSA-w722-7wvf-5whx, GHSA-xj8m-whmx-jxhc, GHSA-6h54-xp68-7vc5 and
  GHSA-m6r9-8553-h4xj). None affects birdcage set up as documented.
- The app shell now sends a Content-Security-Policy (`default-src 'self'`,
  no inline script), `Referrer-Policy: no-referrer` and `frame-ancestors
  'none'`, so the dashboard cannot be put in another site's frame. Every
  file it serves also carries `X-Content-Type-Options: nosniff` (#218).
- A stolen scanner token can no longer grow the database through a
  scan's `reason`, `engine.name` or `engine.version`: over 4096, 64 and 64
  bytes they are refused with `400` and nothing is stored (#235).
- A payload `node_id` that disagrees with its token is now logged cut
  to 64 bytes, so a stolen canary token cannot write very large log lines
  (#235).
- birdcage logs a warning, and carries on, when a secret file (sign-in
  key, GeoIP keys, SSO client secret) can be read by group or others
  (#235).

## [0.2.1] - 2026-12-14

### Security

- The SMB canary image includes a security update. If you run one, replace it
  when you upgrade.

### Changed

- `birdcage agent enrol` and `agent upgrade-command` now print the published
  images at the server's own version (`ghcr.io/tomlawesome/<name>:vX.Y.Z`)
  when the server is a release build, so the printed commands can be pulled
  as printed. A development build keeps the short `:latest` names, and the
  image variables still override (#333).
- `birdcage settings set` now checks `release_address` (an `https://` URL
  with a host, no user name, query or fragment) and `admin_approval_address`
  (one bare email address). A value already stored is left alone (#331).
- The hit label on the activity band names the canary by its name, not its
  internal id (#336).
- With `BIRDCAGE_PUBLIC_URL` set, the log line with the first-admin setup
  code also carries `<public url>/setup#code=<code>`; opening it fills in
  the setup code field (you still submit it) and then removes the code
  from the address bar. The code is in the fragment, so it is never sent to
  the server or its logs (#324).
- At start-up birdcage now rewrites its sign-in data (accounts, API tokens
  and sign-in history) in a newer sealed format, and logs a `re-sealed`
  line for each part it rewrites. Older releases cannot read that format:
  **back the database up before upgrading**, because going back to an
  earlier release needs that copy. A part that cannot be rewritten stops
  start-up with an error naming it (#313).
- Release process: the owner opens the `preview` -> `main` merge request
  from a ready `glab mr create` command the agent hands over, because one
  the bot opens from `preview` gets no pipeline (#326).
- Release process: a push to `main` no longer re-runs the test gate, since
  `main` ships the images `preview` built and tested. A release whose
  source differs from what `preview` tested is refused; promote through
  `preview` again (#327).

## [0.2.0] - 2026-12-11

### Added

- The dashboard now needs a sign-in (#8). Everything under `/api/` answers
  `401` without a signed-in session or a read API token, so a script that
  called the API before must now send a token. Accounts live in your
  database, sealed under a key file, and a restart signs everyone out.
  **Before upgrading, make a key file of at least 32 bytes and set
  `BIRDCAGE_AUTH_KEY_FILE` to its path: birdcage will not start without
  it.** Back the file up apart from the database; losing it loses every
  account. See "Sign-in" in `docs/configuration.md`. Optional settings:
  `BIRDCAGE_PUBLIC_URL`, `BIRDCAGE_AUTH_ADMIN_PASSKEY`,
  `BIRDCAGE_OIDC_ISSUER`, `BIRDCAGE_OIDC_CLIENT_ID` and
  `BIRDCAGE_OIDC_CLIENT_SECRET_FILE` (single sign-on, all three or none),
  `BIRDCAGE_TRUSTED_PROXIES` and `BIRDCAGE_CLIENT_IP_HEADER` (behind a
  reverse proxy), and `BIRDCAGE_GEOIP_IPINFO_TOKEN_FILE` or
  `BIRDCAGE_GEOIP_MAXMIND_ACCOUNT_ID` with
  `BIRDCAGE_GEOIP_MAXMIND_LICENCE_KEY_FILE` (country shown with each
  sign-in).
- The first admin can only be made with a one-time setup code that birdcage
  writes to its log on a first start, on the line containing `with setup
  code`, whatever `BIRDCAGE_LOG_LEVEL` is. A restart gives a new code. If
  birdcage starts with no accounts but can tell some existed (a wrong
  database, or a restore that lost them), it refuses to start instead of
  offering a new setup code; `birdcage auth reset` is the deliberate way
  past that (#164).
- When `BIRDCAGE_PUBLIC_URL` is an `https://` address on a domain name,
  every admin must hold a passkey and is held at a screen that adds one
  until they do. Set `BIRDCAGE_AUTH_ADMIN_PASSKEY=optional` to waive that,
  or `required` to insist on it. On an address browsers cannot make a
  passkey for (an IP address, plain `http://`) it is optional, and
  `required` there stops birdcage from starting (#180).
- Each person can change their password, set up an authenticator app, make
  recovery codes and add, rename and remove passkeys from the name at the
  top right. Admins get a `SETTINGS` page in the rail to let people in,
  make or stop admins, reset passwords, clear second steps and make or
  revoke read-only API keys. A new account with no second step can add one
  for five minutes after its password sign-in without typing the password
  again (#276, #289, #281).
- Alerts, sent mail and history are now removed after a keep period instead
  of being kept for ever (#49). Defaults: `BIRDCAGE_ALERTS_KEEP_DAYS` 180,
  `BIRDCAGE_MAIL_KEEP_DAYS` 30, `BIRDCAGE_HISTORY_KEEP_DAYS` 365; `0` keeps
  that data for good. An admin can also change them on the Settings page,
  and a setting in the environment wins over the saved value. Alerts from
  your own network that carry something a visitor tried, and the
  poisoner's, are protected and removed only by an admin
  (`DELETE /api/admin/alerts/protected`, with the admin's password and a
  second step). Repeated alerts from one source are folded: the first 5 a
  minute are kept whole and the rest are counted into the fifth row.
- Unprotected alerts are also kept under a disk budget, removed least
  valuable first once it is exceeded: `BIRDCAGE_ALERTS_MAX_BYTES` (SQLite:
  a quarter of the disk the database is on, at least 512 MB; Postgres: off
  until you set it) and `BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES` (a tenth of
  the budget, at least 128 MB, which only warns). Values are bytes, or
  digits followed by `MB` or `GB`; `0` turns one off (#49).
- Scanner findings are removed by age: a fixed finding last seen, and a scan
  record received, more than `BIRDCAGE_FINDINGS_RETENTION_DAYS` days ago
  (default 90; `0` keeps them for good) goes, except each agent's newest
  scan records and open or accepted findings (#216, #213).
- The Visitors page is back: every address that touched a canary in the
  chosen range, newest first, opened from the status strip's "N visitors"
  or the rail (#257).
- The SMB lure and SNMP listener are now listed on the canary page and
  checked by the self-test (#243).
- `birdcage crowdsec add <ip> --reason "<why>"` places a permanent ban in
  your CrowdSec Local API, only on request. It is off unless you set
  `BIRDCAGE_CROWDSEC_LAPI_URL`, `BIRDCAGE_CROWDSEC_MACHINE_ID` and
  `BIRDCAGE_CROWDSEC_PASSWORD_FILE` (and, for a private CA,
  `BIRDCAGE_CROWDSEC_CA_FILE`). It needs CrowdSec 1.6.6 or later (#4).
- Releases now also publish the `latest` tag on GHCR, at the same digest as
  the release tag (#304).

### Changed

- Honeypot canaries now show a lure persona (`nas` or `server`) with its own
  hostname and address in their banners. Telnet, mysql, mssql, rdp, sip and
  tftp lures are closed in every persona, so those alerts no longer arrive
  (ADR-0019, #141).
- `birdcage agent enrol` for a honeypot now requires `--address`, for example
  `--address 192.0.2.10`.
- `birdcage agent upgrade-command` refuses for a canary enrolled before
  personas unless given `--hostname` and `--address`.
- Upgrading rewrites the sign-in accounts document to a newer version on the
  first sign-in. Going back to an earlier image afterwards locks every
  account out unless the accounts document from before the upgrade (the
  `accounts` row of the `auth_documents` table in the database) is restored;
  back the database up first. See "Rolling back after an upgrade" in
  `docs/configuration.md`.
- A dashboard left open and untouched now signs itself out after the idle
  limit: its own background refreshes and event-stream reconnects no longer
  count as activity (#190).
- The dashboard is laid out to scroll instead of clipping below 1600 by
  1000 pixels, the empty-install screen says what to do next, and the
  rail and top row lose their dead entries and inert buttons (#168).
- The sign-in screen has new motion between its states; reduced-motion
  settings are respected (#261).
- The canary page's "run the self-test now" and "mark as maintenance"
  buttons, and the silent tile's, are shown to admins only, and the routes
  behind them refuse everyone else. They accept only requests from
  `BIRDCAGE_PUBLIC_URL`, so set it or they are refused (#227, #228).
- When the self-test lookup fails, the canary API now answers `500` instead
  of `200` with the self-test left out, which looked like "no self-test has
  run" (#224).

### Fixed

- A plain `http://` visit to the dashboard's TLS port is now redirected to
  `https://` instead of failing (#212).
- The canary page's "lookback in mikroview" and "raw lines" pills had no
  target and did nothing, so they are hidden until there is somewhere to
  send you; the "open <canary>" pill on a dropped-out row now links to
  that canary (#229).
- False alerts and incidents no longer appear: the agent's own SSH
  readiness check and a self-test's SSH connection no longer show as
  visitors or a flagged sweep (#238, #239); the poisoner's answers and
  visits to ports that have a listener, such as the SMB lure, no longer
  count towards the five-port scan alert (#240, #241); and enrolling a
  canary no longer records a false 59-second "OpenCanary down" incident
  (#244).
- The self-test now covers every lure: a retry of a pending canary tests the
  SMB lure and SNMP too, and the mssql check waits for the server's reply
  before logging in, so it no longer loses its marker on a busy host
  (#253, #254).
- When the cage page cannot work out its figures it now shows an error line
  with a "copy details" button and retries, instead of staying on
  "listening for the cage" (#282).

### Security

- Built with Go 1.27.5 (#203, #204), which fixes six security issues in
  `net/http`, `mime/multipart` and `encoding/json` (CVE-2026-97044, -97047,
  -97048, -97049, -97050, -97053) and still carries Go 1.27.3's `crypto/x509`
  fix (#194). `golang.org/x/net` also moves to v0.64.0 (GO-2026-7051,
  GO-2026-7052); birdcage uses only its `bpf` package.
- A stolen agent token can no longer grow the database without limit: an
  event's `raw` text is cut at 8 KiB, `service` and `source_ip` over 64
  bytes are refused, and `/ingest/scans` takes at most 60 a minute per
  canary (answered `429` with `Retry-After`) (#233).
- `enrol` and the upgrade command refuse to make a new certificate authority
  once certificates have been issued from the current one, so existing
  canaries are not cut off (#214).

## [0.1.0] - 2026-10-03

### Added

- The first release. Six images -- birdcage, mockingbird, opencanary,
  nightjar, smb-lure and holder -- published by digest, each with a
  key-based validation attestation, and mirrored to GHCR.

[Unreleased]: https://github.com/tomlawesome/birdcage/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/tomlawesome/birdcage/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/tomlawesome/birdcage/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/tomlawesome/birdcage/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/tomlawesome/birdcage/releases/tag/v0.1.0
