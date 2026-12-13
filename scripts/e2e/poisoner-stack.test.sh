#!/usr/bin/env bash
# Exercises scripts/e2e/poisoner-stack.sh itself, the same way
# smb-stack.test.sh exercises scripts/e2e/smb-stack.sh: not the poisoner
# journey's assertions, but the harness underneath it -- a `down` that
# assumes something is up, a run killed half way, and a real `up` actually
# producing a listening fixture and a canary whose detector is running.
#
# poisoner-stack.sh needs a real stack.sh stack underneath it (it enrols
# its canary against a real birdcage), so this brings one up first, under
# its own E2E_PREFIX so it never touches a stack somebody has up, and
# every leftover assertion is scoped to that same prefix.
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
STACK="$HERE/stack.sh"
POISONER_STACK="$HERE/poisoner-stack.sh"
export E2E_PREFIX="birdcage-e2e-poisonerselftest"
fail=0
check() { # check <actual> <expected> <label>
  if [ "$1" = "$2" ]; then
    echo "ok - $3"
  else
    echo "FAIL - $3: expected [$2] got [$1]"
    fail=1
  fi
}

# ---- #187 (owner decision 103a): synthetic vs live mode, no real docker needed ----
# E2E_POISONER_MODE chooses the answerer: `live` (the default, real Responder
# from the pinned fixture image, unchanged) or `synthetic` (the helper image's
# `attack.py answer`, as live-check.sh runs it). Synthetic pulls no fixture,
# needs no E2E_POISONER_FIXTURE_IMAGE or deploy token, and never calls
# fixture-pull.sh; any other value is refused (exit 2) before docker is touched.
# These cases run a docker stub that records its argv, so they pass on a host
# with no daemon.
tmpm="$(mktemp -d)"; mkdir -p "$tmpm/bin"
cat > "$tmpm/bin/docker" <<'STUB'
#!/bin/sh
echo "docker $*" >> "$STUB_LOG"
exit 0
STUB
chmod +x "$tmpm/bin/docker"
mrun() { # mrun <mode-or-unset> <cmd> [VAR=val...]
  local mode="$1" cmd="$2"; shift 2
  : > "$tmpm/log"
  env -i PATH="$tmpm/bin:/usr/bin:/bin" HOME="$tmpm" STUB_LOG="$tmpm/log" E2E_PREFIX=birdcage-e2e-modetest \
    E2E_STACK=x E2E_NET=x E2E_BIRDCAGE=x E2E_CANARY=x E2E_HOLDER=x E2E_OPENCANARY_IMAGE_REF=x ${mode:+E2E_POISONER_MODE="$mode"} "$@" \
    timeout 60 bash "$POISONER_STACK" "$cmd" >"$tmpm/out" 2>"$tmpm/err"
}
mrun bogus up; rc=$?
check "$rc" "2" "an unknown E2E_POISONER_MODE is refused with exit 2"
check "$(wc -l < "$tmpm/log" | tr -d ' ')" "0" "...before any docker call"
mrun synthetic up; rc=$?
if grep -qi "E2E_POISONER_FIXTURE_IMAGE" "$tmpm/err"; then
  echo "FAIL - synthetic mode asked for E2E_POISONER_FIXTURE_IMAGE: $(head -c 200 "$tmpm/err")"; fail=1
else echo "ok - synthetic mode does not ask for a fixture image"; fi
check "$(grep -c '^docker' "$tmpm/log" | sed 's/^[1-9][0-9]*$/some/')" "some" "synthetic mode gets past its checks and reaches docker (no fixture image needed)"
if grep -qE '^docker (pull|login|image inspect)' "$tmpm/log"; then
  echo "FAIL - synthetic mode pulled or logged in for a fixture: $(grep -E '^docker (pull|login|image inspect)' "$tmpm/log" | head -3 | tr '\n' ';')"; fail=1
else echo "ok - synthetic mode pulls no fixture and logs in nowhere"; fi
mrun "" up; rc=$?
if grep -qi "E2E_POISONER_FIXTURE_IMAGE" "$tmpm/err"; then echo "ok - live mode (the default) still needs the fixture image"
else echo "FAIL - live mode no longer insists on E2E_POISONER_FIXTURE_IMAGE: $(head -c 200 "$tmpm/err")"; fail=1; fi
mrun live up; rc=$?
if grep -qi "E2E_POISONER_FIXTURE_IMAGE" "$tmpm/err"; then echo "ok - E2E_POISONER_MODE=live still needs the fixture image"
else echo "FAIL - explicit live mode does not insist on E2E_POISONER_FIXTURE_IMAGE"; fail=1; fi
if grep -q 'attack\.py answer' "$POISONER_STACK" && grep -q 'E2E_POISONER_MODE' "$POISONER_STACK"; then
  echo "ok - poisoner-stack.sh starts the helper's attack.py answer in synthetic mode"
else echo "FAIL - poisoner-stack.sh has no E2E_POISONER_MODE switch or no 'attack.py answer'"; fail=1; fi
rm -rf "$tmpm"

# The fixture image comes from the private fixtures project, pulled by
# digest (docs/testing.md, "Attack-tool fixtures"); the harness never builds it.
: "${E2E_POISONER_FIXTURE_IMAGE:?set E2E_POISONER_FIXTURE_IMAGE to the poisoner-fixture image from the fixtures project}"

# leftovers, scoped to poisoner-stack.sh's own names
# (E2E_PREFIX-poisoner*) so this never
# reports stack.sh's own -birdcage/-canary/-net objects as something
# poisoner-stack.sh failed to clean up -- those are stack.sh's to clean,
# and its own self-test already covers that.
leftovers() {
  {
    docker ps -a --format '{{.Names}}'
    docker volume ls --format '{{.Name}}'
    docker images --format '{{.Repository}}'
  } 2>/dev/null | grep -E "^$E2E_PREFIX-poisoner" | sort -u
}

check_clean() { # check_clean <label>
  local left
  left="$(leftovers)"
  if [ -z "$left" ]; then
    echo "ok - $1"
  else
    echo "FAIL - $1: left behind:"
    echo "$left" | sed 's/^/    /'
    fail=1
  fi
}

cleanup() {
  "$POISONER_STACK" down >/dev/null 2>&1 || true
  "$STACK" down >/dev/null 2>&1 || true
}
trap cleanup EXIT

echo "== down is safe when nothing is up =="
"$POISONER_STACK" down >/dev/null 2>&1
check "$?" "0" "down exits 0 with nothing up"
check_clean "down with nothing up leaves nothing behind"

echo "== up refuses without a running stack.sh stack =="
( "$POISONER_STACK" up >/dev/null 2>&1 )
check "$?" "1" "up exits 1 without E2E_STACK/E2E_NET/E2E_BIRDCAGE/E2E_CANARY set"

echo "== down cleans up after a run killed half way =="
# Roughly what an interrupted `up` leaves: one volume created, the
# containers never started. (The fixture image is pulled, never built,
# so it is not a leftover -- docs/testing.md, "Attack-tool fixtures".)
docker volume create "$E2E_PREFIX-poisoner-log" >/dev/null
[ -n "$(leftovers)" ] && echo "ok - the partial run really did leave objects behind" \
  || { echo "FAIL - the partial-run fixture created nothing"; fail=1; }
"$POISONER_STACK" down >/dev/null 2>&1
check "$?" "0" "down exits 0 after a partial up"
check_clean "down after a partial up leaves nothing behind"

echo "== a real up produces a listening fixture and a canary with the detector on =="
stack_env="$("$STACK" up 2>/dev/null)"
check "$?" "0" "stack.sh up succeeds"
eval "$stack_env"

poisoner_env="$("$POISONER_STACK" up 2>/dev/null)"
check "$?" "0" "poisoner-stack.sh up succeeds"
case "$poisoner_env" in
  *POISONER_CANARY_ID=*) echo "ok - up prints a canary id" ;;
  *) echo "FAIL - up did not print POISONER_CANARY_ID"; fail=1 ;;
esac
# The deploy token and the bait names are both things `up` handles and
# neither may appear in what it prints: a token is a credential, and a
# bait name is the one value this whole feature keeps out of anything an
# attacker might read.
case "$poisoner_env" in
  *MOCKINGBIRD_DEPLOY_TOKEN*|*TOKEN=*) echo "FAIL - up printed something token-shaped"; fail=1 ;;
  *) echo "ok - up prints no credential" ;;
esac
case "$poisoner_env" in
  *MOCKINGBIRD_POISONER_NAMES*|*e2e-oldfs*) echo "FAIL - up printed a bait name"; fail=1 ;;
  *) echo "ok - up prints no bait name" ;;
esac
eval "$poisoner_env"

# the fixture listening, not just a container that stayed running -- the
# same distinction smb-stack.test.sh's smbclient check draws.
docker logs "$POISONER_FIXTURE" 2>&1 | grep "Listening for events..." >/dev/null
check "$?" "0" "the fixture reports itself listening"

# And the canary's own detector is running, which is what makes the
# journey's first step meaningful rather than a wait on nothing.
docker logs "$POISONER_CANARY" 2>&1 | grep "poisoner detection active" >/dev/null
check "$?" "0" "the canary reports its poisoner detector active"

docker exec "$E2E_BIRDCAGE" /birdcage canary enrol --status 2>/dev/null | grep "canary=$POISONER_CANARY_ID" >/dev/null
check "$?" "0" "the canary is provisioned and known to birdcage"

"$POISONER_STACK" down >/dev/null 2>&1
check "$?" "0" "poisoner-stack.sh down succeeds"
check_clean "down after up leaves nothing behind"

"$STACK" down >/dev/null 2>&1

echo "== an unknown subcommand is a usage error =="
E2E_STACK=x E2E_NET=x E2E_BIRDCAGE=x E2E_CANARY=x "$POISONER_STACK" wibble >/dev/null 2>&1
check "$?" "2" "unknown subcommand exits 2"

exit "$fail"
