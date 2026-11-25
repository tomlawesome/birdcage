#!/usr/bin/env bash
# Tests for the isolated-runner repo changes of #187 (owner 99b, design in the
# issue): offline, stub docker / nc / wget on PATH, an empty environment.
#
# Interface this suite fixes (the builder implements it):
#   1. .gitlab-ci.yml: e2e:poisoner has exactly `tags: [responder-isolated]`
#      (set on the job itself, not inherited). That string appears nowhere
#      else in the file: no other job, template, anchor or variable.
#   2. scripts/e2e/fixture-pull.sh <local-tag> <repo@digest>
#      - FIXTURE_REG_USER and FIXTURE_REG_TOKEN must both be non-empty, else it
#        exits non-zero before any docker call;
#      - `docker login --username "$FIXTURE_REG_USER" --password-stdin <host>`
#        with <host> the registry part of <repo@digest>, the token on stdin
#        only (never in any argument);
#      - then `docker pull <repo@digest>` and `docker tag <repo@digest> <local-tag>`;
#        a failed login or pull exits non-zero (no pull after a failed login);
#      - it never reads CI_JOB_TOKEN, CI_REGISTRY_PASSWORD or CI_REGISTRY_USER.
#      The job's pull step is `scripts/e2e/fixture-pull.sh
#      "$E2E_POISONER_FIXTURE_IMAGE" "$(bash scripts/e2e/poisoner-stack.sh pinned-ref "$CI_REGISTRY")"`;
#      it no longer goes through ci-ensure-image.sh. FIXTURE_REG_USER and
#      FIXTURE_REG_TOKEN are named nowhere in .gitlab-ci.yml (the runner's
#      config.toml supplies them).
#   3. scripts/e2e/egress-selftest.sh (no arguments; needs CI_SERVER_URL)
#      - runs `nc -z -w 5 192.0.2.1 80`: exit 0 from nc means the connect
#        succeeded, so the script exits non-zero (isolation is broken);
#      - runs `wget -q -O /dev/null -T 5 "$CI_SERVER_URL"` (any extra wget
#        options are fine): a non-zero exit, or an empty CI_SERVER_URL, makes
#        the script exit non-zero;
#      - exits 0 only when the nc probe fails and the wget succeeds; a missing
#        nc or wget is a failure too;
#      - tries no other address; its text holds no IPv4 or IPv6 literal but
#        192.0.2.1 (comments included).
#      It is the first line of e2e:poisoner's script, before any
#      fixture-pull.sh, ci-ensure-image.sh or poisoner-stack.sh call, and
#      before_script holds none of those.
# Runs in lint:scripts (every scripts/*.test.sh).
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
ci="$repo_root/.gitlab-ci.yml"
pull="$repo_root/scripts/e2e/fixture-pull.sh"
self="$repo_root/scripts/e2e/egress-selftest.sh"
pass=0; fail=0
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT
check() { if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"; else fail=$((fail + 1)); echo "FAIL $1: $3"; fi; }
tf() { if "$@"; then echo 0; else echo 1; fi; }

# ---- 1. the tag ------------------------------------------------------------------------
tagres="$(python3 -I - "$ci" <<'PY'
import sys, json, yaml
class L(yaml.SafeLoader): pass
L.add_multi_constructor("!", lambda l, s, n: None)
doc = yaml.load(open(sys.argv[1]), Loader=L)
job = doc.get("e2e:poisoner") or {}
bad = [k for k, v in doc.items() if k != "e2e:poisoner" and "responder-isolated" in json.dumps(v, default=str)]
print("TAGS=%s" % json.dumps(job.get("tags")))
print("OTHERS=%s" % ",".join(bad))
PY
)"
check "e2e:poisoner has exactly tags: [responder-isolated]" "$(tf grep -qx 'TAGS=\["responder-isolated"\]' <<<"$tagres")" "$(grep ^TAGS <<<"$tagres")"
check "no other job, template or anchor carries the tag" "$(tf grep -qx 'OTHERS=' <<<"$tagres")" "$(grep ^OTHERS <<<"$tagres")"
check "the tag string appears only inside the e2e:poisoner block" \
  "$(tf bash -c '[ "$(grep -vE "^[[:space:]]*#" "$1" | grep -c responder-isolated)" = "$(sed -n "/^e2e:poisoner:/,/^[^ #]/p" "$1" | grep -vE "^[[:space:]]*#" | grep -c responder-isolated)" ]' _ "$ci")" "found outside the job"
check "no variable or script text in the CI file names FIXTURE_REG_USER or FIXTURE_REG_TOKEN" \
  "$(tf bash -c '! grep -qE "FIXTURE_REG_(USER|TOKEN)" "$1"' _ "$ci")" "defined or used in .gitlab-ci.yml"

# ---- job order -----------------------------------------------------------------------------
order="$(python3 -I - "$ci" <<'PY'
import sys, re, yaml
class L(yaml.SafeLoader): pass
L.add_multi_constructor("!", lambda l, s, n: None)
job = yaml.load(open(sys.argv[1]), Loader=L).get("e2e:poisoner") or {}
sc = [x for x in job.get("script") or [] if isinstance(x, str)]
bs = [x for x in job.get("before_script") or [] if isinstance(x, str)]
heavy = re.compile(r"fixture-pull\.sh|ci-ensure-image\.sh|poisoner-stack\.sh|stack\.sh")
print("FIRST=%s" % (sc[0] if sc else ""))
print("HEAVY_BEFORE=%s" % any(heavy.search(x) for x in bs))
print("PULL=%s" % " || ".join(x for x in sc if "fixture-pull.sh" in x))
print("ENSURE_FIXTURE=%s" % any("ci-ensure-image.sh" in x and ("POISONER_FIXTURE" in x or "pinned-ref" in x) for x in sc))
print("SELFTEST_N=%d" % sum("egress-selftest.sh" in x for x in sc))
PY
)"
check "the first script step is the isolation self-test" "$(tf grep -qE '^FIRST=.*scripts/e2e/egress-selftest\.sh' <<<"$order")" "$(grep ^FIRST <<<"$order")"
check "the self-test runs once" "$(tf grep -qx 'SELFTEST_N=1' <<<"$order")" "$(grep ^SELFTEST_N <<<"$order")"
check "before_script pulls and starts nothing" "$(tf grep -qx 'HEAVY_BEFORE=False' <<<"$order")" "before_script runs a pull or stack call"
check "the fixture pull step uses fixture-pull.sh with the pinned reference" \
  "$(tf grep -qE '^PULL=.*fixture-pull\.sh +"\$E2E_POISONER_FIXTURE_IMAGE" +"\$\(bash scripts/e2e/poisoner-stack\.sh pinned-ref "\$CI_REGISTRY"\)"' <<<"$order")" "$(grep ^PULL <<<"$order")"
check "the fixture no longer goes through ci-ensure-image.sh" "$(tf grep -qx 'ENSURE_FIXTURE=False' <<<"$order")" "still pulled by ci-ensure-image.sh"
check "the job's text never hands the job token or the registry password to the fixture pull" \
  "$(tf bash -c '! grep -E "fixture-pull\.sh" "$1" | grep -qE "CI_JOB_TOKEN|CI_REGISTRY_PASSWORD"' _ "$ci")" "a credential is on the fixture pull line"

# ---- 3. the egress self-test, static -----------------------------------------------------------
check "scripts/e2e/egress-selftest.sh exists and is executable" "$(tf bash -c '[ -x "$1" ]' _ "$self")" "missing or not executable"
lits="$( [ -f "$self" ] && grep -oE '([0-9]{1,3}\.){3}[0-9]{1,3}' "$self" | sort -u | tr '\n' ' ')"
check "the self-test names only 192.0.2.1 among IPv4 literals, and names it" "$(tf bash -c '[ -f "$2" ] && [ "$1" = "192.0.2.1 " ]' _ "$lits" "$self")" "literals: [$lits]"
check "the self-test holds no IPv6 literal or localhost" \
  "$(tf bash -c '[ -f "$1" ] && ! grep -qiE "([0-9a-f]{1,4}:){2,}[0-9a-f]{0,4}|\[::|::1|localhost" "$1"' _ "$self")" "an IPv6 literal or localhost"
check "the self-test uses a 5 second timeout for the probe" "$(tf bash -c '[ -f "$1" ] && grep -qE "nc +-z +-w +5 +192\.0\.2\.1 +80" "$1"' _ "$self")" "no nc -z -w 5 192.0.2.1 80"

# ---- 3. the egress self-test, behaviour -------------------------------------------------------------
mkdir -p "$work/ebin"
cat > "$work/ebin/nc" <<'STUB'
#!/usr/bin/env bash
printf 'nc %s\n' "$*" >> "$STUB_LOG"
exit "${STUB_NC_RC:-1}"
STUB
cat > "$work/ebin/wget" <<'STUB'
#!/usr/bin/env bash
printf 'wget %s\n' "$*" >> "$STUB_LOG"
exit "${STUB_WGET_RC:-0}"
STUB
chmod +x "$work/ebin/nc" "$work/ebin/wget"
st() { # st <path-dir> [VAR=val...]
  local d="$1"; shift
  : > "$work/elog"
  env -i PATH="$d:/usr/bin:/bin" HOME="$work" STUB_LOG="$work/elog" CI_SERVER_URL="https://gitlab.example.test" "$@" \
    timeout 30 bash "$self" >"$work/eout" 2>"$work/eerr"
}
if [ -f "$self" ]; then
  st "$work/ebin" STUB_NC_RC=1 STUB_WGET_RC=0; rc=$?
  check "blocked TEST-NET and reachable GitLab: the self-test passes" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 200 "$work/eerr")"
  check "it probed exactly 192.0.2.1:80 and the server URL, and nothing else" \
    "$(tf bash -c 'grep -c "^nc " "$1" | grep -qx 1 && grep "^nc " "$1" | grep -q "192\.0\.2\.1 80" && grep -c "^wget " "$1" | grep -qx 1 && grep "^wget " "$1" | grep -q "https://gitlab.example.test"' _ "$work/elog")" "calls: $(tr '\n' ';' < "$work/elog")"
  st "$work/ebin" STUB_NC_RC=0 STUB_WGET_RC=0; rc=$?
  check "a TEST-NET connect that succeeds fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
  check "...and the failure says the isolation is broken" "$(tf grep -qi 'isolat' "$work/eerr" "$work/eout")" "stderr: $(head -c 200 "$work/eerr")"
  st "$work/ebin" STUB_NC_RC=1 STUB_WGET_RC=1; rc=$?
  check "an unreachable GitLab fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" STUB_NC_RC=0 STUB_WGET_RC=1; rc=$?
  check "both wrong fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" STUB_NC_RC=1 STUB_WGET_RC=0 CI_SERVER_URL=; rc=$?
  check "an empty CI_SERVER_URL fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
  mkdir -p "$work/nonc"; cp "$work/ebin/wget" "$work/nonc/"
  st "$work/nonc" STUB_WGET_RC=0; rc=$?
  command -v nc >/dev/null 2>&1 && check "(host has its own nc; the missing-nc case is skipped)" 0 "" || \
    check "a missing nc fails the self-test (it cannot prove the boundary)" "$(tf [ $rc -ne 0 ])" "passed"
else
  check "the egress self-test behaves (script missing)" 1 "scripts/e2e/egress-selftest.sh does not exist"
fi

# ---- 2. the fixture pull --------------------------------------------------------------------------
mkdir -p "$work/dbin"
cat > "$work/dbin/docker" <<'STUB'
#!/usr/bin/env bash
printf 'docker %s\n' "$*" >> "$STUB_LOG"
case "$1" in
  login) cat > "$STUB_STDIN"; exit "${STUB_LOGIN_RC:-0}" ;;
  pull) exit "${STUB_PULL_RC:-0}" ;;
  tag) exit 0 ;;
esac
exit 0
STUB
chmod +x "$work/dbin/docker"
REF="registry.example.test/ai/birdcage-fixtures/example-image@sha256:$(printf '%064d' 1)"
TOKEN="fixture-token-not-real-123"
fp() { # fp [VAR=val...]
  : > "$work/dlog"; : > "$work/stdin"
  env -i PATH="$work/dbin:/usr/bin:/bin" HOME="$work" STUB_LOG="$work/dlog" STUB_STDIN="$work/stdin" "$@" \
    timeout 30 bash "$pull" example:pinned "$REF" >"$work/dout" 2>"$work/derr"
}
if [ -f "$pull" ]; then
  fp FIXTURE_REG_USER=deploy-user FIXTURE_REG_TOKEN="$TOKEN"; rc=$?
  check "with both variables set the pull succeeds" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 200 "$work/derr")"
  check "it logs in with the user and --password-stdin to the registry host" \
    "$(tf grep -qE '^docker login .*--username deploy-user .*--password-stdin .*registry\.example\.test$|^docker login .*--password-stdin .*--username deploy-user .*registry\.example\.test$' "$work/dlog")" "calls: $(tr '\n' ';' < "$work/dlog")"
  check "the token reaches docker on stdin" "$(tf bash -c '[ "$(cat "$1")" = "$2" ]' _ "$work/stdin" "$TOKEN")" "stdin: [$(cat "$work/stdin")]"
  check "the token is in no argument and not in any output" "$(tf bash -c '! grep -q "$2" "$1" "$3" "$4"' _ "$work/dlog" "$TOKEN" "$work/dout" "$work/derr")" "the token leaked"
  check "it pulls the digest reference and tags it" \
    "$(tf bash -c 'grep -qx "docker pull $2" "$1" || grep -qE "^docker pull (-q )?$2\$" "$1"; grep -q "^docker tag $2 example:pinned\$" "$1"' _ "$work/dlog" "$REF")" "calls: $(tr '\n' ';' < "$work/dlog")"
  check "the login comes before the pull" "$(tf bash -c '[ "$(grep -n "^docker login" "$1" | head -1 | cut -d: -f1)" -lt "$(grep -n "^docker pull" "$1" | head -1 | cut -d: -f1)" ]' _ "$work/dlog")" "wrong order"
  for case_ in "user empty:FIXTURE_REG_USER=:FIXTURE_REG_TOKEN=$TOKEN" "token empty:FIXTURE_REG_USER=u:FIXTURE_REG_TOKEN=" "both unset:A=1:B=2" "user unset:FIXTURE_REG_TOKEN=$TOKEN:B=2" "token unset:FIXTURE_REG_USER=u:B=2"; do
    label="${case_%%:*}"; rest="${case_#*:}"; v1="${rest%%:*}"; v2="${rest#*:}"
    fp "$v1" "$v2" CI_JOB_TOKEN=job-token-not-real CI_REGISTRY_PASSWORD=registry-pw-not-real CI_REGISTRY_USER=gitlab-ci-token; rc=$?
    check "$label: the pull exits non-zero" "$(tf [ $rc -ne 0 ])" "passed"
    check "$label: no docker call at all, so no job-token fallback" "$(tf bash -c '[ ! -s "$1" ]' _ "$work/dlog")" "calls: $(tr '\n' ';' < "$work/dlog")"
  done
  fp FIXTURE_REG_USER=u FIXTURE_REG_TOKEN="$TOKEN" STUB_LOGIN_RC=1; rc=$?
  check "a failed login exits non-zero" "$(tf [ $rc -ne 0 ])" "passed"
  check "a failed login is followed by no pull" "$(tf bash -c '! grep -q "^docker pull" "$1"' _ "$work/dlog")" "pulled after a failed login"
  fp FIXTURE_REG_USER=u FIXTURE_REG_TOKEN="$TOKEN" STUB_PULL_RC=1; rc=$?
  check "a failed pull exits non-zero" "$(tf [ $rc -ne 0 ])" "passed"
  fp FIXTURE_REG_USER=u FIXTURE_REG_TOKEN="$TOKEN" CI_JOB_TOKEN=job-token-not-real CI_REGISTRY_PASSWORD=registry-pw-not-real CI_REGISTRY_USER=gitlab-ci-token
  check "the job token and registry password are never used when the runner's are set" \
    "$(tf bash -c '! grep -qE "job-token-not-real|registry-pw-not-real|gitlab-ci-token" "$1" "$2"' _ "$work/dlog" "$work/stdin")" "a CI credential reached docker"
else
  check "the fixture pull behaves (script missing)" 1 "scripts/e2e/fixture-pull.sh does not exist"
fi
check "fixture-pull.sh never mentions the job token or the registry password" \
  "$(tf bash -c '[ -f "$1" ] && ! grep -qE "CI_JOB_TOKEN|CI_REGISTRY_PASSWORD|CI_REGISTRY_USER" "$1"' _ "$pull")" "mentions a CI credential (or the file is missing)"
check "fixture-pull.sh passes the token only through --password-stdin" \
  "$(tf bash -c '[ -f "$1" ] && grep -q -- "--password-stdin" "$1" && ! grep -qE -- "(-p|--password)[ =]" "$1"' _ "$pull")" "no --password-stdin, or a --password argument"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
