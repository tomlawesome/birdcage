# Batch-a audit record, the smb-lure busybox pins

- Review issue: #339, the v0.2.1 review; this fix is part of the same release. Bug bar: the standing rule (severity scale v2), stamped 2026-12-13; no release exceptions.
- Range: b3fa56f2 (`batch-a` caught up from `dev`) to d203f55f. One commit: the three busybox pins in `build/smb-lure/Dockerfile` move from 1.38.0-r9 to 1.38.0-r13, with the comment above them (#341). 2 changed lines.
- Chunks: one, the pins with every place that names these packages or versions (the CI file, scripts, the supply-chain files, the trivy ignore file and the dependency inventory).
- Ledger:

| chunk | stage | run | result |
|---|---|---|---|
| smb-lure busybox pins | function, safety, security | wf_d1d3d9c4-dcb | read in full; no findings |

- Findings: none. The finder noted that exact `-rN` pins of the base image's own packages fail again whenever Alpine drops a revision; that is the intended behaviour (an aged-out pin fails loudly), so it is not a finding.
- Counts: 0 findings. No ruling, no sweep. Refuted: none. Regressions of an earlier audit's fix: none.
- Security: r9 carries CVE-2026-124747 (HIGH), fixed in r12 (`scan:trivy-images` on !320); r13 is past the fix. The image scan on the batch-to-`dev` merge request confirms it.
- Catch-up: done before the change (!321); `dev` holds nothing `batch-a` lacks.

Audited-through: d203f55fd1ad7c08095d1492fd3dd2be07de5d6b
