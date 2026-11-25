# Testing

How birdcage is tested, what the gates measure, and the rules a change has
to meet. The rules themselves are in [CONTRIBUTING.md](../CONTRIBUTING.md)
("Testing expectations"); this page records how they are enforced.

## Layers

| Layer | What runs | Where |
| --- | --- | --- |
| Go unit and package tests | `go test ./... -race`, against SQLite and a real Postgres (`BIRDCAGE_TEST_DATABASE_URL`) | `test:go` |
| Frontend unit tests | Vitest with coverage | `test:frontend` |
| Dashboard smoke and pixel checks | Playwright journeys in `frontend/e2e/`, signing in through the door's screens; pixel comparisons of the band, the page below it, the canary page and the sign-in door (`npm run compare:*`) | `test:smoke`, `test:smoke:postgres`; the comparisons in `test:frontend` |
| Image tests | Each built image started and probed on its own | `test:image:*` |
| Live end-to-end journeys | The real images, stack and agents under `scripts/e2e/` | `e2e:*` |

Which jobs run at which hop, and why the `dev` gate is lighter than
`preview`'s, is in [ci-hops.md](ci-hops.md).

## Live testing is not optional

Owner, 2026-09-19: "Every piece of the security infrastructure should be
live tested every single time a change is made that affects it."

A unit test against a fake proves the code agrees with our own assumptions.
Only a live check disagrees with us, which is the whole reason to have one:
#65's packet filter passed every unit test while matching no packets at all,
and only running the real image found it.

CI enforces this; nobody has to remember it. The `e2e` stage (#78) deploys
the real stack -- birdcage, an enrolled Mockingbird container -- and
exercises the real functions, on every merge request and on `dev`. Its jobs
are never `allow_failure`, never `when: manual` and never moved to a
schedule; `lint:ci` (`scripts/ci-e2e-guard.py`) refuses `allow_failure`,
`when: manual` and rules that leave the gate's anchors. A change cannot
reach `dev` without the live checks having run. The project
also refuses a merge unless the pipeline succeeds.

`preview` and `main` carry a higher bar than `dev`, not the same one (#91):
the journeys run again there against Postgres. Which check sits at which hop,
and why, is [ci-hops.md](ci-hops.md); read it before changing
`.gitlab-ci.yml`, because `lint:ci` enforces that shape and refuses an `e2e`
job whose rules match neither hop's anchor.

So a change to enrolment, credentials, the ingest path, the images or
anything else the live checks cover lands with its journey in the same merge
request, not a follow-up issue.

Browser journeys run in Firefox, the primary test browser (#83). Safari
and Edge are added at the `preview` -> `main` promotion, not on every change.
A check that looks enforced and is not is the thing this rule exists to
prevent.

## Attack-tool fixtures

Owner, 2026-09-24: attack tooling used by the e2e journeys -- Responder for
#86, and anything like it later -- is never built in this repository. Its
mirror is public, and a ready-to-run recipe for a poisoner is not something
this project publishes. Such a fixture is built, scanned and kept current in
the private fixtures project on GitLab (`ai/birdcage-fixtures`, #127) and
pulled here by digest; the digest in `scripts/testdata/responder-pin.txt` (`[image]`) is the whole of what lives
in this repository, and moving it is the version check. Never a Dockerfile,
entrypoint or run recipe for such a tool here, not even under `build/e2e-*`.

**Where it runs (owner 99b, #187).** `e2e:poisoner` runs only on a dedicated
runner VM, tagged `responder-isolated`; no other job carries the tag. The VM
does nothing else. Its firewall (one `nft -f` file, on the output and forward
hooks, so dind's containers are covered) lets GitLab and the DNS resolver
through, drops the private, link-local, shared and multicast ranges (IPv4 and
IPv6), and allows the public internet, which the job's image and package
pulls need. Responder poisons only the local segment, so the owner's network
is what the boundary protects. The runner is a protected project runner, so
only protected branches reach it. It holds a read-only deploy token for the
fixtures project in its own `config.toml`, never as a CI variable;
`scripts/e2e/fixture-pull.sh` logs in with it and fails closed without it, and
the job token is never a fallback. The job runs on its own `.dind_isolated`
template: plain docker.io names, no cache mirror (the cache is on the owner's
network). Its first step, `scripts/e2e/egress-selftest.sh`, proves the rules
are loaded each run, in the shell and inside dind: a marker rule
(`ip daddr 192.0.2.1 tcp dport 80 reject with tcp reset`) refuses 192.0.2.1:80
at once, so curl must exit 7 with "Connection refused" within 3 seconds (not
time out), and GitLab must answer. Otherwise the job stops before any fixture is pulled. The marker
proves the rules are loaded, not that every line is right; the owner reads
`nft list ruleset` once at setup.

**Responder v3.2.2.0 is approved by the owner (96a, 2026-11-25, #187) for
defensive testing only**: the `e2e:poisoner` journey, which checks that
birdcage's poisoner detector (#86) catches it. Nothing else may use it. Each
constraint is a check that fails the pipeline
(`scripts/responder-constraints.test.sh`), not a comment:

- No tracked file but the digest pin builds, fetches, vendors or configures it.
- It is pulled only by digest from the private fixtures registry: no tag, no
  other registry, no build here.
- It runs only on an internal network the journey creates for it (no route
  out), with no host network, no published ports, no host path mounted and no
  extra capabilities. `scripts/e2e/poisoner-stack.sh` refuses to start it
  otherwise.
- Only `e2e:poisoner` references it. The live check (`live-check.sh`) uses a
  synthetic answerer instead of Responder.
- The container and the network are removed on exit, on success and on failure:
  the job runs `poisoner-stack.sh run`, which does up, the journey and down
  under one EXIT trap.
- Only the SMB and HTTP servers are on, `RespondTo` is the test canary's
  address alone (the canary holder's Docker-assigned address on the sealed
  network, written into the image's own config with `docker cp` before it
  starts), and it binds one named interface. Its command line and config
  are pinned in `scripts/testdata/responder-pin.txt`; any difference fails CI.

The approval covers this version; moving the digest to another version is a
reviewed change. Anything that widens what Responder does or where it runs
(command line, config, network, job, digest or version) is a scope change and
a project Owner's own note on #187 (97a) with a line reading exactly
`Approve responder scope <fingerprint>`. `lint:fixture-scope`
(`scripts/responder-scope-check.py`) computes the sha256 fingerprint over whole
files (the stack and journey scripts, the pin, the check and its test) and the
`e2e:poisoner`, `lint:fixture-scope`, `.dind` and `.gate` blocks of
`.gitlab-ci.yml`, reads the project's members from the API, and fails the
pipeline unless an author with access level 50 wrote that line. No user id is
kept in the repository. Agents post as Claude, so none can approve a scope
change. The check reads #187 and the members with a read-only project access
token held as a masked, file-type CI variable (each reply capped at 1 MiB), and
fails closed without it.

## Coverage is a ratchet, not a target

Coverage is measured on every merge request and never allowed to fall.

**Go.** `test:go` writes a profile and `scripts/coverage-floor.py` checks it
against `supply-chain/coverage-floors.yml`, one floor per package. A package
fails below its floor, and also fails more than 5 points *above* it: that
means the floor is stale, and the fix is to raise it, never to leave the
headroom. Floors only ever go up. The band the owner set (2026-09-20, issue
#74) is 70–85% statement coverage: a package inside it is done, and effort
belongs on packages below 70%, each of which carries its reason in the yml.
Go measures statements, not branches; a 100% package means every line ran,
not that every condition was tried both ways.

Measure the way CI does or the numbers are wrong in both directions: with
`-race`, and with Postgres up, otherwise `internal/db`'s Postgres paths read
as uncovered. The header of `coverage-floors.yml` has the commands.

**Frontend.** `npm run test:coverage` enforces the thresholds in
`frontend/vitest.config.ts` (statements 85, branches 70 at the time of
writing), set at measured values and never lowered. The report is attached to
the merge request as Cobertura so coverage shows on the diff.

## What a test has to prove

- New behaviour needs a test that would fail without it; prefer what a caller
  or user sees over internal detail.
- A bug fix carries a regression test that reproduces the bug first. A test
  that has never failed proves nothing; if shipping without one, say so on the
  issue.
- Anything that writes the audit log, or could take a mitigation action,
  needs a test proving the audit entry is written.
- A refusal is behaviour: startup checks, authentication and validation paths
  get negative tests, not only the happy path.
- A check that fails and passes again on unchanged code is a flake: record it
  in [flakes.md](flakes.md), and file an issue on its third sighting.
