# Batch-b audit record, fourth cycle

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-08; no release exceptions.
- Range: 9cbef67 (batch-a's last Audited-through) to 96ef26c (batch-b's frozen tip), about 4,600 hand-written lines. Ledger and per-finding detail: `2026-12-08-batch-b.md`.
- Stages: docs pass, release pass (three stages with property passes), ruling and sweep, fix batch, fix review, security (four lenses) on the fixed head.
- Fixed now, each with tests first by a different agent and a clean fix review: P-S2 and P-R1 (High), D-S1 (Medium), Tweb-F1, P-F1, P-F6 (Low). Docs: #298.
- Before promotion: #300. After release: #235.
- No catch-up from dev needed: dev had no commits missing from batch-b at the fix head.

Audited-through: ec4471bc8e6106f3250cb450ebca6bbb7bba42a8
