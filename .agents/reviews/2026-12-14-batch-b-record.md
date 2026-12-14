# Batch-b audit record, ninth cycle

- Review issue: #339. Bug bar: the standing rule (severity scale v2), stamped 2026-12-13; no release exceptions.
- Range: b68c8175 (the eighth cycle's baseline) to 29442e17, the v0.2.1 batch: the release path that builds once and promotes the same image (#327), the preview-to-main step (#326), the release check's rate limit (#320), the flaky-test fixes (#291, #312), new tests (#333, #331, #336, #324), docs, and the shared CI snippets at their newer tags. About 2,500 changed lines outside `docs/design/`, which is not read.
- Chunks, each one slice of the range's diff with whole-function context: A, application code (Go and the frontend, tests left out): Function, Robustness, Safety. D, delivery (the CI file, release and guard scripts, pins): Function, Safety. T, tests: Function's test pass. Docs pass over README, CHANGELOG and `docs/*.md`. Property passes: one finder per stage across A, D and T. Security last: three lenses (backend and frontend; data; CI and supply chain) and one property pass, on the head with the fix below.
- Ledger:

| chunk | stage | run | result |
|---|---|---|---|
| A | function, robustness, safety | wf_f7828ef9-691 | read in full; no findings |
| D | function, safety | wf_f7828ef9-691 | read in full; D-F1, D-F2 |
| T | function (test pass) | wf_f7828ef9-691 | read in full; no findings |
| docs | docs pass | wf_f7828ef9-691 | read in full; no findings |
| A, D, T | property, function | wf_f7828ef9-691 | read in full; P-F1, P-F2 |
| A, D, T | property, robustness | wf_f7828ef9-691 | read in full; P-R1 |
| A, D, T | property, safety | wf_f7828ef9-691 | A and D read (the inventory and licence-policy rows by changed line only); of T, the auth reseal and idle tests. The other tests are out of this pass's scope: tests get Function's test pass only |
| A, D | security, three lenses and property | wf_ebedf2ff-933 | read in full; S-1 |

- Findings and what was done:

| id | title | severity | who | how | how_many / dev_cost | scale | source | finder_grade | ruling | sweep | refuted_by | dup_of | regression_of | Fix-when | fix commit | fix review | stage | type | qualifier | area | CWE |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| P-F1 | The e2e stack sets `release_address` to a mail-style value that the setting now refuses, so every e2e journey stops at enrolment | Low | developers | doesn't work | a user fault slips past (the e2e gate cannot run) | 2 | judged | Low | | kept | | | | now | dd19147b, cbe6c99f | inline, by the orchestrator; the first fix missed the frontend smoke script, which test:smoke caught on !312; the second covers it | function | interface | incorrect | shell | |
| D-F1 | The comment above `.higher_bar` says the extra jobs run only on the merge request into `main`; the rule also runs them on one into `preview` | Low | developers | misleading | a little time | 2 | judged | Low | | kept | | | | next | | | function | documentation | incorrect | ci | |
| D-F2 | A comment and the guard's hint name a `.not_on_main_push` template that does not exist; the stop is an inline rule | Low | developers | misleading | a little time | 2 | judged | Low | | kept | | | | next | | | function | documentation | incorrect | ci | |
| P-F2 | No test feeds the real release stamp form (`0.2.1+<8 hex>`) to the default-image code | Low | developers | misleading | a user fault slips past | 2 | judged | Low | | kept | | | | next | | | function | test | missing | tests | |
| P-R1 | The main-push guard reads a `when: never` rule carrying only `changes:` or `exists:` as a sure stop | Note | no one | misleading | none | 2 | judged | Note | | | | | | never | | unchecked (hardening) | robustness | checking | incorrect | ci | |
| S-1 | The same guard point as P-R1, with bridge jobs that have neither `script:` nor `stage:` | Note | no one | other | none | 2 | judged | Low | | kept | | P-R1 | | never | | duplicate | security | checking | incorrect | ci | |

- Counts: 6 findings by finder grade: 5 Low, 1 Note. No High or Medium, so no ruling. The sweep flagged none; it set D-F1 from "a wrong turn" to "a little time" (the pipeline itself shows which jobs run), P-F2 to `next` (a missing test case; the code handles the stamped form today), and S-1 to a duplicate of P-R1 (no such rule or bridge job exists in the CI file today). Refuted: none. Regressions of an earlier audit's fix: none.
- Fix: P-F1 only, in dd19147b and cbe6c99f: `frontend/e2e/smoke.mjs` likewise, and `scripts/e2e/stack.sh` sets `release_address` to `https://e2e.invalid/releases`. The e2e journeys are its test: they could not pass before it. They run on the merge request into `dev`.
- The three `next` Lows and the Note are on #338 (v0.2.1 post-release items).
- Redo rate: 1 of 1. The first fix of P-F1 was incomplete (it missed `frontend/e2e/smoke.mjs`); CI caught it and cbe6c99f completes it.
- Catch-up: none needed; `dev` holds nothing `batch-b` lacks.

Audited-through: cbe6c99feca3bb2dc2fbe6d55003846e3e31deef
