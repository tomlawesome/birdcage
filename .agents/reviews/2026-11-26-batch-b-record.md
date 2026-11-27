# Batch-b audit record, #258

- Bug bar: the standing rule (severity scale v2), stamped 2026-11-26; no release exceptions.
- Range: 85ceb5c (batch-a's audit record) to 45496f1 (frozen tip), about 12,300 added lines.
- Stages: docs pass, release pass (three stages) with property passes, move pass, ruling and sweep, fix batch, fix review in rounds until clean, security (four lenses) on the fixed head, security ruling, and a fix review of each security fix.
- Fixed now, each with tests first by a different agent and a fix review: merged into batch-b by !203. Release-time and later items: #235. Docs: #259.
- The security ruling needed the isolated Responder runner (#187) before batch-b merges into dev: merged into batch-b by !205, tests first by a different agent, two fix-review rounds (the second clean). The owner approved the scope fingerprint on #187 and installed the runner's check files at b484615.
- Also in !205: the #260 smoke-journey fix, tests first.
- batch-b already contains dev's tip; no catch-up needed.

- Intake fixes, 2026-11-27, after the first batch-b -> dev pipeline (!207): the e2e mail image's postfix pin (Alpine dropped 3.11.7), the lifecycle e2e step that still assumed every port was open (the #141 personas), and #262 (lint:fixture-scope could never be introduced; a hard-coded fallback to another protected ref, per a Fable ruling, tests first by a different agent, reviewed by a non-author).

- Intake fixes, round 2, 2026-11-27, after the second batch-b -> dev pipeline (!207): the synthetic poisoner fixture's answerer joins the LLMNR group on its own address (an internal docker network has no multicast route; with a test), the lifecycle e2e step's alert query on sqlite (a quoting fault in the first intake fix), tests that bring persona, runcmd and selftestsched up to their coverage floors (no floor lowered; persona gains one, runcmd's rises), and a 5 minute limit for lint:static-scan. Reviewed together by a non-author: no findings above Note. The scope fingerprint is unchanged.

Audited-through: 9088d086c1fff3a4f2d01c13ba85d788ac0aa875
