#!/usr/bin/env bash
# Exercises scripts/e2e/smb-lure-stack.sh itself, the same way
# smb-stack.test.sh exercises its own harness: not the journey's
# assertions, but the harness underneath it -- a `down` that assumes
# something is up, a run killed half way, and a real `up` actually
# producing the shipped lure serving SMB on a canary's own address.
#
# It needs a real stack.sh stack underneath (it enrols a canary against a
# real birdcage), so it brings one up, under its own E2E_PREFIX so it never
# touches a stack somebody has up.
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
STACK="$HERE/stack.sh"
LURE_STACK="$HERE/smb-lure-stack.sh"
export E2E_PREFIX="birdcage-e2e-lureselftest"

fail=0
check() { # check <actual> <expected> <label>
  if [ "$1" = "$2" ]; then
    echo "ok - $3"
  else
    echo "FAIL - $3: expected [$2] got [$1]"
    fail=1
  fi
}

# leftovers, scoped to this harness's own names (E2E_PREFIX-lure*,
# E2E_PREFIX-holder* and E2E_PREFIX-smbclient*) so it never reports
# stack.sh's own objects as something this file failed to clean up.
leftovers() {
  {
    docker ps -a --format '{{.Names}}'
    docker volume ls --format '{{.Name}}'
    docker images --format '{{.Repository}}'
  } 2>/dev/null | grep -E "^$E2E_PREFIX-(lure|holder-image|smbclient)" | sort -u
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
  "$LURE_STACK" down >/dev/null 2>&1 || true
  "$STACK" down >/dev/null 2>&1 || true
}
trap cleanup EXIT

echo "== down is safe when nothing is up =="
"$LURE_STACK" down >/dev/null 2>&1
check "$?" "0" "down exits 0 with nothing up"
check_clean "down with nothing up leaves nothing behind"

# No docker needed: this only evaluates the two scripts' own HOLDER=
# assignment lines. It used to be byte-identical to stack.sh's, so
# smb-lure-stack.sh's down()/up() force-removed and replaced the base
# stack's holder container instead of its own.
echo "== the lure's holder name does not collide with stack.sh's own base holder =="
lure_holder="$(eval "$(grep -E '^HOLDER=' "$LURE_STACK")"; echo "$HOLDER")"
base_holder="$(eval "$(grep -E '^HOLDER=' "$STACK")"; echo "$HOLDER")"
if [ "$lure_holder" != "$base_holder" ]; then
  echo "ok - smb-lure-stack.sh's HOLDER ($lure_holder) differs from stack.sh's ($base_holder)"
else
  echo "FAIL - smb-lure-stack.sh's HOLDER collides with stack.sh's own: $lure_holder"
  fail=1
fi

echo "== up refuses without E2E_PREFIX =="
( unset E2E_PREFIX; "$LURE_STACK" up >/dev/null 2>&1 )
check "$?" "2" "up exits 2 with E2E_PREFIX unset"

echo "== up refuses without a running stack.sh stack =="
( "$LURE_STACK" up >/dev/null 2>&1 )
check "$?" "1" "up exits 1 without E2E_STACK/E2E_NET/E2E_BIRDCAGE/E2E_CANARY set"

echo "== down cleans up after a run killed half way =="
docker volume create "$E2E_PREFIX-lure-audit" >/dev/null
printf 'FROM alpine:3.24\n' | docker build --quiet --tag "$E2E_PREFIX-lure-image" - >/dev/null
[ -n "$(leftovers)" ] && echo "ok - the partial run really did leave objects behind" \
  || { echo "FAIL - the partial-run fixture created nothing"; fail=1; }
"$LURE_STACK" down >/dev/null 2>&1
check "$?" "0" "down exits 0 after a partial up"
check_clean "down after a partial up leaves nothing behind"

echo "== a real up produces the shipped lure serving SMB on the canary's address =="
stack_env="$("$STACK" up 2>/dev/null)"
check "$?" "0" "stack.sh up succeeds"
eval "$stack_env"

lure_env="$("$LURE_STACK" up 2>/dev/null)"
check "$?" "0" "smb-lure-stack.sh up succeeds"
case "$lure_env" in
  *SMB_LURE_CANARY_ID=*) echo "ok - up prints a canary id" ;;
  *) echo "FAIL - up did not print SMB_LURE_CANARY_ID"; fail=1 ;;
esac
case "$lure_env" in
  *MOCKINGBIRD_DEPLOY_TOKEN*|*TOKEN=*) echo "FAIL - up printed something token-shaped"; fail=1 ;;
  *) echo "ok - up prints no credential" ;;
esac
eval "$lure_env"

# The share has to answer on the CANARY's address, not the lure's own:
# that is decision 3, amended by #126 so that address is now the
# holder's. Addressed by the holder's Docker name, not the canary's or
# the lure's: since #126 both of them join the holder's network namespace
# rather than owning one, and a joiner gets no Docker embedded-DNS entry
# of its own (verified directly against this Docker version). A harness
# that checked the lure container's own name would pass while the design
# was broken; checking the holder's is what proves the address is shared.
docker run --rm --network "$E2E_NET" "$SMB_LURE_CLIENT_IMAGE" -L "//$SMB_LURE_HOLDER" -N 2>/dev/null | grep "$SMB_LURE_SHARE" >/dev/null
check "$?" "0" "the lure answers a real smbclient -L on the canary's own (the holder's) address"

# Neither the lure nor the canary publishes a port of its own any more --
# both join the holder's namespace and have no network settings of their
# own. Either one showing an address would mean its --network
# container:$SMB_LURE_HOLDER flag had silently stopped applying.
lure_ip="$(docker inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$SMB_LURE" 2>/dev/null)"
check "$lure_ip" "" "the lure has no address of its own"
canary_ip="$(docker inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$SMB_LURE_CANARY" 2>/dev/null)"
check "$canary_ip" "" "the canary has no address of its own either -- it joins the holder"

# The canary mounts the audit volume read-only. If that ever became
# read-write, a compromised smbd could reach the canary's own filesystem.
docker inspect --format '{{range .Mounts}}{{if eq .Destination "/audit"}}{{.RW}}{{end}}{{end}}' "$SMB_LURE_CANARY" 2>/dev/null | grep -x false >/dev/null
check "$?" "0" "the canary's /audit mount is read-only"

docker exec "$E2E_BIRDCAGE" /birdcage canary enrol --status 2>/dev/null | grep "canary=$SMB_LURE_CANARY_ID" >/dev/null
check "$?" "0" "the canary is provisioned and known to birdcage"

echo "== restart-canary restarts the canary ALONE, and the lure is left alone (#126) =="
# Before the address holder, restart-canary had to restart the lure too --
# the lure joined the canary's own namespace directly, and a canary
# restart destroyed it. It now restarts only the canary; a lure whose
# socket that ever disturbs is exactly the regression this proves against.
lure_start_before="$(docker inspect --format '{{.State.StartedAt}}' "$SMB_LURE")"
"$LURE_STACK" restart-canary >/dev/null 2>&1
check "$?" "0" "restart-canary exits 0"
lure_start_after="$(docker inspect --format '{{.State.StartedAt}}' "$SMB_LURE")"
check "$lure_start_after" "$lure_start_before" "the lure was never restarted by restart-canary"
docker run --rm --network "$E2E_NET" "$SMB_LURE_CLIENT_IMAGE" -L "//$SMB_LURE_HOLDER" -N 2>/dev/null | grep "$SMB_LURE_SHARE" >/dev/null
check "$?" "0" "the lure answers again after the canary restarted alone"

echo "== restart-lure restarts the lure ALONE, and the canary is left alone =="
canary_start_before="$(docker inspect --format '{{.State.StartedAt}}' "$SMB_LURE_CANARY")"
"$LURE_STACK" restart-lure >/dev/null 2>&1
check "$?" "0" "restart-lure exits 0"
canary_start_after="$(docker inspect --format '{{.State.StartedAt}}' "$SMB_LURE_CANARY")"
check "$canary_start_after" "$canary_start_before" "the canary was never restarted by restart-lure"

"$LURE_STACK" down >/dev/null 2>&1
check "$?" "0" "smb-lure-stack.sh down succeeds"
check_clean "down after up leaves nothing behind"

"$STACK" down >/dev/null 2>&1

echo "== an unknown subcommand is a usage error =="
E2E_STACK=x E2E_NET=x E2E_BIRDCAGE=x E2E_CANARY=x "$LURE_STACK" wibble >/dev/null 2>&1
check "$?" "2" "unknown subcommand exits 2"

exit "$fail"
