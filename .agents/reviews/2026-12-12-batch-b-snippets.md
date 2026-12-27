# Batch-b record, 2026-12-12: the shared CI snippet move

Two versions of `2026-12-12-batch-b-record.md` were written on separate branches. That file keeps the one on `dev`. This is the other, unchanged but for its last line, because it alone covers the move of the shared CI snippets up to 6315969 (findings F3 and F4). It is history, not a new starting point for the unaudited-line count.

## Batch-b audit record, eighth cycle

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-12; no release exceptions.
- Range: 882cb96 (dev, batch-a's seventh-cycle merge) to 6315969, two changes. First, to 8e12a80, one fix, #321 (Alpine 3.25 dropped samba 4.23.10-r0, so the smb-lure and e2e-smbclient images could not be built). 17 lines changed in two Dockerfiles, the smb-lure README and two dependency-inventory rows. It blocked the v0.2.0 promotion on row S2 (!295, pipeline 7327, job 86893). Second, 6315969: the shared CI snippet includes move to batch-intake/v2, catchup-check/v4 and dev-landing/v2 (agent-infra 5a0d280, ai/agent-infra#238: job rules no longer read a variable anyone starting a pipeline can set), at the owner's request; 21 lines of `.gitlab-ci.yml`.
- Stages: one auditor ran function, safety and security passes over each diff, grepped the tree for other samba version claims, and checked every job the snippets' new rules touch; scale matched to a pin bump. The README change is a version and date only, so no docs pass.
- Findings and what was done:

| id | title | severity | who | how | how_many / dev_cost | scale | source | finder_grade | ruling | sweep | refuted_by | dup_of | regression_of | Fix-when | fix commit | fix review | stage | type | qualifier | area | CWE |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| F1 | The smbaudit parser's comment names the 4.23.8 binary as the one its formats were checked against | Note | developers | reading the comment when the log format changes | none | 2 | judged | Note | Note | kept | | | | no change | | | function | docs | stale | agent | |
| F2 | The Alpine inventory row says the e2e pins were read the same day, though samba-client now carries its own later date | Note | developers | reading the row | none | 2 | judged | Note | Note | kept | | | | no change | | | function | docs | loose | supply chain | |
| F3 | test:signing-scripts no longer runs on a catch-up MR into a batch, because batch-intake/v2's stop now matches one | Note | developers | a catch-up MR | none | 2 | judged | Low | Note | kept | | | | no change | | | function | ci | coverage | CI | |
| F4 | scripts/ci-config.test.sh models a catch-up MR as outside batch intake, so its model of test:signing-scripts there is now wrong; no assertion covers that case | Note | developers | a later pin on that case | none | 2 | judged | Note | Note | kept | | | | no change | | | function | test gap | stale model | CI | |

- Both images built locally with the new pin and report samba 4.23.14-r0 installed; the e2e SMB journey in the pipeline confirms the smbd log format the parser reads.
- Tests: no new test; readiness row S2 and the e2e SMB journey are the tests. S2 failed on the old pin.
- F3: test:release-scripts runs the same three suites on catch-up MRs, so no coverage is lost; ruled down from Low.
- The include block is part of the responder-scope fingerprint (#187), so the owner's approval of the new fingerprint is needed before this lands on dev.
- No fixes, so no fix review.
- Catch-up: the fix branch was cut from dev's tip, so it brings batch-b up to dev as it merges.

It was audited through 63159697190bd22cabbd9c7e85ce894e26401edd.
