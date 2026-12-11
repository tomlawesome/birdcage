# Changelog

What changed in each release of birdcage, for the people who run it.
Newest first. The format follows [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/),
and the version numbers follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.2.0] - 2026-12-11

### Changed

- Honeypot canaries now show a lure persona (`nas` or `server`) with its own
  hostname and address in their banners. Telnet, mysql, mssql, rdp, sip and
  tftp lures are closed in every persona, so those alerts no longer arrive
  (ADR-0019, #141).
- `birdcage agent enrol` for a honeypot now requires `--address`, for example
  `--address 192.0.2.10`.
- `birdcage agent upgrade-command` refuses for a canary enrolled before
  personas unless given `--hostname` and `--address`.
- Upgrading rewrites the sign-in accounts document to a newer version on the
  first sign-in. Going back to an earlier image afterwards locks every
  account out unless the accounts document from before the upgrade (the
  `accounts` row of the `auth_documents` table in the database) is restored;
  back the database up first. See "Rolling back after an upgrade" in
  `docs/configuration.md`.
- A dashboard left open and untouched now signs itself out after the idle
  limit: its own background refreshes and event-stream reconnects no longer
  count as activity (#190).
- The dashboard no longer shows the self-test and maintenance buttons (#228).

### Fixed

- A plain `http://` visit to the dashboard's TLS port is now redirected to
  `https://` instead of failing (#212).
- The canary page's status pills show the right state again (#229).

### Security

- Built with Go 1.27.5 (#203, #204), which fixes six security issues in
  `net/http`, `mime/multipart` and `encoding/json` (CVE-2026-97044, -97047,
  -97048, -97049, -97050, -97053) and still carries Go 1.27.3's `crypto/x509`
  fix (#194). `golang.org/x/net` also moves to v0.64.0 (GO-2026-7051,
  GO-2026-7052); birdcage uses only its `bpf` package.
- `enrol` and the upgrade command refuse to make a new certificate authority
  once certificates have been issued from the current one, so existing
  canaries are not cut off (#214).

## [0.1.0] - 2026-10-03

### Added

- The first release. Six images -- birdcage, mockingbird, opencanary,
  nightjar, smb-lure and holder -- published by digest, each with a
  key-based validation attestation, and mirrored to GHCR.

[Unreleased]: https://github.com/tomlawesome/birdcage/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/tomlawesome/birdcage/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/tomlawesome/birdcage/releases/tag/v0.1.0
