# Batch-a audit record, the Samba pins

- Review issue: #339, the v0.2.1 review; this fix is part of the same release. Bug bar: the standing rule (severity scale v2), stamped 2026-12-13; no release exceptions.
- Range: 1a341563 (`batch-a` caught up from `dev`) to 889664a8. Two commits. a7c9696d: `samba-server` in `build/smb-lure/Dockerfile` and `samba-client` in `build/e2e-smbclient/Dockerfile` move from 4.23.14-r0 to 4.23.15-r0, with the comments, the lure's README and the dependency inventory (#344), 10 changed lines. 889664a8: the change-log line that answers S-1, 5 added lines.
- Chunks: one, the pins with every place that names these packages or versions, the lure's configuration and entrypoint, and the parser that reads its log.
- Ledger:

| chunk | stage | run | result |
|---|---|---|---|
| Samba pins | function, safety, security | one review agent, on 03677e9e (the same patch before its rebase onto `batch-a`) | diff read in full; S-1 |

- Findings and what was done:

| id | title | severity | who | how | how_many / dev_cost | scale | source | finder_grade | ruling | sweep | refuted_by | dup_of | regression_of | Fix-when | fix commit | fix review | stage | type | qualifier | area | CWE |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| S-1 | The 0.2.1 change log does not say that this update closes CVE-2026-125632, so an operator running the v0.2.0 lure is not told to replace it | Low | end users | misleading | some | 2 | judged | Low | | | | | | release | 889664a8 | fixed: the line tells operators to replace the image; the owner chose to give no details (2026-12-22) | function | documentation | missing | docs | |

- Counts: 1 finding by finder grade: 1 Low. No sweep was run. Refuted: none. Regressions of an earlier audit's fix: none.
- Security: 4.23.15 is a Samba security release. CVE-2026-125632 (an unauthenticated memory read through IPC$) reaches a standalone server with `restrict anonymous = 0`, which the lure sets; read in Samba's own advisory, not exploited here. The change closes it and weakens nothing.
- Not checked by the reviewer: it built and ran nothing. Both images were built locally by the author. `e2e:smb-lure` and `scan:trivy-images` run on the batch-to-`dev` merge request and must pass there.
- Catch-up: done before the change (!326); `dev` holds nothing `batch-a` lacks.

Audited-through: 889664a8a2cc40be5ff35b09ba7d29962427ca19
