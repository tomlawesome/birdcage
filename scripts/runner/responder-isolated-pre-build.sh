#!/bin/sh
# responder-isolated-pre-build.sh -- the reference pre_build_script for the
# isolated runner (tag responder-isolated) that alone runs e2e:poisoner
# (#258 SEC-7, ruling SEC "Fix" layer 1 and "Round 2").
#
# Two layers hold the pinned Responder scope to an Owner's approval:
#   1. this script, on the runner: it runs before any repository script and
#      uses a fixed copy of responder-scope-check.py that the owner placed on
#      the runner, so a change to the repository cannot weaken it. This is
#      the layer that enforces.
#   2. lint:fixture-scope in the pipeline: early, readable feedback on every
#      merge request (it runs a protected branch's copy of the check, never
#      the checkout's).
#
# It trusts only config.toml and the read-only mount. Job and pipeline
# variables outrank GitLab's predefined ones (CI_JOB_NAME, CI_API_V4_URL,
# CI_PROJECT_ID, CI_PROJECT_DIR, PATH, http(s)_proxy...), so it reads no input
# from the environment: PATH is reset first, python3 is called by
# absolute path, the check runs under `env -i` with only PATH and the token
# file, and the tree is the current directory, which must hold .git.
# CI_JOB_NAME appears only in a refusal message, never as a gate: the check
# always runs, and it refuses a .gitlab-ci.yml where any job but e2e:poisoner
# carries the tag responder-isolated, where e2e:poisoner lacks it, whose
# include is not an ai/agent-infra file pinned to a commit sha, or that sets
# GIT_STRATEGY or GIT_CHECKOUT anywhere.
#
# Before the check it proves the job runs under the dedicated user's own
# rootless Docker (#187, owner decision 103a): the first line of the job
# container's /proc/self/uid_map and of its gid_map must each be exactly
# `0 <uid> 1` (whitespace normalised), so container root is that one host
# user and no other host id is mapped in. A shared daemon's subordinate range
# (`0 100000 65536`) or the host's own root (`0 0 4294967295`) is refused, as
# is a missing, empty or unreadable map. It fails closed.
#
#   /bin/sh responder-isolated-pre-build.sh <mount-dir> <api-base> <project-id> <uid> [--proc-dir D] [-- <check args>...]
#     <mount-dir>  holds responder-scope-check.py and the token file `token`
#     <api-base>   the GitLab API, e.g. https://gitlab.example.test/api/v4
#     <project-id> the project's numeric id
#     <uid>        the dedicated user's host UID
#     --proc-dir D read uid_map and gid_map from D, not /proc/self (tests only)
#     --           pass the rest to the check after `check --root <tree>`
#                  instead of the notes and members URLs (tests only; refused
#                  when GITLAB_CI=true, as the check itself refuses files there)
#
# Runner setup (the owner, on the isolated runner's config.toml):
#   - mount /opt/scope-check read-only into the job container, holding this
#     script, responder-scope-check.py (both copied from the default branch)
#     and `token` (a read-only project access token: Reporter, read_api, with
#     an expiry);
#   - pre_build_script = "/bin/sh /opt/scope-check/responder-isolated-pre-build.sh /opt/scope-check https://<gitlab-host>/api/v4 51 <uid>"
#     with <gitlab-host> filled in with this GitLab instance's host name (it
#     is not written in the repository) and <uid> with the dedicated user's
#     host UID (`id -u` as that user);
#   - in the runner section's `environment`, the three credentials (never CI
#     variables; the job token is never a fallback): FIXTURE_REG_USER and
#     FIXTURE_REG_TOKEN (read-only deploy token, fixtures project, for
#     scripts/e2e/fixture-pull.sh), BIRDCAGE_REG_USER and BIRDCAGE_REG_TOKEN
#     (read_registry deploy token, this project, for e2e:poisoner's login
#     inside dind), and DOCKER_AUTH_CONFIG (the runner's own login to
#     <registry-host>, for the job image and the dind service);
#   - the dedicated user's firewall: nft output hook only, every rule matching
#     `meta skuid <uid>`, letting through <gitlab-host> on 443, <registry-host>
#     on 443 and the host's DNS resolver, and dropping everything else (the
#     owner writes in both host names; neither is in the repository). The
#     final drop needs `meta skuid <uid>` too: an unqualified drop also
#     discards the kernel's own replies (the tcp reset), so the marker times out;
#   - pin the job image and the dind service by the digests written in
#     .dind_isolated, in `allowed_images` and `allowed_services`; /bin/sh,
#     python3 and PyYAML are that image's own, and nothing is installed (no
#     package mirror is reachable);
#   - set disable_cache = true (a precondition): with the build cache on, a
#     job with GIT_STRATEGY none from a pipeline variable would find the
#     previous, approved checkout on disk and pass the check over that old
#     tree while new job lines run; with it off there is no .git, so this
#     script refuses;
#   - copy the files to /opt/scope-check again whenever the check (or this
#     script) changes in an approved scope change; until then the runner
#     refuses e2e:poisoner. Such a change needs two Owner notes on #187: the
#     old check's fingerprint over the new tree, then the new check's;
#   - before approving a bumped ai/agent-infra include pin, read the included
#     file at that commit for any job tagged responder-isolated.
PATH=/usr/sbin:/usr/bin:/sbin:/bin
export PATH
set -eu

fail() { echo "responder-isolated-pre-build: refusing job '${CI_JOB_NAME:-<unset>}': $1" >&2; exit 1; }

usage="usage: responder-isolated-pre-build.sh <mount-dir> <api-base> <project-id> <uid> [--proc-dir D] [-- <check args>...]"
[ "$#" -ge 4 ] || fail "$usage"
mount="$1" api="$2" project="$3" uid="$4"
shift 4
case "$uid" in ''|*[!0-9]*) fail "the UID '$uid' is not a number ($usage)" ;; esac
proc=/proc/self
if [ "${1:-}" = "--proc-dir" ]; then
  [ "$#" -ge 2 ] || fail "--proc-dir needs a directory"
  proc="$2"; shift 2
fi
files=0
if [ "$#" -gt 0 ]; then
  [ "$1" = "--" ] || fail "unknown argument '$1'"
  shift
  files=1
  [ "${GITLAB_CI:-}" != true ] || fail "under GitLab CI the lists come from the API only, never from arguments"
fi

case "$project" in ''|*[!0-9]*) fail "the project id '$project' is not a number" ;; esac
case "$api" in http://*|https://*) ;; *) fail "the API base '$api' is not an http(s) URL" ;; esac
# The rootless proof: container root is the dedicated user, one id wide.
# map_is_one <words of the map's first line>: exactly `0 <uid> 1`.
map_is_one() { [ "$#" -eq 3 ] && [ "$1" = 0 ] && [ "$2" = "$uid" ] && [ "$3" = 1 ]; }
for map in uid_map gid_map; do
  [ -r "$proc/$map" ] || fail "cannot read $proc/$map, so this job is not proved to run under the dedicated user"
  first=""
  IFS= read -r first < "$proc/$map" || [ -n "$first" ] || fail "$proc/$map is empty"
  set -f
  # shellcheck disable=SC2086 # unquoted on purpose: word splitting normalises the whitespace
  map_is_one $first \
    || fail "$proc/$map starts '$first', not '0 $uid 1': this is not the dedicated user's rootless Docker"
  set +f
done

[ -f "$mount/responder-scope-check.py" ] || fail "no fixed copy of the check at $mount/responder-scope-check.py"

tree="$(pwd -P)"
[ -e "$tree/.git" ] || fail "$tree holds no .git, so it is not the job's checkout"

# The interpreter is the pinned image's own; a wrong image fails readably.
[ -x /usr/bin/python3 ] || fail "the job image has no /usr/bin/python3: it is not the pinned isolated/cli image"
env -i PATH="$PATH" /usr/bin/python3 -I -c 'import yaml' 2>/dev/null \
  || fail "the job image's python3 has no PyYAML: it is not the pinned isolated/cli image"

if [ "$files" = 1 ]; then
  exec env -i PATH="$PATH" RESPONDER_SCOPE_TOKEN="$mount/token" /usr/bin/python3 -I "$mount/responder-scope-check.py" \
    check --root "$tree" "$@"
fi
exec env -i PATH="$PATH" RESPONDER_SCOPE_TOKEN="$mount/token" /usr/bin/python3 -I "$mount/responder-scope-check.py" \
  check --root "$tree" \
  --api-url "$api/projects/$project/issues/187/notes" \
  --members-url "$api/projects/$project/members/all"
