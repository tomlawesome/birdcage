# Batch-b audit record, eighth cycle

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-12; no release exceptions.
- Range: 882cb96 (dev, batch-a's seventh-cycle merge) to the fix tip 8e12a80: one fix, #321 (Alpine 3.25 dropped samba 4.23.10-r0, so the smb-lure and e2e-smbclient images could not be built). 17 lines changed in two Dockerfiles, the smb-lure README and two dependency-inventory rows. It blocked the v0.2.0 promotion on row S2 (!295, pipeline 7327, job 86893).
- Stages: one auditor ran function, safety and security passes over the whole diff and grepped the tree for other samba version claims; scale matched to a pin bump. The README change is a version and date only, so no docs pass.
- Findings and what was done:

| id | title | severity | who | how | how_many / dev_cost | scale | source | finder_grade | ruling | sweep | refuted_by | dup_of | regression_of | Fix-when | fix commit | fix review | stage | type | qualifier | area | CWE |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| F1 | The smbaudit parser's comment names the 4.23.8 binary as the one its formats were checked against | Note | developers | reading the comment when the log format changes | none | 2 | judged | Note | Note | kept | | | | no change | | | function | docs | stale | agent | |
| F2 | The Alpine inventory row says the e2e pins were read the same day, though samba-client now carries its own later date | Note | developers | reading the row | none | 2 | judged | Note | Note | kept | | | | no change | | | function | docs | loose | supply chain | |

- Both images built locally with the new pin and report samba 4.23.14-r0 installed; the e2e SMB journey in the pipeline confirms the smbd log format the parser reads.
- Tests: no new test; readiness row S2 and the e2e SMB journey are the tests. S2 failed on the old pin.
- No fixes, so no fix review.
- Catch-up: the fix branch was cut from dev's tip, so it brings batch-b up to dev as it merges.

Audited-through: 8e12a802b5f9c09a47da0ed6b699fd03748b019d
