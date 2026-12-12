#!/usr/bin/env bash
# Tests for the token handling of `static-scan.sh` in its default mode (#323).
# The four scanners are stubbed on PATH. The script runs from a temp copy of the
# files it needs, so static-scan-reports/ never lands in the repo.
#
# Spec: GH_TOKEN and GITHUB_TOKEN are removed from the environment before any
# scanner runs, so no scanner sees either one and the scan passes when they are
# set. zizmor still runs with --offline --no-online-audits.
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass=0; fail=0

ceil_of() { awk -v k="  $1:" '$1 " " == k " " || $1 == substr(k, 3) {print $2; exit}' "$repo_root/supply-chain/scan-ceilings.yml"; }
ruff_n="$(ceil_of ruff-S)"
shell_n="$(ceil_of shellcheck)"

copy="$work/repo"
mkdir -p "$copy/scripts" "$copy/supply-chain" "$work/bin"
cp -R "$here/static-scan.sh" "$here/scan-ceiling.py" "$copy/scripts/"
cp -R "$here/scan-fixtures" "$copy/scripts/"
cp "$repo_root/supply-chain/scan-ceilings.yml" "$copy/supply-chain/"

# One stub, installed under four names. Self-test calls name a path under
# scan-fixtures; every other call is the real scan and writes a report whose
# count equals the ceiling. Each call records the token variables it saw.
cat > "$work/bin/stub" <<'STUB'
#!/usr/bin/env bash
tool="$(basename "$0")"
for v in GH_TOKEN GITHUB_TOKEN; do
  if [ -n "${!v+x}" ]; then echo "$tool saw $v" >> "$STUB_LOG/seen"; fi
done
[ "$tool" = zizmor ] && echo "zizmor $*" >> "$STUB_LOG/zizmor-args"
selftest=0
case "$*" in *scan-fixtures*) selftest=1 ;; esac
rep() { python3 -c 'import json,sys; print(json.dumps(eval(sys.argv[1])))' "$1"; }
case "$tool" in
  actionlint)
    if [ "$selftest" = 1 ]; then echo "bad.yml:1:1: expression is wrong"; exit 1; fi
    echo '[]' ;;
  zizmor)
    if [ "$selftest" = 1 ]; then echo "error[template-injection]"; exit 1; fi
    echo '[]' ;;
  ruff)
    if [ "$selftest" = 1 ]; then echo "bad.py:1:1: S602 S324"; exit 1; fi
    rep "[{} for _ in range($STUB_RUFF)]"
    [ "$STUB_RUFF" -gt 0 ] && exit 1 ;;
  shellcheck)
    if [ "$selftest" = 1 ]; then echo "SC2086 SC2164"; exit 1; fi
    rep "{'comments': [{'level': 'error'} for _ in range($STUB_SHELL)]}"
    [ "$STUB_SHELL" -gt 0 ] && exit 1 ;;
esac
exit 0
STUB
chmod +x "$work/bin/stub"
for t in actionlint zizmor ruff shellcheck; do ln -s stub "$work/bin/$t"; done

# run_scan <want-zero|nonzero> <name> [VAR=value ...]  -- runs the script with
# exactly those extra variables set; checks the exit code and the stub log.
# no_token <name> then asserts no stub saw a token; zizmor_args asserts flags.
run_scan() {
  local name="$1" got=0
  shift
  rm -rf "$copy/static-scan-reports" "$work/log"; mkdir -p "$work/log"
  : > "$work/log/seen"; : > "$work/log/zizmor-args"
  # The copy is not a git repository: unset the MR target so the script's
  # ceiling comparison does not try to fetch one (lint:scripts runs in an MR).
  out="$(cd "$copy" && env -u GH_TOKEN -u GITHUB_TOKEN -u CI_MERGE_REQUEST_TARGET_BRANCH_NAME \
    "$@" PATH="$work/bin:$PATH" \
    STUB_LOG="$work/log" STUB_RUFF="$ruff_n" STUB_SHELL="$shell_n" \
    bash scripts/static-scan.sh 2>&1)" || got=$?
  rc="$got"; scan_name="$name"
}
check() { # check <description> <condition-result 0|1>
  if [ "$2" = 0 ]; then echo "ok   $scan_name: $1"; pass=$((pass + 1))
  else echo "FAIL $scan_name: $1"; printf '%s\n' "${out//$'\n'/$'\n'       }" | sed '1s/^/       /'; fail=$((fail + 1)); fi
}
exits_zero() { [ "$rc" = 0 ]; check "exits 0 (got $rc)" $?; }
sees_no_token() {
  local r=0 seen
  seen="$(tr '\n' ',' < "$work/log/seen")"
  [ -z "$seen" ] || r=1
  check "no scanner saw a token (${seen:-none})" "$r"
}
zizmor_offline() {
  grep -q -- '--offline' "$work/log/zizmor-args" && grep -q -- '--no-online-audits' "$work/log/zizmor-args"
  check "zizmor ran with --offline --no-online-audits" $?
}

run_scan "both tokens set" GH_TOKEN=fake-not-a-token GITHUB_TOKEN=fake-not-a-token
exits_zero; sees_no_token; zizmor_offline

run_scan "neither token set (control)"
exits_zero; sees_no_token; zizmor_offline

run_scan "only GITHUB_TOKEN set" GITHUB_TOKEN=fake-not-a-token
exits_zero; sees_no_token; zizmor_offline

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
