# Design dialogue: what the OpenCanary lures say they are (#141)

Date: 2026-11-25. Picked by the owner as the next design dialogue (87c).
The HTTP log-flag slice of #141 is done; this page settles the other
half, the banner choice, which the issue reserved as a design call.
Folder named after the issue, not a round number: this is not a screen
and no letters are consumed from the UI rounds.

## The problem, restated after reading the code

`build/opencanary/opencanary.conf` ships every banner at OpenCanary
0.9.10's default. A default set is a fingerprint on its own, but reading
the modules shows the banner strings are the smaller half of the tell:

1. **One address, ten unrelated services.** The image enables ftp, http,
   mysql, ssh, redis, rdp, sip, tftp, telnet and mssql on one IP. No real
   host runs a Microsoft SQL Server, a MySQL, a SIP registrar, a TFTP
   daemon and an RDP listener together. A service-version scan of a real
   machine returns a *set* that belongs to one product; here it returns
   a honeypot's menu. So "which banner" cannot be answered per service:
   the unit of coherence is the host, and the host decides which
   services exist at all.
2. **Four modules cannot tell the truth whatever the config.**
   - `mysql.banner` is validated against `^[3456]\.` (`mysql.py:191`),
     so it can only claim MySQL 3 to 6. Every 5.x line is out of support
     (5.7 ended 31 Oct 2023; endoflife.date, cross-checked against
     Oracle's lifetime policy). A supported MySQL (8.0, 8.4, 9.7) or any
     MariaDB (10.x, 11.x) is refused by the validator.
   - `mssql.version` accepts `2008R2`, `2012`, `2014` only
     (`mssql.py:100-104`, the canned pre-login replies). SQL Server
     2014's extended support ended 10 Jul 2024
     ([Microsoft Lifecycle](https://learn.microsoft.com/en-us/lifecycle/products/sql-server-2014)).
   - `telnet.py:94-97` writes the IAC negotiation, the optional
     `telnet.banner`, then the hard-coded
     `User Access Verification\r\n\r\nUsername: `. That is Cisco IOS's
     login prompt, so the telnet lure always claims to be a Cisco
     device, and a configured banner can only sit in front of it, where
     a Cisco MOTD banner would. A Cisco box with no MOTD configured is
     in fact silent before that prompt, so the silence #141 noticed is
     not the tell: the tell is that the same address also says
     `OpenSSH ... Debian` and `Apache`.
   - `ssh.version` is free text, but the key-exchange, cipher and
     host-key lists come from Twisted conch, not OpenSSH; a HASSH-style
     fingerprint of the algorithm list will not match the OpenSSH
     version claimed. Not fixable by config; a #174 catalogue item.
3. **The http skin is the persona.** `nasLogin` is a Synology DSM login
   page (going, #178), so whatever `http.banner` says, port 80 already
   says "NAS". The banner and the page have to agree.

The product does not tie a lure's identity to anything today: `lane` is
free text ("a lane says where a node sits, a kind says what it is",
ADR-0009), `kind` is `canary`/`scanner`, and the one `opencanary.conf`
is baked into the image. The dashboard's sample scenes use lanes named
`lan`, `srv`, `iot`, `guest`, but nothing in the product reads them.

Since #175 closed into #178 (birdcage forks OpenCanary; the fork is
called **Shrike**, and "Shrike" below means that fork), the four
code-level tells above are fixable by us; this page therefore says what
is done now by configuration and what Shrike takes on.

## Research basis

Primary sources only, read 2026-11-25. No host was connected to or
scanned; every "what a scanner sees" block below is **modelled from the
sources**, not captured.

| Fact | Source |
|---|---|
| Debian 13 (trixie) openssh `1:10.0p1-7+deb13u4`; nginx `1.26.3-3+deb13u10`; proftpd-dfsg `1.3.8.c+dfsg-4+deb13u5`; apache2 `2.4.71-1~deb13u1`; base-files `13.8+deb13u8` | [sources.debian.org API](https://sources.debian.org/api/src/openssh/) and the same for each package |
| Debian's SSH banner suffix is `$(DEB_VENDOR)-<Debian revision>` | [openssh debian/rules](https://sources.debian.org/src/openssh/1:9.2p1-2+deb12u7/debian/rules/): `SSH_EXTRAVERSION := $(DEB_VENDOR)-$(shell echo '$(DEB_VERSION)' \| sed -e 's/.*-//')` |
| Debian/Ubuntu Apache sends `ServerTokens OS`, so `Apache/2.4.x (Debian)` or `(Ubuntu)` | [apache2 security.conf](https://sources.debian.org/src/apache2/2.4.68-1~deb12u1/debian/config-dir/conf-available/security.conf/) |
| Debian's telnet pre-login text (`/etc/issue.net`) is `Debian GNU/Linux 13` | [base-files etc/issue.net](https://sources.debian.org/src/base-files/13.8+deb13u8/etc/issue.net/) (`#OSNAME#` is filled at build) |
| OpenMediaVault 8 "Synchrony" is current stable, on Debian 13 | [OMV releases](https://docs.openmediavault.org/en/stable/releases.html) |
| OMV's web UI is nginx with `server_tokens off;` (Server header is bare `nginx`) | [site-webgui.j2](https://raw.githubusercontent.com/openmediavault/openmediavault/master/deb/openmediavault/srv/salt/omv/deploy/nginx/files/site-webgui.j2) |
| OMV's FTP is ProFTPD with `ServerName <hostname>` and ServerIdent left at default | [mod_core.j2](https://raw.githubusercontent.com/openmediavault/openmediavault/master/deb/openmediavault-ftp/srv/salt/omv/deploy/proftpd/modules/files/mod_core.j2) |
| ProFTPD's default ServerIdent since 1.3.6rc3 is `ProFTPD Server (server name) [hostname]`, no version | [mod_core docs](https://raw.githubusercontent.com/proftpd/proftpd/master/doc/modules/mod_core.html) |
| nginx `server_tokens` default is `on` (version in Server header) | [ngx_http_core_module](https://nginx.org/en/docs/http/ngx_http_core_module.html) |
| Ubuntu 24.04 (noble) openssh `1:9.6p1-3ubuntu13.20`; apache2 `2.4.58-1ubuntu8.19`; mysql-8.0 `8.0.46-0ubuntu0.24.04.5`; vsftpd `3.0.5-0ubuntu3.1` (updates pocket) | [Launchpad API](https://api.launchpad.net/1.0/ubuntu/+archive/primary?ws.op=getPublishedSources&source_name=openssh&distro_series=https://api.launchpad.net/1.0/ubuntu/noble&status=Published&exact_match=true) and the same per package |
| vsftpd shows its built-in greeting unless `ftpd_banner` is set | [vsftpd.conf docs](https://security.appspot.com/vsftpd/vsftpd_conf.html); the `(vsFTPd <version>)` form is in the source (`defs.h`/`ftpserver.c`), to be read at build |
| Cisco IOS sends `SSH-2.0-Cisco-1.25` | [Cisco SSH configuration doc](https://www.cisco.com/c/en/us/support/docs/security-vpn/secure-shell-ssh/4145-ssh.html), debug output |
| OpenCanary 0.9.10 FTP greeting is `220 <ftp.banner>`; SYST answers `215 UNIX Type: L8` | Twisted `protocols/ftp.py` in the image (`WELCOME_MSG`, `NAME_SYS_TYPE`) |
| MySQL 5.5/5.6/5.7 end of support 2018/2021/2023; 8.0 to Apr 2026; 8.4 LTS to 2032 | [endoflife.date/mysql](https://endoflife.date/mysql) (secondary; mirrors Oracle's lifetime policy) |

Not reached today: proftpd.org itself (connection refused; the GitHub
mirror of its docs was used), TrueNAS SCALE's base-package versions
(its release notes list kernel, ZFS and Docker only). Nothing in
`internal/` or `cmd/` keys on a banner string (grep for the current
defaults finds nothing outside the conf), so banners can change
without touching ingest or the self-test.

## Directions

Three directions. All three share the **host-first rule**: a canary
presents one product, the product decides which modules are on, and
every banner comes from that product's current stable release. They
differ in who chooses the product.

### Direction A: one house persona, every canary is a NAS

Every canary is an OpenMediaVault 8 box on Debian 13. One conf, as
today, with these values; no product change beyond the conf and the OMV
login page #178 already owes.

| Service | On | Banner / what is sent | Modelled on |
|---|---|---|---|
| ssh 22 | yes | `SSH-2.0-OpenSSH_10.0p1 Debian-7+deb13u4` | Debian 13 openssh, suffix per debian/rules |
| http 80 | yes | `Server: nginx`; OMV login page skin (#178) | OMV 8 web UI, `server_tokens off` |
| ftp 21 | yes | `220 ProFTPD Server (<hostname>) [::ffff:192.0.2.10]` | OMV 8 FTP plugin: ProFTPD 1.3.8c, `ServerName <hostname>`, default ServerIdent |
| smb 445 | yes | real Samba (smb-lure, soon Pitohui #177) | OMV's own SMB is Samba |
| telnet 23 | **off** | -- | OMV has no telnetd; the module's prompt is Cisco's |
| mysql 3306 | off | -- | OMV ships no MySQL; validator allows only EOL versions |
| mssql 1433, rdp 3389, sip 5060, tftp 69, redis 6379 | off | -- | none exist on a NAS |

The ftp banner carries the canary's own address, so the conf is
rendered at enrol (the agent knows its address) rather than baked; the
exact bracketed form ProFTPD 1.3.8 prints when bound dual-stack is
confirmed by running the Debian package in a local container at build,
not assumed.

**Stays current:** one `modelled_on` record (distro, suite, package
versions, source URLs) beside the conf; a scheduled live-check
(`docs/live-checks` pattern) asks the sources.debian.org API for the
suite's current version of each package and fails when the pinned
version lags or the suite leaves stable. A banner is then bumped in a
one-line change. Real Debian boxes take security updates automatically,
so lagging more than one point release is itself the tell this guards.

**Cost:** lowest. Conf values, the enrol renderer filling hostname and
address, the live-check script. No schema, no CLI flag.

**A scanner sees** four ports, all consistent with an OMV NAS, on every
canary in the fleet. That uniformity is the weakness: two canaries on
one network are two identical NAS boxes, and an `srv`-lane canary looks
like a NAS. And the four highest-traffic lures (telnet, mysql, rdp,
mssql) are gone until Shrike.

### Direction B: a persona per canary, from a small vetted set (recommended)

`birdcage agent enrol --persona nas|server` (default `nas`). The
persona picks the module set and the banners; the enrol renderer emits
the conf for it; the canary's registered ports follow the persona, so
readiness and the self-test need no change beyond reading them. Two
personas now, two more when Shrike ships.

**`nas`** -- exactly Direction A's table.

**`server`** -- an Ubuntu 24.04 LTS application server:

| Service | On | Banner / what is sent | Modelled on |
|---|---|---|---|
| ssh 22 | yes | `SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13.20` | noble-updates openssh |
| http 80 | yes | `Server: Apache/2.4.58 (Ubuntu)`; skin: the stock "Apache2 Ubuntu Default Page" (`index.html` from the apache2 package; Shrike adds the skin) | noble-updates apache2, `ServerTokens OS` |
| ftp 21 | yes | `220 (vsFTPd 3.0.5)` | noble vsftpd 3.0.5, default greeting |
| mysql 3306 | **off until Shrike** | would be `8.0.46-0ubuntu0.24.04.5`; refused by the `^[3456]\.` validator | noble-updates mysql-8.0 |
| redis 6379 | yes | no banner exists; module answers protocol errors | common on such a host; fidelity of the replies is a #174 item |
| telnet, mssql, rdp, sip, tftp | off | -- | not on an Ubuntu server |

**Later personas (Shrike-era, not now):**

- `switch` -- a Cisco IOS device: telnet exactly as the module writes it
  today, `ssh.version` = `SSH-2.0-Cisco-1.25`, nothing else on. This
  is the only persona in which the current telnet module is honest.
- `windows` -- needs an MSSQL pre-login reply for a supported SQL
  Server (2019 or later) and an IIS page; OpenCanary offers neither.

**Stays current:** as A, one `modelled_on` record per persona, one
live-check covering both APIs (sources.debian.org and Launchpad).

**Cost:** A, plus a `persona` column on canaries (migration), the enrol
flag and its validation, per-persona conf rendering and port list, a
persona line on the canary page, and the Apache default-page skin
(Shrike or a one-file addition at image build). Roughly one feature
issue after the design is ratified; the OMV page is #178's regardless.

**A scanner sees** a NAS or a server, chosen to fit where the operator
put it; two canaries on one network can differ. Every banner names a
release still in support and the service set matches the product.

### Direction C: a per-lane default

As B, but the persona is a property of the lane: a `lane -> persona`
map in settings (lane is free text, so the operator fills the map),
default `nas`, and a per-canary override. Same tables as B.

**Cost:** B plus a settings surface for the map and a lane that now
carries meaning. Ties "where it sits" to "what it is", which ADR-0009
deliberately separated; an `iot` lane with no fitting persona (none
exists until `switch`) gets the default anyway, so the map buys little
over `--persona` at enrol.

**A scanner sees** the same as B.

## Recommendation

**B.** The host-first rule makes a single service-version scan
return a believable product, which is the whole of what #141 and #174
can achieve by configuration; B gets that for the two hosts the owner's
own examples name (`office-nas`, `fs-lon-04` in `docs/configuration.md`)
without making every canary identical, and it costs one enrol flag and a
column over A. C adds a settings surface for a distinction the product
chose not to draw.

### What follows for telnet, given #175's outcome

The module's prompt is Cisco's and no setting changes it. With the fork
decided (#178), Shrike makes the pre-login sequence part of the persona:
for `nas` and `server`, `Debian GNU/Linux 13\r\n` (or `Ubuntu 24.04.x
LTS`) then `<hostname> login: `, which is what Debian's telnetd and
`login(1)` print from `/etc/issue.net`; for `switch`, the Cisco text as
is. Until that ships, telnet is off in both personas, because a NAS
whose port 23 answers as a Cisco switch is the kind of contradiction
#174 exists to remove. The same Shrike change loosens the MySQL
validator (one regex) so `server` can claim 8.0.46, and the two go in
the same rework item on #178.

### What is explicitly not decided here

Whether the OMV page carries OMV's name and logo (#178 decided TrueNAS's
may; OMV is GPLv3 like TrueNAS, so the same reasoning applies, but it is
the owner's call there, not here). Samba's version string under
`server`: Pitohui runs Alpine's Samba 4.23 whatever the persona; SMB2
does not advertise the version, so it is not a scan-visible tell, and
it is noted for #174 only.

## Questions for the owner

1. **Which direction?**
   a. A, one house persona (NAS everywhere).
   b. B, persona per canary, `nas` default. *(recommended)*
   c. C, persona per lane.

2. **The NAS persona is modelled on:**
   a. OpenMediaVault 8 on Debian 13: every banner is a Debian package
      version with a public source, and OMV's own nginx and ProFTPD
      settings are readable in its repo. *(recommended)*
   b. TrueNAS SCALE 25.x: also Debian-based, but iX does not publish
      its component versions beyond kernel, ZFS and Docker, so the ssh,
      http and ftp banners could not be sourced today and would be
      guesses.

3. **Lures that can only lie with an end-of-life version (telnet as a
   Cisco prompt on a NAS, mysql 5.x, mssql 2014):**
   a. Off until Shrike can tell the truth; fewer lures for a release or
      two. *(recommended; a recognised honeypot catches nothing)*
   b. On now, accepting the tell, because the scanners that hit telnet
      and mysql most are automated and do not check coherence.

4. **Banner currency:** a scheduled live-check against the Debian and
   Ubuntu package APIs that fails when a pinned version lags the suite.
   a. Add it, monthly, as proposed. *(recommended)*
   b. Check by hand at each release and record the date in the
      `modelled_on` file.

## Owner verdicts

Owner, 2026-11-25, each the recommendation:

- **88b** -- Direction B: a persona per canary, chosen at enrol, `nas`
  the default.
- **89a** -- The NAS persona is modelled on OpenMediaVault 8 on Debian 13.
- **90a** -- Lures that can only lie with an end-of-life version or a
  contradictory prompt (telnet, mysql, mssql) are off until Shrike can
  make them honest.
- **91a** -- Banner currency is a monthly scheduled live-check against
  the Debian and Ubuntu package APIs.

Recorded in ADR-0019.
