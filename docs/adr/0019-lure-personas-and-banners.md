# ADR-0019: A canary presents one product, chosen at enrol, and its banners come from that product's current release

**Status:** Accepted (owner verdicts 2026-11-25 on #141: 88b, 89a, 90a, 91a)
**Date:** 2026-11-25
**Relates to:** #141 (OpenCanary banners are upstream defaults), #174
(honeypot disguise catalogue), #178 (Shrike, the birdcage fork of
OpenCanary), #177 (Pitohui), ADR-0009 (lane is where a node sits, kind is
what it is), ADR-0013 (OpenCanary in its own container). Sources for every
banner string: `docs/design/concepts/141-banners/README.md`.

## Context

The OpenCanary image enables ten services on one address with every
banner at upstream's default. The design dialogue found that the banner
strings are the smaller tell: no real host runs MSSQL, MySQL, SIP, TFTP,
RDP, telnet, FTP and a NAS login page together, so a service-version scan
returns a honeypot's menu whatever each banner says. Four modules cannot
be made honest by configuration at all: the MySQL banner validator only
accepts versions 3 to 6 (all end-of-life), the MSSQL module only answers
as SQL Server 2008R2/2012/2014 (extended support ended July 2024), the
telnet module hard-codes Cisco IOS's "User Access Verification" prompt,
and the SSH algorithm list is Twisted's rather than OpenSSH's. Lane is
free text and nothing in the product ties a lure's identity to anything.

## Decision

1. **Host first.** A canary presents one product. The product decides
   which OpenCanary modules are on, and every banner is the string that
   product's current stable release really sends, from a cited primary
   source. Services the product would not run are closed.
2. **A persona per canary, chosen at enrol** (`--persona`, stored on the
   canary), default `nas`. Two personas now:
   - `nas`: OpenMediaVault 8 on Debian 13. ssh
     `SSH-2.0-OpenSSH_10.0p1 Debian-7+deb13u4`; http `Server: nginx` with
     the OMV login page (#178 owes the page); ftp
     `220 ProFTPD Server (<hostname>) [<address>]`; Samba via Pitohui.
   - `server`: Ubuntu 24.04 LTS. ssh
     `SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13.20`; http
     `Server: Apache/2.4.58 (Ubuntu)` with the stock Apache default page;
     ftp `220 (vsFTPd 3.0.5)`; redis on; Samba via Pitohui.
3. **Lures that can only lie are off** in both personas until Shrike can
   make them honest: telnet (Cisco prompt), mysql (validator), mssql
   (2014), and with them rdp, sip and tftp, which neither product runs.
   Shrike's rework list on #178 takes: a persona-driven telnet pre-login
   sequence (`Debian GNU/Linux 13` / `<hostname> login:`), the MySQL
   validator, an Apache-default-page skin, and later `switch` (Cisco IOS)
   and `windows` personas.
4. **Currency is checked monthly.** Each persona carries a `modelled_on`
   record (distro, suite, package versions, source URLs). A scheduled
   live-check asks the sources.debian.org and Launchpad APIs for the
   suite's current version of each package and fails when a pinned
   version lags or the suite leaves stable; the fix is a one-line banner
   bump. A banner lagging the real distro's security updates is itself a
   tell.

## Options not taken

- **A, one house persona (NAS everywhere).** Cheapest, but every canary
  in a fleet becomes the same box, and a server-lane canary looks like a
  NAS. Rejected 88b.
- **C, a per-lane default.** Same output as B plus a settings map; it
  gives lane a meaning ADR-0009 deliberately withheld, and no lane has a
  fitting persona for IoT until `switch` exists. Rejected 88b.
- **TrueNAS SCALE as the NAS model.** Debian-based too, but iX publishes
  only kernel, ZFS and Docker versions, so its ssh, http and ftp banners
  would be guesses. Rejected 89a; the page decision on #178 is unchanged.
- **Keeping telnet, mysql and mssql on with their tells** because the
  scanners that hit them most are automated. Rejected 90a: a recognised
  honeypot catches nothing and tells the attacker the network is watched.
- **Checking currency by hand at each release.** Rejected 91a.

## Consequences

- A `persona` column on canaries and a migration; `--persona` on enrol
  with validation against the vetted set; the enrol renderer emits the
  persona's conf (hostname and address filled in) and the canary's port
  list follows the persona, so readiness and the self-test read it rather
  than a fixed list.
- The image's baked `opencanary.conf` becomes the `nas` persona; the
  bind-mount override stays for operators who want their own.
- Fewer lures until Shrike: four TCP ports and two UDP ports close.
  Mirai-class telnet scanners are not caught in this release.
- A monthly scheduled pipeline with network access to two public APIs,
  in the `docs/live-checks` pattern.
- Nothing in ingest or the self-test keys on a banner string, so no
  parser changes.
