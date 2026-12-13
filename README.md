> [!WARNING]
> **Under heavy development:** Birdcage is pre-1.0 and still changing
> shape. Not every feature described in the docs is finished.

# Birdcage

See every hit on your honeypots in one place. Birdcage gathers the alerts
from all your OpenCanary decoys into one dashboard: who touched what, when,
and from where, across your whole network, instead of one log per decoy.
Each canary enrols with its own credentials and reports over HTTPS. One
container, one Go binary with the dashboard built in, on SQLite or
Postgres.

<p align="center">
  <img src="docs/screenshots/dashboard-dark.png" alt="The Birdcage dashboard: one sentence saying what is happening, a timeline of hits per canary, a card for each canary, and the newest events" width="820" />
</p>

## Quickstart

Make a sign-in key in a volume of its own, then start Birdcage with a
second volume for its data:

```sh
docker run --rm -v birdcage-key:/key alpine:3.25 sh -c \
  'set -eu; umask 077; head -c 32 /dev/urandom > /key/auth.key; chown 1000:1000 /key/auth.key; chmod 400 /key/auth.key'
docker run -d --name birdcage --restart unless-stopped \
  -v birdcage-data:/var/lib/birdcage \
  -v birdcage-key:/run/secrets/birdcage:ro \
  -e BIRDCAGE_AUTH_KEY_FILE=/run/secrets/birdcage/auth.key \
  -p 8080:8080 \
  ghcr.io/tomlawesome/birdcage:latest
```

The key seals every sign-in record. Birdcage will not start without it,
and a restored backup is no use without it. Keep a copy somewhere safe,
**apart from your database backups**: a backup that holds both gives
whoever reads it every account. To take that copy:

```sh
(umask 077; docker run --rm -v birdcage-key:/key:ro alpine:3.25 cat /key/auth.key > birdcage-auth.key)
```

Open `https://<docker-host>:8080` and create the first admin. It asks for
a one-time setup code that Birdcage prints to its log, so only someone
with access to the host can claim the admin role:
`docker logs birdcage | grep 'setup code'`. Then it asks for a second
step: an authenticator app or a passkey. The browser warns about the
certificate on first visit, because Birdcage makes its own;
[docs/configuration.md](docs/configuration.md#dashboard-tls) covers
trusting it or bringing your own.

To enrol canaries, Birdcage also needs its canary listeners: add
`-e BIRDCAGE_INGEST_ADDR=:8443 -e BIRDCAGE_ADVERTISE_HOST=<address your
canaries can reach> -p 8443:8443 -p 8444:8444` (8443 takes their alerts,
8444 their enrolment), then follow [docs/enrolment.md](docs/enrolment.md).

Birdcage's own commands, such as `settings` and `agent enrol`, run inside
the container as `docker exec birdcage /birdcage <command>`: the image has
only the one binary, at `/birdcage`, and it is not on `PATH`, so
`docker exec birdcage birdcage ...` fails. The docs write every admin
command that way.

`latest` is the most recent release. To pin one instead, use its tag, such
as `ghcr.io/tomlawesome/birdcage:v0.2.0`. Postgres, mail, single sign-on
and every other setting are in [docs/configuration.md](docs/configuration.md).

## Docs

- [docs/configuration.md](docs/configuration.md) — every setting:
  storage, sign-in, mail, certificates, keep periods, backup and restore
- [docs/enrolment.md](docs/enrolment.md) — adding canaries and scanners,
  and upgrading them
- [docs/opencanary.md](docs/opencanary.md) — what Birdcage uses of
  OpenCanary, and what it works around
- [docs/v1-scope.md](docs/v1-scope.md) — what 1.0 will include, and
  what is planned after it
- [docs/architecture.md](docs/architecture.md) — how the parts fit
  together
- [SECURITY.md](SECURITY.md) — threat model, hardening and how to report
  a vulnerability
- [CHANGELOG.md](CHANGELOG.md) — what changed in each release
- [docs/development.md](docs/development.md) — running, building and
  checking a checkout

## Contributions

Not accepted: no pull requests, and there is no public bug tracker.
Development happens on a private GitLab and this repository is its
mirror. Security problems are the exception: report them privately, see
[SECURITY.md](SECURITY.md#reporting-a-vulnerability).

## Licence

Birdcage is source-available, not open source. See [LICENSE](LICENSE).

**A person or a charity may run it, free of charge, as supplied.** That is the
whole permission: install it, run it, keep a backup. Configuring it is not
modifying it.

Nobody may modify it, build on it, or pass it to anyone else. Third-party
components inside it keep their own licences, several of which allow more than
this one does — those terms are not restricted by this one.

Not permitted at all for a company, including one that only runs it on its own
network and sells nothing; for a government; or for anything funded by the
state, such as a state school or hospital.

A registered charity is permitted whatever else is true of it, including one
that receives government funding. Being a registered charity is the test, not
where its money comes from.

Licences to use it commercially, or to modify or redistribute it, are
available. Ask.
