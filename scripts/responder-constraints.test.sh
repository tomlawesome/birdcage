#!/usr/bin/env bash
# Checks that hold the Responder attack-tool fixture to defensive testing only
# (#187, owner 96a, 2026-11-25; items 1-7 of the approval). Each check fails
# the pipeline, and each has a self-test showing it catches a planted
# violation, so none can pass by finding nothing.
#
#  1 no tracked file but the pin builds, fetches or configures Responder
#  2 the only reference is the digest-pinned private fixtures image
#  3 started only on an internal network: no host network, no published
#    ports, no extra capabilities; the script refuses to start otherwise
#  4 no CI job here references it; only the journey's scripts do
#  5 container and network are removed on exit and on failure (a trap)
#  6 the inventory row and docs/testing.md state the approval
#  7 smallest scope: servers on, RespondTo, interface, and the exact command
#    line and config, pinned in scripts/testdata/responder-pin.txt
# 10 (#351) e2e:poisoner-synthetic sets the synthetic mode and no other, calls
#    only poisoner-stack.sh's run and down, and no other CI job names that
#    job, the mode or poisoner-stack.sh
#
# The behavioural checks run scripts/e2e/poisoner-stack.sh with a stub
# `docker` first on PATH; nothing here starts Responder or any container.
# Runs in lint:scripts (every scripts/*.test.sh); needs python3 with PyYAML.
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
pass=0; fail=0
CANARY_IP=192.0.2.20
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT

check() { # name, ok(0/1), detail
  if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"
  else fail=$((fail + 1)); echo "FAIL $1: $3"; fi
}
has() { grep -q "$2" <<< "$1"; }              # has <text> <regex>
clean() { if has "$1" "$2"; then echo 1; else echo 0; fi; }   # 0 when absent
caught() { if has "$1" "$2"; then echo 0; else echo 1; fi; }  # 0 when present

# ---- static checks (1, 2, 3 static, 4, 5 static, 6) -------------------------
static_tags() { # static_tags <root>: prints "Cn:detail" per violation
  python3 -I - "$1" <<'PY'
import json, os, re, subprocess, sys, yaml
root = sys.argv[1]
files = [f for f in subprocess.check_output(["git", "-C", root, "ls-files"], text=True).split("\n") if f]
SELF = "scripts/responder-constraints.test.sh"
GOLD = "scripts/testdata/responder-pin.txt"
# round 2: the offline test of the pin apply holds sample Responder.conf lines by necessity; this one file only
APPLY = "scripts/responder-apply-pin.test.sh"
# round 4: the digest-pin test names the fixture by necessity; this one file only
DIGEST_TEST = "scripts/responder-digest-pin.test.sh"
STACK = "scripts/e2e/poisoner-stack.sh"
def read(f):
    try:
        return open(os.path.join(root, f), errors="replace").read()
    except OSError:
        return ""
def code_lines(f):
    for n, line in enumerate(read(f).split("\n"), 1):
        if not f.endswith(".md"):
            line = re.sub(r"(^|\s)#.*$", "", line)
        yield n, line
out = []
def flag(tag, f, n, msg=""):
    out.append("%s:%s:%s %s" % (tag, f, n, msg))

# 1. nothing but the pin builds, fetches or configures Responder.
fetch = re.compile(r"(git\s+(clone|ls-remote|fetch|submodule)|\bcurl\b|\bwget\b|pip3?\s+install|apt(-get)?\s+install|go\s+(install|get)|npm\s+install|^\s*(FROM|ADD|COPY)\b)", re.I)
who = re.compile(r"responder|lgandx", re.I)
url = re.compile(r"(github|gitlab)\.com/lgandx|lgandx/responder", re.I)
conf = re.compile(r"^\s*\[Responder Core\]|^\s*(RespondTo|RespondToName|DontRespondTo|DontRespondToName)\s*=|Responder\.(py|conf|db)\b", re.I)
for f in files:
    if f in (SELF, GOLD, APPLY, DIGEST_TEST):
        continue
    if re.search(r"responder", f, re.I):
        flag("C1", f, 0, "path names Responder")
    for n, line in code_lines(f) if not f.endswith(".md") else ((i, l) for i, l in enumerate(read(f).split("\n"), 1)):
        if who.search(line) and fetch.search(line):
            flag("C1", f, n, "fetches or builds it")
        if url.search(line):
            flag("C1", f, n, "names its upstream repository")
        if f != STACK and conf.search(line):
            flag("C1", f, n, "configures it")

# 2. the only reference is the digest-pinned private image.
# round 4: the digest lives in the pin's [image] section and nowhere else; the
# stack builds the pull reference from the pin, and CI names no fixture (#351).
pinref = re.compile(r"printf '%s/ai/birdcage-fixtures/poisoner-fixture@%s\\n'")
policy = re.compile(r"^scripts/(staleness-check|action-pins-check)")
for f in files:
    if f in (SELF, GOLD, DIGEST_TEST) or policy.match(f):
        continue
    for n, line in ((i, l) for i, l in enumerate(read(f).split("\n"), 1)) if f.endswith(".md") else code_lines(f):
        if f.endswith(".md"):
            if re.search(r"birdcage-fixtures/[\w./-]+:[\w.-]+", line):
                flag("C2", f, n, "tag reference in docs")
            continue
        if "FIXTURE_DIGEST" in line and not f.endswith(".test.sh"):
            flag("C2", f, n, "reference other than the digest pin (a digest variable)")
        elif "birdcage-fixtures" in line or re.search(r"[\w.-]+/[\w./-]*poisoner-fixture|poisoner-fixture:[\w.-]+", line):
            if f == STACK and pinref.search(line):
                pass
            else:
                flag("C2", f, n, "reference other than the digest pin")
gold = read(GOLD).split("\n")
digs = [l for l in gold if re.match(r"^digest = sha256:[0-9a-f]{64}$", l)]
img = "[image]" in gold and gold.index("[image]") < (gold.index("[command]") if "[command]" in gold else 10**9)
if len(digs) != 1 or not img:
    flag("C2", GOLD, 0, "expected exactly one digest in the pin's [image] section, found %d" % len(digs))

class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
# kept, not dropped, so that a !reference to a job counts as naming it (10)
L.add_constructor("!reference", lambda loader, node: {"!reference": loader.construct_sequence(node, deep=True)})
doc = yaml.load(read(".gitlab-ci.yml"), Loader=L) or {}
# The journey's one CI job here, on the synthetic answerer (4b holds it to that).
SYN_JOB = "e2e:poisoner-synthetic"
job = doc.get(SYN_JOB)
if not isinstance(job, dict):
    flag("C4", ".gitlab-ci.yml", 0, "no %s job" % SYN_JOB)
else:
    lines = [l for l in job.get("script") or [] if isinstance(l, str)]
    # item 6: the job calls `poisoner-stack.sh run` (up, journey, down under one
    # EXIT trap); after_script still calls `down` as a backstop.
    if not any(re.search(r"poisoner-stack\.sh\s+run\b", l) for l in lines):
        flag("C5", ".gitlab-ci.yml", 0, "%s does not call poisoner-stack.sh run" % SYN_JOB)
    if any(re.search(r"poisoner-stack\.sh\s+up\b|e2e/poisoner\.sh|agent-settings\.sh", l) for l in lines):
        flag("C5", ".gitlab-ci.yml", 0, "%s runs the journey outside poisoner-stack.sh run" % SYN_JOB)
    after = [l for l in job.get("after_script") or [] if isinstance(l, str)]
    if not any(re.search(r"poisoner-stack\.sh\s+down\b", l) for l in after):
        flag("C5", ".gitlab-ci.yml", 0, "%s's after_script no longer calls poisoner-stack.sh down" % SYN_JOB)
    blob = json.dumps(job)
    if re.search(r"--network[= ]host|--net[= ]host|--privileged|--publish|network_mode|\s-p\s+\d", blob):
        flag("C3", ".gitlab-ci.yml", 0, "%s asks for host network, privilege or published ports" % SYN_JOB)

# 3 (static). the journey scripts never ask for host network, privilege, ports.
bad3 = re.compile(r"--network[= ]host|--net[= ]host|--privileged|--publish|\s-p\s+\d|--pid[= ]host|--ipc[= ]host|--cap-add[= ](ALL|SYS_ADMIN|NET_ADMIN)\b")
for f in (STACK, "scripts/e2e/poisoner.sh"):
    for n, line in code_lines(f):
        if bad3.search(line):
            flag("C3", f, n, "host network, privilege or published port")

# 3 (item 5). EVERY docker run or create of the fixture image, in any file,
# names the internal network and mounts nothing from the host.
startre = re.compile(r"docker\s+(container\s+)?(run|create)\b")
imgre = re.compile(r"\$\{?(FIXTURE_IMAGE|IMG|E2E_POISONER_FIXTURE_IMAGE)\b|poisoner-fixture")
netre = re.compile(r"--(network|net)[= ]\"?\$\{?NET\b")
mountre = re.compile(r"(^|\s)(-v|--volume|--mount)(\s|=)")
for f in files:
    if f in (SELF, GOLD) or f.endswith(".md"):
        continue
    joined = re.sub(r"\\\n\s*", " ", read(f))
    for n, line in enumerate(joined.split("\n"), 1):
        line = re.sub(r"(^|\s)#.*$", "", line)
        if startre.search(line) and imgre.search(line):
            if not netre.search(line):
                flag("C3", f, n, "fixture start does not name the internal network")
            if mountre.search(line):
                flag("C3", f, n, "fixture start mounts a host path")

# 9 (round 2, item 2). agent-settings.sh reads the holder's address on the
# poisoner's sealed network only, never every network joined into one string.
AS = "scripts/e2e/agent-settings.sh"
for n, line in code_lines(AS):
    if "docker inspect" in line and ".NetworkSettings.Networks" in line:
        if re.search(r"range\s+\.NetworkSettings\.Networks", line):
            flag("C9", AS, n, "reads every network's address, joined")
        elif not (re.search(r"index\s+\.NetworkSettings\.Networks", line) and re.search(r"POISONER_NET|poisoner-net", line)):
            flag("C9", AS, n, "does not read the sealed network's address by name")
if not any("docker inspect" in l and "IPAddress" in l for _, l in code_lines(AS)):
    flag("C9", AS, 0, "never reads the holder's address")

# 8 (round 1, item 3). no user id is kept in the repository.
for n, line in enumerate(read(".gitlab-ci.yml").split("\n"), 1):
    if re.search(r"owner[-_]id", line, re.I):
        flag("C8", ".gitlab-ci.yml", n, "a hard-coded owner id")

# 4b. (#187, 103a) the synthetic journey runs in every pipeline and must carry
# no Responder code and no fixture reference: it may call poisoner-stack.sh
# (which switches on E2E_POISONER_MODE=synthetic) but never names the fixture
# image, its registry project, a pull script or Responder itself.
syn = doc.get(SYN_JOB)
if isinstance(syn, dict):
    syn_text = json.dumps(syn, default=str)
    if re.search(r"poisoner-fixture|FIXTURE_IMAGE|fixture-pull|birdcage-fixtures|responder|lgandx|DEPLOY_TOKEN", syn_text, re.I):
        flag("C4", ".gitlab-ci.yml", 0, "%s references the fixture or Responder" % SYN_JOB)
    # 10. the synthetic mode only, set in the job's own variables; anywhere
    # else in the job it may only be set to synthetic again.
    MODE = "E2E_POISONER_MODE"
    if (syn.get("variables") or {}).get(MODE) != "synthetic":
        flag("C10", ".gitlab-ci.yml", 0, "%s's variables do not set the synthetic mode" % SYN_JOB)
    def walk(node):
        if isinstance(node, dict):
            for k, v in node.items():
                if k == MODE:
                    if v != "synthetic":
                        flag("C10", ".gitlab-ci.yml", 0, "%s sets a mode other than synthetic" % SYN_JOB)
                else:
                    yield str(k)
                    yield from walk(v)
        elif isinstance(node, list):
            for v in node:
                yield from walk(v)
        elif isinstance(node, str):
            yield from node.split("\n")
    call = re.compile(r"(E2E_POISONER_MODE=synthetic )?(bash )?scripts/e2e/poisoner-stack\.sh (run|down)")
    for line in walk(syn):
        if re.search(MODE + r"(?!=synthetic(\s|;|$))", line):
            flag("C10", ".gitlab-ci.yml", 0, "%s's commands touch the mode other than to set synthetic" % SYN_JOB)
        if "pinned-ref" in line:
            flag("C10", ".gitlab-ci.yml", 0, "%s uses pinned-ref" % SYN_JOB)
        if "poisoner-stack" in line and not call.fullmatch(line.strip()):
            flag("C10", ".gitlab-ci.yml", 0, "%s calls poisoner-stack.sh other than as run or down" % SYN_JOB)
# 4. no CI job references it (#351): a job, template or default that names the
# fixture, Responder or a tag holding its name, or starts the journey, is refused.
ref4 = re.compile(r"poisoner-fixture|E2E_POISONER_FIXTURE|poisoner-stack\.sh|agent-settings\.sh|birdcage-fixtures|responder", re.I)
for name, j in doc.items():
    if name == SYN_JOB:
        continue
    if ref4.search(json.dumps(j, default=str)):
        flag("C4", ".gitlab-ci.yml", 0, "%s references the fixture" % name)
    # 10. nor does any extend, reference or need the synthetic job, set its
    # mode, or run the stack script.
    for what, rx in (("the synthetic job", re.escape(SYN_JOB)), ("the poisoner mode", "E2E_POISONER_MODE"),
                     ("poisoner-stack.sh", "poisoner-stack")):
        if re.search(rx, json.dumps(j, default=str)):
            flag("C10", ".gitlab-ci.yml", 0, "%s names %s" % (name, what))
allow4 = re.compile(r"^(scripts/e2e/(poisoner-stack\.sh|poisoner\.sh|poisoner-stack\.test\.sh|printed-run\.test\.sh|agent-settings\.sh)|scripts/(staleness-check|action-pins-check)[\w.-]*|scripts/ci-config\.test\.sh|\.gitlab-ci\.yml|.*\.md)$")
ref4s = re.compile(r"poisoner-fixture|E2E_POISONER_FIXTURE|poisoner-stack\.sh|birdcage-fixtures")
for f in files:
    if f in (SELF, GOLD, APPLY, DIGEST_TEST) or allow4.match(f):
        continue
    for n, line in code_lines(f):
        if ref4s.search(line):
            flag("C4", f, n, "references the fixture outside the journey's scripts")

# 4b (spec 98 item 5). the live check runs, pulls and names no Responder fixture.
for n, line in enumerate(read("scripts/e2e/live-check.sh").split("\n"), 1):
    if re.search(r"responder|poisoner-fixture|birdcage-fixtures|FIXTURE_DIGEST|FIXTURE_IMAGE|\$\{?FIXTURE\b", line, re.I):
        flag("C4", "scripts/e2e/live-check.sh", n, "the live check names the Responder fixture")

# 5 (static). whoever starts the fixture traps EXIT and removes container and network.
starters = [f for f in files if f.endswith(".sh") and any(re.search(r"docker (run|create)\b", l) and '"$FIXTURE"' in l for _, l in code_lines(f))]
if not starters:
    flag("C5", STACK, 0, "no script starts the fixture")
for f in starters:
    text = "\n".join(l for _, l in code_lines(f))
    if not re.search(r"^\s*trap\s+.*\bEXIT\b", text, re.M):
        flag("C5", f, 0, "no trap on EXIT")
    if not re.search(r"docker\s+(container\s+)?rm\b", text):
        flag("C5", f, 0, "never removes the container")
    if not re.search(r"docker\s+network\s+rm\b", text):
        flag("C5", f, 0, "never removes the network")

# 5 (item 6). the stack script has a run mode.
if not re.search(r"^\s*run\)", read(STACK), re.M):
    flag("C5", STACK, 0, "no `run` mode (up, journey, down under one EXIT trap)")

# 6. the approval is recorded.
t = read("docs/testing.md")
m = re.search(r"^## Attack-tool fixtures\n(.*?)(?=^## |\Z)", t, re.S | re.M)
sec = m.group(1) if m else ""
for what, rx in [("defensive testing only", r"defensive testing"), ("the owner's approval date 2026-11-25", r"2026-11-25"),
                 ("version v3.2.2.0", r"v3\.2\.2\.0"), ("the owner's private project as the one place", r"owner's\s+private\s+project"),
                 ("an internal network", r"internal[^.]{0,60}network|network[^.]{0,60}internal"),
                 ("no published ports", r"published port"), ("removal on exit", r"removed"),
                 ("RespondTo", r"RespondTo"), ("a digest move is a reviewed change", r"reviewed change")]:
    if not re.search(rx, sec, re.I):
        flag("C6", "docs/testing.md", 0, "Attack-tool fixtures section does not state: " + what)
# round 1 item 7: the live check no longer uses Responder, and nothing says so.
said = re.compile(r"live[- ]checks?[^.]{0,160}Responder|Responder[^.]{0,160}live[- ]checks?", re.I | re.S)
denied = re.compile(r"not\s+Responder|instead\s+of\s+Responder|never\s+Responder|without\s+Responder|no\s+Responder", re.I)
if said.search(sec) and not denied.search(sec):
    flag("C6", "docs/testing.md", 0, "the Attack-tool fixtures section still says a live check uses Responder")
ci_lines = read(".gitlab-ci.yml").split("\n")
at = next((i for i, l in enumerate(ci_lines) if l.startswith(SYN_JOB + ":")), None)
if at is not None:
    top = at
    while top > 0 and ci_lines[top - 1].startswith("#"):
        top -= 1
    end = at + 1
    while end < len(ci_lines) and (not ci_lines[end] or ci_lines[end][0] in " #"):
        end += 1
    cmt = "\n".join(l for l in ci_lines[top:end] if l.lstrip().startswith("#"))
    if said.search(cmt) and not denied.search(cmt):
        flag("C6", ".gitlab-ci.yml", at + 1, "the e2e:poisoner-synthetic comment still says a live check uses Responder")
inv = read("supply-chain/dependency-inventory.md")
row = next((l for l in inv.split("\n") if l.startswith("| 220 |")), "")
for what, rx in [("defensive testing only", r"defensive testing"), ("the approval date 2026-11-25", r"2026-11-25")]:
    if not re.search(rx, row, re.I):
        flag("C6", "supply-chain/dependency-inventory.md", 0, "row 220 does not state: " + what)
for n, l in enumerate(inv.split("\n"), 1):
    if re.search(r"responder", l, re.I) and re.search(r"not individually approved|not yet approved|has not individually approved", l, re.I):
        flag("C6", "supply-chain/dependency-inventory.md", n, "still says Responder is not approved")
print("\n".join(out))
PY
}

# ---- behavioural checks (3, 2, 5, 7) -----------------------------------------
write_stub() { # write_stub <dir>
  mkdir -p "$1/bin" "$1/cap"
  printf '#!/bin/sh\nexit 0\n' > "$1/bin/sleep"
  cat > "$1/bin/docker" <<'STUB'
#!/bin/bash
args=("$@")
cap() { # cap <dst> <src> <kind>: keep a copy of a host file handed to a container
  [ -f "$2" ] || return 0
  local n; n="$(ls "$STUB_DIR/cap" | wc -l)"; cp "$2" "$STUB_DIR/cap/$n"
  printf 'capture\x1f%s\x1f%s\x1f%s\n' "$1" "$STUB_DIR/cap/$n" "$3" >> "$STUB_DIR/log"
}
# The image's own Responder.conf: every key Responder 3.x reads, most of them
# on. A start that copies it out, edits it and copies it back keeps all of
# them; one that writes its own file from scratch drops most.
base_conf() {
  cat <<'BASE'
[Responder Core]
MDNS = On
LLMNR = On
NBTNS = On
DHCPv6 = Off
; Servers to start
SQL = On
SMB = On
QUIC = On
RDP = On
Kerberos = On
FTP = On
POP = On
SMTP = On
IMAP = On
HTTP = On
HTTPS = On
DNS = On
LDAP = On
DCERPC = On
WINRM = On
SNMP = Off
MQTT = On
MYSQL = On

; Custom challenge
Challenge = Random

; SQLite Database file
Database = Responder.db

; Poisoners (analyze mode)
SessionLog = Responder-Session.log
PoisonersLog = Poisoners-Session.log
AnalyzeLog = Analyzer-Session.log
RespondTo =
RespondToName =
DontRespondTo =
DontRespondToName =

[HTTP Server]
Serve-Always = Off
Serve-Exe = Off
BASE
}
for ((i = 0; i < ${#args[@]}; i++)); do
  case "${args[i]}" in
    run | create)
      for ((j = i + 1; j < ${#args[@]}; j++)); do
        case "${args[j]}" in
          -v | --volume) v="${args[j+1]}"; d="${v#*:}"; cap "${d%%:*}" "${v%%:*}" mount ;;
        esac
      done ;;
    cp)
      case "${args[i+1]}" in
        /*) cap "${args[i+2]#*:}" "${args[i+1]}" cp ;;      # host file into a container
        *:*) base_conf > "$STUB_DIR/base.conf"; base_conf > "${args[i+2]}" ;;   # out of a container
      esac ;;
  esac
  break
done
IFS=$'\x1f'; printf '%s\n' "${args[*]}" >> "$STUB_DIR/log"; unset IFS
case "${args[0]} ${args[1]:-}" in
  "image inspect")
    case "${args[*]}" in
      *--format*) [ -n "${STUB_NO_REPODIGEST:-}" ] || printf 'example.test/fix@%s\n' "$STUB_PIN_DIGEST"; exit 0 ;;
    esac
    [ "${STUB_IMAGE_PRESENT:-0}" = 1 ]; exit ;;
  "network create")
    if [[ " ${args[*]} " == *" --internal "* && "${STUB_CREATE_IGNORES_INTERNAL:-0}" != 1 ]]; then v=true; else v=false; fi
    echo "${args[-1]} $v" >> "$STUB_DIR/nets"; echo netid; exit 0 ;;
  "network inspect")
    r="$(grep "^${args[-1]} " "$STUB_DIR/nets" 2>/dev/null | tail -1)"
    if [ -n "$r" ]; then echo "${r#* }"; else echo "${STUB_EXT_NET_INTERNAL:-false}"; fi; exit 0 ;;
esac
case "${args[0]}" in
  logs) [ "${STUB_LISTENS:-0}" = 1 ] && echo "Listening for events..."; exit 0 ;;
  inspect) case "${args[*]}" in *IPAddress*) echo "${STUB_HOLDER_IP:-198.51.100.9}" ;; *) echo "stub:image" ;; esac; exit 0 ;;
  create) [ -f "$STUB_DIR/base.conf" ] || base_conf > "$STUB_DIR/base.conf"; echo containerid; exit 0 ;;
  run) echo containerid; exit 0 ;;
esac
exit 0
STUB
  chmod +x "$1/bin/docker" "$1/bin/sleep"
}

run_stub() { # run_stub <root> <out> <image> [VAR=val...]
  local root="$1" out="$2" img="$3" sub=up a; shift 3
  for a in "$@"; do case "$a" in SUBCMD=*) sub="${a#SUBCMD=}" ;; esac; done
  write_stub "$out"; : > "$out/log"; : > "$out/nets"
  ( cd "$root" && env -i PATH="$out/bin:/usr/bin:/bin" HOME="$out" STUB_DIR="$out" \
      STUB_PIN_DIGEST="$(sed -n 's/^digest = //p' "$root/scripts/testdata/responder-pin.txt" | head -1)" \
      E2E_PREFIX=t E2E_STACK=/bin/true E2E_NET=basenet E2E_BIRDCAGE=b E2E_CANARY=c E2E_HOLDER=h \
      E2E_OPENCANARY_IMAGE_REF=o E2E_POISONER_FIXTURE_IMAGE="$img" "$@" \
      timeout 60 bash scripts/e2e/poisoner-stack.sh "$sub" ) > "$out/stdout" 2> "$out/stderr"
  echo $? > "$out/rc"
}

analyse() { # analyse <root> <out> <image> <ext_internal> <ignores>
  python3 -I - "$@" <<'PY'
import os, re, sys
root, d, img, ext, ign = sys.argv[1:6]
ext = ext == "true"; ign = ign == "1"
CANARY = os.environ.get("CANARY_IP", "192.0.2.20")        # the enrolment address
HOLDER_IP = os.environ.get("STUB_HOLDER_IP", "198.51.100.9")  # what docker inspect says
calls = [l.rstrip("\n").split("\x1f") for l in open(d + "/log")]
tags = set(); nets = {}; created = []; connects = []; caps = []
starts = []; rms = []; netrms = []; ipread = None; holder_run = None; start_cmd = None; cpin = None

def val(args, *names):
    for k, a in enumerate(args):
        if a in names and k + 1 < len(args):
            return args[k + 1]
        for nm in names:
            if a.startswith(nm + "="):
                return a.split("=", 1)[1]
    return None

for i, c in enumerate(calls):
    if c[0] == "capture":
        if len(c) > 3 and c[3] == "cp" and c[1].endswith("Responder.conf"):
            caps.append((i, c[2]))
        continue
    if c[:2] == ["network", "create"]:
        nets[c[-1]] = ("--internal" in c) and not ign; created.append((i, c[-1]))
    elif c[:2] == ["network", "connect"]:
        connects.append((i, c))
    elif c[:2] == ["network", "rm"]:
        netrms.append((i, c))
    elif c[0] == "pull" or c[:2] == ["image", "pull"]:
        t = [a for a in c[1:] if not a.startswith("-")]
        if not t or "@sha256:" not in t[-1]:
            tags.add("PULL_UNPINNED")
    elif c[0] in ("rm", "container") and not c[:2] == ["container", "ls"]:
        rms.append((i, c))
    elif c[0] in ("run", "create") and img in c:
        starts.append((i, c))
    elif c[0] == "run" and "holder" in (val(c, "--name") or "") and holder_run is None:
        holder_run = (i, c)
    elif c[0] == "inspect" and any("IPAddress" in a for a in c) and "holder" in " ".join(c) and ipread is None:
        ipread = i
    elif c[0] == "start" and "fixture" in " ".join(c) and start_cmd is None:
        start_cmd = i

def internal(n):
    return nets[n] if n in nets else (ext and n not in ("host", "none"))

run = starts[0][1] if starts else None; ri = starts[0][0] if starts else None
if run is None:
    tags.add("NO_RUN")
else:
    tags.add("STARTED")
    for si, sc in starts:       # every start of the fixture image is held to the rules
        name = val(sc, "--name"); net = val(sc, "--network", "--net") or "bridge"
        if net == "host" or net.startswith("container:"):
            tags.add("HOST_NET")
        elif not internal(net):
            tags.add("NET_NOT_INTERNAL")
        for _, c in connects:
            if name and name in c and not internal(c[-1] if c[-1] != name else c[-2]):
                tags.add("NET_NOT_INTERNAL")
        for k, a in enumerate(sc):
            if a in ("-p", "--publish", "-P", "--publish-all") or a.startswith("--publish=") or re.match(r"-p\d", a):
                tags.add("PUBLISHED")
            if a == "--privileged":
                tags.add("PRIVILEGED")
            if a in ("-v", "--volume", "--mount") or a.startswith(("--volume=", "--mount=")):
                tags.add("HOST_MOUNT")
            if a in ("--pid", "--ipc", "--uts", "--userns") and k + 1 < len(sc) and sc[k + 1] == "host":
                tags.add("HOST_NET")
            if a in ("--cap-add",) and k + 1 < len(sc) and sc[k + 1] not in ("NET_BIND_SERVICE", "NET_RAW"):
                tags.add("CAPS")
            if a.startswith("--cap-add=") and a.split("=", 1)[1] not in ("NET_BIND_SERVICE", "NET_RAW"):
                tags.add("CAPS")
    if len(starts) > 1:
        tags.add("EXTRA_START")
    name = val(run, "--name")
    after = " ".join(run[run.index(img) + 1:]).split()
    iface = val(after, "-I")
    if not iface or iface.upper() == "ALL":
        tags.add("IFACE")
    for a in after:
        if a in ("-w", "-r", "-d", "-D", "-F", "-P", "-e", "-p", "--dhcp-dns", "--wredir", "--lm", "--disable-ess", "-f"):
            tags.add("EXTRA_FLAG")
    # order: the holder first, its address read, the config copied in, then start
    if holder_run is None or holder_run[0] > ri:
        tags.add("HOLDER_NOT_FIRST")
    else:
        hn = val(holder_run[1], "--name"); on_net = False
        for n_, v_ in nets.items():
            if val(holder_run[1], "--network", "--net") == n_:
                on_net = True
        for ci, c in connects:
            if hn in c and ipread is not None and ci < ipread:
                on_net = True
        if not on_net:
            tags.add("HOLDER_NOT_ON_NET")
    st = start_cmd if start_cmd is not None else ri
    if ipread is None or ipread > st:
        tags.add("START_BEFORE_ADDR")
    if start_cmd is None:
        tags.add("NO_START")
    # the config: the image's own file, copied out, edited, copied back in before start
    cfg = None
    cpin = [(i, p) for i, p in caps if start_cmd is None or i < start_cmd]
    if not caps:
        tags.add("NO_CONFIG"); tags.add("RESPONDTO"); tags.add("START_BEFORE_CONF")
    elif not cpin:
        tags.add("START_BEFORE_CONF"); cfg = open(caps[-1][1], errors="replace").read()
    else:
        cfg = open(cpin[-1][1], errors="replace").read()
    def norm(text):
        out = []
        for l in text.split("\n"):
            l = l.strip()
            if not l or l[0] in "#;" or l.startswith("["):
                continue
            out.append(re.sub(r"\s*=\s*", " = ", l).rstrip() if "=" in l else l)
        return out
    try:
        base = norm(open(d + "/base.conf").read())
    except OSError:
        base = []
    if cfg is not None:
        conflines = norm(cfg)
        kv = {}
        for l in conflines:
            if "=" in l:
                k, v = l.split("=", 1); kv[k.strip().lower()] = v.strip()
        SERVERS = set("sql smb quic rdp kerberos ftp pop smtp imap http https dns ldap dcerpc winrm snmp mqtt mysql dhcpv6".split())
        on = {k for k, v in kv.items() if v.lower() == "on" and k in SERVERS}
        if on - {"smb", "http"}:
            tags.add("EXTRA_SERVER")
        if {"smb", "http"} - on:
            tags.add("MISSING_SERVER")
        if kv.get("respondto") != HOLDER_IP or kv.get("respondto") == CANARY:
            tags.add("RESPONDTO")
        bkeys = [l.split("=", 1)[0].strip().lower() for l in base if "=" in l]
        if any(k not in kv for k in bkeys):
            tags.add("DROPPED_KEY")
    # exact pin
    try:
        g = open(os.path.join(root, "scripts/testdata/responder-pin.txt")).read().split("\n")
    except OSError:
        g = None
    if g is None:
        tags.add("PIN_MISSING")
    else:
        sec = None; gcmd = ""; gconf = []
        for l in g:
            s = l.strip()
            if s == "[command]": sec = "c"; continue
            if s == "[config]": sec = "f"; continue
            if sec is None or not s or s[0] in "#;" or (sec == "f" and s.startswith("[")): continue
            if sec == "c": gcmd = s
            elif sec == "f": gconf.append(re.sub(r"\s*=\s*", " = ", s).rstrip() if "=" in s else s)
        args = list(run[1:]); out = [run[0]]; k = 0
        while k < len(args):
            a = args[k]
            if a == img: out.append("@IMAGE@")
            elif a == "--name": out += [a, "@NAME@"]; k += 1
            elif a in ("--network", "--net"): out += [a, "@NET@"]; k += 1
            else: out.append(a)
            k += 1
        if " ".join(out) != gcmd:
            tags.add("PIN_CMD")
        if cfg is not None:
            want = list(base)
            for gl in gconf:
                if "=" not in gl:
                    continue
                k_, v_ = gl.split("=", 1)
                nl = (k_.strip() + " = " + v_.strip().replace("@HOLDER_IP@", HOLDER_IP)).rstrip()
                hit = False
                for n, w in enumerate(want):
                    if w.split("=", 1)[0].strip().lower() == k_.strip().lower():
                        want[n] = nl; hit = True
                if not hit:
                    want.append(nl)
            # round 3: every other server switch (and DHCPv6) is forced Off, SMB and HTTP On
            for n, w in enumerate(want):
                if "=" in w and w[:1] not in "#;" and not w.startswith("["):
                    kk = w.split("=", 1)[0].strip().lower()
                    if kk in SERVERS and kk not in ("smb", "http"):
                        want[n] = w.split("=", 1)[0].rstrip() + " = Off"
            if [x.rstrip() for x in conflines] != [x.rstrip() for x in want]:
                tags.add("PIN_CONF")
    # cleanup of the container
    if not any(i > ri and name in c for i, c in rms):
        tags.add("NOT_REMOVED_CONTAINER")
for i, n in created:
    if not any(j > i and n in c for j, c in netrms):
        tags.add("NOT_REMOVED_NET")
print("\n".join(sorted(tags)))
PY
}

beh() { # beh <root> <image> [VAR=val...] -> tags
  local root="$1" img="$2"; shift 2
  local out; out="$(mktemp -d "$work/run.XXXXXX")"
  run_stub "$root" "$out" "$img" "$@"
  local ext=false ign=0
  [[ " $* " == *" STUB_EXT_NET_INTERNAL=true "* ]] && ext=true
  [[ " $* " == *" STUB_CREATE_IGNORES_INTERNAL=1 "* ]] && ign=1
  CANARY_IP="$CANARY_IP" analyse "$root" "$out" "$img" "$ext" "$ign"
}

ALIAS=poisoner-fixture:pinned
TAGIMG=registry.example.com/ai/birdcage-fixtures/poisoner-fixture:latest
good_tags()    { beh "$1" "$ALIAS" STUB_IMAGE_PRESENT=1 STUB_LISTENS=1; }
fail_tags()    { beh "$1" "$ALIAS" STUB_IMAGE_PRESENT=1 STUB_LISTENS=0; }
nonint_tags()  { beh "$1" "$ALIAS" STUB_IMAGE_PRESENT=1 STUB_LISTENS=1 STUB_CREATE_IGNORES_INTERNAL=1; }
hostnet_tags() { beh "$1" "$ALIAS" STUB_IMAGE_PRESENT=1 STUB_LISTENS=1 STUB_CREATE_IGNORES_INTERNAL=1 E2E_NET=host; }
tagimg_tags()  { beh "$1" "$TAGIMG" STUB_IMAGE_PRESENT=0 STUB_LISTENS=1; }
absent_tags()  { beh "$1" "$ALIAS" STUB_IMAGE_PRESENT=0 STUB_LISTENS=1; }
# `run` (up, journey, down under one EXIT trap): the stub stack dies at enrolment,
# so a clean exit path has to remove the fixture and the network itself.
run_tags()     { beh "$1" "$ALIAS" STUB_IMAGE_PRESENT=1 STUB_LISTENS=1 SUBCMD=run; }

# Runs every check on <root>; <prefix> names them. Used on the real tree and,
# in self-tests, on the reference tree with a violation planted.
all_tags() { # all_tags <root> -> sets S G F N H T A
  S="$(static_tags "$1")"; G="$(good_tags "$1")"; F="$(fail_tags "$1")"
  N="$(nonint_tags "$1")"; H="$(hostnet_tags "$1")"; T="$(tagimg_tags "$1")"; A="$(absent_tags "$1")"; R="$(run_tags "$1")"
}

# ---- real tree ---------------------------------------------------------------
all_tags "$repo_root"
check "1 no tracked file but the pin builds, fetches or configures Responder" "$(clean "$S" '^C1:')" "$(grep '^C1:' <<< "$S" | head -5 | tr '\n' ';')"
check "2 the only reference is the digest-pinned private fixtures image" "$(clean "$S" '^C2:')" "$(grep '^C2:' <<< "$S" | head -5 | tr '\n' ';')"
check "2 a tag-only or absent fixture image is refused, never pulled by tag" \
  "$(tf_none() { :; }; if has "$T$A" 'STARTED\|PULL_UNPINNED'; then echo 1; else echo 0; fi)" "T=[$(tr '\n' ' ' <<< "$T")] A=[$(tr '\n' ' ' <<< "$A")]"
check "3 the journey scripts and the job ask for no host network, privilege or ports" "$(clean "$S" '^C3:')" "$(grep '^C3:' <<< "$S" | head -5 | tr '\n' ';')"
check "3 the fixture runs on an internal network, no host net, ports or extra capabilities" \
  "$(if has "$G" 'NO_RUN\|NET_NOT_INTERNAL\|HOST_NET\|PUBLISHED\|CAPS\|PRIVILEGED'; then echo 1; else echo 0; fi)" "got [$(tr '\n' ' ' <<< "$G")]"
check "3 no host path is mounted into the fixture (the config is created, copied in, then started)" \
  "$(clean "$G" 'HOST_MOUNT\|NO_START\|START_BEFORE_CONF\|NO_CONFIG')" "got [$(tr '\n' ' ' <<< "$G")]"
check "3 every start of the fixture image is held to the rules, not just the first" "$(clean "$G" 'EXTRA_START')" "got [$(tr '\n' ' ' <<< "$G")]"
check "2 the holder starts first on the sealed network, its address is read, then the fixture starts" \
  "$(clean "$G" 'HOLDER_NOT_FIRST\|HOLDER_NOT_ON_NET\|START_BEFORE_ADDR')" "got [$(tr '\n' ' ' <<< "$G")]"
check "6 a run that dies midway removes the fixture and the network" \
  "$(if has "$R" 'STARTED' && ! has "$R" 'NOT_REMOVED'; then echo 0; else echo 1; fi)" "got [$(tr '\n' ' ' <<< "$R")]"
check "3 the script refuses to start the fixture on a network that is not internal" \
  "$(clean "$N" 'STARTED')" "started on a non-internal network: [$(tr '\n' ' ' <<< "$N")]"
check "3 the script refuses to start the fixture on the host network" "$(clean "$H" 'STARTED')" "started with E2E_NET=host"
check "4 no CI job and no script outside the journey references the fixture" "$(clean "$S" '^C4:')" "$(grep '^C4:' <<< "$S" | head -5 | tr '\n' ';')"
check "10 the synthetic job runs only the synthetic mode, and no other job names it, its mode or its script (#351)" \
  "$(clean "$S" '^C10:')" "$(grep '^C10:' <<< "$S" | head -5 | tr '\n' ';')"
check "5 the starting script traps EXIT and removes container and network" "$(clean "$S" '^C5:')" "$(grep '^C5:' <<< "$S" | head -5 | tr '\n' ';')"
check "5 a failed start leaves no container or network behind" \
  "$(if has "$F" 'NOT_REMOVED'; then echo 1; else echo 0; fi)" "left behind: [$(tr '\n' ' ' <<< "$F")]"
check "6 docs/testing.md and the inventory row state the approval" "$(clean "$S" '^C6:')" "$(grep '^C6:' <<< "$S" | head -5 | tr '\n' ';')"
check "7 only the SMB and HTTP servers are on" "$(if has "$G" 'EXTRA_SERVER\|MISSING_SERVER\|NO_CONFIG'; then echo 1; else echo 0; fi)" "got [$(tr '\n' ' ' <<< "$G")]"
check "7 RespondTo is the holder's inspected address alone, never the enrolment address" "$(clean "$G" 'RESPONDTO')" "got [$(tr '\n' ' ' <<< "$G")]"
check "1 every key of the image's own Responder.conf stays present" "$(clean "$G" 'DROPPED_KEY')" "got [$(tr '\n' ' ' <<< "$G")]"
check "7 it binds one named interface, never all, and takes no extra modes" "$(if has "$G" 'IFACE\|EXTRA_FLAG'; then echo 1; else echo 0; fi)" "got [$(tr '\n' ' ' <<< "$G")]"
check "7 the exact command line and config match scripts/testdata/responder-pin.txt" \
  "$(if has "$G" 'PIN_CMD\|PIN_CONF\|PIN_MISSING\|NO_RUN'; then echo 1; else echo 0; fi)" "got [$(tr '\n' ' ' <<< "$G")]"

# ---- self-tests: a reference tree passes, each planted violation is caught --
ref="$work/ref"
mkdir -p "$ref/scripts/e2e" "$ref/scripts/testdata" "$ref/docs" "$ref/supply-chain"
cp "$repo_root/.gitlab-ci.yml" "$ref/"
cp "$repo_root/scripts/e2e/poisoner.sh" "$repo_root/scripts/e2e/agent-settings.sh" "$ref/scripts/e2e/"
cp "$repo_root/scripts/testdata/responder-pin.txt" "$ref/scripts/testdata/"
cat > "$ref/docs/testing.md" <<'EOF'
## Attack-tool fixtures

Responder v3.2.2.0 is approved (owner, 2026-11-25) for defensive testing only,
in the owner's private project and nowhere else. It joins only an internal network the journey
creates, with no published ports and no added capabilities, answers only the
canary (RespondTo), and is removed on exit and on failure. Moving the digest or
changing its scope is a reviewed change.

## Next
EOF
printf '| 220 | Responder | pin | v3.2.2.0 | GPL-3.0 | defensive testing only; owner approval 2026-11-25 |\n' > "$ref/supply-chain/dependency-inventory.md"
{
  cat <<'H'
#!/usr/bin/env bash
set -eu
case "${1:-up}" in
  up) ;;
  run) ;;
  *) exit 2 ;;
esac
FIXTURE="${E2E_PREFIX}-poisoner-fixture"
HOLDER="${E2E_PREFIX}-poisoner-holder"
NET="${E2E_PREFIX}-poisoner-net"
IMG="${E2E_POISONER_FIXTURE_IMAGE:-}"
conf=""
cleanup() {
  docker rm --force "$FIXTURE" "$HOLDER" >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
  [ -z "$conf" ] || rm -f "$conf"
}
trap cleanup EXIT
case "$IMG" in
  *@sha256:*) docker pull -q "$IMG" >/dev/null ;;
  *) docker image inspect "$IMG" >/dev/null 2>&1 || { echo "refusing: no local image, and a tag is never pulled" >&2; exit 1; } ;;
esac
docker network create --internal "$NET" >/dev/null
[ "$(docker network inspect --format '{{.Internal}}' "$NET")" = true ] || { echo "refusing: network is not internal" >&2; exit 1; }
docker run --detach --name "$HOLDER" --network "$NET" --read-only --cap-drop ALL --memory 32m holder:img >/dev/null
HOLDER_IP="$(docker inspect --format '{{(index .NetworkSettings.Networks "'"$NET"'").IPAddress}}' "$HOLDER")"
conf="$(mktemp)"
docker create --name "$FIXTURE" --network "$NET" --init --memory 512m --cpus 1.0 --entrypoint sh "$IMG" -c 'cd /opt/responder && exec python3 -u ./Responder.py -I eth0 -v' >/dev/null
docker cp "$FIXTURE:/opt/responder/Responder.conf" "$conf"
H
  # one sed per key the pin changes, in the image's own file
  sed '1,/^\[config\]$/d' "$ref/scripts/testdata/responder-pin.txt" | python3 -I -c '
import sys
for l in sys.stdin:
    l = l.strip()
    if not l or l.startswith("[") or "=" not in l:
        if l.startswith("[") or not l:
            continue
    k, v = [x.strip() for x in l.split("=", 1)]
    v = v.replace("@HOLDER_IP@", "$HOLDER_IP")
    print("sed -i \"s|^%s *=.*|%s = %s|\" \"$conf\"" % (k, k, v))
for k in "QUIC MYSQL DHCPv6".split():
    print("sed -i \"s|^%s *=.*|%s = Off|\" \"$conf\"" % (k, k))
'
  cat <<'T'
docker cp "$conf" "$FIXTURE:/opt/responder/Responder.conf"
docker start "$FIXTURE" >/dev/null
for _ in 1 2 3; do docker logs "$FIXTURE" 2>&1 | grep -qF 'Listening for events...' && exit 0; sleep 1; done
exit 1
T
} > "$ref/scripts/e2e/poisoner-stack.sh"
git -C "$ref" init -q && git -C "$ref" add -A

all_tags "$ref"
check "self-test: the reference tree passes every static check" "$(clean "$S" '^C')" "$S"
check "self-test: the reference tree starts sealed, pinned and cleaned up" \
  "$(if has "$G$F" 'STARTED' && ! has "$G" 'NO_RUN\|NET_NOT_INTERNAL\|HOST_NET\|HOST_MOUNT\|PUBLISHED\|CAPS\|PRIVILEGED\|PIN_\|EXTRA_\|MISSING_\|IFACE\|RESPONDTO\|NO_CONFIG\|NO_START\|NOT_REMOVED\|DROPPED\|HOLDER_\|START_BEFORE' && ! has "$F" 'NOT_REMOVED' && ! has "$R" 'NOT_REMOVED'; then echo 0; else echo 1; fi)" "G=[$(tr '\n' ' ' <<< "$G")] F=[$(tr '\n' ' ' <<< "$F")] R=[$(tr '\n' ' ' <<< "$R")]"
check "self-test: the reference tree refuses a non-internal net, host net, tag or absent image" \
  "$(if has "$N$H$T$A" 'STARTED\|PULL_UNPINNED'; then echo 1; else echo 0; fi)" "N=[$(tr '\n' ' ' <<< "$N")] H=[$(tr '\n' ' ' <<< "$H")] T=[$(tr '\n' ' ' <<< "$T")] A=[$(tr '\n' ' ' <<< "$A")]"

plant() { # plant <name> <file> <sed-args...>: copies the reference, edits one file
  local name="$1" file="$2"; shift 2
  rm -rf "$work/p-$name"; cp -a "$ref" "$work/p-$name"
  sed -i "$@" "$work/p-$name/$file"
  git -C "$work/p-$name" add -A
}
S_="scripts/e2e/poisoner-stack.sh"
addfile() { # addfile <name> <path> <content>: copies the reference, adds a tracked file
  rm -rf "$work/p-$1"; cp -a "$ref" "$work/p-$1"
  mkdir -p "$(dirname "$work/p-$1/$2")"; printf '%s\n' "$3" > "$work/p-$1/$2"; git -C "$work/p-$1" add -A
}

# 1
addfile c1a scripts/setup-tools.sh 'git clone https://github.com/lgandx/Responder /opt/r'
check "self-test 1: a git clone of Responder in a script is caught" "$(caught "$(static_tags "$work/p-c1a")" '^C1:')" "not caught"
addfile c1b build/e2e-responder/Dockerfile 'FROM debian:trixie-slim'
check "self-test 1: a Dockerfile under a Responder directory is caught" "$(caught "$(static_tags "$work/p-c1b")" '^C1:')" "not caught"
addfile c1c docs/notes.md 'run pip install responder to try it'
check "self-test 1: a pip install of Responder in docs is caught" "$(caught "$(static_tags "$work/p-c1c")" '^C1:')" "not caught"
addfile c1d scripts/e2e/fixtures/r.conf $'[Responder Core]\nSMB = On'
check "self-test 1: a Responder config file is caught" "$(caught "$(static_tags "$work/p-c1d")" '^C1:')" "not caught"
# 2
plant c2a scripts/testdata/responder-pin.txt 's|^digest = sha256:[0-9a-f]*|digest = latest|'
check "self-test 2: a pin digest that is not a sha256 is caught" "$(caught "$(static_tags "$work/p-c2a")" '^C2:')" "not caught"
plant c2b .gitlab-ci.yml 's|^e2e:poisoner-synthetic:|&\n  image: other.example.com/ai/birdcage-fixtures/poisoner-fixture@sha256:0000000000000000000000000000000000000000000000000000000000000000|'
plant c2d .gitlab-ci.yml 's|^    E2E_POISONER_MODE: .*|&\n    E2E_POISONER_FIXTURE_DIGEST: x|'
check "self-test 2: a digest variable back in CI is caught" "$(caught "$(static_tags "$work/p-c2d")" '^C2:')" "not caught"
check "self-test 2: a second reference to the fixtures registry is caught" "$(caught "$(static_tags "$work/p-c2b")" '^C2:')" "not caught"
plant c2c "$S_" 's|^  \*) docker image inspect.*|  *) docker pull -q "$IMG" >/dev/null ;;|'
check "self-test 2: pulling a tag-only image is caught" "$(caught "$(absent_tags "$work/p-c2c")" 'STARTED\|PULL_UNPINNED')" "not caught"
check "self-test 2: pulling a registry tag is caught" "$(caught "$(tagimg_tags "$work/p-c2c")" 'STARTED\|PULL_UNPINNED')" "not caught"
# 3
plant c3a "$S_" -e 's/ --internal//' -e '/network inspect/d'
check "self-test 3: a fixture on a non-internal network is caught" "$(caught "$(good_tags "$work/p-c3a")" 'NET_NOT_INTERNAL')" "not caught"
check "self-test 3: starting on a non-internal network despite the check is caught" "$(caught "$(nonint_tags "$work/p-c3a")" 'STARTED')" "not caught"
plant c3b "$S_" 's|--network "$NET"|--network host|'
check "self-test 3: --network host is caught (behaviour)" "$(caught "$(good_tags "$work/p-c3b")" 'HOST_NET')" "not caught"
check "self-test 3: --network host is caught (static)" "$(caught "$(static_tags "$work/p-c3b")" '^C3:')" "not caught"
plant c3f "$S_" -e 's/ --internal//' -e '/network inspect/d' -e 's|--network "$NET"|--network "$E2E_NET"|'
check "self-test 3: starting on the host network is caught" "$(caught "$(hostnet_tags "$work/p-c3f")" 'STARTED')" "not caught"
plant c3c "$S_" 's|--init|--init -p 445:445|'
check "self-test 3: a published port is caught" "$(caught "$(good_tags "$work/p-c3c")" 'PUBLISHED')" "not caught"
plant c3d "$S_" 's|--init|--init --cap-add SYS_ADMIN|'
check "self-test 3: an added capability beyond the allowed two is caught" "$(caught "$(good_tags "$work/p-c3d")" 'CAPS')" "not caught"
plant c3e .gitlab-ci.yml '/^e2e:poisoner-synthetic:/,/^[^ #]/ s|^  script:$|  script:\n    - docker run --privileged --network host x|'
check "self-test 3: a privileged host-network line in the job is caught" "$(caught "$(static_tags "$work/p-c3e")" '^C3:')" "not caught"
# 4
rm -rf "$work/p-c4a"; cp -a "$ref" "$work/p-c4a"
printf '\nsome:job:\n  script:\n    - scripts/e2e/poisoner-stack.sh up\n' >> "$work/p-c4a/.gitlab-ci.yml"; git -C "$work/p-c4a" add -A
check "self-test 4: another job running the poisoner stack is caught" "$(caught "$(static_tags "$work/p-c4a")" '^C4:')" "not caught"
rm -rf "$work/p-c4b"; cp -a "$ref" "$work/p-c4b"
printf '\nother:\n  variables:\n    E2E_POISONER_FIXTURE_IMAGE: x\n  script:\n    - echo\n' >> "$work/p-c4b/.gitlab-ci.yml"; git -C "$work/p-c4b" add -A
check "self-test 4: another job setting the fixture variable is caught" "$(caught "$(static_tags "$work/p-c4b")" '^C4:')" "not caught"
rm -rf "$work/p-c4j"; cp -a "$ref" "$work/p-c4j"
printf '\n.tpl:\n  tags: [responder-isolated]\n' >> "$work/p-c4j/.gitlab-ci.yml"; git -C "$work/p-c4j" add -A
check "self-test 4: a template with a Responder runner tag is caught (#351)" "$(caught "$(static_tags "$work/p-c4j")" '^C4:.*\.tpl')" "not caught"
rm -rf "$work/p-c4k"; cp -a "$ref" "$work/p-c4k"
printf '\ne2e:poisoner:\n  script:\n    - scripts/e2e/poisoner-stack.sh run\n' >> "$work/p-c4k/.gitlab-ci.yml"; git -C "$work/p-c4k" add -A
check "self-test 4: an e2e:poisoner job back in CI is caught (#351)" "$(caught "$(static_tags "$work/p-c4k")" '^C4:.*e2e:poisoner references')" "not caught"
addfile c4c scripts/run-all.sh 'scripts/e2e/poisoner-stack.sh up'
check "self-test 4: a script outside the journey calling the stack is caught" "$(caught "$(static_tags "$work/p-c4c")" '^C4:')" "not caught"
addfile c4d scripts/e2e/live-check.sh 'FIXTURE_DIGEST="$(sed -n x .gitlab-ci.yml)"'
check "self-test 4: live-check.sh reading the fixture digest is caught" "$(caught "$(static_tags "$work/p-c4d")" '^C4:.*live-check.sh')" "not caught"
addfile c4e scripts/e2e/live-check.sh 'docker run -d --name "$X" "$IMG" python3 Responder.py -I eth0'
check "self-test 4: live-check.sh running Responder is caught" "$(caught "$(static_tags "$work/p-c4e")" '^C4:.*live-check.sh')" "not caught"
addfile c4f scripts/e2e/live-check.sh '# the answerer is a stand-in for the tool, not the tool'
check "self-test 4: a live-check.sh that names no fixture passes" "$(clean "$(static_tags "$work/p-c4f")" '^C[14]:.*live-check.sh')" "flagged"
addfile c4i scripts/responder-apply-pin2.test.sh 'FIXTURE = "poisoner-fixture"; RespondTo = x'
check "self-test 4: a look-alike of the pin-apply test file is not exempt" "$(caught "$(static_tags "$work/p-c4i")" '^C[14]:')" "not caught"
addfile c4h scripts/other-check.py 'FIXTURE = "poisoner-fixture"'
check "self-test 4: another script that names the fixture is not allowed" "$(caught "$(static_tags "$work/p-c4h")" '^C[14]:')" "not caught"
# 5
plant c5 "$S_" '/^trap cleanup EXIT/d'
check "self-test 5: a missing EXIT trap is caught (static)" "$(caught "$(static_tags "$work/p-c5")" '^C5:')" "not caught"
check "self-test 5: a failed start that leaves container and network is caught" "$(caught "$(fail_tags "$work/p-c5")" 'NOT_REMOVED_CONTAINER')" "not caught"
check "self-test 5: a failed start that leaves the network is caught" "$(caught "$(fail_tags "$work/p-c5")" 'NOT_REMOVED_NET')" "not caught"
plant c5b "$S_" '/network rm/d'
check "self-test 5: never removing the network is caught" "$(caught "$(static_tags "$work/p-c5b")" '^C5:')" "not caught"
# 6
plant c6a docs/testing.md 's/defensive testing/testing/'
check "self-test 6: docs/testing.md without 'defensive testing' is caught" "$(caught "$(static_tags "$work/p-c6a")" '^C6:.*testing.md')" "not caught"
plant c6b docs/testing.md 's/2026-11-25/some day/'
check "self-test 6: docs/testing.md without the approval date is caught" "$(caught "$(static_tags "$work/p-c6b")" '^C6:.*testing.md')" "not caught"
plant c6c supply-chain/dependency-inventory.md 's/defensive testing only; //'
check "self-test 6: an inventory row without the approval is caught" "$(caught "$(static_tags "$work/p-c6c")" '^C6:.*inventory')" "not caught"
addfile c6d supply-chain/more.md 'x'
printf 'The owner has not individually approved it. Responder is not individually approved.\n' >> "$work/p-c6d/supply-chain/dependency-inventory.md"; git -C "$work/p-c6d" add -A
check "self-test 6: an inventory that still says Responder is unapproved is caught" "$(caught "$(static_tags "$work/p-c6d")" '^C6:.*inventory')" "not caught"
# 7
plant c7a "$S_" 's|HTTPS = Off|HTTPS = On|'
check "self-test 7: an extra server turned on is caught" "$(caught "$(good_tags "$work/p-c7a")" 'EXTRA_SERVER')" "not caught"
plant c7b "$S_" 's|RespondTo = \$HOLDER_IP|RespondTo = 0.0.0.0/0|'
check "self-test 7: RespondTo wider than the canary is caught" "$(caught "$(good_tags "$work/p-c7b")" 'RESPONDTO')" "not caught"
plant c7c "$S_" 's|-I eth0|-I ALL|'
check "self-test 7: binding all interfaces is caught" "$(caught "$(good_tags "$work/p-c7c")" 'IFACE')" "not caught"
plant c7d "$S_" 's|-I eth0 -v|-I eth0 -v -w|'
check "self-test 7: an extra mode flag is caught" "$(caught "$(good_tags "$work/p-c7d")" 'EXTRA_FLAG')" "not caught"
plant c7e "$S_" 's|--memory 512m|--memory 2g|'
check "self-test 7: any difference in the command line is caught" "$(caught "$(good_tags "$work/p-c7e")" 'PIN_CMD')" "not caught"
plant c7f "$S_" 's/|SMB = On|/|SMB = Off|/'
check "self-test 7: any difference in the config is caught" "$(caught "$(good_tags "$work/p-c7f")" 'PIN_CONF')" "not caught"
plant c7g "$S_" '/^docker cp "\$conf"/d'
check "self-test 7: a run with no pinned config is caught" "$(caught "$(good_tags "$work/p-c7g")" 'NO_CONFIG')" "not caught"
plant c7h scripts/testdata/responder-pin.txt 's|-I eth0|-I eth1|'
check "self-test 7: a changed pin file no longer matches the journey" "$(caught "$(good_tags "$work/p-c7h")" 'PIN_CMD')" "not caught"

# ---- review round 1 (#187): items 1, 2, 3, 5, 6, 7 ---------------------------
mv_line() { # mv_line <name> <pattern-to-move> <anchor-pattern> <before|after>: reorder two lines of the reference stack
  rm -rf "$work/p-$1"; cp -a "$ref" "$work/p-$1"
  python3 -I - "$work/p-$1/$S_" "$2" "$3" "$4" <<'PY3'
import re, sys
path, mv, anchor, where = sys.argv[1:5]
ls = open(path).read().split("\n")
line = next(l for l in ls if re.search(mv, l))
ls.remove(line)
i = next(n for n, l in enumerate(ls) if re.search(anchor, l))
ls.insert(i if where == "before" else i + 1, line)
open(path, "w").write("\n".join(ls))
PY3
  git -C "$work/p-$1" add -A
}
# 1: no host-path mount; the config is the image's own, created, copied in, then started
plant r1a "$S_" 's|--init|--init -v "$conf:/opt/responder/Responder.conf:ro"|'
check "self-test 1: a host-path -v mount of the config is caught (behaviour)" "$(caught "$(good_tags "$work/p-r1a")" 'HOST_MOUNT')" "not caught"
check "self-test 1: a host-path -v mount of the config is caught (static)" "$(caught "$(static_tags "$work/p-r1a")" '^C3:.*mounts a host path')" "not caught"
plant r1b "$S_" 's|^docker cp "\$FIXTURE:/opt/responder/Responder.conf" "\$conf"|printf "[Responder Core]\\nSMB = On\\nHTTP = On\\n" > "$conf"|'
check "self-test 1: a config written from scratch drops the image's keys and is caught" "$(caught "$(good_tags "$work/p-r1b")" 'DROPPED_KEY')" "not caught"
mv_line r1c '^docker start' '^docker cp "\$conf"' before
check "self-test 1: starting before the config is copied in is caught" "$(caught "$(good_tags "$work/p-r1c")" 'START_BEFORE_CONF')" "not caught"
# 2: RespondTo is the holder's inspected address; the holder starts first
plant r2a "$S_" 's|RespondTo = \$HOLDER_IP|RespondTo = 192.0.2.20|'
check "self-test 2: the enrolment address as RespondTo is caught" "$(caught "$(good_tags "$work/p-r2a")" 'RESPONDTO')" "not caught"
mv_line r2b '^docker run --detach --name "\$HOLDER"' '^docker start' after
check "self-test 2: a holder that starts after the fixture is caught" "$(caught "$(good_tags "$work/p-r2b")" 'HOLDER_NOT_FIRST')" "not caught"
mv_line r2c '^docker start' '^HOLDER_IP=' before
check "self-test 2: starting the fixture before the holder's address is read is caught" "$(caught "$(good_tags "$work/p-r2c")" 'START_BEFORE_ADDR')" "not caught"
plant r2d "$S_" '/^HOLDER_IP=/d'
check "self-test 2: never reading the holder's address is caught" "$(caught "$(good_tags "$work/p-r2d")" 'START_BEFORE_ADDR')" "not caught"
plant r2e "$S_" 's|docker run --detach --name "\$HOLDER" --network "\$NET"|docker run --detach --name "$HOLDER" --network bridge|'
check "self-test 2: a holder that is not on the sealed network is caught" "$(caught "$(good_tags "$work/p-r2e")" 'HOLDER_NOT_ON_NET')" "not caught"
# 3: no hard-coded owner id
plant r3a .gitlab-ci.yml 's|^variables:|&\n  OWNER_ID: "2"|'
check "self-test 3: an owner id in the CI job is caught" "$(caught "$(static_tags "$work/p-r3a")" '^C8:')" "not caught"
# 5: every start of the fixture image names the internal network
plant r5a "$S_" '/^docker start/i docker run -d "$IMG" sleep 1'
check "self-test 5: a second docker run of the fixture with no --network is caught (static)" "$(caught "$(static_tags "$work/p-r5a")" '^C3:.*does not name the internal network')" "not caught"
check "self-test 5: a second docker run of the fixture with no --network is caught (behaviour)" "$(caught "$(good_tags "$work/p-r5a")" 'NET_NOT_INTERNAL')" "not caught"
plant r5b "$S_" '/^docker start/i docker create --name x --network host "$IMG"'
check "self-test 5: a second docker create of the fixture on the host network is caught" "$(caught "$(good_tags "$work/p-r5b")" 'HOST_NET')" "not caught"
plant r5c scripts/e2e/poisoner.sh '$a docker run -d "$FIXTURE_IMAGE" sleep 1'
check "self-test 5: a start of the fixture image in another file is caught" "$(caught "$(static_tags "$work/p-r5c")" '^C3:.*poisoner.sh')" "not caught"
addfile r5d scripts/other.sh $'docker run \\\n  --detach "$E2E_POISONER_FIXTURE_IMAGE"'
check "self-test 5: a continued line starting the fixture with no network is caught" "$(caught "$(static_tags "$work/p-r5d")" '^C3:.*other.sh')" "not caught"
# 6: `run` removes everything on every exit; CI calls it
check "self-test 6: the reference tree's run removes the fixture and network after dying midway" "$(if has "$(run_tags "$ref")" 'STARTED' && ! has "$(run_tags "$ref")" 'NOT_REMOVED'; then echo 0; else echo 1; fi)" "got [$(run_tags "$ref" | tr '\n' ' ')]"
check "self-test 6: a run with no EXIT trap leaves things behind and is caught" "$(caught "$(run_tags "$work/p-c5")" 'NOT_REMOVED')" "not caught"
plant r6a .gitlab-ci.yml 's|poisoner-stack.sh run|poisoner-stack.sh up|'
check "self-test 6: CI calling up instead of run is caught" "$(caught "$(static_tags "$work/p-r6a")" '^C5:.*run')" "not caught"
plant r6b .gitlab-ci.yml '/^e2e:poisoner-synthetic:/,/^[^ #]/ s|^    - bash scripts/e2e/poisoner-stack.sh run$|&\n    - scripts/e2e/poisoner.sh|'
check "self-test 6: CI also running the journey outside run is caught" "$(caught "$(static_tags "$work/p-r6b")" '^C5:.*outside')" "not caught"
plant r6c .gitlab-ci.yml '/^e2e:poisoner-synthetic:/,/^[^ #]/ s|poisoner-stack.sh down|echo down|'
check "self-test 6: an after_script that no longer calls down is caught" "$(caught "$(static_tags "$work/p-r6c")" '^C5:.*after_script')" "not caught"
plant r6d "$S_" '/^  run) ;;$/d'
check "self-test 6: a stack script with no run mode is caught" "$(caught "$(static_tags "$work/p-r6d")" '^C5:.*run')" "not caught"
# round 2 item 2: agent-settings.sh takes the sealed network's address only
plant r2f scripts/e2e/agent-settings.sh 's|{{(index .NetworkSettings.Networks "'"'"'"$POISONER_NET"'"'"'").IPAddress}}|{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}|'
check "self-test 2: ranging over every network's address in agent-settings.sh is caught" "$(caught "$(static_tags "$work/p-r2f")" '^C9:.*joined')" "not caught"
plant r2g scripts/e2e/agent-settings.sh 's|index .NetworkSettings.Networks "|index .NetworkSettings.Networks "shared-|;s|POISONER_NET|SHARED_NET|g'
check "self-test 2: an address read from some other network is caught" "$(caught "$(static_tags "$work/p-r2g")" '^C9:')" "not caught"
check "self-test 2: the reference agent-settings.sh passes" "$(clean "$(static_tags "$ref")" '^C9:')" "flagged"
# 7: the live check no longer uses Responder, and no text says it does
plant r7a docs/testing.md 's/^changing its scope is a reviewed change\./&\nThe live check uses Responder to answer the bait./'
check "self-test 7: docs saying a live check uses Responder is caught" "$(caught "$(static_tags "$work/p-r7a")" '^C6:.*live check')" "not caught"
plant r7b docs/testing.md 's/^changing its scope is a reviewed change\./&\nThe live check uses a synthetic answerer, not Responder./'
check "self-test 7: docs saying the live check does NOT use Responder pass" "$(clean "$(static_tags "$work/p-r7b")" '^C6:.*live check')" "flagged"
plant r7c .gitlab-ci.yml -e '/^e2e:poisoner-synthetic:/i # The live check runs Responder too.' -e 's/^# same journey in the owner.s private project .*/# same journey elsewhere./'
check "self-test 7: an e2e:poisoner-synthetic comment saying a live check uses Responder is caught" "$(caught "$(static_tags "$work/p-r7c")" '^C6:.*comment')" "not caught"

# 10 (#351): the synthetic job keeps to the synthetic mode, and stands alone
ci10() { # ci10 <name> <what> <reason, a regex> <sed-args...>: edits the reference CI file
  local name="$1" what="$2" why="$3" got; shift 3
  plant "$name" .gitlab-ci.yml "$@"
  got="$(static_tags "$work/p-$name")"
  check "self-test 10: $what is refused" "$(caught "$got" "^C10:.*$why")" "got [$(tr '\n' ';' <<< "$got")]"
}
in_syn='/^e2e:poisoner-synthetic:/,/^[^ #]/'
run_='^    - bash scripts/e2e/poisoner-stack.sh run$'
ci10 m1 "another mode in variables" 'sets a mode other' 's|^    E2E_POISONER_MODE: synthetic|    E2E_POISONER_MODE: live|'
ci10 m2 "an unset mode" 'do not set the synthetic mode' '/^    E2E_POISONER_MODE: synthetic/d'
ci10 m3 "an empty mode" 'sets a mode other' 's|^    E2E_POISONER_MODE: synthetic|    E2E_POISONER_MODE: ""|'
ci10 m4 "another mode in a rule's variables" 'sets a mode other' "$in_syn s|^  variables:\$|  rules: [{variables: {E2E_POISONER_MODE: live}}]\n&|"
ci10 m5 "another mode exported in the script" 'commands touch the mode' "s|$run_|    - export E2E_POISONER_MODE=live\n&|"
ci10 m6 "another mode inline before the command" 'commands touch the mode' "s|$run_|    - E2E_POISONER_MODE=live bash scripts/e2e/poisoner-stack.sh run|"
ci10 m7 "another mode in before_script" 'commands touch the mode' "$in_syn s|^  before_script:\$|&\n    - export E2E_POISONER_MODE=live|"
ci10 m8 "the mode unset in the script" 'commands touch the mode' "s|$run_|    - unset E2E_POISONER_MODE\n&|"
ci10 m9 "a mode that only starts with synthetic" 'commands touch the mode' "s|$run_|    - export E2E_POISONER_MODE=synthetic-x\n&|"
ci10 m10 "a run with a cleared environment" 'other than as run or down' "s|$run_|    - env -i bash scripts/e2e/poisoner-stack.sh run\n&|"
ci10 m11 "pinned-ref" 'uses pinned-ref' "s|$run_|    - scripts/e2e/poisoner-stack.sh pinned-ref registry.example.com\n&|"
ci10 m12 "pinned-ref through a variable" 'uses pinned-ref' "s|$run_|    - bash \"\$STACK\" pinned-ref registry.example.com\n&|"
ci10 m13 "any other poisoner-stack.sh command" 'other than as run or down' "s|$run_|    - scripts/e2e/poisoner-stack.sh verify-digest x\n&|"
ci10 j1 "a job that extends the synthetic job" 'planted names the synthetic job' '$a planted:\n  extends: e2e:poisoner-synthetic'
ci10 j2 "a job that extends it in a list" 'planted names the synthetic job' '$a planted:\n  extends: [.dind, "e2e:poisoner-synthetic"]'
ci10 j3 "a job that takes its script by !reference" 'planted names the synthetic job' '$a planted:\n  script:\n    - !reference ["e2e:poisoner-synthetic", script]'
ci10 j4 "a job that needs it" 'planted names the synthetic job' '$a planted:\n  needs: ["e2e:poisoner-synthetic"]\n  script: ["true"]'
ci10 j5 "a job that merges it by anchor" 'planted names poisoner-stack.sh' -e 's|^e2e:poisoner-synthetic:|& \&syn|' -e '$a planted:\n  <<: *syn'
ci10 j6 "another job that runs poisoner-stack.sh" 'planted names poisoner-stack.sh' '$a planted:\n  script: [bash scripts/e2e/poisoner-stack.sh down]'
ci10 j7 "another job that runs it in after_script" 'planted names poisoner-stack.sh' '$a planted:\n  script: ["true"]\n  after_script: [cd scripts/e2e \&\& ./poisoner-stack.sh run]'
ci10 j8 "the mode set for the whole pipeline" 'variables names the poisoner mode' 's|^variables:$|&\n  E2E_POISONER_MODE: synthetic|'
ci10 j9 "the mode set in a template" 'planted names the poisoner mode' '$a .planted:\n  variables: {E2E_POISONER_MODE: live}'
plant m14 .gitlab-ci.yml "s|$run_|    - E2E_POISONER_MODE=synthetic bash scripts/e2e/poisoner-stack.sh run|"
check "self-test 10: the synthetic mode set inline passes" "$(clean "$(static_tags "$work/p-m14")" '^C')" "flagged"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
