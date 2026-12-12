# Batch-a audit record, fifth cycle

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-10; no release exceptions.
- Range: fef8d6f (batch-b's Audited-through) to 58bacc6 (batch-a's frozen tip), about 340 hand-written lines. Ledger and per-finding detail: `2026-12-10-batch-a.md`.
- Stages: docs pass, release pass (three stages with property passes), sweep and ruling, fix batch, fix review, security (four lenses) on the fixed head, fix review of the security fix.
- Fixed now, each reviewed clean: P-S1 and SEC-1 (Medium; SEC-1 with tests first by a different agent), P-F5 (Low, tests first by a different agent), SEC-L1 (Low). Docs: #306.
- After release: #235 (P-R1, P-R2, the key-file warning).
- After the audit: 95f575d pins dovecot 2.4.5-r1 in the e2e mail image (Alpine dropped 2.4.5-r0, failing e2e:mail on !288). Reviewed by a non-author agent: clean.
- No catch-up from dev needed: dev had no commits missing from the fix branch.

Audited-through: 95f575d3445a5c8ab8bbdfb3c72a7affe7bd641c
