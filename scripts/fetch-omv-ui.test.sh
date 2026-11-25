#!/usr/bin/env bash
# Tests for build/opencanary/fetch-omv-ui.sh (#141, owner decision 92b: the
# nas persona serves OpenMediaVault 8's own login page, taken at image build
# from the pinned openmediavault .deb). Fully offline: a fake .deb is built
# here, never downloaded.
#
# Interface under test (names chosen by the test writer, for the builder):
#   build/opencanary/fetch-omv-ui.sh --deb FILE --sha256 HEX --out DIR
#     FILE  a local .deb (without --deb the script downloads the pinned
#           package; that path is not exercised here).
#     The sha256 of FILE is checked BEFORE anything is unpacked. A mismatch
#     (or a missing/unreadable file) exits non-zero, says "sha256" on stderr
#     for a mismatch, and leaves DIR without ui/ or licences/.
#     On success DIR/ui/ holds the package's /var/www/openmediavault tree
#     and DIR/licences/ holds copyright (from usr/share/doc/openmediavault/)
#     and 3rdpartylicenses.txt (from the web root), exit 0.
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
tool="$here/../build/opencanary/fetch-omv-ui.sh"
pass=0; fail=0
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT

ok()  { echo "ok   $1"; pass=$((pass + 1)); }
bad() { echo "FAIL $1"; [ -n "${2:-}" ] && echo "$2" | sed 's/^/       /'; fail=$((fail + 1)); }

if [ ! -f "$tool" ]; then
  bad "build/opencanary/fetch-omv-ui.sh exists"
  echo "fetch-omv-ui.test.sh: $pass passed, $fail failed"; exit 1
fi

# A minimal but real .deb (ar archive: debian-binary, control.tar.gz,
# data.tar.gz) holding the three paths the script must pick out.
python3 -I - "$tmp/good.deb" <<'PY'
import io, sys, tarfile, time

def tgz(files):
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as t:
        for name, data in files.items():
            ti = tarfile.TarInfo(name); ti.size = len(data); ti.mtime = 0
            t.addfile(ti, io.BytesIO(data))
    return buf.getvalue()

def ar(members):
    out = b"!<arch>\n"
    for name, data in members:
        out += (f"{name}/".ljust(16) + "0".ljust(12) + "0".ljust(6) + "0".ljust(6)
                + "100644".ljust(8) + str(len(data)).ljust(10) + "`\n").encode()
        out += data + (b"\n" if len(data) % 2 else b"")
    return out

data = tgz({
    "./var/www/openmediavault/index.html": b"<title>openmediavault Workbench</title>",
    "./var/www/openmediavault/3rdpartylicenses.txt": b"third party licences",
    "./usr/share/doc/openmediavault/copyright": b"License: GPL-3",
})
control = tgz({"./control": b"Package: openmediavault\nVersion: 8.7.1-1\nArchitecture: all\n"})
open(sys.argv[1], "wb").write(ar([("debian-binary", b"2.0\n"), ("control.tar.gz", control), ("data.tar.gz", data)]))
PY
good_sha="$(sha256sum "$tmp/good.deb" | cut -d' ' -f1)"
wrong_sha="$(printf '%s' "$good_sha" | tr '0-9a-f' '1-9a-f0')"

# 1. the right hash unpacks.
out="$tmp/out-good"; got=0
msg="$("$tool" --deb "$tmp/good.deb" --sha256 "$good_sha" --out "$out" 2>&1)" || got=$?
if [ "$got" = 0 ] && [ -f "$out/ui/index.html" ] && [ -f "$out/licences/copyright" ] && [ -f "$out/licences/3rdpartylicenses.txt" ]; then
  ok "the right hash unpacks ui/ and licences/"
else
  bad "the right hash unpacks ui/ and licences/: exit $got" "$msg"
fi

# 2. a wrong hash fails the build and unpacks nothing.
out="$tmp/out-wrong"; got=0
msg="$("$tool" --deb "$tmp/good.deb" --sha256 "$wrong_sha" --out "$out" 2>&1)" || got=$?
if [ "$got" != 0 ]; then ok "a wrong hash exits non-zero"; else bad "a wrong hash exits non-zero: exit 0" "$msg"; fi
if grep -qi 'sha256' <<<"$msg"; then ok "the failure names sha256"; else bad "the failure names sha256" "$msg"; fi
if [ ! -e "$out/ui" ] && [ ! -e "$out/licences" ]; then ok "a wrong hash unpacks nothing"; else bad "a wrong hash unpacks nothing: $(ls -R "$out" 2>&1 | head -5)"; fi

# 3. a file changed after the hash was taken fails the same way.
cp "$tmp/good.deb" "$tmp/tampered.deb"; printf 'x' >>"$tmp/tampered.deb"
out="$tmp/out-tampered"; got=0
"$tool" --deb "$tmp/tampered.deb" --sha256 "$good_sha" --out "$out" >/dev/null 2>&1 || got=$?
if [ "$got" != 0 ] && [ ! -e "$out/ui" ]; then ok "a tampered file fails and unpacks nothing"; else bad "a tampered file fails and unpacks nothing: exit $got"; fi

# 4. the right hash of something that is not a .deb still fails, cleanly.
printf 'not a deb' >"$tmp/junk.deb"
junk_sha="$(sha256sum "$tmp/junk.deb" | cut -d' ' -f1)"
out="$tmp/out-junk"; got=0
"$tool" --deb "$tmp/junk.deb" --sha256 "$junk_sha" --out "$out" >/dev/null 2>&1 || got=$?
if [ "$got" != 0 ] && [ ! -e "$out/ui/index.html" ]; then ok "a matching hash on a non-deb fails"; else bad "a matching hash on a non-deb fails: exit $got"; fi

# 5. a missing file fails; a malformed hash fails before reading anything.
got=0; "$tool" --deb "$tmp/none.deb" --sha256 "$good_sha" --out "$tmp/out-none" >/dev/null 2>&1 || got=$?
if [ "$got" != 0 ]; then ok "a missing file fails"; else bad "a missing file fails: exit 0"; fi
got=0; "$tool" --deb "$tmp/good.deb" --sha256 "not-a-hash" --out "$tmp/out-bad" >/dev/null 2>&1 || got=$?
if [ "$got" != 0 ] && [ ! -e "$tmp/out-bad/ui" ]; then ok "a malformed hash fails"; else bad "a malformed hash fails: exit $got"; fi

echo "fetch-omv-ui.test.sh: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
