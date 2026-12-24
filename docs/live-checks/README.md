# Live checks

Dated records of live end-to-end runs (`YYYY-MM-DD.md`), and the checks that
ask the outside world something on a schedule.

## The poisoner step (#187)

`scripts/e2e/live-check.sh` answers the canary's bait queries with a synthetic
answerer (`scripts/e2e/live-check/attack.py answer`), not Responder: its own
container on the internal network (`--memory 128m --cpus 0.5 --cap-drop ALL`),
UDP 5355 and 137 only, answering the bait name `wpad` with its own address and
serving nothing. The step passes when a poisoner alert arrives within the
900 s watch whose `source_ip` is that address. Responder never runs
in this repository's pipelines (docs/testing.md, "Attack-tool fixtures").

## Banner currency (monthly, #141)

`scripts/banner-currency-check.py` reads every persona under
`build/opencanary/personas/` (not `base.json`) and, for each banner in
`modelled_on.banners`, asks sources.debian.org (highest version in the suite
or its `-security`) or Launchpad (Published, Updates/Security pocket) for the
package's current version. It fails, naming each banner and package, when the
pinned version is not the current one, the suite is not in
`scripts/banner-currency-suites.json`, or the package is unknown. Exit 2
means an input or a persona file could not be read.

It runs only from a pipeline schedule whose description is exactly
`banner-currency` (job `audit:banner-currency`, set up by the owner, monthly
on `dev`). A red run opens nothing; read the job log.

Known limit: sources.debian.org does not list `trixie-security`, so a
security-only upload that has not yet reached a point release is not seen
(the check can pass while Debian's security archive is one revision ahead);
the next point release shows it. Each API answer is read up to
`--max-body-bytes` (default 1 MiB); a larger one fails the lookup naming the
package.

On failure: for each listed banner, bump the banner string in the persona's
`conf` to the new version, update its `modelled_on` record (`version`, `url`,
`checked`), and cite the new version in the commit. If a suite is no longer
supported, move the persona to the current stable or LTS suite and update
`scripts/banner-currency-suites.json`. Offline test:
`scripts/banner-currency-check.test.sh` (runs in `lint:ci`).
