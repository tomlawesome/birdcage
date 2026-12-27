#!/usr/bin/env bash
# #313: an operator refused for sign-in data in the old sealed format is
# sent to docs/configuration.md by section name. That section must exist and
# name the command, and every section a sign-in error quotes must be a real
# heading. Each checker prints one line per violation (nothing when clean);
# the self-tests feed them fixtures so they cannot pass blindly.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass=0; fail=0

section="Sign-in data in the old format"

# has_heading <doc> <title>: a markdown heading, outside a code fence, that
# is the title, alone or followed by a colon and more ("The key file: ...").
has_heading() {
  awk -v title="$2" '
    /^[[:space:]]*(```|~~~)/ { fence = !fence; next }
    !fence && /^#+ / { sub(/^#+ +/, ""); sub(/[ \t]+$/, ""); if ($0 == title || index($0, title ": ") == 1) found = 1 }
    END { exit !found }' "$1"
}

# section_body <doc> <title>: the lines under that heading, up to the next
# heading.
section_body() {
  awk -v title="$2" '
    /^[[:space:]]*(```|~~~)/ { fence = !fence }
    !fence && /^#+ / { line = $0; sub(/^#+ +/, "", line); sub(/[ \t]+$/, "", line); on = (line == title || index(line, title ": ") == 1); next }
    on' "$1"
}

check_section() { # <doc>
  if ! has_heading "$1" "$section"; then
    echo "$1: no heading \"$section\""
    return
  fi
  section_body "$1" "$section" | grep -F 'birdcage auth reseal' >/dev/null ||
    echo "$1: section \"$section\" does not name 'birdcage auth reseal'"
}

# quoted_sections <go file>...: each section name an error text quotes as
# `See "<name>" in docs/configuration.md`, with Go string pieces joined by +
# read as one string.
quoted_sections() {
  local f
  for f in "$@"; do
    tr '\n\t' '  ' <"$f" | sed -E 's/([^\\])" *\+ *"/\1/g' |
      { grep -oE 'See \\"[^"\\]+\\" in docs/configuration\.md' || true; } |
      sed -E 's/^See \\"(.*)\\" in .*$/\1/'
  done | sort -u
}

check_quotes() { # <doc> <go file>...
  local doc="$1" names name
  shift
  names="$(quoted_sections "$@")"
  grep -Fx "$section" <<<"$names" >/dev/null ||
    echo "no sign-in error quotes the section \"$section\""
  while IFS= read -r name; do
    [ -z "$name" ] || has_heading "$doc" "$name" ||
      echo "$doc: an error sends the reader to \"$name\", which is not a heading"
  done <<<"$names"
}

ok() { echo "ok   $1"; pass=$((pass + 1)); }
bad() { echo "FAIL $1"; fail=$((fail + 1)); }
want_clean() { if [ -z "$2" ]; then ok "$1"; else bad "$1"; printf '%s\n' "$2" | sed 's/^/       /'; fi; }
want_dirty() { if [ -n "$2" ]; then ok "$1"; else bad "$1"; fi; }

# fixture <file name> <line>...
fixture() { local p="$work/$1"; shift; printf '%s\n' "$@" >"$p"; echo "$p"; }

good="$(fixture good.md '### The key file' 'x' "### $section" '' 'run birdcage auth reseal once' '### Next')"
want_clean "self: section naming the command passes" "$(check_section "$good")"
want_dirty "self: missing section fails" "$(check_section "$(fixture none.md '### Other' "$section" 'birdcage auth reseal')")"
want_dirty "self: heading inside a code fence fails" "$(check_section "$(fixture fence.md '```' "# $section" 'birdcage auth reseal' '```')")"
want_dirty "self: command only in another section fails" "$(check_section "$(fixture other.md "### $section" 'x' '### Next' 'birdcage auth reseal')")"

err="$work/err.go"
cat >"$err" <<'GO'
	return "restore it. " +
		"See \"Sign-in data in the old " +
		"format\" in docs/configuration.md"
	return "See \"The key file\" in docs/configuration.md"
GO
want_clean "self: quoted sections that exist pass" "$(check_quotes "$good" "$err")"
want_dirty "self: quoted section with no heading fails" "$(check_quotes "$(fixture nokey.md "### $section")" "$err")"
want_dirty "self: no error quoting the section fails" "$(check_quotes "$good" "$(fixture old.go 'return "See \"The key file\" in docs/configuration.md"')")"

cd "$repo_root"
sources=()
for f in internal/auth/*.go; do [[ "$f" == *_test.go ]] || sources+=("$f"); done
want_clean "1 configuration.md explains old-format sign-in data" "$(check_section docs/configuration.md)"
want_clean "2 every section a sign-in error quotes is a heading" "$(check_quotes docs/configuration.md "${sources[@]}")"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
