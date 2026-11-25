#!/usr/bin/env bash
# egress-selftest.sh -- the first step of e2e:poisoner (#187, owner 99b).
# Responder runs only on the dedicated runner whose network is default-deny
# except for GitLab. This proves it before anything attack-shaped starts:
#   - a connection to 192.0.2.1 (RFC 5737 TEST-NET-1) must FAIL; default-deny
#     means the failure proves the boundary, with no address of anyone's
#     network tried;
#   - the GitLab server ($CI_SERVER_URL) must be reachable.
# Anything else, including a missing nc or wget, stops the job. This needs an
# nc that has -z (netcat-openbsd; busybox's nc has no -z, so before_script
# installs it).
set -uo pipefail

fail() { echo "egress-selftest: $1" >&2; exit 1; }

command -v nc >/dev/null 2>&1 || fail "nc is missing, so the isolation cannot be proved; refusing"
command -v wget >/dev/null 2>&1 || fail "wget is missing, so GitLab's reachability cannot be proved; refusing"
[ -n "${CI_SERVER_URL:-}" ] || fail "CI_SERVER_URL is empty; refusing"

if nc -z -w 5 192.0.2.1 80 >/dev/null 2>&1; then
  fail "isolation is broken: this runner connected to a TEST-NET address; refusing to start the fixture"
fi
wget -q -O /dev/null -T 5 "$CI_SERVER_URL" \
  || fail "the GitLab server is not reachable from this runner; the isolation or the runner is misconfigured"
echo "egress-selftest: isolated (no route to TEST-NET), GitLab reachable"
