# Flakes

A flake is a check that failed and passed again on unchanged code (see the
testing-and-ci procedure). One heading per flake, one line per sighting. The
third sighting gets an issue, linked from the heading; until then this file is
the whole account.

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
- 2026-12-12 · 1eb80af (!303, batch-b to dev) · pipeline 7358 /
  e2e:enrol-and-hit:postgres, job 87472 · "no self-test issued after the
  upgrade passed": the run minted at 20:20:40 (5 targets) stayed open; the
  agent logged "3 ok, 1 failed ... 1 agent-handled (of 5 targets)" at
  20:21:39, so one target failed rather than going unmatched as on
  2026-11-23. Passed on retry (job 87487) on the same sha. Cause unknown;
  not touched.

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
- 2026-11-27 · 470bcaf · local `npm test`, the same run as a 5 s
  test-timeout sighting (heading removed by #277) · the same lookup failed again; the file passed alone (12
  of 12) and in the next full run, unchanged.
- 2026-11-27 · b47c9b4 plus a type-only change to bars.ts · the same
  local `npm test` as the third 5 s test-timeout sighting (heading removed by #277) · the same lookup
  failed; the next full run passed, unchanged. The same host flake as
  the 5 s test timeouts.
- 2026-11-30 · 124a1ee (chore/204-pins, npm pins bumped) · local `npm test`
  on a shared host · App.chrome.svelte.test.ts, the same test: element not
  found, 1 failed of 1071. The file passed alone straight after, 12 of 12,
  unchanged. Seen before the lookup wait was raised.
- 2026-11-30 · #277 · frontend test setup · raised the lookup wait from 1 s
  to 10 s for the whole suite. The next batch audit removes this heading
  if no sighting has been added since.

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

## CanaryPage.admin: "mark as maintenance · 24 h failing with 500 says the generic text" (test:frontend)

- 2026-12-01 · 88a4c5a (!242, design pages only) · pipeline 6108 job 73930 ·
  `CanaryPage.admin.svelte.test.ts:187`: "expected null to be truthy", the
  `p.act-error` line never appeared inside `vi.waitFor`'s default wait; the
  other 1,076 tests passed. Passed on retry (job 73968) against the same
  commit. Not touched.

## lint:scripts -- ci-config.test.sh stops with no error after "an origin that cannot be fetched from"

- 2026-12-01 · bd23cad (!243) · pipeline 6123 job 74039 · the suite printed
  136 of its 277 `ok` lines and stopped, with no failing check and no error
  text, at the first check that builds a second scratch git origin
  (`mkorigin2`). The branch does not touch that part. Passed on the next
  pipeline (6129, job 74134) with the suite unchanged, and 277 of 277
  locally. Not touched.

## ci-block-slice.test.sh -- squawk report missing a listed migration (lint:scripts)

- 2026-12-01 · ec8bf84 (!245) · pipeline 6151 / lint:scripts, job 74357 ·
  "listed-migration findings are still in the report: not in
  squawk-report/*.json"; the same suite passed on pipeline 6142 and locally
  on unchanged scripts; the job ran 1,245 s on a busy runner.

## test:go and test:go:quarantine -- a Go module download is cut off (proxy.golang.org, unexpected EOF)

- 2026-12-02 · 8ad8540 (!249) · pipeline 6281, jobs 76084 and 76085 ·
  `go test` stopped in setup: fetching modernc.org/libc v1.80.1's .mod from
  the module proxy ended with "unexpected EOF", so every package that
  imports it failed [setup failed] before any test ran. Both jobs passed on
  retry (76268, 76269) with nothing changed.

## lint:scripts -- licence-check-python.test.sh reports "(no RECORD file)" missing though it is in the output

- 2026-12-02 · 83d9159 (!255) · pipeline 6303, job 76311 · "a package with
  no RECORD is caught": exit 1 as wanted, and the printed output contains
  `(no RECORD file)`, yet the check reported the text missing. The same
  scripts passed on pipeline 6281; the retry (job 76435) passed.

## TestB23_NoStatementReturnsMoreThanItsLimitAndJudgingIsPaged/sqlite (internal/store) -- a delete passes the 5 s statement deadline

- 2026-12-04 · 63aae02 (frontend-only change: #276 slice 2) · `test:go` on
  pipeline 6410 (job 77242) · "RunDiskBudget: disk budget step 5: delete:
  context deadline exceeded". Passed on retry (job 77247) on the same code.
  First sighting; likely a slow shared runner, not diagnosed.

## cmd/holder (test:go) -- the package's tests are stopped by "signal: interrupt" in under a second

- 2026-12-04 · 8c41b68 (frontend-only change: #276 slice 3, !259) ·
  `test:go` on pipeline 6427 (job 77451) · "signal: interrupt", then
  `FAIL cmd/holder 0.751s`; every other package passed. The first retry
  (job 77485) failed elsewhere (a flood-test flake since fixed, #290); the second (job 77502) passed.

## TestB26_StepFiveReadsEveryUnprotectedRowAndNoStatementJoinsTheMarks/sqlite (internal/store) -- reading the budget state passes its deadline

- 2026-12-07 · 1af5109 (batch-a into dev, !271) · `test:go` on pipeline
  6717 (job 80598) · "RunDiskBudget: disk budget: read alert budget state:
  context deadline exceeded" (disk_budget_addendum_test.go:737).

## TestB30_BlockedAuditInsertsLeaveTheLedgerAndTheNextCheckWritesTheRow/sqlite (internal/store) -- the ledger keeps the old step

- 2026-12-05 · f8cff18 (docs and frontend only: #276, !263) · `test:go`
  on pipeline 6482 (job 78029) · "ledger = map[1:500], want step 1 =
  1000". Passed five times locally and on retry (job 78043).
- 2026-12-07 · 9cbef67 (record and flake log only, !270) · `test:go` on
  pipeline 6689 (job 80212) · "ledger = map[], want step 1 = 1000", with
  no audit row after the next check. Second sighting.

## TestRunCommandPollLoopClaimsScanAndIgnoresSelftest (cmd/nightjar) -- no order within 2 s

- 2026-12-06 · 0f708e6 (store test change: #290, !265) · `test:go` on
  pipeline 6541 (job 78666) · "no order delivered within 2s"
  (command_test.go:85). Passed on retry (job 78731) on the same code.
- 2026-12-09 · 7a151b1 (pin bump only, !281) · `test:go` on pipeline
  6999 · "command_test.go:85: no order delivered within 2s". The same
  code passed test:go on !282's pipeline.

## TestTS2_AFailedSecondBatchAndAKillLeaveTheFirstBatchCounted/failure_in_the_second_batch/sqlite (internal/store) -- the first batch's delete passes its time limit

- 2026-12-06 · 0f708e6 (#290, !265) · `test:go` retry on pipeline 6541
  (job 78731), host load about 14 · "RunDiskBudget: disk budget step 1:
  delete: context deadline exceeded" (alert_storage_episode_test.go:188).
  Passed on the first run of the same code (job 78666).

## TestConcurrencyCapHeldConnectionsStayUntilTimeoutAndFreedSlotRedirects (internal/tlssniff) -- the dial times out

- 2026-12-06 · 0f708e6 (#290, !265) · `test:go` retry on pipeline 6541
  (job 78731), host load about 14 · "dial tcp 127.0.0.1:…: i/o timeout"
  (tlssniff_test.go:325). Passed on the first run of the same code (job
  78666).

## lint:trivy-fs, lint:trivy-config -- trivy's database download is cut off

- 2026-12-06 · 7ad7e8f (test-only change, !266) · pipeline 6577, jobs
  79168 and 79167 · "curl: (56) OpenSSL SSL_read: ... unexpected eof while
  reading", then "No files to upload". A network cut during the download,
  not a finding.
- 2026-12-07 · d561cc3 (CI script change, !273) · pipeline 6730, jobs
  80722 and 80721 · the same "curl: (56) ... unexpected eof while reading".
  Second sighting.

## test:release-scripts -- the job passes its 5-minute limit -- #295

- 2026-12-06 · bf046f1 (audit fixes, !269) · pipeline 6598, job 79277 ·
  every script test listed passed; the job was stopped by the 5-minute
  timeout while attest-tested-image.test.sh was running.
- 2026-12-06 · b82a5f6 (!266) and f0b01a5 (!269) · pipelines 6600, 6604,
  6609, 6610 · the same timeout. Cause found (#295):
  attest-tested-image.test.sh downloaded cosign on every run because it
  did not set BIRDCAGE_COSIGN; fixed in the commit that adds this line.

## lint:static-scan -- the zizmor download fails

- 2026-12-06 · bf046f1 (audit fixes, !269) · pipeline 6598, job 79282 ·
  "ensure-zizmor: download failed" for the v1.33.1 release from GitHub. A
  network failure, not a finding.

## TestProtectedDeleteIsGuardedLikeEveryAdminRoute, TestAdminRoutesRefuseANonAdminWith403, TestAdminRefusalsAreProblemJSON (internal/auth) -- a 500 when a test person confirms the authenticator app

- 2026-12-07 · 051f5fd (record-only change, !270) · `test:go` on pipeline
  6662 (job 79978) · each "confirm authenticator app: status 500" during
  its set-up, 14-20 s in; internal/auth took 854 s. The same code passed
  on pipeline 6614 (!269).
- 2026-12-08 · 561ad97 (batch-b catch-up, !274) · `test:go` on pipeline
  6784 (job 81152) · the same 500 in TestAdminRoutesNeedASession,
  TestAdminRoutesCSRFAndOriginChecks, TestAdminRoutesRefuseANonAdminWith403
  and TestProtectedDeleteIsGuardedLikeEveryAdminRoute; internal/auth took
  861 s. They pass locally on the same commit, and the retry (job 81187)
  passed.

## lint:ci -- the job passes its 5-minute limit

- 2026-12-07 · 051f5fd (record-only change, !270) · pipeline 6662, job
  79962 · every check it reached passed; stopped by the 5-minute timeout
  in the Dockerfile item-6 checks. Busy runner.
- 2026-12-08 · 561ad97 (!274) · pipeline 6784, job 81136 · every check
  it reached passed; stopped by the timeout after verify-identity-pin.
  Passed on retry (job 81189).

## lint:trivy-fs -- trivy's vulnerability database download times out

- 2026-12-07 · e3798be (CI change, !273) · pipeline 6742, job 80869 ·
  "failed to download artifact from mirror.gcr.io/aquasec/trivy-db:2: ...
  context deadline exceeded". The database download, not the trivy binary
  download above. Passed on retry (job 80966).

## lint:ci -- the Alpine package index fetch fails

- 2026-12-07 · 6fa9038 (!273) · pipeline 6738, job 80806 · "fetching
  https://dl-cdn.alpinelinux.org/alpine/v3.24/main/x86_64/APKINDEX.tar.gz:
  I/O error", then "unable to select packages". Passed on the next
  pipeline.

## TestBackpressureEvictsAndRecoversAfterDrain/postgres (cmd/mockingbird) -- too few alerts arrive in time

- 2026-12-08 · 561ad97 (!274) · `test:go` on pipeline 6784, job 81152 ·
  "intake_test.go:224: timed out waiting for 6 alerts, got 2", in the
  same run as the internal/auth 500s above. Passed on retry (job 81187).

## lint:scripts -- release-readiness.test.sh D5 exits 2, not 1

- 2026-12-08 · 561ad97 (!274) · pipeline 6784, job 81138 · "D5 P4 fails
  on a heading other than the six Keep a Changelog ones: exit 2 (want
  1)". All 193 checks pass locally on the same commit; passed on retry
  (job 81188).

## TestB31_AKillAfterOneBatchThenACheckWritesOneIncompleteRow/budget_off/sqlite (internal/store) -- the ledger is empty after the kill

- 2026-12-08 · 63f828a (CI and e2e image changes only, !277) · `test:go`
  on pipeline 6815 (job 81464) · "disk_budget_addendum_test.go:1032:
  ledger after the kill = map[], want step 1 = 500". The same empty-ledger
  symptom as TestB30's second sighting above; the two may share a cause.

## TestDownstreamTooSlow (internal/agent/receiver) -- the test's own POST gets EOF

- 2026-12-10 · 400fd16 (pin bump only, !283) · `test:go` on pipeline
  7000 (job 83189) · "receiver_test.go:261: POST .../event: EOF". Passed
  on retry (job 83190) on the same commit.

## TestB23 and TestB24, the disk-budget flood tests (internal/store, sqlite) (host) -- #312

TestB23 is now called TestB23_FloodIngestIsNotBlockedAndOneRunFinishes.

- 2026-12-13 · ca71d66 (!307, preview to main) · pipeline 7406 / test:go,
  job 88111 · TestB23_FloodIngestIsNotBlockedAndOneRunFinishesInTime/sqlite:
  "read alerts: context deadline exceeded", one run removed 3498 rows in
  22.4 s (wants at least 20000), 6 probes judged (wants 10).
  TestB24_FloodPassesOneAndTwoKeepEachDaysFirstRow/sqlite: 81020 rows left
  (wants only the 31 day firsts). The same tree passed test:go on preview
  (pipeline 7366) and on !307 (pipeline 7397). The runners were crowded
  (14 e2e jobs queued). Passed on retry (job 88211) on the same sha, with a
  runner focus on. Cause: timing bounds under load; tracked in #312, not
  touched.

## Go test packages time out at 20 minutes on a crowded host (test:go) (host) -- ai/agent-infra#170

- 2026-12-13 · 48a8371 (!308, back-merge of main into dev, no file changes)
  · pipeline 7414 / test:go, job 88257 · four packages hit "panic: test
  timed out after 20m0s" while running tests that had been going only 2 s
  to 1m24s (TestHelpPrintsUsageAndExitsZero,
  TestStorage_RemovedStepIsNullWithNoEpisode,
  TestUnlockCodeIsPrintedWhateverTheLogLevel, TestUpgradeTokenRefusals).
  Retry job 88404 failed on the #291 idle tests instead; the second retry,
  job 88443, passed.
- 2026-12-14 · d9f5c25 (!319, dev to preview) · pipeline 7536 / test:go,
  job 89983 · internal/auth, while running
  TestClientIPHeaderNamesTheHeaderRead, 7 s in. Passed on retry (job 90254)
  on the same sha.
- 2026-12-22 · 8607873 (!329, the Samba pins) · pipeline 8106 / test:go, job
  96541 · internal/auth, while running
  TestUnixSocketPeerIsOneClientWithoutTrustUnixSocket, 29 s in. Not retried:
  the next pipeline of the same merge request (8111), with the same Go code,
  passed.
- 2026-12-22 · 87cb367b (!332, dev to preview) · pipeline 8115 / test:go,
  job 96837 · internal/auth, while running
  TestUnixSocketPeerIsOneClientWithoutTrustUnixSocket, 2 s in. Retried as
  job 97421. Birdcage's own share of the cause, tests hashing passwords at
  the production cost, is #345.

## lint:go cannot download its linter's modules (network) (host)

- 2026-12-14 · 215fea6 (!314, batch-b into batch-a, no file changes) ·
  pipeline 7520 / lint:go, jobs 89567, 89587 and 89599 · `go install` of
  golangci-lint stopped on "stream error: stream ID ...; INTERNAL_ERROR;
  received from peer" while reading from sum.golang.org (twice) and
  proxy.golang.org (once). The fourth run, job 89601, passed on the same
  sha. The same tree passed lint:go in pipeline 7512 an hour earlier.
  Cause: dropped downloads between the runner and the Go module servers;
  nothing changed.

## TestUpgradeWindowEndsDetection (internal/ingest, sqlite) (host)

- 2026-12-14 · 215fea6 (!314, batch-b into batch-a, no file changes) ·
  pipeline 7520 / test:go, job 89586 ·
  TestUpgradeWindowEndsDetection/sqlite: "POST /ingest/heartbeat: ...
  context deadline exceeded (Client.Timeout exceeded while awaiting
  headers)" at upgrade_test.go:119, against the test's own local server.
  The job also logged a "possibly zombie container" warning for its
  postgres service. Passed on retry (job 89600) on the same sha. First
  sighting; not diagnosed, not touched.

## App.storage TF1, "a full item (removed, keep-broken) draws the gauge full" (test:frontend)

- 2026-12-14 · d9f5c25 (!319, dev to preview) · pipeline 7536 /
  test:frontend, job 89982 · "expected 0 to be greater than 0" at
  src/App.storage.kit.ts:105, a `vi.waitFor` with its default 1 s limit.
  Passed on retry (job 90255) on the same sha. First sighting; not touched.

## enrol-and-hit step 11, "GET /api/alerts?service=base did not run" (e2e:enrol-and-hit)

- 2026-12-19 · 9ac3236 (!324, the busybox pins) · pipeline 7818 /
  e2e:enrol-and-hit, job 93258 · the request failed 25 s after the step
  started. Passed on retry (job 93305) on the same sha. First sighting; cause
  unknown, not touched.

## check:reflow (frontend/scripts/reflow-check.mjs, test:frontend)

- 2026-12-11 · 41154b1 (changelog and audit record only) · pipeline 7134,
  job 84615 · "page.waitForSelector: Timeout 8000ms exceeded. waiting for
  locator('.tiles .tile') to be visible" at reflow-check.mjs:446. Passed on
  a retry of the same job (84729). The same code passed in !290's pipeline.
  First sighting.
- 2026-12-11 · 9d55825 (git pin bump only) · pipeline 7161, job 84969 ·
  the same timeout at reflow-check.mjs:446 waiting for '.tiles .tile'.
  Not retried: the branch was pushed again for another failure, and the
  new pipeline ran test:frontend afresh. Second sighting.

## persona.sh step 3, "the agent never logged that every enabled module answered" (e2e:persona) (host)

- 2026-12-23 · 3af643e (the push to preview for v0.2.1) · pipeline 8227 /
  e2e:persona, job 98409 ·
  OpenCanary took 10 s to start on a busy runner. The agent's 10-second
  readiness window ended at 08:02:58, the second in which FTP, HTTP and SSH
  started listening, so it logged one warning for `ssh` and never the line the
  step waits for. The self-test a minute later reached all three. The same
  code passed the job in pipelines 8174 and 8187.

## TestRunHeartbeatLoopSendsImmediatelyThenOnEachTick (cmd/nightjar)

- 2026-12-24 · d10eb8bf · local run of the Go tests with `-race` on a busy host ·
  "expected at least three heartbeats within 5s, got 0" at
  heartbeat_test.go:155. Passed five times in a row on the same code
  afterwards. First sighting; the test's fixed 5-second wait is the likely
  cause.

## TestRenewRejectsTrailingData (internal/ingest, sqlite) (host)

- 2026-12-24 · f703beaf (!339, scripts only since the last passing run) ·
  pipeline 8442 / test:go, job 101292 · "context deadline exceeded
  (Client.Timeout exceeded while awaiting headers)" at coverage_test.go:106.
  The runner's load average was 27 to 30. The same Go code passed in jobs
  101088 and, for this package, 101279. First sighting; not touched.

## lint:scripts -- ci-ensure-image.test.sh, "a failing registry pull is a loud failure naming the digest"

- 2026-12-14 · 307e151 (!318) · lint:scripts, job 89764 · the check stopped at
  "could not log in to registry.example". Passed on retry (job 89806) on the
  same sha. First sighting; not touched.

## lint:scripts -- staleness-check.test.sh, "--deadline: the lookup after the deadline is unverifiable"

- 2026-12-19 · 0258af7 (!320) · lint:scripts, job 93319 · the 2-second deadline was
  reached on the first fixture lookup on a loaded runner. Passed on retry
  (job 93402) on the same commit. First sighting; not touched.

## TestSessionIdleLimitIsTheConfiguredOne (internal/auth) -- the sign-in helper's second step answers 401

- 2026-12-24 · cd2090a0 · local run, not CI · `helpers_test.go`, signIn:
  "second-factor step: status 401 ... invalid code", before the idle check
  began. Passed in 3 later runs on the same code. Cause not established.
  First sighting; not touched.

## TestFoldA_F1_ResendPublishesNoNudge (internal/ingest, sqlite) -- the nudge for a new event did not arrive in time

- 2026-12-26 · 268da5ae · local run, not CI · fold_resend_test.go:148: "no
  nudge for the genuinely new event 21 (hub subscriber lost?)", 15.5 s in,
  during a full local Go run on a busy host. The package passed when run
  alone on the same code. Cause not established. First sighting; not touched.

## TestAcceptance13_RunPrunesRowsThatBecomeEligibleLaterWithNoIngest (internal/retentionsched)

- 2026-12-27 · 82126dc · pipeline 8723 (!347) / test:go, job 104660 ·
  postgres subtest: "timed out waiting for a later tick to remove the alert
  that became eligible". The test's own 5 s wait ran out; the package took
  113 s against 28 s in pipeline 8719, which passed on the same code. Run
  again as job 104734. The wait is now 60 s.

## TestMaxConnections (internal/agent/receiver) -- the surplus connection timed out while connecting

- 2026-12-27 · c3c3c7b2 · pipeline 8731 (!349) / test:go, job 104857 ·
  receiver_test.go:318: "dial surplus: dial tcp 127.0.0.1:40419: i/o
  timeout", the test's own 1 s limit, on a busy runner. Passed 60 of 60 runs
  locally on the same code. First sighting; not touched.

## App.holds.expiry (frontend) -- "a held sign-in carries no end" ran past 30 s

- 2026-12-27 · 86ac658a · pipeline 8738 (!351) / test:frontend, job 104954 ·
  App.holds.expiry.svelte.test.ts:77, "Test timed out in 30000ms", on a busy
  runner. It passed on the same tree in pipeline 8737. Run again as job
  104981. It stepped through five hours of polls; now two.
