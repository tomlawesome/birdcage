#!/usr/bin/env bash
# Tests for the live check's synthetic answerer (#187, owner decision 98).
# Responder is out of scripts/e2e/live-check.sh; `attack.py answer` replaces
# it. Two parts: static checks on live-check.sh (each with a self-test on a
# small reference script and planted violations, so none passes by finding
# nothing), and the offline unit tests in
# scripts/e2e/live-check/attack_answer_test.py (run under python3 -I).
# Nothing here starts a container or touches a network.
#
#  A1 an answerer container is started before the canary under test
#  A2 it runs with --memory 128m --cpus 0.5 --cap-drop ALL, on the internal
#     network, no published ports, no host network or privilege
#  A3 the EXIT trap's cleanup removes it
#  A4 the poisoner step compares the alert's source with the answerer's
#     address and fails the run when they differ
#  A5 live-check.sh runs, pulls and names no Responder fixture
#  A6 the bait names are passed to the answerer on its command line
#  A7 a poisoner miss writes the report first, then exits non-zero (#187 round 1)
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
pass=0; fail=0
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT

check() { # name, ok(0/1), detail
  if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"
  else fail=$((fail + 1)); echo "FAIL $1: $3"; fi
}
has() { grep -q "$2" <<< "$1"; }
clean() { if has "$1" "$2"; then echo 1; else echo 0; fi; }
caught() { if has "$1" "$2"; then echo 0; else echo 1; fi; }

live_tags() { # live_tags <file>: prints "An:detail" per violation
  python3 -I - "$1" <<'PY'
import re, sys
raw = open(sys.argv[1], errors="replace").read()
# join backslash continuations, drop comment-only lines
joined = re.sub(r"\\\n\s*", " ", raw)
lines = [l for l in joined.split("\n") if not l.lstrip().startswith("#")]
out = []
def flag(t, m): out.append("%s:%s" % (t, m))

# A5 first: no Responder fixture anywhere, comments included.
for n, l in enumerate(raw.split("\n"), 1):
    if re.search(r"responder|poisoner-fix" r"ture|birdcage-fix" r"tures|FIXTURE_" r"DIGEST|FIXTURE_" r"IMAGE|\$\{?FIXTURE\b", l, re.I):
        flag("A5", "line %d names the Responder fixture" % n)

run = next((i for i, l in enumerate(lines) if re.search(r"docker run\b", l) and re.search(r"attack\.py\s+answer\b", l)), None)
if run is None:
    for t in ("A1", "A2", "A3", "A4", "A6", "A7"):
        flag(t, "no docker run of attack.py answer")
else:
    cmd = lines[run]
    canary = next((i for i, l in enumerate(lines) if re.search(r"smb-lure-stack\.sh\"?\s+up\b", l)), None)
    if canary is None or run > canary:
        flag("A1", "answerer is not started before the canary under test")
    for what, rx in [("--memory 128m", r"--memory[= ]128m\b"), ("--cpus 0.5", r"--cpus[= ]0\.5\b"),
                     ("--cap-drop ALL", r"--cap-drop[= ]ALL\b"),
                     ("the internal network", r"--(network|net)[= ]\"?\$\{?E2E_NET\b")]:
        if not re.search(rx, cmd):
            flag("A2", "answerer run lacks " + what)
    if re.search(r"--network[= ]host|--privileged|--publish|\s-p\s+\d|--cap-add|--pid[= ]host", cmd):
        flag("A2", "answerer run asks for host network, privilege, ports or capabilities")
    if re.search(r"fixture|responder", cmd, re.I):
        flag("A5", "answerer run uses a fixture")
    if not re.search(r"attack\.py\s+answer\s+\S+\s+\S+", cmd):
        flag("A6", "answerer is not given an address and the bait names")
    m = re.search(r"--name[= ]\"?\$\{?(\w+)", cmd)
    var = m.group(1) if m else None
    if not var:
        flag("A3", "answerer container has no --name variable")
    else:
        text = "\n".join(lines)
        if not re.search(r"^\s*trap\s+\w+.*\bEXIT\b", text, re.M):
            flag("A3", "no trap on EXIT")
        fn = re.search(r"^\s*(\w+)\(\)\s*\{(.*?)^\}", joined, re.S | re.M)
        trapfn = re.search(r"^\s*trap\s+(\w+)\b.*\bEXIT\b", text, re.M)
        body = ""
        if trapfn:
            mm = re.search(r"^%s\(\)\s*\{(.*?)^\}" % re.escape(trapfn.group(1)), joined, re.S | re.M)
            body = mm.group(1) if mm else ""
        if not re.search(r"docker rm\b[^\n]*\$\{?%s\b" % var, body):
            flag("A3", "EXIT trap does not remove the answerer")
        if not any(re.search(r"docker inspect\b", l) and re.search(r"\$\{?%s\b" % var, l) and "IPAddress" in l for l in lines):
            flag("A4", "answerer's address is never read")
        if not any("source_ip" in l for l in lines):
            flag("A4", "alert source is never compared")
        # the comparison must be able to fail the run, but only after the report
        # is written (review round 1, item 7): a miss sets a flag, report.py runs,
        # then the run exits non-zero.
        idx = next((i for i, l in enumerate(lines) if "source_ip" in l), None)
        rep = next((i for i, l in enumerate(lines) if re.search(r"report\.py", l)), None)
        if idx is not None:
            if rep is None or rep < idx:
                flag("A7", "no report.py run after the source comparison")
            else:
                if any(re.search(r"\b(die|exit)\b", l) for l in lines[idx:rep]):
                    flag("A7", "a poisoner miss ends the run before the report is written")
                if not any(re.search(r"\b(die\b|exit\s+[1-9]|exit\s+\"?\$)", l) for l in lines[rep + 1:]):
                    flag("A4", "a source mismatch does not fail the run after the report")
print("\n".join(out))
PY
}

LIVE="$repo_root/scripts/e2e/live-check.sh"
S="$(live_tags "$LIVE")"
check "A1 the answerer is started before the canary under test" "$(clean "$S" '^A1:')" "$(grep '^A1:' <<< "$S" | tr '\n' ';')"
check "A2 128 MiB, half a CPU, no capabilities, on the internal network" "$(clean "$S" '^A2:')" "$(grep '^A2:' <<< "$S" | tr '\n' ';')"
check "A3 the EXIT trap removes the answerer" "$(clean "$S" '^A3:')" "$(grep '^A3:' <<< "$S" | tr '\n' ';')"
check "A4 the alert source is compared with the answerer's address and gates the run" "$(clean "$S" '^A4:')" "$(grep '^A4:' <<< "$S" | tr '\n' ';')"
check "A5 live-check.sh names no Responder fixture, digest or image" "$(clean "$S" '^A5:')" "$(grep '^A5:' <<< "$S" | head -5 | tr '\n' ';')"
check "A7 a poisoner miss still writes the report, then fails the run" "$(clean "$S" '^A7:')" "$(grep '^A7:' <<< "$S" | tr '\n' ';')"
check "A6 the answerer is given its address and the bait names" "$(clean "$S" '^A6:')" "$(grep '^A6:' <<< "$S" | tr '\n' ';')"

# ---- self-tests on a reference script -----------------------------------------
ref="$work/ref.sh"
cat > "$ref" <<'REF'
#!/usr/bin/env bash
ANSWERER="$E2E_PREFIX-answerer"
cleanup() {
  docker rm --force "$PROBE" "$ATTACKER" "$ANSWERER" >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM
docker run -d --name "$ANSWERER" --network "$E2E_NET" --memory 128m --cpus 0.5 --cap-drop ALL \
  "$HELPER_SRC" python3 -I /opt/attack/attack.py answer "$ANSWER_IP" "$BAIT_NAMES" >/dev/null
"$HERE/smb-lure-stack.sh" up
docker inspect --format '{{(index .NetworkSettings.Networks "'"$E2E_NET"'").IPAddress}}' "$ANSWERER" > ip
POIS_FAIL=0
jq -e --arg ip "$(cat ip)" '[.alerts[].source_ip] | any(. == $ip)' "$OUT/poisoner.poll.json" >/dev/null || POIS_FAIL=1
probe dump "$CANARY_ID"
python3 -I "$ATTACK_DIR/report.py" "$OUT"
[ "$POIS_FAIL" = 0 ] || die "no poisoner alert from the answerer"
REF
R="$(live_tags "$ref")"
check "self-test: the reference script passes every static check" "$(clean "$R" '^A')" "$R"
plant() { # plant <name> <sed-args...>
  local n="$1"; shift; sed "$@" "$ref" > "$work/p-$n.sh"
}
python3 -I - "$ref" "$work/p-a1.sh" <<'PY'
import sys
t = open(sys.argv[1]).read().split("\n")
up = [l for l in t if "smb-lure-stack.sh" in l][0]
t.remove(up); t.insert(t.index('ANSWERER="$E2E_PREFIX-answerer"'), up)
open(sys.argv[2], "w").write("\n".join(t))
PY
check "self-test A1: an answerer started after the canary is caught" "$(caught "$(live_tags "$work/p-a1.sh")" '^A1:')" "not caught"
plant a2a 's/--memory 128m/--memory 512m/'
check "self-test A2: a bigger memory limit is caught" "$(caught "$(live_tags "$work/p-a2a.sh")" '^A2:')" "not caught"
plant a2b 's/ --cap-drop ALL//'
check "self-test A2: missing --cap-drop ALL is caught" "$(caught "$(live_tags "$work/p-a2b.sh")" '^A2:')" "not caught"
plant a2c 's/--cpus 0.5/--cpus 2/'
check "self-test A2: a bigger CPU limit is caught" "$(caught "$(live_tags "$work/p-a2c.sh")" '^A2:')" "not caught"
plant a2d 's/--network "$E2E_NET"/--network host/'
check "self-test A2: the host network is caught" "$(caught "$(live_tags "$work/p-a2d.sh")" '^A2:')" "not caught"
plant a2e 's/--cap-drop ALL/--cap-drop ALL -p 137:137\/udp/'
check "self-test A2: a published port is caught" "$(caught "$(live_tags "$work/p-a2e.sh")" '^A2:')" "not caught"
plant a3 's/ "$ANSWERER" >\/dev\/null 2>&1/ >\/dev\/null 2>\&1/'
check "self-test A3: a cleanup that skips the answerer is caught" "$(caught "$(live_tags "$work/p-a3.sh")" '^A3:')" "not caught"
plant a3b '/^trap cleanup/d'
check "self-test A3: no EXIT trap is caught" "$(caught "$(live_tags "$work/p-a3b.sh")" '^A3:')" "not caught"
plant a4a '/^docker inspect/d'
check "self-test A4: never reading the answerer's address is caught" "$(caught "$(live_tags "$work/p-a4a.sh")" '^A4:')" "not caught"
plant a4b '/^\[ "$POIS_FAIL" = 0 \]/d'
check "self-test A4: a comparison that cannot fail the run is caught" "$(caught "$(live_tags "$work/p-a4b.sh")" '^A4:')" "not caught"
plant a7 's/ || POIS_FAIL=1/ || die "wrong source"/'
check "self-test A7: dying on a miss before the report is written is caught" "$(caught "$(live_tags "$work/p-a7.sh")" '^A7:')" "not caught"
plant a7b '/report\.py/d'
check "self-test A7: no report after the comparison is caught" "$(caught "$(live_tags "$work/p-a7b.sh")" '^A7:')" "not caught"
fx="fix""tures"; pf="poisoner-fix""ture"   # built from pieces: this file must not name the fixture
plant a5a "\$a docker pull \"\$REGISTRY/ai/birdcage-$fx/$pf@sha256:0\""
check "self-test A5: pulling the fixture is caught" "$(caught "$(live_tags "$work/p-a5a.sh")" '^A5:')" "not caught"
plant a5b '$a FIXTURE_DIGEST="x"'
check "self-test A5: reading the fixture digest is caught" "$(caught "$(live_tags "$work/p-a5b.sh")" '^A5:')" "not caught"
plant a5c '$a # Responder is not used here'
check "self-test A5: naming Responder even in a comment is caught" "$(caught "$(live_tags "$work/p-a5c.sh")" '^A5:')" "not caught"
plant a6 's/ "$ANSWER_IP" "$BAIT_NAMES"//'
check "self-test A6: an answerer given no bait names is caught" "$(caught "$(live_tags "$work/p-a6.sh")" '^A6:')" "not caught"

# ---- the answer logic, offline -------------------------------------------------
py_out="$(python3 -I "$repo_root/scripts/e2e/live-check/attack_answer_test.py" 2>&1)"; py_rc=$?
check "unit: attack.py answer logic (attack_answer_test.py)" "$py_rc" "$(tail -4 <<< "$py_out" | tr '\n' ' ')"
grep -E "^Ran |^(OK|FAILED)" <<< "$py_out"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
