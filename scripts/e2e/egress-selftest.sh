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
#   - curl to http://192.0.2.1/ exits 7 (refused at once, not a timeout);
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

# marker <where> <rc> -- the marker probe must have been refused outright.
marker() {
  [ "$2" = 7 ] \
    || fail "the isolation boundary is not loaded ($1: a connect to 192.0.2.1 ended with curl exit $2, not 7); refusing to start the fixture"
}
reach() {
  [ "$2" = 0 ] || fail "the GitLab server is not reachable from $1 (curl exit $2); the boundary or the runner is misconfigured"
}

start=$SECONDS
curl -s -o /dev/null --max-time 3 http://192.0.2.1/; rc=$?
[ $((SECONDS - start)) -lt 3 ] || fail "the isolation boundary is not loaded (the marker probe was not refused at once); refusing"
marker "the job shell" "$rc"
curl -s -o /dev/null --max-time 10 "$CI_SERVER_URL"; reach "the job shell" $?

docker pull -q "$EGRESS_SELFTEST_IMAGE" >/dev/null || fail "could not pull the probe image $EGRESS_SELFTEST_IMAGE"
docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -s -o /dev/null --max-time 3 http://192.0.2.1/; marker "dind" $?
docker run --rm "$EGRESS_SELFTEST_IMAGE" curl -s -o /dev/null --max-time 10 "$CI_SERVER_URL"; reach "dind" $?
echo "egress-selftest: boundary loaded (192.0.2.1 refused), GitLab reachable, in the shell and in dind"
