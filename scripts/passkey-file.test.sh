#!/bin/sh
# Tests for scripts/passkey-file.sh (ai/birdcage#343); the same script and test as syenm.
#
# The script keeps frontend/src/lib/passkey.ts byte for byte equal to
# browser/passkey.ts in the gauntlet version go.mod names. It is found through
# `go list -m -f {{.Dir}} github.com/tomlawesome/gauntlet`, run in the
# repository root. Here a throwaway repository holds a copy of the script and
# a fake `go` leads the PATH: it answers only those exact arguments, only when
# run in that root, and fails on anything else. No network, no real gauntlet.
#   check  exit 0 identical; exit 1 differ or copy missing (stderr names
#          frontend/src/lib/passkey.ts and says to run scripts/passkey-file.sh copy)
#   copy   copy made identical, writable even from a read-only source
#   both   go fails / empty dir / no browser/passkey.ts: non-zero, stderr
#          message, copy untouched
#   other  any other argument or none: exit 2, usage on stderr, nothing changed
set -u
here=$(cd "$(dirname "$0")" && pwd)
src="$here/passkey-file.sh"
dir=$(mktemp -d)
cleanup() { chmod -R u+w "$dir" 2>/dev/null; rm -rf "$dir"; }
trap cleanup EXIT
fail=0
pass=0

ok() { pass=$((pass + 1)); echo "ok   $1"; }
bad() { fail=$((fail + 1)); echo "FAIL $1"; }

if [ ! -f "$src" ]; then
  bad "scripts/passkey-file.sh exists"
  echo "FAIL the script is missing: $src"
  exit 1
fi

repo="$dir/repo"
mod="$dir/mod"
bin="$dir/bin"
copy="$repo/frontend/src/lib/passkey.ts"
mkdir -p "$repo/scripts" "$repo/frontend/src/lib" "$bin" "$dir/elsewhere"
cp "$src" "$repo/scripts/passkey-file.sh"
printf 'module example.test/birdcage\n' > "$repo/go.mod"

# Fake go. FAKE_GO_MODE: ok (print $FAKE_GO_DIR), empty (print nothing), fail.
cat > "$bin/go" <<'G'
#!/bin/sh
if [ "$#" -ne 5 ] || [ "$1" != list ] || [ "$2" != -m ] || [ "$3" != -f ] \
  || [ "$4" != '{{.Dir}}' ] || [ "$5" != github.com/tomlawesome/gauntlet ]; then
  echo "fake go: unexpected arguments: $*" >&2
  exit 97
fi
if [ "$(pwd -P)" != "$FAKE_GO_ROOT" ]; then
  echo "fake go: run in $(pwd -P), not the repository root" >&2
  exit 98
fi
case $FAKE_GO_MODE in
  ok) printf '%s\n' "$FAKE_GO_DIR" ;;
  empty) echo ;;
  fail) echo "go: module lookup failed" >&2; exit 1 ;;
  *) exit 99 ;;
esac
G
chmod +x "$bin/go"
FAKE_GO_ROOT=$(cd "$repo" && pwd -P)
export FAKE_GO_ROOT

# run <mode> <cwd> [args...]: sets rc, out (stdout), err (stderr).
run() {
  mode=$1; cwd=$2; shift 2
  out=$(cd "$cwd" && PATH="$bin:$PATH" FAKE_GO_MODE=$mode FAKE_GO_DIR=$mod \
    sh "$repo/scripts/passkey-file.sh" "$@" 2>"$dir/err"); rc=$?
  err=$(cat "$dir/err")
}
# A read-only original, like Go's module cache.
set_orig() { # content (printf format)
  chmod -R u+w "$mod" 2>/dev/null; rm -rf "$mod"; mkdir -p "$mod/browser"
  printf "$1" > "$mod/browser/passkey.ts"
  chmod a-w "$mod/browser/passkey.ts" "$mod/browser" "$mod"
}
set_copy() { rm -f "$copy"; printf "$1" > "$copy"; }
same() { cmp -s "$1" "$2"; }
names_copy() { case $err in *frontend/src/lib/passkey.ts*) return 0 ;; esac; return 1; }
says_copy_cmd() { case $err in *"scripts/passkey-file.sh copy"*) return 0 ;; esac; return 1; }

ORIG='export const a = 1;\nexport const b = "\xc3\xa9";\n'

# --- check: identical
set_orig "$ORIG"; set_copy "$ORIG"
run ok "$repo" check
[ "$rc" -eq 0 ] && ok "check, identical: exit 0" || bad "check, identical: want 0, got $rc ($err)"
run ok "$dir/elsewhere" check
[ "$rc" -eq 0 ] && ok "check, run from another directory: exit 0" || bad "check, other cwd: want 0, got $rc ($err)"

# --- check: differs
for case in "one byte differs|export const a = 2;\nexport const b = \"\\xc3\\xa9\";\n" \
            "trailing newline missing|export const a = 1;\nexport const b = \"\\xc3\\xa9\";" \
            "extra trailing newline|export const a = 1;\nexport const b = \"\\xc3\\xa9\";\n\n" \
            "empty copy|"; do
  name=${case%%|*}; body=${case#*|}
  set_orig "$ORIG"; set_copy "$body"
  before=$(cksum < "$copy")
  run ok "$repo" check
  if [ "$rc" -eq 1 ]; then ok "check, $name: exit 1"; else bad "check, $name: want 1, got $rc"; fi
  if names_copy && says_copy_cmd; then ok "check, $name: message names file and fix"; else bad "check, $name: message: $err"; fi
  [ "$(cksum < "$copy")" = "$before" ] && ok "check, $name: copy untouched" || bad "check, $name: copy changed"
done

# --- check: copy missing
set_orig "$ORIG"; rm -f "$copy"
run ok "$repo" check
[ "$rc" -eq 1 ] && ok "check, copy missing: exit 1" || bad "check, copy missing: want 1, got $rc"
if names_copy && says_copy_cmd; then ok "check, copy missing: message names file and fix"; else bad "check, copy missing: message: $err"; fi
[ ! -e "$copy" ] && ok "check, copy missing: nothing created" || bad "check, copy missing: file created"

# --- copy
set_orig "$ORIG"; set_copy 'stale\n'
run ok "$repo" copy
[ "$rc" -eq 0 ] && ok "copy, stale copy: exit 0" || bad "copy, stale copy: want 0, got $rc ($err)"
same "$mod/browser/passkey.ts" "$copy" && ok "copy, stale copy: now identical" || bad "copy, stale copy: not identical"
[ -w "$copy" ] && ok "copy: result is writable" || bad "copy: result is not writable"
run ok "$repo" check
[ "$rc" -eq 0 ] && ok "copy then check: exit 0" || bad "copy then check: want 0, got $rc"
run ok "$repo" copy
[ "$rc" -eq 0 ] && same "$mod/browser/passkey.ts" "$copy" && [ -w "$copy" ] \
  && ok "copy twice: works, identical, writable" || bad "copy twice: rc=$rc ($err)"

set_orig "$ORIG"; rm -f "$copy"
run ok "$dir/elsewhere" copy
[ "$rc" -eq 0 ] && same "$mod/browser/passkey.ts" "$copy" && ok "copy, copy missing, other cwd: created identical" || bad "copy, missing copy: rc=$rc ($err)"

set_orig 'no newline at end'; set_copy 'x\n'
run ok "$repo" copy
same "$mod/browser/passkey.ts" "$copy" && ok "copy, original without final newline: identical" || bad "copy, no final newline: not identical"

# --- failures, for both commands: nothing changes, check never passes
fails() { # name mode: needs an original state set by the caller
  for cmd in check copy; do
    set_copy 'keep me\n'
    before=$(cksum < "$copy")
    run "$2" "$repo" $cmd
    if [ "$rc" -ne 0 ] && [ -n "$err" ]; then ok "$1, $cmd: non-zero with a message"; else bad "$1, $cmd: rc=$rc, stderr '$err'"; fi
    [ "$(cksum < "$copy")" = "$before" ] && ok "$1, $cmd: copy untouched" || bad "$1, $cmd: copy changed"
  done
}
set_orig "$ORIG"
fails "go list fails" fail
fails "go prints an empty directory" empty
# the copy equals what a stale module would hold: check still must not pass
set_orig "$ORIG"; chmod -R u+w "$mod"; rm -f "$mod/browser/passkey.ts"
fails "version without browser/passkey.ts" ok
chmod -R u+w "$mod"; rm -rf "$mod"; mkdir -p "$mod"
fails "directory without browser/" ok
# missing copy and failing go: check must not pass and must not create it
rm -f "$copy"; run fail "$repo" copy
[ "$rc" -ne 0 ] && [ ! -e "$copy" ] && ok "go list fails, copy missing: copy creates nothing" || bad "go fails, copy missing: rc=$rc"
set_orig "$ORIG"; set_copy "$ORIG"; chmod -R u+w "$mod"; rm -rf "$mod/browser"
run ok "$repo" check
[ "$rc" -ne 0 ] && ok "no original, identical-looking copy: check does not pass" || bad "no original: check passed"

# --- usage
set_orig "$ORIG"; set_copy 'keep me\n'
before=$(cksum < "$copy")
for argset in "" "bogus" "Check" "check copy" "copy check" "--help" "check extra"; do
  # shellcheck disable=SC2086 # $argset is split on purpose: each word is one argument
  run ok "$repo" $argset
  if [ "$rc" -eq 2 ] && [ -n "$err" ] && [ -z "$out" ]; then ok "arguments '$argset': exit 2, usage on stderr"; else bad "arguments '$argset': rc=$rc stderr '$err' stdout '$out'"; fi
  [ "$(cksum < "$copy")" = "$before" ] && ok "arguments '$argset': nothing changed" || bad "arguments '$argset': copy changed"
done
run ok "$repo" ""
[ "$rc" -eq 2 ] && ok "empty-string argument: exit 2" || bad "empty-string argument: want 2, got $rc"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
