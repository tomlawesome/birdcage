# Batch-a audit record, #292

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-06; no release exceptions.
- Range: 759906d (batch-b's record-covered tip, in dev) to af57bf1 (frozen tip).
- Stages: docs pass, release pass (three stages) with property passes, ruling and sweep, fix batch, fix review (round 1 clean), security (four lenses and two property passes) on the fixed head: nothing new, so no security fixes.
- Fixed now, each with tests first by a different agent and a fix review: the storage band said what is kept at clean-up steps it no longer kept (P-F4, Medium; GET /api/storage sends the step, owner 14a) with the over band's wording (P-F5), and a flood test that skipped itself under Postgres (Tgo-F1). Merged into batch-a by !269. Next-version findings: #235.
- Docs: #293's findings and P-F3 corrected in !269; reviewed by a non-author.
- Also in !269: the attest-tested-image tests stopped downloading cosign on every run (#295), which had timed out test:release-scripts.
- batch-a already contains dev's tip; no catch-up needed.

- Moved past 9cbef67 (!270): it adds only first-sighting lines to docs/flakes.md, a working-file log, checked by scripts/ci/flake-check.sh (exit 0) and read against the pipeline 6662 logs it cites.

Audited-through: 9cbef67547d1671f2c15f5fe211fe1403c3c6000
