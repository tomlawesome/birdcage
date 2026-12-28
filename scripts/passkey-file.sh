#!/bin/sh
# frontend/src/lib/passkey.ts is a copy of gauntlet's browser/passkey.ts and
# must be byte for byte the file in the gauntlet version go.mod names
# (#343; gauntlet ADR-0023).
#
#   scripts/passkey-file.sh check   fail if the copy differs
#   scripts/passkey-file.sh copy    copy it again, after a version bump
set -eu

usage() {
	echo "usage: scripts/passkey-file.sh check|copy" >&2
	exit 2
}
[ $# -eq 1 ] || usage
case $1 in check | copy) ;; *) usage ;; esac

cd "$(dirname "$0")/.."
copy=frontend/src/lib/passkey.ts

dir=$(go list -m -f '{{.Dir}}' github.com/tomlawesome/gauntlet) || {
	echo "passkey-file: go list could not find gauntlet" >&2
	exit 1
}
if [ -z "$dir" ]; then
	echo "passkey-file: gauntlet is not downloaded; run go mod download first" >&2
	exit 1
fi
original=$dir/browser/passkey.ts
if [ ! -f "$original" ]; then
	echo "passkey-file: this gauntlet version has no browser/passkey.ts" >&2
	exit 1
fi

if [ "$1" = copy ]; then
	# cat makes an ordinary writable file, where cp would carry over the
	# module cache's read-only mode. Moved into place only when complete.
	new=$copy.new
	trap 'rm -f "$new"' EXIT
	cat "$original" >"$new"
	mv -f "$new" "$copy"
elif ! cmp -s "$original" "$copy"; then
	echo "passkey-file: $copy is not gauntlet's file; never edit it, run scripts/passkey-file.sh copy" >&2
	exit 1
fi
