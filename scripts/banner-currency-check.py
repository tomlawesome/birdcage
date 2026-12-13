#!/usr/bin/env python3
"""Monthly banner currency check (#141 slice 5, ADR-0019 decision 4).

Every persona file under --personas (base.json skipped) says which distro
package each banner was modelled on: modelled_on = {distro, suite, banners:
{conf key: {package, version, url}}}. This asks the distro for the suite's
current version of each package and fails listing every banner whose pinned
version is not that one, or whose suite is not in --suites. It also fails a
banner the lure actually sends (conf[<key>]) that disagrees with its record
(#258): a banner with any digit must contain the record's upstream version
(repack suffix such as +dfsg dropped), and a "Debian-<rev>" or "Ubuntu-<rev>"
in it must be the record's Debian revision. So bumping the record alone does
not silence the job while the lure keeps a stale banner.

  Debian current = highest version listed under <suite> or <suite>-security
                   (sources.debian.org /api/src/<pkg>/).
  Ubuntu current = highest Published entry of the Updates (or Security)
                   pocket, else Release (Launchpad getPublishedSources).

--fixtures DIR replaces the network (offline tests):
  DIR/debian/<pkg>.json, DIR/launchpad/<suite>/<pkg>.json.

Each API answer is read up to --max-body-bytes (default 1 MiB); a larger one
is a failed lookup ("too large"), so a hostile or broken answer cannot make
the job read without bound.

Exit 0 all current, 1 any banner lags / unsupported suite / unknown package,
2 unreadable input. Every failure line names the package.
"""
import argparse
import json
import re
import sys
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

TIMEOUT = 20  # seconds, per call
DEFAULT_MAX_BODY = 1024 * 1024  # bytes read from one API answer
DEBIAN_URL = "https://sources.debian.org/api/src/{pkg}/"
LAUNCHPAD_URL = (
    "https://api.launchpad.net/devel/ubuntu/+archive/primary"
    "?ws.op=getPublishedSources&source_name={pkg}&exact_match=true"
    "&distro_series=https%3A//api.launchpad.net/devel/ubuntu/{suite}"
    "&status=Published"
)


class InputError(Exception):
    pass


class LookupFailed(Exception):
    pass


# --- dpkg version ordering -------------------------------------------------

def _order(c):
    if c == "~":
        return -1
    if c.isalpha():
        return ord(c)
    return ord(c) + 256


def _cmp_part(a, b):
    while a or b:
        na = re.match(r"[^0-9]*", a).group()
        nb = re.match(r"[^0-9]*", b).group()
        a, b = a[len(na):], b[len(nb):]
        for i in range(max(len(na), len(nb))):
            ca = _order(na[i]) if i < len(na) else 0
            cb = _order(nb[i]) if i < len(nb) else 0
            if ca != cb:
                return -1 if ca < cb else 1
        da = re.match(r"[0-9]*", a).group()
        db = re.match(r"[0-9]*", b).group()
        a, b = a[len(da):], b[len(db):]
        ia, ib = int(da or 0), int(db or 0)
        if ia != ib:
            return -1 if ia < ib else 1
    return 0


def _split(v):
    epoch = 0
    if ":" in v:
        e, v = v.split(":", 1)
        epoch = int(e) if e.isdigit() else 0
    rev = "0"
    if "-" in v:
        v, rev = v.rsplit("-", 1)
    return epoch, v, rev


def dpkg_cmp(a, b):
    ea, ua, ra = _split(a)
    eb, ub, rb = _split(b)
    if ea != eb:
        return -1 if ea < eb else 1
    return _cmp_part(ua, ub) or _cmp_part(ra, rb)


def highest(versions):
    best = None
    for v in versions:
        if best is None or dpkg_cmp(v, best) > 0:
            best = v
    return best


# --- sources ---------------------------------------------------------------

def parse_capped(raw, limit, label):
    """JSON-decode raw bytes read with a limit+1 cap; over the cap is a failed lookup."""
    if len(raw) > limit:
        raise LookupFailed(f"{label}: answer too large (over {limit} bytes)")
    return json.loads(raw)


def fetch(url, label, limit):
    if not url.startswith("https://"):
        raise ValueError(f"{label}: refusing a non-https URL")
    # S310 is ruff's blanket warning on urllib with a variable URL; the scheme
    # is checked above and the hosts are the fixed ones in the suites file.
    req = urllib.request.Request(url, headers={"Accept": "application/json", "User-Agent": "birdcage-banner-currency-check"})  # noqa: S310  # https only, checked above
    try:
        # Fixed https URLs built above, not user input.
        with urllib.request.urlopen(req, timeout=TIMEOUT) as r:  # noqa: S310  # https only, fixed hosts
            return parse_capped(r.read(limit + 1), limit, label)
    except LookupFailed:
        raise
    except urllib.error.HTTPError as e:
        if e.code == 404:
            return None
        raise LookupFailed(f"{label}: HTTP {e.code} from {url}") from e
    except (urllib.error.URLError, OSError, ValueError) as e:
        raise LookupFailed(f"{label}: call to {url} failed: {e}") from e


def load_fixture(path, label, limit):
    if not path.is_file():
        return None
    try:
        with open(path, "rb") as f:
            return parse_capped(f.read(limit + 1), limit, label)
    except LookupFailed:
        raise
    except (OSError, ValueError) as e:
        raise InputError(f"{label}: fixture {path} unreadable: {e}") from e


def debian_current(pkg, suite, fixtures, limit):
    if fixtures:
        body = load_fixture(fixtures / "debian" / f"{pkg}.json", pkg, limit)
    else:
        body = fetch(DEBIAN_URL.format(pkg=urllib.parse.quote(pkg, safe="")), pkg, limit)
    if body is None:
        raise LookupFailed(f"{pkg}: not known to sources.debian.org")
    found = [
        v["version"] for v in body.get("versions", [])
        if suite in v.get("suites", []) or f"{suite}-security" in v.get("suites", [])
    ]
    if not found:
        raise LookupFailed(f"{pkg}: no version in Debian {suite} or {suite}-security")
    return highest(found)


def ubuntu_current(pkg, suite, fixtures, limit):
    if fixtures:
        body = load_fixture(fixtures / "launchpad" / suite / f"{pkg}.json", pkg, limit)
    else:
        body = fetch(LAUNCHPAD_URL.format(pkg=urllib.parse.quote(pkg, safe=""), suite=urllib.parse.quote(suite, safe="")), pkg, limit)
    if body is None:
        raise LookupFailed(f"{pkg}: not known to Launchpad for Ubuntu {suite}")
    entries = [
        e for e in body.get("entries", [])
        if e.get("status") == "Published" and e.get("source_package_name", pkg) == pkg
    ]
    for pockets in (("Updates", "Security"), ("Release",)):
        vs = [e["source_package_version"] for e in entries if e.get("pocket") in pockets]
        if vs:
            return highest(vs)
    raise LookupFailed(f"{pkg}: no Published entry in Ubuntu {suite}")


# --- main ------------------------------------------------------------------

def conf_mismatch(banner, pinned):
    """Why the conf banner disagrees with the record's version, or None."""
    v = pinned.split(":", 1)[1] if ":" in pinned else pinned
    upstream, _, rev = v.rpartition("-") if "-" in v else (v, "", "")
    base = re.split(r"[+~]", upstream)[0]
    if re.search(r"[0-9]", banner) and base not in banner:
        return f"does not name upstream {base}"
    m = re.search(r"(?:Debian|Ubuntu)-(\S+)", banner)
    if m and m.group(1) != rev:
        return f"carries revision {m.group(1)}, not {rev}"
    return None


def read_json(path, what):
    try:
        return json.loads(Path(path).read_text())
    except (OSError, ValueError) as e:
        raise InputError(f"{what} {path} unreadable: {e}") from e


def check(personas_dir, suites_file, fixtures, limit=DEFAULT_MAX_BODY):
    pdir = Path(personas_dir)
    if not pdir.is_dir():
        raise InputError(f"personas directory {pdir} not found")
    suites = read_json(suites_file, "suites file")
    files = sorted(p for p in pdir.glob("*.json") if p.name != "base.json")
    if not files:
        raise InputError(f"no persona files in {pdir}")
    failures, cache = [], {}
    for pf in files:
        persona = read_json(pf, "persona file")
        mo = persona.get("modelled_on") if isinstance(persona, dict) else None
        if not isinstance(mo, dict) or not isinstance(mo.get("banners"), dict):
            raise InputError(f"persona file {pf} has no modelled_on.banners")
        distro, suite = mo.get("distro"), mo.get("suite")
        name = pf.stem
        supported = suites.get(distro)
        if supported is None:
            failures.append(f"{name}: distro {distro!r} unknown; every package is unchecked")
            continue
        if suite not in supported:
            pkgs = ", ".join(sorted({b.get("package", "?") for b in mo["banners"].values()}))
            failures.append(f"{name}: {distro} suite {suite!r} is not a supported suite {supported}; packages: {pkgs}")
            continue
        conf = persona.get("conf") if isinstance(persona.get("conf"), dict) else {}
        for key, b in sorted(mo["banners"].items()):
            pkg, pinned = b.get("package"), b.get("version")
            banner = conf.get(key)
            if isinstance(banner, str) and isinstance(pinned, str):
                why = conf_mismatch(banner, pinned)
                if why:
                    failures.append(f"{name} {key}: conf banner {banner!r} {why}; the {pkg} record says {pinned}")
            ck = (distro, suite, pkg)
            if ck not in cache:
                try:
                    fn = debian_current if distro == "debian" else ubuntu_current
                    cache[ck] = (fn(pkg, suite, fixtures, limit), None)
                except LookupFailed as e:
                    cache[ck] = (None, str(e))
            cur, err = cache[ck]
            if err:
                failures.append(f"{name} {key}: {err}")
            elif cur != pinned:
                failures.append(f"{name} {key}: {pkg} pinned {pinned}, {distro} {suite} is at {cur}")
    return failures


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--personas", required=True)
    ap.add_argument("--suites", required=True)
    ap.add_argument("--fixtures")
    ap.add_argument("--max-body-bytes", type=int, default=DEFAULT_MAX_BODY,
                    help="most bytes read from one API answer (default 1 MiB)")
    a = ap.parse_args(argv)
    try:
        failures = check(a.personas, a.suites, Path(a.fixtures) if a.fixtures else None, a.max_body_bytes)
    except InputError as e:
        print(f"banner-currency-check: {e}", file=sys.stderr)
        return 2
    if failures:
        print("banner-currency-check: banners out of date:")
        for f in failures:
            print(f"  {f}")
        return 1
    print("banner-currency-check: every banner is at its suite's current version")
    return 0


if __name__ == "__main__":
    sys.exit(main())
