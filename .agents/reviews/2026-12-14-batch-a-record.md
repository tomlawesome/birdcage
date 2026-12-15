# Batch-a audit record, the v0.2.1 version change

- Review issue: #339, the same review as the ninth cycle: this batch is what that one left out. Bug bar: the standing rule (severity scale v2), stamped 2026-12-13; no release exceptions.
- Range: 82c19d1e (`batch-a` reopened from `batch-b`'s audited tip and caught up from `dev`) to 769d95b6. Two commits: `VERSION` moves from 0.2.0 to 0.2.1, and `docs/flakes.md` gains two entries. 23 added lines.
- Chunks: one, the `VERSION` line with every place that reads it (the release scripts, the release jobs in the CI file, the Dockerfiles, the build stamp in Go and the frontend). `docs/flakes.md` is a working file: staleness only, and both entries are today's.
- Ledger:

| chunk | stage | run | result |
|---|---|---|---|
| VERSION and its readers | function | wf_1b580a63-aaf | read in full; no findings |
| VERSION and its readers | safety, security | wf_1b580a63-aaf | read in full; V-1 |

- Findings and what was done:

| id | title | severity | who | how | how_many / dev_cost | scale | source | finder_grade | ruling | sweep | refuted_by | dup_of | regression_of | Fix-when | fix commit | fix review | stage | type | qualifier | area | CWE |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| V-1 | Builds on `dev` carry the 0.2.1 stamp before the release exists; they get transport tags only, and `v0.2.1` is made only by the promotion | Note | no one | other | none | 2 | judged | Note | | | | | | never | | unchecked (the documented design, docs/releasing.md "The version") | safety | build | extraneous | ci | |

- Counts: 1 finding by finder grade: 1 Note. No High, Medium or Low, so no ruling and no sweep. Refuted: none. Regressions of an earlier audit's fix: none.
- Fix: none needed.
- Checked by the finders: `scripts/release-version.test.sh` and `scripts/release-record-policy.test.sh` pass with the new value; no second copy of the version has to move with it; nothing can overwrite the released v0.2.0 images or tag.
- Catch-up: done before the change (!315); `dev` holds nothing `batch-a` lacks.

Audited-through: 769d95b693c8767320ee90353785b82e06f3e0f8
