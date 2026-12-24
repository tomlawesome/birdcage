# Testing

How birdcage is tested, what the gates measure, and the rules a change has
to meet. The rules themselves are in [CONTRIBUTING.md](../CONTRIBUTING.md)
("Testing expectations"); this page records how they are enforced.

## Layers

| Layer | What runs | Where |
| --- | --- | --- |
| Go unit and package tests | `go test ./... -race`, against SQLite and a real Postgres (`BIRDCAGE_TEST_DATABASE_URL`) | `test:go` |
| Dashboard API contract | `gate/contracttest` (own Go module): `docs/api/dashboard.yaml` against the real handlers on a seeded SQLite database, against `SECURITY.md`'s route table and against every file in `frontend/src/dev/fixtures`; it also checks `frontend/src/test/dashboard-schemas.json` (the document's schemas, regenerate with `go test -run TestSchemasGolden -update .` in `gate/contracttest`). `frontend/src/lib/types.contract.test.ts` reads that file and holds `types.ts` to it (#222) | `test:contract`; the types test in `test:frontend` |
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

**Where it runs (owner 102 and 103a, #187).** Real Responder runs only in
`e2e:poisoner`, an on-demand job: `when: manual` and `allow_failure: true`, so
it never blocks a merge, and offered only in pipelines that can reach the
protected runner (merge requests into `dev`, `preview` or `main`, and `dev`,
`preview` and `main` pushes). It is tagged `responder-isolated`; no other job
carries the tag.

That runner is a dedicated user on the runner host, with its own rootless
Docker and its own gitlab-runner service and `config.toml`, outside the
shared runners' config. It shares no group with the shared runners' user and
cannot read that user's runtime directory, so a container escape lands inside
this user's rootless user namespace with no host capabilities, and cannot
reach the shared runners' Docker or their jobs. The journey's network is
`--internal` (no route out), and rootless networking carries only TCP and UDP
through a userspace stack, so Responder's link-layer multicast and broadcast
never reach a physical segment. The firewall is one `nft -f` file on the
**output hook only**, every rule qualified with `meta skuid <that user>`, and
it is strict: it lets through the GitLab host (`<gitlab-host>`) on 443, its
registry (`<registry-host>`) on 443 and the host's DNS resolver, and drops
everything else, the public internet included. The final `drop` needs the
qualifier too. The kernel's own replies, such as the reset that `reject with
tcp reset` sends, belong to no socket, so a plain `drop` discards them and the
marker connect times out instead of being refused. The owner writes the two
host names into the rules; neither is in the repository. There is no forward hook:
rootless networking forwards nothing on the host, and `skuid` cannot match a
forwarded packet. Responder poisons only the local segment, so the owner's
network is what the boundary protects.

The runner is a protected project runner, so only protected branches reach
it. Its `config.toml` holds three credentials in the runner section's
`environment`, never as CI variables, and the job token is never a fallback
for any of them:

- `FIXTURE_REG_USER`/`FIXTURE_REG_TOKEN`: a read-only deploy token for the
  fixtures project; `scripts/e2e/fixture-pull.sh` logs in with it and fails
  closed without it.
- `BIRDCAGE_REG_USER`/`BIRDCAGE_REG_TOKEN`: a read_registry deploy token for
  this project; `e2e:poisoner` logs in to `$CI_REGISTRY` inside dind with it
  before any pull, and fails closed without it.
- `DOCKER_AUTH_CONFIG`: the runner's own login to `<registry-host>`, for
  pulling the job image and the dind service.

Because nothing but GitLab and its registry is reachable, every image the job
uses comes from this project's registry by digest. The job image and the dind
service are pinned by literal digest in `.dind_isolated` (no docker.io, no
cache mirror, no insecure registry): they are built on demand by
`build:isolated-base` and promoted by the owner (below). Only the e2e helper
is per pipeline: `build:isolated-images` (the ordinary lane, `build:images`'
rules) builds it from the layer `scripts/e2e/stack.sh`'s `build_helper_image`
builds and records its digest in a dotenv. The helper runs only inside dind,
behind the firewall, and is not part of the scope check's trust base. The job
sets `E2E_HELPER_IMAGE_SOURCE` and `EGRESS_SELFTEST_IMAGE` to the helper,
installs nothing, and refuses `E2E_BACKEND=postgres` (the Postgres image is
on docker.io).

**The trusted job image (note 71929).** The image the pre-build script and
the scope check run in is never rebuilt per pipeline: whoever controls a
pipeline must control nothing the check runs on. `build:isolated-base`
(manual, ordinary lane, not fingerprinted, since its output is untrusted until
pinned) builds a candidate: `.dind`'s pinned docker cli plus bash, curl,
python3 and PyYAML, and `.dind_service`'s pinned dind image rebuilt as one platform. It
also builds the e2e helper. It pushes all three under `sha-<commit>` tags
(outside the cleanup policy's `ci-.*` sweep, so a pinned digest is never
collected) and prints `ISOLATED_CLI_DIGEST=`, `ISOLATED_DIND_DIGEST=` and
`ISOLATED_HELPER_DIGEST=` (also kept as the `isolated-base.env` artifact for 30
days). `e2e:poisoner` itself still takes its helper from
`build:isolated-images`. To promote a job image and dind candidate:

1. write the CLI and dind digests into `.dind_isolated` (`isolated/cli@sha256:...` and
   `isolated/dind@sha256:...`) in a merge request;
2. the owner writes the same two into the runner's `config.toml`:
   `allowed_images = ["<registry-host>/<project-path>/isolated/cli@sha256:<cli digest>"]`
   and `allowed_services = ["<registry-host>/<project-path>/isolated/dind@sha256:<dind digest>"]`,
   checks that they equal the ones in `.dind_isolated`, and approves the new
   scope fingerprint on #187 (`.dind_isolated` is fingerprinted);
3. if the pre-build script changed, the owner copies it to `/opt/scope-check`
   again.

Superseded `sha-*` tags under `isolated/cli` and `isolated/dind` are deleted by hand once a new pin lands.

Two runner-side proofs run on every job:

- *The firewall is loaded.* The first step, `scripts/e2e/egress-selftest.sh`,
  probes a marker rule in the shell and inside dind
  (`meta skuid <that user> ip daddr 192.0.2.1 tcp dport 80 reject with tcp reset`):
  192.0.2.1:80 must be refused at
  once, so curl must exit 7 with a failed connect to `192.0.2.1 port 80` (curl 7) or `192.0.2.1:80` (curl 8) and
  "Connection refused" within 3 seconds (not a timeout, a routing error or a
  drop's "Operation not permitted"; curl 8.x prints the errno only with `-v`,
  which the probe passes). A second documentation address, 192.0.2.2 on
  443, must be dropped (curl exits 28): a refusal or any answer fails, since
  only GitLab and its registry may answer. GitLab (`$CI_SERVER_URL`) and the
  registry (`https://$CI_REGISTRY/v2/`) must answer. Otherwise the job stops
  before any fixture is pulled. The marker proves the rules are loaded, not
  that every line is right. A marker that times out (curl 28) usually means
  the final `drop` lacks `meta skuid <that user>` and swallows the kernel's
  reset; the owner reads `nft list ruleset` once at setup.
- *The job is on the dedicated daemon.* The pre-build script (below) takes
  that user's host UID as its fourth argument and refuses unless the first
  line of the job container's `/proc/self/uid_map` and of its `gid_map` is
  exactly `0 <uid> 1` (whitespace normalised): container root is that one
  host user and nothing else is mapped. A shared daemon's subordinate range
  (`0 100000 65536`), the host's own root (`0 0 4294967295`), a missing,
  empty or unreadable map, or a missing or non-numeric UID is refused.

What this gives up against a VM of its own (99b) is kernel separation. The
residual risks: a kernel-level escape could reach the other runners on the
host; the UID-scoped rules live in the host's shared ruleset, so an editing
mistake there affects every runner; and any protected-branch job carrying the
tag can read the read-only fixtures deploy token.

**The synthetic journey (103a).** `e2e:poisoner-synthetic` runs the same
journey, `scripts/e2e/poisoner-stack.sh run` (`poisoner.sh`, then
`agent-settings.sh`), in every pipeline the other e2e journeys run in, on the
ordinary docker lane. `E2E_POISONER_MODE=synthetic` replaces the fixture with
the helper image's synthetic answerer (`scripts/e2e/live-check/attack.py
answer`, as `live-check.sh` runs it) on the same sealed network: it answers
the canary's bait names with its own address, logs each answer, and serves
nothing. It pulls no fixture, needs no deploy token and never touches the
isolated runner. `poisoner.sh`'s detector checks are the same in both modes;
`live` is the default, and any other mode is refused before docker is
touched. `scripts/ci-e2e-guard.py` allows `e2e:poisoner` to be manual only
while this stand-in runs at the `.gate` hop.

`stack.sh` and `poisoner-stack.sh` run the `docker run` commands birdcage
prints through `printed_run` (`scripts/e2e/delivered-conf.sh`), which accepts
only the flags and values in its table. A flag added to `internal/runcmd`
needs its line there in the same change; `scripts/e2e/printed-run.test.sh`
checks the two agree.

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
- Only `e2e:poisoner` references it. The live check (`live-check.sh`) and
  `e2e:poisoner-synthetic` use a synthetic answerer instead of Responder.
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
files (the stack and journey scripts and the scripts they source or run --
`agent-settings.sh`, `journey.sh`, `delivered-conf.sh`, `stack.sh`,
`first-admin.sh`, `totp.sh`, `ci-ensure-image.sh` -- the egress self-test,
the fixture pull, the pin, the check and its test, and the runner's
pre-build script) and the `e2e:poisoner`, `build:isolated-images`,
`lint:fixture-scope`, `.dind`, `.dind_isolated`, `.gate`, `.dind_ready`,
`include`, `default`, `variables` and `workflow` blocks of `.gitlab-ci.yml`, reads the project's members from the API,
and fails the pipeline unless an author with access level 50 wrote that line.
No user id is kept in the repository. Agents post as Claude, so none can
approve a scope change. The check reads #187 and the members with a read-only
project access token held as a masked, file-type CI variable (each reply capped
at 1 MiB), and fails closed without it.

One approval covers a batch landing that touched the scope (#271). When the
only problem is the missing approval the check exits 3 and prints the line to
post. On `batch-a` and `batch-b` (a merge request into one, or a push to one)
`lint:fixture-scope` then only warns (`allow_failure: exit_codes: [3]`); into
or on `dev`, `preview` and `main`, and on the isolated runner, it blocks. Any
other refusal exits 1 and blocks everywhere.

**Two layers hold the scope (#258 SEC-5/SEC-7).** The check runs twice, and
only the second enforces:

1. *The pipeline (feedback).* `lint:fixture-scope` tells a merge request early
   that its scope is not approved. A change could edit the checkout's copy of
   the check in the same commit, so the job never runs it: it always runs the
   copy on a protected ref (`git fetch --depth=1 origin refs/heads/<ref>`,
   then `git show FETCH_HEAD:scripts/responder-scope-check.py`), and refuses on
   a failed fetch or a missing, empty or over-1-MiB file. The ref is
   `$CI_MERGE_REQUEST_TARGET_BRANCH_NAME` on a merge-request pipeline, else
   `$CI_COMMIT_BRANCH`, and must be `batch-a`, `batch-b`, `dev`, `preview` or
   `main`; any other branch, or none, is refused.
2. *The isolated runner (enforcement).* The runner's `config.toml` mounts
   `/opt/scope-check` read-only, holding a fixed copy of the check, the
   pre-build script (reference copy `scripts/runner/responder-isolated-pre-build.sh`)
   and a read_api token file, and sets

   ```
   pre_build_script = "/bin/sh /opt/scope-check/responder-isolated-pre-build.sh /opt/scope-check https://<gitlab-host>/api/v4 51 <uid>"
   ```

   with `<gitlab-host>` filled in with this GitLab instance's host name and
   `<uid>` with the dedicated user's host UID, both by the owner (neither is
   written in the repository). It runs before any
   repository script and trusts only that line and the
   mount: job and pipeline variables outrank GitLab's predefined ones
   (`CI_JOB_NAME`, `CI_API_V4_URL`, `CI_PROJECT_DIR`, `PATH`, the proxy
   variables), so it reads no input from the environment. It resets `PATH`,
   calls `/usr/bin/python3` by absolute path and installs nothing (no package
   mirror is reachable; python3 and PyYAML are the pinned image's own, and a
   job image without them is refused by name), checks the
   current directory (which must hold `.git`), and runs the fixed copy under
   `env -i` with only `PATH` and the token file. The job name is not a gate;
   the check always runs, and it also applies the tag rule to the checkout's
   `.gitlab-ci.yml` (extends resolved, default tags applied): it refuses when a
   job, hidden template or `default` other than `e2e:poisoner` carries the
   tag `responder-isolated`, when `e2e:poisoner` lacks it, when an `include:`
   entry is anything but a file from `ai/agent-infra` pinned to a full commit
   sha, or when `GIT_STRATEGY` or `GIT_CHECKOUT` is set anywhere in the file
   (any `variables:` block, rules, workflow rules or a matrix). An include may
   carry `inputs` only when every name is made of `a` to `z` and `_`, and
   every value is a 40-character lowercase commit sha.

   The tag rule also refuses:
   - a tag with anything but letters, digits, `_` and `-` in it. GitLab fills
     in variables, splits a tag at commas and drops spaces and quotes around
     it; the check does not.
   - the text `responder-isolated` in any key or value outside the tags of
     `e2e:poisoner`, and any `!reference` to `e2e:poisoner`. Comments may
     hold the text.
   - a `<<` that brings a key set earlier in the same mapping, by the mapping
     itself or by an earlier `<<`: GitLab would use the merged value and the
     check the earlier one. Put the `<<` first, and the mapping's own keys win
     in both.
   - a `<<` written in quotes or with a string tag, `!!merge` on any other
     key, a `<<` whose whole list is an alias, and a `<<` that merges a
     mapping it is inside.
   - an unquoted key or value that starts with a colon, because GitLab can
     drop the colon (`extends: :.x` takes the tags of `.x`). Put it in quotes,
     with no tag before them.
   - a mapping or list with a tag such as `!!pairs` (`!reference` is fine), a
     `!!binary` value, and a key that is not a plain string.
   - a top-level entry that is itself a `!reference`, and `tags` that point at
     another `!reference` or at one this file does not hold.
   - a job, hidden template or `default` with a `trigger`, because the check
     cannot see the jobs of the pipeline it starts.
   - an `inherit: default` that is not `true`, `false` or a list of names.
   - `image`, `services`, `cache`, `before_script` or `after_script` at the
     top level: GitLab gives them to every job that does not set its own, and
     the fingerprint does not hold them. Write them under `default`.

   The owner pins the job image and the dind service by the digests in
   `.dind_isolated`, in `config.toml`'s
   `allowed_images` and `allowed_services`, so the shell and python3 it runs
   are that image's own. Nothing in the repository can change the
   fixed copy. **Whenever the check or the pre-build script changes, the
   owner copies the files to `/opt/scope-check` on the runner again**; until
   then the runner refuses `e2e:poisoner`. The runner layer is installed
   before the batch-b into dev merge can run `e2e:poisoner`.

   **Precondition: `disable_cache = true`** in the runner's `config.toml`
   section. With the build cache on, a job whose `GIT_STRATEGY` is `none`
   (set by a pipeline variable, which no YAML rule can see) would find the
   previous, approved checkout still on disk: the check would pass over that
   old tree while the new job lines run. With the cache off there is no old
   tree, so such a job has no `.git` and the pre-build script refuses it.

**Approving a change to the check itself.** A change that edits
`scripts/responder-scope-check.py` or its `FILES` list is judged twice, by
two different copies of the check, so it needs **two Owner notes on #187**:
first the fingerprint the *old* check (the target branch's copy, which the
merge request pipeline runs) computes over the new tree, then, once it has
merged and the owner has copied the new check to the runner, the fingerprint
the *new* check computes over the same tree. Each copy only accepts its own.

**Approving a bumped include pin.** The tag rule cannot see inside the
included `ai/agent-infra` files, so the owner approves a new `ref:` only
after reading the included file at that commit for any job carrying the tag
`responder-isolated` (or setting `GIT_STRATEGY`/`GIT_CHECKOUT`).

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
