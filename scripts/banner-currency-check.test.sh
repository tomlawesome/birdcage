#!/usr/bin/env bash
# Tests for banner-currency-check.py (#141 slice 5, ADR-0019 decision 4),
# written from the specification before the script exists. Fully offline.
#
# Interface under test:
#   banner-currency-check.py --personas DIR --suites FILE --fixtures DIR
#     DIR/*.json   persona files (base.json is not a persona, skipped); each
#                  has modelled_on = {distro, suite, checked, banners:
#                  {conf key: {package, version, url}}}; also ports, conf.
#     --suites     JSON {"debian": [supported suites], "ubuntu": [...]}
#     --fixtures   canned API responses used instead of the network:
#                    DIR/debian/<pkg>.json            sources.debian.org /api/src/<pkg>/
#                    DIR/launchpad/<suite>/<pkg>.json Launchpad getPublishedSources
#                  Without --fixtures the script queries the two live APIs.
#   Debian current version = the highest version listed under the suite or
#   <suite>-security; Ubuntu = the Published Updates-pocket entry.
#   Exit 0 all current, 1 any banner lags / suite unsupported or unknown /
#   package not found, 2 input unreadable. Every failure line names the package.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
tool="$here/banner-currency-check.py"
fx="$here/banner-currency-fixtures"
pass=0; fail=0

if [ ! -f "$tool" ]; then
  echo "FAIL banner-currency-check.py exists"; echo "banner-currency-check.test.sh: 0 passed, 1 failed"; exit 1
fi

run() { # want-exit name must-contain|- personas-subdir
  local want="$1" name="$2" needle="$3" sub="$4" got=0 out
  out="$(python3 "$tool" --personas "$fx/$sub" --suites "$fx/suites.json" --fixtures "$fx/api" 2>&1)" || got=$?
  if [ "$got" != "$want" ]; then
    echo "FAIL $name: exit $got, want $want"; echo "$out" | sed 's/^/       /'
    fail=$((fail + 1)); return
  fi
  if [ "$needle" != "-" ] && ! grep -qF -- "$needle" <<<"$out"; then
    echo "FAIL $name: output lacks '$needle'"; echo "$out" | sed 's/^/       /'
    fail=$((fail + 1)); return
  fi
  echo "ok   $name"; pass=$((pass + 1))
}

run 0 "every pinned version equal to the suite's current passes" - personas-ok
run 1 "a Debian version behind the security pocket fails naming openssh" openssh personas-lagging
run 1 "an Ubuntu version behind Updates fails naming apache2" apache2 personas-lagging
run 1 "only the lagging banners are listed, not current ones" - personas-lagging
run 1 "a suite the API has never heard of fails" sarge personas-unknown-suite
run 1 "a suite no longer supported fails" bookworm personas-eol
run 1 "a package the API does not know fails naming it" nosuchpkg personas-bad-package

# The lagging run must not list a package that is current.
out="$(python3 "$tool" --personas "$fx/personas-lagging" --suites "$fx/suites.json" --fixtures "$fx/api" 2>&1 || true)"
if grep -qF vsftpd <<<"$out" || grep -qF proftpd <<<"$out"; then
  echo "FAIL current packages are not reported"; echo "$out" | sed 's/^/       /'; fail=$((fail + 1))
else
  echo "ok   current packages are not reported"; pass=$((pass + 1))
fi

# Unreadable input is exit 2, not a pass.
run 2 "a missing personas directory is an input error" - does-not-exist

# No network: the fixture run must not need it. Break proxies and DNS-ish env.
got=0
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 http_proxy=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 \
  python3 "$tool" --personas "$fx/personas-ok" --suites "$fx/suites.json" --fixtures "$fx/api" >/dev/null 2>&1 || got=$?
if [ "$got" = 0 ]; then echo "ok   fixture run needs no network"; pass=$((pass + 1))
else echo "FAIL fixture run needs no network: exit $got"; fail=$((fail + 1)); fi

echo "banner-currency-check.test.sh: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
