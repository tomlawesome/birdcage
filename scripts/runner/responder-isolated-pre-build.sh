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
# from the environment: PATH is reset first, apk and python3 are called by
# absolute path, the check runs under `env -i` with only PATH and the token
# file, and the tree is the current directory, which must hold .git.
# CI_JOB_NAME appears only in a refusal message, never as a gate: the check
# always runs, and it refuses a .gitlab-ci.yml where any job but e2e:poisoner
# carries the tag responder-isolated, where e2e:poisoner lacks it, whose
# include is not an ai/agent-infra file pinned to a commit sha, or that sets
# GIT_STRATEGY or GIT_CHECKOUT anywhere.
#
#   /bin/sh responder-isolated-pre-build.sh <mount-dir> <api-base> <project-id> [--no-apk] [-- <check args>...]
#     <mount-dir>  holds responder-scope-check.py and the token file `token`
#     <api-base>   the GitLab API, e.g. https://gitlab.example.test/api/v4
#     <project-id> the project's numeric id
#     --no-apk     skip installing python3 and py3-yaml (test hosts have no apk)
#     --           pass the rest to the check after `check --root <tree>`
#                  instead of the notes and members URLs (tests only; refused
#                  when GITLAB_CI=true, as the check itself refuses files there)
#
# Runner setup (the owner, on the isolated runner's config.toml):
#   - mount /opt/scope-check read-only into the job container, holding this
#     script, responder-scope-check.py (both copied from the default branch)
#     and `token` (a read-only project access token: Reporter, read_api, with
#     an expiry);
#   - pre_build_script = "/bin/sh /opt/scope-check/responder-isolated-pre-build.sh /opt/scope-check https://<gitlab-host>/api/v4 51"
#     with <gitlab-host> filled in with this GitLab instance's host name (it
#     is not written in the repository);
#   - pin the job image by digest in `allowed_images`, so the /bin/sh,
#     /sbin/apk and /usr/bin/python3 this runs are the image's own;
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

[ "$#" -ge 3 ] || fail "usage: responder-isolated-pre-build.sh <mount-dir> <api-base> <project-id> [--no-apk] [-- <check args>...]"
mount="$1" api="$2" project="$3"
shift 3
apk=1
if [ "${1:-}" = "--no-apk" ]; then apk=0; shift; fi
files=0
if [ "$#" -gt 0 ]; then
  [ "$1" = "--" ] || fail "unknown argument '$1'"
  shift
  files=1
  [ "${GITLAB_CI:-}" != true ] || fail "under GitLab CI the lists come from the API only, never from arguments"
fi

case "$project" in ''|*[!0-9]*) fail "the project id '$project' is not a number" ;; esac
case "$api" in http://*|https://*) ;; *) fail "the API base '$api' is not an http(s) URL" ;; esac
[ -f "$mount/responder-scope-check.py" ] || fail "no fixed copy of the check at $mount/responder-scope-check.py"

tree="$(pwd -P)"
[ -e "$tree/.git" ] || fail "$tree holds no .git, so it is not the job's checkout"

if [ "$apk" = 1 ]; then
  env -i PATH="$PATH" /sbin/apk add --no-cache python3 py3-yaml >/dev/null \
    || fail "could not install python3 and py3-yaml"
fi

if [ "$files" = 1 ]; then
  exec env -i PATH="$PATH" RESPONDER_SCOPE_TOKEN="$mount/token" /usr/bin/python3 -I "$mount/responder-scope-check.py" \
    check --root "$tree" "$@"
fi
exec env -i PATH="$PATH" RESPONDER_SCOPE_TOKEN="$mount/token" /usr/bin/python3 -I "$mount/responder-scope-check.py" \
  check --root "$tree" \
  --api-url "$api/projects/$project/issues/187/notes" \
  --members-url "$api/projects/$project/members/all"
