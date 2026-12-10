# Batch-b audit record, fourth cycle

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-08; no release exceptions.
- Range: 9cbef67 (batch-a's last Audited-through) to 96ef26c (batch-b's frozen tip), about 4,600 hand-written lines. Ledger and per-finding detail: `2026-12-08-batch-b.md`.
- Stages: docs pass, release pass (three stages with property passes), ruling and sweep, fix batch, fix review, security (four lenses) on the fixed head.
- Fixed now, each with tests first by a different agent and a clean fix review: P-S2 and P-R1 (High), D-S1 (Medium), Tweb-F1, P-F1, P-F6 (Low). Docs: #298.
- Before promotion: #300, fixed 40bb532 (test first in 614583d by another agent; the CI check change reviewed by a non-author, the under-50-line fix by its author). Four other suites that leaked were fixed in 332df5e (#302, owner: no allow list), reviewed by a non-author; any suite that leaves temp files now fails lint:scripts. After release: #235.
- Coverage follow-up: the new `Tx.LockKey` left `internal/db` under its coverage minimum in CI. Tests only, f445d6b, reviewed by a non-author agent.
- Build follow-up: Alpine dropped the pinned smb-lure `python3` build after the audit, failing build:images on the batch->dev MR. Pin bump only, reviewed by its author (2 lines); the recurring cause is #305.
- Second build follow-up: Alpine then dropped the e2e-dns `unbound` pin, failing e2e:mail. Pin bump only, reviewed by its author; same cause, #305.
- No catch-up from dev needed: dev had no commits missing from batch-b at the fix head.

Audited-through: 332df5e07f8dcb4904de0d35b5ec9588a1d4deb5
