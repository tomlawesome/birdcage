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
#   3. scripts/e2e/egress-selftest.sh (no arguments; needs CI_SERVER_URL and
#      EGRESS_SELFTEST_IMAGE, a digest-pinned reference: `@sha256:<64 hex>`,
#      else it fails). Revised policy (runner design 2): the boundary drops
#      private ranges, and 192.0.2.1:80 is rejected at once with a TCP reset ("Connection refused").
#      It checks twice, in the job shell and inside dind:
#      - local: `curl -sS --noproxy '*' --max-time 3 http://192.0.2.1/` must
#        exit 7 AND its stderr (captured, 2>&1) must say "Connection refused"
#        (the marker is `reject with tcp reset`; an upstream router's ICMP
#        unreachable also gives exit 7, so exit 7 alone proves nothing), and
#        it must end within 3 s (it fails when the elapsed whole seconds reach
#        3). Exit 0, 28 (timeout), or exit 7 with "No route to host" or
#        "Couldn't connect" text, or any other code fails. EVERY curl in the
#        script (marker and server, local and in dind) carries `--noproxy '*'`,
#        so a set http_proxy or ALL_PROXY cannot turn a missing marker into a
#        pass. `curl ... "$CI_SERVER_URL"`
#        (any extra options) must exit 0; an empty CI_SERVER_URL fails;
#      - inside dind: `docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -sS --noproxy '*' ... http://192.0.2.1/`
#        (same rule: exit 7 and "Connection refused" on the captured stderr) and `docker run --rm "$EGRESS_SELFTEST_IMAGE"
#        curl ... "$CI_SERVER_URL"` (exit 0). The container's exit code is
#        curl's;
#      - exits 0 only when all four hold; a missing curl or docker fails;
#      - the only address literals are 192.0.2.1, and optionally 2001:db8::1
#        (an IPv6 marker, treated the same way); no netcat.
#      It is the first line of e2e:poisoner's script, before any
#      fixture-pull.sh, ci-ensure-image.sh or poisoner-stack.sh call, and
#      before_script holds none of those. The job sets EGRESS_SELFTEST_IMAGE
#      to a pinned docker.io name; before_script installs no netcat.
#   4. .gitlab-ci.yml: e2e:poisoner extends a new `.dind_isolated`, which has
#      the same image tag and digest as `.dind` (the cli image) and as
#      `.dind_service`'s dind service, with plain docker.io names, and
#      nothing named CI_IMAGE_CACHE_, --registry-mirror or --insecure-registry
#      in the job or anything it extends (so it extends neither `.dind` nor
#      `.dind_service`). The service keeps alias docker, DOCKER_HOST
#      tcp://docker:2375 and an empty DOCKER_TLS_CERTDIR.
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
print("NETCAT=%s" % any(re.search(r"apk +add.*(netcat|\bnc\b|busybox-extras)", x) for x in bs + sc))
v = (job.get("variables") or {}).get("EGRESS_SELFTEST_IMAGE") or ""
print("EGRESS_IMAGE=%s" % v)
PY
)"
check "the first script step is the isolation self-test" "$(tf grep -qE '^FIRST=.*scripts/e2e/egress-selftest\.sh' <<<"$order")" "$(grep ^FIRST <<<"$order")"
check "the job sets EGRESS_SELFTEST_IMAGE to the project-registry helper by its digest variable (#187)" "$(tf grep -qE '^EGRESS_IMAGE=\$\{?CI_REGISTRY_IMAGE\}?/[A-Za-z0-9._/-]+@\$\{?[A-Z_]*DIGEST\}?$' <<<"$order")" "$(grep ^EGRESS_IMAGE <<<"$order")"
check "the job installs no netcat" "$(tf grep -qx 'NETCAT=False' <<<"$order")" "apk adds netcat"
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
check "the self-test names the marker 192.0.2.1 and at most one drop address from the RFC 5737 ranges, no other IPv4 literal (#187)" \
  "$(tf bash -c '[ -f "$2" ] && grep -qw 192.0.2.1 <<<"$1" && [ "$(wc -w <<<"$1")" -le 2 ] && ! tr " " "\n" <<<"$1" | grep -vxE "|192\.0\.2\.1|192\.0\.2\.[2-9]|198\.51\.100\.[0-9]+|203\.0\.113\.[0-9]+" | grep -q .' _ "$lits" "$self")" "literals: [$lits]"
check "the self-test's only IPv6 literal, if any, is 2001:db8::1 (no localhost)" \
  "$(tf bash -c '[ -f "$1" ] && ! sed "s/2001:db8::1//g" "$1" | grep -qiE "([0-9a-f]{1,4}:){2,}[0-9a-f]{0,4}|\[::|::1|localhost"' _ "$self")" "another IPv6 literal or localhost"
check "the self-test probes with curl --max-time 3 on http://192.0.2.1/" "$(tf bash -c '[ -f "$1" ] && grep -qE "curl .*--max-time +3 .*http://192\.0\.2\.1/" "$1"' _ "$self")" "no curl --max-time 3 http://192.0.2.1/"
check "every curl in the self-test carries --noproxy '*' (and there are four of them)" \
  "$(tf bash -c '[ -f "$1" ] && c="$(grep -vE "^[[:space:]]*#" "$1" | grep -E "(^|[^a-z_-])curl .*--max-time")" && [ "$(wc -l <<<"$c")" -ge 4 ] && ! grep -vE -- "--noproxy +.\*." <<<"$c" | grep -q .' _ "$self")" "a curl without --noproxy '*' (or fewer than four curl calls)"
check "every curl in the self-test shows errors (-sS), so its stderr can be read" \
  "$(tf bash -c '[ -f "$1" ] && c="$(grep -vE "^[[:space:]]*#" "$1" | grep -E "(^|[^a-z_-])curl .*--max-time" | grep -E -- "192\.0\.2\.1|2001:db8")" && [ -n "$c" ] && ! grep -vE -- " -[a-zA-Z]*s[a-zA-Z]*S| -[a-zA-Z]*S[a-zA-Z]*s" <<<"$c" | grep -q .' _ "$self")" "a marker curl without -sS"
check "the self-test uses no netcat" "$(tf bash -c '[ -f "$1" ] && ! grep -qE "(^|[^a-z])(nc|ncat|netcat)( |$)|/dev/tcp" "$1"' _ "$self")" "uses nc or /dev/tcp"
check "the self-test runs the probes in dind with docker run --rm" "$(tf bash -c '[ -f "$1" ] && grep -qE "docker run --rm" "$1" && grep -q "EGRESS_SELFTEST_IMAGE" "$1"' _ "$self")" "no docker run --rm of EGRESS_SELFTEST_IMAGE"

# ---- 3. the egress self-test, behaviour -------------------------------------------------------------
mkdir -p "$work/ebin"
cat > "$work/ebin/curl" <<'STUB'
#!/usr/bin/env bash
printf 'curl %s\n' "$*" >> "$STUB_LOG"
case "$*" in
  *192.0.2.[2-9]*|*198.51.100.*|*203.0.113.*)
    [ "${STUB_DROP_RC:-28}" = 0 ] || printf '%s\n' "curl: (${STUB_DROP_RC:-28}) Failed to connect after 3001 ms: Connection timed out" >&2
    exit "${STUB_DROP_RC:-28}" ;;
  *192.0.2.1*|*2001:db8::1*)
    # a proxy in the environment answers for everything unless --noproxy '*'
    if [ -n "${http_proxy:-}${ALL_PROXY:-}${HTTP_PROXY:-}" ] && [[ "$*" != *"--noproxy"* ]]; then exit 0; fi
    [ -z "${STUB_MARK_DELAY:-}" ] || sleep "$STUB_MARK_DELAY"
    [ "${STUB_MARK_RC:-7}" = 0 ] || printf '%s\n' "curl: (${STUB_MARK_RC:-7}) ${STUB_MARK_MSG-Failed to connect to 192.0.2.1 port 80 after 0 ms: Connection refused}" >&2
    exit "${STUB_MARK_RC:-7}" ;;
  *registry.example.test*) exit "${STUB_REG_RC:-0}" ;;
  *) exit "${STUB_SRV_RC:-0}" ;;
esac
STUB
cat > "$work/ebin/docker" <<'STUB'
#!/usr/bin/env bash
printf 'docker %s\n' "$*" >> "$STUB_LOG"
[ "$1" = run ] || exit 0
case "$*" in
  *192.0.2.[2-9]*|*198.51.100.*|*203.0.113.*)
    [ "${STUB_DDROP_RC:-28}" = 0 ] || printf '%s\n' "curl: (${STUB_DDROP_RC:-28}) Failed to connect after 3001 ms: Connection timed out" >&2
    exit "${STUB_DDROP_RC:-28}" ;;
  *192.0.2.1*|*2001:db8::1*)
    if [ -n "${STUB_PROXY_IN_CONTAINER:-}" ] && [[ "$*" != *"--noproxy"* ]]; then exit 0; fi
    [ "${STUB_DMARK_RC:-7}" = 0 ] || printf '%s\n' "curl: (${STUB_DMARK_RC:-7}) ${STUB_DMARK_MSG-Failed to connect to 192.0.2.1 port 80 after 0 ms: Connection refused}" >&2
    exit "${STUB_DMARK_RC:-7}" ;;
  *registry.example.test*) exit "${STUB_DREG_RC:-0}" ;;
  *) exit "${STUB_DSRV_RC:-0}" ;;
esac
STUB
chmod +x "$work/ebin/curl" "$work/ebin/docker"
PROBE_REF="docker.io/library/alpine@sha256:$(printf '%064d' 2)"
st() { # st <path-dir> [VAR=val...]
  local d="$1"; shift
  : > "$work/elog"
  env -i PATH="$d:/usr/bin:/bin" HOME="$work" STUB_LOG="$work/elog" CI_SERVER_URL="https://gitlab.example.test" CI_REGISTRY="registry.example.test" EGRESS_SELFTEST_IMAGE="$PROBE_REF" "$@" \
    timeout 30 bash "$self" >"$work/eout" 2>"$work/eerr"
}
if [ -f "$self" ]; then
  st "$work/ebin"; rc=$?
  check "marker refused, a drop address timing out, server and registry reachable, in the shell and in dind: passes" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 200 "$work/eerr")"
  check "it probed 192.0.2.1 and the server URL locally and in dind, with docker run --rm and the pinned image" \
    "$(tf bash -c 'grep -c "^curl .*192\.0\.2\.1/" "$1" | grep -qx 1 && grep -c "^curl .*https://gitlab\.example\.test" "$1" | grep -qx 1 && grep -E "^docker run --rm " "$1" | grep -c "$2" | grep -qE "^[2-9]$" && grep -E "^docker run --rm " "$1" | grep -q "192\.0\.2\.1" && grep -E "^docker run --rm " "$1" | grep -q "https://gitlab\.example\.test"' _ "$work/elog" "$PROBE_REF")" "calls: $(tr '\n' ';' < "$work/elog")"
  check "the local marker probe uses --max-time 3" "$(tf bash -c 'grep "^curl .*192\.0\.2\.1/" "$1" | grep -qE -- "--max-time +3"' _ "$work/elog")" "calls: $(tr '\n' ';' < "$work/elog")"
  check "no address other than the marker, one RFC 5737 drop address, the server and the registry is probed" \
    "$(tf bash -c '! grep -oE "([0-9]{1,3}\.){3}[0-9]{1,3}" "$1" | grep -vxE "192\.0\.2\.[1-9]|198\.51\.100\.[0-9]+|203\.0\.113\.[0-9]+" | grep -q . && [ "$(grep -oE "([0-9]{1,3}\.){3}[0-9]{1,3}" "$1" | sort -u | wc -l)" -le 2 ]' _ "$work/elog")" "calls: $(tr '\n' ';' < "$work/elog")"
  for rc7 in 0 28 6 1 56; do
    st "$work/ebin" STUB_MARK_RC="$rc7"; rc=$?
    check "a local marker probe exiting $rc7 (not 7) fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
    st "$work/ebin" STUB_DMARK_RC="$rc7"; rc=$?
    check "a marker probe inside dind exiting $rc7 (not 7) fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
  done
  # #258 D-F2: curl 8.x prints this for a refused connect, not "Connection refused"
  # curl 8.x with -v: the errno is on a "* connect to ... failed:" line, then the final line
  V8='* connect to 192.0.2.1 port 80 from 192.0.2.9 port 40000 failed: '
  RC8="${V8}Connection refused"$'\n'"curl: (7) Failed to connect to 192.0.2.1 port 80 after 0 ms: Could not connect to server"
  st "$work/ebin" STUB_MARK_MSG="$RC8"; rc=$?
  check "a local marker probe with curl 8.x wording ('Could not connect to server') passes" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 200 "$work/eerr")"
  st "$work/ebin" STUB_DMARK_MSG="$RC8"; rc=$?
  check "a dind marker probe with curl 8.x wording ('Could not connect to server') passes" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 200 "$work/eerr")"
  # an OUTPUT drop (not the tcp-reset reject) makes connect() fail at once with EPERM: exit 7, same final line
  for why in "Permission denied" "Operation not permitted"; do
    EP="${V8}${why}"$'\n'"curl: (7) Failed to connect to 192.0.2.1 port 80 after 0 ms: Could not connect to server"
    st "$work/ebin" STUB_MARK_MSG="$EP"; rc=$?
    check "a local marker probe that exits 7 with 'failed: $why' (no 'Connection refused') fails" "$(tf [ $rc -ne 0 ])" "passed"
    st "$work/ebin" STUB_DMARK_MSG="$EP"; rc=$?
    check "a dind marker probe that exits 7 with 'failed: $why' (no 'Connection refused') fails" "$(tf [ $rc -ne 0 ])" "passed"
  done
  NR="Failed to connect to 192.0.2.1 port 80 after 1 ms: No route to host"
  CC="Couldn't connect to server"
  st "$work/ebin" STUB_MARK_MSG="curl: (7) $NR"; rc=$?
  check "a local marker probe that exits 7 with 'No route to host' fails (upstream ICMP, not our reset)" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" STUB_DMARK_MSG="curl: (7) $NR"; rc=$?
  check "a dind marker probe that exits 7 with 'No route to host' fails" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" STUB_MARK_MSG="$CC"; rc=$?
  check "a local marker probe that exits 7 with \"Couldn't connect\" fails" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" STUB_DMARK_MSG="$CC"; rc=$?
  check "a dind marker probe that exits 7 with \"Couldn't connect\" fails" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" STUB_MARK_RC=28 STUB_MARK_MSG="curl: (28) Connection timed out after 3001 milliseconds"; rc=$?
  check "a local marker probe that times out (28) fails" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" STUB_MARK_MSG=; rc=$?
  check "a local marker probe that exits 7 with no message fails" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" http_proxy=http://proxy.example.test:3128 ALL_PROXY=http://proxy.example.test:3128 HTTP_PROXY=http://proxy.example.test:3128 STUB_PROXY_IN_CONTAINER=1; rc=$?
  check "proxy variables in the environment do not turn the marker into a pass" "$(tf [ $rc -eq 0 ])" "rc $rc: a proxy answered for the marker: $(head -c 200 "$work/eerr")"
  check "every curl call, local and in dind, carries --noproxy '*' and -sS" \
    "$(tf bash -c '[ "$(grep -E "^(curl|docker run)" "$1" | grep -c "curl")" -ge 4 ] && ! grep -E "^(curl|docker run)" "$1" | grep -vE -- "--noproxy +.?\*.?( |$)" | grep -q . && ! grep -E "^(curl|docker run)" "$1" | grep -vE -- " -[a-zA-Z]*s[a-zA-Z]*S| -[a-zA-Z]*S[a-zA-Z]*s" | grep -q .' _ "$work/elog")" "calls: $(tr '\n' ';' < "$work/elog")"
  st "$work/ebin" STUB_MARK_RC=0
  check "...and a failure says the isolation is broken or the boundary is not loaded" "$(tf bash -c 'grep -qiE "isolat|boundary" "$1" "$2"' _ "$work/eerr" "$work/eout")" "stderr: $(head -c 200 "$work/eerr")"
  st "$work/ebin" STUB_SRV_RC=6; rc=$?
  check "an unreachable GitLab from the shell fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" STUB_DSRV_RC=6; rc=$?
  check "an unreachable GitLab from inside dind fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" CI_SERVER_URL=; rc=$?
  check "an empty CI_SERVER_URL fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" EGRESS_SELFTEST_IMAGE=; rc=$?
  check "no EGRESS_SELFTEST_IMAGE fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" EGRESS_SELFTEST_IMAGE=docker.io/library/alpine:3; rc=$?
  check "an unpinned EGRESS_SELFTEST_IMAGE (a tag) fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"
  st "$work/ebin" STUB_MARK_DELAY=3; rc=$?
  check "a marker answer of 7 that takes 3 s fails the self-test (it must be immediate)" "$(tf [ $rc -ne 0 ])" "passed"
  SECONDS=0; st "$work/ebin"; el=$SECONDS
  check "the passing case itself is quick" "$(tf [ "$el" -le 2 ])" "took ${el}s"
  mkdir -p "$work/nocurl"; cp "$work/ebin/docker" "$work/nocurl/"
  if command -v curl >/dev/null 2>&1; then check "(host has its own curl; the missing-curl case is skipped)" 0 ""
  else st "$work/nocurl"; rc=$?; check "a missing curl fails the self-test" "$(tf [ $rc -ne 0 ])" "passed"; fi
else
  check "the egress self-test behaves (script missing)" 1 "scripts/e2e/egress-selftest.sh does not exist"
fi

# ---- 4. .dind_isolated -------------------------------------------------------------------------------------
iso="$(python3 -I - "$ci" <<'PY'
import sys, re, json, yaml
class L(yaml.SafeLoader): pass
L.add_multi_constructor("!", lambda l, s, n: None)
doc = yaml.load(open(sys.argv[1]), Loader=L)
job = doc.get("e2e:poisoner") or {}
ext = job.get("extends"); ext = [ext] if isinstance(ext, str) else list(ext or [])
print("EXTENDS=%s" % ",".join(ext))
chain, todo = [], list(ext)
while todo:
    n = todo.pop(0)
    if n in chain: continue
    chain.append(n)
    e = (doc.get(n) or {}).get("extends") if isinstance(doc.get(n), dict) else None
    todo += [e] if isinstance(e, str) else list(e or [])
print("CHAIN=%s" % ",".join(chain))
blob = json.dumps([job] + [doc.get(n) for n in chain], default=str)
print("CACHE=%s" % bool(re.search(r"CI_IMAGE_CACHE_|registry-mirror|insecure-registry", blob)))
t = doc.get(".dind_isolated") or {}
d = doc.get(".dind") or {}
ds = doc.get(".dind_service") or {}
img = lambda x: ((x.get("image") or {}).get("name") if isinstance(x.get("image"), dict) else x.get("image")) or ""
svc = lambda x: ((x.get("services") or [{}])[0] or {}).get("name", "") if isinstance(x.get("services"), list) and x.get("services") else ""
dig = lambda n: (re.findall(r"sha256:[0-9a-f]{64}", n) or [""])[0]
tblob = json.dumps(t, default=str)
print("T_NODOCKERIO=%s" % ("docker.io" not in tblob))
lit = re.compile(r"^\$\{?CI_REGISTRY_IMAGE\}?/isolated/(cli|dind)@sha256:[0-9a-f]{64}$")
print("IMG_LIT=%s" % bool(lit.match(img(t)) and "$" not in img(t).split("@", 1)[1]))
print("SVC_LIT=%s" % bool(lit.match(svc(t)) and "$" not in svc(t).split("@", 1)[1]))
def jb(n): return json.dumps(doc.get(n) or {}, default=str)
bb, bi, ep = jb("build:isolated-base"), jb("build:isolated-images"), doc.get("e2e:poisoner") or {}
print("BASE_EXISTS=%s" % bool(doc.get("build:isolated-base")))
print("SRC_CLI=%s" % (bool(dig(img(d))) and dig(img(d)) in bb))
print("SRC_DIND=%s" % (bool(dig(svc(ds))) and dig(svc(ds)) in bb))
print("BASE_MANUAL=%s" % ((doc.get("build:isolated-base") or {}).get("when") == "manual" or "manual" in bb))
print("BASE_NOTAG=%s" % ("responder-isolated" not in bb))
print("BASE_NODOTENV=%s" % ("dotenv" not in bb))
print("IMAGES_NOCLI=%s" % ("29.6.2-cli" not in bi and not (dig(img(d)) and dig(img(d)) in bi) and not (dig(svc(ds)) and dig(svc(ds)) in bi)))
nd = ep.get("needs") or []
print("POIS_NOBASE=%s" % ("build:isolated-base" not in json.dumps(nd, default=str)))
s0 = (t.get("services") or [{}])[0] if isinstance(t.get("services"), list) and t.get("services") else {}
print("ALIAS=%s" % s0.get("alias"))
vars_ = {}
for n in ["e2e:poisoner"] + ["x"]:
    pass
tv = t.get("variables") or {}
print("DOCKER_HOST=%s" % tv.get("DOCKER_HOST"))
print("TLS=%r" % tv.get("DOCKER_TLS_CERTDIR"))
print("TAGS=%s" % json.dumps(t.get("tags")))
PY
)"
check "e2e:poisoner extends .dind_isolated" "$(tf grep -qx 'EXTENDS=.dind_isolated' <<<"$iso")" "$(grep ^EXTENDS <<<"$iso")"
check "...and neither .dind nor .dind_service is in its extends chain" "$(tf bash -c '! grep ^CHAIN= <<<"$1" | grep -qE "(=|,)\.dind(_service)?(,|$)"' _ "$iso")" "$(grep ^CHAIN <<<"$iso")"
check "nothing in the job or its templates names CI_IMAGE_CACHE_, --registry-mirror or --insecure-registry" "$(tf grep -qx 'CACHE=False' <<<"$iso")" "a cache or mirror setting is inherited"
check ".dind_isolated names no docker.io image anywhere (#187)" "$(tf grep -qx 'T_NODOCKERIO=True' <<<"$iso")" "docker.io is named"
check ".dind_isolated's cli image is \$CI_REGISTRY_IMAGE/isolated/cli@ a literal sha256 digest, no variable (#187)" "$(tf grep -qx 'IMG_LIT=True' <<<"$iso")" "not a literal digest"
check ".dind_isolated's dind service is \$CI_REGISTRY_IMAGE/isolated/dind@ a literal sha256 digest, no variable (#187)" "$(tf grep -qx 'SVC_LIT=True' <<<"$iso")" "not a literal digest"
check "a build:isolated-base job exists (#187)" "$(tf grep -qx 'BASE_EXISTS=True' <<<"$iso")" "missing"
check "build:isolated-base builds its cli image FROM .dind's pinned digest (#187)" "$(tf grep -qx 'SRC_CLI=True' <<<"$iso")" "digest of .dind not used"
check "build:isolated-base mirrors .dind_service's pinned digest (#187)" "$(tf grep -qx 'SRC_DIND=True' <<<"$iso")" "digest of .dind_service not used"
check "build:isolated-base is manual, off the responder-isolated tag, with no dotenv report (#187)" "$(tf bash -c 'grep -qx BASE_MANUAL=True <<<"$1" && grep -qx BASE_NOTAG=True <<<"$1" && grep -qx BASE_NODOTENV=True <<<"$1"' _ "$iso")" "$(grep ^BASE_ <<<"$iso" | tr '\n' ' ')"
check "build:isolated-images builds only the helper: no docker cli or dind digest (#187)" "$(tf grep -qx 'IMAGES_NOCLI=True' <<<"$iso")" "still builds the cli or dind image"
check "e2e:poisoner does not need build:isolated-base (#187)" "$(tf grep -qx 'POIS_NOBASE=True' <<<"$iso")" "needs it"
check ".dind_isolated keeps alias docker, DOCKER_HOST and an empty DOCKER_TLS_CERTDIR" \
  "$(tf bash -c 'grep -qx "ALIAS=docker" <<<"$1" && grep -qx "DOCKER_HOST=tcp://docker:2375" <<<"$1" && grep -qE "^TLS=(.. *|\x27\x27)$" <<<"$1"' _ "$iso")" "$(grep -E '^(ALIAS|DOCKER_HOST|TLS)' <<<"$iso" | tr '\n' ' ')"
check ".dind_isolated is not on the shared docker runner tag" "$(tf bash -c '! grep ^TAGS= <<<"$1" | grep -q "\"docker\""' _ "$iso")" "carries the docker tag"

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
REF="registry.example.test/group/example-image@sha256:$(printf '%064d' 1)"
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
# ---- 2b. the fixture pull has a docker config of its own (#274) -----------------------------------
mkdir -p "$work/ebin"
cat > "$work/ebin/docker" <<'STUB'
#!/usr/bin/env bash
case "$1" in login|pull)
  if [ "${DOCKER_AUTH_CONFIG+set}" = set ]; then a=set; else a=unset; fi
  if [ -d "${DOCKER_CONFIG:-}" ]; then e=yes; else e=no; fi
  printf '%s auth=%s cfg=%s exists=%s\n' "$1" "$a" "${DOCKER_CONFIG:-}" "$e" >> "$STUB_ENVLOG" ;;
esac
case "$1" in
  login) cat >/dev/null; exit "${STUB_LOGIN_RC:-0}" ;;
  pull) exit "${STUB_PULL_RC:-0}" ;;
esac
exit 0
STUB
chmod +x "$work/ebin/docker"
CALLER_CFG="$work/caller-docker-config"; mkdir -p "$CALLER_CFG"
ep() { # ep [VAR=val...]: caller exports DOCKER_AUTH_CONFIG and its own DOCKER_CONFIG
  : > "$work/envlog"
  env -i PATH="$work/ebin:/usr/bin:/bin" HOME="$work" STUB_ENVLOG="$work/envlog" \
    DOCKER_AUTH_CONFIG='{"auths":{}}' DOCKER_CONFIG="$CALLER_CFG" \
    FIXTURE_REG_USER=u FIXTURE_REG_TOKEN="$TOKEN" "$@" \
    timeout 30 bash "$pull" example:pinned "$REF" >"$work/eout" 2>"$work/eerr"
}
if [ -f "$pull" ]; then
  for mode in pass fail; do
    if [ $mode = fail ]; then ep STUB_PULL_RC=1; else ep; fi; rc=$?
    log="$(cat "$work/envlog")"
    check "$mode: DOCKER_AUTH_CONFIG is unset at docker login and at docker pull" \
      "$(tf bash -c 'grep -q "^login auth=unset" "$1" && grep -q "^pull auth=unset" "$1"' _ "$work/envlog")" "saw: $(tr '\n' ';' <<<"$log" | cut -c1-200)"
    cfg="$(sed -n 's/^pull .* cfg=\(.*\) exists=.*/\1/p' "$work/envlog" | head -1)"
    lcfg="$(sed -n 's/^login .* cfg=\(.*\) exists=.*/\1/p' "$work/envlog" | head -1)"
    check "$mode: DOCKER_CONFIG is a directory that exists during login and pull" \
      "$(tf bash -c 'grep -q "^login .* exists=yes" "$1" && grep -q "^pull .* exists=yes" "$1"' _ "$work/envlog")" "saw: $(tr '\n' ';' <<<"$log" | cut -c1-200)"
    check "$mode: DOCKER_CONFIG is neither the caller's nor ~/.docker, and is the same for login and pull" \
      "$(tf bash -c '[ -n "$1" ] && [ "$1" = "$2" ] && [ "$1" != "$3" ] && [ "$1" != "$4/.docker" ]' _ "$cfg" "$lcfg" "$CALLER_CFG" "$work")" "login cfg [$lcfg] pull cfg [$cfg]"
    check "$mode: the temporary DOCKER_CONFIG no longer exists after the script exits" \
      "$(tf bash -c '[ -n "$1" ] && [ ! -e "$1" ]' _ "$cfg")" "still there: [$cfg]"
  done
  check "the caller's own DOCKER_CONFIG directory is left in place" "$(tf [ -d "$CALLER_CFG" ])" "removed"
  ep STUB_PULL_RC=1; rc=$?
  check "a failed pull still exits non-zero (#274)" "$(tf [ $rc -ne 0 ])" "passed"
  check "a failed pull's stderr names the fixture deploy token as the credential used" \
    "$(tf grep -qiE 'fixture deploy token|fixture-deploy-token' "$work/eerr")" "stderr: $(head -c 200 "$work/eerr")"
else
  check "the fixture pull's own docker config (script missing)" 1 "scripts/e2e/fixture-pull.sh does not exist"
fi
check "fixture-pull.sh never mentions the job token or the registry password" \
  "$(tf bash -c '[ -f "$1" ] && ! grep -qE "CI_JOB_TOKEN|CI_REGISTRY_PASSWORD|CI_REGISTRY_USER" "$1"' _ "$pull")" "mentions a CI credential (or the file is missing)"
check "fixture-pull.sh passes the token only through --password-stdin" \
  "$(tf bash -c '[ -f "$1" ] && grep -q -- "--password-stdin" "$1" && ! grep -qE -- "(-p|--password)[ =]" "$1"' _ "$pull")" "no --password-stdin, or a --password argument"

# ---- 3b. the egress self-test, registry-only runner (#187, owner 2026-11-26) ------------------------
# The runner's firewall allows only GitLab, its registry and the resolver. The
# self-test must pass ONLY when: the marker 192.0.2.1:80 is refused at once; a
# second documentation address (RFC 5737, not the marker) on 443 is DROPPED
# (curl exits 28, timed out: a refusal or any answer fails, because something
# would then be answering for an address that must go nowhere); and both the
# server ($CI_SERVER_URL) and the registry ($CI_REGISTRY) answer. Each of
# marker and drop address is exercised in the four outcomes reject / drop /
# answer / other failure; and a registry that does not answer must fail. All of
# it in the shell and in dind. The stubs below print real curl 8.x wording.
mkdir -p "$work/rbin"
cat > "$work/rbin/probe" <<'STUB'
#!/usr/bin/env bash
# probe <args of a curl command line>: behaves per the STUB_* mode of the address in it
args="$*"
printf '%s\n' "$args" >> "$STUB_LOG"
mode=ok
case "$args" in
  *192.0.2.1[/:\ ]*|*192.0.2.1) mode="${STUB_MARK:-reject}"; addr=192.0.2.1; port=80 ;;
  *registry.example.test*) mode="${STUB_REG:-ok}"; addr=registry.example.test; port=443 ;;
  *gitlab.example.test*) mode="${STUB_SRV:-ok}"; addr=gitlab.example.test; port=443 ;;
  *192.0.2.[2-9]*|*198.51.100.*|*203.0.113.*)
    mode="${STUB_DROP:-timeout}"; addr="$(grep -oE '(192\.0\.2\.[2-9]|198\.51\.100\.[0-9]+|203\.0\.113\.[0-9]+)' <<< "$args" | head -1)"; port=443 ;;
  *) mode=ok ;;
esac
case "$mode" in
  reject)  printf '* connect to %s port %s from 192.0.2.99 port 40000 failed: Connection refused\ncurl: (7) Failed to connect to %s port %s after 0 ms: Could not connect to server\n' "$addr" "$port" "$addr" "$port" >&2; exit 7 ;;
  timeout) printf '* connect to %s port %s failed: Connection timed out\ncurl: (28) Failed to connect to %s port %s after 3001 ms: Timeout was reached\n' "$addr" "$port" "$addr" "$port" >&2; exit 28 ;;
  answer|ok) exit 0 ;;
  other)   printf 'curl: (6) Could not resolve host: %s\n' "$addr" >&2; exit 6 ;;
esac
exit 0
STUB
printf '#!/usr/bin/env bash\nexec "$(dirname "$0")/probe" "$@"\n' > "$work/rbin/curl"
printf '#!/usr/bin/env bash\n[ "$1" = run ] || exit 0\nexec "$(dirname "$0")/probe" "$@"\n' > "$work/rbin/docker"
chmod +x "$work/rbin/probe" "$work/rbin/curl" "$work/rbin/docker"
rst() { # rst [VAR=val...]
  : > "$work/rlog"
  env -i PATH="$work/rbin:/usr/bin:/bin" HOME="$work" STUB_LOG="$work/rlog" CI_SERVER_URL="https://gitlab.example.test" CI_REGISTRY="registry.example.test" \
    EGRESS_SELFTEST_IMAGE="$PROBE_REF" "$@" timeout 30 bash "$self" >"$work/reout" 2>"$work/reerr"
}
if [ -f "$self" ]; then
  rst; rc=$?
  check "registry-only: marker refused, a second documentation address dropped, server and registry answering: passes" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 250 "$work/reerr")"
  check "...it probed the marker, a second documentation address, the server and the registry" \
    "$(tf bash -c 'grep -q "192\.0\.2\.1" "$1" && grep -qE "(192\.0\.2\.[2-9]|198\.51\.100\.|203\.0\.113\.)" "$1" && grep -q "gitlab\.example\.test" "$1" && grep -q "registry\.example\.test" "$1"' _ "$work/rlog")" "calls: $(tr '\n' ';' < "$work/rlog")"
  check "...the drop address is probed on 443" "$(tf bash -c 'grep -E "(192\.0\.2\.[2-9]|198\.51\.100\.|203\.0\.113\.)" "$1" | grep -q 443' _ "$work/rlog")" "calls: $(tr '\n' ';' < "$work/rlog")"
  for outcome in timeout answer other; do
    rst STUB_MARK="$outcome"; rc=$?
    check "registry-only: a marker that gives '$outcome' instead of a refusal fails" "$(tf [ $rc -ne 0 ])" "passed"
  done
  for outcome in reject answer other; do
    rst STUB_DROP="$outcome"; rc=$?
    check "registry-only: a second documentation address that gives '$outcome' instead of a drop fails" "$(tf [ $rc -ne 0 ])" "passed"
  done
  rst STUB_REG=other; rc=$?
  check "registry-only: a registry that does not answer fails" "$(tf [ $rc -ne 0 ])" "passed"
  check "...and says so (names the registry)" "$(tf bash -c 'grep -qi registry "$1" "$2"' _ "$work/reerr" "$work/reout")" "stderr: $(head -c 200 "$work/reerr")"
  rst STUB_SRV=other; rc=$?
  check "registry-only: a server that does not answer fails" "$(tf [ $rc -ne 0 ])" "passed"
  rst CI_REGISTRY=; rc=$?
  check "registry-only: an empty CI_REGISTRY fails (no registry to prove)" "$(tf [ $rc -ne 0 ])" "passed"
fi

# ---- 3c. the marker probe reads curl 8's failed-connect line (#268) --------------------------------
# curl 8 prints "Failed to connect to 192.0.2.1:80", curl 7 "... 192.0.2.1 port 80". The probe accepts
# exactly those two forms; the other checks (exit 7, under 3 s, "Connection refused", no
# no route / unreachable / timed out) stay. A refusal shows curl's own failure lines (those with
# connect, refused, route, unreach, permitted or timed out), any IPv4 address other than 192.0.2.1
# and 192.0.2.2 replaced by <ip>. Private fixture addresses are built at run time.
mkdir -p "$work/mbin"
cat > "$work/mbin/curl" <<'STUB'
#!/usr/bin/env bash
case "$*" in
  *192.0.2.1*) cat "$STUB_OUT" >&2; exit "${STUB_RC:-7}" ;;
  *192.0.2.2*) exit 28 ;;
esac
exit 0
STUB
printf '#!/usr/bin/env bash\n[ "$1" = run ] || exit 0\nshift 2\nexec "$(dirname "$0")/curl" "$@"\n' > "$work/mbin/docker"
chmod +x "$work/mbin/curl" "$work/mbin/docker"
priv="$(printf '%s.%s.%s.%s' 172 17 0 2)"
priv2="$(printf '%s.%s.%s.%s' 10 20 30 40)"
mout() { # mout <hostport> <addr-form-of-from> [connect-line-extra]: curl 8 -v output with the given target
  printf '* connect to 192.0.2.1 port 80 from %s port 49682 failed: Connection refused\n* Failed to connect to %s after 3 ms: Could not connect to server\ncurl: (7) Failed to connect to %s after 3 ms: Could not connect to server\n' "$priv" "$1" "$1"
}
mt() { # mt [VAR=val...]: run the self-test against $work/mout
  env -i PATH="$work/mbin:/usr/bin:/bin" HOME="$work" STUB_OUT="$work/mout" CI_SERVER_URL="https://gitlab.example.test" CI_REGISTRY="registry.example.test" \
    EGRESS_SELFTEST_IMAGE="$PROBE_REF" "$@" timeout 30 bash "$self" >"$work/mtout" 2>"$work/mterr"
}
if [ -f "$self" ]; then
  mout "192.0.2.1:80" > "$work/mout"; mt; rc=$?
  check "#268: curl 8's 'Failed to connect to 192.0.2.1:80' line passes" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 250 "$work/mterr")"
  mout "192.0.2.1 port 80" > "$work/mout"; mt; rc=$?
  check "#268: curl 7's 'Failed to connect to 192.0.2.1 port 80' line still passes" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 250 "$work/mterr")"
  for bad in "192.0.2.1:8080" "192.0.2.10:80" "192.0.2.1 port 8080" "192.0.2.10 port 80" "198.51.100.1:80"; do
    mout "$bad" > "$work/mout"; mt; rc=$?
    check "#268: a failed connect to '$bad' fails" "$(tf [ $rc -ne 0 ])" "passed"
  done
  mout "192.0.2.1:80" | grep -v 'Connection refused' > "$work/mout"; mt; rc=$?
  check "#268: no 'Connection refused' fails" "$(tf [ $rc -ne 0 ])" "passed"
  printf '* connect to 192.0.2.1 port 80 failed: Connection timed out\ncurl: (28) Failed to connect to 192.0.2.1:80 after 3001 ms: Timeout was reached\n' > "$work/mout"; STUB_RC=28 mt STUB_RC=28; rc=$?
  check "#268: exit 28 with 'timed out' fails" "$(tf [ $rc -ne 0 ])" "passed"
  mout "192.0.2.1:80" > "$work/mout"; mt STUB_RC=6; rc=$?
  check "#268: a refusal text with exit 6 fails" "$(tf [ $rc -ne 0 ])" "passed"
  { mout "192.0.2.1:80"; echo "* No route to host"; } > "$work/mout"; mt; rc=$?
  check "#268: 'no route' in the output fails" "$(tf [ $rc -ne 0 ])" "passed"
  { mout "192.0.2.1:80"; echo "* Network is UNREACHABLE"; } > "$work/mout"; mt; rc=$?
  check "#268: 'unreachable' in the output fails" "$(tf [ $rc -ne 0 ])" "passed"
  # the failure message
  { mout "192.0.2.1:8080"; printf '* Trying %s:8080...\n* connect via 192.0.2.2 and %s\nunrelated line without keyword %s\n' "$priv" "$priv2" "$priv2"; } > "$work/mout"; mt; rc=$?
  check "#268: a wrong-port refusal fails and shows curl's refused line" "$(tf bash -c '[ "$1" -ne 0 ] && grep -q "Connection refused" "$2"' _ "$rc" "$work/mterr")" "rc $rc: $(head -c 300 "$work/mterr")"
  check "#268: the failure message shows <ip> for the private address and keeps 192.0.2.1" "$(tf bash -c 'grep -q "<ip>" "$1" && grep -q "192\.0\.2\.1" "$1"' _ "$work/mterr")" "stderr: $(head -c 300 "$work/mterr")"
  check "#268: the failure message shows neither private address" "$(tf bash -c '! grep -qF -e "$2" -e "$3" "$1"' _ "$work/mterr" "$priv" "$priv2")" "stderr: $(head -c 300 "$work/mterr")"
  check "#268: the failure message shows the failed-connect line" "$(tf grep -qi 'failed to connect' "$work/mterr")" "stderr: $(head -c 300 "$work/mterr")"
  check "#268: lines with none of the keywords are left out of the failure message" "$(tf bash -c '! grep -q "unrelated line" "$1"' _ "$work/mterr")" "stderr: $(head -c 300 "$work/mterr")"
  check "#268: 192.0.2.2 is kept as written in the failure message" "$(tf grep -q '192\.0\.2\.2' "$work/mterr")" "stderr: $(head -c 300 "$work/mterr")"
  # #267: a marker timeout means the final drop is not skuid-qualified and eats the kernel's reset
  printf '* connect to 192.0.2.1 port 80 failed: Connection timed out\ncurl: (28) Failed to connect to 192.0.2.1:80 after 3001 ms: Timeout was reached\n' > "$work/mout"; mt STUB_RC=28; rc=$?
  check "#267: a marker timeout (exit 28) fails and the message names 'meta skuid' and docs/testing.md" "$(tf bash -c '[ "$1" -ne 0 ] && grep -qF "meta skuid" "$2" && grep -qF "docs/testing.md" "$2"' _ "$rc" "$work/mterr")" "rc $rc: $(head -c 300 "$work/mterr")"
  printf 'curl: (6) Could not resolve host: 192.0.2.1\n' > "$work/mout"; mt STUB_RC=6; rc=$?
  check "#267: another marker failure (exit 6) fails without the 'meta skuid' hint" "$(tf bash -c '[ "$1" -ne 0 ] && ! grep -qF "meta skuid" "$2"' _ "$rc" "$work/mterr")" "rc $rc: $(head -c 300 "$work/mterr")"
fi

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
