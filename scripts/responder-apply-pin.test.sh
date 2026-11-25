#!/usr/bin/env bash
# Tests for the Responder.conf edit of scripts/e2e/poisoner-stack.sh (#187,
# review round 2 item 4), offline: no docker, no network, an empty environment.
#
# Interface this suite fixes (the builder implements it):
#   poisoner-stack.sh apply-pin <conf-file> <holder-ip> [pin-file]
#       edits <conf-file> in place with the [config] keys of the pin (default
#       scripts/testdata/responder-pin.txt; the optional third argument is a
#       test seam), @HOLDER_IP@ replaced by <holder-ip>. It needs no docker and
#       none of the E2E_* variables: `env -i` must be enough. Rules:
#         - each pinned key must already exist in the section the pin names
#           ([Responder Core]); it is replaced in place, never appended; a key
#           that is missing there (even if another section has it) exits
#           non-zero, names the key on stderr, and leaves the file untouched;
#         - a commented-out line (`;` or `#`) is never edited;
#         - values are written exactly: `&`, `|`, `\` and `/` are safe;
#         - afterwards every pinned key is read back and must hold its pinned
#           value; anything else exits non-zero;
#         - lines that are not pinned are untouched, byte for byte.
# Runs in lint:scripts (every scripts/*.test.sh).
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
stack="$repo_root/scripts/e2e/poisoner-stack.sh"
pin="$repo_root/scripts/testdata/responder-pin.txt"
pass=0; fail=0
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT

check() { # name, ok(0/1), detail
  if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"
  else fail=$((fail + 1)); echo "FAIL $1: $3"; fi
}
tf() { if "$@"; then echo 0; else echo 1; fi; }
apply() { # apply <conf> <ip> [pin]
  env -i PATH=/usr/bin:/bin HOME="$work" timeout 30 bash "$stack" apply-pin "$@" >"$work/out" 2>"$work/err"
}

# The image's own file: every key, in the sections Responder 3.x has, with the
# pinned keys in the wrong state, comments, and the same key names elsewhere.
sample() { # sample > file
  cat <<'CONF'
[Responder Core]
; Servers to start
;SMB = Off
SQL = On
SMB = Off
RDP = On
Kerberos = On
FTP = On
POP = On
SMTP = On
IMAP = On
HTTP = Off
HTTPS = On
DNS = On
LDAP = On
DCERPC = On
WINRM = On
SNMP = On
MQTT = On

; Custom challenge
Challenge = Random
Database = Responder.db
SessionLog = Responder-Session.log
RespondTo =
RespondToName =
DontRespondTo =
DontRespondToName = old-name&1

[HTTP Server]
Serve-Exe = Off
SMB = On
HTTPS = On
RespondTo = 192.0.2.99

[HTTPS Server]
SSLCert = certs/responder.crt
CONF
}
pinned() { # pinned <pin-file>: prints "key<TAB>value" for each [config] key
  python3 -I - "$1" <<'PY'
import sys
inside = False
for l in open(sys.argv[1]):
    s = l.strip()
    if s == "[config]": inside = True; continue
    if not inside or not s or s[0] in "#;" or s.startswith("["): continue
    k, v = s.split("=", 1)
    print("%s\t%s" % (k.strip(), v.strip()))
PY
}
# section_value <file> <section> <key>: the value of the first active line
section_value() {
  python3 -I - "$@" <<'PY'
import sys
f, sec, key = sys.argv[1:4]
cur = None
for l in open(f):
    s = l.strip()
    if s.startswith("[") and s.endswith("]"): cur = s[1:-1]; continue
    if cur == sec and s and s[0] not in "#;" and "=" in s and s.split("=", 1)[0].strip() == key:
        print(s.split("=", 1)[1].strip()); break
PY
}

check "the stack script has an apply-pin mode" "$(tf grep -Eq '^[[:space:]]*apply-pin\)' "$stack")" "no apply-pin case in the mode dispatch"

# ---- the good case -------------------------------------------------------------
sample > "$work/good.conf"; cp "$work/good.conf" "$work/good.orig"
apply "$work/good.conf" 198.51.100.9
check "a good sample is edited without error" "$(tf [ $? -eq 0 ])" "failed: $(head -c 300 "$work/err")"
ok=0
while IFS=$'\t' read -r k v; do
  want="${v//@HOLDER_IP@/198.51.100.9}"
  [ "$(section_value "$work/good.conf" "Responder Core" "$k")" = "$want" ] || { ok=1; echo "   $k = [$(section_value "$work/good.conf" "Responder Core" "$k")] want [$want]" >&2; }
done < <(pinned "$pin")
check "every pinned key holds its pinned value in [Responder Core]" "$ok" "see above"
check "RespondTo is the holder address in [Responder Core]" "$(tf [ "$(section_value "$work/good.conf" "Responder Core" RespondTo)" = 198.51.100.9 ])" "got [$(section_value "$work/good.conf" "Responder Core" RespondTo)]"
check "no line was appended: the file keeps its line count" "$(tf [ "$(wc -l < "$work/good.conf")" = "$(wc -l < "$work/good.orig")" ])" "line count changed"
check "the other sections are untouched" \
  "$(tf bash -c 'diff <(sed -n "/^\[HTTP Server\]/,\$p" "$1") <(sed -n "/^\[HTTP Server\]/,\$p" "$2") >/dev/null' _ "$work/good.conf" "$work/good.orig")" "a later section changed"
check "a commented-out pinned key is not edited" "$(tf grep -qx ';SMB = Off' "$work/good.conf")" "the comment line changed"
check "unpinned keys are untouched" \
  "$(tf bash -c 'for k in Challenge Database SessionLog "Serve-Exe"; do grep -q "^$k = " "$1" || exit 1; done; grep -qx "Challenge = Random" "$1" && grep -qx "SessionLog = Responder-Session.log" "$1"' _ "$work/good.conf")" "an unpinned line changed"
check "only pinned lines differ from the original" \
  "$(tf bash -c 'n=$(diff "$1" "$2" | grep -c "^>"); [ "$n" -le "$3" ]' _ "$work/good.orig" "$work/good.conf" "$(pinned "$pin" | wc -l)")" "more lines changed than keys pinned"

# ---- fail closed ---------------------------------------------------------------
sed '/^MQTT = On$/d' "$work/good.orig" > "$work/nokey.conf"; cp "$work/nokey.conf" "$work/nokey.orig"
apply "$work/nokey.conf" 198.51.100.9; rc=$?
check "a pinned key missing from its section stops the edit" "$(tf [ $rc -ne 0 ])" "exit 0"
check "the failure names the missing key" "$(tf grep -q MQTT "$work/err")" "stderr: $(head -c 200 "$work/err")"
check "a missing key is never appended" "$(tf cmp -s "$work/nokey.conf" "$work/nokey.orig")" "the file changed"

# a key present only in ANOTHER section does not count
python3 -I - "$work/good.orig" "$work/othersec.conf" <<'PY'
import sys
out = []; sec = None
for l in open(sys.argv[1]).read().split("\n"):
    if l.startswith("["): sec = l
    if sec == "[Responder Core]" and l.startswith("DCERPC = "):
        continue
    out.append(l)
out.append("[Other]\nDCERPC = On")
open(sys.argv[2], "w").write("\n".join(out))
PY
apply "$work/othersec.conf" 198.51.100.9; rc=$?
check "a pinned key found only in another section stops the edit" "$(tf [ $rc -ne 0 ])" "exit 0"
check "a key from another section is not edited in place of the missing one" "$(tf bash -c '[ "$(sed -n "/^\[Other\]/,\$p" "$1" | grep -c "^DCERPC = On$")" = 1 ]' _ "$work/othersec.conf")" "the other section's key changed"

# a commented-out line does not count as the key either
sed 's/^MQTT = On$/;MQTT = On/' "$work/good.orig" > "$work/commented.conf"
apply "$work/commented.conf" 198.51.100.9; rc=$?
check "a pinned key that is only commented out stops the edit" "$(tf [ $rc -ne 0 ])" "exit 0"

check "an empty conf file stops the edit" "$(tf bash -c ': > "$1"; ! env -i PATH=/usr/bin:/bin HOME="$3" bash "$2" apply-pin "$1" 198.51.100.9 >/dev/null 2>&1' _ "$work/empty.conf" "$stack" "$work")" "exit 0"
apply "$work/absent.conf" 198.51.100.9
check "a missing conf file stops the edit" "$(tf [ $? -ne 0 ])" "exit 0"
apply "$work/good.conf"
check "a missing holder address stops the edit" "$(tf [ $? -ne 0 ])" "exit 0"

# ---- values are written exactly ------------------------------------------------
cat > "$work/tricky.pin" <<'PIN'
# a pin with awkward values
[command]
create --name @NAME@
[config]
[Responder Core]
SMB = On
RespondTo = @HOLDER_IP@
RespondToName = a&b|c\1/d
DontRespondTo = &&||
PIN
sample > "$work/tricky.conf"
apply "$work/tricky.conf" 203.0.113.5 "$work/tricky.pin"
check "a pin with & | \\ and / in values applies" "$(tf [ $? -eq 0 ])" "failed: $(head -c 300 "$work/err")"
check "RespondToName is written exactly" "$(tf [ "$(section_value "$work/tricky.conf" "Responder Core" RespondToName)" = 'a&b|c\1/d' ])" "got [$(section_value "$work/tricky.conf" "Responder Core" RespondToName)]"
check "DontRespondTo is written exactly" "$(tf [ "$(section_value "$work/tricky.conf" "Responder Core" DontRespondTo)" = '&&||' ])" "got [$(section_value "$work/tricky.conf" "Responder Core" DontRespondTo)]"
sample > "$work/ip.conf"
apply "$work/ip.conf" '192.0.2.1&x|y' "$work/tricky.pin"; rcip=$?
got="$(section_value "$work/ip.conf" "Responder Core" RespondTo)"
check "RespondTo with & and | is exact, or the edit is refused, with the file then untouched" "$(tf bash -c '[ "$1" = "192.0.2.1&x|y" ] || { [ "$2" -ne 0 ] && [ -z "$1" ]; }' _ "$got" "$rcip")" "got [$got] rc $rcip"

# ---- read-back ----------------------------------------------------------------
# A duplicated key: both active lines must end up holding the pinned value, or
# the edit must fail; a second, stale "SMB = Off" must never survive a success.
python3 -I - "$work/good.orig" "$work/dupkey.conf" <<'PY'
import sys
t = open(sys.argv[1]).read().replace("\nSMB = Off\n", "\nSMB = Off\nSMB = Off\n", 1)
open(sys.argv[2], "w").write(t)
PY
apply "$work/dupkey.conf" 198.51.100.9; rc=$?
stale="$(sed -n '/^\[Responder Core\]/,/^\[HTTP Server\]/p' "$work/dupkey.conf" | grep -c '^SMB = Off$')"
check "a duplicated pinned key never leaves a stale value behind on success" "$(tf bash -c '[ "$1" -ne 0 ] || [ "$2" = 0 ]' _ "$rc" "$stale")" "exit 0 with $stale stale SMB = Off line(s)"
# The real pin applies to a conf that already matches it (idempotent).
cp "$work/good.conf" "$work/again.conf"
apply "$work/again.conf" 198.51.100.9
check "applying twice is harmless" "$(tf bash -c '[ $1 -eq 0 ] && cmp -s "$2" "$3"' _ $? "$work/good.conf" "$work/again.conf")" "second run failed or changed the file"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
