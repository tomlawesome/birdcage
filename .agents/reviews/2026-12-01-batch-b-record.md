# Batch-b audit record, #279

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-01; no release exceptions.
- Range: 36b842a (batch-a's record-covered tip, merged into dev) to 8ffb5e8 (frozen tip), about 10,400 added lines.
- Stages: docs pass, release pass (three stages) with property passes, move pass, gap read, ruling and sweep, fix batch, fix review (round 1 clean), security (four lenses and two property passes) on the fixed head, security ruling, and a fix review of the security fix.
- Fixed now, each with tests first by a different agent and a fix review: a resent batch counted once (A-F1, Medium; the owner's limits, 122a), a test's warning-line check (Tgo-F1), and the security ruling's High (S-F1: a service name built into a pattern froze the cage page; now compared as text). Merged into batch-b by !247. Next-version Lows: #235. The ruling's S-F1b (the cage page has no error state): #282.
- Docs: 12 of #280's findings corrected in !247, the 13th with the resend fix; reviewed by a non-author.
- Also in !247: test:go fits its time limit again (#287: the store tests' seed helpers insert 500 rows per statement, guard tests first by a different agent, reviewed by a non-author), and a lint:go gosec false positive in a test helper.
- batch-b already contains dev's tip; no catch-up needed.
- Intake (#288, !250): the batch → dev pipeline's e2e and image-scan jobs, which batch merges do not run, failed on code already audited here: the persona test predated alert folding, and Alpine's openssl 3.5.10-r0 broke the mail image's pin and left smb-lure with two fixable HIGH CVEs. Fixed test-side and with pins only; reviewed by a separate agent, no High or Medium. A second intake (!252) pinned smb-lure's busybox past CVE-2026-140044, released by Alpine the same day, and made persona's capped-password login wait out the fold window (the Low that review raised). A third (this record's MR) made persona's large-body checks count events too.

Audited-through: 3b3016ad75be585064432fbd9bcdf4282617cbc6
