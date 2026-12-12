#!/usr/bin/env bash
# Tests for scripts/e2e/pw-run.sh (#258 PF4-F2, ruling fr1), written from the
# ruling before the script exists. It runs a Playwright .cjs in the pinned
# Playwright image on the compose network WITHOUT bind-mounting runner paths
# (they do not exist on a remote dind daemon): docker create, docker cp of a
# staged /shot tree, docker start -a, then remove the container.
#   pw-run.sh <container-name> <script.cjs> [args...]
#   env: E2E_NET, E2E_PW_IMAGE, E2E_PLAYWRIGHT (a node_modules dir; exit 2 if
#   it has no playwright).
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tool="$here/pw-run.sh"
persona="$here/persona.sh"
pass=0; fail=0
check() { # name ok(0/1) detail
  if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"; else fail=$((fail + 1)); echo "FAIL $1: $3"; fi
}
tf() { if "$@"; then echo 0; else echo 1; fi; }

work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT
mkdir -p "$work/bin" "$work/pw/playwright" "$work/pw/playwright-core" "$work/snap"
echo '{"name":"playwright"}' > "$work/pw/playwright/package.json"
echo '{"name":"playwright-core"}' > "$work/pw/playwright-core/package.json"
printf '// stub\n' > "$work/login.cjs"
cat > "$work/bin/docker" <<'STUB'
#!/usr/bin/env bash
printf 'docker' >> "$STUB_LOG"; printf ' %s' "$@" >> "$STUB_LOG"; printf '\n' >> "$STUB_LOG"
case "$1" in
  cp) # snapshot what is staged at the moment of the copy
      mkdir -p "$STUB_SNAP"; cp -RL "$2/." "$STUB_SNAP/" 2>/dev/null; exit 0 ;;
  start) exit "${STUB_START_RC:-0}" ;;
esac
exit 0
STUB
chmod +x "$work/bin/docker"

run() { # run [VAR=val...] -- args...
  local envs=()
  while [ "$1" != "--" ]; do envs+=("$1"); shift; done; shift
  : > "$work/log"; rm -rf "$work/snap"; mkdir -p "$work/snap"
  env -i PATH="$work/bin:/usr/bin:/bin" HOME="$work" STUB_LOG="$work/log" STUB_SNAP="$work/snap" \
    E2E_NET=e2e-net E2E_PW_IMAGE="pw.example.test/playwright@sha256:$(printf '%064d' 1)" "${envs[@]}" \
    timeout 30 bash "$tool" "$@" >"$work/out" 2>"$work/err"
}

if [ ! -f "$tool" ]; then
  check "scripts/e2e/pw-run.sh exists" 1 "missing"
else
  run E2E_PLAYWRIGHT="$work/pw" -- cname "$work/login.cjs" http://192.0.2.5 user1 'pw 1'; rc=$?
  check "a normal run exits 0" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 200 "$work/err")"
  check "no docker call carries -v or --volume" "$(tf bash -c '! grep -qE "^docker .* (-v|--volume)( |=)" "$1"' _ "$work/log")" "calls: $(tr '\n' ';' < "$work/log")"
  check "docker create names the container, the network, root and NODE_PATH, and runs node /shot/<script> <args>" \
    "$(tf bash -c 'l="$(grep "^docker create " "$1")"; [[ "$l" == *"--name cname"* && "$l" == *"--network e2e-net"* && "$l" == *"--user root"* && "$l" == *"-e NODE_PATH=/shot/node_modules"* && "$l" == *"@sha256:"* && "$l" == *"node /shot/login.cjs http://192.0.2.5 user1 pw 1" ]]' _ "$work/log")" "calls: $(tr '\n' ';' < "$work/log")"
  check "docker cp copies the stage to cname:/shot" "$(tf bash -c 'grep -qE "^docker cp .+ cname:/shot$" "$1"' _ "$work/log")" "calls: $(tr '\n' ';' < "$work/log")"
  check "the staged tree holds node_modules/playwright, playwright-core and the .cjs" \
    "$(tf bash -c '[ -f "$1/node_modules/playwright/package.json" ] && [ -f "$1/node_modules/playwright-core/package.json" ] && [ -f "$1/login.cjs" ]' _ "$work/snap")" "snapshot: $(cd "$work/snap" && find . -type f | tr '\n' ' ')"
  check "create, cp, start -a run in that order, and the container is removed with rm --force" \
    "$(tf bash -c 'a="$(grep -n "^docker create" "$1" | head -1 | cut -d: -f1)"; b="$(grep -n "^docker cp" "$1" | head -1 | cut -d: -f1)"; c="$(grep -n "^docker start -a cname" "$1" | head -1 | cut -d: -f1)"; d="$(grep -n "^docker rm --force cname" "$1" | head -1 | cut -d: -f1)"; [ -n "$a" ] && [ -n "$b" ] && [ -n "$c" ] && [ -n "$d" ] && [ "$a" -lt "$b" ] && [ "$b" -lt "$c" ] && [ "$c" -lt "$d" ]' _ "$work/log")" "calls: $(tr '\n' ';' < "$work/log")"

  run E2E_PLAYWRIGHT="$work/pw" STUB_START_RC=3 -- cname "$work/login.cjs"; rc=$?
  check "a container that exits 3 makes pw-run.sh exit non-zero" "$(tf [ $rc -ne 0 ])" "rc $rc"
  check "...and the container is still removed with rm --force" "$(tf grep -q '^docker rm --force cname' "$work/log")" "calls: $(tr '\n' ';' < "$work/log")"

  run E2E_PLAYWRIGHT="$work/nonexistent" -- cname "$work/login.cjs"; rc=$?
  check "a missing playwright dir exits 2" "$(tf [ $rc -eq 2 ])" "rc $rc"
  check "...naming playwright, with no docker call" "$(tf bash -c 'grep -qi playwright "$1" && [ ! -s "$2" ]' _ "$work/err" "$work/log")" "stderr: $(head -c 200 "$work/err"); calls: $(tr '\n' ';' < "$work/log")"
fi

check "persona.sh no longer bind-mounts \$PW_MODULES" "$(tf bash -c '! grep -qF -- "-v \"\$PW_MODULES" "$1"' _ "$persona")" "persona.sh still has -v \"\$PW_MODULES"
check "persona.sh calls pw-run.sh" "$(tf grep -q 'pw-run\.sh' "$persona")" "no pw-run.sh call"

echo "pw-run.test.sh: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
