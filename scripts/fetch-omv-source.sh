#!/usr/bin/env bash
# Fetch the source of the OpenMediaVault commit whose web interface the nas
# persona ships (#141, owner answer 93a) and leave it as
# DIR/openmediavault-<commit>.tar.gz. The image build (build/opencanary/
# Dockerfile, stage omv-source) runs it and copies the archive and its .sha256
# to /usr/share/doc/omv-login-ui/ (owner 94a; GPL-3 section 6: a copy of the
# corresponding source travels with the image that ships the code).
#
#   fetch-omv-source.sh --out DIR [--url URL] [--sha256 HEX]
#
# Default: pin by git commit, the standard pattern. The exact commit is
# fetched (git init; git fetch --depth 1 <repo> <sha>), the fetched object is
# checked to BE that sha, and `git archive` writes it as a tar, which is
# checked against the pinned sha256 below. A git archive tar is a function of
# the commit alone (mtime is the commit time, modes are fixed, the pax header
# carries the commit id), so the pin should hold across git versions; GitHub's
# generated tarballs and gzip's own output are not guaranteed byte-stable, so
# neither is what is pinned. The tar is then gzipped with `gzip -n`; the
# published .tar.gz's own sha256 goes in DIR/<archive>.sha256 for the record.
#
# With --url the file at URL is downloaded as is and its sha256 must equal HEX
# (HEX defaults to the pin; the offline test uses this mode).
#
# A failed fetch, a commit that is not the pinned one or a hash mismatch exits
# non-zero (a mismatch says "sha256") and leaves no archive in DIR.
set -euo pipefail

COMMIT="a627dac7ad3a6f0240403755f0f7ed9d3968af90"
REPO="https://github.com/openmediavault/openmediavault"
# sha256 of `git archive --format=tar --prefix=openmediavault-$COMMIT/ $COMMIT`
PIN_TAR_SHA256="e916e4c6f92500e07c8636a37f567451f5a1fdb0614d5c0833366bcf300e6634"

url="" sha="" out=""
while [ $# -gt 0 ]; do
  case "$1" in
    --out) out="${2:-}"; shift 2 ;;
    --url) url="${2:-}"; shift 2 ;;
    --sha256) sha="${2:-}"; shift 2 ;;
    *) echo "fetch-omv-source.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done
[ -n "$out" ] || { echo "usage: fetch-omv-source.sh --out DIR [--url URL] [--sha256 HEX]" >&2; exit 2; }
if [ -n "$sha" ] && ! [[ "$sha" =~ ^[0-9a-f]{64}$ ]]; then
  echo "fetch-omv-source.sh: --sha256 must be 64 lowercase hex digits" >&2; exit 2
fi

name="openmediavault-$COMMIT.tar.gz"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
want="${sha:-$PIN_TAR_SHA256}"

mismatch() { echo "fetch-omv-source.sh: sha256 of $1 is $2, want $3" >&2; exit 1; }

if [ -n "$url" ]; then
  curl -fsSL --max-time 300 --max-filesize $((512 * 1024 * 1024)) -o "$work/$name" "$url" \
    || { echo "fetch-omv-source.sh: fetching $url failed" >&2; exit 1; }
  got="$(sha256sum "$work/$name" | cut -d' ' -f1)"
  [ "$got" = "$want" ] || mismatch "$url" "$got" "$want"
else
  git init -q "$work/r"
  # A stalled server must fail the build, not hang it.
  timeout 90 git -C "$work/r" fetch -q --depth 1 "$REPO" "$COMMIT" \
    || { echo "fetch-omv-source.sh: fetching commit $COMMIT from $REPO failed" >&2; exit 1; }
  head="$(git -C "$work/r" rev-parse FETCH_HEAD)"
  [ "$head" = "$COMMIT" ] || { echo "fetch-omv-source.sh: fetched $head, not the pinned commit $COMMIT" >&2; exit 1; }
  git -C "$work/r" archive --format=tar --prefix="openmediavault-$COMMIT/" "$head" > "$work/src.tar"
  got="$(sha256sum "$work/src.tar" | cut -d' ' -f1)"
  [ "$got" = "$want" ] || mismatch "the git archive of $COMMIT" "$got" "$want"
  gzip -n -9 < "$work/src.tar" > "$work/$name"
fi

mkdir -p "$out"
cp "$work/$name" "$out/$name"
(cd "$out" && sha256sum "$name" > "$name.sha256")
echo "fetch-omv-source.sh: $out/$name ($(wc -c < "$out/$name") bytes) verified"
