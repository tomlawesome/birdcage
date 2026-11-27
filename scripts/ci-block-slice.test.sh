#!/usr/bin/env bash
# Tests for the #199 report -> block slice (issue note 73291):
#   lint:trivy-config and lint:trivy-fs block on HIGH/CRITICAL findings;
#   lint:squawk blocks on findings in migrations the change adds or edits.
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

# --- Squawk ------------------------------------------------------------------
case "$(af lint:squawk)" in False|false) check "lint:squawk is not allow_failure" 0 "" ;;
  *) check "lint:squawk is not allow_failure" 1 "allow_failure=$(af lint:squawk)" ;; esac

mig=internal/db/migrations/postgres
# mkrepo: $dir = work clone on branch "dev" (old migrations 0001, 0002 committed
# and pushed to a bare origin), no CI variables set.
mkrepo() {
  dir="$(mktemp -d -p "$work")"
  git init -q --bare "$dir/origin.git"
  mkdir -p "$dir/w" && cd "$dir/w" || exit 1
  gitq init -q -b dev
  mkdir -p "$mig" scripts ci/squawk/node_modules/.bin
  printf '#!/usr/bin/env bash\nexit 0\n' > scripts/licence-check-npm.sh; chmod +x scripts/licence-check-npm.sh
  cp "$fakes/squawk" ci/squawk/node_modules/.bin/squawk
  echo 'select 1;' > "$mig/0001_old.sql"; echo 'select 2;' > "$mig/0002_old.sql"
  echo '{}' > ci/squawk/package.json
  gitq add -A; gitq commit -q -m base
  gitq remote add origin "$dir/origin.git"; gitq push -q origin dev 2>/dev/null
  gitq checkout -q -b feature
}
commit() { gitq add -A; gitq commit -q -m "$1"; }
# runsq <bad list> <env assignments...>: runs the job in $dir/w; sets rc, out
runsq() {
  local bad="$1"; shift
  out="$(cd "$dir/w" && env PATH="$fakes:$PATH" CI_PROJECT_DIR="$dir/w" SQUAWK_BAD="$bad" "$@" bash "$work/lint_squawk.sh" 2>&1)"
  rc=$?
}
mr="CI_PIPELINE_SOURCE=merge_request_event CI_MERGE_REQUEST_TARGET_BRANCH_NAME=dev"
push="CI_PIPELINE_SOURCE=push CI_COMMIT_BRANCH=feature"
rep() { cat "$dir/w/squawk-report/"*.json 2>/dev/null; }

# 1. findings only in unchanged migrations: pass, still printed and reported.
mkrepo > /dev/null; echo 'select 3;' > "$dir/w/$mig/0003_new.sql"; commit add
runsq 0001_old.sql,0002_old.sql $mr
[ "$rc" -eq 0 ] && check "squawk MR: findings only in unchanged migrations pass" 0 "" \
  || check "squawk MR: findings only in unchanged migrations pass" 1 "exited $rc: $(tail -3 <<< "$out")"
grep -q 0001_old.sql <<< "$out" && check "squawk MR: unchanged-file findings are still printed" 0 "" \
  || check "squawk MR: unchanged-file findings are still printed" 1 "not in log"
rep | grep -q 0001_old.sql && check "squawk MR: unchanged-file findings are still in the report" 0 "" \
  || check "squawk MR: unchanged-file findings are still in the report" 1 "not in squawk-report/*.json"

# 2. new migration with a finding: fail.
runsq 0003_new.sql $mr
[ "$rc" -ne 0 ] && check "squawk MR: finding in a newly added migration fails" 0 "" \
  || check "squawk MR: finding in a newly added migration fails" 1 "exited 0"
rep | grep -q 0003_new.sql && check "squawk MR: the failing run still writes the report" 0 "" \
  || check "squawk MR: the failing run still writes the report" 1 "no report"

# 3. changed existing migration with a finding: fail.
mkrepo > /dev/null; echo 'select 22;' > "$dir/w/$mig/0002_old.sql"; commit edit
runsq 0002_old.sql $mr
[ "$rc" -ne 0 ] && check "squawk MR: finding in a changed existing migration fails" 0 "" \
  || check "squawk MR: finding in a changed existing migration fails" 1 "exited 0"

# 4. no findings anywhere: pass.
mkrepo > /dev/null; echo 'select 3;' > "$dir/w/$mig/0003_new.sql"; commit add
runsq "" $mr
[ "$rc" -eq 0 ] && check "squawk MR: no findings anywhere passes" 0 "" \
  || check "squawk MR: no findings anywhere passes" 1 "exited $rc: $(tail -3 <<< "$out")"

# 5. target cannot be fetched (branch missing on origin, no SHA variables): fail closed.
mkrepo > /dev/null; echo 'select 3;' > "$dir/w/$mig/0003_new.sql"; commit add
runsq 0001_old.sql CI_PIPELINE_SOURCE=merge_request_event CI_MERGE_REQUEST_TARGET_BRANCH_NAME=no-such-branch
if [ "$rc" -ne 0 ] && grep -qi 'target\|base' <<< "$out" && grep -qi 'fetch\|refus\|cannot\|could not' <<< "$out"; then
  check "squawk MR: unfetchable target fails with a clear refusal" 0 ""
else check "squawk MR: unfetchable target fails with a clear refusal" 1 "rc=$rc, log: $(tail -3 <<< "$out")"; fi

# 6. a bad new file added in an earlier commit of the MR is still caught (the
#    comparison is with the target branch, not the previous commit).
mkrepo > /dev/null; echo 'select 3;' > "$dir/w/$mig/0003_new.sql"; commit add
echo 'x' > "$dir/w/README.txt"; commit later
runsq 0003_new.sql $mr
[ "$rc" -ne 0 ] && check "squawk MR: compares with the target branch, not the previous commit" 0 "" \
  || check "squawk MR: compares with the target branch, not the previous commit" 1 "exited 0"

# 7. non-MR pipeline compares with the previous commit.
mkrepo > /dev/null; echo 'select 3;' > "$dir/w/$mig/0003_new.sql"; commit add
runsq 0003_new.sql $push
[ "$rc" -ne 0 ] && check "squawk push: finding in a file added by the last commit fails" 0 "" \
  || check "squawk push: finding in a file added by the last commit fails" 1 "exited 0"
runsq 0001_old.sql,0002_old.sql $push
[ "$rc" -eq 0 ] && check "squawk push: findings only in files older than the last commit pass" 0 "" \
  || check "squawk push: findings only in files older than the last commit pass" 1 "exited $rc: $(tail -3 <<< "$out")"
echo 'select 33;' > "$dir/w/$mig/0003_new.sql"; commit edit3
runsq 0003_new.sql $push
[ "$rc" -ne 0 ] && check "squawk push: finding in a file changed by the last commit fails" 0 "" \
  || check "squawk push: finding in a file changed by the last commit fails" 1 "exited 0"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
