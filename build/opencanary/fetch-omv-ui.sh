#!/usr/bin/env bash
# Fetch OpenMediaVault 8's prebuilt login page for the nas persona (#141,
# owner decision 92b) and unpack the parts the image needs.
#
#   fetch-omv-ui.sh --sha256 HEX --out DIR [--deb FILE] [--url URL]
#
# With --deb FILE that local .deb is used; without it the pinned package,
# openmediavault_8.7.1-1_all.deb, is downloaded from a fixed commit of the
# upstream package repository on GitHub. The package pool itself keeps only
# the newest version, so a pool URL breaks on every upstream release (#275);
# --url names another address instead. The download is cut off at 256 MiB (the real
# package is tens of MB), before the checksum step, so a server that never
# stops cannot fill the disk. The
# sha256 of the file is checked BEFORE anything is unpacked: a mismatch, a
# malformed hash or a missing file exits non-zero, says "sha256" on stderr
# and leaves DIR untouched. On success:
#   DIR/ui/        the package's /var/www/openmediavault (the Angular workbench)
#   DIR/licences/  copyright and 3rdpartylicenses.txt
# Nothing from the package is committed to git (build/opencanary/Dockerfile
# runs this at image build); the licence terms are in the image's
# /usr/share/doc/omv-login-ui/.
set -euo pipefail

URL="https://github.com/openmediavault/packages/raw/b64fe3af68a71867e648f673ee3d3a0071746840/pool/main/o/openmediavault/openmediavault_8.7.1-1_all.deb"
deb="" sha="" out=""
while [ $# -gt 0 ]; do
  case "$1" in
    --url) URL="${2:-}"; shift 2 ;;
    --deb) deb="${2:-}"; shift 2 ;;
    --sha256) sha="${2:-}"; shift 2 ;;
    --out) out="${2:-}"; shift 2 ;;
    *) echo "fetch-omv-ui.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done
if [ -z "$sha" ] || [ -z "$out" ]; then
  echo "usage: fetch-omv-ui.sh --sha256 HEX --out DIR [--deb FILE] [--url URL]" >&2; exit 2
fi
if ! [[ "$sha" =~ ^[0-9a-f]{64}$ ]]; then
  echo "fetch-omv-ui.sh: --sha256 must be 64 lowercase hex digits" >&2; exit 2
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

if [ -z "$deb" ]; then
  deb="$work/openmediavault.deb"
  python3 -I -c '
import sys, urllib.request
LIMIT = 256 * 1024 * 1024  # bytes; the real package is tens of MB
got = 0
with urllib.request.urlopen(sys.argv[1], timeout=60) as r, open(sys.argv[2], "wb") as f:  # noqa: S310  # operator-supplied or pinned URL
    while True:
        chunk = r.read(1 << 20)
        if not chunk:
            break
        got += len(chunk)
        if got > LIMIT:
            sys.exit("fetch-omv-ui.sh: download is too large: over the %d MiB size limit, stopped" % (LIMIT >> 20))
        f.write(chunk)
' "$URL" "$deb"
fi
[ -f "$deb" ] || { echo "fetch-omv-ui.sh: $deb not found" >&2; exit 1; }

got="$(sha256sum "$deb" | cut -d' ' -f1)"
if [ "$got" != "$sha" ]; then
  echo "fetch-omv-ui.sh: sha256 of $deb is $got, want $sha" >&2; exit 1
fi

# A .deb is an ar archive holding data.tar.*. Python's stdlib reads it when the
# member is plain, gzip, bzip2 or xz, so the CI job that runs this script's test
# needs no dpkg-deb. OpenMediaVault's own package is zstd, which Python 3.13
# cannot read: there dpkg-deb (present in the image build) does it.
extract_py() {
  python3 -I -c '
import io, sys, tarfile
deb, dest = sys.argv[1], sys.argv[2]
raw = open(deb, "rb").read()
if raw[:8] != b"!<arch>\n":
    sys.exit(1)
pos, data = 8, None
while pos + 60 <= len(raw):
    hdr = raw[pos:pos + 60]
    name, size = hdr[:16].decode().strip().rstrip("/"), int(hdr[48:58])
    if name.startswith("data.tar"):
        data = (name, raw[pos + 60:pos + 60 + size])
    pos += 60 + size + (size % 2)
if data is None or data[0].endswith(".zst"):
    sys.exit(1)
with tarfile.open(fileobj=io.BytesIO(data[1])) as t:
    t.extractall(dest, filter="data")
' "$1" "$2" 2>/dev/null
}
if ! extract_py "$deb" "$work/x"; then
  rm -rf "$work/x"
  if command -v dpkg-deb >/dev/null 2>&1; then
    dpkg-deb -x "$deb" "$work/x" 2>/dev/null || { echo "fetch-omv-ui.sh: $deb is not a .deb" >&2; exit 1; }
  else
    echo "fetch-omv-ui.sh: $deb is not a .deb (or is zstd and dpkg-deb is missing)" >&2; exit 1
  fi
fi
ui="$work/x/var/www/openmediavault"
[ -f "$ui/index.html" ] || { echo "fetch-omv-ui.sh: no web root in $deb" >&2; exit 1; }

mkdir -p "$out/ui" "$out/licences"
cp -r "$ui/." "$out/ui/"
cp "$work/x/usr/share/doc/openmediavault/copyright" "$out/licences/copyright"
cp "$ui/3rdpartylicenses.txt" "$out/licences/3rdpartylicenses.txt"
