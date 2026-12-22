# Batch-b audit record, the two tests that held up v0.2.1

- Review issue: #339, the v0.2.1 review; these fixes are part of the same release. Bug bar: the standing rule (severity scale v2), stamped 2026-12-13; no release exceptions.
- Range: 87cb367b (`dev`, which `batch-b` catches up to) to 7489180f. Three commits, 121 changed lines, tests and the flake log only. Cheap test password hashes in `internal/auth` and `cmd/birdcage`, and one migrated database per test process in four packages (#345); `e2e:portscan` counts only the sweeping container's alerts (#346).
- Chunks: one, the changed test helpers, `internal/db/dbtest`, the port-scan journey and the flake log.
- Ledger:

| chunk | stage | run | result |
|---|---|---|---|
| release test fixes | function, safety, security | one review agent, not the author, on 7489180f | diff read in full; T-1 |

- Findings and what was done:

| id | title | severity | who | how | how_many / dev_cost | scale | source | finder_grade | ruling | sweep | refuted_by | dup_of | regression_of | Fix-when | fix commit | fix review | stage | type | qualifier | area | CWE |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| T-1 | The test database template is named by process id, never deleted and reused if present, so on a long-lived machine a reused id could pick up another branch's schema | Note | developers | misleading | none | 2 | judged | Note | | | | | | | | | function | test | incorrect | tests | |

- Counts: 1 finding by finder grade: 1 Note, there before this change. No sweep was run. Refuted: none. Regressions of an earlier audit's fix: none.
- Security: the cheap hash is reachable only from test files; no shipped code changes.
- Not checked by the reviewer: the whole `internal/auth` and `cmd/birdcage` suites, which the author ran and which passed, and the timings. `e2e:portscan` runs only on the batch-to-`dev` merge request and must pass there.
- Catch-up: the branch starts from `dev`, so `batch-b` lacks nothing `dev` holds.

Audited-through: 7489180f40a9ba36a34226765bd9d5fbd2004b98
