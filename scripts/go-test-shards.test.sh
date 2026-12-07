#!/bin/sh
# Tests for go-test-shards.sh (spec: GitLab issue #296). A fake `go` is put
# first on PATH; it logs every call, one line per call, and fails on request.
# Assumption: the script finds the quarantine file through the environment
# variable QUARANTINE_FILE, defaulting to scripts/quarantine.txt. The tests
# always set it, to a temp file. Interface: go-test-shards.sh <profile path>.
set -eu

here="$(cd "$(dirname "$0")" && pwd)"
root="$(dirname "$here")"
script="$here/go-test-shards.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass=0; fail=0

mod="$(sed -n 's/^module[[:space:]]*//p' "$root/go.mod" | head -n 1)"
shard='^(TestB[0-9]|TestTS[0-9])'
log="$work/go.log"
profile="$work/out/cover.txt"

mkdir -p "$work/bin"
cat > "$work/bin/go" <<'FAKE'
#!/bin/sh
# Fake go: one log line per call; FAKE_GO_FAIL_AT=<n> makes the nth
# `go test` call exit with FAKE_GO_FAIL_STATUS.
{ printf '%s' "${1:-}"; [ $# -gt 0 ] && shift; for a in "$@"; do printf ' %s' "$a"; done; printf '\n'; } >> "$FAKE_GO_LOG"
set -- $(tail -n 1 "$FAKE_GO_LOG")
case "$1" in
  list)
    printf '%s\n' "$FAKE_GO_MOD/cmd/birdcage" "$FAKE_GO_MOD/internal/api" \
      "$FAKE_GO_MOD/internal/store" "$FAKE_GO_MOD/internal/storefront"
    ;;
  test)
    n=$(grep -c '^test ' "$FAKE_GO_LOG")
    if [ "$n" = "${FAKE_GO_FAIL_AT:-0}" ]; then exit "${FAKE_GO_FAIL_STATUS:-1}"; fi
    ;;
  tool)
    if [ "${2:-}" = covdata ]; then
      out=
      while [ $# -gt 0 ]; do
        case "$1" in
          -o) out="$2"; shift;;
          -o=*) out="${1#-o=}";;
        esac
        shift
      done
      [ -z "$out" ] || printf 'mode: atomic\n%s/cmd/birdcage/main.go:1.1,2.2 1 1\n' "$FAKE_GO_MOD" > "$out"
    fi
    ;;
esac
exit 0
FAKE
chmod +x "$work/bin/go"

# flag_val <line> <flag>: value of `-flag v` or `-flag=v` (empty if absent).
flag_val() {
  printf '%s\n' "$1" | awk -v f="$2" '{for(i=1;i<=NF;i++){
    if($i==f){print $(i+1);exit}
    if(index($i,f"=")==1){print substr($i,length(f)+2);exit}}}'
}
# has_flag <line> <flag>
has_flag() {
  printf '%s\n' "$1" | awk -v f="$2" 'BEGIN{r=1}{for(i=1;i<=NF;i++)
    if($i==f||index($i,f"=")==1)r=0}END{exit r}'
}
# has_tok <line> <token>: token appears as a whole argument.
has_tok() {
  printf '%s\n' "$1" | awk -v t="$2" 'BEGIN{r=1}{for(i=1;i<=NF;i++)if($i==t)r=0}END{exit r}'
}
# call <n>: the nth `go test` line; calls_of <word>: count of lines.
call() { grep '^test ' "$log" | sed -n "${1}p"; }
ncalls() { grep -c '^test ' "$log" || true; }
ncov() { grep -c '^tool covdata' "$log" || true; }

# run_script <quarantine content> [fail-at] [status]: sets rc.
run_script() {
  : > "$log"; rm -rf "$work/out"; mkdir -p "$work/out"
  printf '%s' "$1" > "$work/quarantine.txt"
  rc=0
  (cd "$root" && PATH="$work/bin:$PATH" FAKE_GO_LOG="$log" FAKE_GO_MOD="$mod" \
    FAKE_GO_FAIL_AT="${2:-0}" FAKE_GO_FAIL_STATUS="${3:-1}" \
    QUARANTINE_FILE="$work/quarantine.txt" sh "$script" "$profile") \
    > "$work/script.out" 2>&1 || rc=$?
}

check() {
  name="$1"; shift
  if "$@"; then echo "ok   $name"; pass=$((pass + 1))
  else echo "FAIL $name"; fail=$((fail + 1)); fi
}

# --- assertions -----------------------------------------------------------
is_zero() { [ "$rc" = 0 ]; }
three_calls() { [ "$(ncalls)" = 3 ]; }
all_race_timeout() {
  for n in 1 2 3; do
    l="$(call $n)"
    has_tok "$l" -race || return 1
    has_tok "$l" -timeout=20m || [ "$(flag_val "$l" -timeout)" = 20m ] || return 1
  done
}
a_excludes_store() {
  l="$(call 1)"
  for t in "$mod/cmd/birdcage" "$mod/internal/api" "$mod/internal/storefront"; do
    has_tok "$l" "$t" || return 1
  done
  has_tok "$l" "$mod/internal/store" && return 1
  has_tok "$l" ./internal/store && return 1
  has_tok "$l" ./... && return 1
  return 0
}
bc_store_only() {
  for n in 2 3; do
    l="$(call $n)"
    has_tok "$l" ./internal/store || return 1
    has_tok "$l" "$mod/cmd/birdcage" && return 1
    has_tok "$l" "$mod/internal/api" && return 1
    has_tok "$l" ./... && return 1
  done
  return 0
}
b_skips_shard() { has_flag "$(call 2)" -skip && ! has_flag "$(call 2)" -run \
  && [ -n "$(flag_val "$(call 2)" -skip)" ]; }
c_runs_shard() { [ "$(flag_val "$(call 3)" -run)" = "$shard" ]; }
b_skip_has_shard() { flag_val "$(call 2)" -skip | grep -qF -- "$shard"; }
b_skip_exact_shard() { [ "$(flag_val "$(call 2)" -skip)" = "$shard" ]; }
no_skip_ac() { ! has_flag "$(call 1)" -skip && ! has_flag "$(call 3)" -skip; }
quar_in_all() {
  for n in 1 2 3; do
    s="$(flag_val "$(call $n)" -skip)"
    printf '%s\n' "$s" | grep -qF TestFlakyOne || return 1
    printf '%s\n' "$s" | grep -qF TestFlakyTwo || return 1
  done
}
shard_not_in_a() { ! flag_val "$(call 1)" -skip | grep -qF -- "$shard"; }
c_has_no_shard_in_skip() { ! flag_val "$(call 3)" -skip | grep -qF -- "$shard"; }
one_covdir() {
  first=
  for n in 1 2 3; do
    l="$(call $n)"
    has_flag "$l" -cover || return 1
    d="$(flag_val "$l" -test.gocoverdir)"
    [ -n "$d" ] || return 1
    [ -n "$first" ] || first="$d"
    [ "$d" = "$first" ] || return 1
  done
}
covdata_once_to_profile() {
  [ "$(ncov)" = 1 ] || return 1
  l="$(grep '^tool covdata' "$log")"
  has_tok "$l" textfmt || return 1
  [ "$(flag_val "$l" -o)" = "$profile" ] && [ -s "$profile" ]
}
only_calls() { [ "$(ncalls)" = "$1" ]; }
no_covdata() { [ "$(ncov)" = 0 ]; }
exit_is() { [ "$rc" = "$1" ]; }

# partition: every top-level test in internal/store runs in exactly one of
# (b) and (c), judged by grep -E on the patterns the script passed.
partition() {
  names="$(cat "$root"/internal/store/*_test.go | grep -E '^func Test[A-Za-z0-9_]*\(' \
    | sed 's/^func \(Test[A-Za-z0-9_]*\).*/\1/')"
  [ -n "$names" ] || return 1
  skip="$(flag_val "$(call 2)" -skip)"; run="$(flag_val "$(call 3)" -run)"
  inb=0; inc=0; shardhit=0; shardmiss=0
  for t in $names; do
    b=0; c=0
    printf '%s\n' "$t" | grep -Eq -- "$skip" || b=1
    printf '%s\n' "$t" | grep -Eq -- "$run" && c=1
    [ $((b + c)) = 1 ] || { echo "       $t runs in $((b + c)) shards" >&2; return 1; }
    inb=$((inb + b)); inc=$((inc + c))
  done
  [ "$inb" -ge 1 ] && [ "$inc" -ge 1 ]
}

# --- cases ----------------------------------------------------------------
run_script ''
check "empty quarantine: exits 0" is_zero
check "three go test calls" three_calls
check "every call has -race and -timeout=20m" all_race_timeout
check "(a) has every package except internal/store" a_excludes_store
check "(b) and (c) are ./internal/store only" bc_store_only
check "(b) skips, and does not -run" b_skips_shard
check "(b) skip is the shard pattern alone" b_skip_exact_shard
check "(c) -run is the shard pattern" c_runs_shard
check "empty quarantine: (a) and (c) carry no -skip" no_skip_ac
check "every call writes to one coverage dir" one_covdir
check "covdata textfmt is called once with -o <profile>" covdata_once_to_profile
check "shard pattern splits internal/store tests exactly" partition

run_script '# comment
TestFlakyOne
TestFlakyTwo
'
check "quarantine: exits 0" is_zero
check "quarantine: three calls" three_calls
check "quarantine names are skipped in all three calls" quar_in_all
check "quarantine: (b) skip also has the shard pattern" b_skip_has_shard
check "quarantine: (a) does not skip the shard pattern" shard_not_in_a
check "quarantine: (c) does not skip the shard pattern" c_has_no_shard_in_skip
check "quarantine: (c) -run is still the shard pattern" c_runs_shard
check "quarantine: partition still exact" partition

run_script '' 1 7
check "(a) fails: exit status is its status" exit_is 7
check "(a) fails: only (a) ran" only_calls 1
check "(a) fails: covdata not called" no_covdata

run_script '' 2 5
check "(b) fails: exit status is its status" exit_is 5
check "(b) fails: (c) not run" only_calls 2
check "(b) fails: covdata not called" no_covdata

run_script '' 3 9
check "(c) fails: exit status is its status" exit_is 9
check "(c) fails: covdata not called" no_covdata

echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
