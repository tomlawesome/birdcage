# Batch-a audit record, #269

- Bug bar: the standing rule (severity scale v2), stamped 2026-11-28; no release exceptions.
- Range: a0cd308 (batch-b's record-covered tip, merged into dev) to 85a7b0b (frozen tip), about 10,800 added lines.
- Stages: docs pass, release pass (three stages) with property passes, ruling and sweep, fix batch, fix review (round 1 clean), security (four lenses and two property passes) on the fixed head, and a security ruling.
- Fixed now (four tests strengthened, each shown failing on broken code, and a twisted upgrade), reviewed by a non-author: merged into batch-a by !223, with a fix for the licence check the dependency upgrade tripped. Next-version items: #235.
- The security pass needed no fix.
- batch-a already contains dev's tip; no catch-up needed.
- Docs: all ten #270 findings were true; corrected by !224, reviewed by a non-author.

- Coverage gates at the dev landing (#273): a first floor for internal/retentionsched (be22c18) and frontend tests to bring lines back above 92% (168f063, 244a022). Tests and one floor only; reviewed by a non-author, nothing Broken, its three Lows fixed in 244a022.
- Seeded demo order (#263): the story seeder inserts hits oldest first, so the Visitors page's first and last seen are right and the smoke journey's Visitors step passes (e15c327 tests first, 560b9f2 fix, a cmd/seed-story floor of 78; the test's close error checked for errcheck in 7118908). Reviewed by a non-author, nothing Broken.
- OpenMediaVault download (#275): the persona's build fetches the pinned package from a fixed upstream commit, since the package pool drops old versions (34ad3bd tests first, 9c20020 fix; same file, same sha256). Reviewed inline, nothing Broken.

Audited-through: 9c2002095cd3a001d33ebc8a358d50910e2d9415
