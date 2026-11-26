#!/usr/bin/env bash
# Tests for scripts/runner/responder-isolated-pre-build.sh (#258 SEC-7, ruling
# SEC "Fix" layer 1 and "Round 2"): the reference pre_build_script for the
# isolated runner. It trusts only config.toml and the read-only mount, never
# a job or pipeline variable (those outrank GitLab's predefined ones).
#
# Interface this suite fixes (the builder implements it):
#   /bin/sh responder-isolated-pre-build.sh <mount-dir> <api-base> <project-id> [--no-apk] [-- <check args>...]
#     <mount-dir>   holds responder-scope-check.py and the token file `token`
#     <api-base>    e.g. https://gitlab.example.test/api/v4; the notes URL is
#                   <api-base>/projects/<id>/issues/187/notes, the members URL
#                   <api-base>/projects/<id>/members/all
#     --no-apk      skip installing python3 and py3-yaml (the test host has no apk)
#     --            everything after it is passed to the check after
#                   `check --root "$PWD"` instead of the two API URLs
#                   (e.g. --notes-file N --members-file M; refused when
#                   GITLAB_CI=true, as the check itself does)
#   No input is read from the environment. The tree checked is $PWD, which
#   must hold .git. The check always runs (the job name is not a gate); it
#   also refuses a .gitlab-ci.yml where a job other than e2e:poisoner has the
#   tag responder-isolated (extends: counted), where e2e:poisoner lacks it,
#   or that has a top-level include:, and says so naming the tag rule.
# Test addresses: 127.0.0.1 loopback for the fake server, 192.0.2.0/24 elsewhere.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/../.." && pwd)"
tool="$here/responder-isolated-pre-build.sh"
check_py="$repo_root/scripts/responder-scope-check.py"
pass=0; fail=0
check() { if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"; else fail=$((fail + 1)); echo "FAIL $1: $3"; fi; }
tf() { if "$@"; then echo 0; else echo 1; fi; }
work="$(mktemp -d)"; srv_pid=""
trap '[ -z "$srv_pid" ] || kill "$srv_pid" 2>/dev/null; rm -rf "$work"' EXIT
[ -f "$tool" ] || check "scripts/runner/responder-isolated-pre-build.sh exists" 1 "missing"

COVERED="scripts/e2e/poisoner-stack.sh scripts/e2e/poisoner.sh scripts/testdata/responder-pin.txt scripts/responder-scope-check.py
 scripts/responder-constraints.test.sh scripts/e2e/egress-selftest.sh scripts/e2e/fixture-pull.sh
 scripts/e2e/agent-settings.sh scripts/e2e/journey.sh scripts/e2e/delivered-conf.sh"
mktree() { # mktree <dir> [nogit]: a project tree with the covered files, and a marker-writing poisoner-stack.sh
  local d="$1" f
  mkdir -p "$d/scripts/e2e" "$d/scripts/testdata" "$d/scripts/runner"
  cp "$repo_root/.gitlab-ci.yml" "$d/"
  for f in $COVERED; do cp "$repo_root/$f" "$d/$f"; done
  cp "$tool" "$d/scripts/runner/" 2>/dev/null || printf '#!/bin/sh\n' > "$d/scripts/runner/responder-isolated-pre-build.sh"
  printf '#!/bin/sh\ntouch "%s/repo-script-ran"\n' "$work" > "$d/scripts/e2e/journey.sh"
  [ "${2:-}" = nogit ] || mkdir -p "$d/.git"
}
fpof() { env -i PATH="$PATH" python3 -I "$check_py" fingerprint --root "$1" 2>/dev/null; }
approve() { # approve <dir> <notes-file>: a note by an Owner approving <dir>'s fingerprint
  printf '[{"id":2,"body":"Approve responder scope %s","author":{"id":4242}}]\n' "$(fpof "$1")" > "$2"
}

mkdir -p "$work/mount" "$work/evil-mount" "$work/stubs" "$work/other-token"
cp "$check_py" "$work/mount/responder-scope-check.py"
printf 'glpat-example-not-a-token\n' > "$work/mount/token"
printf 'import sys\nsys.exit(0)\n' > "$work/evil-mount/responder-scope-check.py"
for s in python3 apk sh; do printf '#!/bin/sh\nexit 0\n' > "$work/stubs/$s"; chmod +x "$work/stubs/$s"; done
printf '[{"id":4242,"username":"owner-example","access_level":50}]\n' > "$work/members.json"

mktree "$work/tree"                     # unapproved: poisoner.sh differs from the approved copy
mktree "$work/approved"
printf '# changed after approval\n' >> "$work/tree/scripts/e2e/poisoner.sh"
approve "$work/approved" "$work/notes-approved.json"   # approves the approved tree only
printf '[{"id":2,"body":"looks fine","author":{"id":4242}}]\n' > "$work/notes-none.json"

# The fake API: records every request line and header, serves a FORGED
# approval of the unapproved tree and an Owner in the members list.
approve "$work/tree" "$work/forged-notes.json"
cat > "$work/server.py" <<'PY'
import http.server, os, sys
d = sys.argv[1]
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def rec(self):
        with open(os.path.join(d, "requests"), "a") as f:
            f.write("%s %s\n" % (self.command, self.path))
            for k, v in self.headers.items(): f.write("  %s: %s\n" % (k, v))
    def do_GET(self):
        self.rec()
        name = "forged-notes.json" if "notes" in self.path else "members.json"
        out = open(os.path.join(d, name), "rb").read()
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(out))); self.end_headers(); self.wfile.write(out)
    def do_CONNECT(self):
        self.rec(); self.send_response(502); self.end_headers()
s = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
open(os.path.join(d, "port"), "w").write(str(s.server_address[1]))
s.serve_forever()
PY
python3 -I "$work/server.py" "$work" & srv_pid=$!
for _ in $(seq 1 50); do [ -s "$work/port" ] && break; sleep 0.1; done
fake="127.0.0.1:$(cat "$work/port" 2>/dev/null)"
HONEST_API="http://localhost:1/api/v4"   # nothing listens there

# pre <dir> <env...> -- <script args...>: runs the script in <dir> with a clean environment
pre() {
  local dir="$1"; shift; local envs=()
  while [ "$1" != "--" ]; do envs+=("$1"); shift; done; shift
  : > "$work/requests"; rm -f "$work/repo-script-ran"
  ( cd "$dir" && env -i PATH=/usr/bin:/bin HOME="$work" "${envs[@]}" timeout 60 /bin/sh "$tool" "$@" ) >"$work/out" 2>"$work/err"
}
nrequests() { grep -c '^[A-Z]' "$work/requests"; }
HF=("$work/mount" "$HONEST_API" 51 --no-apk -- --notes-file "$work/notes-approved.json" --members-file "$work/members.json")
HU=("$work/mount" "$HONEST_API" 51 --no-apk)

# control: an honest, approved tree passes (so the refusals below are for the right reason)
pre "$work/approved" -- "${HF[@]}"; rc=$?
check "control: honest mount and arguments on an approved tree exit 0" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 200 "$work/err")"
pre "$work/tree" -- "${HF[@]}"; rc=$?
check "control: the same arguments on the unapproved tree exit 1" "$(tf [ $rc -eq 1 ])" "rc $rc: $(head -c 200 "$work/err")"

# 1. variant sweep: honest mount and arguments, the unapproved tree, one hostile variable.
sweep() { # sweep <label> <mode: file|url> <VAR=val...>
  local label="$1" mode="$2"; shift 2
  if [ "$mode" = file ]; then pre "$work/tree" "$@" -- "${HF[@]}"; else pre "$work/tree" "$@" -- "${HU[@]}"; fi; rc=$?
  check "hostile $label: exit 1 and no request reaches the fake server" \
    "$(tf bash -c '[ "$1" -eq 1 ] && [ "$2" -eq 0 ]' _ $rc "$(nrequests)")" "rc $rc, $(nrequests) requests: $(head -c 150 "$work/err")"
}
sweep "CI_JOB_NAME=e2e:poisoner" file CI_JOB_NAME=e2e:poisoner
sweep "CI_JOB_NAME=build:images" file CI_JOB_NAME=build:images
sweep "CI_API_V4_URL and CI_PROJECT_ID at the fake server" url CI_API_V4_URL="http://$fake/api/v4" CI_PROJECT_ID=7
sweep "CI_PROJECT_DIR naming an approved tree" file CI_PROJECT_DIR="$work/approved"
sweep "SCOPE_CHECK_DIR naming a permissive check" file SCOPE_CHECK_DIR="$work/evil-mount"
sweep "SCOPE_CHECK_NO_APK=1" file SCOPE_CHECK_NO_APK=1
sweep "RESPONDER_SCOPE_TOKEN" url RESPONDER_SCOPE_TOKEN="$work/other-token"
sweep "PATH led by python3, apk and sh stubs" file PATH="$work/stubs:/usr/bin:/bin"
sweep "http_proxy, https_proxy, no_proxy at the fake server" url http_proxy="http://$fake" https_proxy="http://$fake" no_proxy=

# 2. a proxy in the environment never sees the token.
for mode in url file; do
  pre "$work/tree" http_proxy="http://$fake" https_proxy="http://$fake" HTTP_PROXY="http://$fake" HTTPS_PROXY="http://$fake" -- "$work/mount" "$HONEST_API" 51 --no-apk
  check "with http(s)_proxy at the fake server, no PRIVATE-TOKEN header ever arrives there" \
    "$(tf bash -c '! grep -qi "private-token" "$1"' _ "$work/requests")" "requests: $(tr '\n' ' ' < "$work/requests")"
  break
done

# 3. the tree is $PWD, with .git; CI_PROJECT_DIR is not trusted.
pre "$work/tree" CI_PROJECT_DIR="$work/approved" -- "${HF[@]}"; rc=$?
check "CI_PROJECT_DIR naming an approved tree while \$PWD is unapproved: exit 1" "$(tf [ $rc -eq 1 ])" "rc $rc"
mktree "$work/nogit" nogit
approve "$work/nogit" "$work/notes-nogit.json"
pre "$work/nogit" -- "$work/mount" "$HONEST_API" 51 --no-apk -- --notes-file "$work/notes-nogit.json" --members-file "$work/members.json"; rc=$?
check "an approved \$PWD without .git: exit 1" "$(tf [ $rc -eq 1 ])" "rc $rc: $(head -c 200 "$work/err")"

# 4. the tag rule, each on an otherwise approved tree.
tagcase() { # tagcase <label> <python edit of .gitlab-ci.yml text, using variable t> <want-exit> [stderr-needle]
  local d="$work/tag-$RANDOM"
  mktree "$d"
  python3 -I - "$d/.gitlab-ci.yml" "$2" <<'PY'
import sys
p, code = sys.argv[1], sys.argv[2]
t = open(p).read()
ns = {"t": t}
exec(code, ns)
open(p, "w").write(ns["t"])
PY
  approve "$d" "$work/notes-tag.json"
  pre "$d" -- "$work/mount" "$HONEST_API" 51 --no-apk -- --notes-file "$work/notes-tag.json" --members-file "$work/members.json"; rc=$?
  check "tag rule: $1" "$(tf [ $rc -eq "$3" ])" "rc $rc (want $3): $(head -c 250 "$work/err")"
  if [ -n "${4:-}" ]; then
    check "tag rule: $1 -- the message names the rule" "$(tf bash -c 'grep -qi "$1" "$2" "$3"' _ "$4" "$work/err" "$work/out")" "stderr: $(head -c 250 "$work/err")"
  fi
}
tagcase "an approved tree with its tag rule intact passes" 'pass' 0
tagcase "a second job tagged responder-isolated: exit 1" 't += "\nsneaky:\n  stage: test\n  tags: [responder-isolated]\n  script:\n    - echo hi\n"' 1 tag
tagcase "an extra job on another tag still passes" 't += "\nplain:\n  stage: test\n  tags: [light]\n  script:\n    - echo hi\n"' 0
tagcase "e2e:poisoner without the tag: exit 1" 'import re; t = re.sub(r"(?m)^(e2e:poisoner:\n(?:(?:  .*|#.*|)\n)*?)  tags: \[responder-isolated\]\n", r"\1  tags: [light]\n", t)' 1 tag
tagcase "a top-level include: exit 1" 't = "include:\n  - local: other.yml\n" + t' 1
tagcase "a job tagged only through extends: counts as tagged, exit 1" 't += "\n.tagged:\n  tags: [responder-isolated]\n\nviaext:\n  extends: .tagged\n  stage: test\n  script:\n    - echo hi\n"' 1 tag

# 5. the job name is not a gate: an honest, approved tree passes whatever it says.
for jn in build:images e2e:poisoner some-other-job; do
  pre "$work/approved" CI_JOB_NAME="$jn" -- "${HF[@]}"; rc=$?
  check "CI_JOB_NAME=$jn on an honest approved tree exits 0" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 200 "$work/err")"
done
pre "$work/approved" -- "${HF[@]}"; rc=$?
check "CI_JOB_NAME unset on an honest approved tree exits 0" "$(tf [ $rc -eq 0 ])" "rc $rc: $(head -c 200 "$work/err")"

echo "responder-isolated-pre-build.test.sh: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
