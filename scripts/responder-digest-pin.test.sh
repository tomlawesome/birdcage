#!/usr/bin/env bash
# Tests for the fixture digest pin (#187, review round 4 item 3), offline: a
# stub `docker` on PATH, an empty environment, no network.
#
# Interface this suite fixes (the builder implements it):
#   - scripts/testdata/responder-pin.txt carries, before [command], an
#     `[image]` section with one line `digest = sha256:<64 hex>`.
#   - .gitlab-ci.yml no longer defines E2E_POISONER_FIXTURE_DIGEST or holds
#     the digest anywhere; no script under scripts/e2e reads that variable.
#   - poisoner-stack.sh verify-digest <image-ref> [pin-file]
#       needs no E2E_* variables (`env -i` is enough). It runs only
#       `docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' <image-ref>`
#       (read-only: never pull, create, run or start). Exit 0 iff some
#       RepoDigest line ends with `@` + the pin's whole digest. Otherwise
#       non-zero, with both digests on stderr: a different digest, a digest
#       that is only a prefix, no RepoDigests at all, a failing inspect, a pin
#       with no digest line, a pin with two digest lines, an unreadable pin.
#   - `up` calls `verify_digest "$FIXTURE_IMAGE"` before the first `docker create`.
#   - the e2e:poisoner script runs `env -i <explicit VAR=value list> bash
#     scripts/e2e/poisoner-stack.sh run`, and neither BASH_ENV nor ENV is in
#     the list, so nothing from the dotenv or the project settings reaches it.
# Runs in lint:scripts (every scripts/*.test.sh).
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
stack="$repo_root/scripts/e2e/poisoner-stack.sh"
pin="$repo_root/scripts/testdata/responder-pin.txt"
ci="$repo_root/.gitlab-ci.yml"
pass=0; fail=0
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT
check() { if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"; else fail=$((fail + 1)); echo "FAIL $1: $3"; fi; }
tf() { if "$@"; then echo 0; else echo 1; fi; }

# ---- static: the digest is in the pin, not in CI --------------------------------
D="$(sed -n '/^\[image\]/,/^\[command\]/p' "$pin" | grep -E '^digest = sha256:[0-9a-f]{64}$' | sed 's/^digest = //')"
check "the pin has an [image] section with one digest line before [command]" \
  "$(tf bash -c '[ "$(sed -n "/^\[image\]/,/^\[command\]/p" "$1" | grep -c "^digest = ")" = 1 ] && [ -n "$2" ] && [ "$(grep -n "^\[image\]" "$1" | head -1 | cut -d: -f1)" -lt "$(grep -n "^\[command\]" "$1" | head -1 | cut -d: -f1)" ]' _ "$pin" "$D")" "no [image] digest = sha256:<64 hex> before [command]"
check "the CI file no longer defines E2E_POISONER_FIXTURE_DIGEST" \
  "$(tf bash -c '! grep -q "E2E_POISONER_FIXTURE_DIGEST" "$1"' _ "$ci")" "still named in .gitlab-ci.yml"
check "the CI file holds no copy of the fixture digest" \
  "$(tf bash -c '! grep -q "poisoner-fixture@sha256" "$1"' _ "$ci")" "a poisoner-fixture@sha256 reference is still in .gitlab-ci.yml"
check "no script under scripts/e2e reads E2E_POISONER_FIXTURE_DIGEST" \
  "$(tf bash -c '! grep -rq "E2E_POISONER_FIXTURE_DIGEST" "$1"/scripts/e2e' _ "$repo_root")" "a script reads it"

# ---- static: the job runs the stack under env -i with an explicit list ------------
joined="$(sed -n '/^e2e:poisoner:/,/^[^ #]/p' "$ci" | sed -e ':a' -e '/\\$/{N;s/\\\n[[:space:]]*/ /;ba}')"
line="$(grep -E 'poisoner-stack\.sh run' <<<"$joined" | grep -v '^[[:space:]]*#' | head -1)"
check "the e2e:poisoner job runs poisoner-stack.sh run" "$(tf [ -n "$line" ])" "no such line"
check "...under env -i" "$(tf grep -qE '(^|[ -])env -i( |$)' <<<"$line")" "line: $line"
check "...with an explicit VAR=value list before bash" "$(tf bash -c 'echo "$1" | grep -qE "env -i( +[A-Za-z_][A-Za-z0-9_]*=[^ ]*)+ +(/bin/|/usr/bin/)?bash +(\./)?scripts/e2e/poisoner-stack\.sh run"' _ "$line")" "line: $line"
check "...and neither BASH_ENV nor ENV is in the list" "$(tf bash -c '! echo "$1" | grep -qE "(^|[^A-Za-z_])(BASH_ENV|ENV)="' _ "$line")" "line: $line"
check "...and no token or password is in the list (the pull happens before run)" \
  "$(tf bash -c '! echo "$1" | grep -qE "(^|[^A-Za-z_])[A-Za-z0-9_]*(TOKEN|PASSWORD|PASSWD|SECRET)[A-Za-z0-9_]*="' _ "$line")" "line: $line"
check "...and the job does not export BASH_ENV or ENV itself" \
  "$(tf bash -c '! echo "$1" | grep -qE "^[[:space:]]*(BASH_ENV|ENV):|export +(BASH_ENV|ENV)\b"' _ "$joined")" "the job sets one"

# ---- static: up verifies before it creates ----------------------------------------
v="$(grep -nE '^[[:space:]]+verify_digest "\$FIXTURE_IMAGE"' "$stack" | head -1 | cut -d: -f1)"
c="$(grep -nE 'docker create' "$stack" | head -1 | cut -d: -f1)"
check "poisoner-stack.sh calls verify_digest before the first docker create" "$(tf bash -c '[ -n "$1" ] && [ -n "$2" ] && [ "$1" -lt "$2" ]' _ "$v" "$c")" "verify call at [$v], create at [$c]"
check "poisoner-stack.sh has a verify-digest mode" "$(tf grep -Eq '^[[:space:]]*verify-digest\)' "$stack")" "no verify-digest case"

# ---- behaviour, with a stub docker ----------------------------------------------------
mkdir -p "$work/bin"
cat > "$work/bin/docker" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$STUB_LOG"
case "$1 $2" in
  "image inspect")
    [ "${STUB_INSPECT_FAIL:-0}" = 1 ] && exit 1
    case "$*" in *json*) printf '["%s"]\n' "${STUB_DIGESTS//$'\n'/\",\"}" ;; *) [ -z "${STUB_DIGESTS-}" ] || printf '%s\n' "$STUB_DIGESTS" ;; esac
    exit 0 ;;
esac
echo "stub docker: unexpected call: $*" >&2; exit 99
STUB
chmod +x "$work/bin/docker"
vd() { # vd <digests> [pin] [VAR=val...]
  local dg="$1" pf="${2:-$pin}"; shift 2 2>/dev/null || shift $#
  : > "$work/log"
  env -i PATH="$work/bin:/usr/bin:/bin" HOME="$work" STUB_LOG="$work/log" STUB_DIGESTS="$dg" "$@" \
    timeout 30 bash "$stack" verify-digest example.test/img@sha256:0 "$pf" >"$work/out" 2>"$work/err"
}
refused() { [ "$1" -ne 0 ] && grep -qi digest "$work/err" && ! grep -q "E2E_PREFIX" "$work/err"; }
H="example.test/img@$D"
vd "$H"; rc=$?
check "the pinned digest passes" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 200 "$work/err")"
check "only a read-only docker image inspect was run" "$(tf bash -c '[ "$(grep -vc "^image inspect" "$1")" = 0 ] && [ -s "$1" ]' _ "$work/log")" "log: $(tr '\n' ';' < "$work/log")"
vd $'other.test/x@sha256:'"$(printf '%064d' 3)"$'\n'"$H"; check "the pinned digest among several RepoDigests passes" "$(tf [ $? -eq 0 ])" "refused"
vd "example.test/img@sha256:$(printf '%064d' 3)"; rc=$?
check "a different digest is refused" "$(tf refused $rc)" "passed"
check "the refusal names both digests" "$(tf bash -c 'grep -q "$2" "$1" && grep -q "$(printf "%064d" 3)" "$1"' _ "$work/err" "$D")" "stderr: $(head -c 300 "$work/err")"
vd "example.test/img@${D%?}0"; check "a digest one hex digit away is refused" "$(tf refused $?)" "passed"
[ "${D: -1}" = 0 ] && alt=1 || alt=0
vd "example.test/img@${D%?}$alt"; check "a digest one hex digit away (other digit) is refused" "$(tf refused $?)" "passed"
vd "example.test/img@${D:0:40}"; check "a prefix of the pinned digest is refused" "$(tf refused $?)" "passed"
vd "example.test/img@${D}0"; check "the pinned digest with extra characters is refused" "$(tf refused $?)" "passed"
vd ""; check "an image with no RepoDigests (a local build) is refused" "$(tf refused $?)" "passed"
vd "$H" "$pin" STUB_INSPECT_FAIL=1; check "a failing docker image inspect is refused" "$(tf refused $?)" "passed"
grep -v '^digest = ' "$pin" > "$work/nodigest.pin"
vd "$H" "$work/nodigest.pin"; check "a pin with no digest line is refused" "$(tf refused $?)" "passed"
{ cat "$pin"; } | sed 's/^\(digest = .*\)$/\1\ndigest = sha256:'"$(printf '%064d' 5)"'/' > "$work/twice.pin"
vd "$H" "$work/twice.pin"; check "a pin with two digest lines is refused" "$(tf refused $?)" "passed"
vd "$H" "$work/absent.pin"; check "an unreadable pin is refused" "$(tf refused $?)" "passed"
vd "$H" "$pin" E2E_POISONER_FIXTURE_DIGEST="example.test/img@sha256:$(printf '%064d' 3)"
check "a digest in the environment does not replace the pin's" "$(tf [ $? -eq 0 ])" "the environment changed the outcome"
vd "example.test/img@sha256:$(printf '%064d' 3)" "$pin" E2E_POISONER_FIXTURE_DIGEST="example.test/img@sha256:$(printf '%064d' 3)"
check "a matching digest in the environment does not make a mismatch pass" "$(tf refused $?)" "passed"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
