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
#   - curl to http://192.0.2.1/ exits 7 with "Connection refused" at once
#     (the rule rejects with a tcp reset), not a timeout;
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
# with "Connection refused", within 3 seconds. A timeout, a "no route", an
# answer from a proxy or anything else means the rules are not what they
# should be.
probe_marker() {
  local where="$1" out rc start=$SECONDS
  shift
  out="$("$@" 2>&1)"; rc=$?
  [ "$rc" = 7 ] && [[ "$out" == *"Connection refused"* ]] && [ $((SECONDS - start)) -lt 3 ] \
    || fail "the isolation boundary is not loaded ($where: a connect to 192.0.2.1 gave curl exit $rc, not a prompt 'Connection refused'); refusing to start the fixture"
}
reach() {
  [ "$2" = 0 ] || fail "the GitLab server is not reachable from $1 (curl exit $2); the boundary or the runner is misconfigured"
}

# --noproxy '*': a proxy in the environment must not answer for the probes.
probe_marker "the job shell" curl -sS --noproxy '*' --max-time 3 http://192.0.2.1/
curl -sS -o /dev/null --noproxy '*' --max-time 10 "$CI_SERVER_URL"; reach "the job shell" $?

docker pull -q "$EGRESS_SELFTEST_IMAGE" >/dev/null || fail "could not pull the probe image $EGRESS_SELFTEST_IMAGE"
probe_marker "dind" docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -sS --noproxy '*' --max-time 3 http://192.0.2.1/
docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -sS -o /dev/null --noproxy '*' --max-time 10 "$CI_SERVER_URL"; reach "dind" $?
echo "egress-selftest: boundary loaded (192.0.2.1 refused), GitLab reachable, in the shell and in dind"
