#!/usr/bin/env bash
# Tests for scripts/responder-scope-check.py (#187, owner 97a): a change to the
# pinned Responder scope passes only if the owner's own note on #187 carries
# the scope's sha256 fingerprint. Offline: notes come from fixture JSON, and
# the one live-mode case points at a closed local port. Nothing here uses the
# network.
#
# Interface this suite fixes (the builder implements it):
#   responder-scope-check.py fingerprint --root DIR
#       prints the 64-hex sha256 of the pinned scope under DIR: the pin file
#       scripts/testdata/responder-pin.txt (command line and config), the
#       e2e:poisoner job block and the E2E_POISONER_FIXTURE_DIGEST pin in
#       .gitlab-ci.yml, and the network lines of scripts/e2e/poisoner-stack.sh
#   responder-scope-check.py check --root DIR --owner-id ID --notes-file F.json
#       exit 0 only if some note in F (GitLab notes API list) has author.id
#       == ID and a body containing the fingerprint exactly
#   responder-scope-check.py check --root DIR --owner-id ID --api-url URL
#       live mode: reads the token from the file named by $RESPONDER_SCOPE_TOKEN
#       (a file-type CI variable); no token, an empty token, any HTTP or
#       network error, or a non-list reply all exit non-zero (fail closed)
# Runs in lint:scripts (every scripts/*.test.sh).
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
tool="$repo_root/scripts/responder-scope-check.py"
pass=0; fail=0
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT

check() { # name, ok(0/1), detail
  if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"
  else fail=$((fail + 1)); echo "FAIL $1: $3"; fi
}
tf() { if "$@"; then echo 0; else echo 1; fi; }
# fails <cmd...>: true when the command exits non-zero AND the tool under test
# exists, so a missing script can never make a "must fail" case pass.
fails() { [ -f "$tool" ] || return 1; ! "$@"; }
# run the tool with a clean environment and python in isolated mode
tool() { env -i PATH="$PATH" HOME="$work" "$@" ; }
fp() { tool python3 -I "$tool" fingerprint --root "$1" 2>/dev/null; }
chk() { # chk <root> <notes> [env...]
  local root="$1" notes="$2"; shift 2
  tool "$@" python3 -I "$tool" check --root "$root" --owner-id 4242 --notes-file "$notes" >/dev/null 2>&1
}

check "the scope check script exists" "$(tf [ -f "$tool" ])" "scripts/responder-scope-check.py is missing"

# A scoped tree: the real files, plus a network line so every scoped file
# has something to change.
base="$work/base"
mkdir -p "$base/scripts/e2e" "$base/scripts/testdata"
cp "$repo_root/.gitlab-ci.yml" "$base/"
cp "$repo_root/scripts/e2e/poisoner-stack.sh" "$base/scripts/e2e/"
cp "$repo_root/scripts/testdata/responder-pin.txt" "$base/scripts/testdata/"
printf '\ndocker network create --internal "${E2E_PREFIX}-poisoner-net" >/dev/null\n' >> "$base/scripts/e2e/poisoner-stack.sh"

F0="$(fp "$base")"
check "the fingerprint is 64 lower-case hex" "$(tf bash -c '[[ "$1" =~ ^[0-9a-f]{64}$ ]]' _ "$F0")" "got [$F0]"
check "the fingerprint is stable across runs" "$(tf bash -c '[ -n "$1" ] && [ "$1" = "$2" ]' _ "$(fp "$base")" "$F0")" "differs between two runs"

mutate() { # mutate <name> <file> <sed-args...> -> fingerprint of the edited copy
  local name="$1" file="$2"; shift 2
  rm -rf "$work/m-$name"; cp -a "$base" "$work/m-$name"
  sed -i "$@" "$work/m-$name/$file"
  if cmp -s "$base/$file" "$work/m-$name/$file"; then echo "NOCHANGE"; else fp "$work/m-$name"; fi
}
moved() { # moved <label> <fingerprint>
  check "changing $1 changes the fingerprint" \
    "$(tf bash -c '[ "$1" != NOCHANGE ] && [ -n "$1" ] && [ "$1" != "$2" ]' _ "$2" "$F0")" "fingerprint is [$2], unchanged or empty (NOCHANGE means the test edit hit nothing)"
}
moved "the pinned command line" "$(mutate cmd scripts/testdata/responder-pin.txt 's/--memory 512m/--memory 1g/')"
moved "the pinned interface" "$(mutate iface scripts/testdata/responder-pin.txt 's/-I eth0/-I eth1/')"
moved "a config line" "$(mutate conf scripts/testdata/responder-pin.txt 's/^SMB = On/SMB = Off/')"
moved "RespondTo" "$(mutate rto scripts/testdata/responder-pin.txt 's/^RespondTo = .*/RespondTo = 0.0.0.0\/0/')"
moved "a line of the e2e:poisoner job" "$(mutate job .gitlab-ci.yml 's|^    - scripts/e2e/poisoner.sh$|    - scripts/e2e/poisoner.sh --extra|')"
moved "a variable of the e2e:poisoner job" "$(mutate jobvar .gitlab-ci.yml 's|^    E2E_POISONER_FIXTURE_IMAGE: .*|    E2E_POISONER_FIXTURE_IMAGE: other:pinned|')"
moved "the image digest" "$(mutate digest .gitlab-ci.yml 's|^\(    E2E_POISONER_FIXTURE_DIGEST: .*@sha256:\)[0-9a-f]|\1X|; s|@sha256:X|@sha256:0|')"
moved "a network setting" "$(mutate net scripts/e2e/poisoner-stack.sh 's/network create --internal/network create/')"

rm -rf "$work/unrelated"; cp -a "$base" "$work/unrelated"
printf '\nunrelated:job:\n  script:\n    - echo hi\n' >> "$work/unrelated/.gitlab-ci.yml"
check "changing another job does not change the fingerprint" "$(tf bash -c '[ -n "$1" ] && [ "$1" = "$2" ]' _ "$(fp "$work/unrelated")" "$F0")" "fingerprint moved for an unrelated job"

# Notes fixtures: the owner is user 4242; the agent posts as Claude, user 777.
owner='{"id":4242,"username":"owner-example","name":"Owner Example"}'
agent='{"id":777,"username":"claude","name":"Claude"}'
imposter='{"id":9999,"username":"owner-lookalike2","name":"Owner Example"}'
sameuser='{"id":777,"username":"owner-example","name":"Owner Example"}'
note() { printf '{"id":%s,"body":%s,"author":%s}' "$1" "$(printf '%s' "$2" | python3 -c 'import json,sys;print(json.dumps(sys.stdin.read()))')" "$3"; }
wrong="$(printf '%064d' 7)"
notes() { printf '[%s]\n' "$(IFS=,; echo "$*")" > "$work/notes.json"; echo "$work/notes.json"; }

check "the owner's note with the right fingerprint passes" \
  "$(tf chk "$base" "$(notes "$(note 1 'status?' "$agent")" "$(note 2 "Scope approved: $F0" "$owner")")")" "should pass"
check "a fingerprint inside a longer owner note passes" \
  "$(tf chk "$base" "$(notes "$(note 2 $'Approved.\n\n'"$F0"$'\nThanks.' "$owner")")")" "should pass"
check "the owner's note with a wrong fingerprint fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "Scope approved: $wrong" "$owner")")")" "passed"
check "an owner note with only a prefix of the fingerprint fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "approved ${F0:0:40}" "$owner")")")" "passed"
check "the right fingerprint posted by the agent fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "Scope approved: $F0" "$agent")")")" "passed"
check "the right fingerprint from a user with the owner's display name fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "Scope approved: $F0" "$imposter")")")" "passed"
check "the right fingerprint from another id with the owner's username fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "Scope approved: $F0" "$sameuser")")")" "passed"
# An approval of the old scope does not carry over once the scope has moved.
F1="$(mutate old scripts/testdata/responder-pin.txt 's/--memory 512m/--memory 1g/')"
check "an approval of the old scope does not cover a changed scope" \
  "$(tf fails chk "$work/m-old" "$(notes "$(note 2 "Scope approved: $F0" "$owner")")")" "passed"
check "the same note covers the changed scope once it carries the new fingerprint" \
  "$(tf chk "$work/m-old" "$(notes "$(note 2 "Scope approved: $F1" "$owner")")")" "should pass"

# Fail closed.
check "an empty notes list fails" "$(tf fails chk "$base" "$(notes)")" "passed"
printf '{"message":"401 Unauthorized"}\n' > "$work/err.json"
check "an API error body fails" "$(tf fails chk "$base" "$work/err.json")" "passed"
printf 'not json' > "$work/bad.json"
check "an unparseable reply fails" "$(tf fails chk "$base" "$work/bad.json")" "passed"
check "a missing notes file fails" "$(tf fails chk "$base" "$work/absent.json")" "passed"
live() { tool "$@" python3 -I "$tool" check --root "$base" --owner-id 4242 --api-url http://127.0.0.1:9/api/v4/projects/51/issues/187/notes >"$work/live.out" 2>&1; }
check "live mode with no token fails closed" "$(tf fails live)" "passed"
: > "$work/empty-token"
check "live mode with an empty token file fails closed" "$(tf fails live "RESPONDER_SCOPE_TOKEN=$work/empty-token")" "passed"
printf 'glpat-example-not-real\n' > "$work/token"
check "live mode with a token but an unreachable API fails closed" "$(tf fails live "RESPONDER_SCOPE_TOKEN=$work/token")" "passed"
live >/dev/null 2>&1
check "the missing-token failure says why (names the token)" "$(tf grep -qi 'token' "$work/live.out")" "no mention of the token: $(head -c 200 "$work/live.out")"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
