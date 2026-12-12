#!/usr/bin/env bash
# Tests for scripts/fetch-omv-source.sh (#141, owner answer 94a): the image
# build step that fetches the source archive of the OpenMediaVault commit
# whose web interface the nas persona ships, checks it against a pinned
# sha256, and leaves it to be copied into the image under
# /usr/share/doc/omv-login-ui/ (GPL source travels in the image).
# Offline: a loopback server stands in for github.com.
#
# Interface under test (names chosen by the test writer, for the builder):
#   scripts/fetch-omv-source.sh --out DIR [--url URL] [--sha256 HEX]
#     Downloads URL (default: the GitHub archive of commit
#     a627dac7ad3a6f0240403755f0f7ed9d3968af90) to
#     DIR/openmediavault-<commit>.tar.gz and checks it against HEX (default:
#     the pin inside the script). Exit 0 only when the hash matches.
#     A mismatch or any failed fetch (HTTP error, no connection) exits
#     non-zero, says "sha256" (mismatch) or names the fetch on stderr, and
#     leaves no archive in DIR.
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
tool="$here/fetch-omv-source.sh"
commit="a627dac7ad3a6f0240403755f0f7ed9d3968af90"
pass=0; fail=0
tmp="$(mktemp -d)"; srv_pid=""
trap '[ -n "$srv_pid" ] && kill "$srv_pid" 2>/dev/null; rm -rf "$tmp"' EXIT
ok()  { echo "ok   $1"; pass=$((pass + 1)); }
bad() { echo "FAIL $1"; [ -n "${2:-}" ] && echo "$2" | sed 's/^/       /'; fail=$((fail + 1)); }

if [ ! -f "$tool" ]; then
  bad "scripts/fetch-omv-source.sh exists"
  echo "fetch-omv-source.test.sh: $pass passed, $fail failed"; exit 1
fi

# The pin and the commit are in the script itself.
if grep -Eq '[0-9a-f]{64}' "$tool"; then ok "the script pins a sha256"; else bad "the script pins a sha256 (no 64-hex value in it)"; fi
if grep -q "$commit" "$tool"; then ok "the script names commit $commit"; else bad "the script names commit $commit"; fi

printf 'pretend openmediavault source archive\n' > "$tmp/body.tgz"
good_sha="$(sha256sum "$tmp/body.tgz" | cut -d' ' -f1)"
wrong_sha="$(printf '0%.0s' $(seq 64))"

python3 -I - "$tmp/port" "$tmp/body.tgz" <<'PY' &
import http.server, sys
port_file, body_file = sys.argv[1], sys.argv[2]
body = open(body_file, "rb").read()
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_GET(self):
        if self.path != "/good.tgz":
            self.send_response(404); self.end_headers(); return
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers(); self.wfile.write(body)
srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
open(port_file, "w").write(str(srv.server_address[1]))
srv.serve_forever()
PY
srv_pid=$!
for _ in $(seq 1 50); do [ -s "$tmp/port" ] && break; sleep 0.1; done
base="http://127.0.0.1:$(cat "$tmp/port")"
export no_proxy='*' NO_PROXY='*'
archive="openmediavault-$commit.tar.gz"

# 1. the right bytes and the right hash.
out="$tmp/out-ok"; got=0
msg="$("$tool" --out "$out" --url "$base/good.tgz" --sha256 "$good_sha" 2>&1)" || got=$?
if [ "$got" = 0 ] && cmp -s "$out/$archive" "$tmp/body.tgz"; then ok "a matching hash leaves $archive in the out dir"; else bad "a matching hash leaves $archive in the out dir: exit $got" "$msg"; fi

# 2. a different hash fails and leaves nothing.
out="$tmp/out-wrong"; got=0
msg="$("$tool" --out "$out" --url "$base/good.tgz" --sha256 "$wrong_sha" 2>&1)" || got=$?
if [ "$got" != 0 ] && grep -qi sha256 <<<"$msg"; then ok "a hash mismatch fails and names sha256"; else bad "a hash mismatch fails and names sha256: exit $got" "$msg"; fi
if [ ! -e "$out/$archive" ]; then ok "a hash mismatch leaves no archive"; else bad "a hash mismatch leaves no archive"; fi

# 3. an HTTP error fails and leaves nothing.
out="$tmp/out-404"; got=0
msg="$("$tool" --out "$out" --url "$base/missing.tgz" --sha256 "$good_sha" 2>&1)" || got=$?
if [ "$got" != 0 ] && [ ! -e "$out/$archive" ]; then ok "a 404 fails and leaves no archive"; else bad "a 404 fails and leaves no archive: exit $got" "$msg"; fi

# 4. no connection fails and leaves nothing.
out="$tmp/out-refused"; got=0
msg="$("$tool" --out "$out" --url "http://127.0.0.1:1/x.tgz" --sha256 "$good_sha" 2>&1)" || got=$?
if [ "$got" != 0 ] && [ ! -e "$out/$archive" ]; then ok "a refused connection fails and leaves no archive"; else bad "a refused connection fails and leaves no archive: exit $got" "$msg"; fi

# 5. a stalled `git fetch` fails the script within its time limit instead of
# hanging the image build. A loopback server accepts the connection and then
# says nothing; git is pointed at it through url.<base>.insteadOf (git's own
# environment config, so the script needs no test hook). The limit is the
# script's choice; this test allows 180 s.
python3 -I - "$tmp/stall-port" <<'PY' &
import socket, sys
s = socket.socket(); s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("127.0.0.1", 0)); s.listen(8)
open(sys.argv[1], "w").write(str(s.getsockname()[1]))
held = []
while True:
    c, _ = s.accept(); held.append(c)   # never read, never answer
PY
stall_pid=$!
for _ in $(seq 1 50); do [ -s "$tmp/stall-port" ] && break; sleep 0.1; done
out="$tmp/out-stall"; got=0; t0=$SECONDS
GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0="url.http://127.0.0.1:$(cat "$tmp/stall-port")/.insteadOf" GIT_CONFIG_VALUE_0="https://github.com/" \
  timeout 180 "$tool" --out "$out" >"$tmp/stall.msg" 2>&1 || got=$?
took=$((SECONDS - t0))
kill "$stall_pid" 2>/dev/null
if [ "$got" != 0 ] && [ "$got" != 124 ] && [ "$got" != 137 ]; then ok "a stalled git fetch fails the script (exit $got after ${took}s)"; else bad "a stalled git fetch fails the script within 180 s: exit $got after ${took}s (124 = still hanging)" "$(cat "$tmp/stall.msg")"; fi
if [ ! -e "$out/openmediavault-$commit.tar.gz" ]; then ok "a stalled fetch leaves no archive"; else bad "a stalled fetch leaves no archive"; fi

echo "fetch-omv-source.test.sh: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
