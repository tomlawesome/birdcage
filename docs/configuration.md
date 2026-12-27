# Configuration

## Storage: `DATABASE_URL`

Birdcage supports two database engines, per
issue #7 -- both are
mandatory in v1, not SQLite-with-Postgres-as-an-option: every migration and
every query in `internal/db` and `internal/store` runs on both, and CI tests
both on every change.

Postgres 18 is the supported and tested version -- CI runs against it
everywhere. Postgres 17 is expected to work but is not promised; the project
moves to each new major as it ships and CI proves it, so 19 will be next.

`DATABASE_URL` selects which one birdcage uses:

| `DATABASE_URL` | Engine | Notes |
| --- | --- | --- |
| unset | SQLite | Falls back to `BIRDCAGE_DB_PATH` (default `birdcage.db`, in the working directory) -- the pre-Postgres default, unchanged. |
| `sqlite:PATH` | SQLite | Opens the file at `PATH`. |
| `postgres://user:pass@host:5432/dbname?sslmode=verify-full` | Postgres | Also accepts the `postgresql://` scheme. `sslmode=verify-full` is mandatory -- see below. |

Whichever engine is selected, birdcage creates its own schema (the `alerts`
and `audit_log` tables) on first start -- there is nothing to run by hand
beyond having an empty database and a user with permission to create tables
in it.

**A Postgres `DATABASE_URL` must set `sslmode=verify-full`, or birdcage
refuses to start** (issue #84).
That database holds every canary's bearer-token hash, the CA, enrolment
sessions and the whole alert history, so a connection to it that could run
unencrypted -- or encrypt without checking which server it actually reached
-- is treated as a plain read of the product's secrets by anything on the
path. `verify-full` is the only one of pgx's five `sslmode` values that
both requires TLS and checks the server's certificate against the hostname
in the URL; `require` and `verify-ca` encrypt without that hostname check,
and `disable`/`allow`/`prefer` can fall back to a plaintext connection.
Birdcage refuses all four, with no override -- this is a fixed policy, not
a per-deployment choice. The refusal happens at start-up, before any
listener binds, and names `sslmode=verify-full` as the fix.

If the server's certificate isn't issued by a CA your system already
trusts (the common case for a private or self-hosted Postgres), add
`sslrootcert=/path/to/ca.pem` pointing at the CA that issued it --
`verify-full` needs that to verify the chain, not just to encrypt.

**Treat a Postgres `DATABASE_URL` as a credential.** It carries a password in
plain text, the same as the CrowdSec/RouterOS service-account credentials
SECURITY.md already covers: environment variable or Docker/Compose secret,
never in a committed config file, never logged (birdcage's own logging
redacts the userinfo portion before writing a line that mentions it, but
don't rely on that as the only safeguard).

## Backup and restore

Alongside the database, back up the sign-in key file
(`BIRDCAGE_AUTH_KEY_FILE`) **separately** from it, and the CA directory
(below). Losing the key file loses every account -- see
[Sign-in](#sign-in).

The full records of folded repeat events are not in the database, so they are
not in a backup either; only their count and the time of the last one are.

A restore brings back only what had not yet expired when the backup was
taken. Protected alerts are never removed by age, so a restore keeps them; see
[Keeping old alerts, mail and history](#keeping-old-alerts-mail-and-history).

### SQLite

The whole database is one file (`BIRDCAGE_DB_PATH`, default `birdcage.db`).

- **Simplest**: stop birdcage, copy the file, restart. SQLite's on-disk
  format has no in-progress-write state once the process holding it is gone,
  so a plain file copy while stopped is a complete, consistent backup.
- **Without stopping birdcage**: use SQLite's own online backup, which is
  concurrency-safe against another connection writing to the database:

  ```
  sqlite3 birdcage.db ".backup birdcage-backup-$(date +%Y%m%d).db"
  ```

To restore, stop birdcage, replace the database file with the backup, and
restart.

### Postgres

Use Postgres' own dump/restore tools against the `DATABASE_URL` birdcage is
configured with (or an equivalent connection to the same server/database).

Back up:

```
pg_dump --format=custom --file=birdcage-backup-$(date +%Y%m%d).dump \
  "postgres://user:pass@host:5432/dbname"
```

Restore into a fresh, empty database (birdcage recreates its schema on next
start if the target is genuinely empty, but restoring the dump is what
brings back the data):

```
pg_restore --clean --if-exists --dbname="postgres://user:pass@host:5432/dbname" \
  birdcage-backup-20260101.dump
```

**Check the target before running this.** `--clean --if-exists` drops
anything already in the target database that isn't in the dump, with no
confirmation prompt -- if the connection string above is copied unchanged
from the backup example, this wipes whatever birdcage has written since
that backup was taken. Confirm the connection string points at the
intended restore target, not the live database, before running it:

```
psql "postgres://user:pass@host:5432/dbname" -c 'select current_database();'
```

Stop birdcage before restoring so it isn't writing to the database mid-restore.

The totals of what alerts take are recounted a few minutes after each start, so a restore needs nothing extra.

### CA directory

Back up `BIRDCAGE_CA_DIR` (default `/var/lib/birdcage/ca`) alongside the
database, whichever engine is in use, and restore it before starting
birdcage on the restored data -- every enrolled canary's client
certificate and the dashboard's own certificate chain to the CA key in
that directory, so a restore that omits it cannot be used as it stands:
once any client certificate has been issued, birdcage refuses to start
without the CA rather than mint a new, unrelated one.

If the CA is lost and no backup of it exists, `birdcage ca reset`, run in a one-off container (see
[Commands that only touch the database](#commands-that-only-touch-the-database)),
is the deliberate way back. It refuses while the CA is present, and on a fresh
install with no certificate issued. Otherwise it backs up the
database first (SQLite: a consistent copy beside the database file, named
after it plus the time; Postgres: take your own backup with `pg_dump`
above, then pass `--backup-taken`). It prints how many enrolled agents
will need to enrol again and waits for you to type `reset`; anything
else changes nothing. Then it removes every issued client certificate and
records the reset in the audit log, keeping agents, findings and event
history. The next start mints a new CA. Enrol each agent again, and
re-trust the dashboard's new pin if the dashboard uses the minted
certificate.

Birdcage refuses to start unless the restored directory is owned by the
uid the container runs as (1000 in the shipped image) and has mode
`0700`. It does not check the files inside, so restore them with the
modes it created them with -- key `0600`, certificate `0644` -- rather
than leaving the key readable to everyone. A restore made as root usually
loses all of these, so set them before starting:

```
chown -R 1000:1000 /var/lib/birdcage/ca
chmod 0700 /var/lib/birdcage/ca
chmod 0600 /var/lib/birdcage/ca/ca-key.pem
chmod 0644 /var/lib/birdcage/ca/ca.pem
```

### Rolling back after an upgrade

Birdcage's sign-in library (gauntlet) rewrites the accounts document
from version 10 to version 11 on the first save after the upgrade (any
sign-in). Older builds refuse version 11. **After this upgrade, going back
to an earlier birdcage image locks every account out unless the accounts
document from before the upgrade is restored.** The accounts document is the
`accounts` row of the `auth_documents` table in the database (`BIRDCAGE_DB_PATH`
for SQLite, or the `DATABASE_URL` database for Postgres). Back the database up
before upgrading; to roll back, restore that backup (or that row) as well as
running the earlier image.

Release 0.2.1 also rewrote all the sign-in data (the `accounts`, `tokens`
and `signins` rows) in a newer sealed format when it started. Older
releases cannot read that format, so going back to one needs a copy of the
database taken before the upgrade. From 0.3.0 the server no longer rewrites
it; `birdcage auth reseal` is the only thing that does (see
[Sign-in data in the old format](#sign-in-data-in-the-old-format)).

### Sign-in accounts after a restore

The accounts live in the database's `auth_documents` table, sealed under
the key file, so restore the whole database and the key file it was
sealed under.

**An unexpected first run is a warning sign.** If birdcage asks for a
setup code on an install that already had accounts, the database is the
wrong file, its path (`BIRDCAGE_DB_PATH` or `DATABASE_URL`) is wrong, or
the restore missed the `auth_documents` table. Stop, put the right
database back, and do not create a new admin: whoever types a setup code
becomes an admin over all the data.

Birdcage checks this itself. When the first admin registers, it writes an
`accounts_initialised` marker to the `settings` table (not to
`auth_documents`, so a restore that loses the accounts keeps it), beside
the `user.register` audit row. When a start finds no account but either of
those, an account has existed before: birdcage refuses to start, says
which it found, and logs no setup code. Put the right database back and
start again. Agents, findings, failed sign-ins and other history do not
count, so a fresh install that enrols agents or sees sign-in attempts
before its first admin still starts and logs a setup code. The check is
against mistakes, not against someone who can write to the database.

Only if the accounts are lost for good and you mean to create a new first
admin over the existing data, run `birdcage auth reset` in a one-off container (see
[Commands that only touch the database](#commands-that-only-touch-the-database); it takes the
same `BIRDCAGE_AUTH_KEY_FILE` and database settings as the server). It refuses
while any account exists, and when no account has existed ("nothing to
reset"). It says what it found and waits for you to type `reset`; anything
else changes nothing. Then it records the reset in the audit log and lets
the next start log a setup code. It deletes nothing: agents, findings and
history are kept. It prints no setup code itself. The reset is used up
once an account exists, so if the accounts go missing again later,
birdcage refuses again. There is no setting that turns the check off.

### Sign-in data in the old format

Releases before 0.2.1 sealed the sign-in data (the `accounts`, `tokens`
and `signins` rows of `auth_documents`) in an older format. Release 0.2.1
rewrote it when it started. From 0.3.0, birdcage refuses the old format:
it does not start, changes none of the sign-in data, logs no setup code,
and the error names the parts that are old. `birdcage auth reset` stops
with the same error.

You will meet this in two honest cases: you upgraded straight from 0.2.0
or older, or you put back a database backup made by one. In either case
stop birdcage and run `birdcage auth reseal` in a one-off container (see
[Commands that only touch the database](#commands-that-only-touch-the-database)).
It lists what is old and waits for you to type `reseal`; anything else
changes nothing. Then start birdcage again.

**If you did neither, do not run it.** Someone who can write to the
database has put an old copy of the sign-in data back, and running the
command would make its accounts, passwords and API tokens the current
ones. Restore the whole database from your newest backup and check who
can write to it. If the error says some of the sign-in data is already in
the current format, this database has been rewritten before, so a plain
upgrade is not the cause.

birdcage cannot tell these cases apart by itself: the old data looks the
same in both. That is why the step is yours. The check only covers data
from before 0.2.1; an old copy made by 0.2.1 or later is still accepted
after a restart.

By the time birdcage refuses, it has already updated the database's
tables for this release. Going back to an older release still needs the
backup you took before upgrading.

## Keeping old findings: `BIRDCAGE_FINDINGS_RETENTION_DAYS`

A scanner agent posts its current vulnerability findings with every scan.
A finding that stops being reported is marked fixed and kept for a while,
so you can see what was there. `BIRDCAGE_FINDINGS_RETENTION_DAYS` says for
how long.

| Value | What happens |
| --- | --- |
| unset or empty | 90 days. |
| a whole number, such as `30` | Fixed findings last seen more than that many days ago are removed, and so are scan records received more than that many days ago. Write digits only. |
| `0` | Nothing is removed by age: fixed findings and scan records are kept for good. |
| over `366000` (about 1,000 years) | Treated like `0`: everything is kept. |
| anything else (negative, signed such as `+30`, a fraction, `90d`, text) | Birdcage refuses to start and names the setting. |

The removal happens each time an agent posts a scan, for that agent only.

- Open and accepted findings are never removed by age, however old.
- The agent's newest scan record, and its newest successful one, are
  always kept, even when older than the window, so the dashboard can
  still say whether its last scan worked and when one last did.
- A scan record whose time cannot be read is left in place and named in
  the log; it never stops a scan from being stored.
- Each scan that removes something writes one audit log entry giving how
  many fixed findings and scan records went, not one per finding.
- Whatever this is set to, including `0`, no agent keeps more than 50,000
  fixed findings: past that, the oldest fixed ones are removed.

## Keeping old alerts, mail and history

Birdcage removes expired data itself, in the server process, once within ten
minutes of starting and then hourly. Three settings say how long to keep it:

| Setting | Data | Default |
| --- | --- | --- |
| `BIRDCAGE_ALERTS_KEEP_DAYS` | alerts (not protected ones, below) | 180 |
| `BIRDCAGE_MAIL_KEEP_DAYS` | sent mail | 30 |
| `BIRDCAGE_HISTORY_KEEP_DAYS` | finished state periods, self-test runs and their targets, revoked tokens, finished enrolments, expired client certificates | 365 |

Values are read like `BIRDCAGE_FINDINGS_RETENTION_DAYS` above: unset or empty
gives the default, digits only, `0` keeps that data for good, and over `366000`
counts as `0`, however many digits it has (the findings setting refuses to
start on a number too long to fit). Anything else makes birdcage refuse to
start and name the setting. Unset them unless you need a different period.

An admin can also change each period on the dashboard's Settings page. A
saved period is stored in the database and used from the next hourly run,
with no restart. A setting above, when present and not empty, wins over the
saved value: the page then shows the period as set on the host, and it
cannot be changed there. Remove the setting and restart to bring the saved
value back. Shortening a period, or giving a number after "for good", asks
for the admin's password and second step again.

- Age is counted from `received_at` (alerts), `sent_at` (mail), `ended_at`
  (state periods), `completed_at` or else `deadline_at` (self-test runs; each
  agent's newest run and its latest completed run are kept), `revoked_at` (tokens), `burned_at` or else the
  last passed deadline (enrolments in a final state), and `not_after` (client
  certificates that have already expired; a revoked certificate that has not
  expired stays).
- Unsent mail, open state periods, active tokens, live enrolments and
  unexpired certificates are never removed.
- **Protected alerts are never removed by age**, whatever the setting. An
  alert is protected when it is not a self-test probe and either comes from
  the poisoner, or comes from inside your network (private and link-local
  addresses, plus `BIRDCAGE_INTERNAL_RANGES`) and either carries something
  the visitor tried (a credential, path, share, file, caller or command) or
  has a raw record that is not readable OpenCanary data. The mark is set when
  the alert arrives and never changes: removing a range later does not
  unprotect it. Alerts stored by an older version, before an upgrade or during
  a rollback, are marked at the next hourly run, before it removes any alert
  by age; if that fails, the log says so every hour and no alert is removed by
  age until it succeeds. The disk budget never removes an alert that has not
  been checked either: while any alert older than 24 hours is unchecked it
  removes nothing at all (see below).
  Internet sources are never protected.
- **Only an admin removes protected alerts**, with `DELETE
  /api/admin/alerts/protected` from a signed-in browser session (there is no
  screen for it yet). The request gives `ids` (1 to 1,000 alert ids) or
  `before` (a time at least 24 hours ago), and the admin's password and a
  second step: an authenticator or recovery code, or a passkey. Alerts
  received less than 24 hours ago are refused. A request by `ids` is all or
  nothing: if any id is missing, not protected or too young, nothing is
  deleted and the answer lists them (for each of the three groups, the first
  50 ids and a count of all of them). It deletes oldest first, 500 at a time,
  and never touches unprotected alerts. Each request writes one
  `alerts.protected_deleted` audit row with the number of rows deleted (a
  folded row counts once), the ids or the cutoff, the oldest and newest
  alert, and the admin's name. If it stops part-way, the rows already gone
  stay gone and the row says `incomplete`. A large delete also writes a
  start record (`alerts.protected_delete_started`) with its first batch. A
  start record with no closing record after it means a delete began and did
  not finish.
- **Repeated alerts are folded.** When one source keeps hitting the same
  service and port on one canary, birdcage stores the first 5 alerts of that
  kind in a minute whole, and counts the rest into the 5th row instead of
  storing them. A row then carries `repeats` (how many events it stands for)
  and `last_received_at` (when the newest of them arrived). What is kept: who,
  what, when and how many, and the full record of the first 5 each minute.
  What is not kept: the full record of the rest. Alerts that are protected
  (above) are counted apart from unprotected ones, and self-test, poisoner and
  source-less alerts are never folded. Totals count events, not rows. An
  event the agent sends again after a lost acknowledgement is counted once:
  birdcage remembers the ids of the events it has counted for 10 minutes.
  That memory is not kept across a restart and holds 200,000 ids, so a batch
  sent again after a restart, more than 10 minutes late, or during a very
  large flood can be counted twice; each such resend can make a count read
  high by up to one batch (100 events). The counting state is held in
  memory, so after a restart the next alert of each kind is stored whole.
- Removal is done 500 rows at a time, each batch committed on its own, so
  a stop part way leaves only whole batches and the next run finishes the
  rest. A row whose time cannot be read is left in place and named in the log.
- Each run that removes something writes one audit log entry per kind
  (`alerts.retention_pruned`, `mail.retention_pruned`,
  `history.retention_pruned`) with the count, the cutoff and the setting name,
  and one INFO log line. A kind that fails logs an ERROR naming it and does not
  stop the others.

## Keeping the alerts under a disk budget

Besides the keep periods above, birdcage keeps the unprotected alerts under a
size budget, so a flood cannot fill the disk. Once a minute it reads the
running total of what unprotected alerts take (400 bytes a row plus the length
of the detail line). If that is over the budget it removes alerts, least
valuable first, until the total is at 90% of the budget. Two settings:

| Setting | Meaning | Default |
| --- | --- | --- |
| `BIRDCAGE_ALERTS_MAX_BYTES` | the budget for unprotected alerts | SQLite: a quarter of the disk the database file is on, measured at start-up, at least 512 MB. Postgres: none; the budget is off until you set it. |
| `BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES` | the size protected alerts are warned about, measured against (see below) | a tenth of the budget, at least 128 MB. With no budget (`BIRDCAGE_ALERTS_MAX_BYTES` is 0, the Postgres default), 0: no protected-store warnings and no band, unless you set it. |

A value is whole bytes in digits, or digits followed by `MB` or `GB` with no
space (1,024-based): `536870912`, `512MB`, `10GB`. `0` turns that budget (or
those warnings) off. Unset or empty gives the default. Anything else makes
birdcage refuse to start and name the setting. On Postgres there is no default:
the server cannot see the size of the database server's disk, so the budget is
off until you set `BIRDCAGE_ALERTS_MAX_BYTES`. At start-up birdcage logs the
budget in force and whether it was set, measured or the 512 MB floor (used too
when the disk cannot be measured, with a warning). When the budget is 0 the line
says it is off and why (`set to 0`, or `no default on Postgres`). The disk size
on Linux is the number of blocks times the fragment size the filesystem reports.

What goes, in this order, oldest first within a step; a step is used up before
the next starts, and the run stops as soon as the total is at 90% of the budget:

| Step | What goes | What is still there afterwards |
| --- | --- | --- |
| 1 | Self-test traffic | the self-test record itself |
| 2 | Rows of one-off outside addresses where nothing was tried (port scans, bare connects), except each address's first row of each UTC day and rows that carry a count | first sight of every address every day; every attempt; every count |
| 3 | The same, where something was tried | who, when and how many, for every address |
| 4 | What steps 2 and 3 left of one-off outside addresses | sweeps, repeats, inside addresses |
| 5 | Rows of outside addresses that swept (two canaries within 15 minutes) or repeated (one canary on three UTC days), in the same three passes | inside addresses |
| 6 | Every other unprotected row: inside addresses, anything earlier steps passed over | protected alerts |

The dashboard's storage band names what is still kept at the step clean-up has
reached, and a band hidden at one step comes back when a later step is reached.

- Nothing received in the last 24 hours is touched, and protected alerts never
  are, whatever the step says.
- An address that only floods (one canary, one day) is a one-off visitor. An
  address that earns the sweep or repeat mark keeps it, even after the rows that
  earned it are removed.
- From step 4 the keep period is no longer being held. If every step is used up
  and the total is still over the budget, nothing more is removed, writing
  continues, and the state reads `over budget`.
- While an alert older than 24 hours has not been checked for protection yet
  (after an upgrade, or after going back to an older version), the clean-up
  removes nothing: until every alert is checked it cannot keep to the order
  above. If the total is over the budget meanwhile, the state reads `over
  budget`, and birdcage writes one `alerts.budget_exceeded` audit row and one
  WARN log line saying it is waiting, repeated once a day while it lasts.
  Checking is done by the hourly run and normally takes minutes. If it keeps
  failing, the hourly ERROR `retention failed for alerts` says why, and nothing
  is removed by size until it succeeds: the disk can fill.
- The check does nothing until this process has recounted the running total
  once (the first hourly retention run, retried each hour with an ERROR line if
  it fails). That first run comes about 5 minutes after start-up, so the budget
  first acts at about 6 minutes, on the next minute's check.
- A run removes in batches of 500 rows, each committed on its own, and stops
  after 20 seconds of work (it always finishes the batch it has begun); the
  next minute carries on from where it stopped. Every statement runs under a
  5-second limit, so ingest is never held for long: a statement that passes it
  is cancelled and the run fails with an ERROR naming the step. A run that
  removed anything writes one `alerts.size_pruned` audit row (rows removed per
  step, the size before and after, the budget, the last step it executed and
  whether it got to 90%). The count of rows removed is kept in the database
  with each batch until an audit row reports it, so a failure or a kill loses
  no count: the row is then written by the closing attempt of the failed run, or
  by the next minute's check, marked `"incomplete": true`. Going over budget with nothing left to remove,
  or while the clean-up is waiting for unchecked alerts, writes one
  `alerts.budget_exceeded` audit row and one WARN log line, repeated once a day
  while it lasts.
- Protected alerts are counted apart. When they reach 80% of
  `BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES`, and again at 100%, birdcage writes one
  WARN log line and one `alerts.protected_store_warning` audit row, repeated once
  a day while it holds. Nothing is removed.

The budget counts data held, not the size of the database file. On SQLite the
file settles at its peak: removing rows leaves free space inside the file, which
later alerts reuse, but the file does not shrink on its own. On Postgres the
space of removed rows is reused once (auto)vacuum has processed the table; the
files do not shrink without `VACUUM FULL`. The clean-up also relies on a new
index, `idx_alerts_source_day`, which adds about 40 bytes a row that the counted
size does not include.

## Dashboard TLS

Issue #63, owner decision: "we must never allow the GUI to run without
https in some form." `BIRDCAGE_HTTP_ADDR` (default `:8080`), together
with `BIRDCAGE_HTTP_TLS_CERT` / `BIRDCAGE_HTTP_TLS_KEY`, decides which of
four modes birdcage runs, or refuses to start -- it never raises a
plaintext listener reachable off loopback, and there is no fifth mode.

1. **Operator-supplied certificate.** Set both `BIRDCAGE_HTTP_TLS_CERT`
   and `BIRDCAGE_HTTP_TLS_KEY` to PEM file paths (both or neither -- one
   alone is a startup error). birdcage serves HTTPS on
   `BIRDCAGE_HTTP_ADDR`, TLS 1.3 minimum, HTTP/1.1 only -- the same
   floor as the canary ingest listener. The pair is reloaded from disk
   whenever either file's mtime changes, checked on every handshake, so
   renewing a certificate in place (a certbot hook, for example) takes
   effect on the next connection with no restart; if a reload fails
   (caught mid-write) birdcage keeps serving the last good pair and logs
   one warning per failed change, not per handshake.

   ```
   docker run \
     -v /etc/letsencrypt/live/birdcage.example.com:/tls:ro \
     -e BIRDCAGE_HTTP_ADDR=:8080 \
     -e BIRDCAGE_HTTP_TLS_CERT=/tls/fullchain.pem \
     -e BIRDCAGE_HTTP_TLS_KEY=/tls/privkey.pem \
     -p 8080:8080 \
     birdcage
   ```

2. **A certificate birdcage mints itself, from its own CA.** The
   default: no certificate configured, and `BIRDCAGE_HTTP_ADDR`'s host is
   anything other than loopback -- including the documented default
   `:8080`, `0.0.0.0`, a real hostname or a LAN IP. birdcage mints a leaf
   certificate for the dashboard from the same CA `BIRDCAGE_CA_DIR`
   builds for the canary ingest listener (owner decision, 2026-09-20:
   "We serve a certificate generated from birdcage's CA, specifically
   for the front end unless a user provides their own"), and serves
   HTTPS with it, same TLS 1.3 floor and HTTP/1.1-only posture as mode 1.

   Because birdcage's CA isn't in any browser's trust store, the first
   visit warns. Two ways to make that warning go away, and only one of
   them fixes it rather than working around it:

   - **Install birdcage's CA certificate** in the browser or OS trust
     store (`birdcage.pem`, at `BIRDCAGE_CA_DIR/ca.pem` inside the data
     volume) -- then every certificate this CA issues is trusted, on
     every machine you install it on, until it's replaced. birdcage logs
     the CA's pin (SHA-256 of the certificate) at startup so you can
     confirm you're installing the right one:
     `dashboard TLS mode: certificate minted from birdcage's own CA
     (pin=...), covering: ...`.
   - **Click through the warning.** Works, but trains you to click
     through a warning on the one screen where that habit is most
     costly.

   **Which names the certificate covers matters**: a certificate for the
   wrong name warns even after the CA is installed. Set
   `BIRDCAGE_DASHBOARD_HOST` to a comma-separated list of the
   hostnames and/or IP addresses you actually browse to, and birdcage
   uses exactly those, nothing guessed:

   ```
   docker run \
     -e BIRDCAGE_DASHBOARD_HOST=birdcage.lan,192.0.2.30 \
     -p 8080:8080 \
     birdcage
   ```

   Leave it unset and birdcage guesses: this machine's hostname, every
   non-loopback IP address on any interface, and
   `localhost`/`127.0.0.1`/`::1`. That covers the common case of
   browsing to the LAN IP from another machine on the same network
   without any configuration, but a guess is still a guess -- if the
   dashboard is reachable by a name the guess doesn't include (a DNS
   name pointed at it, a second NIC), set `BIRDCAGE_DASHBOARD_HOST`
   explicitly. The startup log line above names exactly what the guess
   covers.

3. **Plain HTTP bound strictly to loopback.** No certificate configured,
   and `BIRDCAGE_HTTP_ADDR`'s host is `127.0.0.1`, `::1` or `localhost`
   (e.g. `BIRDCAGE_HTTP_ADDR=127.0.0.1:8080`), or a unix socket written
   `unix:///path/to.sock` (created mode `0660`; a stale file from an
   unclean shutdown is removed automatically). This is for a reverse
   proxy that terminates TLS itself and reaches birdcage over loopback
   or a shared volume -- see the nginx example below. Kept deliberately
   (owner decision, 2026-09-20) alongside mode 2: the line the product
   holds is "no plaintext over a network", not "no plaintext at all",
   and a listener that can't be reached off the box or outside a shared
   volume is already on the right side of that line.

In modes 1 and 2, an `http://` visit to the dashboard's port is
redirected to `https://` on the port the browser used, but only for a
name the certificate covers; any other name gets a bare `400`. Nothing else is
ever served over plain HTTP there (#212).

ACME (automatic certificate issuance/renewal) was considered and ruled
out (owner decision, 2026-09-20): it would need a third-party Go module
this project has not approved, for a convenience (external TLS
termination) that isn't the point -- the point is that the dashboard is
never served over plain HTTP, and mode 2 already guarantees that with
nothing birdcage doesn't already build for itself.

An address that isn't valid at all -- no port, or a `unix://` path that
isn't absolute -- refuses to start rather than guessing what was meant.

## Sign-in

The dashboard needs a sign-in
(issue #8,
ADR-0016). Everything under `/api/` answers `401` without a signed-in
session or a read API token; the dashboard's own files load without one,
so the sign-in screen can. The canary listeners (enrolment and ingest) are
separate and never use it: canaries keep their own credentials.

Accounts, API tokens and the sign-in history are kept in your birdcage
database (the `auth_documents` table), on SQLite or Postgres alike, and
sealed with a key that is **not** in the database. The first time birdcage
starts with no accounts it writes a one-time setup code to its log
(`docker logs`, or the journal under systemd), on the line containing
`with setup code`; creating the first admin needs that code, and the
first account is always an admin. With `BIRDCAGE_PUBLIC_URL` set, the same
line also holds a link, `<public url>/setup#code=<code>`: opening it fills
the code in for you (you still submit it) and then removes it from the
address bar. The code is in the fragment, which a browser never sends, so
it reaches no server or proxy log. The code is printed whatever
`BIRDCAGE_LOG_LEVEL` is set to, and goes nowhere else: no file, no web
page, no audit row. Each start of a fresh install logs a new code, and
the code from an earlier start stops working. Five wrong codes within a
minute from one address are answered with `429` for a while. Until the
first admin exists, SSO and every dashboard route answer `503`.

**An unexpected first run is a warning sign.** If birdcage asks for a
setup code on an install that already had accounts, see
[Sign-in accounts after a restore](#sign-in-accounts-after-a-restore):
put the right database back, and do not create a new admin. Birdcage
refuses to start in that case when it can tell an account existed.

Accounts that use a password must also
add a second factor (an authenticator app or a passkey) before they can
reach anything. A restart signs everyone out.

Each person manages their own account from the name at the top right of
the dashboard: change their password, set up or turn off an authenticator
app, make new recovery codes, and add or remove passkeys. A new passkey
can be added only when `BIRDCAGE_PUBLIC_URL` is set to an address browsers
can make a passkey for (an `https://` address on a domain name, or
`http://localhost`; see [Admin passkeys](#admin-passkeys)). Otherwise the
menu has no `Passkeys` item, unless the account already holds passkeys:
then the item lists them and can remove them, but not add one. An account
that signs in only through SSO has no local password, so its menu has
only `Sign out`.

Admins also get `SETTINGS`, the last entry in the dashboard's left rail.
There they let people in, make or stop admins, reset a password (the
one-time code is shown once, to hand to the person), clear someone's
second steps, and remove people; and make and revoke read-only API keys,
each lasting a year or never expiring, and shown once when made. Anyone
else has no `SETTINGS` and is refused the page.

After 5 failed sign-ins within a minute, from one client address or
against one account, further tries are answered with `429` for a while.
Repeated lockouts grow longer, up to an hour. A lockout lifts itself.
Another admin can end it sooner with `unlock` on the person's row under
`SETTINGS`. `unlock` asks for your own password, and is never offered on
your own row.

After 50 failed sign-ins in a row an account's password sign-in is
disabled. Another admin can lift it with `unlock` under `SETTINGS`, the
same way, or with `POST /api/auth/users/{id}/unlock` and the body
`{"password": "..."}`, the calling admin's own password. If no admin can,
restart birdcage: when it opens with the only admin disabled it logs
`lift the disable with unlock code <code>`, naming the account, whatever
`BIRDCAGE_LOG_LEVEL` is set to. Send that
code with the admin's username as JSON to `POST /api/auth/unlock`
(`{"username": "...", "unlockCode": "..."}`; the dashboard has no screen
for it). The admin then signs in with their usual password and second
factor. The code lasts until the disable is lifted or birdcage restarts,
and the disable lifts itself 24 hours after it began.

Sign-in and account events (sign-ins, failed sign-ins, API token creation
and revocation, and the like) are written to the audit log.

| Setting | Needed | What it does |
| --- | --- | --- |
| `BIRDCAGE_AUTH_KEY_FILE` | **yes** | Path to a file of at least 32 bytes that every sign-in store is sealed under. Birdcage will not start without it. |
| `BIRDCAGE_PUBLIC_URL` | no | The address people type to reach the dashboard, such as `https://birdcage.example.net`. Passkeys and SSO are built from it; without it both stay off. The admin actions on the canary page (run a self-test now, maintenance, delete protected alerts) and sending a test phone alert also need it: they accept only requests from this address, and without it they are refused (birdcage logs a warning at start). |
| `BIRDCAGE_AUTH_ADMIN_PASSKEY` | no | `required` or `optional`; overrides the admin-passkey rule below. Matched without regard to case and ignoring spaces around it. Any other value is refused, and so is `required` where browsers cannot make a passkey (see below). |
| `BIRDCAGE_PASSWORD_LIST_UPDATES` | no | `off` (the default) or `on`, matched without regard to case. `on` starts the daily fetch of the common-password list; unset or `off` uses only the list shipped inside the release. Any other value is refused at start-up. See [the common-password list](#the-common-password-list-an-outbound-fetch). |
| `BIRDCAGE_GEOIP_IPINFO_TOKEN_FILE` | no | Path to a file holding your IPinfo access token. Turns on country lookup, using IPinfo's free Lite data. Not together with MaxMind: setting both is refused with "choose one country provider". |
| `BIRDCAGE_GEOIP_MAXMIND_ACCOUNT_ID` and `BIRDCAGE_GEOIP_MAXMIND_LICENCE_KEY_FILE` | no | Your MaxMind account ID, and the path to a file holding its licence key. Turns on country lookup, using MaxMind's free GeoLite2 data. Both or neither, and not together with IPinfo: setting both providers is refused with "choose one country provider". |
| `BIRDCAGE_OIDC_ISSUER`, `BIRDCAGE_OIDC_CLIENT_ID`, `BIRDCAGE_OIDC_CLIENT_SECRET_FILE` | no | Single sign-on through an OpenID Connect provider you run. All three or none, and `BIRDCAGE_PUBLIC_URL` must be set, because the redirect address is built from it. The secret is a path to a file. If the provider cannot be reached when birdcage starts, birdcage starts without SSO and says so in the log; SSO returns on the next start once the provider answers. Keep one admin with a password. |
| `BIRDCAGE_TRUSTED_PROXIES` | no | The reverse proxies whose forwarding header is believed. Empty by default. Set it only when the dashboard is reachable solely through the proxy. See [Running behind a reverse proxy](#running-behind-a-reverse-proxy). |
| `BIRDCAGE_CLIENT_IP_HEADER` | no | The header read for a trusted proxy. Defaults to `X-Forwarded-For`. |

Secrets are only ever given as the path to a file, never as a value, so
they stay out of process listings and environment dumps. Mount the files
read-only. Surrounding whitespace (a trailing newline) is ignored in the
token, licence-key and client-secret files; the key file is used exactly as
it is. None of them is ever logged. If a secret file can be read by group
or others, birdcage logs a warning naming the path and mode, and carries on:
Compose, Swarm and Kubernetes mount secrets that way by default.

### A sign-in from a new browser or country is held

Birdcage remembers the browsers an account has signed in from (up to
three, each for 45 days after its last use). When a country provider is
set (see [Country lookup](#country-lookup)), it also remembers the
countries (each for 90 days). A sign-in is held when the password and
second step are right, but the account has remembered browsers and this
browser is not one of them, or the account has remembered countries and
this country is not one of them. Without a country provider, only the
browser is checked. An account that remembers nothing yet is not held:
that sign-in becomes its first remembered browser.

**What the person sees.** If the account has a passkey that works at the
address in `BIRDCAGE_PUBLIC_URL`, the page says `Prove it’s you` and asks
for the passkey. With the passkey they are in, and the browser is
remembered. They have 15 minutes. A person who signed in with a passkey
in the first place is let through. With no passkey that works, the page
says `Your sign-in was held`, and nothing is let through. A sign-in
through SSO is treated the same way: the person is sent back to the
sign-in page, to the passkey step or to the held message.

**What an admin does.** Another admin opens `SETTINGS`, finds the held
line on the person's row and chooses `allow next sign-in`, then types
their own password. The person's next sign-in gets through from any
browser or place, once, within ten minutes. They sign in again
themselves. After that, a new browser or country is held again. Every
admin sees a held sign-in in the band under the top bar, which can be
hidden once seen. `allow next sign-in` is never offered on your own row.
The held sign-in is not cleared by `unlock`; it has to be allowed.
If the held sign-in was not the person, do not allow it: on their row
choose `clear second steps` first, if the row offers it, and then
`reset password`, in that order.

**If no other admin can allow you.** You are the only admin, or every
other admin is held too. If your sign-in was held in a browser and you
have no passkey that works, follow these steps:

1. Stay in the browser that was held. Within 15 minutes, read birdcage's
   log on the host and find the line that says `escape code`.
2. On the sign-in page choose `Have an escape code from birdcage’s log?`,
   type the code, `Sign in with the code`.
3. If there is no such line, the code is too old, or you sign in with SSO:
   on the host, run `birdcage auth forget-browsers <your account>`, then
   sign in as usual. Birdcage need not be restarted.

The log line reads `... let that attempt through with escape code <code>
(valid 15 minutes ...)`. It is written whatever `BIRDCAGE_LOG_LEVEL` is
set to, goes nowhere else, and is lost if birdcage restarts. The code
works only in the browser that was held, and only once. Birdcage limits
how many codes it writes in an hour; sign in again for a new code. No
code is written for an SSO sign-in, or while another admin's sign-in is
not disabled. Birdcage cannot tell that the other admin is held as well,
or signs in only with SSO and so cannot allow you: use step 3 then.

**When you upgrade.** No account is held merely by upgrading. A sign-in
is held only from a browser the account does not already remember:

| The admin's situation | What happens |
| --- | --- |
| Same browser as a sign-in in the last 45 days, and still one of the account's last three | Straight in. (With a country provider set, a new country is held.) |
| No sign-in for over 45 days, or never signed in | Not held; in, and that browser becomes the first one remembered. (A country counts only with a country provider set and a country seen within 90 days.) |
| Still signed in during the upgrade | The restart signs you out. You sign in again, and the other rows say what happens. |
| New or cleared browser, has a passkey, `BIRDCAGE_PUBLIC_URL` set | Password and second step, then `Prove it’s you`: the passkey, and in. If the passkey was the second step already: in. |
| New or cleared browser, no usable passkey (none, or `BIRDCAGE_PUBLIC_URL` unset or changed) | `Your sign-in was held`. Another admin can allow you. If none can, use the steps above. |
| SSO-only admin on a new browser | Held; no escape code. Run `birdcage auth forget-browsers` as in step 3. |

If you are the only admin, check before you upgrade that you can use
one of these ways in: a passkey that works at your `BIRDCAGE_PUBLIC_URL`,
or access to the host to read the log or run the command. Other people
who are held wait for an admin, or for a browser and place they have
signed in from before.

### Running behind a reverse proxy

Trust a proxy only when the dashboard is reachable solely through it. A
trusted peer may name any client address, so a client that reaches the
dashboard directly from a trusted range can forge its own:

- **Same host:** use mode 3 (`BIRDCAGE_HTTP_ADDR=127.0.0.1:8080` or a unix
  socket) and trust `127.0.0.1` or `unix`.
- **Compose:** do not publish birdcage's port; trust the proxy's address.
- Never set `BIRDCAGE_TRUSTED_PROXIES` while also browsing the dashboard
  directly.

Birdcage cannot check this. It logs a warning at start-up when
`BIRDCAGE_TRUSTED_PROXIES` is set and the dashboard listens on a TCP
address that is not loopback. When it is empty and the dashboard listens on
a unix socket, it warns that every visitor will share one sign-in limit and
audit address until the setting names the proxy (`unix` for a socket); on
loopback TCP it logs the same sentence at info level.

Birdcage rate-limits failed sign-ins per client address as well as per
account, and records that address in the sign-in history. Behind a reverse
proxy every request arrives carrying the *proxy's* address, so without
configuration all your users share one limit and one attacker's failed
attempts lock everybody out.

`BIRDCAGE_TRUSTED_PROXIES` tells birdcage which peers it may believe a
forwarding header from:

```
BIRDCAGE_TRUSTED_PROXIES=private          # or 10.0.0.0/8,172.20.0.5
BIRDCAGE_CLIENT_IP_HEADER=X-Forwarded-For # the default
```

- **`BIRDCAGE_TRUSTED_PROXIES`**: comma-separated bare IPs, CIDRs, or the
  shorthand `private` (loopback, RFC 1918, CGNAT `100.64.0.0/10`,
  link-local and IPv6 ULA `fc00::/7`, which is where a proxy sharing your
  LAN or a Docker network lands). **Empty by default, and empty means
  forwarding headers are ignored entirely.** That is deliberate: a header
  is only text the client sent, so believing one unconditionally would let
  anyone get a fresh, empty limit for every request by varying it, which
  deletes the limiter. List only proxies you actually operate.
- **`unix`**: an entry for when birdcage listens on a unix socket
  (`BIRDCAGE_HTTP_ADDR=unix://...`) and the proxy connects through that
  socket. A unix-socket connection has no IP address, so no IP or CIDR entry
  can match it; without `unix` every visitor behind such a proxy still shares
  one limit. List it alongside any addresses (`unix,10.0.0.0/8`). It trusts
  only connections over the socket, never a TCP peer. Birdcage creates the
  socket file mode 0660, so only processes allowed to open that file (its
  owner and group) can connect; keep the socket's group to the proxy and
  birdcage.
- **`BIRDCAGE_CLIENT_IP_HEADER`**: the header to read, only for a peer in
  the list. Defaults to `X-Forwarded-For`, which nginx, Caddy, Traefik,
  HAProxy, Cloudflare and the cloud load balancers all set. Use
  `X-Real-IP` or `CF-Connecting-IP` for a proxy that sets another; a
  header holding one address works unchanged.

The header is read **right to left**, skipping entries that are themselves
trusted proxies listed by address or CIDR, and the first untrusted address
is the client. The
direction matters: each hop appends the address it saw, so the right-most
entries were written by your own proxies, while anything further left could
have been forged by the client before the request arrived. If every entry
is a trusted proxy, the left-most is used. If an entry is not an address,
or the header is missing, or the connecting peer is not in the list,
birdcage uses the connecting peer's own address rather than anything the
client chose.

`private` believes the header from a proxy on a private address, but never
skips private entries in the chain: the right-most address that proxy wrote
is the client. Its ranges hold your LAN and Tailscale users too, and one of
them could otherwise write any address in front of its own and have its own
entry skipped. So with two proxies on private addresses (say, a LAN proxy in
front of a container one) list the inner one by address or CIDR as well
(`private,` then the inner proxy's address). The same reasoning applies to any CIDR you list: a
CIDR that contains your users lets them pick their own address, so list the
proxy's address, not its subnet.

A bad entry in the list stops birdcage starting, naming the setting; it is
never skipped, because a skipped entry would leave you believing forwarded
addresses were being honoured when they were not.

### The session cookie is Secure on https

The session cookie carries the `Secure` attribute, and the `__Host-`
prefix with it, whenever birdcage serves TLS itself (the minted or your
own certificate) **or** `BIRDCAGE_PUBLIC_URL` is an `https://` address. The
second case is the usual one behind a TLS-terminating proxy: birdcage
listens on plain HTTP, and the browser still talks https to the proxy. With
a plain listener and no `https://` public URL the cookie is not Secure, and
a browser would refuse a Secure cookie over plain http anyway. So behind a
proxy, set `BIRDCAGE_PUBLIC_URL` to the https address people type.

### The key file: back it up

Make a key in a volume of its own and mount it read-only:

```
docker run --rm -v birdcage-key:/key alpine:3.25 sh -c \
  'set -eu; umask 077; head -c 32 /dev/urandom > /key/auth.key; chown 1000:1000 /key/auth.key; chmod 400 /key/auth.key'
docker run ... -v birdcage-key:/run/secrets/birdcage:ro \
  -e BIRDCAGE_AUTH_KEY_FILE=/run/secrets/birdcage/auth.key ...
```

If you mount a file from the host instead, it must be owned by uid 1000,
the user the container runs as, with mode 0400. Never make it readable by
group or others.

**Losing this file loses every account.** The accounts are sealed under it
and cannot be opened without it, so they cannot be recovered. Back it up
**separately from the database**: a backup that holds both together gives
whoever reads it everything. Changing the file to a different one has the
same effect as losing it: birdcage refuses to start rather than treat the
existing accounts as empty and offer a new setup code. The error says the
sign-in data was sealed under a different key, and `birdcage auth reset`
stops with the same error; neither changes anything. Put the original key
file back. If nobody changed the key, the stored sign-in data has been
replaced or damaged: restore the whole database from a backup together with
the key file it was made with, and check who can write to the database.

Sign-in data from before 0.2.1 is refused before the key is tried; see
[Sign-in data in the old format](#sign-in-data-in-the-old-format). If the
key file is also the wrong one, `birdcage auth reseal` says a store "did
not decrypt". The remedy for that is the same as above.

To take a copy, and to put a copy back into the volume with the same
owner and mode:

```
(umask 077; docker run --rm -v birdcage-key:/key:ro alpine:3.25 cat /key/auth.key > birdcage-auth.key)
docker run --rm -i -v birdcage-key:/key alpine:3.25 sh -c \
  'set -eu; umask 077; cat > /key/auth.key; chown 1000:1000 /key/auth.key; chmod 400 /key/auth.key' < birdcage-auth.key
```

To start again without the old key, stop birdcage, back up the database,
and delete the three rows of the `auth_documents` table (`accounts`,
`tokens` and `signins`). That permanently removes every account, API token
and the sign-in history. The next start is a first run and logs a new setup
code (see [Sign-in](#sign-in)), once you have run `birdcage auth reset` in a one-off container:
an account existed, so without it birdcage refuses to start (see
[Sign-in accounts after a restore](#sign-in-accounts-after-a-restore)).
Restoring the original key file instead (see [The key file](#the-key-file-back-it-up)) keeps everything.

### Admin passkeys

Whether every admin must hold a passkey (a hardware-backed sign-in kept on
a phone, laptop or security key) follows the address:

- **Required** when `BIRDCAGE_PUBLIC_URL` is an `https://` address on a
  domain name. An admin without a passkey is held at a screen that lets
  them register one, and nothing else, until they do. An authenticator app
  alone does not lift it.
- **Optional** otherwise: an IP address, plain `http://`, or no public URL
  (passkeys are then off), because browsers cannot make a passkey in those
  cases and the block could never lift. A host name that is not a full
  domain name, such as `https://nas`, turns passkeys off too.

When `BIRDCAGE_PUBLIC_URL` is set but passkeys are off, birdcage logs one
line at start (level `info`) beginning `passkeys are off:`, with the reason.

`BIRDCAGE_AUTH_ADMIN_PASSKEY` overrides this. The value is matched exactly
as follows: surrounding spaces are ignored, and case does not matter
(`Required` and ` REQUIRED ` both mean `required`). Empty, or only spaces,
means the setting is not set and the default above applies. Anything other
than `required` or `optional` (`true`, `yes`, `1`) is refused at start-up.

- `optional` waives the rule on an https domain.
- `required` makes every admin hold a passkey. It is refused at start-up,
  with an error naming `BIRDCAGE_AUTH_ADMIN_PASSKEY` and
  `BIRDCAGE_PUBLIC_URL`, unless browsers can make a passkey for the public
  address: an `https://` address on a domain name, or `http://localhost`.
  So it is refused when `BIRDCAGE_PUBLIC_URL` is not set, is an IP address
  (`127.0.0.1` included), or is plain `http://` on any other name, because
  no admin could meet it.

Users and viewers are never affected.

### Country lookup

With no country provider configured, nothing is looked up and birdcage
starts as usual. With one, each sign-in is recorded with its country. The
lookup happens in a file kept on your server: no address is ever sent to
the provider. The only request out is a daily check for a new file, to
IPinfo (`ipinfo.io`) or MaxMind (`download.maxmind.com`), carrying your
token or licence key. The file is kept in `geoip/` beside the database;
it is the provider's public data, downloaded again on demand, so **leave it
out of backups**. Both providers ask that their data is credited wherever
a country is shown; the sign-in history page will carry that credit.

### The common-password list: an outbound fetch

When someone sets a password, birdcage refuses the most common ones. The
list built into gauntlet is used from the start; birdcage also fetches a
newer one:

- **What:** a signed list of the 10,000 most common passwords (stored as
  hashes), with its checksum and its signature: three files.
- **From where:** `https://github.com/tomlawesome/gauntlet/releases/download/pwned-top10k-current/`
  (HTTPS only; redirects must also be HTTPS).
- **How often:** once at start-up, then about once a day.
- **What is checked:** the list is used only if its checksum matches and
  its signature verifies against a key built into birdcage, and it is newer
  than the one in use. Anything else is ignored and logged as a warning; a
  failed fetch just leaves the list as it was.
- **What is sent:** nothing beyond an ordinary request, so GitHub sees your
  server's address. No account, password or setting leaves birdcage.
- **Kept in:** `passwords/` beside the database, so a restart starts from
  the newest list it had.

- **Turning it on:** the fetch is off unless you set
  `BIRDCAGE_PASSWORD_LIST_UPDATES=on` (default `off`, either way matched
  without regard to case; any other value is refused at start-up). While
  it is off, birdcage fetches nothing, does not make or read `passwords/`,
  and logs one line saying so. The list shipped inside the release is
  still used, so common passwords are still refused. The cost: the list
  only changes when you upgrade birdcage.

Birdcage does not use Have I Been Pwned or any other live password
lookup.

### What lives where

| Thing | Where | Back it up? |
| --- | --- | --- |
| Accounts, tokens, sign-in history | `auth_documents` table in the database, sealed | Yes, with the database |
| The key they are sealed under | `BIRDCAGE_AUTH_KEY_FILE` | Yes, **apart from the database** |
| Country data | `geoip/` beside the database | No |
| Common-password list | `passwords/` beside the database | No |

"Beside the database" means the directory that holds `BIRDCAGE_DB_PATH`
(the working directory when it is left at its default), which must be
writable, as for the database itself.

### Commands that only touch the database

`birdcage agent`, `settings`, `findings`, `approval` and the other
one-shot commands open the database and nothing else. In the published
image the binary is at `/birdcage` and is not on `PATH`, so you run each
one as `docker exec birdcage /birdcage <command>`; the examples in these
docs write it that way. They do not read the
key file, open the sign-in stores, or write a setup code.

`ca reset`, `auth reset` and `auth reseal` are for a birdcage that refuses
to start, so there is no running container to `exec` into. Stop the container
(`docker stop birdcage`) and run them in a one-off container with the
same volumes and settings as the server; `-it` lets you type the
confirmation word:

```sh
docker run --rm -it \
  -v birdcage-data:/var/lib/birdcage \
  -v birdcage-key:/run/secrets/birdcage:ro \
  -e BIRDCAGE_AUTH_KEY_FILE=/run/secrets/birdcage/auth.key \
  ghcr.io/tomlawesome/birdcage:latest auth reset
```

If your server uses Postgres, or its own `BIRDCAGE_DB_PATH`, add the same
`DATABASE_URL` or `BIRDCAGE_DB_PATH` here. Without it the command opens the
default SQLite file, which is not the server's database.

Then start birdcage again (`docker start birdcage`).

`birdcage auth reset` and `birdcage auth reseal` are the exceptions: both
read `BIRDCAGE_AUTH_KEY_FILE`. `auth reset` counts the accounts and changes
no sign-in data (see
[Sign-in accounts after a restore](#sign-in-accounts-after-a-restore));
`auth reseal` rewrites the sign-in data, but only after you type `reseal`
(see [Sign-in data in the old format](#sign-in-data-in-the-old-format)).
Neither writes a setup code.

`birdcage auth forget-browsers <account>` is for an admin whose sign-in is
held with no other way in (see
[A sign-in from a new browser or country is held](#a-sign-in-from-a-new-browser-or-country-is-held)).
It reads `BIRDCAGE_AUTH_KEY_FILE` too, and takes the same database
settings as the server. It makes the named account forget the browsers
and countries it has signed in from, with any held sign-in and any
allowance of the next one. Then the next sign-in from any browser is not
held, and that browser is remembered. It changes no password, second step
or session, and records `auth.browsers_forgotten` in the audit log. It
takes only the account name, no other option. An unknown name changes
nothing and exits with an error. Unlike the commands above, it can run
while birdcage is running, and birdcage need not be restarted:

```sh
docker exec birdcage /birdcage auth forget-browsers <account>
```

## Running as a different user

Issue #70: before anything else, birdcage checks that the data directory
(the parent of `BIRDCAGE_DB_PATH`) is writable, and that any configured
`BIRDCAGE_HTTP_TLS_CERT`/`BIRDCAGE_HTTP_TLS_KEY` are readable, by the uid
and gid it is actually running as. If not, it exits immediately with one
message naming the path, that uid and gid, and the fix -- never a
fallback, never a retry, and never a confusing failure later from
`db.Open` or `tls.LoadX509KeyPair` instead.

The Birdcage container runs as uid:gid `1000:1000`. There is no
`PUID`/`PGID` environment variable to change that: the runtime image is
distroless (no shell, no package manager -- see
`build/birdcage/Dockerfile`), and it never runs as root, so there is
nothing for such a variable to hand off to at startup. Two ways to match
it up with a mounted volume or certificate:

- **Run as yourself**, so whatever you mount in is already readable:
  `docker run --user $(id -u):$(id -g) ...`.
- **Match the default uid**, so the volume or certificate is readable by
  1000:1000 without changing how the container runs:
  `chown 1000:1000 /path/to/volume-or-cert`.

Mockingbird's container runs as uid:gid `65532:65532` (distroless's own
`nonroot`, not 1000 -- see `build/mockingbird/Dockerfile`'s comment for
why) and needs the same treatment for its two volumes,
`/var/lib/mockingbird` and `/var/log/opencanary`: either `chown
65532:65532` them, or run the container with `--user 65532:65532`.

## Reverse proxy: `/api/stream` and buffering

If you're using mode 3 above (plain HTTP on loopback, `BIRDCAGE_HTTP_ADDR=127.0.0.1:8080`)
behind nginx or another TLS-terminating reverse proxy, there's one more
thing to check. `GET /api/stream` (issue #44) is a server-sent-events
connection birdcage holds open and writes to as alerts arrive, so the
dashboard updates within a second instead of waiting for its 30s poll.
birdcage already sends `Cache-Control: no-cache` and
`X-Accel-Buffering: no` on this response, but a proxy with response
buffering on -- nginx's default -- can still hold every event in its own
buffer until it fills, which silently delays the stream by however long
that takes to happen rather than failing anything you'd notice. Confirm
your proxy honors `X-Accel-Buffering`, or disable buffering for this
location explicitly:

```
location /api/stream {
    proxy_pass http://127.0.0.1:8080;
    proxy_buffering off;
    proxy_cache off;
}
```

Nothing breaks if you skip this -- the dashboard's 30s poll (unaffected
by proxy buffering) keeps the page correct either way -- but the "see a
hit the moment it lands" feature this route exists for won't actually
happen until the proxy stops buffering it.

## Outbound mail

birdcage sends exactly one kind of email: a canary has presented a
credential birdcage had already revoked. That is the one state where the
right response is "go and look at that box now" rather than "it will be
on the dashboard in the morning", and nobody is looking at a dashboard
at three in the morning.

It is off unless you configure it, and nothing else about birdcage
changes if you leave it off. The dashboard's status strip says `mail
off` so the state is visible rather than assumed.

| Variable | Required | What it is |
| --- | --- | --- |
| `BIRDCAGE_MAIL_HOST` | yes | Your submission server as `host:port`, e.g. `smtp.example.net:465`. |
| `BIRDCAGE_MAIL_STARTTLS` | no | `1` to use STARTTLS (port 587). Unset or `0` uses implicit TLS (port 465). |
| `BIRDCAGE_MAIL_USERNAME` | yes | The SMTP username. |
| `BIRDCAGE_MAIL_PASSWORD_FILE` | one of the two | Path to a file containing the password. **Preferred** -- see below. |
| `BIRDCAGE_MAIL_PASSWORD` | one of the two | The password itself. |
| `BIRDCAGE_MAIL_FROM` | yes | The address the mail comes from. |
| `BIRDCAGE_MAIL_TO` | yes | The one administrator address it goes to. |

### All of them, or none of them

Set none and mail is off. Set any one and every required one must be set
and valid, or birdcage refuses to start and names the variable you need
to fix.

That is deliberate. A mailer that starts on a half-finished
configuration works perfectly right up until the moment it matters, and
then fails silently at exactly the moment a canary was cloned. Refusing
at startup, where you are watching, is the only useful time to fail.

The same check covers the values themselves: the two addresses must
parse as addresses, the host must have a real port, and no value may
contain a line break or a control character — a newline in an address
would let whoever chose it add headers of their own to the message.

### Prefer the password file

`BIRDCAGE_MAIL_PASSWORD_FILE` is the recommended one. An environment
variable is readable by anything that can look at `/proc/<pid>/environ`
and is inherited by every process birdcage starts; a file can be mounted
read-only and owned by the birdcage user alone. In Docker Compose that
is a `secrets:` entry, which lands as a file under `/run/secrets/`:

```yaml
services:
  birdcage:
    environment:
      BIRDCAGE_MAIL_HOST: smtp.example.net:465
      BIRDCAGE_MAIL_USERNAME: birdcage@example.net
      BIRDCAGE_MAIL_PASSWORD_FILE: /run/secrets/birdcage_smtp_password
      BIRDCAGE_MAIL_FROM: birdcage@example.net
      BIRDCAGE_MAIL_TO: you@example.net
    secrets:
      - birdcage_smtp_password

secrets:
  birdcage_smtp_password:
    file: ./secrets/smtp-password
```

If you set both, the file wins and birdcage logs a `WARN` saying so —
rather than choosing silently and leaving you convinced you had rotated
a password you had not.

The file must be readable by the user birdcage runs as and must not be
empty; either way it refuses to start, naming the path and this
process's uid and gid (see ["Running as a different
user"](#running-as-a-different-user)). One trailing newline is trimmed,
so a file written with `printf 'secret\n' > ...` or by any text editor
works as you would expect.

### Port 465 or port 587

Two ways in, and you pick by which port your provider gives you:

- **465, implicit TLS.** Leave `BIRDCAGE_MAIL_STARTTLS` unset. The
  connection is encrypted from the first byte.
- **587, submission with STARTTLS.** Set `BIRDCAGE_MAIL_STARTTLS=1`. The
  connection starts in the clear and is upgraded before anything is
  sent. If the server does not offer the upgrade, birdcage stops there:
  no password, no message. It never continues in the clear.

Set the wrong one for your port and the connection will hang or fail the
handshake, so birdcage logs a `WARN` at startup if the port and the
setting disagree.

**There is no plaintext mode, and no way to skip certificate
verification.** Both are deliberate and neither has a switch. If your
server's certificate does not verify, that is a problem with the server
worth fixing — accepting any certificate would hand your SMTP password
to anything sitting on the network path.

### What the mail says, and what it does not

The subject is always the same and names no canary. The body says what
happened, when, what it probably means, and what to do. It contains no
link, no token and no detail of what was actually seen.

Your mailbox is outside birdcage's control, so the message points at the
evidence rather than copying it: "open birdcage the way you always do".
See [SECURITY.md](../SECURITY.md#data-handling).

### How much mail to expect

Very little, by design. One canary can produce at most one message an
hour, and the whole fleet at most twenty an hour. Anything those limits
stop is counted, not dropped: the next message that does go out says how
many alerts were suppressed and since when.

None of this affects the dashboard. A canary's state is what it is
whether or not an email went out about it.

### Checking it works

`GET /api/mail` reports whether mail is configured, when the last
message went out, whether anything is stuck and since when. The
dashboard's status strip shows the same thing in a few words: `mail
off`, `mail ok · last 2 h ago`, or `mail failing since 3 h — <reason>`.

One thing birdcage cannot do is tell you it has died. A process that is
not running sends nothing, including a message about not running. If
that matters to you, your own monitoring has to watch birdcage from
outside it.

## Approval mailbox

An agent only upgrades itself when the administrator has approved it by
replying to birdcage's summary email, and every agent checks that
reply's DKIM signature for itself -- see
[ADR-0007](adr/0007-upgrade-approval-signed-email-and-published-checksums.md).
This is where birdcage collects those replies.

It is off unless you configure it, and nothing else about birdcage
changes if you leave it off. In this release nothing is applied either:
birdcage records what arrived and what it made of it, and the upgrade
command itself is still unmintable.

| Variable | Required | What it is |
| --- | --- | --- |
| `BIRDCAGE_APPROVAL_IMAP_HOST` | yes | Your IMAP server, as `imap.example.net` or `imap.example.net:993`. |
| `BIRDCAGE_APPROVAL_IMAP_USERNAME` | yes | The IMAP username. |
| `BIRDCAGE_APPROVAL_IMAP_PASSWORD_FILE` | one of the two | Path to a file containing the password. **Preferred** -- see below. |
| `BIRDCAGE_APPROVAL_IMAP_PASSWORD` | one of the two | The password itself. |
| `BIRDCAGE_APPROVAL_IMAP_MAILBOX` | no | Which mailbox to read. Defaults to `INBOX`. |

### All of them, or none of them

Set none and the mailbox is off. Set any one and every required one must
be set and valid, or birdcage refuses to start and names the variable you
need to fix -- the same rule, for the same reason, as ["Outbound
mail"](#outbound-mail) above.

The same check covers the values themselves: the host must parse, its
port must be a real port, and no value may contain a line break or a
control character. IMAP is a line protocol, so a newline in the username
or the mailbox name would be a command of whoever chose it.

### Port 993, and nothing else

The connection is TLS from the first byte, which is what port 993 is
for, so the port is filled in for you if you leave it out. There is no
STARTTLS option here, unlike outbound mail: submission genuinely splits
across 465 and 587, and IMAP does not.

**There is no plaintext mode, and no way to skip certificate
verification.** Neither has a switch. This credential reads the mailbox
that authorises upgrades, and accepting any certificate would hand it to
anything sitting on the network path.

### Prefer the password file

`BIRDCAGE_APPROVAL_IMAP_PASSWORD_FILE` is the recommended one, for the
reason given under ["Prefer the password
file"](#prefer-the-password-file) above: an environment variable is
readable by anything that can look at `/proc/<pid>/environ` and is
inherited by every process birdcage starts. In Docker Compose:

```yaml
services:
  birdcage:
    environment:
      BIRDCAGE_APPROVAL_IMAP_HOST: imap.example.net
      BIRDCAGE_APPROVAL_IMAP_USERNAME: birdcage@example.net
      BIRDCAGE_APPROVAL_IMAP_PASSWORD_FILE: /run/secrets/birdcage_imap_password
    secrets:
      - birdcage_imap_password

secrets:
  birdcage_imap_password:
    file: ./secrets/imap-password
```

Set both and the file wins, with a `WARN` saying so. The file must be
readable by the user birdcage runs as and must not be empty; either way
it refuses to start, naming the path and this process's uid and gid.
One trailing newline is trimmed.

### What a poll does

Once a minute birdcage logs in, looks for unread messages whose subject
contains `[birdcage `, downloads them, checks each one, and marks it
read. Everything is bounded, because anyone who learns the address can
put a message in that mailbox: fifty messages a poll, one megabyte a
message, sixty seconds for the whole poll. A message over the size limit
is marked read and skipped without being downloaded, so it cannot block
the mailbox.

A message is only marked read once birdcage has successfully written
down what it made of it. If the database is unavailable the message
stays unread and the next poll picks it up again.

### Checking your provider's signatures

Whether this works at all depends on your mail provider signing what you
send. Save one of your own replies as a `.eml` file and run:

```
docker exec birdcage /birdcage approval check reply.eml
```

It runs exactly the checks an agent runs and tells you in plain words
what passed and the first thing that did not. Two things are relaxed,
and the output says so: it accepts a message up to thirty days old
rather than an hour, and it does not object to a message it has seen
before, because re-reading a saved file is the point.

Set the administrator's address first, or there is nothing to check
against:

```
docker exec birdcage /birdcage settings set admin_approval_address you@example.net
```

One thing worth knowing: the signature on your reply does not always
come from your address's own domain. A provider handling mail for
`you@mail.example.net` commonly signs it as `example.net`, and both are
perfectly normal.

Left empty, birdcage expects the signature to come from your address's
own domain. If your provider signs under a different one, set it:

```
docker exec birdcage /birdcage settings set admin_approval_signing_domain example.net
```

To find the right value, save one of your replies as a file and run
`birdcage approval check` on it (above): it names the domain your
provider actually signed with. The setting widens only which signing
domain is trusted -- the reply must still come from the administrator
address and the signature must still cover it. Nothing sets this for
you, and changing it is an ordinary settings change.

## CrowdSec

birdcage can place a permanent ban on one address in your CrowdSec
Local API (LAPI), on your request and never on its own: `birdcage
crowdsec add <ip> --reason "<why>"`, run on the birdcage host. It is
the same thing `cscli decisions add` does, with every add written to
`audit_log` first-class, and with birdcage's own never-block floor and
CrowdSec's own allowlist both asked before anything is posted. There
is no remove: a ban is removed with `cscli` on the CrowdSec host, not
through birdcage. The design and the research behind it are
[ADR-0014](adr/0014-crowdsec-permanent-ban-publisher.md).

It is off unless you configure it, and nothing else about birdcage
changes if you leave it off.

| Variable | Required | What it is |
| --- | --- | --- |
| `BIRDCAGE_CROWDSEC_LAPI_URL` | yes | The LAPI, `https://` only, e.g. `https://crowdsec.lan:8080`. |
| `BIRDCAGE_CROWDSEC_MACHINE_ID` | yes | The machine you registered for birdcage (below). |
| `BIRDCAGE_CROWDSEC_PASSWORD_FILE` | yes | Path to a file containing that machine's password. There is no plain-variable form. |
| `BIRDCAGE_CROWDSEC_CA_FILE` | no | A PEM bundle to verify the LAPI's certificate against, for a private CA. Unset, the system roots are used. |

### Register a machine for birdcage

On the CrowdSec host, give birdcage a machine of its own -- never the
LAPI's local one, so the credential can be revoked alone:

```sh
cscli machines add birdcage --password "$(cat /path/to/birdcage-crowdsec-password)" -f /dev/null
```

The password file is the one you then mount into birdcage. The LAPI
needs at least CrowdSec 1.6.6 (the first release with the allowlist
routes birdcage asks before posting); run 1.8.0 or later, which fixes
every advisory ADR-0014 lists.

### All of them, or none of them

Set none and CrowdSec is off. Set any one and every required one must
be set and valid, or birdcage refuses to start and names the variable
you need to fix -- the same rule, for the same reason, as ["Outbound
mail"](#outbound-mail) above. The command checks the same things again
before it contacts anything.

The URL must be `https://`. There is no plaintext mode and no way to
skip certificate verification: the machine password crosses the wire
on every login, and the official image's `http://0.0.0.0:8080` default
is exactly the shape this refuses. Put the LAPI behind TLS
(`api.server.tls` in its `config.yaml`, or `USE_TLS=true` with
`LAPI_CERT_FILE`/`LAPI_KEY_FILE` on the official image) and, if the
certificate is from a private CA, hand birdcage that CA with
`BIRDCAGE_CROWDSEC_CA_FILE`.

This holds on a private Docker network too. Birdcage cannot see who
else shares that network, and any other container on it could pick up
the password in transit.

### The password file

The password is read only from a file, for the reason given under
["Prefer the password file"](#prefer-the-password-file) above -- and
more so here, because this credential can also *delete* decisions on
the CrowdSec side (below). In Docker Compose:

```yaml
services:
  birdcage:
    environment:
      BIRDCAGE_CROWDSEC_LAPI_URL: https://crowdsec.lan:8080
      BIRDCAGE_CROWDSEC_MACHINE_ID: birdcage
      BIRDCAGE_CROWDSEC_PASSWORD_FILE: /run/secrets/birdcage_crowdsec_password
      BIRDCAGE_CROWDSEC_CA_FILE: /run/secrets/crowdsec_ca
    secrets:
      - birdcage_crowdsec_password
      - crowdsec_ca

secrets:
  birdcage_crowdsec_password:
    file: ./secrets/crowdsec-password
  crowdsec_ca:
    file: ./secrets/crowdsec-ca.pem
```

The file must be readable by the user birdcage runs as and must not be
empty; either way birdcage refuses to start. An unreadable file is
reported with its path and this process's uid and gid; an empty one
with its path alone. One trailing newline is trimmed. The password is
never logged, never printed and never written to `audit_log`.

### What birdcage can do with this credential, and what it cannot

birdcage adds and never removes: there is no remove command, no remove
route and no code that deletes. But CrowdSec has no machine credential
that can only add -- the same credential can delete decisions through
the LAPI. So add-only is a property of birdcage, not of CrowdSec, and
someone who steals the password file (not merely birdcage's commands)
could delete with it. Two things narrow that, both yours to do:

- give birdcage its own machine, as above, so revoking it touches
  nothing else (`cscli machines delete birdcage`);
- if the LAPI sits behind a reverse proxy, allow birdcage's address
  only `POST /v1/watchers/login`, `POST /v1/alerts`, `GET /v1/alerts`
  and `GET /v1/allowlists/check/`, which is everything it uses.

### What a ban looks like on the CrowdSec side

`cscli decisions list` shows it with origin `cscli` (so CrowdSec treats
it as a manual decision and does not report it to CrowdSec's central
API unless you have turned `share_manual_decisions` on), type `ban`,
scope `ip`, the reason you gave prefixed `birdcage: `, and an expiry a
hundred years out -- CrowdSec requires a duration, and that is as near
to "never" as it can express. The LAPI's own alert flush leaves an
alert alone while it still carries a live decision, so the ban is not
swept away with old alerts.

Adding the same address twice posts nothing the second time: birdcage
looks for its own live ban first and reports it instead.

### Checking it works

```sh
docker exec birdcage /birdcage crowdsec add 203.0.113.9 --reason "probing the SSH canary all night"
```

prints `added: permanent ban on 203.0.113.9 (LAPI alert N, duration
876000h); recorded in audit_log as crowdsec.block_added`. On the
CrowdSec host, `cscli decisions list` shows it. Every outcome -- added,
already there, refused by the floor or the allowlist, or failed -- is a
row in `audit_log` with the address as its target. Input refused before
any of that (an address that is not a bare IP, or a missing or unusable
reason) writes no row.

## Phone alerts

Birdcage can send an alert to your phone for the few events that cannot
wait until you next sign in. It sends to an ntfy server you run, and, if
you set it up, to an Apprise API server you run. It keeps no list of
phones: a phone is added by signing in to your ntfy server and removed by
removing its user there.

These settings are not the stored canary alerts.
`BIRDCAGE_ALERTS_KEEP_DAYS` and `BIRDCAGE_ALERTS_MAX_BYTES` are about
those; see ["Keeping old alerts, mail and
history"](#keeping-old-alerts-mail-and-history).

Phone alerts are off until you set a channel up. Lock down your ntfy server
first: see ["Setting up the servers"](#setting-up-the-servers) below.

| Variable | What it is |
| --- | --- |
| `BIRDCAGE_ALERTS_NTFY_URL` | The address of your ntfy server, e.g. `https://ntfy.example.com`. No path. |
| `BIRDCAGE_ALERTS_NTFY_TOPIC` | The one topic alerts go to. Letters, digits, `_` and `-`, at most 64. |
| `BIRDCAGE_ALERTS_NTFY_TOKEN_FILE` | Path to a file holding the ntfy access token (`tk_...`). |
| `BIRDCAGE_ALERTS_APPRISE_URL` | The address of your Apprise API server. It may have a path, for one behind a reverse proxy. |
| `BIRDCAGE_ALERTS_APPRISE_KEY` | The ID of the saved configuration on that server. Letters, digits, `_` and `-`, at most 128. Treat it as a secret: whoever has it may be able to send through it. |
| `BIRDCAGE_ALERTS_APPRISE_TAG` | Optional. Only services with this tag get the alert. Needed for a `locked` login. |
| `BIRDCAGE_ALERTS_APPRISE_USER` | Optional. The user name, if your Apprise server asks for one. |
| `BIRDCAGE_ALERTS_APPRISE_PASSWORD_FILE` | Optional. Path to a file holding that user's password. |
| `BIRDCAGE_ALERTS_CA_FILE` | Optional. A PEM file to check both servers' certificates against, for a private CA. Unset, the system roots are used. |
| `BIRDCAGE_ALERTS_ALLOW_HTTP` | `true` allows an `http://` address. Unset or `false` refuses one. |

### Each channel: all of its settings, or none

ntfy is on when its three settings are all set. Apprise is on when its URL
and key are both set. Both may be on; each alert then goes to both.

Set only part of a channel and birdcage refuses to start, and names the
setting you need to fix. It refuses a wrong value the same way. It checks
the settings without using the network, so a server that is down does not
stop the start. A change to any of them needs a restart.

There is no way to skip the certificate check. Birdcage follows no redirect,
so set the address the server ends up at.

With `BIRDCAGE_ALERTS_ALLOW_HTTP=true` and an `http://` address, the token
or password and the text of every alert cross the network unprotected.
Birdcage logs a `WARN` at each start that says so. Use it only on a network
you trust all of.

### The token and password files

The ntfy token and the Apprise password are read from files only. There is
no setting for the token or the password itself, for the reason given under
["Prefer the password file"](#prefer-the-password-file) above. In Docker
Compose:

```yaml
services:
  birdcage:
    environment:
      BIRDCAGE_ALERTS_NTFY_URL: https://ntfy.example.com
      BIRDCAGE_ALERTS_NTFY_TOPIC: birdcage-alerts
      BIRDCAGE_ALERTS_NTFY_TOKEN_FILE: /run/secrets/birdcage_ntfy_token
    secrets:
      - birdcage_ntfy_token

secrets:
  birdcage_ntfy_token:
    file: ./secrets/ntfy-token
```

Each file must be readable by the user birdcage runs as and must not be
empty. One line ending at the end is trimmed. The token, the password and
the Apprise key are never logged and never shown.

### What sends an alert

| Kind | When | Level | Title |
| --- | --- | --- | --- |
| `deploy-token-reuse` | A deploy token is presented to enrolment after it was already used. Audit action `enrolment.deploy_token_reuse`. | critical | `Birdcage: a deploy token was used twice` |

Two more messages are not events: the test alert, and a summary when more
than five warnings arrive in ten minutes. A quiet week sends none. Adding a
kind is a product change made on an issue.

The event is always written to the audit log first. If that write fails, no
alert is sent. The same alert is sent at most once an hour on each channel.
Enrolment never waits for an alert: a reused token is refused just as
quickly when your alert server is down.

### What an alert holds, and what it never does

An alert holds a fixed title and a fixed text. Birdcage fills in only times
and counts. It never holds a token, a password, a key, a person's name, an
IP address, a canary's name, or any text that came from outside.

The alert opens the dashboard at `BIRDCAGE_PUBLIC_URL` when that is an
`https://` address, and has no link otherwise. You sign in as usual: the
link carries no token.

Your ntfy server keeps each message on disk, for 12 hours by default.
Apprise passes each one on to the services you chose.

### When sending fails

ntfy gets up to three tries, 5 and then 30 seconds apart. Apprise is tried
again only when the connection could not be made, because by then no service
can have had the alert. After that the alert is dropped. Nothing is sent
again when the server comes back: the audit log has the record.

Birdcage logs one `WARN` line for each alert that failed, with a fixed
reason such as `token-refused` or `cannot-connect`. Its health check stays
green. `GET /api/settings/phone-alerts` tells a signed-in admin the same
things for each channel: when an alert was last accepted, since when sending
has been failing and why, and how many alerts were dropped in the last 24
hours. All but the count of dropped alerts survive a restart.

While sending fails, every admin sees an amber line under the top bar, on
every page: "Phone alerts to ntfy have been failing since 14:02." and the
reason. When both channels fail it reads "Phone alerts have been failing
since" the earlier time, then each channel with its own reason. The line has
a `settings` link (left out on the settings page) and no `hide`: it goes when
an alert or a test is accepted. Under the storage line when both show. Only
admins are shown it. In Settings, the `phone alerts` section has a row for
each channel with the pill `off`, `on` or `failing`; a failing row says
"Failing since 14:02:" and why, then, if any, "2 alerts dropped in the last
24 hours." A channel that is on and has dropped alerts ends its facts line
with the same count. If birdcage cannot read the status before its first good
read, the notice shows nothing and the section says "Could not load the phone
alerts. Try again." After a good read, a failed one leaves the last answer up.

When birdcage stops, it gives the alerts still waiting 5 seconds to go out.
It drops the rest and logs how many.

### Checking phone alerts work

```sh
docker exec birdcage /birdcage alerts test
```

sends a real test alert on each channel that is set up, and prints what each
server said:

```
ntfy: Accepted by the server; check your phone.
apprise: not set up
```

It exits 0 when every channel that is set up accepted the alert, and 1
otherwise. It works with no `BIRDCAGE_PUBLIC_URL` set. You can send one test
every 10 seconds; sooner than that it says `wait a few seconds` and sends
nothing. Each test is a row in the audit log, `phone_alerts.test`.

Settings does the same: the `phone alerts` section has `send a test alert`
at the right of its last row. While it sends, the words `sending…` take the
button's place, for up to 10 seconds. Under the sentence you get one line for
each channel that is on, for example "ntfy: Accepted by the server; check
your phone." or "Apprise: The user name or password was refused." Pressed
again inside the 10 seconds it says "Wait a few seconds, then try again."
With no channel set up it says "Nothing to test: no channel is set up." and
has no button. With no `BIRDCAGE_PUBLIC_URL` the button is refused like every
other change in Settings: "Changes are off on this server until
BIRDCAGE_PUBLIC_URL is set. birdcage alerts test on the host still works."
A test counts as a send: an accepted one clears the notice, a failed one
brings it up.

"Accepted" means the server took the alert. Only your phone can tell you
that it arrived.

| It says | What to look at |
| --- | --- |
| `the server's name was not found` | The host name in the URL, and the DNS server the container uses. |
| `could not connect to the server` | The port, a firewall, and whether the server is running. |
| `the server did not answer in 10 seconds` | The server's own log. |
| `the server's certificate is not trusted` | `BIRDCAGE_ALERTS_CA_FILE`, if the certificate comes from a private CA. |
| `the server redirected; set its final address` | The URL. Set the address the server redirects to. |
| `the token was refused, or may not write to this topic` | The ntfy token, the topic, and the sender's access to it. |
| `the user name or password was refused` | The Apprise user name and password. |
| `the server has nothing at this address` | The URL, and for Apprise the key. |
| `the server is limiting how often birdcage may send` | The server's rate limits. |
| `the server had an error` | The server's own log. |
| `Apprise reported a failed service, or no service has the tag` | Each service in the Apprise configuration, and its tag. |
| `the server refused with status N` | What that HTTP status means to the server. |

### Setting up the servers

**Lock down your ntfy server.** A new ntfy server lets anyone who can reach
it read and write any topic. In `server.yml`, then restart ntfy:

```
base-url: "https://ntfy.example.com"     # the address your phone uses
auth-file: "/var/lib/ntfy/user.db"
auth-default-access: "deny-all"
```

Then give birdcage a user that may only write to its one topic, and your
phone a user that may only read it. Each `user add` asks you to choose a
password; you need the phone's one below, and birdcage uses the token
instead of its password:

```
ntfy user add birdcage-sender
ntfy access birdcage-sender birdcage-alerts write-only
ntfy token add --label=birdcage birdcage-sender
ntfy user add myphone
ntfy access myphone birdcage-alerts read-only
```

Put the token (`tk_...`) in a file only birdcage can read and name that file
in `BIRDCAGE_ALERTS_NTFY_TOKEN_FILE`. Set `BIRDCAGE_ALERTS_NTFY_URL` to your
server's address and `BIRDCAGE_ALERTS_NTFY_TOPIC` to `birdcage-alerts`. A
token can do everything its user can, so the limit is the user: one sender
user per app, never an admin's token. In the ntfy phone app, add your
server, sign in as `myphone`, subscribe to the topic. Restart birdcage, run
`birdcage alerts test`, and check that it arrives. Removing a phone is
removing its user.

Mount the file read-only into the container, owned by the user birdcage
runs as, the way the mail password file is mounted
(["Prefer the password file"](#prefer-the-password-file) above). Birdcage
reads it once at start, so a new token needs a restart.

**iPhone.** Apple does not let an app hold a connection open, so an iPhone
hears of a new alert promptly only if your server asks ntfy.sh to wake it:

```
upstream-base-url: "https://ntfy.sh"
```

Restart ntfy after adding it. `base-url` above must be exactly the address
you typed into the phone app, and the phone must be able to reach it: both
sides work out the wake-up from that address, so if they differ the phone is
not woken and nothing reports an error.

With this set, for each alert your server sends ntfy.sh the alert's ID, a
SHA-256 of the topic's address and the fixed words "New message". ntfy.sh
passes that through Google's and Apple's push services, and sees when it was
sent and the network address it came from. The alert's title and text never
leave your server: the phone fetches them from it. To turn it off, remove
the line; alerts then arrive when you open the app, within 20 to 30 minutes
while the phone is in use, or hours otherwise. Android needs none of this.

**Apprise (optional, off until you set it).** Apprise forwards each alert to
services you choose. Every service you add receives the alert's title, text
and link, and a hosted one (chat, SMS, email) can read and keep them. Add
only services you would trust with that. Apprise API has no sign-in by
default: set `APPRISE_AUTH_REQUIRED=yes` with an administrator name and
password, `APPRISE_CONFIG_LOCK=yes` and `APPRISE_STATELESS_MODE=disabled`,
and do not expose it to the internet. Do not give birdcage the
administrator's login, which can read every saved service address: create a
login for this one configuration (`POST /auth/<key>`, access `locked`; the
exact request is in Apprise API's README, and was not tried here) and use
that. A `locked` login must name a tag, so tag every service in the
configuration and set `BIRDCAGE_ALERTS_APPRISE_TAG` to it. Without a tag,
Apprise sends only to untagged services and still answers 200.

## Other environment variables

See ["Outbound mail"](#outbound-mail) above for the `BIRDCAGE_MAIL_*`
variables, ["CrowdSec"](#crowdsec) above for the `BIRDCAGE_CROWDSEC_*`
variables, ["Phone alerts"](#phone-alerts) above for the
`BIRDCAGE_ALERTS_NTFY_*` and `BIRDCAGE_ALERTS_APPRISE_*` variables,
`BIRDCAGE_ALERTS_CA_FILE` and `BIRDCAGE_ALERTS_ALLOW_HTTP`, ["Sign-in"](#sign-in) above for `BIRDCAGE_AUTH_KEY_FILE`,
`BIRDCAGE_PUBLIC_URL`, `BIRDCAGE_AUTH_ADMIN_PASSKEY`, `BIRDCAGE_PASSWORD_LIST_UPDATES`, `BIRDCAGE_TRUSTED_PROXIES`,
`BIRDCAGE_CLIENT_IP_HEADER`, `BIRDCAGE_GEOIP_*` and `BIRDCAGE_OIDC_*`, ["Dashboard TLS"](#dashboard-tls) above for `BIRDCAGE_HTTP_ADDR`,
`BIRDCAGE_HTTP_TLS_CERT`, `BIRDCAGE_HTTP_TLS_KEY` and
`BIRDCAGE_DASHBOARD_HOST`, and
[SECURITY.md](../SECURITY.md#network-exposure) for `BIRDCAGE_INGEST_ADDR`
(issue #32's HTTPS canary ingest listener) and its own network-exposure
guidance.

### `BIRDCAGE_HTTP_TLS_CERT` / `BIRDCAGE_HTTP_TLS_KEY`

The dashboard's operator-supplied certificate and key, PEM file paths --
mode 1 of ["Dashboard TLS"](#dashboard-tls) above. Both or neither; one
alone is a startup error. Reloaded automatically whenever either file's
mtime changes.

### `BIRDCAGE_DASHBOARD_HOST`

Comma-separated hostnames and/or IP addresses the dashboard's own-CA
certificate covers -- mode 2 of ["Dashboard TLS"](#dashboard-tls) above.
Ignored by every other mode. Unset means birdcage guesses (this
machine's hostname, every non-loopback IP address on any interface, and
`localhost`/`127.0.0.1`/`::1`); set it explicitly whenever the dashboard
is reached by a name the guess wouldn't include.

### `BIRDCAGE_CA_DIR`

Where birdcage keeps its own certificate authority (issue #47 slice 1),
used to mint the ingest listener's serving certificate and, since #63,
the dashboard's when no operator certificate is configured. Default
`/var/lib/birdcage/ca` -- inside the Dockerfile's existing
`/var/lib/birdcage` volume, so a container operator gets a CA that
survives a restart with no Dockerfile change.

**The CA is only loaded when something needs it.** A birdcage serving the
dashboard from an operator certificate, or on loopback or a unix socket
behind its own reverse proxy, with `BIRDCAGE_INGEST_ADDR` unset, mints
nothing and never touches this directory -- it does not have to exist and
is not created. Start the ingest listener, or let the dashboard fall to
its minted-certificate default, and this directory becomes required on
the terms below.

If the directory is missing birdcage creates it, mode `0700` (its parent
must exist -- on the container that is the volume). If it already exists
it must be mode `0700` and owned by the birdcage process; birdcage
refuses to start rather than loosen a directory it did not create. The
first time it finds no CA there, it generates one and writes exactly two
files: `ca-key.pem` (mode `0600`) and `ca.pem` (mode `0644`, the public
certificate). Every later start reuses that same CA. This replaces the
former `BIRDCAGE_INGEST_TLS_CERT` / `BIRDCAGE_INGEST_TLS_KEY` settings,
which took an operator-supplied cert/key pair on disk: as of #47 slice 1
(#62 owner decision), the CA key above is the *only* private key
birdcage ever writes to a file -- the listener's own serving certificate
is minted fresh in memory on every start and renewed the same way, never
touching disk.

As of #47 slice 3, this same CA also issues each canary's client
certificate at `POST /enrol/provision` time (`(*ca.CA).IssueClient`,
never written to disk either) and verifies it on every ingest
connection: the ingest listener requires one, matching the bearer
token's canary -- see
[SECURITY.md#network-exposure](../SECURITY.md#network-exposure).

### `BIRDCAGE_ADVERTISE_HOST`

The hostname or IP a canary's agent (#48) reaches this birdcage instance
on, for the ingest listener. Added as a SAN on the CA-minted serving
certificate, alongside `localhost` and `127.0.0.1` (always included), so
a canary connecting to that address passes certificate verification.
Unset is fine for same-host testing, where `localhost`/`127.0.0.1`
already cover it, but a canary reaching birdcage over the network needs
this set to the address it actually dials.

### `BIRDCAGE_ENROL_ADDR`

Issue #47's HTTPS enrolment listener -- `POST /enrol/hello` (slice 1b)
and `POST /enrol/provision` (slice 3), the only two places a freshly
minted deploy token or enrolment secret (`birdcage canary enrol`, see
[docs/enrolment.md](enrolment.md)) are ever accepted. Default `:8444`.
It is not a separate on/off switch: this listener starts whenever
`BIRDCAGE_INGEST_ADDR` is set, since enrolment exists only to hand a
canary the credentials it then uses on the ingest listener -- the two
are one feature. It shares the ingest listener's CA-minted serving
certificate (same SANs, from `BIRDCAGE_ADVERTISE_HOST` and
`BIRDCAGE_CA_DIR` above, same 24h lifetime/6h renewal), but -- unlike the
ingest listener -- never requires a client certificate of its own
callers: a canary has none until `POST /enrol/provision` issues its
first.

`POST /enrol/hello`'s response also carries `ingest_url` (slice 3):
`https://BIRDCAGE_ADVERTISE_HOST:<port of BIRDCAGE_INGEST_ADDR>`, where a
provisioned canary's agent should post. Empty when
`BIRDCAGE_ADVERTISE_HOST` is unset -- birdcage logs a boot warning naming
it, but still starts both listeners.

### `BIRDCAGE_TEST_CLIENT_CERT_TTL`

**Test only -- never set this in production.** Overrides how long an
issued or renewed client certificate lives (normally seven days,
[ADR-0012](adr/0012-scanner-enrolment-proof.md) Part B2), for a live
test that needs a certificate to reach half-life and expiry in minutes
instead of days. A Go duration (e.g. `5m`). Refused at startup, not
silently clamped, if it doesn't parse, is zero or negative, or is longer
than seven days -- it can only ever shorten the real TTL, never lengthen
it. Logged loudly (`WARN`) whenever it is set, so it can never be
mistaken for ordinary configuration in a log stream.

### Enrolment settings: `admin_approval_address` / `release_address`

Issue #54's two addresses, stored as settings (`birdcage settings set
admin_approval_address <value>` / `birdcage settings set release_address
<value>`, see #46's settings CLI) rather than environment variables,
since an operator may reasonably change either without a redeploy. Both
must be set before `birdcage canary enrol` will mint a session -- it
fails with a clear error naming the `settings set` command otherwise.
`POST /enrol/hello`'s success response carries both, so a freshly
enrolled canary's operator knows where an admin approval and a release
each go.

`settings set` refuses anything of another form:

- `admin_approval_address` is one bare email address, `name@domain`, with
  no display name and no list, for example `ops@example.com`. The agent
  compares the signing domain of an approval mail with this address's
  domain byte for byte, so anything else could never approve.
- `release_address` is an absolute `https://` URL with a host and no user
  name, query or fragment. It names the place a release's `SHA256SUMS` is
  published under. This project's own is
  `https://github.com/tomlawesome/birdcage/releases`.

A value stored before this rule is read and used as it was; only a new
`settings set` is checked.

### `MOCKINGBIRD_IMAGE`

Overrides the image name `birdcage canary enrol` and `birdcage agent
upgrade-command` print in their `docker run` command. When the server is a
release build (its stamped version is `X.Y.Z`, with or without a `+` and
eight hex characters after it), the default is the published
image at the server's own version, `ghcr.io/tomlawesome/mockingbird:vX.Y.Z`,
so a canary always matches the server that enrolled it. A server that is not
a release build (a development stamp) defaults to `mockingbird:latest`, to
pair with an image you built locally. An image built by CI carries the
release form of the stamp before its version is published, because a release
is the same bytes promoted: run one of those with these variables set, as the
end-to-end scripts do. `NIGHTJAR_IMAGE`, `HOLDER_IMAGE`,
`OPENCANARY_IMAGE` and `SMB_LURE_IMAGE` work the same way, with the names
`nightjar`, `holder`, `opencanary` and `smb-lure`.

### `MOCKINGBIRD_CA_PIN` / `MOCKINGBIRD_DEPLOY_TOKEN`

Issue #47's own two enrolment inputs -- the two values `birdcage canary
enrol` prints into the `docker run` command alongside `MOCKINGBIRD_BIRDCAGE_URL`
(see [docs/enrolment.md](enrolment.md)). `MOCKINGBIRD_CA_PIN` is birdcage's
CA certificate's SHA-256 fingerprint (lower-case hex); `MOCKINGBIRD_DEPLOY_TOKEN`
is the one-time, five-minute deploy token. Mockingbird reads both only at
startup, and only when its state directory (`MOCKINGBIRD_STATE_DIR`) holds
none of `ca.pem`, `client.pem`, `client-key.pem` or `token` yet -- when both
are set in that situation, it enrols before doing anything else: contacts
`MOCKINGBIRD_BIRDCAGE_URL` (birdcage's enrolment listener, pinned by
`MOCKINGBIRD_CA_PIN`), then writes everything enrolment hands back into the
state directory (mode `0600`):

| File | Contents |
| --- | --- |
| `ca.pem`, `client.pem`, `client-key.pem`, `token` | Same files a canary needs on every later start (`cmd/mockingbird/config.go`). |
| `ingest-url` | The ingest listener's own address, which `MOCKINGBIRD_BIRDCAGE_URL` no longer names once enrolled -- preferred over it for every request after enrolment. |
| `admin-approval-address`, `release-address` | Issue #54's two addresses, as `POST /enrol/hello` returned them. |

Once the state directory already holds all four of `ca.pem`, `client.pem`,
`client-key.pem` and `token`, both variables are ignored -- Mockingbird logs
that it is ignoring `MOCKINGBIRD_DEPLOY_TOKEN` (never its value) and boots
normally. A state directory holding *some* but not all of those four fails
closed at startup, naming which are missing, rather than guessing whether
to enrol or to boot.

### `MOCKINGBIRD_SMB_AUDIT_PATH`

Where Mockingbird reads the SMB lure's audit file. **Unset means the SMB
road does not run**, which is what a canary deployed without the lure looks
like -- no warning, nothing started, because nothing is missing.

Set it only when you have also deployed the lure beside that canary
(`build/smb-lure`, issue #87), and set it to the path of the *read-only*
mount of the volume the lure writes:

```
  -v smb-audit:/audit:ro \
  -e MOCKINGBIRD_SMB_AUDIT_PATH=/audit/smb.log \
```

Read-only is not decoration. The lure is the one container the design
expects to be attacked, and this volume is the only thing it shares with
the canary agent; one-way means a compromised Samba can forge SMB alerts on
its own canary and nothing else -- and a forged alert is itself an alarm.
`birdcage canary enrol` prints both lines for you unless you pass
`--lure smb=off`; see [docs/enrolment.md](enrolment.md).

Either container may start first. The agent's tailer waits for the file to
appear and resumes from a saved position it keeps in
`MOCKINGBIRD_STATE_DIR/smb-position`, so restarting either side loses
nothing -- unlike OpenCanary's own SMB module, which starts reading at the
end of the file and is not used here (see
[docs/opencanary.md](opencanary.md)).

### `BIRDCAGE_INTERNAL_RANGES`

`GET /api/visitors` and `GET /api/trace` (issue #35) classify a source as
"from inside" your own network without being told, using RFC 1918
addresses (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`), IPv6 ULA
(`fc00::/7`), and link-local addresses. If part of your LAN uses address
space outside those defaults, list it here as a comma-separated list of
CIDR blocks, e.g.:

```
BIRDCAGE_INTERNAL_RANGES=100.64.0.0/10,203.0.113.0/24
```

Unset (the common case) adds nothing beyond the built-in defaults. An
invalid entry stops birdcage at startup with an error naming the bad CIDR,
rather than silently ignoring it.

The ranges in force when an alert arrives also decide whether it is
protected from expiry; see
[Keeping old alerts, mail and history](#keeping-old-alerts-mail-and-history).

### `BIRDCAGE_LOG_LEVEL` / `MOCKINGBIRD_LOG_LEVEL`

Each binary reads its own leveled-logging threshold from its own
environment variable, case-insensitively:

| Value | Effect |
| --- | --- |
| `debug` | Everything, including per-cycle detail. |
| `info` | Normal operation (the default -- unset or an unrecognized value both fall back to this). |
| `warn` | Only failures and degraded conditions. |
| `error` | Only failures that stop a subsystem. |

Whatever the level, birdcage always prints the one-time setup code
(`with setup code`), unlock code (`with unlock code`) and escape code
(`with escape code`) lines: its log is the only place they appear, so a
raised threshold must not hide them.

birdcage (`BIRDCAGE_LOG_LEVEL`) prints a startup banner and a boot
inventory (what was configured, what was skipped and why) ahead of its
usual per-request/per-batch lines. Mockingbird (`MOCKINGBIRD_LOG_LEVEL`)
deliberately prints neither: it runs on the honeypot box itself, so unlike
birdcage it never logs its own configuration, and its log lines are
limited to its own startup announcement, connection failures to
birdcage, and the OpenCanary child process starting or exiting.
