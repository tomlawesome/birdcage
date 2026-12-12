# Batch-a audit record, seventh cycle

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-12; no release exceptions.
- Range: cfb58d9 (dev, the v0.2.0 release record's merge) to the fix branch's tip 20ef540: one fix, #315 (the readiness check could not date a new tag past the Git host's first page of 100), about 280 changed lines in `scripts/staleness-check.py` and its test. It blocked the v0.2.0 promotion on row S1 (!295).
- Stages: one auditor ran function, safety and security passes over the whole diff; scale matched to a one-script batch. No reader-facing docs changed, so no docs pass.
- Findings and what was done:

| id | title | severity | who | how | how_many / dev_cost | scale | source | finder_grade | ruling | sweep | refuted_by | dup_of | regression_of | Fix-when | fix commit | fix review | stage | type | qualifier | area | CWE |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| F1 | A prefix answer of 100 or more tags gives no date, so a current pin is reported as old and blocks a promotion | Medium | whoever runs a release | a pinned tool whose version line has 100 or more tags moves to a new release | hours +every_run | 2 | judged | Medium | Medium | kept | | | | now | 20ef540 | clean | function | logic | wrong result | CI scripts | |
| F2 | No test covers a prefix answer of 100 or more tags | Low | developers | the guard changes and nothing fails | minutes | 2 | judged | Low | Low | kept | | | | now | c2bb8dc | clean | function | test gap | missing case | CI scripts | |
| F3 | A repository with a full first page and no shared version part can use 13 of the host's 60 unauthenticated requests an hour | Note | developers | several such pins checked in one hour | none | 2 | judged | Note | Note | kept | | | | no change | | | safety | resource | rate limit | CI scripts | |

- No path was found that makes the check looser: a failed request, bad JSON or the request ceiling still gives no date, and no date counts as old.
- Fix review (non-author): no High or Medium. One Low accepted as it stands: the two answer sizes treated as possibly cut short, 30 and 100, are the host's documented default and largest page sizes, not measured; an answer of exactly that size is not trusted and the tag list is paged instead.
- Tests were written by a different agent from the code; the cases for F1 failed before the fix.
- Catch-up: batch-a caught up from dev by !297 (aa748f9) before the fix merged.
- The v0.2.0 release record's `review:` line was written before this cycle and cannot be edited after the fact, so it does not list this audit's issue (#316).

Audited-through: 941e274b8e5941292e9fcb063a153673ee124b97
