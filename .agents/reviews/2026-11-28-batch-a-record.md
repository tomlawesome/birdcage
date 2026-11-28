# Batch-a audit record, #269

- Bug bar: the standing rule (severity scale v2), stamped 2026-11-28; no release exceptions.
- Range: a0cd308 (batch-b's record-covered tip, merged into dev) to 85a7b0b (frozen tip), about 10,800 added lines.
- Stages: docs pass, release pass (three stages) with property passes, ruling and sweep, fix batch, fix review (round 1 clean), security (four lenses and two property passes) on the fixed head, and a security ruling.
- Fixed now (four tests strengthened, each shown failing on broken code, and a twisted upgrade), reviewed by a non-author: merged into batch-a by !223, with a fix for the licence check the dependency upgrade tripped. Next-version items: #235.
- The security pass needed no fix.
- batch-a already contains dev's tip; no catch-up needed.
- Docs: all ten #270 findings were true; corrected by !224, reviewed by a non-author.

Audited-through: f7faea85872ac31e100d16db88c10ce4168b5684
