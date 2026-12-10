#!/usr/bin/env bash
# Tests for the #199 report -> block slice (issue notes 73291 and 73379):
#   lint:trivy-config and lint:trivy-fs block on HIGH/CRITICAL findings;
#   lint:squawk blocks on findings in any migration whose name and sha256 are
#   not in the tracked baseline manifest (no git, no fetch).
# Each job's before_script and script are extracted from .gitlab-ci.yml with
# PyYAML and run in a throwaway directory against fake trivy, squawk and npm.
# Runs in lint:scripts (every scripts/*.test.sh); needs python3 with PyYAML and git.
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
ci="$repo_root/.gitlab-ci.yml"
pass=0; fail=0
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

check() { # name, ok(0/1), detail
  if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"
  else fail=$((fail + 1)); echo "FAIL $1: $3"; fi
}

# extract <job>: writes $work/<job>.sh (before_script + script, as GitLab runs
# them in one shell, under set -e) and $work/<job>.af (the allow_failure value).
extract() {
  python3 -I - "$ci" "$1" "$work" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
name, out = sys.argv[2], sys.argv[3]
job = doc[name]
safe = name.replace(":", "_")
lines = ["set -e"]
for key in ("before_script", "script"):
    for l in job.get(key) or []:
        if isinstance(l, str):
            lines.append(l)
open("%s/%s.sh" % (out, safe), "w").write("\n".join(lines) + "\n")
open("%s/%s.af" % (out, safe), "w").write(str(job.get("allow_failure", False)))
PY
}

fakes="$work/fakes"; mkdir -p "$fakes"
# Fake trivy: --output FILE gets a JSON report; a HIGH finding (FAKE_TRIVY_HIGH=1)
# unless .trivyignore.yaml (--ignorefile) names it; exits --exit-code N only when
# findings remain (real trivy exits 0 without --exit-code).
cat > "$fakes/trivy" <<'FAKE'
#!/usr/bin/env bash
out=""; code=0; ign=""
while [ $# -gt 0 ]; do
  case "$1" in
    --output) out="$2"; shift ;;
    --exit-code) code="$2"; shift ;;
    --ignorefile) ign="$2"; shift ;;
  esac
  shift
done
found=0
if [ "${FAKE_TRIVY_HIGH:-0}" = 1 ]; then
  found=1
  if [ -n "$ign" ] && [ -f "$ign" ] && grep -q 'CVE-TEST-1' "$ign"; then found=0; fi
fi
if [ -n "$out" ]; then
  if [ "$found" = 1 ]; then
    echo '{"Results":[{"Vulnerabilities":[{"VulnerabilityID":"CVE-TEST-1","Severity":"HIGH"}]}]}' > "$out"
  else
    echo '{"Results":[]}' > "$out"
  fi
fi
[ "$found" = 1 ] && exit "$code"
exit 0
FAKE
# Fake squawk: findings in the files named in $SQUAWK_BAD (comma-separated
# basenames); json reporter prints an array, otherwise text; exit 1 on findings.
cat > "$fakes/squawk" <<'FAKE'
#!/usr/bin/env bash
[ -n "${SQUAWK_CRASH:-}" ] && { echo "squawk: crashed" >&2; exit "$SQUAWK_CRASH"; }
json=0; files=()
while [ $# -gt 0 ]; do
  case "$1" in
    --reporter) [ "$2" = json ] && json=1; shift ;;
    *.sql) files+=("$1") ;;
  esac
  shift
done
n=0; sep=""; [ "$json" = 1 ] && printf '['
for f in "${files[@]}"; do
  b="$(basename "$f")"
  case ",${SQUAWK_BAD:-}," in
    *",$b,"*)
      n=$((n + 1))
      if [ "$json" = 1 ]; then
        printf '%s{"file":"%s","line":1,"column":1,"level":"Warning","rule_name":"fake-rule","messages":[]}' "$sep" "$f"; sep=","
      else
        echo "$f:1:1: warning: fake-rule"
      fi ;;
  esac
done
[ "$json" = 1 ] && printf ']\n'
[ "$n" -gt 0 ] && exit 1
exit 0
FAKE
printf '#!/usr/bin/env bash\nexit 0\n' > "$fakes/npm"
chmod +x "$fakes"/*

for j in lint:trivy-config lint:trivy-fs lint:squawk; do extract "$j" || { echo "FAIL could not read $j from $ci"; exit 1; }; done
af() { cat "$work/${1//:/_}.af"; }

gitq() { git -c core.hooksPath=/dev/null -c user.name=t -c user.email=t@example.invalid -c commit.gpgsign=false "$@"; }

# --- Trivy -------------------------------------------------------------------
# trivy_case <job> <high 0/1> <ignored 0/1>: sets rc, dir
trivy_case() {
  dir="$(mktemp -d -p "$work")"
  mkdir -p "$dir/scripts" "$dir/build"
  printf '#!/usr/bin/env bash\nexit 0\n' > "$dir/scripts/ensure-trivy.sh"; chmod +x "$dir/scripts/ensure-trivy.sh"
  if [ "$3" = 1 ]; then printf 'vulnerabilities:\n  - id: CVE-TEST-1\n' > "$dir/.trivyignore.yaml"
  else printf 'vulnerabilities: []\n' > "$dir/.trivyignore.yaml"; fi
  ( cd "$dir" && PATH="$fakes:$PATH" CI_PROJECT_DIR="$dir" FAKE_TRIVY_HIGH="$2" bash "$work/${1//:/_}.sh" ) > "$dir/log" 2>&1
  rc=$?
}
for j in lint:trivy-config lint:trivy-fs; do
  case "$(af "$j")" in False|false) check "$j is not allow_failure" 0 "" ;;
    *) check "$j is not allow_failure" 1 "allow_failure=$(af "$j")" ;; esac
  trivy_case "$j" 1 0
  [ "$rc" -ne 0 ] && check "$j fails on a HIGH finding that is not ignored" 0 "" \
    || check "$j fails on a HIGH finding that is not ignored" 1 "exited 0"
  if ls "$dir"/trivy-reports/*.json > /dev/null 2>&1 && grep -q CVE-TEST-1 "$dir"/trivy-reports/*.json; then
    check "$j still writes the report in trivy-reports/ on failure" 0 ""
  else check "$j still writes the report in trivy-reports/ on failure" 1 "no report with the finding"; fi
  trivy_case "$j" 0 0
  [ "$rc" -eq 0 ] && check "$j passes with no findings" 0 "" \
    || check "$j passes with no findings" 1 "exited $rc: $(tail -3 "$dir/log")"
  trivy_case "$j" 1 1
  [ "$rc" -eq 0 ] && check "$j passes when the finding is in .trivyignore.yaml" 0 "" \
    || check "$j passes when the finding is in .trivyignore.yaml" 1 "exited $rc: $(tail -3 "$dir/log")"
done

# --- Squawk (baseline manifest) ------------------------------------------------
case "$(af lint:squawk)" in False|false) check "lint:squawk is not allow_failure" 0 "" ;;
  *) check "lint:squawk is not allow_failure" 1 "allow_failure=$(af lint:squawk)" ;; esac

mig=internal/db/migrations/postgres
# The manifest path is the builder's choice: take the first *.sha256 path the
# job script names, else the agreed ci/squawk/grandfathered.sha256. Format is
# sha256sum's, with bare file names, i.e. `cd $mig && sha256sum *.sql`.
manifest="$(grep -oE '[A-Za-z0-9_./-]+\.sha256' "$work/lint_squawk.sh" | head -1)"
manifest="${manifest:-ci/squawk/grandfathered.sha256}"

# mkrepo: $dir/w is a git repo (one commit, no remote) with old migrations 0001
# and 0002, the manifest listing them, and fake npm helpers.
mkrepo() {
  dir="$(mktemp -d -p "$work")"
  mkdir -p "$dir/w" && cd "$dir/w" || exit 1
  gitq init -q -b dev
  mkdir -p "$mig" scripts ci/squawk/node_modules/.bin "$(dirname "$manifest")"
  printf '#!/usr/bin/env bash\nexit 0\n' > scripts/licence-check-npm.sh; chmod +x scripts/licence-check-npm.sh
  cp "$fakes/squawk" ci/squawk/node_modules/.bin/squawk
  echo '{}' > ci/squawk/package.json
  echo 'select 1;' > "$mig/0001_old.sql"; echo 'select 2;' > "$mig/0002_old.sql"
  ( cd "$mig" && sha256sum 0001_old.sql 0002_old.sql ) > "$manifest"
  gitq add -A; gitq commit -q -m base
}
# runsq <bad list> [VAR=val...]: runs the job in $dir/w; sets rc, out
runsq() {
  local bad="$1"; shift
  out="$(cd "$dir/w" && rm -rf squawk-report && env PATH="$fakes:$PATH" CI_PROJECT_DIR="$dir/w" SQUAWK_BAD="$bad" "$@" bash "$work/lint_squawk.sh" 2>&1)"
  rc=$?
}
# sq_expect <name> <pass|fail> <bad list> [VAR=val...]: runs the job plain, as an
# MR pipeline and as a push pipeline (no remote, one commit: no fetch, no
# history needed) and expects the same verdict each time. Leaves the plain run's
# rc/out for further checks.
sq_expect() {
  local name="$1" want="$2" bad="$3"; shift 3
  local bad_runs="" v first_rc="" first_out=""
  for v in "X=1" \
           "CI_PIPELINE_SOURCE=merge_request_event CI_MERGE_REQUEST_TARGET_BRANCH_NAME=dev CI_MERGE_REQUEST_DIFF_BASE_SHA=0000000000000000000000000000000000000000" \
           "CI_PIPELINE_SOURCE=push CI_COMMIT_BRANCH=dev"; do
    # shellcheck disable=SC2086 # $v is split on purpose: it holds NAME=value words for env
    runsq "$bad" $v "$@"
    [ -z "$first_out" ] && { first_rc=$rc; first_out="$out"; }
    if { [ "$want" = pass ] && [ "$rc" -ne 0 ]; } || { [ "$want" = fail ] && [ "$rc" -eq 0 ]; }; then
      bad_runs="$bad_runs [${v%% *} rc=$rc: $(tail -2 <<< "$out" | tr '\n' '|')]"
    fi
  done
  check "$name" "$([ -z "$bad_runs" ]; echo $?)" "expected $want in every pipeline kind:$bad_runs"
  rc=$first_rc; out="$first_out"
}
rep() { cat "$dir/w/squawk-report/"*.json 2>/dev/null; }

# 1. findings only in manifest-listed migrations: pass; printed and reported.
mkrepo; echo 'select 3;' > "$dir/w/$mig/0003_new.sql"
sq_expect "squawk: findings only in manifest-listed migrations pass" pass 0001_old.sql,0002_old.sql
grep -q 0001_old.sql <<< "$out" && check "squawk: listed-migration findings are still printed" 0 "" \
  || check "squawk: listed-migration findings are still printed" 1 "not in log"
rep | grep 0001_old.sql >/dev/null && check "squawk: listed-migration findings are still in the report" 0 "" \
  || check "squawk: listed-migration findings are still in the report" 1 "not in squawk-report/*.json"
# (0003_new.sql above is clean, so only the listed ones carry findings.)

# 2. new migration (not in the manifest) with findings: fail; report still written.
mkrepo; echo 'select 3;' > "$dir/w/$mig/0003_new.sql"
sq_expect "squawk: finding in a migration missing from the manifest fails" fail 0003_new.sql
rep | grep 0003_new.sql >/dev/null && check "squawk: the failing run still writes the report" 0 "" \
  || check "squawk: the failing run still writes the report" 1 "no report"

# 3. listed migration whose content changed (hash differs) with findings: fail.
mkrepo; echo 'select 22;' > "$dir/w/$mig/0002_old.sql"
sq_expect "squawk: finding in a listed migration whose hash differs fails" fail 0002_old.sql

# 4. new migration without findings: pass.
mkrepo; echo 'select 3;' > "$dir/w/$mig/0003_new.sql"
sq_expect "squawk: new migration with no findings passes" pass ""
# a changed listed migration with no findings passes too
mkrepo; echo 'select 22;' > "$dir/w/$mig/0002_old.sql"
sq_expect "squawk: changed listed migration with no findings passes" pass ""

# 5. missing manifest: fail with a clear message.
mkrepo; rm -f "$dir/w/$manifest"
sq_expect "squawk: missing manifest fails" fail ""
grep -qiE 'manifest|baseline|grandfather' <<< "$out" && check "squawk: missing manifest gives a clear message" 0 "" \
  || check "squawk: missing manifest gives a clear message" 1 "log: $(tail -3 <<< "$out")"

# 6. empty or unreadable manifest: fail (no findings, so only the manifest can fail it).
mkrepo; : > "$dir/w/$manifest"
sq_expect "squawk: empty manifest fails" fail ""
mkrepo; echo 'not a checksum line' > "$dir/w/$manifest"
sq_expect "squawk: malformed manifest fails" fail ""
if [ "$(id -u)" -ne 0 ]; then
  mkrepo; chmod 000 "$dir/w/$manifest"
  sq_expect "squawk: unreadable manifest fails" fail ""
  chmod 600 "$dir/w/$manifest"
fi

# 7. a migration name outside the pattern: fail even with no findings.
mkrepo; echo 'select 3;' > "$dir/w/$mig/0035_has space.sql"
sq_expect "squawk: a migration name with a space fails" fail ""
mkrepo; echo 'select 3;' > "$dir/w/$mig/notnumbered.sql"
sq_expect "squawk: a migration name without the 0000_ prefix fails" fail ""

# 8. squawk crashing fails the job even when nothing is new and nothing is found.
for code in 2 127; do
  mkrepo
  sq_expect "squawk: squawk exiting $code fails" fail "" SQUAWK_CRASH=$code
done

# 9. the tracked manifest is pinned to the grandfathered set, 0001-0034, and to
# nothing else: whatever other migrations sit in the directory (0035 and later)
# play no part, so adding an entry is a visible, deliberate change.
# pin_manifest <label> <manifest file> <migrations dir>: emits the pin checks.
pin_manifest() {
  local label="$1" mf="$2" md="$3" names nums count bad
  if [ ! -r "$mf" ]; then
    check "$label: manifest has exactly 34 entries" 1 "$mf missing or unreadable"
    check "$label: manifest entries are migrations 0001-0034, one each, in order" 1 "$mf missing or unreadable"
    check "$label: every manifest hash matches its migration" 1 "$mf missing or unreadable"
    return
  fi
  names="$(awk '{n=$2; sub(/^\*/,"",n); sub(/.*\//,"",n); print n}' "$mf")"
  count="$(grep -c . <<< "$names")"
  [ "$count" -eq 34 ] && check "$label: manifest has exactly 34 entries" 0 "" \
    || check "$label: manifest has exactly 34 entries" 1 "$count entries"
  nums="$(cut -c1-4 <<< "$names" | tr '\n' ' ')"
  want_nums=""; i=1
  while [ "$i" -le 34 ]; do want_nums="$want_nums$(printf '%04d' "$i") "; i=$((i + 1)); done # POSIX: busybox seq has no -f
  [ "$nums" = "$want_nums" ] \
    && check "$label: manifest entries are migrations 0001-0034, one each, in order" 0 "" \
    || check "$label: manifest entries are migrations 0001-0034, one each, in order" 1 "numbers: $nums"
  bad="$(cd "$md" 2>/dev/null && sha256sum -c "$mf" 2>&1 | grep -v ': OK$')"
  [ -z "$bad" ] && check "$label: every manifest hash matches its migration" 0 "" \
    || check "$label: every manifest hash matches its migration" 1 "$(head -3 <<< "$bad" | tr '\n' '|')"
}
mfile="$repo_root/$manifest"
pin_manifest "tracked" "$mfile" "$repo_root/$mig"

# 10. a later migration, even a clean one, does not touch the pin: copy the real
# directory, add 0035 (not in the manifest), and the pin still holds; the job
# passes when squawk finds nothing in 0035 and fails when it does.
cp_real() { # builds $dir/w: real migrations + real manifest + 0035_next.sql
  mkrepo
  rm -f "$dir/w/$mig"/*.sql
  cp "$repo_root/$mig"/*.sql "$dir/w/$mig/"
  cp "$mfile" "$dir/w/$manifest"
  echo 'select 35;' > "$dir/w/$mig/0035_next.sql"
  ( cd "$dir/w" && gitq add -A && gitq commit -q -m real )
}
if [ -r "$mfile" ]; then
  cp_real
  pin_manifest "with an extra 0035 present" "$dir/w/$manifest" "$dir/w/$mig"
  sq_expect "squawk: real manifest, clean extra 0035 migration passes" pass ""
  cp_real
  sq_expect "squawk: real manifest, extra 0035 migration with findings fails" fail 0035_next.sql
else
  check "with an extra 0035 present: manifest pin holds" 1 "$manifest missing or unreadable"
fi

# 11. a file name with an embedded newline must not slip past the name pattern
# (grep -E on a piped name matches line by line, so "0035_ok.sql<NL>x.sql" passes).
mkrepo
if echo 'select 3;' > "$dir/w/$mig/0035_ok.sql"$'\n'"x.sql" 2>/dev/null \
   && [ "$(n=0; for f in "$dir/w/$mig"/0035_ok.sql*; do [ -e "$f" ] && n=$((n + 1)); done; echo "$n")" = 1 ]; then
  sq_expect "squawk: a migration name with an embedded newline fails" fail ""
else
  echo "skip squawk: a migration name with an embedded newline fails (cannot create such a file here)"
fi

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
