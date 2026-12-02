# Batch-b audit record, #279

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-01; no release exceptions.
- Range: 36b842a (batch-a's record-covered tip, merged into dev) to 8ffb5e8 (frozen tip), about 10,400 added lines.
- Stages: docs pass, release pass (three stages) with property passes, move pass, gap read, ruling and sweep, fix batch, fix review (round 1 clean), security (four lenses and two property passes) on the fixed head, security ruling, and a fix review of the security fix.
- Fixed now, each with tests first by a different agent and a fix review: a resent batch counted once (A-F1, Medium; the owner's limits, 122a), a test's warning-line check (Tgo-F1), and the security ruling's High (S-F1: a service name built into a pattern froze the cage page; now compared as text). Merged into batch-b by !247. Next-version Lows: #235. The ruling's S-F1b (the cage page has no error state): #282.
- Docs: 12 of #280's findings corrected in !247, the 13th with the resend fix; reviewed by a non-author.
- Also in !247: test:go fits its time limit again (#287: the store tests' seed helpers insert 500 rows per statement, guard tests first by a different agent, reviewed by a non-author), and a lint:go gosec false positive in a test helper.
- batch-b already contains dev's tip; no catch-up needed.

Audited-through: c4a8eb6816c1cdaa75a7dc0656e14c752fed94f8
