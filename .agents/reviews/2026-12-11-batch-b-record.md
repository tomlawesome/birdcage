# Batch-b audit record, sixth cycle

- Bug bar: the standing rule (severity scale v2), stamped 2026-12-11; no release exceptions.
- Range: 59cc9a2 (dev, batch-a's merge) to 6a51784 (batch-b's frozen tip): the v0.2.0 security bumps (Go 1.27.5, golang.org/x/net v0.64.0, golang.org/x/sys v0.51.0), about 69 changed lines, owner decision 22c on #204.
- Stages: one auditor ran function, safety, security (CI, containers, supply chain) and docs passes over the whole diff; scale matched to a pin-only batch.
- Findings: F1 (Low, docs, CHANGELOG.md): the Security entry implied the standard-library fixes reached code through x/net; birdcage imports only x/net/bpf. Fixed now in 8c6f869, reviewed by its author (2 lines): clean.
- Known before the audit and left: coverage-floors.yml comments name the 1.27.4 image they were measured on (test:go passed on 1.27.5); the ensure-go.sh comment cites the go.dev listing without the archive size (a wrong hash fails test:smoke).
- Not checked offline: the go1.27.5 tarball hash and image digests against upstream; CI downloads and checks both on every run.
- lint:fixture-scope: the Go image change alters the pinned scope fingerprint; the owner's approval on #187 is needed before dev.
- After the audit: 227a624 moves birdcage's build-stage git pin to the 2.56 series (Go 1.27.5's Alpine image moved to 3.25, failing build:images on !292). Pin bump, comment and inventory row only; reviewed by its author (4 lines): clean. 92dc756 moves the staleness config's Alpine branch for that Dockerfile to v3.25 and makes its test read the pin from the Dockerfile; reviewed by its author (10 lines): clean. The audit missed it because the new Alpine release only showed in the build.
- No catch-up from dev needed: dev had no commits missing from batch-b.

Audited-through: 92dc756c0edd70717af1aaf1b3bf56b1aaf16dea
