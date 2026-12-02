#!/usr/bin/env bash
# egress-selftest.sh -- the first step of e2e:poisoner (#187, owner 102 and
# 2026-11-26). Responder runs only under the dedicated runner user, whose
# firewall (rules on the nft output hook, each matching `meta skuid` of that
# user) lets through only the GitLab host and its registry on 443 and the
# host's DNS resolver, and drops everything else. A marker rule
# (meta skuid <user> ip daddr 192.0.2.1 tcp dport 80 reject with tcp reset;
# RFC 5737 TEST-NET-1, never on a real network) rejects at once, which proves
# the rules are loaded without sending a packet anywhere. This checks, in the
# job shell and again inside dind:
#   - curl to http://192.0.2.1/ exits 7 at once with a failed connect to
#     192.0.2.1 port 80 (curl 7) or 192.0.2.1:80 (curl 8) and "Connection
#     refused" (the rule rejects with a tcp reset), not a timeout, a routing error or a drop;
#   - curl to https://192.0.2.2:443/ (a second documentation address, on the
#     port GitLab is allowed) is dropped: curl exits 28, timed out. A refusal
#     or any answer fails, because something would then be answering for an
#     address that must go nowhere;
#   - curl to $CI_SERVER_URL and to https://$CI_REGISTRY/v2/ exits 0.
# Anything else stops the job before a fixture is pulled. The probe image is
# $EGRESS_SELFTEST_IMAGE, the helper image from this project's registry,
# pinned by digest, which has curl.
set -uo pipefail

fail() { echo "egress-selftest: $1" >&2; exit 1; }

command -v curl >/dev/null 2>&1 || fail "curl is missing, so the isolation boundary cannot be proved; refusing"
command -v docker >/dev/null 2>&1 || fail "docker is missing, so the boundary inside dind cannot be proved; refusing"
[ -n "${CI_SERVER_URL:-}" ] || fail "CI_SERVER_URL is empty; refusing"
[ -n "${CI_REGISTRY:-}" ] || fail "CI_REGISTRY is empty, so the registry cannot be proved reachable; refusing"
case "${EGRESS_SELFTEST_IMAGE:-}" in
  *@sha256:????????????????????????????????????????????????????????????????) ;;
  *) fail "EGRESS_SELFTEST_IMAGE must be a digest-pinned image (name@sha256:<64 hex>); refusing" ;;
esac

# probe_marker <where> <command...> -- the marker rule (ip daddr 192.0.2.1
# tcp dport 80 reject with tcp reset) answers at once, so curl must exit 7
# (couldn't connect) within 3 seconds, with its own failed-connect line and
# "Connection refused", the errno of the tcp reset: curl 7.x prints it in
# that final line, curl 8.x (which ends with "Could not connect to server")
# only in -v's "* connect to ... failed: Connection refused" (#258). The
# failed-connect line is "Failed to connect to 192.0.2.1 port 80" (curl 7)
# or "Failed to connect to 192.0.2.1:80" (curl 8), matched per line and
# ending at a word boundary, so a longer port or a longer last octet does not pass (#268).
# An OUTPUT drop fails just as fast with "Operation not permitted", so the
# errno is what proves the reset rule. A routing error (no route,
# unreachable), a timeout, an answer from a proxy or anything else means the
# rules are not what they should be; the fail message then carries curl's own
# connect/refusal lines, with every address but 192.0.2.1 and 192.0.2.2
# replaced by <ip>, so a refusal can be read without the log.
probe_marker() {
  local where="$1" out rc start=$SECONDS line seen="" shown hint=""
  shift
  out="$("$@" 2>&1)"; rc=$?
  while IFS= read -r line; do
    if [[ "$line" =~ Failed\ to\ connect\ to\ 192\.0\.2\.1(\ port\ |:)80([^0-9]|$) ]]; then seen=1; break; fi
  done <<< "$out"
  [ "$rc" = 7 ] && [ $((SECONDS - start)) -lt 3 ] \
    && [ -n "$seen" ] \
    && [[ "$out" == *"Connection refused"* ]] \
    && ! grep -qiE 'no route|unreachable|timed out' <<< "$out" \
    && return 0
  shown="$(grep -iE 'connect|refused|route|unreach|permitted|timed out' <<< "$out" \
    | sed -E -e 's/192\.0\.2\.1([^0-9]|$)/@KEEP1@\1/g' -e 's/192\.0\.2\.2([^0-9]|$)/@KEEP2@\1/g' \
        -e 's/[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+/<ip>/g' -e 's/@KEEP1@/192.0.2.1/g' -e 's/@KEEP2@/192.0.2.2/g' \
    | head -n 12)"
  [ "$rc" = 28 ] && hint=" Likely cause: the runner firewall's final drop is missing 'meta skuid <uid>', so it also drops the kernel's reset; see docs/testing.md."
  fail "the isolation boundary is not loaded ($where: a connect to 192.0.2.1 gave curl exit $rc, not a prompt 'Connection refused');${hint} refusing to start the fixture. curl said:
$shown"
}
# probe_drop <where> <command...> -- the second documentation address on 443
# is dropped, so curl must give up after --max-time 3 with exit 28. A
# refusal (7), an answer (0) or anything else means the firewall is not the
# strict one: something other than GitLab and its registry is reachable.
probe_drop() {
  local where="$1" rc
  shift
  "$@" >/dev/null 2>&1; rc=$?
  [ "$rc" = 28 ] \
    || fail "the isolation boundary is not strict ($where: a connect to 192.0.2.2 port 443 gave curl exit $rc, not a timeout (28)); refusing to start the fixture"
}
reach() {
  [ "$2" = 0 ] || fail "the GitLab server is not reachable from $1 (curl exit $2); the boundary or the runner is misconfigured"
}
reach_registry() {
  [ "$2" = 0 ] || fail "the registry $CI_REGISTRY is not reachable from $1 (curl exit $2); the boundary or the runner is misconfigured"
}

# --noproxy '*': a proxy in the environment must not answer for the probes.
probe_marker "the job shell" curl -sS -v --noproxy '*' --max-time 3 http://192.0.2.1/
probe_drop "the job shell" curl -sS -o /dev/null --noproxy '*' --max-time 3 https://192.0.2.2:443/
curl -sS -o /dev/null --noproxy '*' --max-time 10 "$CI_SERVER_URL"; reach "the job shell" $?
curl -sS -o /dev/null --noproxy '*' --max-time 10 "https://$CI_REGISTRY/v2/"; reach_registry "the job shell" $?

docker pull -q "$EGRESS_SELFTEST_IMAGE" >/dev/null || fail "could not pull the probe image $EGRESS_SELFTEST_IMAGE"
probe_marker "dind" docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -sS -v --noproxy '*' --max-time 3 http://192.0.2.1/
probe_drop "dind" docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -sS -o /dev/null --noproxy '*' --max-time 3 https://192.0.2.2:443/
docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -sS -o /dev/null --noproxy '*' --max-time 10 "$CI_SERVER_URL"; reach "dind" $?
docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -sS -o /dev/null --noproxy '*' --max-time 10 "https://$CI_REGISTRY/v2/"; reach_registry "dind" $?
echo "egress-selftest: boundary loaded (192.0.2.1 refused, 192.0.2.2:443 dropped), GitLab and its registry reachable, in the shell and in dind"
