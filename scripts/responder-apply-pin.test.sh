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
#         - lines that are not pinned are untouched, byte for byte, except
#           the switches below (round 3, item 7);
#         - ONLY SMB AND HTTP RUN. Every server switch in [Responder Core]
#           ends Off except SMB and HTTP, whether or not the pin names it:
#           SQL SMB QUIC RDP Kerberos FTP POP SMTP IMAP HTTP HTTPS DNS LDAP
#           DCERPC WINRM SNMP MQTT MYSQL (the image's own list) and DHCPv6
#           also end Off (a future image with DHCPv6 On must not widen the
#           scope). The poisoner switches MDNS LLMNR NBTNS and the settings switches
#           AutoIgnoreAfterSuccess CaptureMultipleCredentials
#           CaptureMultipleHashFromSameHost are known on/off keys that are left
#           as the image has them. Any OTHER active key in [Responder Core]
#           whose value is on/off (On, Off, ON, off, ...), a version's new
#           server like QUIC or MYSQL once were, makes apply-pin exit
#           non-zero, name the key on stderr, and leave the file untouched.
#           Keys with other values (RespondTo, Challenge, ...) and other
#           sections are not switches here.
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
; Poisoners to start
MDNS = On
LLMNR = On
NBTNS = On
DHCPv6 = Off
; Servers to start
;SMB = Off
SQL = On
SMB = Off
QUIC = On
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
MYSQL = On

; Custom challenge
Challenge = Random
AutoIgnoreAfterSuccess = Off
CaptureMultipleCredentials = On
CaptureMultipleHashFromSameHost = On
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
check "only pinned keys and the server switches differ from the original" \
  "$(tf python3 -I - "$work/good.orig" "$work/good.conf" "$(pinned "$pin" | cut -f1 | tr '\n' ' ')" <<'PY'
import sys
a = open(sys.argv[1]).read().split("\n"); b = open(sys.argv[2]).read().split("\n")
ok = set(sys.argv[3].split()) | set("SQL SMB QUIC RDP Kerberos FTP POP SMTP IMAP HTTP HTTPS DNS LDAP DCERPC WINRM SNMP MQTT MYSQL".split())
sys.exit(0 if len(a) == len(b) and all(x == y or x.split("=")[0].strip() in ok for x, y in zip(a, b)) else 1)
PY
)" "a line outside the pinned keys and the server switches changed"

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


# ---- round 3, item 7: only SMB and HTTP run -------------------------------------
# The image's own [Responder Core], keys and spacing as shipped (the comments
# that carry example addresses are left out).
real_core() {
  cat <<'CONF'
[Responder Core]

; Poisoners to start
MDNS  = On
LLMNR = On
NBTNS = On

#IPv6 conf:
DHCPv6 = Off

; Servers to start
SQL      = On
SMB      = On
QUIC     = On
RDP      = On
Kerberos = On
FTP      = On
POP      = On
SMTP     = On
IMAP     = On
HTTP     = On
HTTPS    = On
DNS      = On
LDAP     = On
DCERPC   = On
WINRM    = On
SNMP     = On
MQTT     = On
MYSQL    = On 

; Custom challenge.
Challenge = Random
Database = Responder.db
SessionLog = Responder-Session.log
PoisonersLog = Poisoners-Session.log
AnalyzeLog = Analyzer-Session.log
ResponderConfigDump = Config-Responder.log
RespondTo =
;RespondToName = WPAD, DEV, PROD, SQLINT
RespondToName = 
DontRespondTo = 
DontRespondToName = ISATAP
DontRespondToTLD = _dosvc
AutoIgnoreAfterSuccess = Off
CaptureMultipleCredentials = On
CaptureMultipleHashFromSameHost = On

;IPv6 section
[DHCPv6 Server]
DHCPv6_Domain = 
SendRA = Off
BindToIPv6 = 

[Kerberos]
KerberosMode = CAPTURE

[HTTP Server]
Serve-Always = Off
Serve-Exe = Off
Serve-Html = Off
HtmlFilename = files/AccessDenied.html
ExeFilename = ;files/filetoserve.exe
WPADScript =
HTMLToInject =

[HTTPS Server]
SSLCert = certs/responder.crt
SSLKey = certs/responder.key
CONF
}
sw() { section_value "$1" "Responder Core" "$2"; } # sw <file> <key>
SERVERS="SQL SMB QUIC RDP Kerberos FTP POP SMTP IMAP HTTP HTTPS DNS LDAP DCERPC WINRM SNMP MQTT MYSQL"
real_core > "$work/real.conf"; cp "$work/real.conf" "$work/real.orig"
apply "$work/real.conf" 198.51.100.9; rc=$?
check "the image's own conf (with QUIC and MYSQL) is edited without error" "$(tf [ $rc -eq 0 ])" "failed: $(head -c 300 "$work/err")"
bad=""
for k in $SERVERS; do
  want=Off; case "$k" in SMB|HTTP) want=On ;; esac
  [ "$(sw "$work/real.conf" "$k")" = "$want" ] || bad="$bad $k=$(sw "$work/real.conf" "$k")"
done
check "every server key except SMB and HTTP ends Off, SMB and HTTP On" "$(tf [ -z "$bad" ])" "wrong:$bad"
check "QUIC ends Off even though the pin may not name it" "$(tf [ "$(sw "$work/real.conf" QUIC)" = Off ])" "QUIC = [$(sw "$work/real.conf" QUIC)]"
check "MYSQL ends Off even though it has a trailing space in the image" "$(tf [ "$(sw "$work/real.conf" MYSQL)" = Off ])" "MYSQL = [$(sw "$work/real.conf" MYSQL)]"
bad=""
for kv in MDNS=On LLMNR=On NBTNS=On AutoIgnoreAfterSuccess=Off CaptureMultipleCredentials=On CaptureMultipleHashFromSameHost=On Challenge=Random DontRespondToTLD=_dosvc; do
  [ "$(sw "$work/real.conf" "${kv%%=*}")" = "${kv#*=}" ] || bad="$bad $kv"
done
check "the poisoner and settings switches and the other keys stay as the image has them" "$(tf [ -z "$bad" ])" "changed:$bad"
check "RespondTo is the holder address in the image's conf" "$(tf [ "$(sw "$work/real.conf" RespondTo)" = 198.51.100.9 ])" "got [$(sw "$work/real.conf" RespondTo)]"
check "the image's conf keeps its line count" "$(tf [ "$(wc -l < "$work/real.conf")" = "$(wc -l < "$work/real.orig")" ])" "line count changed"
check "the image's conf: sections after [Responder Core] are untouched" \
  "$(tf bash -c 'diff <(sed -n "/^;IPv6 section/,\$p" "$1") <(sed -n "/^;IPv6 section/,\$p" "$2") >/dev/null' _ "$work/real.conf" "$work/real.orig")" "a later section changed"
check "applying twice to the image's conf is harmless" \
  "$(tf bash -c 'cp "$1" "$2"; env -i PATH=/usr/bin:/bin HOME="$4" bash "$3" apply-pin "$2" 198.51.100.9 >/dev/null 2>&1 && cmp -s "$1" "$2"' _ "$work/real.conf" "$work/real2.conf" "$stack" "$work")" "second run failed or changed the file"

check "DHCPv6 = Off stays Off in the image's conf" "$(tf [ "$(sw "$work/real.conf" DHCPv6)" = Off ])" "DHCPv6 = [$(sw "$work/real.conf" DHCPv6)]"
sed 's/^DHCPv6 = Off$/DHCPv6 = On/' "$work/real.orig" > "$work/dhcp.conf"
check "the DHCPv6 = On sample really has it On" "$(tf [ "$(sw "$work/dhcp.conf" DHCPv6)" = On ])" "sample not edited"
apply "$work/dhcp.conf" 198.51.100.9
check "a conf with DHCPv6 = On is edited without error" "$(tf [ $? -eq 0 ])" "failed: $(head -c 300 "$work/err")"
check "DHCPv6 = On ends Off" "$(tf [ "$(sw "$work/dhcp.conf" DHCPv6)" = Off ])" "DHCPv6 = [$(sw "$work/dhcp.conf" DHCPv6)]"
check "MDNS, LLMNR and NBTNS stay On when DHCPv6 is forced Off" "$(tf [ "$(sw "$work/dhcp.conf" MDNS)$(sw "$work/dhcp.conf" LLMNR)$(sw "$work/dhcp.conf" NBTNS)" = OnOnOn ])" "poisoners changed"

# Any unknown on/off key in [Responder Core] stops the edit, file untouched.
unknown() { # unknown <label> <line to insert after MQTT>
  local n; n="unk-$(printf '%s' "$1" | tr -c 'a-zA-Z0-9' '_')"
  python3 -I - "$work/real.orig" "$work/$n.conf" "$2" <<'PY'
import sys
t = open(sys.argv[1]).read().replace("\nMYSQL    = On \n", "\nMYSQL    = On \n" + sys.argv[3] + "\n", 1)
assert sys.argv[3] in t
open(sys.argv[2], "w").write(t)
PY
  cp "$work/$n.conf" "$work/$n.orig"
  apply "$work/$n.conf" 198.51.100.9; local rc=$?
  check "an unknown key '$2' in [Responder Core] stops the edit" "$(tf [ $rc -ne 0 ])" "exit 0"
  check "an unknown key '$2' is named on stderr" "$(tf grep -q "${2%%[ =]*}" "$work/err")" "stderr: $(head -c 200 "$work/err")"
  check "an unknown key '$2' leaves the file untouched" "$(tf cmp -s "$work/$n.conf" "$work/$n.orig")" "the file changed"
}
unknown "FOO On" "FOO = On"
unknown "BAR Off" "BAR = Off"
unknown "lower-case off" "NEWSERVER = off"
unknown "upper-case ON" "NEWSERVER2 = ON"
unknown "no spaces" "NEWSERVER3=On"
# An unknown commented-out switch, or a non-switch value, or a key in another section, is fine.
python3 -I - "$work/real.orig" "$work/benign.conf" <<'PY'
import sys
t = open(sys.argv[1]).read().replace("\nMYSQL    = On \n", "\nMYSQL    = On \n;FOO = On\nNewSetting = some text\n", 1)
t = t.replace("[Kerberos]\n", "[Kerberos]\nNewKerberosSwitch = On\n", 1)
open(sys.argv[2], "w").write(t)
PY
apply "$work/benign.conf" 198.51.100.9
check "a commented-out switch, a non-switch key and a switch in another section do not stop the edit" "$(tf [ $? -eq 0 ])" "failed: $(head -c 300 "$work/err")"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
