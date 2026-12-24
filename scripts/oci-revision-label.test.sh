#!/usr/bin/env bash
# Every image build:images builds carries the commit it was built from (#351).
#
# Each `docker build` in build:images passes
# `--label org.opencontainers.image.revision=$CI_COMMIT_SHA` (braces and
# double quotes allowed). It is set once, in the build command, and in no
# Dockerfile. A fixed value, another variable, single quotes (no expansion) or
# a label only in a comment do not count. Companion to
# scripts/oci-source-label.test.sh (#167).
#
# Cases: the real tree, then made-up copies showing the check passes and fails
# correctly. Runs in lint:scripts (every scripts/*.test.sh); needs python3 with
# PyYAML.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
pass=0; fail=0
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT

check() { # name, ok(0/1), detail
  if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"
  else fail=$((fail + 1)); echo "FAIL $1: $3"; fi
}

# report <root>: prints "ok" or "bad\t<why>" lines.
report() {
  python3 -I - "$1" <<'PY'
import re, sys, os, glob, yaml
KEY = "org.opencontainers.image.revision"
GOOD = ("$CI_COMMIT_SHA", "${CI_COMMIT_SHA}")
root = sys.argv[1]
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
try:
    doc = yaml.load(open(os.path.join(root, ".gitlab-ci.yml")), Loader=L)
    script = "\n".join(str(s) for s in doc["build:images"]["script"])
except Exception as e:
    print("bad\tcannot read build:images: %s" % e); sys.exit(0)
# Comments never count: drop whole-line comments before looking.
script = "\n".join(l for l in script.split("\n") if not l.lstrip().startswith("#"))
cmds = re.findall(r"\bdocker build\b(?:[^\n]*\\\n)*[^\n]*", script)
if not cmds:
    print("bad\tno docker build in build:images")
for c in cmds:
    c = re.sub(r"\\\n", " ", c)
    ok = False
    for tok in re.findall(r"--label(?:=|\s+)(\S+)", c):
        tok = tok.replace('"', "")
        if tok.startswith(KEY + "=") and tok[len(KEY) + 1:] in GOOD:
            ok = True
    if not ok:
        print("bad\tdocker build without --label %s=$CI_COMMIT_SHA: %s" % (KEY, c.strip()[:60]))
for df in glob.glob(os.path.join(root, "build", "**", "Dockerfile*"), recursive=True):
    if KEY in open(df).read():
        print("bad\t%s sets the revision label; it belongs in the build command only" % df)
print("ok")
PY
}

# expect <name> <root> <pass|fail>
expect() {
  local out bad=0
  out="$(report "$2")"
  if printf '%s\n' "$out" | grep -q '^bad'; then bad=1; printf '%s\n' "$out" | grep '^bad' | sed 's/^/     /'; fi
  if [ "$3" = pass ]; then
    check "$1" "$bad" "build:images does not label every image with the commit"
  else
    check "$1" "$((1 - bad))" "expected the check to reject this config"
  fi
}

# mkfix <dir> <label args> [comment line] [dockerfile]
mkfix() {
  local d="$1" lab="$2" cm="${3:-}" df="${4:-}"
  mkdir -p "$d/build/a"
  {
    echo 'build:images:'
    echo '  script:'
    echo '    - |'
    echo '      for name in a; do'
    [ -z "$cm" ] || echo "        $cm"
    echo "        docker build --build-arg V=1 $lab \\"
    echo '          --file "build/${name}/Dockerfile" .'
    echo '      done'
  } > "$d/.gitlab-ci.yml"
  printf 'FROM scratch\n%s\n' "$df" > "$d/build/a/Dockerfile"
}

K=org.opencontainers.image.revision
mkfix "$tmp/plain"   "--label $K=\$CI_COMMIT_SHA"
mkfix "$tmp/braces"  "--label \"$K=\${CI_COMMIT_SHA}\""
mkfix "$tmp/missing" "--label org.opencontainers.image.source=x"
mkfix "$tmp/literal" "--label $K=0123456789abcdef"
mkfix "$tmp/othervar" "--label $K=\$CI_COMMIT_SHORT_SHA"
mkfix "$tmp/single"  "--label '$K=\$CI_COMMIT_SHA'"
mkfix "$tmp/comment" "" "# --label $K=\$CI_COMMIT_SHA"
mkfix "$tmp/dockerfile" "--label $K=\$CI_COMMIT_SHA" "" "LABEL $K=x"

expect "fixture: --label with \$CI_COMMIT_SHA passes" "$tmp/plain" pass
expect "fixture: quoted \${CI_COMMIT_SHA} passes" "$tmp/braces" pass
expect "fixture: label missing is rejected" "$tmp/missing" fail
expect "fixture: fixed literal value is rejected" "$tmp/literal" fail
expect "fixture: another variable is rejected" "$tmp/othervar" fail
expect "fixture: single quotes are rejected" "$tmp/single" fail
expect "fixture: label only in a comment is rejected" "$tmp/comment" fail
expect "fixture: label also in a Dockerfile is rejected" "$tmp/dockerfile" fail
expect "build:images: every docker build carries the revision label" "$repo_root" pass

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
