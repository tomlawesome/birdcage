#!/usr/bin/env bash
# egress-selftest.sh -- the first step of e2e:poisoner (#187, owner 99b,
# runner design 2). Responder runs only on the dedicated runner whose VM
# firewall drops every private, link-local, shared and multicast range on
# both the output and forward hooks, so nothing of the owner's network is
# reachable; the public internet is. A marker rule rejects 192.0.2.1:80
# (RFC 5737 TEST-NET-1, never on a real network) at once, which proves the
# rules are loaded without sending a packet anywhere. This checks, in the job
# shell and again inside dind (the dind containers' traffic is forwarded, a
# different hook):
#   - curl to http://192.0.2.1/ exits 7 at once with a failed connect to
#     192.0.2.1 port 80 and "Connection refused" (the rule rejects with a tcp
#     reset), not a timeout, a routing error or a drop;
#   - curl to $CI_SERVER_URL exits 0.
# Anything else stops the job before a fixture is pulled. The probe image is
# $EGRESS_SELFTEST_IMAGE, a digest-pinned plain docker.io image with curl.
set -uo pipefail

fail() { echo "egress-selftest: $1" >&2; exit 1; }

command -v curl >/dev/null 2>&1 || fail "curl is missing, so the isolation boundary cannot be proved; refusing"
command -v docker >/dev/null 2>&1 || fail "docker is missing, so the boundary inside dind cannot be proved; refusing"
[ -n "${CI_SERVER_URL:-}" ] || fail "CI_SERVER_URL is empty; refusing"
case "${EGRESS_SELFTEST_IMAGE:-}" in
  *@sha256:????????????????????????????????????????????????????????????????) ;;
  *) fail "EGRESS_SELFTEST_IMAGE must be a digest-pinned image (name@sha256:<64 hex>); refusing" ;;
esac

# probe_marker <where> <command...> -- the marker rule (ip daddr 192.0.2.1
# tcp dport 80 reject with tcp reset) answers at once, so curl must exit 7
# (couldn't connect) within 3 seconds, with its own "Failed to connect to
# 192.0.2.1 port 80" line and "Connection refused", the errno of the tcp
# reset: curl 7.x prints it in that final line, curl 8.x (which ends with
# "Could not connect to server") only in -v's "* connect to ... failed:
# Connection refused" (#258). An OUTPUT drop fails just as fast with
# "Operation not permitted", so the errno is what proves the reset rule.
# A routing error (no route, unreachable), a timeout, an answer from a
# proxy or anything else means the rules are not what they should be.
probe_marker() {
  local where="$1" out rc start=$SECONDS
  shift
  out="$("$@" 2>&1)"; rc=$?
  [ "$rc" = 7 ] && [ $((SECONDS - start)) -lt 3 ] \
    && [[ "$out" == *"Failed to connect to 192.0.2.1 port 80"* ]] \
    && [[ "$out" == *"Connection refused"* ]] \
    && ! grep -qiE 'no route|unreachable|timed out' <<< "$out" \
    || fail "the isolation boundary is not loaded ($where: a connect to 192.0.2.1 gave curl exit $rc, not a prompt 'Connection refused'); refusing to start the fixture"
}
reach() {
  [ "$2" = 0 ] || fail "the GitLab server is not reachable from $1 (curl exit $2); the boundary or the runner is misconfigured"
}

# --noproxy '*': a proxy in the environment must not answer for the probes.
probe_marker "the job shell" curl -sS -v --noproxy '*' --max-time 3 http://192.0.2.1/
curl -sS -o /dev/null --noproxy '*' --max-time 10 "$CI_SERVER_URL"; reach "the job shell" $?

docker pull -q "$EGRESS_SELFTEST_IMAGE" >/dev/null || fail "could not pull the probe image $EGRESS_SELFTEST_IMAGE"
probe_marker "dind" docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -sS -v --noproxy '*' --max-time 3 http://192.0.2.1/
docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -sS -o /dev/null --noproxy '*' --max-time 10 "$CI_SERVER_URL"; reach "dind" $?
echo "egress-selftest: boundary loaded (192.0.2.1 refused), GitLab reachable, in the shell and in dind"
