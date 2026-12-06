#!/usr/bin/env bash
# Exercises scripts/e2e/fixture-pull.sh with a fake `docker` first on PATH (no
# daemon): proves login and pull run with DOCKER_AUTH_CONFIG unset and with a
# throwaway DOCKER_CONFIG of their own, removed afterwards (#274).
# FIXTURE_PULL_SCRIPT overrides the script under test.
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPT="${FIXTURE_PULL_SCRIPT:-$HERE/fixture-pull.sh}"
TOKEN="fake-token-value"
REF="registry.example.test/fixtures/poisoner@sha256:0000000000000000000000000000000000000000000000000000000000000000"

fail=0
check() { # check <actual> <expected> <label>
  if [ "$1" = "$2" ]; then
    echo "ok - $3"
  else
    echo "FAIL - $3: expected [$2] got [$1]"
    fail=1
  fi
}

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
fakebin="$work/bin"
mkdir -p "$fakebin" "$work/callers-config"
log="$work/docker.log"
cat > "$fakebin/docker" <<SCRIPT
#!/usr/bin/env bash
sub="\$1"
if [ "\${DOCKER_AUTH_CONFIG+set}" = set ]; then auth=set; else auth=unset; fi
if [ -n "\${DOCKER_CONFIG:-}" ] && [ -d "\$DOCKER_CONFIG" ]; then there=yes; else there=no; fi
echo "\$sub auth=\$auth config=\${DOCKER_CONFIG:-} exists=\$there" >> "$log"
[ "\$sub" = login ] && cat > /dev/null
[ "\$sub" = pull ] && [ -n "\${FAKE_PULL_FAIL:-}" ] && exit 1
exit 0
SCRIPT
chmod +x "$fakebin/docker"

run() { # run <out-file>; leaves the exit code in $rc
  : > "$log"
  env PATH="$fakebin:$PATH" DOCKER_AUTH_CONFIG='{"auths":{"registry.example.test":{"auth":"RUNNER-AUTH-PLACEHOLDER"}}}' \
    DOCKER_CONFIG="$work/callers-config" FIXTURE_REG_USER=fixture-user FIXTURE_REG_TOKEN="$TOKEN" \
    bash "$SCRIPT" fixture:tag "$REF" > "$1" 2>&1
  rc=$?
}
field() { # field <docker subcommand> <key>
  grep "^$1 " "$log" | head -1 | tr ' ' '\n' | sed -n "s/^$2=//p"
}

echo "== success: login and pull use their own docker config =="
run "$work/ok.out"
check "$rc" "0" "script exits 0"
check "$(field login auth)" "unset" "login runs with DOCKER_AUTH_CONFIG unset"
check "$(field pull auth)" "unset" "pull runs with DOCKER_AUTH_CONFIG unset"
lc="$(field login config)"; pc="$(field pull config)"
check "$([ -n "$lc" ] && [ "$lc" != "$work/callers-config" ] && echo yes || echo no)" "yes" "login DOCKER_CONFIG is not the caller's"
check "$pc" "$lc" "login and pull share one DOCKER_CONFIG"
check "$(field login exists)" "yes" "the config dir exists during login"
check "$([ -n "$lc" ] && [ ! -e "$lc" ] && echo gone || echo present)" "gone" "the config dir is removed after success"

echo "== failed pull: dir removed, message names the credential, no token =="
FAKE_PULL_FAIL=1 run "$work/bad.out"
check "$([ "$rc" -ne 0 ] && echo nonzero || echo zero)" "nonzero" "script fails when the pull fails"
check "$(field pull auth)" "unset" "failing pull ran with DOCKER_AUTH_CONFIG unset"
fc="$(field pull config)"
check "$([ -n "$fc" ] && [ "$fc" != "$work/callers-config" ] && echo yes || echo no)" "yes" "failing pull used its own DOCKER_CONFIG"
check "$([ -n "$fc" ] && [ ! -e "$fc" ] && echo gone || echo present)" "gone" "the config dir is removed after a failed pull"
check "$(grep -Eqi 'FIXTURE_REG_USER|fixture deploy token' "$work/bad.out" && echo named || echo silent)" "named" "failure message names the credential used"
check "$(grep -q "$TOKEN" "$work/bad.out" && echo leaked || echo clean)" "clean" "failure message does not contain the token"

exit "$fail"
