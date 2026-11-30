# Flakes

A flake is a check that failed and passed again on unchanged code (see the
testing-and-ci procedure). One heading per flake, one line per sighting. The
third sighting gets an issue, linked from the heading; until then this file is
the whole account.

## TestSourceLimitersAllowBoundary (internal/enrol) -- #170

- 2026-09-23 · ed9668f · local `go test ./... -race` in a `golang:1.27`
  container reproducing the `test:go` conditions (real Postgres, non-root
  uid 1001) · "allow() call 3001 = true, want false (burst exhausted)".
  Passed on an immediate rerun of the identical command against the same
  code and the same containers. The assertion is on the exact boundary of a
  rate limiter's burst, so it looks timing-sensitive under `-race`'s added
  scheduling overhead -- but that is a guess from one sighting, not a
  diagnosis. First sighting; nothing changed on the strength of it.
- 2026-09-27 · 072b072 (unrelated change: #138, internal/store test speed)
  · local `go test -race ./...` in a `golang:1.27` container reproducing
  `test:go` (real Postgres, non-root uid 1001, several other containers
  sharing the host) · same symptom, "allow() call 3001 = true, want false
  (burst exhausted)". Second sighting; still not diagnosed, still not
  touched.
- 2026-10-03 · 4e0c378 · `test:go` on `main` pipeline 2006 (job 30280),
  just after the v0.1.0 promotion; the same code passed `test:go` in
  pipelines 1994 and 1995 · same symptom. Third sighting: #170 filed. Likely
  cause there: the limiter refills 50 tokens a second from the real clock,
  so a loop slower than about 20 ms gets one token back.

## e2e:agent-credentials:postgres -- step 3 (certificate_expired)

- 2026-09-27 · 7773730 (!84, frontend-only: trace label placement) ·
  pipeline 1733 job 25050 · "not_delivering with certificate_expired never
  became true ... within 300s (E2E_CLIENT_CERT_TTL=4m)". Passed on retry
  (job 25216) against the same commit. The runner was carrying three
  pipelines at once; not diagnosed. First sighting.

## e2e:enrol-and-hit:postgres -- lifecycle.sh step 6 (rotation)

- 2026-09-27 · 7773730 (!84, frontend-only: trace label placement) ·
  pipeline 1733 job 25048 · "the old-token request could not be sent".
  Passed on retry (job 25217) against the same commit, under the same
  three-pipeline load. Not diagnosed. First sighting. Distinct from #146,
  which fails lifecycle.sh step 1.

## Dependency proxy answers 502 on an image pull (build:images)

- 2026-09-30 · 0c3e368 · pipeline 1845 / build:images · the job's own image
  pull from GitLab's dependency proxy failed "502 Bad Gateway" after 5s,
  before any script ran; the job does not touch the code this batch changed.

## gitleaks release download answers 504 (lint:gitleaks)

- 2026-10-01 · 0b5eb09 · pipeline 1916 (!95) / lint:gitleaks, job 28440 ·
  `scripts/ensure-gitleaks.sh` got "curl: (22) The requested URL returned
  error: 504" from github.com before any scan ran. Retried as job 28489.

## golangci-lint build: module downloads cut off (lint:go)

- 2026-11-21 · e1f21a7 · pipeline 5166 (!187) / lint:go, job 61870 ·
  building the linter, every module fetch from the Go module proxy ended
  "unexpected EOF" before any lint ran. Retried as job 62001.

## startup-refusals.sh -- first refusal outlived its 15 s bound (local)

- 2026-10-10 · 2cbda6f plus the uncommitted #8 slice C journeys · local
  `scripts/e2e/startup-refusals.sh` on a shared host · step 1 (sign-in key
  unset) was killed by its 15 s `timeout` although the container had
  already logged the refusal; the same image exits in about a second when
  run alone, and the rerun straight after passed all five steps. Cause
  unknown: a slow first `docker run` on a busy daemon would fit, but so
  would a real hang -- birdcage logging its refusal and then not exiting
  -- so a refusal outliving the 15 s bound again is not to be waved off as
  this flake without looking.

## Runner disk full during the Go tests (test:go) (host)

- 2026-11-15 · 6dcffab · pipeline 4240 (!122) / test:go, job 51839 ·
  two trusted-proxy tests failed at db.Migrate with "database or disk is
  full (13)"; the runner also warned of a disconnected postgres service
  container. Retried as job 51896, which passed.

## TestSessionCookieSecureAttributeFollowsConfig (internal/auth) (host)

- 2026-11-18 · d49652a · local
  `go test ./... -race` against a throwaway Postgres on a shared host (load
  average about 56) · SecureCookie_false: "POST .../api/auth/totp/confirm:
  context deadline exceeded"; the package took 607 s. Passed alone straight
  after (16 s) and in the full Postgres rerun on the same code.

## portscan step 3, the rate cap holds (e2e:portscan)

- 2026-11-18 · bafbcfe · pipeline 4681 (!154) / e2e:portscan, job 56419 ·
  "alert count climbed to 2": the second alert came from another address on
  the e2e network (5 ports), not the sweeper, and the helper counts alerts
  per canary rather than per source. The product's per-source cooldown held.
  Retried as job 56773, which passed.
- 2026-11-21 · f647bda (batch-a) · pipeline 5115 / e2e:portscan · the same
  message and cause: a second alert from another address on the e2e network.
  Passed in pipeline 5128 on unchanged product code.

## TestCheckStartupAuthContinuityAllowsAUsedDatabaseWithAccounts (cmd/birdcage)

- 2026-11-21 · 2090fe6 · pipeline 5140 (!187) / test:go, job 61454 ·
  subtest a_user.register_audit_row: "register first admin: status 500,
  want 201", with "no such table: audit_log" and "no such table: approvals"
  logged nearby; the package took 580 s. The test is unchanged since #164
  and passed in pipeline 5128; three local runs straight after passed.

## upgrade.sh step 8, the upgraded canary's self-test never completes (e2e:enrol-and-hit)

- 2026-11-23 · 05af5d1 · pipeline 5260 (!190) / e2e:enrol-and-hit:postgres,
  job 62984 · "no self-test issued after the upgrade passed": the run minted
  at 12:10:43 (12 targets) stayed open; the agent logged "11 ok ... 1
  agent-handled (of 12 targets)" at 12:11:45, so one target's event never
  matched at birdcage within the step's 6.5 minutes. The change under test
  touches only pending canaries, and this one was registered. Passed in
  pipeline 5241 on batch-a. Cause unknown; not touched.

## staleness-check.test.sh --deadline case ran slow (lint:scripts)

- 2026-11-23 · 9cda877 (batch-a) · pipeline 5268 (!186) / lint:scripts,
  job 63167 · "--deadline: exit 1 after 7s (want 1, under 6s)": the right
  exit code, a second over the bound, on a runner also carrying the e2e
  journeys. The script is unchanged in batch-a's recent fixes.

## Frontend tests hit Vitest's 5 s timeout (test:frontend) (host) -- ai/agent-infra#170

- 2026-11-23 · 9cda877 (batch-a) · pipeline 5268 (!186) / test:frontend,
  job 63180 · CanaryPage.admin.svelte.test.ts:53 and
  src/door/bars.draw.test.ts:66, each "Test timed out in 5000ms", under the
  same load. Neither file changed in batch-a's recent fixes.
- 2026-11-27 · a81c1e4 plus the uncommitted #257 amendment · local full
  `npx vitest run` on a shared host · src/door/bars.draw.test.ts "animates
  frame by frame" failed once; passed alone and in the next full run.
- 2026-11-27 · 470bcaf (feature/261-door-motion) · local `npm test` on a
  shared host under heavy load · App.behind.svelte.test.ts:31 and
  App.signout.more.svelte.test.ts:41, each "Test timed out in 5000ms"; both
  files took 45 to 55 s to run. Both passed with a 60 s timeout, and the
  whole suite passed straight after, unchanged.
- 2026-11-27 · b47c9b4 plus a type-only change to bars.ts · local
  `npm test`, load average about 100 · five tests "Test timed out in
  5000ms": App.chrome ("draws no Sections tab row"), App.route,
  App.signout.more, App.stream and CanaryPage.admin, three of them in files
  the change does not touch. The suite passed straight after, unchanged.
  Every sighting is on a host busy with other work: a host flake. The
  nearest open issue is ai/agent-infra#170 (the runner admits more jobs
  than there are cores).
- 2026-11-30 · 695bba8 (fix/248-usage) · pipeline 6030 (!238) /
  test:frontend, job 73020 · five tests "Test timed out in 5000ms":
  App.chrome, App.door, App.signout.more, App.signout and App.visitors. The
  change touches no frontend file; the job ran about 1.5 times slower than
  on pipeline 6027.

## App.chrome: clicking "the cage" from a canary page returns to the cage (local) (host) -- ai/agent-infra#170

- 2026-11-27 · fe64f21 (feat/257-visitors) · local full `npx vitest run`
  on a shared host · App.chrome.svelte.test.ts:86 failed once in a full run
  (seen by the #257 test writer); passed alone. Cause not obvious: a
  `waitFor` meeting its 1 s default under load would fit, but that is a
  guess from one sighting. Not touched.
- 2026-11-27 · dd440bc plus the #261 about-sheet fix · local `npx vitest run`
  of three App test files on a shared host under heavy load · "Unable to
  find role="main" and name "the cage"" after 1328 ms: the lookup's own 1 s
  wait ran out. The file passed alone straight after, unchanged.
- 2026-11-27 · 470bcaf · local `npm test`, the same run as the 5 s
  timeouts above · the same lookup failed again; the file passed alone (12
  of 12) and in the next full run, unchanged.
- 2026-11-27 · b47c9b4 plus a type-only change to bars.ts · the same
  local `npm test` as the third 5 s timeout sighting above · the same lookup
  failed; the next full run passed, unchanged. The same host flake as
  the 5 s timeouts.

## "after the door shows and the session resumes" (App.signout.more)

- 2026-11-27 · a81c1e4 plus the uncommitted #257 amendment · local full
  `npx vitest run` on a shared host · failed once; passed alone and in the
  next full run. Not diagnosed. First sighting.

## TestCanaryEnrolStoresThePersona/server (cmd/birdcage)

- 2026-11-27 · a81c1e4 plus the uncommitted #257 amendment · local
  `go test ./...` on a shared host (load average about 28) while vitest
  ran alongside · the subtest was still running at 9m15s when the package
  hit the 10 m timeout. Passed alone straight after (12 s). Not diagnosed.
  First sighting.

## lint:scripts -- ci-block-slice.test.sh, "squawk: listed-migration findings are still in the report"

- 2026-11-28 · 542a61b (!222, design pages only) · pipeline 5778 job 70525 ·
  "not in squawk-report/*.json"; the other 35 checks in the suite passed.
  Passed on retry (job 70620) against the same commit.
- 2026-11-29 · bbaff78 (!232, #275 fix into batch-a) · pipeline 5901 job 71769 ·
  "not in squawk-report/*.json"; the other 35 checks in the suite passed.
  Passed on retry (job 71856) against the same commit.

## TestAdminRoutesNeedASession (internal/auth) (host)

- 2026-11-29 · 272c563 (!226, batch-a → dev) · pipeline 5893 job 71633 ·
  "POST .../api/auth/totp/confirm: context deadline exceeded"; the package
  took 915 s on a loaded runner. Passed in pipeline 5911, whose only change
  was an image download URL (#275).

## test:release-scripts -- ci-ensure-image.test.sh, "a missing local tag with a recorded digest is pulled, retagged, and logged"

- 2026-11-29 · 7d703d9 (!234, docs only) · pipeline 5916 job 71990 · the
  stubbed `docker login` failed: "could not log in to registry.example"; the
  other 8 checks passed. Passed 3 of 3 locally on the same commit.
