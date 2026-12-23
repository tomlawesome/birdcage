#!/usr/bin/env bash
# Tests for scripts/responder-scope-check.py (#187, owner 97a, review round 1
# items 3 and 4): a change to the pinned Responder scope passes only if a
# project Owner's own note on #187 carries `Approve responder scope <fp>` on a
# line of its own. Offline: notes and members come from fixture JSON; the only
# sockets are loopback ones for the live-mode cases. Nothing leaves the host.
#
# Interface this suite fixes (the builder implements it):
#   responder-scope-check.py fingerprint --root DIR
#       prints the 64-hex sha256 over WHOLE files and blocks under DIR:
#         scripts/e2e/poisoner-stack.sh, scripts/e2e/poisoner.sh,
#         scripts/testdata/responder-pin.txt, scripts/responder-scope-check.py,
#         scripts/responder-constraints.test.sh, scripts/e2e/egress-selftest.sh and
#         scripts/e2e/fixture-pull.sh (every byte; $FILES below is the whole
#         list), and the
#         .gitlab-ci.yml keys e2e:poisoner, lint:fixture-scope, .dind,
#         .dind_isolated, .gate, .dind_ready and include (round 3 onward: parsed
#         values, so comments and spelling do not count; round 4 adds default,
#         variables and workflow). Any one-byte change to a covered file, or a
#         change of meaning in a covered key, changes the fingerprint; a change
#         to any other key does not. A missing covered file or
#         block exits non-zero.
#   responder-scope-check.py check --root DIR --notes-file N.json --members-file M.json
#       exit 0 only if some note in N (GitLab notes list) was written by a
#       user who is in M (GitLab members list: objects with id and
#       access_level) with access_level 50 (Owner), matched by numeric id, and
#       whose body has a line that is exactly `Approve responder scope <fp>`
#       (surrounding whitespace and a trailing CR allowed; nothing else on the
#       line: not quoted, not negated, not lower-cased).
#   responder-scope-check.py check --root DIR --api-url NOTES_URL --members-url MEMBERS_URL
#       live mode: token from the file named by $RESPONDER_SCOPE_TOKEN. No
#       token, an empty token, any HTTP or network error, a non-list reply or
#       a reply over 1 MiB (either URL) all exit non-zero (fail closed).
#   Round 2: `.dind_ready` is a hashed block too. A hashed key that appears
#   more than once in .gitlab-ci.yml (quoted or not: e2e:poisoner,
#   "e2e:poisoner" and 'e2e:poisoner' are one key) makes `fingerprint` and
#   `check` exit non-zero. With GITLAB_CI=true, `check` refuses --notes-file
#   and --members-file (only the live API is trusted in CI).
#   There is no --owner-id and no user id anywhere in the repository.
# Runs in lint:scripts (every scripts/*.test.sh).
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
tool="$repo_root/scripts/responder-scope-check.py"
pass=0; fail=0
work="$(mktemp -d)"
srv_pid=""
cleanup() { [ -z "$srv_pid" ] || kill "$srv_pid" 2>/dev/null; rm -rf "$work"; }
trap cleanup EXIT

check() { # name, ok(0/1), detail
  if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"
  else fail=$((fail + 1)); echo "FAIL $1: $3"; fi
}
tf() { if "$@"; then echo 0; else echo 1; fi; }
# fails <cmd...>: true when the command exits non-zero AND the tool under test
# exists, so a missing script can never make a "must fail" case pass.
fails() { [ -f "$tool" ] || return 1; ! "$@"; }
# run the tool with a clean environment and python in isolated mode
tool() { env -i PATH="$PATH" HOME="$work" "$@" ; }
fpq() { tool python3 -I "$tool" fingerprint --root "$1" >/dev/null 2>&1; }
fp() { tool python3 -I "$tool" fingerprint --root "$1" 2>/dev/null; }
chk() { # chk <root> <notes> <members> [env...]
  local root="$1" notes="$2" members="$3"; shift 3
  tool "$@" python3 -I "$tool" check --root "$root" --notes-file "$notes" --members-file "$members" >/dev/null 2>&1
}

nomembers() { tool python3 -I "$tool" check --root "$base" --notes-file "$1" >/dev/null 2>&1; }
check "the scope check script exists" "$(tf [ -f "$tool" ])" "scripts/responder-scope-check.py is missing"

# ---- no hard-coded owner id (item 3) ------------------------------------------
check "the scope check keeps no owner id" \
  "$(tf bash -c '! grep -qiE "owner[-_]id" "$1"' _ "$tool")" "scripts/responder-scope-check.py still mentions an owner id"
check "the lint:fixture-scope job passes no --owner-id" \
  "$(tf bash -c '! sed -n "/^lint:fixture-scope:/,/^[^ #]/p" "$1/.gitlab-ci.yml" | grep -qiE "owner[-_]id|--owner"' _ "$repo_root")" "the job names an owner id"
check "the lint:fixture-scope job reads the members from the API" \
  "$(tf bash -c 'sed -n "/^lint:fixture-scope:/,/^[^ #]/p" "$1/.gitlab-ci.yml" | grep -q -e "--members-url"' _ "$repo_root")" "no --members-url in the job"

# ---- a scoped tree: the real covered files ------------------------------------
FILES="scripts/e2e/poisoner-stack.sh scripts/e2e/poisoner.sh scripts/testdata/responder-pin.txt scripts/responder-scope-check.py scripts/responder-constraints.test.sh scripts/e2e/egress-selftest.sh scripts/e2e/fixture-pull.sh scripts/e2e/agent-settings.sh scripts/e2e/journey.sh scripts/e2e/delivered-conf.sh scripts/runner/responder-isolated-pre-build.sh scripts/e2e/stack.sh scripts/e2e/first-admin.sh scripts/e2e/totp.sh scripts/ci-ensure-image.sh"
# #348: the last four run on the isolated runner too: stack.sh, the two scripts it hands to the
# helper, and ci-ensure-image.sh, which poisoner-stack.sh runs. The two in OUTSIDE do not (only the
# synthetic job or a local build reaches them); they are in the tree so that editing them can be tested.
OUTSIDE="scripts/e2e/live-check/attack.py scripts/release-version.sh"
# #258 SEC-5/SEC-7: agent-settings.sh to responder-isolated-pre-build.sh also run beside the live fixture or guard the isolated runner; the
# runner script is created in this temp tree when the repository does not have it yet.
base="$work/base"
mkdir -p "$base/scripts/e2e/live-check" "$base/scripts/testdata" "$base/scripts/runner"
cp "$repo_root/.gitlab-ci.yml" "$base/"
for f in $FILES; do if [ -f "$repo_root/$f" ]; then cp "$repo_root/$f" "$base/$f"; else printf '#!/bin/sh\n# placeholder\n' > "$base/$f"; fi; done
for f in $OUTSIDE; do cp "$repo_root/$f" "$base/$f"; done

F0="$(fp "$base")"
check "the fingerprint is 64 lower-case hex" "$(tf bash -c '[[ "$1" =~ ^[0-9a-f]{64}$ ]]' _ "$F0")" "got [$F0]"
check "the fingerprint is stable across runs" "$(tf bash -c '[ -n "$1" ] && [ "$1" = "$2" ]' _ "$(fp "$base")" "$F0")" "differs between two runs"

mutate() { # mutate <name> <file> <sed-args...> -> fingerprint of the edited copy
  local name="$1" file="$2"; shift 2
  rm -rf "$work/m-$name"; cp -a "$base" "$work/m-$name"
  sed -i "$@" "$work/m-$name/$file"
  if cmp -s "$base/$file" "$work/m-$name/$file"; then echo "NOCHANGE"; else fp "$work/m-$name"; fi
}
append_byte() { # append_byte <name> <file> -> fingerprint after one byte is appended
  rm -rf "$work/m-$1"; cp -a "$base" "$work/m-$1"
  printf ' ' >> "$work/m-$1/$2"
  fp "$work/m-$1"
}
moved() { # moved <label> <fingerprint>
  check "changing $1 changes the fingerprint" \
    "$(tf bash -c '[ "$1" != NOCHANGE ] && [ -n "$1" ] && [ "$1" != "$2" ]' _ "$2" "$F0")" "fingerprint is [$2], unchanged or empty (NOCHANGE means the test edit hit nothing)"
}
stays() { # stays <label> <fingerprint>
  check "changing $1 leaves the fingerprint alone" \
    "$(tf bash -c '[ -n "$1" ] && [ "$1" = "$2" ]' _ "$2" "$F0")" "fingerprint is [$2]"
}

# Item 4: every covered file, byte for byte.
for f in $FILES; do
  moved "one byte at the end of $f" "$(append_byte "b-$(basename "$f")" "$f")"
done
for f in $OUTSIDE; do
  stays "one byte at the end of $f (#348)" "$(append_byte "b-$(basename "$f")" "$f")"
done
moved "a comment line in the pin" "$(mutate pincom scripts/testdata/responder-pin.txt 's/^# The pinned Responder invocation/# The pinned Responder invocations/')"
moved "the pinned command line" "$(mutate cmd scripts/testdata/responder-pin.txt 's/--memory 512m/--memory 1g/')"
moved "a config line" "$(mutate conf scripts/testdata/responder-pin.txt 's/^SMB = On/SMB = Off/')"
moved "a comment in poisoner-stack.sh" "$(mutate stkcom scripts/e2e/poisoner-stack.sh '0,/^# poisoner-stack.sh -- /s//# poisoner-stack.sh - /')"
moved "a line of the e2e:poisoner job" "$(mutate job .gitlab-ci.yml '/^e2e:poisoner:/,/^[^ #]/ s|^    E2E_POISONER_FIXTURE_IMAGE: .*|    E2E_POISONER_FIXTURE_IMAGE: other:pinned|')"
stays "a comment inside the e2e:poisoner job" "$(mutate jobcom .gitlab-ci.yml '/^e2e:poisoner:/,/^[^ #]/ s|dotenv names the tags|dotenv names the tag|')"
moved "the image digest in the pin" "$(mutate digest scripts/testdata/responder-pin.txt 's|^\(digest = sha256:\)[0-9a-f]|\1X|; s|sha256:X|sha256:0|')"
moved "the e2e:poisoner runner tag" "$(mutate runnertag .gitlab-ci.yml '/^e2e:poisoner:/,/^[^ #]/ s|tags: \[responder-isolated\]|tags: [light]|')"
moved "the .dind_isolated block" "$(mutate dindiso .gitlab-ci.yml '/^\.dind_isolated:/,/^[^ #]/ s|@sha256:[0-9a-f]\{64\}|@sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff|')"
moved "the lint:fixture-scope job" "$(mutate lintjob .gitlab-ci.yml '/^lint:fixture-scope:/,/^[^ #]/ s|GIT_DEPTH: "1"|GIT_DEPTH: "2"|')"
moved "the .dind block" "$(mutate dind .gitlab-ci.yml '/^\.dind:/,/^[^ #]/ s|pull_policy: if-not-present|pull_policy: always|')"
moved "the .gate block" "$(mutate gate .gitlab-ci.yml '/^\.gate:/,/^[^ #]/ s|- if: \$CI_COMMIT_BRANCH == "preview"|- if: $CI_COMMIT_BRANCH == "previewx"|')"
# A column-0 comment inside a block does not end it.
rm -rf "$work/colzero"; cp -a "$base" "$work/colzero"
sed -i '/^e2e:poisoner:/,/^[^ #]/ s|^  stage: e2e$|  stage: e2e\n# a column-zero comment inside the job\n|' "$work/colzero/.gitlab-ci.yml"
FZ="$(fp "$work/colzero")"
rm -rf "$work/m-colzero2"; cp -a "$work/colzero" "$work/m-colzero2"
sed -i '/^e2e:poisoner:/,/^[^ #]/ s|^    E2E_POISONER_FIXTURE_IMAGE: .*|    E2E_POISONER_FIXTURE_IMAGE: other:pinned|' "$work/m-colzero2/.gitlab-ci.yml"
check "a column-0 comment inside the e2e:poisoner job does not end the block" \
  "$(tf bash -c '[ -n "$1" ] && [ -n "$2" ] && [ "$1" = "$3" ] && [ "$2" != "$3" ]' _ "$FZ" "$(fp "$work/m-colzero2")" "$F0")" "a comment-only edit must leave the fingerprint at F0 and an edit after it must move it"
moved "the build:isolated-images block (#187)" "$(mutate bisol .gitlab-ci.yml '/^build:isolated-images:/,/^[^ #]/ { /^  <<: \*gate$/ a\  resource_group: scope-check-probe
}')"
moved "the .dind_ready block" "$(mutate dindready .gitlab-ci.yml '/^\.dind_ready:/,/^[^ #]/ s|seq 1 60|seq 1 61|')"
# A duplicate key cannot hide a change: the last one wins in YAML, so the check refuses.
dup() { # dup <name> <text...>: base tree with text appended to .gitlab-ci.yml
  local n="$1"; shift
  rm -rf "$work/d-$n"; cp -a "$base" "$work/d-$n"; printf '\n%s\n' "$*" >> "$work/d-$n/.gitlab-ci.yml"
}
chkd() { tool python3 -I "$tool" check --root "$1" --notes-file "$work/dnotes.json" --members-file "$work/dmembers.json" >/dev/null 2>&1; }
printf '[{"id":4242,"username":"o","access_level":50}]\n' > "$work/dmembers.json"
for key in 'e2e:poisoner:' '"e2e:poisoner":' "'e2e:poisoner':" 'lint:fixture-scope:' '"lint:fixture-scope":' '.dind:' '".dind":' '.gate:' '".gate":' '.dind_ready:' "'.dind_ready':"; do
  dup "k" "$key"$'\n  script:\n    - echo second'
  check "a second $key makes the fingerprint fail" "$(tf fails fpq "$work/d-k")" "still printed a fingerprint"
  Fd="$(fp "$work/d-k")"; [ -n "$Fd" ] || Fd="$F0"   # an Owner approves whatever fingerprint is printed
  printf '[{"id":2,"body":"Approve responder scope %s","author":{"id":4242}}]\n' "$Fd" > "$work/dnotes.json"
  check "a second $key makes check fail even with an Owner's approval" "$(tf fails chkd "$work/d-k")" "check passed"
done
dup "unhashed" '.higher_bar:'$'\n  rules: []'
check "a second unhashed key makes the fingerprint fail (duplicates are refused anywhere)" "$(tf fails fpq "$work/d-unhashed")" "still printed a fingerprint"
# Other blocks do not matter.
stays "a block outside the hashed keys" "$(mutate other .gitlab-ci.yml '/^\.higher_bar:/,/^[^ #]/ s|- if: \$CI_COMMIT_BRANCH == "preview"|- if: $CI_COMMIT_BRANCH == "previewx"|')"
rm -rf "$work/unrelated"; cp -a "$base" "$work/unrelated"
printf '\nunrelated:job:\n  script:\n    - echo hi\n' >> "$work/unrelated/.gitlab-ci.yml"
stays "another job" "$(fp "$work/unrelated")"
# A missing covered file or block is an error, not a smaller fingerprint.
for f in $FILES; do
  rm -rf "$work/missing"; cp -a "$base" "$work/missing"; rm -f "$work/missing/$f"
  check "a missing $f makes the fingerprint fail" "$(tf fails fpq "$work/missing")" "still printed a fingerprint"
done
rm -rf "$work/missing"; cp -a "$base" "$work/missing"; sed -i 's/^\.dind:/.dindx:/' "$work/missing/.gitlab-ci.yml"
check "a missing .dind block makes the fingerprint fail" "$(tf fails fpq "$work/missing")" "still printed a fingerprint"


# ---- round 3: a strict YAML parse, fingerprint of the parsed values -----------
# Each text appended to a copy of .gitlab-ci.yml must make `fingerprint` and
# `check` exit non-zero (an Owner's approval of F0 is on file, so a pass would be
# a real hole, not a vacuous one).
refuse() { # refuse <label> <yaml text appended after a blank line>
  local n; n="r3-$(printf '%s' "$1" | tr -c 'a-zA-Z0-9' '_')"
  rm -rf "${work:?}/$n"; cp -a "$base" "$work/$n"; printf '\n%s\n' "$2" >> "$work/$n/.gitlab-ci.yml"
  check "$1 makes the fingerprint fail" "$(tf fails fpq "$work/$n")" "still printed a fingerprint"
  Fa="$(fp "$work/$n")"; [ -n "$Fa" ] || Fa="$F0"   # approve whatever fingerprint is printed
  printf '[{"id":2,"body":"Approve responder scope %s","author":{"id":4242}}]\n' "$Fa" > "$work/dnotes.json"
  check "$1 makes check fail" "$(tf fails chkd "$work/$n")" "check passed"
}
refuse "a complex key spelling e2e:poisoner" $'? e2e:poisoner\n: {script: [echo x]}'
refuse "an anchored e2e:poisoner key" $'&x e2e:poisoner: {script: [echo x]}'
refuse "a !!str tagged e2e:poisoner key" $'!!str e2e:poisoner: {script: [echo x]}'
refuse "a double-quoted hex-escaped e2e:poisoner key" '"e2e\x3apoisoner": {script: [echo x]}'
refuse "a plain duplicate of .dind" $'.dind: {tags: [x]}'
refuse "a quoted duplicate of .gate" $'".gate": {rules: []}'
refuse "an integer key" $'42: {script: [echo x]}'
refuse "a date key" $'2026-11-25: {script: [echo x]}'
refuse "an unknown tag !custom" $'other:job: !custom {script: [echo x]}'
refuse "a python object tag" $'other:job: !!python/object/apply:os.system [id]'
refuse "a !reference whose target holds a !reference" $'.chain-a:\n  script:\n    - !reference [.chain-b, script]\n.chain-b:\n  script:\n    - !reference [.dind, script]\nother:job:\n  script:\n    - !reference [.chain-a, script]\n.gate:\n  rules:\n    - !reference [.chain-a, script]'
refuse "YAML that will not parse" $'bad: [unclosed\n  : : :'
# duplicates nested inside a job, hashed or not
refuse "a duplicate key nested in a hashed job" $'e2e:poisoner2:\n  script: [a]\n  script: [b]'
rm -rf "$work/nestdup"; cp -a "$base" "$work/nestdup"
python3 -I -c 'import sys; p = sys.argv[1]; t = open(p).read(); open(p, "w").write(t.replace("\n  stage: e2e\n", "\n  stage: e2e\n  stage: e2e\n", 1))' "$work/nestdup/.gitlab-ci.yml"
check "a duplicate key inside e2e:poisoner makes the fingerprint fail" "$(tf fails fpq "$work/nestdup")" "still printed a fingerprint"
refuse "a duplicate key inside an unhashed job" $'other:job:\n  script: [a]\n  script: [b]'
# a document that is not a mapping
rm -rf "$work/notmap"; cp -a "$base" "$work/notmap"; printf -- '- a\n- b\n' > "$work/notmap/.gitlab-ci.yml"
check "a document that is a list makes the fingerprint fail" "$(tf fails fpq "$work/notmap")" "still printed a fingerprint"
printf 'just a string\n' > "$work/notmap/.gitlab-ci.yml"
check "a document that is a scalar makes the fingerprint fail" "$(tf fails fpq "$work/notmap")" "still printed a fingerprint"
: > "$work/notmap/.gitlab-ci.yml"
check "an empty document makes the fingerprint fail" "$(tf fails fpq "$work/notmap")" "still printed a fingerprint"
# a missing hashed key, every one of the seven (include too): rename the key
for k in 'e2e:poisoner' 'lint:fixture-scope' '.dind' '.dind_isolated' '.gate' '.dind_ready' 'include'; do
  rm -rf "$work/nokey"; cp -a "$base" "$work/nokey"
  python3 - "$work/nokey/.gitlab-ci.yml" "$k" <<'PY'
import sys
p, k = sys.argv[1], sys.argv[2]
lines = open(p).read().split("\n")
n = 0
for i, ln in enumerate(lines):
    if ln.startswith(k + ":"):
        lines[i] = "zz-renamed" + ln[len(k):]; n += 1
assert n == 1, (k, n)
open(p, "w").write("\n".join(lines))
PY
  check "a missing top-level $k makes the fingerprint fail" "$(tf fails fpq "$work/nokey")" "still printed a fingerprint"
done

# Meaning-preserving edits leave the fingerprint alone.
stays "GIT_DEPTH quoting and a trailing comment in lint:fixture-scope" \
  "$(mutate reform1 .gitlab-ci.yml '/^lint:fixture-scope:/,/^[^ #]/ s|GIT_DEPTH: "1"|GIT_DEPTH: '"'1'"'  # same|')"
stays "extra spaces after a key in e2e:poisoner" \
  "$(mutate reform2 .gitlab-ci.yml '/^e2e:poisoner:/,/^[^ #]/ s|^  stage: e2e$|  stage:   e2e|')"
stays "a new comment line at the top of the file" \
  "$(mutate reform3 .gitlab-ci.yml '1s|^|# a new leading comment\n|')"
# A change of meaning in a !reference target moves it. The real file's
# !reference targets (.dev-landing and friends) live in included templates, so a
# target that is not in this file must be tolerated (F0 above proves it); here a
# local target is added and pulled into .gate.
grep -q '!reference' "$base/.gitlab-ci.yml" && refs=ok || refs=none
check "the real .gitlab-ci.yml uses !reference (so the target tests mean something)" "$(tf [ "$refs" = ok ])" "no !reference in the file"
rm -rf "$work/refu"; cp -a "$base" "$work/refu"
python3 - "$work/refu/.gitlab-ci.yml" <<'PY'
import sys
p = sys.argv[1]; s = open(p).read()
i = s.index("\n.gate: &gate\n") + 1
open(p, "w").write(s[:i] + '.reftarget:\n  job_rule:\n    - if: $CI_COMMIT_BRANCH == "a"\n\n' + s[i:])
PY
check "an added block nothing references does not move the fingerprint" "$(tf bash -c '[ -n "$1" ] && [ "$1" = "$2" ]' _ "$(fp "$work/refu")" "$F0")" "moved"
rm -rf "$work/refa" "$work/refb"
for t in a b; do
  cp -a "$base" "$work/ref$t"
  python3 - "$work/ref$t/.gitlab-ci.yml" "$t" <<'PY'
import sys
p, br = sys.argv[1], sys.argv[2]
s = open(p).read()
tgt = '.reftarget:\n  job_rule:\n    - if: $CI_COMMIT_BRANCH == "%s"\n\n' % br
i = s.index("\n.gate: &gate\n") + 1
s = s[:i] + tgt + s[i:]
j = s.index(".gate: &gate\n") + len(".gate: &gate\n")
s = s[:j] + "  x-ref:\n    - !reference [.reftarget, job_rule]\n" + s[j:]
open(p, "w").write(s)
PY
done
FA="$(fp "$work/refa")"; FB="$(fp "$work/refb")"
check "an edit inside a !reference target changes the fingerprint" \
  "$(tf bash -c '[ -n "$1" ] && [ -n "$2" ] && [ "$1" != "$2" ] && [ "$1" != "$3" ] && [ "$2" != "$3" ]' _ "$FA" "$FB" "$F0")" "refa=$FA refb=$FB F0=$F0"
# A << merge override of an anchored key is allowed; an unhashed job leaves F0.
rm -rf "$work/merge"; cp -a "$base" "$work/merge"
printf '\n.m-base: &mb\n  stage: build\n  variables: {A: "1"}\nm:job:\n  <<: *mb\n  stage: test\n  script: [echo hi]\n' >> "$work/merge/.gitlab-ci.yml"
stays "an unhashed job that overrides an anchored key with <<" "$(fp "$work/merge")"

# lint:fixture-scope installs PyYAML with hashes, like the other jobs.
ci="$repo_root/.gitlab-ci.yml"
check "lint:fixture-scope installs the CI requirements with --require-hashes" \
  "$(tf bash -c 'sed -n "/^lint:fixture-scope:/,/^[^ #]/p" "$1" | grep -qE "pip install .*--require-hashes .*-r ci/requirements-ci\.txt"' _ "$ci")" "no hashed pip install in the job"
check "ci/requirements-ci.txt pins pyyaml with a hash" \
  "$(tf bash -c 'sed -e :a -e "/\\\\\$/{N;s/\\\\\n//;ba}" "$1" | grep -qiE "^pyyaml==[0-9.]+ +--hash=sha256:[0-9a-f]{64}"' _ "$repo_root/ci/requirements-ci.txt")" "no hashed pyyaml pin"


# ---- round 4: late merges, and the pipeline-wide keys ---------------------------
# edit_tree <name> <python-body>: a copy of the base tree whose .gitlab-ci.yml
# text `s` is edited by the body.
edit_tree() {
  rm -rf "${work:?}/$1"; cp -a "$base" "$work/$1"
  python3 - "$work/$1/.gitlab-ci.yml" "$2" <<'PY'
import sys
p, body = sys.argv[1], sys.argv[2]
s = open(p).read()
ns = {"s": s}
exec(body, ns)
assert ns["s"] != s, "the edit hit nothing"
open(p, "w").write(ns["s"])
PY
}
refuse_edit() { # refuse_edit <label> <body>
  local n; n="r4-$(printf '%s' "$1" | tr -c 'a-zA-Z0-9' '_')"
  edit_tree "$n" "$2"
  check "$1 makes the fingerprint fail" "$(tf fails fpq "$work/$n")" "still printed a fingerprint"
  Fa="$(fp "$work/$n")"; [ -n "$Fa" ] || Fa="$F0"   # approve whatever fingerprint is printed
  printf '[{"id":2,"body":"Approve responder scope %s","author":{"id":4242}}]\n' "$Fa" > "$work/dnotes.json"
  check "$1 makes check fail" "$(tf fails chkd "$work/$n")" "check passed"
}
EVIL='.evil: &evil\n  tags: [evil]\n  extends: .elsewhere\n\n'
LATE_PY='i = s.index("\n.dind:\n"); j = s.index("    pull_policy: if-not-present\n", i) + len("    pull_policy: if-not-present\n")'
refuse_edit "a << after an explicit key in .dind" \
  "$LATE_PY"'
s = s[:j] + "  <<: *evil\n" + s[j:]
s = s[:i] + "\n'"$EVIL"'" + s[i+1:]'
refuse_edit "a leading << that brings a key .dind already sets" \
  's = s.replace("\n.dind:\n", "\n'"$EVIL"'.dind:\n  <<: *evil\n", 1)'
refuse_edit "a << after an explicit key inside the image mapping of .dind" \
  "$LATE_PY"'
s = s[:j] + "    <<: *evil\n" + s[j:]
s = s[:i] + "\n.evil: &evil\n  name: x\n\n" + s[i+1:]'
refuse_edit "a << after an explicit key in e2e:poisoner" \
  'i = s.index("\ne2e:poisoner:\n") + 1; j = s.index("\n  needs:\n", i)
s = s[:j] + "\n  tags: [x]\n  <<: *evil" + s[j:]
k = s.index("\n.dind:\n") + 1
s = s[:k] + ".evil: &evil\n  tags: [evil]\n\n" + s[k:]'
# a leading << that brings only new keys is the style GitLab's own docs use
edit_tree okmerge 's = s.replace("\n.dind:\n", "\n.extra: &extra\n  tags: [extra]\n\n.dind:\n  <<: *extra\n", 1)'
check "a leading << bringing only new keys into .dind still fingerprints" "$(tf fpq "$work/okmerge")" "refused"
check "...and the merged key is part of the fingerprint" "$(tf bash -c '[ -n "$1" ] && [ "$1" != "$2" ]' _ "$(fp "$work/okmerge")" "$F0")" "same as F0"
check "the real file's leading << in e2e:poisoner and lint:fixture-scope still pass" "$(tf bash -c '[ -n "$1" ]' _ "$F0")" "no F0"
edit_tree latelocal 's = s + "\nm2:job:\n  stage: test\n  script: [echo hi]\n  <<: *mb\n"
s = s.replace("\n.dind:\n", "\n.mb: &mb\n  stage: build\n\n.dind:\n", 1)'
stays "an unhashed job with a late << that brings a key it already sets" "$(fp "$work/latelocal")"

# default, variables and workflow are hashed (item 2).
moved "BASH_ENV added to the top-level variables" \
  "$(edit_tree benv 's = s.replace("\nvariables:\n", "\nvariables:\n  BASH_ENV: /tmp/x\n", 1)'; fp "$work/benv")"
moved "hooks: pre_get_sources_script added to default" \
  "$(edit_tree hook 's = s.replace("\ndefault:\n", "\ndefault:\n  hooks:\n    pre_get_sources_script:\n      - echo hi\n", 1)'; fp "$work/hook")"
moved "a workflow rule that sets variables" \
  "$(edit_tree wfv 's = s.replace("    - when: always\n", "    - if: $CI_COMMIT_BRANCH == \"zz\"\n      variables:\n        BASH_ENV: /tmp/x\n    - when: always\n", 1)'; fp "$work/wfv")"
moved "a changed value in the top-level variables" \
  "$(mutate gofl .gitlab-ci.yml 's|^  GOFLAGS: "-mod=readonly"|  GOFLAGS: "-mod=mod"|')"
moved "a changed default" "$(mutate dflt .gitlab-ci.yml '/^default:/,/^[^ #]/ s|interruptible: true|interruptible: false|')"
for k in default workflow; do
  rm -rf "$work/nokey2"; cp -a "$base" "$work/nokey2"
  python3 - "$work/nokey2/.gitlab-ci.yml" "$k" <<'PY'
import sys
p, k = sys.argv[1], sys.argv[2]
L = open(p).read().split("\n")
n = 0
for i, ln in enumerate(L):
    if ln.startswith(k + ":"):
        L[i] = "zz-renamed" + ln[len(k):]; n += 1
assert n == 1
open(p, "w").write("\n".join(L))
PY
  check "a missing top-level $k is allowed (it hashes as null)" "$(tf fpq "$work/nokey2")" "refused"
done
rm -rf "$work/nokey3"; cp -a "$base" "$work/nokey3"
sed -i 's/^variables:/zz-renamed:/' "$work/nokey3/.gitlab-ci.yml"
check "a missing top-level variables makes the fingerprint fail" "$(tf fails fpq "$work/nokey3")" "still printed a fingerprint"

# ---- approvals (item 3) -------------------------------------------------------
# Members: the owner (level 50) is user 4242; Claude is a Developer.
owner='{"id":4242,"username":"owner-example","name":"Owner Example"}'
maint='{"id":5000,"username":"maint-example","name":"Maint Example"}'
dev='{"id":6000,"username":"dev-example","name":"Dev Example"}'
agent='{"id":777,"username":"claude","name":"Claude"}'
imposter='{"id":9999,"username":"owner-example","name":"Owner Example"}'
stranger='{"id":8888,"username":"stranger","name":"Stranger"}'
members_json='[{"id":4242,"username":"owner-example","access_level":50},{"id":5000,"username":"maint-example","access_level":40},{"id":6000,"username":"dev-example","access_level":30},{"id":777,"username":"claude","access_level":30}]'
printf '%s\n' "$members_json" > "$work/members.json"
M="$work/members.json"
note() { printf '{"id":%s,"body":%s,"author":%s}' "$1" "$(printf '%s' "$2" | python3 -c 'import json,sys;print(json.dumps(sys.stdin.read()))')" "$3"; }
wrong="$(printf '%064d' 7)"
notes() { printf '[%s]\n' "$(IFS=,; echo "$*")" > "$work/notes.json"; echo "$work/notes.json"; }
line="Approve responder scope $F0"

check "an Owner's exact approval line passes" \
  "$(tf chk "$base" "$(notes "$(note 1 'status?' "$agent")" "$(note 2 "$line" "$owner")")" "$M")" "should pass"
check "an Owner's exact line inside a longer note passes" \
  "$(tf chk "$base" "$(notes "$(note 2 $'Reviewed the diff.\n\n'"$line"$'\n\nThanks.' "$owner")")" "$M")" "should pass"
check "an Owner's exact line with CRLF line ends passes" \
  "$(tf chk "$base" "$(notes "$(note 2 $'Reviewed.\r\n'"$line"$'\r\n' "$owner")")" "$M")" "should pass"
printf 'glpat-example-not-real\n' > "$work/token0"
check "with GITLAB_CI unset, files are accepted (control)" \
  "$(tf chk "$base" "$(notes "$(note 2 "$line" "$owner")")" "$M" GITLAB_CI=)" "should pass"
check "with GITLAB_CI=true, an Owner's approval from files is refused" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$owner")")" "$M" GITLAB_CI=true)" "passed: files are trusted in CI"
ci_mix() { tool GITLAB_CI=true RESPONDER_SCOPE_TOKEN="$work/token0" python3 -I "$tool" check --root "$base" "$@" >/dev/null 2>&1; }
check "with GITLAB_CI=true, --notes-file with --members-url is refused" \
  "$(tf fails ci_mix --notes-file "$work/notes.json" --members-url http://127.0.0.1:9/m)" "passed"
check "with GITLAB_CI=true, --api-url with --members-file is refused" \
  "$(tf fails ci_mix --api-url http://127.0.0.1:9/n --members-file "$M")" "passed"
check "a Developer's exact approval line fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$dev")")" "$M")" "passed"
check "a Maintainer's exact approval line fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$maint")")" "$M")" "passed"
check "the agent's exact approval line fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$agent")")" "$M")" "passed"
check "an exact line from a user who is not a member fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$stranger")")" "$M")" "passed"
check "an exact line from the owner's username under another id fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$imposter")")" "$M")" "passed"
check "an Owner quoting the line fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "> $line" "$owner")")" "$M")" "passed"
check "an Owner saying not to approve it fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "do NOT $line" "$owner")")" "$M")" "passed"
check "an Owner with text after the line fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "$line (once the digest is checked)" "$owner")")" "$M")" "passed"
check "an Owner writing the line in lower case fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "approve responder scope $F0" "$owner")")" "$M")" "passed"
check "an Owner's bare fingerprint (the old form) fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "Scope approved: $F0" "$owner")")" "$M")" "passed"
check "an Owner's exact line with a wrong fingerprint fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "Approve responder scope $wrong" "$owner")")" "$M")" "passed"
check "an Owner's exact line with a prefix of the fingerprint fails" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "Approve responder scope ${F0:0:40}" "$owner")")" "$M")" "passed"
# An approval of the old scope does not carry over once the scope has moved.
F1="$(mutate old scripts/testdata/responder-pin.txt 's/--memory 512m/--memory 1g/')"
check "an approval of the old scope does not cover a changed scope" \
  "$(tf fails chk "$work/m-old" "$(notes "$(note 2 "$line" "$owner")")" "$M")" "passed"
check "the same note covers the changed scope once it carries the new fingerprint" \
  "$(tf chk "$work/m-old" "$(notes "$(note 2 "Approve responder scope $F1" "$owner")")" "$M")" "should pass"
# The owner is whoever the members list says: a different id works, 4242 loses it.
printf '[{"id":4242,"username":"owner-example","access_level":30},{"id":31,"username":"new-owner","access_level":50}]\n' > "$work/members2.json"
check "a user demoted in the members list no longer approves" \
  "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$owner")")" "$work/members2.json")" "passed"
check "a user promoted in the members list approves, whatever the id" \
  "$(tf chk "$base" "$(notes "$(note 2 "$line" '{"id":31,"username":"new-owner"}')")" "$work/members2.json")" "should pass"

# Fail closed.
check "an empty notes list fails" "$(tf fails chk "$base" "$(notes)" "$M")" "passed"
printf '[]\n' > "$work/nomembers.json"
check "an empty members list fails" "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$owner")")" "$work/nomembers.json")" "passed"
printf '{"message":"401 Unauthorized"}\n' > "$work/err.json"
check "an API error body as the notes fails" "$(tf fails chk "$base" "$work/err.json" "$M")" "passed"
check "an API error body as the members fails" "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$owner")")" "$work/err.json")" "passed"
printf 'not json' > "$work/bad.json"
check "an unparseable notes reply fails" "$(tf fails chk "$base" "$work/bad.json" "$M")" "passed"
check "an unparseable members reply fails" "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$owner")")" "$work/bad.json")" "passed"
check "a missing notes file fails" "$(tf fails chk "$base" "$work/absent.json" "$M")" "passed"
check "a missing members file fails" "$(tf fails chk "$base" "$(notes "$(note 2 "$line" "$owner")")" "$work/absent.json")" "passed"
check "a check with no members source fails" \
  "$(tf fails nomembers "$(notes "$(note 2 "$line" "$owner")")")" "passed"

live() { # live <notes-url> <members-url> [env...]
  local n="$1" m="$2"; shift 2
  tool "$@" python3 -I "$tool" check --root "$base" --api-url "$n" --members-url "$m" >"$work/live.out" 2>&1
}
dead_n=http://127.0.0.1:9/api/v4/projects/51/issues/187/notes
dead_m=http://127.0.0.1:9/api/v4/projects/51/members/all
check "live mode with no token fails closed" "$(tf fails live "$dead_n" "$dead_m")" "passed"
: > "$work/empty-token"
check "live mode with an empty token file fails closed" "$(tf fails live "$dead_n" "$dead_m" "RESPONDER_SCOPE_TOKEN=$work/empty-token")" "passed"
printf 'glpat-example-not-real\n' > "$work/token"
check "live mode with a token but an unreachable API fails closed" "$(tf fails live "$dead_n" "$dead_m" "RESPONDER_SCOPE_TOKEN=$work/token")" "passed"
live "$dead_n" "$dead_m" >/dev/null 2>&1
check "the missing-token failure says why (names the token)" "$(tf grep -qi 'token' "$work/live.out")" "no mention of the token: $(head -c 200 "$work/live.out")"

# A loopback server for the live-mode reads: a good reply (so the size cases
# below cannot pass by failing for some other reason) and two over 1 MiB.
cat > "$work/serve.py" <<'PY'
import http.server, json, sys
notes = json.load(open(sys.argv[2])); members = json.load(open(sys.argv[3]))
big = [{"id": 1, "body": "x" * (2 * 1024 * 1024), "author": {"id": 4242}}]
bigm = [{"id": 4242, "access_level": 50, "name": "y" * (2 * 1024 * 1024)}]
routes = {"/notes": notes, "/members": members, "/bignotes": big, "/bigmembers": bigm}
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        path = self.path.split("?")[0]
        if path not in routes or self.headers.get("PRIVATE-TOKEN") != "glpat-example-not-real":
            self.send_response(401); self.end_headers(); self.wfile.write(b"{}"); return
        body = json.dumps(routes[path]).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    def log_message(self, *a): pass
s = http.server.HTTPServer(("127.0.0.1", 0), H)
open(sys.argv[1], "w").write(str(s.server_address[1]))
s.serve_forever()
PY
notes "$(note 2 "$line" "$owner")" >/dev/null
cp "$work/notes.json" "$work/served-notes.json"
python3 -I "$work/serve.py" "$work/port" "$work/served-notes.json" "$M" >/dev/null 2>&1 &
srv_pid=$!
for _ in $(seq 1 50); do [ -s "$work/port" ] && break; sleep 0.1; done
if [ -s "$work/port" ]; then
  u="http://127.0.0.1:$(cat "$work/port")"
  check "live mode reads notes and members and accepts an Owner's approval" \
    "$(tf live "$u/notes" "$u/members" "RESPONDER_SCOPE_TOKEN=$work/token")" "should pass: $(head -c 200 "$work/live.out")"
  check "live mode still works under GITLAB_CI=true" \
    "$(tf live "$u/notes" "$u/members" "RESPONDER_SCOPE_TOKEN=$work/token" GITLAB_CI=true)" "should pass: $(head -c 200 "$work/live.out")"
  check "live mode refuses a notes reply over 1 MiB" "$(tf fails live "$u/bignotes" "$u/members" "RESPONDER_SCOPE_TOKEN=$work/token")" "passed"
  check "live mode refuses a members reply over 1 MiB" "$(tf fails live "$u/notes" "$u/bigmembers" "RESPONDER_SCOPE_TOKEN=$work/token")" "passed"
else
  check "live mode reads notes and members and accepts an Owner's approval" 1 "the loopback test server did not start"
  check "live mode refuses a notes reply over 1 MiB" 1 "the loopback test server did not start"
  check "live mode refuses a members reply over 1 MiB" 1 "the loopback test server did not start"
fi


# ---- #258 SEC-7 round 3: GIT_STRATEGY/GIT_CHECKOUT anywhere, and the include project ----------
# On an otherwise APPROVED tree (the fingerprint of the edited copy is approved by
# an Owner), the tag rule must still refuse: GIT_STRATEGY or GIT_CHECKOUT in any
# variables: block (top level, default, a job, an extends template, rules, workflow)
# keeps a stale approved checkout in place while new job lines run; an include
# whose project is not exactly ai/agent-infra could bring in a job this file
# does not show, even with a 40-hex ref.
printf '[{"id":4242,"username":"owner-example","access_level":50}]\n' > "$work/r3-members.json"
r3case() { # r3case <label> <python editing t> <needle>
  local d="$work/r3-$RANDOM"
  rm -rf "$d"; cp -a "$base" "$d"
  python3 -I - "$d/.gitlab-ci.yml" "$2" <<'PY'
import sys
p, code = sys.argv[1], sys.argv[2]
ns = {"t": open(p).read()}
exec(code, ns)
open(p, "w").write(ns["t"])
PY
  printf '[{"id":2,"body":"Approve responder scope %s","author":{"id":4242}}]\n' "$(fp "$d")" > "$work/r3-notes.json"
  local out rc=0
  out="$(tool python3 -I "$tool" check --root "$d" --notes-file "$work/r3-notes.json" --members-file "$work/r3-members.json" 2>&1)" || rc=$?
  check "tag rule: $1 is refused" "$(tf [ "$rc" -ne 0 ])" "an approved tree with this edit passed (exit 0)"
  check "tag rule: $1 -- the refusal names $3" "$(tf grep -qiF -- "$3" <<<"$out")" "output: $(head -c 200 <<<"$out")"
}
r3case "GIT_STRATEGY in the top-level variables" 'import re; t = re.sub(r"(?m)^variables:\n", "variables:\n  GIT_STRATEGY: none\n", t, count=1)' GIT_STRATEGY
r3case "GIT_CHECKOUT in the top-level variables" 'import re; t = re.sub(r"(?m)^variables:\n", "variables:\n  GIT_CHECKOUT: \"false\"\n", t, count=1)' GIT_CHECKOUT
r3case "GIT_STRATEGY in default:" 'import re; t = re.sub(r"(?m)^default:\n", "default:\n  variables:\n    GIT_STRATEGY: none\n", t, count=1)' GIT_STRATEGY
r3case "GIT_STRATEGY in a job's variables" 't += "\nsomejob:\n  script: [echo hi]\n  variables:\n    GIT_STRATEGY: none\n"' GIT_STRATEGY
r3case "GIT_CHECKOUT in e2e:poisoner's own variables" 'import re; t = re.sub(r"(?m)^(e2e:poisoner:\n(?:(?:  .*|#.*|)\n)*?  variables:\n)", r"\1    GIT_CHECKOUT: \"false\"\n", t, count=1)' GIT_CHECKOUT
r3case "GIT_STRATEGY in an extends template" 't += "\n.tmpl:\n  variables:\n    GIT_STRATEGY: none\n\nuser:\n  extends: .tmpl\n  script: [echo hi]\n"' GIT_STRATEGY
r3case "GIT_STRATEGY in a job's rules: variables" 't += "\nruled:\n  script: [echo hi]\n  rules:\n    - if: $CI_COMMIT_BRANCH\n      variables:\n        GIT_STRATEGY: none\n"' GIT_STRATEGY
r3case "GIT_STRATEGY in workflow rules variables" 'import re; t = re.sub(r"(?m)^  - when: always\n", "", t); t = re.sub(r"(?m)^    - when: always\n", "    - when: always\n      variables:\n        GIT_STRATEGY: none\n", t, count=1)' GIT_STRATEGY
r3case "an include of a project other than ai/agent-infra, with a 40-hex ref" 'import re; t = re.sub(r"(?m)^  - project: ai/agent-infra\n", "  - project: other-group/other-repo\n", t, count=1)' ai/agent-infra
# the real file, approved, still passes (no false refusal)
Fr="$(fp "$base")"
printf '[{"id":2,"body":"Approve responder scope %s","author":{"id":4242}}]\n' "$Fr" > "$work/r3-notes.json"
check "tag rule: the real .gitlab-ci.yml, approved, still passes" \
  "$(tf chk "$base" "$work/r3-notes.json" "$work/r3-members.json")" "refused the real file"

# ---- #271: an unapproved fingerprint is exit 3, every other refusal stays exit 1 ----------
# Exit 3 means "the only problem is that no Owner note approves this fingerprint";
# lint:fixture-scope turns it into a warning on batch branches (note 75572).
rcof() { # rcof <root> <notes> <members> [env...] -> exit code, output in $work/rc.out
  local root="$1" notes="$2" members="$3" rc=0; shift 3
  tool "$@" python3 -I "$tool" check --root "$root" --notes-file "$notes" --members-file "$members" >"$work/rc.out" 2>&1 || rc=$?
  echo "$rc"
}
is() { [ "$1" = "$2" ]; }
printf '[{"id":4242,"username":"owner-example","access_level":50}]\n' > "$work/s271-members.json"
S="$work/s271-members.json"
check "#271: an Owner's approval of the fingerprint exits 0" \
  "$(tf is "$(rcof "$base" "$(notes "$(note 2 "$line" "$owner")")" "$M")" 0)" "exit was not 0"
check "#271: an empty notes list (no approval) exits 3" \
  "$(tf is "$(rcof "$base" "$(notes)" "$M")" 3)" "exit was not 3"
check "#271: the exit-3 output carries the exact approval line to post" \
  "$(tf grep -qxF -- "  Approve responder scope $F0" "$work/rc.out")" "output: $(head -c 300 "$work/rc.out")"
check "#271: a Developer's approval line (not an Owner) exits 3" \
  "$(tf is "$(rcof "$base" "$(notes "$(note 2 "$line" "$dev")")" "$M")" 3)" "exit was not 3"
check "#271: an Owner's line with the wrong fingerprint exits 3" \
  "$(tf is "$(rcof "$base" "$(notes "$(note 2 "Approve responder scope $wrong" "$owner")")" "$M")" 3)" "exit was not 3"
check "#271: an approval of the old scope on a changed scope exits 3" \
  "$(tf is "$(rcof "$work/m-old" "$(notes "$(note 2 "$line" "$owner")")" "$M")" 3)" "exit was not 3"
# Everything else stays 1, even though the fingerprint is also unapproved.
check "#271: unparseable notes exit 1, not 3" \
  "$(tf is "$(rcof "$base" "$work/bad.json" "$M")" 1)" "exit was not 1"
check "#271: a members list with no Owner exits 1, not 3" \
  "$(tf is "$(rcof "$base" "$(notes)" "$work/nomembers.json")" 1)" "exit was not 1"
check "#271: an API error body as the notes exits 1, not 3" \
  "$(tf is "$(rcof "$base" "$work/err.json" "$M")" 1)" "exit was not 1"
check "#271: a missing notes file exits 1, not 3" \
  "$(tf is "$(rcof "$base" "$work/absent.json" "$M")" 1)" "exit was not 1"
check "#271: files under GITLAB_CI=true exit 1, not 3" \
  "$(tf is "$(rcof "$base" "$(notes)" "$M" GITLAB_CI=true)" 1)" "exit was not 1"
nofp() { # <label> <python editing t>: unapproved tree with a tag-rule edit
  local d="$work/s271-$RANDOM"; rm -rf "$d"; cp -a "$base" "$d"
  python3 -I - "$d/.gitlab-ci.yml" "$2" <<'PY'
import sys
p, code = sys.argv[1], sys.argv[2]
ns = {"t": open(p).read()}
exec(code, ns)
open(p, "w").write(ns["t"])
PY
  check "#271: unapproved + $1 exits 1, not 3" "$(tf is "$(rcof "$d" "$(notes)" "$S")" 1)" "exit was not 1: $(head -c 200 "$work/rc.out")"
}
nofp "GIT_STRATEGY in the top-level variables (tag rule)" 'import re; t = re.sub(r"(?m)^variables:\n", "variables:\n  GIT_STRATEGY: none\n", t, count=1)'
nofp "GIT_CHECKOUT in a job's variables (tag rule)" 't += "\nsomejob:\n  script: [echo hi]\n  variables:\n    GIT_CHECKOUT: \"false\"\n"'
nofp "an include of another project (tag rule)" 'import re; t = re.sub(r"(?m)^  - project: ai/agent-infra\n", "  - project: other-group/other-repo\n", t, count=1)'
nofp "a duplicate hashed key (parse refusal)" 't += "\n.dind:\n  script:\n    - echo second\n"'
nofp "an unknown YAML tag (parse refusal)" 't += "\nother:job: !custom {script: [echo x]}\n"'
nofp "YAML that will not parse (parse refusal)" 't += "\nbad: [unclosed\n  : : :\n"'
rm -rf "$work/s271-missing"; cp -a "$base" "$work/s271-missing"; rm -f "$work/s271-missing/scripts/e2e/poisoner.sh"
check "#271: unapproved + a missing covered file exits 1, not 3" \
  "$(tf is "$(rcof "$work/s271-missing" "$(notes)" "$S")" 1)" "exit was not 1"


# ---- #314: an include may carry inputs, as 40-hex values only ------------------
# `inputs` is allowed only as a non-empty mapping whose names are lowercase
# letters and underscores and whose values are strings of exactly 40 lowercase
# hex characters. Anything looser could hand the reserved tag to a job in the
# included file: whole, through a variable, or split over two inputs. The real
# file, unedited, is covered above (approved exits 0, unapproved exits 3).
hexa="$(printf 'a%.0s' $(seq 1 40))"
digits="$(printf '1%.0s' $(seq 1 40))"
in314() { # in314 <python editing b> -> path of a tree; b is the include that has inputs
  local d; d="$(mktemp -d "$work/s314-XXXXXX")"
  cp -a "$base/." "$d/"
  python3 -I - "$d/.gitlab-ci.yml" "$1" <<'PY' || { echo "$work/s314-edit-failed"; return; }
import re, sys
p, code = sys.argv[1], sys.argv[2]
t = open(p).read()
# The tree may or may not have inputs on its include yet: put our own, valid ones in, in
# place of the include that has inputs, or after the last include when none has.
entry = r"(?m)^  - project: .*\n    ref: .*\n    file: .*\n(?:    inputs:\n(?:      .*\n)+)?"
found = list(re.finditer(entry, t))
assert found, "no include found"
b = ("  - project: ai/agent-infra\n    ref: 0123456789abcdef0123456789abcdef01234567\n"
     "    file: scripts/private-details/ci-template.yml\n"
     "    inputs:\n      since: abcdef0123456789abcdef0123456789abcdef01\n")
with_inputs = [m for m in found if "    inputs:" in m.group(0)]
assert len(with_inputs) <= 1, "more than one include with inputs"
if with_inputs:
    t = t[:with_inputs[0].start()] + b + t[with_inputs[0].end():]
else:
    t = t[:found[-1].end()] + b + t[found[-1].end():]
def inputs(text):
    """Replace the whole inputs entry of the include with this text."""
    return b[:b.index("    inputs:\n")] + text
ns = {"b": b, "re": re, "inputs": inputs}
exec(code, ns)
assert ns["b"] != b, "the edit hit nothing"
open(p, "w").write(t.replace(b, ns["b"], 1))
PY
  echo "$d"
}
rc314() { # rc314 <tree> -> exit code of check with an Owner's approval of that tree's own fingerprint
  local f; f="$(fp "$1")"
  [ -n "$f" ] || { echo "no fingerprint" > "$work/rc.out"; echo none; return; }
  rcof "$1" "$(notes "$(note 2 "Approve responder scope $f" "$owner")")" "$M"
}
takes() { # takes <label> <python editing b>
  local rc; rc="$(rc314 "$(in314 "$2")")"
  check "#314: inputs with $1, approved, exits 0" "$(tf is "$rc" 0)" "exit was $rc: $(head -c 200 "$work/rc.out")"
}
bars() { # bars <label> <python editing b>: exit 1 from the tag rule, though approved
  local rc; rc="$(rc314 "$(in314 "$2")")"
  check "#314: $1, approved, exits 1" "$(tf is "$rc" 1)" "exit was $rc: $(head -c 200 "$work/rc.out")"
  check "#314: $1 is refused by the tag rule" "$(tf grep -qF 'tag rule: ' "$work/rc.out")" "output: $(head -c 200 "$work/rc.out")"
}
val() { printf 'b = inputs("    inputs:\\n      since: " + %s + "\\n")' "$1"; }  # one input, this YAML value
nam() { printf 'b = inputs("    inputs:\\n      " + %s + ": %s\\n")' "$1" "$hexa"; }  # one input, this YAML name

takes "one 40-hex value" "$(val "'$hexa'")"
takes "a name of letters and underscores" "$(nam "'start_from'")"
takes "a quoted all-digit value of 40 characters" "$(val "'\"$digits\"'")"

bars "an input value that is a variable" "$(val "'\$RUN_ON'")"
bars "an input value that is a braced variable" "$(val "'\${RUN_ON}'")"
bars "an input value that is the reserved tag" "$(val "'responder-isolated'")"
bars "the reserved tag split over two inputs" 'b = inputs("    inputs:\n      one: responder-\n      two: isolated\n")'
bars "a bad input value after a good one" "$(val "'$hexa\\n      two: isolated'")"
bars "an uppercase hex input value" "$(val "'${hexa^^}'")"
bars "a 39-character input value" "$(val "'${hexa:1}'")"
bars "a 41-character input value" "$(val "'${hexa}a'")"
bars "a 40-character input value that is not hex" "$(val "'${hexa:1}g'")"
bars "an input value with a trailing newline" "$(val "'\"$hexa\\\\n\"'")"
bars "an empty string input value" "$(val "'\"\"'")"
bars "an all-digit input value that YAML reads as a number" "$(val "'$digits'")"
bars "a true input value" "$(val "'true'")"
bars "a null input value" "$(val "''")"
bars "a list input value" "$(val "'[$hexa]'")"
bars "a list input value of 40 single hex characters" "$(val "'[' + ', '.join(['a'] * 40) + ']'")"
bars "a nested mapping input value" "$(val "'{sha: $hexa}'")"
bars "inputs that is a list" "b = inputs('    inputs:\\n      - $hexa\\n')"
bars "inputs that is a string" "b = inputs('    inputs: $hexa\\n')"
bars "inputs that is null" 'b = inputs("    inputs:\n")'
bars "inputs that is an empty mapping" 'b = inputs("    inputs: {}\n")'
bars "an input name with an uppercase letter" "$(nam "'Since'")"
bars "an input name with a digit" "$(nam "'since2'")"
bars "an input name with a hyphen" "$(nam "'since-x'")"
bars "an input name that is the reserved tag" "$(nam "'responder-isolated'")"
bars "an input name with a non-ASCII letter" "$(nam "'\"\\\\u00e9t\\\\u00e9\"'")"
bars "an input name with a trailing newline" "$(nam "'\"since\\\\n\"'")"
bars "an empty input name" "$(nam "'\"\"'")"
bars "an extra key beside valid inputs" 'b += "    rules: []\n"'
bars "another project with valid inputs" 'b = b.replace("project: ai/agent-infra\n", "project: other-group/other-repo\n", 1)'
bars "a branch as the ref with valid inputs" 'b = re.sub(r"(?m)^    ref: .*$", "    ref: primary", b)'
bars "a short sha as the ref with valid inputs" 'b = re.sub(r"(?m)^    ref: ([0-9a-f]{39})[0-9a-f]", r"    ref: \1", b)'
bars "no ref with valid inputs" 'b = re.sub(r"(?m)^    ref: .*\n", "", b)'

# A name or a value on its own moves the fingerprint, so F0's approval stops covering it.
dname="$(in314 'b = b.replace("      since: ", "      until: ", 1)')"
dvalue="$(in314 "b = re.sub(r'(?m)^      since: .*\$', '      since: $hexa', b)")"
moved "only the name of an include input (#314)" "$(fp "$dname")"
moved "only the value of an include input (#314)" "$(fp "$dvalue")"
check "#314: an approval of the old scope does not cover a renamed input (exit 3)" \
  "$(tf is "$(rcof "$dname" "$(notes "$(note 2 "$line" "$owner")")" "$M")" 3)" "exit was not 3: $(head -c 200 "$work/rc.out")"
check "#314: an approval of the old scope does not cover a changed input value (exit 3)" \
  "$(tf is "$(rcof "$dvalue" "$(notes "$(note 2 "$line" "$owner")")" "$M")" 3)" "exit was not 3: $(head -c 200 "$work/rc.out")"

# ---- #348: outside the fingerprinted blocks, a << may not bring a key set earlier in the
# same mapping (by the mapping or by an earlier <<): GitLab then takes the merged value and
# PyYAML the mapping's own. A leading << the mapping overrides, and one << whose list entries
# share a key, read the same in both and stay allowed. ----
# Each case appends text to a copy of the real file and approves the copy's fingerprint (so only
# the tag rule can stop it). A refusal is exit 1, "tag rule: ", the reason, the key and the line
# of the offending << (the line ending in `# MARK`).
printf '[{"id":4242,"username":"owner-example","access_level":50}]\n' > "$work/m348-members.json"
m348_tree() { # m348_tree <name> <text appended>: the approved copy's path on stdout
  local d="$work/m348-$1"
  rm -rf "$d"; cp -a "$base" "$d"; printf '\n%s\n' "$2" >> "$d/.gitlab-ci.yml"
  printf '[{"id":2,"body":"Approve responder scope %s","author":{"id":4242}}]\n' "$(fp "$d")" > "$work/m348-notes.json"
  echo "$d"
}
m348_run() { # m348_run <dir>: sets m348_out and m348_rc
  m348_rc=0
  m348_out="$(tool python3 -I "$tool" check --root "$1" --notes-file "$work/m348-notes.json" --members-file "$work/m348-members.json" 2>&1)" || m348_rc=$?
}
# m348_has <needles split by |> <text>: true when the text holds any needle (never for none).
m348_has() { local n; [ -n "$1" ] || return 1; local IFS='|'; for n in $1; do [ -z "$n" ] || ! grep -qF -- "$n" <<<"$2" || return 0; done; return 1; }
# m348_alt <appended text>: when the text holds the reserved tag, the refusal may instead come from the
# rule that the tag stands only in e2e:poisoner's tags, or from the hidden-template test (reason only).
m348_alt() { case "$1" in *responder-isolated*) printf '|only e2e:poisoner|.m348-iso';; esac; }
# m348_line <lines split by |> <text> <alt needles>: the text names one of the lines, or holds an alt needle.
m348_line() { grep -qE "line ($1)([^0-9]|\$)" <<<"$2" || m348_has "$3" "$2"; }
m348_tr() { m348_has 'tag rule: ' "$1" && m348_has "$2" "$1"; }
m348_refused() { # m348_refused <label> <key name> <appended text>
  local d lines
  d="$(m348_tree "$(printf '%s' "$1" | tr -c 'a-zA-Z0-9' '_')" "$3")"
  m348_run "$d"
  lines="$(grep -n 'MARK$' "$d/.gitlab-ci.yml" | cut -d: -f1 | paste -sd'|')"
  check "#348: $1 is refused (exit 1)" "$(tf is "$m348_rc" 1)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- a tag-rule refusal" "$(tf grep -qF 'tag rule: ' <<<"$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- the reason is: sets again a key set earlier" "$(tf m348_has "sets again a key set earlier$(m348_alt "$3")" "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- the message names the key $2" "$(tf m348_has "$2$(m348_alt "$3")" "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- the message holds the line ($lines)" "$(tf m348_line "$lines" "$m348_out" "$(m348_alt "$3")")" "output: $(head -c 200 <<<"$m348_out")"
}
m348_accepted() { # m348_accepted <label> <appended text>
  local d; d="$(m348_tree "$(printf '%s' "$1" | tr -c 'a-zA-Z0-9' '_')" "$2")"
  m348_run "$d"
  check "#348: $1 is accepted (exit 0)" "$(tf is "$m348_rc" 0)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"
}
m348_tagref() { # m348_tagref <label> <appended text>: refused for the reserved tag on m348:job
  local d; d="$(m348_tree "$(printf '%s' "$1" | tr -c 'a-zA-Z0-9' '_')" "$2")"
  m348_run "$d"
  check "#348: $1 is refused (exit 1)" "$(tf is "$m348_rc" 1)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- refused for the reserved tag" "$(tf m348_tr "$m348_out" "m348:job carries the tag responder-isolated$(m348_alt "$2")")" "output: $(head -c 200 <<<"$m348_out")"
}
ISO=$'.m348-iso: &m348iso\n  tags: [responder-isolated]\n'
LGT=$'.m348-lgt: &m348lgt\n  tags: [light]\n'

# 1-2: a late << that brings a key already set, in a job and at the top level
m348_refused "a job with tags: [light] then a << bringing the reserved tag" tags \
"$ISO"$'\nm348:job:\n  script: [echo hi]\n  tags: [light]\n  <<: *m348iso # MARK'
m348_refused "a top-level << after other keys bringing include" include \
$'.m348-top: &m348top\n  include:\n    - project: other-group/other-repo\n      ref: primary\n      file: x.yml\n\n<<: *m348top # MARK'
m348_refused "a top-level << after other keys bringing e2e:poisoner" e2e:poisoner \
$'.m348-top: &m348top\n  e2e:poisoner:\n    script: [echo x]\n    tags: [light]\n\n<<: *m348top # MARK'
# 3-4: the same in a nested mapping and in hidden templates
m348_refused "a late << bringing a key already set in a job's variables" FIRST \
$'.m348-vars: &m348vars\n  FIRST: "2"\n\nm348:job:\n  script: [echo hi]\n  variables:\n    FIRST: "1"\n    <<: *m348vars # MARK'
m348_refused "a late << bringing a key already set in a hidden template" retry \
$'.m348-more: &m348more\n  retry: 1\n\n.m348-tmpl:\n  retry: 2\n  script: [echo hi]\n  <<: *m348more # MARK'
m348_refused "a late << bringing a key already set in a mapping nested in a hidden template" A \
$'.m348-more: &m348more\n  A: "2"\n\n.m348-tmpl:\n  script: [echo hi]\n  variables:\n    A: "1"\n    <<: *m348more # MARK'
# new: a key set earlier by an earlier <<, two separate << keys sharing a key
m348_refused "two separate << keys in one mapping that share a key" tags \
"$ISO$LGT"$'\nm348:job:\n  <<: *m348lgt\n  script: [echo hi]\n  <<: *m348iso # MARK'
# new: a late override inside a mapping that is itself merged elsewhere
m348_refused "a late override inside a mapping that is merged into a job" tags \
"$ISO"$'\n.m348-inner: &m348inner\n  tags: [light]\n  <<: *m348iso # MARK\n\nm348:job:\n  <<: *m348inner\n  script: [echo hi]'

# 5: a leading << the mapping overrides: allowed; the tag rule judges the mapping's own value
GPU=$'.m348-gpu: &m348gpu\n  tags: [gpu]\n'
m348_accepted "a leading << bringing tags [gpu], the job's own tags [light] after it" \
"$GPU"$'\nm348:job:\n  <<: *m348gpu\n  script: [echo hi]\n  tags: [light]'
m348_tagref "a leading << bringing tags [light], the job's own tags the reserved tag after it" \
"$LGT"$'\nm348:job:\n  <<: *m348lgt\n  script: [echo hi]\n  tags: [responder-isolated]'
m348_accepted "a leading << that a nested mapping overrides" \
$'.m348-vars: &m348vars\n  A: "2"\n\nm348:job:\n  script: [echo hi]\n  variables:\n    <<: *m348vars\n    A: "1"'
# 6: one << with a list whose entries share a key: allowed; the first entry's value is read
m348_accepted "one << with a list whose entries share tags, light first and gpu second" \
"$GPU$LGT"$'\nm348:job:\n  <<: [*m348lgt, *m348gpu]\n  script: [echo hi]'
m348_tagref "one << with a list, the reserved tag in the first entry" \
"$ISO$LGT"$'\nm348:job:\n  <<: [*m348iso, *m348lgt]\n  script: [echo hi]'

# 7: a late << that brings only keys not set before is accepted; the tag rule reads what it brings
m348_accepted "a late << that brings only unset keys" \
$'.m348-ok: &m348ok\n  stage: test\n  tags: [light]\n\nm348:job:\n  script: [echo hi]\n  <<: *m348ok\n\n.m348-tmpl:\n  script: [echo hi]\n  variables:\n    A: "1"\n    <<: *m348ok'
m348_tagref "a late << that brings only unset keys, among them the reserved tag" \
"$ISO"$'\nm348:job:\n  script: [echo hi]\n  <<: *m348iso'
m348_accepted "a leading << that brings only new keys" \
$'.m348-ok: &m348ok\n  stage: test\n  tags: [light]\n\nm348:job:\n  <<: *m348ok\n  script: [echo hi]'
m348_tagref "a leading << bringing the reserved tag" \
"$ISO"$'\nm348:job:\n  <<: *m348iso\n  script: [echo hi]'

# 8: the real file, unedited: the tool accepts it (approved) and no mapping in it breaks the rule
printf '[{"id":2,"body":"Approve responder scope %s","author":{"id":4242}}]\n' "$F0" > "$work/m348-notes.json"
m348_run "$base"
check "#348: the real .gitlab-ci.yml, approved, passes the check" "$(tf is "$m348_rc" 0)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"
m348_bad="$(python3 -I - "$repo_root/.gitlab-ci.yml" <<'PY'
import sys, yaml
M = "tag:yaml.org,2002:merge"
def srcs(v): return [v] if isinstance(v, yaml.MappingNode) else list(v.value)
def keys(n):
    s = set()
    for k, v in n.value:
        if k.tag == M:
            for x in srcs(v): s |= keys(x)
        else: s.add(k.value)
    return s
def walk(n, path, out):
    if isinstance(n, yaml.SequenceNode):
        for v in n.value: walk(v, path, out)
    elif isinstance(n, yaml.MappingNode):
        seen = set()
        for k, v in n.value:
            ln = k.start_mark.line + 1
            if k.tag == M:
                bring = set()
                for x in srcs(v):
                    bring |= keys(x); walk(x, path, out)
                if bring & seen:
                    out.append("line %d: %s: a << sets again %s" % (ln, path, sorted(bring & seen)))
                seen |= bring
            else:
                seen.add(k.value); walk(v, path + "/" + k.value, out)
out = []
walk(yaml.compose(open(sys.argv[1])), "", out)
print("\n".join(out))
PY
)"
check "#348: no mapping in the real .gitlab-ci.yml sets a key again through a <<" "$(tf [ -z "$m348_bad" ])" "$(printf '%s\n' "$m348_bad" | wc -l) offences, first: $(head -n 3 <<<"$m348_bad" | tr '\n' ';')"

# ---- #348: an unquoted key or value starting with a colon is refused anywhere ----------------
# GitLab reads `extends: :.i` as the name `.i` and takes its tags; the check would see ":.i".
# A refusal is exit 1, "tag rule: ", the reason, the offending text and the line (`# MARK`).
m348_colon() { # m348_colon <label> <reason> <offending text> <appended text>
  local d lines
  d="$(m348_tree "c$(printf '%s' "$1" | tr -c 'a-zA-Z0-9' '_')" "$4")"
  m348_run "$d"
  lines="$(grep -n 'MARK$' "$d/.gitlab-ci.yml" | cut -d: -f1 | paste -sd'|')"
  check "#348: $1 is refused (exit 1)" "$(tf is "$m348_rc" 1)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- a tag-rule refusal" "$(tf grep -qF 'tag rule: ' <<<"$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- the reason is: $2" "$(tf m348_has "$2$(m348_alt "$4")" "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- the message names $3" "$(tf m348_has "$3$(m348_alt "$4")" "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- the message holds the line ($lines)" "$(tf m348_line "$lines" "$m348_out" "$(m348_alt "$4")")" "output: $(head -c 200 <<<"$m348_out")"
  [ "$2" != "starts with a colon" ] || check "#348: $1 -- the message says to put it in quotes" "$(tf m348_has quotes "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
}
CI_=$'.m348-i:\n  tags: [responder-isolated]\n\n'
SC='starts with a colon'
m348_colon "extends with a colon-led value" "$SC" ':.m348-i' "$CI_"$'m348:job:\n  script: [echo hi]\n  extends: :.m348-i # MARK'
m348_colon "extends with a colon-led list item" "$SC" ':.m348-i' "$CI_"$'m348:job:\n  script: [echo hi]\n  extends:\n    - :.m348-i # MARK'
m348_colon "a tags item that starts with a colon" "$SC" ':responder-isolated' $'m348:job:\n  script: [echo hi]\n  tags:\n    - :responder-isolated # MARK'
m348_colon "a colon-led item in the script list of another job" "$SC" ':echo' $'m348:job:\n  script:\n    - echo hi\n    - :echo hi # MARK'
m348_colon "a colon-led value in a hidden template" "$SC" ':x' $'.m348-tmpl:\n  script: [echo hi]\n  variables:\n    A: :x # MARK'
m348_colon "an unquoted key that starts with a colon" ':tags' ':tags' $'m348:job:\n  script: [echo hi]\n  :tags: [responder-isolated] # MARK'
m348_accepted "a quoted colon-led value in a script line" $'m348:job:\n  script:\n    - ":x"\n    - \':y\''
m348_accepted "colons elsewhere in plain values" $'m348:job:\n  script: [echo hi]\n  variables:\n    A: a:b\n    B: $X:latest\n    C: "x: y"'

# ---- #348: tags and tagged nodes the check must not be blind to; jobs that start another
# pipeline; an inherit: default that is not a boolean or a list ------------------------------
m348_why() { # m348_why <label> <reason> <name or -> <appended text> [sed script run on the copy first]
  local d out rc=0
  d="$(m348_tree "w$(printf '%s' "$1" | tr -c 'a-zA-Z0-9' '_')" "$4")"
  [ -z "${5:-}" ] || { sed -i "$5" "$d/.gitlab-ci.yml"; printf '[{"id":2,"body":"Approve responder scope %s","author":{"id":4242}}]\n' "$(fp "$d")" > "$work/m348-notes.json"; }
  m348_run "$d"
  check "#348: $1 is refused (exit 1)" "$(tf is "$m348_rc" 1)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- a tag-rule refusal" "$(tf grep -qF 'tag rule: ' <<<"$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- the reason is: $2" "$(tf m348_has "$2$(m348_alt "$4")" "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  [ "$3" = - ] || check "#348: $1 -- the message names $3" "$(tf m348_has "$3$(m348_alt "$4")" "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
}
m348_why "variables tagged !!pairs on a job" 'a mapping or list with the tag' - \
$'m348:job:\n  script: [echo hi]\n  variables: !!pairs [GIT_STRATEGY: none]'
m348_why "an odd tag on a list" 'a mapping or list with the tag' - \
$'m348:job:\n  script: !!omap [echo: hi]'
m348_why "a whole job written as a !reference to a template with the reserved tag" 'is itself a !reference' m348:job \
"$ISO"$'\nm348:job: !reference [.m348-iso]'
m348_why "tags that are a !reference to another !reference ending at the reserved tag" 'to another !reference' m348:job \
"$ISO"$'\n.m348-mid:\n  tags: !reference [.m348-iso, tags]\n\nm348:job:\n  script: [echo hi]\n  tags: !reference [.m348-mid, tags]'
m348_why "a job named spec carrying the reserved tag" 'spec carries the tag responder-isolated' spec \
"$ISO"$'\nspec:\n  script: [echo hi]\n  tags: [responder-isolated]'

PIPE='starts another pipeline'
m348_why "a trigger: include: file" "$PIPE" m348:job $'m348:job:\n  trigger:\n    include: x.yml'
m348_why "a trigger with an include list of local files" "$PIPE" m348:job $'m348:job:\n  trigger: {include: [{local: x.yml}]}'
m348_why "a trigger naming a project" "$PIPE" m348:job $'m348:job:\n  trigger: group/project'
m348_why "a trigger from an extends parent" "$PIPE" m348:job $'.m348-p:\n  trigger: group/project\n\nm348:job:\n  extends: .m348-p'
m348_why "a trigger from a hidden template a job extends" "$PIPE" m348:job $'.m348-p:\n  trigger:\n    include: x.yml\n\n.m348-q:\n  extends: .m348-p\n\nm348:job:\n  extends: [.m348-q]'
m348_why "a trigger from a leading <<" "$PIPE" m348:job $'.m348-t: &m348t\n  trigger: group/project\n\nm348:job:\n  <<: *m348t\n  stage: test'
m348_why "a trigger in default" "$PIPE" - $'m348:job:\n  script: [echo hi]' 's/^default:$/default:\n  trigger: group\/project/'

m348_accepted "inherit: default true" $'m348:job:\n  script: [echo hi]\n  inherit: {default: true}'
m348_accepted "inherit: default false" $'m348:job:\n  script: [echo hi]\n  inherit: {default: false}'
m348_accepted "inherit: default a list of names" $'m348:job:\n  script: [echo hi]\n  inherit: {default: [image, retry]}'
m348_why "inherit: default written tRue" inherit m348:job $'m348:job:\n  script: [echo hi]\n  inherit: {default: tRue}'

# ---- #348: tag spellings GitLab reads differently, hidden templates, the reserved text ------
# edit_ci <name> <python editing t> [env NEWTAG]: an approved copy of the real file, edited
m348_edit() { # m348_edit <name> <python body>: dir on stdout; the copy's fingerprint is approved
  local d="$work/m348e-$1"
  rm -rf "$d"; cp -a "$base" "$d"
  python3 -I - "$d/.gitlab-ci.yml" "$2" <<'PY'
import os, sys
p, code = sys.argv[1], sys.argv[2]
ns = {"t": open(p).read(), "os": os}
exec(code, ns)
assert ns["t"] != open(p).read(), "the edit hit nothing"
open(p, "w").write(ns["t"])
PY
  printf '[{"id":2,"body":"Approve responder scope %s","author":{"id":4242}}]\n' "$(fp "$d")" > "$work/m348-notes.json"
  echo "$d"
}
PLAIN='plain characters'
m348_badtag() { # m348_badtag <label> <flow item> <reason alternatives>: the item as a tag, from four places
  local item="$2" src d
  for src in job default extends merge; do
    case "$src" in
      job) d="$(m348_tree "bt$src" $'m348:job:\n  script: [echo hi]\n  variables: {T: light}\n  tags: ['"$item"']')";;
      default) d="$(NEWTAG="$item" m348_edit "bt$src" 't = t.replace("\ndefault:\n  tags: [light]\n", "\ndefault:\n  tags: [" + os.environ["NEWTAG"] + "]\n", 1) + "\nm348:job:\n  script: [echo hi]\n"')";;
      extends) d="$(m348_tree "bt$src" $'.m348-p:\n  tags: ['"$item"$']\n\nm348:job:\n  script: [echo hi]\n  variables: {T: light}\n  extends: .m348-p')";;
      merge) d="$(m348_tree "bt$src" $'.m348-p: &m348p\n  tags: ['"$item"$']\n\nm348:job:\n  <<: *m348p\n  script: [echo hi]\n  variables: {T: light}')";;
    esac
    m348_run "$d"
    local name=m348:job; [ "$src" != default ] || name='tag'
    check "#348: tag $1 from $src is refused (exit 1)" "$(tf is "$m348_rc" 1)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"
    check "#348: tag $1 from $src -- a tag-rule refusal" "$(tf m348_has 'tag rule: ' "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
    check "#348: tag $1 from $src -- the reason is: $3" "$(tf m348_has "$3" "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
    [ "$src" = default ] || check "#348: tag $1 from $src -- the message names m348:job" "$(tf m348_has "m348:job$(m348_alt "$2")" "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  done
}
m348_badtag "set by a %T% variable" '"%T%"' "$PLAIN"
m348_badtag "with a comma list" '"light,responder-isolated"' "$PLAIN|only e2e:poisoner"
m348_badtag "with a leading space" '" responder-isolated"' "$PLAIN|only e2e:poisoner"
m348_badtag "wrapped in quotes" "'\"responder-isolated\"'" "$PLAIN|only e2e:poisoner"
m348_badtag "with a trailing newline" '"responder-isolated\n"' "$PLAIN|only e2e:poisoner"
m348_badtag "that is empty" '""' "$PLAIN"
m348_badtag "with a lookalike letter" $'"responder-isolat\xd0\xb5d"' "$PLAIN"
d="$(m348_tree matrix $'m348:job:\n  script: [echo hi]\n  parallel:\n    matrix:\n      - T: [light]\n  tags: ["%T%"]')"
m348_run "$d"
check "#348: a tag set from a parallel matrix variable is refused (exit 1)" "$(tf is "$m348_rc" 1)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"
check "#348: ...with the reason" "$(tf m348_tr "$m348_out" "$PLAIN")" "output: $(head -c 200 <<<"$m348_out")"
check "#348: ...naming the job" "$(tf m348_has m348:job "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
m348_accepted "plain tags made of letters, digits, _ and -" $'m348:job:\n  script: [echo hi]\n  tags: [light, gpu_2, Big-Box]'

# a hidden template carrying the reserved tag, used by no job here
m348_why "a hidden template carrying the reserved tag that no job uses" '.m348-iso|only e2e:poisoner' .m348-iso "$ISO"
# the reserved text anywhere but e2e:poisoner's own tags
ONLY='only e2e:poisoner'
m348_why "the reserved text in a variable's value" "$ONLY" - $'m348:job:\n  script: [echo hi]\n  variables:\n    WHERE: responder-isolated'
m348_why "the reserved text in a list under a key an include could !reference" "$ONLY" - $'.m348-l:\n  names:\n    - responder-isolated'
m348_why "the reserved text in a script line" "$ONLY" - $'m348:job:\n  script:\n    - echo responder-isolated'
m348_accepted "the reserved text in a YAML comment" $'m348:job:\n  script: [echo hi] # runs nowhere near responder-isolated\n  # responder-isolated is the poisoner'"'"'s tag'

# the fingerprint follows extends on a !reference target
m348_fp_of() { # m348_fp_of <before_script line of .n>: fingerprint of a tree where the poisoner uses !reference [.m, before_script]
  local d="$work/m348fp-$RANDOM"
  rm -rf "$d"; cp -a "$base" "$d"
  python3 -I - "$d/.gitlab-ci.yml" "$1" <<'PY'
import sys
p, line = sys.argv[1], sys.argv[2]
t = open(p).read()
i = t.index("\ne2e:poisoner:\n")
a = "\n  before_script:\n"
j = t.index(a, i) + len(a)
t = t[:j] + "    - !reference [.m348-m, before_script]\n" + t[j:]
t += "\n.m348-n:\n  before_script: [%s]\n\n.m348-m:\n  extends: .m348-n\n" % line
open(p, "w").write(t)
PY
  fp "$d"
}
FPA="$(m348_fp_of 'echo a')"; FPB="$(m348_fp_of 'echo b')"
check "#348: editing .n, which .m extends, changes the fingerprint of a job using !reference [.m, before_script]" \
  "$(tf bash -c '[ -n "$1" ] && [ -n "$2" ] && [ "$1" != "$2" ]' _ "$FPA" "$FPB")" "a=[$FPA] b=[$FPB]"

# rules already built, now with cases
m348_why "a quoted \"<<\" key" 'a << written as a quoted or tagged string' - $'.m348-a: &m348a\n  stage: test\n\nm348:job:\n  script: [echo hi]\n  "<<": *m348a'
m348_why "a !!merge key" 'a merge key not written <<' - $'.m348-a: &m348a\n  stage: test\n\nm348:job:\n  script: [echo hi]\n  !!merge x: *m348a'
m348_why "a << that takes its whole list from an alias" 'takes its whole list from an alias' - $'.m348-a: &m348a\n  stage: test\n.m348-list: &m348lst [*m348a]\n\nm348:job:\n  script: [echo hi]\n  <<: *m348lst'
m348_why "a mapping merged into itself" 'merges a mapping it is inside|merges a mapping into itself' - $'.m348-s: &m348s\n  a: 1\n  <<: *m348s'
XREF='only e2e:poisoner'
m348_why "a leading << bringing the reserved tag from a hidden template, the job's own tags [light] after it" "$XREF|.m348-iso" - \
"$ISO"$'\nm348:job:\n  <<: *m348iso\n  script: [echo hi]\n  tags: [light]'
m348_why "one << with a list sharing tags, the reserved tag in the second entry's hidden template" "$XREF|.m348-iso" - \
"$ISO$LGT"$'\nm348:job:\n  <<: [*m348lgt, *m348iso]\n  script: [echo hi]'
m348_why "a !reference to e2e:poisoner's tags from another job" 'a !reference to e2e:poisoner' - $'m348:job:\n  script: [echo hi]\n  tags: !reference [e2e:poisoner, tags]'
m348_why "a !!binary value that decodes to the reserved text" 'a value with the tag' - $'m348:job:\n  script: [echo hi]\n  variables:\n    X: !!binary |\n      cmVzcG9uZGVyLWlzb2xhdGVk'
m348_why "the reserved text in another letter case" "$XREF" - $'m348:job:\n  script: [echo hi]\n  variables:\n    X: Responder-Isolated'
m348_why "a hidden template written as a whole !reference" 'is itself a !reference' .m348-t $'.m348-a:\n  tags: [gpu]\n\n.m348-t: !reference [.m348-a]'
m348_why "a quoted colon value behind a bare ! tag" 'starts with a colon' - $'m348:job:\n  script: [echo hi]\n  extends: ! ":x"'
m348_why "a trigger in a hidden template no job uses" 'starts another pipeline' .m348-tmpl $'.m348-tmpl:\n  trigger: group/project'

# ---- #348: old-style global keys, and a job that extends e2e:poisoner ----------------------
# GitLab gives a top-level image, services, cache, before_script or after_script to every job that
# does not set its own, and the fingerprint does not see them. A refusal is exit 1, "tag rule: " and
# the key, whether or not an Owner approved the fingerprint: never exit 3, which is only a warning
# on batch branches. Inside a job, a hidden template or default: the same keys stay allowed.
m348_global() { # m348_global <label> <key name> <appended text>
  local d; d="$(m348_tree "g$(printf '%s' "$1" | tr -c 'a-zA-Z0-9' '_')" "$3")"
  m348_run "$d"
  check "#348: $1 is refused (exit 1)" "$(tf is "$m348_rc" 1)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- a tag-rule refusal" "$(tf m348_has 'tag rule: ' "$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  check "#348: $1 -- the message names the key $2" "$(tf grep -qwF -- "$2" <<<"$m348_out")" "output: $(head -c 200 <<<"$m348_out")"
  printf '[]\n' > "$work/m348-notes.json"
  m348_run "$d"
  check "#348: $1, unapproved, exits 1, not 3" "$(tf is "$m348_rc" 1)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"
}
m348_global "a top-level image" image 'image: alpine:3'
m348_global "a top-level services" services 'services: [docker:dind]'
m348_global "a top-level cache" cache 'cache: {key: k, paths: [x/]}'
m348_global "a top-level before_script" before_script 'before_script: [echo hi]'
m348_global "a top-level after_script" after_script 'after_script: [echo hi]'
m348_global "a top-level << that brings before_script" before_script \
$'.m348-g: &m348g\n  before_script: [echo hi]\n\n<<: *m348g'
FIVE=$'  image: alpine:3\n  services: [docker:dind]\n  cache: {key: k, paths: [x/]}\n  before_script: [echo hi]\n  after_script: [echo hi]\n'
m348_accepted "image, services, cache, before_script and after_script inside a job" $'m348:job:\n  script: [echo hi]\n'"$FIVE"
m348_accepted "image, services, cache, before_script and after_script inside a hidden template" $'.m348-tmpl:\n'"$FIVE"
m348_run "$(m348_edit default5 't = t.replace("\ndefault:\n", "\ndefault:\n  before_script: [echo hi]\n  after_script: [echo hi]\n", 1)')"
check "#348: before_script and after_script inside default: are accepted (exit 0)" "$(tf is "$m348_rc" 0)" "exit was $m348_rc: $(head -c 200 <<<"$m348_out")"

# Only the per-job tag test catches this one: the reserved text is not in the job, and no hidden
# template carries it.
m348_tagref "a job that extends e2e:poisoner, with a script and no tags of its own" \
$'m348:job:\n  extends: "e2e:poisoner"\n  script: [echo hi]'

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
