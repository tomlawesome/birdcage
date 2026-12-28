# Which checks run at which hop

Issue #91. The delivery flow is `dev -> preview -> main`, and the CI
burden across those hops is deliberately uneven: `dev` runs a gate fast
enough that nobody wants to skip it, and `preview` carries the higher
bar that makes a revision releasable.

This file is the record of which check sits where and why. Change
`.gitlab-ci.yml` and change this with it; `scripts/ci-e2e-guard.py`
refuses a config that does not match the shape described here.

## What the measurements said

The premise worth testing was that the live journeys are what make the
gate slow. Two pipelines say they are not. Run times in seconds, 1330
on `dev` and 1334 on merge request !43:

| job | 1330 | 1334 |
| --- | --- | --- |
| `test:go` | 233 | 218 |
| `lint:go` | 168 | 206 |
| `test:smoke` | 105 | 128 |
| `test:frontend` | 109 | 121 |
| `e2e:enrol-and-hit` | 58 | 129 |
| `e2e:enrol-and-hit:postgres` | 60 | 64 |
| `e2e:smb` | 53 | 59 |
| `e2e:dashboard-own-ca` | 40 | 33 |
| `e2e:snmp` | 34 | 37 |
| **all five journeys** | **245** | **323** |
| whole pipeline, work across both lanes | ~1000 | ~1300 |

Note the spread: the same job varies by a third between two runs, and
in 1334 the five journeys together cost more than `test:go` did. Any
claim resting on a single run is worth less than it looks, which is why
two are given here.

What holds across both is the proportion. The live journeys are about a
quarter of the pipeline's total work, and they run on the `big` lane,
which nothing else uses -- so dropping them frees capacity that the long
chain on the `light` lane cannot use anyway. A quarter of the runner
budget to prove the product actually detects an intruder is
proportionate, and this is the only stage that proves it at all.

So the answer to "which journeys should move off the merge-request
gate" is **none of them**. Run times are stable enough to conclude
that much: they measure work, not waiting.

Wall clock is a different matter, and it is worth being careful here.
`test:frontend` had no `needs:` key, so it waited for the whole `lint`
stage before starting, and `test:smoke` waits on its artifacts in turn
-- the longest chain in the pipeline, scheduled last. It has been given
`needs: []`, because it consumes nothing any lint job produces and a
dependency that is not real can only cost time.

**No figure is claimed for that saving.** The first attempt to measure
one did not survive checking. Across the last fourteen pipelines, wall
clock for essentially the same gate ranged from 330 to 1620 seconds:

| pipeline | wall |
| --- | --- |
| 1297 `dev` | 330 s |
| 1302 MR !39 | 367 s |
| 1328 MR !42 | 409 s |
| 1330 `dev` | 790 s |
| 1334 MR !43 | 1620 s |

The runner is shared with every other project on this host, so a single
pipeline's wall clock mostly measures what else was running at the time.
The spread between two identical gates is larger than any ordering
change could plausibly buy, which means one pipeline cannot show the
effect of one -- 1334 above is this very change, and it was the slowest
of the fourteen because the host was busy.

So: `needs: []` on `test:frontend` is correct on its own terms, and
unquantified on purpose. Anyone wanting the real number needs many runs
compared like for like, or per-job queue time tracked over time -- not a
before-and-after pair. Do not quote a saving from one pipeline; that is
the mistake this paragraph exists to prevent.

## Where the unit tests run (#272)

The unit tests (`test:go`, `test:frontend` and `test:contract`, with their coverage checks)
run on the merge request into a batch branch (`batch-a` or `batch-b`), as
well as on every later hop. A failing unit test refuses the batch merge.
A catch-up merge request into a batch skips them. The end-to-end, smoke and
image jobs still wait for the batch -> `dev` merge request.

## Hop 1 -- every merge request, and `dev`

The baseline gate, in `.gitlab-ci.yml` as the `gate` anchor. Every lint
job, every test job and every live journey. Nothing has been taken out
of it by this issue.

| check | why it is here |
| --- | --- |
| `lint:go` | Go source changes on nearly every branch. Also runs gosec (#199; a high count above its ceiling fails the job) and dupl (#200; duplicated blocks of 150 tokens or more, test files excluded; blocks: a count above the go-dupl ceiling (0) in supply-chain/scan-ceilings.yml fails the job). |
| `lint:licences` | A dependency can arrive on any branch; a licence found late is found after it shipped. |
| `lint:ci` | Guards this arrangement. Cheapest job in the pipeline. |
| `lint:agent-deps` | ADR-0008 decision 4 -- no server package may reach the agent image. Broken by an ordinary import. |
| `lint:scripts` | Every `scripts/*.test.sh`. Ten of them ran nowhere until #100; they test the release path, which has the least other coverage. |
| `lint:flake-check` | #196: the flake log must have an issue and a quarantine entry for any flake with three sightings, and no malformed sighting. A text check on one file, so it costs seconds. |
| `lint:govulncheck` | #51: a known-vulnerable dependency or stdlib CVE can land on any branch and stay until someone reads an advisory by hand; catching it at the same hop as every other lint job is what makes that not happen. |
| `lint:gitleaks` | #28: a secret can arrive in a commit any way other than this host's own pre-commit gate (a different machine, a direct push with the hook bypassed on a workstation without it). Full-history, every merge request and `dev`, same reasoning as the other lint jobs -- a gap found late is found after it shipped. |
| `private-details` | #314: a personal detail (a real address, a home path) can reach a commit past the pre-commit check. The shared scan from ai/agent-infra reads the full history from a fixed start, on every merge request and `dev`. A release-record merge needs it green. |
| `lint:static-scan` | #199: code scanning. actionlint and zizmor over the workflow files, ruff (security rules) over the tracked Python, shellcheck over the tracked shell scripts; gosec runs inside `lint:go`. Each tool runs first on a planted defect and must fail, then on the tree; a finding count above its ceiling in `supply-chain/scan-ceilings.yml` fails, as does a reasonless suppression. Merge requests, `dev`, `preview` and `main`, like the other static checks. Not a fast check: it does not run on the push that lands on `dev`. Reports are kept as artifacts for 30 days. |
| `lint:squawk` | #199: a Postgres migration that takes a long lock or rewrites a table is found when it is written, not when it runs against a live database. squawk over `internal/db/migrations/postgres/*.sql` (the sqlite set is not Postgres), blocks on squawk findings in any migration not listed, with a matching sha256, in `ci/squawk/grandfathered.sha256` (the baseline of migrations that predate the gate). Installed apart from `frontend/` in `ci/squawk`, with no install scripts. The report is kept as an artifact for 30 days. |
| `lint:semgrep` | #199: a Go or TypeScript code pattern the Semgrep CE rule sets flag (p/golang, p/typescript) can arrive on any branch. Blocking on an ERROR-severity finding (#200); the full JSON report is kept 30 days; runs from the official image pinned by digest, logged out with `--metrics=off`, rules fetched at run time. |
| `lint:trivy-config` | #199: Dockerfile misconfiguration (HIGH and CRITICAL) can arrive on any branch that touches `build/`. Blocks on a finding; JSON report kept 30 days; Trivy is installed by `scripts/ensure-trivy.sh` (cosign-verified release). |
| `lint:trivy-fs` | #199: a vulnerable or licence-restricted npm or Go dependency can arrive in any lockfile change. Blocks on a finding; JSON report kept 30 days; the vulnerability database comes from a GitLab cache. |
| `test:frontend` | Unit tests and the pixel gates (band, below the band, canary page, sign-in door, visitors page, account sheets and settings sections, repeat line). Head of the longest chain, so it starts immediately. |
| `test:go` | The unit suite, against SQLite and a real Postgres; a second step runs the real-disk budget tests (`TestB23`, `TestB24`, `TestRealSpace`) without `-race` (#49). |
| `test:go:quarantine` | #196: the tests in `scripts/quarantine.txt`, kept out of `test:go` after a third flake sighting. Does not block (`allow_failure`); not an e2e job. |
| `test:contract` | #222: `docs/api/dashboard.yaml` held against the real handlers on a seeded SQLite database (`gate/contracttest`, its own Go module, so the OpenAPI library stays out of `go.mod`): the routes and methods match the code and `SECURITY.md`, every response validates against its schema, and every dev fixture does too. It also keeps `frontend/src/test/dashboard-schemas.json` equal to the document; `types.contract.test.ts` (in `test:frontend`) holds `types.ts` to that file. Blocking; runs wherever `test:go` does, including the merge request into a batch, because a document that has drifted from the code is a unit-level failure. |
| `test:smoke` | The real binary driven by a browser, in Firefox (#83) -- the owner's browser, so it is the bar every change has to clear. It signs in through the door's screens first (#8): first run with the logged setup code, an authenticator app, the recovery codes, enter. #81 widened its journeys past the hero sentence and four tiles: every section rendering with no console error, the range picker actually re-querying, a live event over the real ingest path reaching the page by SSE, the status strip including the mail item, and a killed birdcage read as a message rather than a blank page. |
| `scan:trivy-images` | #199: a HIGH or CRITICAL vulnerability in the six images `build:images` pushes (birdcage, mockingbird, nightjar, smb-lure, holder, opencanary), operating-system packages only and only where a fixed version exists. Needs `build:images` and reads the pushed digests from the registry with the job token, passed through a private `DOCKER_CONFIG` scoped to `$CI_REGISTRY` (never `TRIVY_USERNAME`/`TRIVY_PASSWORD`, which reach the DB registries too). Blocking: every image is scanned, then the job fails if any had a finding. JSON reports kept 30 days. |
| `test:image:birdcage` | Proves the shipped image starts and answers. |
| `test:image:mockingbird` | Proves nothing in the agent image runs as root. |
| `test:image:opencanary` | Issue #132's own split of what this job used to prove about the combined image: OpenCanary starts as uid 65532 under its shipped hardening and answers a real FTP client. |
| `e2e:enrol-and-hit` | Enrolment and the ingest path change often and are the product's spine. Includes `upgrade.sh` (#54): an agent reporting an older release reads `agent_out_of_date`, and the upgrade command the canary page prints is run for real and brings the same canary back without a token. |
| `e2e:enrol-and-hit:postgres` | The same spine against the other engine birdcage ships. |
| `e2e:agent-credentials` | #130 (ADR-0012 Part B): the credential itself -- agent-made keys, renewal from half-life, conflict detection, one-action revocation. As much the product's spine as enrolment above; a regression here is a scanner an operator cannot trust or cannot get rid of. |
| `e2e:agent-credentials:postgres` | The same journeys against the other engine: `client_certs`' own migration comment warns the two engines compare stored timestamps at different resolutions, and this feature's health signals (`renewal_stalled`, `certificate_expired`) are computed entirely from those comparisons. |
| `e2e:smb` | The OpenCanary `full_audit` parse is brittle by nature -- a fixed-index read of a third-party log line. |
| `e2e:smb-lure` | The lure is the one container the design expects to be attacked, and this is the only check that runs the image that ships: that its hardening flags actually let Samba start, that 445 really lands on the canary's own address, and that one file opened is one alert rather than the five audit lines behind it (#123). Three of its findings were things no unit test could reach -- see the journey's own comments. |
| `e2e:mail` | #80: outbound mail and the approval mailbox against a real Postfix and Dovecot (`build/e2e-mail`, test-only). Mail is where servers disagree with a client -- the first run found Postfix refusing an oversize message at the end of DATA in words no unit test had used -- and the refusal to send in the clear only means something against a server that really does not offer STARTTLS. A DKIM-signed approval is verified against a key birdcage looks up in a real DNS server (`build/e2e-dns`, unbound, test-only), and each signature mutation is refused. |
| `e2e:dashboard-own-ca` | The minted-certificate default. TLS setup is easy to break and hard to notice. |
| `e2e:snmp` | Our own UDP parser, not a third party's. Parser changes are source changes. |
| `e2e:portscan` | The capability and the BPF filter only prove anything against the real image -- #65's own trap was a filter that passed every unit test and matched nothing. `test:image:mockingbird` deliberately cannot cover this: it runs the agent under `--init` with `--security-opt no-new-privileges`, which together turn the feature off (docs/enrolment.md has why). |
| `e2e:poisoner-synthetic` | #86, #187: a synthetic answerer replying to a real canary's real bait lookups, proving a poisoner alert reaches birdcage and the canary never connects to the address it was offered. #124 widens the same job rather than adding a second one: it also pushes a live settings change (the segment profile, via `birdcage agent settings set`) and proves it reaches the already-running canary within one heartbeat -- no container restart, and the bait lookups actually stop -- since that push has nothing to prove without this job's already-baiting canary. Real Responder runs the same journey outside this pipeline (docs/testing.md, "Attack-tool fixtures"). |
| `e2e:postgres-requires-tls` | #84's refusal, watched fire against the real binary. Needs no Postgres server, so it is cheap enough for every merge request. |
| `e2e:scanner` | Nightjar's own host-mount covering (#108) is enforced by the agent, not only by the printed command -- a regression there is a real exposure, not a cosmetic one. |
| `e2e:crowdsec` | ADR-0014 (#4): the real `birdcage crowdsec add` against a real CrowdSec Local API (the official image, pinned by digest, over TLS), and CrowdSec itself asked what it holds afterwards. This is the one check that can disagree with our reading of the LAPI's API; the unit tests run against a fake we wrote. It also proves every refusal -- the never-block floor, CrowdSec's own allowlist, a wrong CA, an `http://` URL, a wrong password -- leaves nothing on the LAPI, which is what makes birdcage safe to hand a credential that could, on the CrowdSec side, do more than add. |
| `e2e:alerts` | #60: the real `birdcage alerts test` and the real deploy-token-reuse alert against a real ntfy server (HTTPS from a throwaway authority, every topic closed, a write-only sender token) and a real Apprise API server (sign-in required, configuration locked, a locked login), both official images pinned by digest and both test fixtures only. The network has no way out and nothing is sent to ntfy.sh. It is the one check that can disagree with our reading of what those servers answer -- the eighteen cases of the try-out table (nine calls, one ntfy case and one Apprise case each) are tried live, and the table of answers goes in `docs/live-checks/`. It also proves a dead ntfy server does not slow the 401 or take the dashboard down. |

## Hop 2 -- the merge request into `main`, and sitting on `preview`

The baseline gate again, plus the `higher_bar` anchor, run sitting on
`preview` and on the merge request into `main`; a push to `main` runs
neither. The journeys above re-run against Postgres, which the merge-request gate exercises
only for `enrol-and-hit`.

| check | why it is here and not at hop 1 |
| --- | --- |
| `e2e:smb:postgres` | Storage-engine differences show up in how an alert is written, not in how it is detected. Proving every journey against both engines is worth a release pipeline and not worth every branch. |
| `e2e:snmp:postgres` | As above. |
| `e2e:smb-lure:postgres` | More than "as above": this journey's assertions are reads of stored alerts rather than of a log line -- the ids it counts from, and the "exactly one" the collapser is judged by, both come out of the store -- so the engine is in the path being tested, not beside it. |
| `e2e:dashboard-own-ca:postgres` | As above. |
| `e2e:mail:postgres` | More than "as above", for the reason `e2e:smb-lure:postgres` gives: every assertion reads `mail_outbox` -- sent or not, attempts, the scrubbed error, what is still owed -- and the fleet-wide hourly cap counts those rows with an engine-specific time comparison. |
| `e2e:scanner:postgres` | As above -- migration 0014's `scan_snapshots` table has a Postgres variant, and the difference worth catching is in how the receipt is written, not in how Nightjar scans. |
| `e2e:crowdsec:postgres` | As above -- every assertion about what birdcage did is a read of `audit_log`, so the engine is in the path being tested, not beside it. |
| `test:smoke:safari` | Browser coverage widens here (#83): Safari (WebKit in Playwright) is worth a release pipeline and not worth every branch. `test:smoke` itself stays at hop 1 too -- this adds to it, nothing moved off Firefox. |
| `test:smoke:edge` | As above, Edge (Chromium with the `msedge` channel). |
| `test:smoke:postgres` | #81: the same seeded story, the same journeys, against Postgres instead of a fresh SQLite file -- the same "storage engine, not detection" reasoning as the `e2e:*:postgres` rows above. Firefox stays the bar; this widens the database, not the browser. |

Pixel-comparison decision (#83, owner, 2026-09-19): `compare:band` and
`compare:below-band` (in `test:frontend`, hop 1) stay on Chromium at
every hop. They check rendering fidelity against the round-6 design
references, which were captured in Chromium -- a drawing, not a browser
compatibility question -- so re-taking them in another engine would buy
nothing and make every future diff against the design harder to read.
The reference shots themselves are unchanged by this issue.

These cost nothing on a merge request. They run on the promotion merge
request -- so a problem is visible *before* the promotion lands -- and
again on `preview` itself.

**Sitting on `main`** (#327). A push to `main` runs no gate job and none
of the higher bar. `main` never builds what ships: `release:promote`
ships the images `preview` built and validated, so a gate there would
test source that is not released. Only these jobs run on that push:
the fast checks `lint:agent-deps`, `lint:ci`, `lint:flake-check`,
`lint:gitleaks`, `private-details` and `test:release-scripts`, then `release:promote`
(manual), `release:mirror-release`, `release:gitlab` and
`sync:mirror-to-github`. The fast checks must pass before the button can
be pressed. What `main` must prove is that its tree is the tree those
images were built from. `release:promote` checks that and refuses a
release whose tree differs from the tree proven on `preview`, printing
both tree ids. The remedy is to promote through `preview` again.
`scripts/ci-release-guard.py --main-push`, run in `lint:ci`, fails if
any other job can run on a push to `main`. The merge request into `main`
still runs the full gate and the higher bar.

`policy:promotion-hop` also lives at this hop: it refuses a merge
request into `preview` from anything but `dev` or a `hotfix/<name>`
branch, and into `main` from anything but `preview`. A hotfix branch is
cut from `preview` and carries one fix that cannot wait for an audit of
everything newer on `dev` (#89, owner 2026-10-02); after the slash its
name may use only letters, digits, `.`, `_` and `-`. Back-merge
`preview` into `dev` afterwards as usual.

`release_readiness` (#215) runs first on every merge request into
`preview` or `main`: the release-readiness check in
[releasing.md](releasing.md#the-readiness-check) -- version, change log,
review issues closed, pins, the record's `review:` line and, on the `main` leg,
published images with evidence that still has a day left. Every other job
of those pipelines waits on it through an optional `needs`, so nothing
expensive starts on a promotion that cannot ship; on pipelines without the
job the optional need is dropped and nothing waits. Only
`policy:promotion-hop`, `release-record`, `release-record-policy`,
`lint:gitleaks`, `private-details` and `lint:flake-check` start beside it,
being seconds each.

`release-record` (#353) checks the release record itself on the same merge
requests: its version, guide, steps and sign-off. It and
`release-record-policy` come from ai/agent-infra, pinned by commit in
`.gitlab-ci.yml`, which only starts them at once.

`release-record-policy` is the fence on the one `release/vX.Y.Z` merge
request per release that may go straight into `dev`: it fails unless the
target is `dev`, the name matches `VERSION`, and only `CHANGELOG.md` and
`docs/releases/v<VERSION>.md` change. It also refuses a merge request that
does not add the record, that deletes either file, or that makes either
anything but a regular file.

## Hop 3 -- publishing, on `preview` and on a `v*` tag

Added by #90. These jobs are not checks and do not belong in the table
above: they are what happens *after* the bar has been cleared. They are
recorded here because `.gitlab-ci.yml` and this file move together.

| job | when | what it is |
| --- | --- | --- |
| `build:images` | hop 1 -- every merge request and `dev` too | builds every shipped image once (birdcage, mockingbird, nightjar and the SMB lure), so `test:image:*` and the `e2e` journeys judge the bytes that later ship, and pushes each to this project's own registry (#112, below) so a later job can recover its tag if a concurrent pipeline's prune got to it first. Not a check itself; it is what makes the checks mean something. |
| `release:push` | push to `preview` | publishes the anchor `sha-<commit>` and proves the registry holds what was tested |
| `release:attest` | push to `preview` | mints the validation evidence. The only job that may sign, fenced by the `birdcage-signing` runner |
| `release:preview` | push to `preview` | verifies that evidence, then creates the `preview` tag |
| `release:promote` | `main`, manual | the single button that cuts a release: verifies again, then moves the tested digest to the version tag |
| `release:gitlab` | `main`, after the button | creates the annotated tag and the release note from `VERSION` |
| `release:mirror-preview` | push to `preview` | copies the `preview` tag to GHCR (the `*_MIRROR_REPO` variables), under the `GHCR_TOKEN`/`GHCR_USER` credential |
| `release:mirror-release` | `main`, after the button | copies the version tag `release:promote` just created to GHCR, the same way |

`release:push` deliberately has no `needs:`, which is what makes it wait
for every job in every earlier stage. A list of jobs there would be a
second copy of the gate, free to drift from the real one.

`scripts/ci-release-guard.py` enforces the shape -- one signer, tagged, and
no job both judging and shipping -- and `lint:ci` runs it. The procedure
and the owner's one-time setup are `docs/releasing.md`.

### Handing an image from `build:images` to a later job (#112)

`build:images` builds every shipped image once so every later job judges the same
bytes; that only works if the bytes are still there when a later job looks.
Every job on this host talks to the same Docker daemon (this runner has one
host, one daemon), which used to be read as "so an image `build:images`
built just sits in that daemon's store for the rest of the pipeline" -- true
for one pipeline at a time, false the moment two overlap. This host runs
several pipelines at once on that one shared daemon, and `build:images`'
own prune (self-healing by design: it deletes every build tag except its
own pipeline's, so whatever a cancelled pipeline left behind is cleared by
the next one) cannot tell a leftover apart from a tag a *different*,
still-running pipeline is using right now. Two pipelines running close
together can each prune the other's image, and whichever one loses the
race gets an e2e or image-test failure that has nothing to do with the
code under test -- see issue #112 for the incident that first showed this.

The fix leaves that prune exactly as it was and makes deletion harmless
instead of forbidden. `build:images` now also pushes each image to this
project's own container registry and records the resulting `repo@digest`
in `release.env`, alongside the local tag it already recorded. Every job
that consumes one of these images -- `test:image:*`, every `e2e:*` job
that uses `build:images`' output, and `release:push` -- calls
`scripts/ci-ensure-image.sh` first: it checks the local tag is still
there, and if a concurrent pipeline's prune got to it first, pulls the
recorded digest back down and retags it, logging that it did. Whoever
prunes, and whenever, the worst case is now one extra pull instead of a
failed job. (`e2e:postgres-requires-tls` is not a consumer of this kind --
it builds and immediately uses its own throwaway image under a
job-specific name, never the shared `birdcage-build`/`mockingbird-build`/
`nightjar-build`/`smb-lure-build`
tags, so it was never exposed to this race and calls nothing new.)

This registry push is transport between this pipeline's own jobs, not a
release -- it never replaces `release:mirror-preview` / `release:mirror-release`'s
publication to GHCR (the `*_MIRROR_REPO` variables, pushed under
`GHCR_TOKEN`/`GHCR_USER`), which is still the only place a consumer, or an
attacker's search engine, would ever find these images by name.

The internal registry needs its own cleanup policy -- deleting `ci-.*`
tags older than about a week is plenty, since nothing here is ever read
after its pipeline finishes. That is a project setting (Settings >
Packages and registries > Container registry, on this GitLab) that only
the project owner can set; an assistant cannot set it. Left unset, the
registry keeps every pipeline's pushed images forever: that is growth,
not breakage, since no job here ever reads an old tag, but it is disk the
project pays for indefinitely until the policy is set.

## What the guard enforces

`scripts/ci-e2e-guard.py` already refused an `e2e` stage that was
missing, empty, `allow_failure: true`, `when: manual` or ruled out of
merge requests. Issue #91 adds the shape above to what it enforces, so
the arrangement cannot decay quietly:

1. Every `e2e` job's rules are **exactly** one of the two anchors,
   `gate` or `higher_bar`. A job with hand-written rules of any other
   shape is refused rather than guessed at -- an unrecognised shape
   fails red, the same way an unreadable file does.
2. At least one `e2e` job is at hop 1, and at least one is at hop 2.
   The second half is the point: without it, `preview` carries the same
   bar as `dev` and "the higher bar" is a sentence in a document.
3. A hop-2 job cannot be the only thing proving something, because
   every hop-1 journey stays at hop 1. Nothing moved; the higher bar is
   additive.

Rule 1 is what makes this durable. "Runs later" decaying into "runs
never" needs a rule edit that the guard names, rather than a plausible
`if:` nobody reads twice.

## Scheduled: the staleness audit

`audit:staleness` (#139) is not a hop at all -- it never runs on a merge
request, on `dev`, `preview` or `main`, only from the GitLab pipeline schedule
whose description is `staleness` (schedule 14, Mondays 06:00 UTC on `dev`;
the job matches it through `$CI_PIPELINE_SCHEDULE_DESCRIPTION`, so
nothing has to be set on the schedule by hand). It runs `scripts/staleness-check.py`, which
reads every pinned Go module, npm package, pip package, container tag,
apk package and checksum-pinned tool this repository names and compares
each against its real upstream -- the live figure that
`supply-chain/dependency-inventory.md`'s own "Latest upstream" column is
only ever a dated snapshot of.

It cannot block a merge, on purpose: a check that only reads the outside
world proves nothing about the change in front of a reviewer, would make
every ordinary pipeline pay for a round trip to half a dozen registries,
and would go red for a reason nobody in that merge request can fix by
editing their own diff. `scripts/ci-e2e-guard.py` enforces the shape --
any `audit:`-prefixed job must sit outside the `e2e` stage and must be
unreachable from anywhere but a schedule -- the same way it already
enforces the hop shape above.

Reading the result: the job's `staleness-report.md` artifact (kept 90
days) is a Markdown table, one row per pin, each with its pinned value,
the latest one found upstream, a status (`current`, `behind`,
`floating`, `waiting`, `accepted` or `unverifiable`), and a note. `waiting`
means the oldest release newer than the pin is under 3 days old on the day
of the run (minimum release age before adoption): it does not fail the job,
and its note gives the release date unless the row already had a note. A
release that fixes a published security advisory the pinned version carries
(looked up per row at api.osv.dev, package names and versions only, for Go,
npm and PyPI rows) skips that wait: the row stays `behind`, its note names
the advisories, and a failed lookup also leaves it `behind`. `behind` and
`unverifiable` both fail the job -- a pin the check could not reach is
not a pass by default, because a check that cannot check must not pass.

A lag the owner wants to accept on purpose -- a version held back for a
documented reason, or an upstream this project's own CI runner genuinely
cannot reach -- is recorded in `supply-chain/staleness.yml`, under
`accepted:` (with a reason and a review-by date, after which it fails
again) or `unchecked:` (for a pin this check has no route to at all).
Nothing is accepted there speculatively: an entry exists only for a lag
the report actually found and the owner actually chose to hold.

## Dependency updates (#186)

Renovate on GitLab proposes dependency updates; Dependabot on the GitHub
mirror is gone. `renovate.json` at the repository root is the policy, and the
`renovate:run` job in `.gitlab-ci.yml` runs it. Merge requests it opens go to
`dev`, labelled `dependencies`. Ordinary updates are proposed only on
Mondays (Europe/London), only once a release is 3 days old, minor and patch
together per kind of dependency; nothing merges by itself. A security fix for
a Go or npm package skips the age and the Monday window and gets its own merge
request.

**Updates without a readable date.** Renovate often finds no release date for
an image digest, and never one for `golang.org/x` modules or GitLab's
`release-cli` image. It would hold those back for ever, so they skip its age
check (not the Monday window). Do the waiting by hand: do not merge one until
3 days after the last commit on its merge request, unless it fixes a published
vulnerability. The day it was opened does not count: Renovate can add a newer
version to an open one. Renovate's own image is pinned to a full version, so it gets
version updates (with the new digest) but never a digest on its own: that
would mean a tag was pushed again.

Go modules are looked up at their source, never through
proxy.golang.org, and the owner's own modules never reach sum.golang.org
either (see the comment on `renovate:run`). Pins held in
`supply-chain/staleness.yml` are held in `renovate.json` too; lift both
together.

**What to do with one of its merge requests.** It targets `dev`, but do not
merge it there. Merge its branch into whichever batch is open (`batch-a` or
`batch-b`) through the usual merge request, then close Renovate's own one.
Until the batch reaches `dev`, Renovate may open a grouped one again on a
Monday; close it if the batch already has everything in it.

- A tool bump leaves its checksums to be updated by hand, so that merge
  request's pipeline fails until they are.

**What it watches.** go.mod, `frontend/`, Dockerfiles, the images and
`go install` pins in `.gitlab-ci.yml`, the tool versions in
`scripts/ensure-*.sh` and the GitHub workflow actions.

**What it does not touch:**

- The hash-locked Python requirements and the `apk` package pins;
  `audit:staleness` still reports both.
- Images with no version in their tag.
- The Playwright image pinned in `scripts/e2e/persona.sh`,
  `scripts/e2e/pw-run.sh` and `scripts/e2e/live-check.sh`. An update of the
  npm package `playwright` leaves it behind: change all three in the same
  merge request.
- npm packages that are only in `package-lock.json`, not in `package.json`.
  Renovate proposes nothing for them, security fixes included.
- Go modules marked `// indirect` in `go.mod`. Ordinary updates move them only
  when a module that needs them moves; a security fix for one may still come
  on its own.

The job runs only when `RENOVATE` is `true` on a scheduled pipeline, and no
other job starts in such a pipeline. What the owner sets up
(nothing here does it):

1. A project access token on this project: role Developer, scope `api`,
   nothing else, with an expiry date (Renovate's GitLab documentation asks
   for at least Developer and the `api` scope for real runs). Developer lets
   it open merge requests and branches; it cannot change settings or merge
   into a protected branch.
2. A CI/CD variable `RENOVATE_TOKEN` holding that token: masked, protected
   (the schedule runs on `dev`, a protected branch), environment scope
   `renovate`. Not "all": every job on a protected branch would then hold
   this token, the ones that run npm install scripts included. With the scope
   only `renovate:run` gets it, because only that job names the environment
   (`action: access`, which records no deployment). Without the variable the
   job fails at once with one line saying so.
3. A pipeline schedule on `dev`, daily (for example 04:17 Europe/London),
   with the variable `RENOVATE` set to `true` and the description
   `renovate` (other jobs start on the descriptions `staleness` and
   `banner-currency`). Daily so that a security fix arrives within a day;
   ordinary updates wait for Monday.
4. A CI/CD variable `GITHUB_COM_TOKEN`, masked, protected, environment scope
   `renovate` for the same reason: a GitHub token with no scopes (it only
   reads public repositories). Without it the job
   still passes, but Renovate skips the GitHub actions, every tool in
   `scripts/ensure-*.sh`, grype and every Go module hosted on github.com,
   with only a warning in the log.

To run it at once, use the schedule's play button (a web or API run is
deliberately not supported).
