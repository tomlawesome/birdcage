# Batch-b audit record, eighth cycle

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-12; no release exceptions.
- Range: 882cb96 (dev, batch-a's seventh-cycle merge) to 8f98179, two fixes. First, to 8e12a80, one fix, #321 (Alpine 3.25 dropped samba 4.23.10-r0, so the smb-lure and e2e-smbclient images could not be built). 17 lines changed in two Dockerfiles, the smb-lure README and two dependency-inventory rows. It blocked the v0.2.0 promotion on row S2 (!295, pipeline 7327, job 86893). Second, 7c5c279 and 8f98179: #323, `scripts/static-scan.sh` unsets GH_TOKEN and GITHUB_TOKEN instead of stopping when one is set (the project variable GITHUB_TOKEN, added 2026-12-12 for row S1, reaches every protected job; lint:static-scan failed on !303, pipeline 7351, job 87296), plus a new test, `scripts/static-scan-token.test.sh`, written from the issue by a separate agent.
- Stages: one auditor ran function, safety and security passes over the whole diff and grepped the tree for other samba version claims; scale matched to a pin bump. #323 had one inline review by a separate agent, over the fix and its test. The README change is a version and date only, so no docs pass.
- Findings and what was done:

| id | title | severity | who | how | how_many / dev_cost | scale | source | finder_grade | ruling | sweep | refuted_by | dup_of | regression_of | Fix-when | fix commit | fix review | stage | type | qualifier | area | CWE |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| F1 | The smbaudit parser's comment names the 4.23.8 binary as the one its formats were checked against | Note | developers | reading the comment when the log format changes | none | 2 | judged | Note | Note | kept | | | | no change | | | function | docs | stale | agent | |
| F2 | The Alpine inventory row says the e2e pins were read the same day, though samba-client now carries its own later date | Note | developers | reading the row | none | 2 | judged | Note | Note | kept | | | | no change | | | function | docs | loose | supply chain | |
| F5 | The new token test is not in test:release-scripts' list of suites, so no pipeline would run it | Low | developers | a later change that brings the stop back | none | 2 | judged | Low | refuted | | ruling | | | no change | | | function | test gap | not run | CI | |

- Both images built locally with the new pin and report samba 4.23.14-r0 installed; the e2e SMB journey in the pipeline confirms the smbd log format the parser reads.
- Tests: no new test; readiness row S2 and the e2e SMB journey are the tests. S2 failed on the old pin. #323: the new test failed 4 of 9 checks before the fix and passes 9 of 9 after; static-scan.test.sh 18 of 18. The test's `cp -r` became `cp -R` after CI's shellcheck 0.12.0 flagged it (SC2336); the full static scan then passed locally with the CI-pinned tools. It also now unsets CI_MERGE_REQUEST_TARGET_BRANCH_NAME, after lint:scripts failed it in an MR pipeline (job 87398); it then passed in that job's own image with MR variables set.
- F5: refuted; lint:scripts runs every scripts/*.test.sh by glob (`.gitlab-ci.yml`, the loop under "Every scripts/*.test.sh"), and the suite leaves its temp directory empty as that job requires.
- No fixes, so no fix review.
- Catch-up: the fix branch was cut from dev's tip, so it brings batch-b up to dev as it merges.

Audited-through: b68c81750f74210c61f56956a8c5dce1b1e20daf
