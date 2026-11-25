#!/usr/bin/env bash
# Fetch OpenMediaVault 8's prebuilt login page for the nas persona (#141,
# owner decision 92b) and unpack the parts the image needs.
#
#   fetch-omv-ui.sh --sha256 HEX --out DIR [--deb FILE]
#
# With --deb FILE that local .deb is used; without it the pinned package,
# openmediavault_8.7.1-1_all.deb, is downloaded from
# packages.openmediavault.org (a redirect to its .io mirror is followed). The
# sha256 of the file is checked BEFORE anything is unpacked: a mismatch, a
# malformed hash or a missing file exits non-zero, says "sha256" on stderr
# and leaves DIR untouched. On success:
#   DIR/ui/        the package's /var/www/openmediavault (the Angular workbench)
#   DIR/licences/  copyright and 3rdpartylicenses.txt
# Nothing from the package is committed to git (build/opencanary/Dockerfile
# runs this at image build); the licence terms are in the image's
# /usr/share/doc/omv-login-ui/.
set -euo pipefail

URL="https://packages.openmediavault.org/public/pool/main/o/openmediavault/openmediavault_8.7.1-1_all.deb"
deb="" sha="" out=""
while [ $# -gt 0 ]; do
  case "$1" in
    --deb) deb="${2:-}"; shift 2 ;;
    --sha256) sha="${2:-}"; shift 2 ;;
    --out) out="${2:-}"; shift 2 ;;
    *) echo "fetch-omv-ui.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done
if [ -z "$sha" ] || [ -z "$out" ]; then
  echo "usage: fetch-omv-ui.sh --sha256 HEX --out DIR [--deb FILE]" >&2; exit 2
fi
if ! [[ "$sha" =~ ^[0-9a-f]{64}$ ]]; then
  echo "fetch-omv-ui.sh: --sha256 must be 64 lowercase hex digits" >&2; exit 2
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

if [ -z "$deb" ]; then
  deb="$work/openmediavault.deb"
  python3 -I -c '
import shutil, sys, urllib.request
with urllib.request.urlopen(sys.argv[1], timeout=60) as r, open(sys.argv[2], "wb") as f:  # noqa: S310  # fixed https URL
    shutil.copyfileobj(r, f)
' "$URL" "$deb"
fi
[ -f "$deb" ] || { echo "fetch-omv-ui.sh: $deb not found" >&2; exit 1; }

got="$(sha256sum "$deb" | cut -d' ' -f1)"
if [ "$got" != "$sha" ]; then
  echo "fetch-omv-ui.sh: sha256 of $deb is $got, want $sha" >&2; exit 1
fi

dpkg-deb -x "$deb" "$work/x" || { echo "fetch-omv-ui.sh: $deb is not a .deb" >&2; exit 1; }
ui="$work/x/var/www/openmediavault"
[ -f "$ui/index.html" ] || { echo "fetch-omv-ui.sh: no web root in $deb" >&2; exit 1; }

mkdir -p "$out/ui" "$out/licences"
cp -r "$ui/." "$out/ui/"
cp "$work/x/usr/share/doc/openmediavault/copyright" "$out/licences/copyright"
cp "$ui/3rdpartylicenses.txt" "$out/licences/3rdpartylicenses.txt"
