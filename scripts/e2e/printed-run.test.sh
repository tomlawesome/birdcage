#!/usr/bin/env bash
# stack.sh and poisoner-stack.sh start the `docker run` command that birdcage
# prints through printed_run (scripts/e2e/delivered-conf.sh), which checks it
# word by word against a fixed table and runs it as an argument list (#351,
# statements S37 to S41). No docker daemon: a stub `docker` first on PATH
# records its arguments.
#
#   S37  no line of stack.sh, poisoner-stack.sh or delivered-conf.sh starts
#        with eval.
#   S38  printed_run accepts the blocks internal/runcmd really prints, after
#        each stack's own edits, and hands docker the same words in order.
#        The blocks are internal/runcmd/testdata/printed-run/*.txt; the job
#        that runs this has no Go toolchain, so
#        internal/runcmd/printed_run_fixtures_test.go fails when they drift
#        from the printers.
#   S39  printed_run refuses without starting anything, in one line that names
#        the flag and holds no value (a marker value proves it).
#   S40  a canary id outside ^[A-Za-z0-9_-]{1,64}$ makes stack.sh up and
#        poisoner-stack.sh up fail with nothing on stdout.
#   S41  poisoner-stack.sh run refuses an up output with a line that is not
#        one of its five exports, and runs nothing from it.
#
# Needs bash, GNU sed and coreutils; no docker, no network.
set -uo pipefail
shopt -u patsub_replacement 2>/dev/null || true

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
FX="$REPO/internal/runcmd/testdata/printed-run"
MARK="ZMARK7Q"

fail=0
check() { # check <actual> <expected> <label>
  if [ "$1" = "$2" ]; then
    echo "ok - $3"
  else
    echo "FAIL - $3: expected [$2] got [$1]"
    fail=1
  fi
}

T="$(mktemp -d)"
trap 'rm -rf "$T"' EXIT
mkdir -p "$T/rec" "$T/smart" "$T/work"

# ---------------------------------------------------------------- S37
echo "== S37: no eval =="
for f in stack.sh poisoner-stack.sh delivered-conf.sh; do
  hits="$(grep -nE '^[[:space:]]*eval([^A-Za-z0-9_]|$)' "$HERE/$f" | cut -d: -f1 | tr '\n' ' ')"
  check "$hits" "" "$f has no line starting with eval (lines: ${hits:-none})"
done

# ---------------------------------------------------------------- helpers
# A recording docker: every argument on its own line, in order.
cat > "$T/rec/docker" <<'STUB'
#!/bin/sh
printf '%s\n' "$@" >> "$DOCKER_LOG"
: > "$DOCKER_CALLED"
exit "${DOCKER_RC:-0}"
STUB
chmod +x "$T/rec/docker"

# shellcheck source=/dev/null
. "$HERE/delivered-conf.sh"   # delivered_conf_mount_sed is used as the stacks use it

# pr <printed_run arguments...>: runs printed_run in a subshell with the
# recording docker first on PATH. The caller's die and log write to stderr.
pr() {
  : > "$T/args"; rm -f "$T/called"
  (
    PATH="$T/rec:$PATH"; export DOCKER_LOG="$T/args" DOCKER_CALLED="$T/called"
    die() { echo "test: $*" >&2; exit 1; }
    log() { echo "test: $*" >&2; }
    . "$HERE/delivered-conf.sh"
    printed_run "$@"
  ) >"$T/pr.out" 2>"$T/pr.err"
}

# ---------------------------------------------------------------- the blocks, edited as the stacks edit them
PREFIX="birdcage-e2e-t"
CANARY="$PREFIX-canary";  HOLDER="$PREFIX-holder"; OC_NAME="$PREFIX-opencanary"
STATE_VOL="$PREFIX-state"; LOG_VOL="$PREFIX-log"; WORK_VOL="$PREFIX-work"
PCANARY="$PREFIX-poisoner-canary"; PHOLDER="$PREFIX-poisoner-holder"; POC="$PREFIX-poisoner-opencanary"
PSTATE="$PREFIX-poisoner-state"; PLOG="$PREFIX-poisoner-log"
POISONER_FLOOR=5s; POISONER_CEILING=2s
POISONER_HOURS='00:00-24:00/Mon,Tue,Wed,Thu,Fri,Sat,Sun'
MB_IMG="fixture-mockingbird:1"; OC_IMG="fixture-opencanary:1"

# The stacks' extraction of one block from the enrol output (stack.sh
# run_printed_command, run_opencanary_command; poisoner-stack.sh likewise).
block() { # block <fixture-file> <container name in the printed block>
  sed -n "/^docker run -d --name $2 /,/[^\\\\]\$/{p;/[^\\\\]\$/q;}" "$FX/$1"
}
# stack.sh run_printed_command's edits.
stack_mockingbird() {
  block mockingbird.txt mockingbird | sed \
    -e "s|--name mockingbird |--name $CANARY |" \
    -e "s|-v mockingbird-state:|-v $STATE_VOL:|" \
    -e "s|-v mockingbird-log:|-v $LOG_VOL:|" \
    -e "s|--network container:holder|--network container:$HOLDER|" \
    -e '/-v smb-audit:/d' \
    -e '/MOCKINGBIRD_SMB_AUDIT_PATH/d'
}
# stack.sh run_opencanary_command's edits.
stack_opencanary() {
  block opencanary.txt opencanary | sed \
    -e "s|--name opencanary |--name $OC_NAME |" \
    -e "s|--network container:holder|--network container:$HOLDER|" \
    -e "s|-v mockingbird-log:|-v $LOG_VOL:|" \
    -e "$(delivered_conf_mount_sed "$WORK_VOL" "opencanary-$OC_NAME.conf")"
}
# poisoner-stack.sh run_canary's edits; with pacing=1 the three pacing lines.
poisoner_mockingbird() { # poisoner_mockingbird <pacing 0|1>
  local pacing="--cap-add NET_RAW \\\\\\n  -e MOCKINGBIRD_POISONER_FLOOR=$POISONER_FLOOR \\\\\\n  -e MOCKINGBIRD_POISONER_CEILING=$POISONER_CEILING \\\\\\n  -e MOCKINGBIRD_POISONER_HOURS=$POISONER_HOURS \\\\"
  local out
  out="$(block mockingbird-poisoner.txt mockingbird | sed \
    -e "s|--name mockingbird |--name $PCANARY |" \
    -e "s|-v mockingbird-state:|-v $PSTATE:|" \
    -e "s|-v mockingbird-log:|-v $PLOG:|" \
    -e "s|--network container:holder|--network container:$PHOLDER|" \
    -e '/-v smb-audit:/d' \
    -e '/MOCKINGBIRD_SMB_AUDIT_PATH/d')"
  if [ "$1" = 1 ]; then out="$(printf '%s\n' "$out" | sed -e "s|--cap-add NET_RAW \\\\|$pacing|")"; fi
  printf '%s\n' "$out"
}
# poisoner-stack.sh run_opencanary's edits.
poisoner_opencanary() {
  block opencanary.txt opencanary | sed \
    -e "s|--name opencanary |--name $POC |" \
    -e "s|--network container:holder|--network container:$PHOLDER|" \
    -e "s|-v mockingbird-log:|-v $PLOG:|" \
    -e "$(delivered_conf_mount_sed "$PREFIX-work" "opencanary-$POC.conf")"
}

MB="$(stack_mockingbird)"
OC="$(stack_opencanary)"
MBM=("-v $STATE_VOL:/var/lib/mockingbird" "-v $LOG_VOL:/var/log/opencanary:ro")
OCM=("-v $LOG_VOL:/var/log/opencanary"
     "--mount type=volume,source=$WORK_VOL,target=/etc/opencanaryd/opencanary.conf,volume-subpath=opencanary-$OC_NAME.conf,readonly")

# ---------------------------------------------------------------- S38
echo "== S38: the printed blocks are accepted and docker gets the same words =="
accept() { # accept <label> <expected words file> <printed_run args...>
  local label="$1" want="$2"; shift 2
  pr "$@"; local rc=$?
  check "$rc" "0" "$label: accepted${rc:+ ($(head -c 160 "$T/pr.err" | tr '\n' ' '))}"
  [ "$rc" = 0 ] || return 0
  check "$(cat "$T/args")" "$(cat "$want")" "$label: docker got the same words in the same order"
  check "$(grep -c 'e2e-oldfs' "$T/pr.err" "$T/pr.out" | tr '\n' ' ')" "$T/pr.err:0 $T/pr.out:0 " "$label: the log holds no bait names"
  check "$(grep -c 'fake-token_A.b-1' "$T/pr.err" "$T/pr.out" | tr '\n' ' ')" "$T/pr.err:0 $T/pr.out:0 " "$label: the log holds no deploy token"
}

words() { printf '%s\n' "$@" > "$T/want"; }

words run -d --name "$CANARY" --restart unless-stopped --cap-add NET_RAW --security-opt no-new-privileges \
  -v "$STATE_VOL:/var/lib/mockingbird" -v "$LOG_VOL:/var/log/opencanary:ro" --network "container:$HOLDER" \
  -e MOCKINGBIRD_BIRDCAGE_URL=https://birdcage.example.test:8444 -e 'MOCKINGBIRD_CA_PIN=sha256/AbCdEf0123+/=' \
  -e MOCKINGBIRD_DEPLOY_TOKEN=fake-token_A.b-1 "$MB_IMG"
accept "stack.sh mockingbird" "$T/want" mockingbird "$MB" "$CANARY" "$HOLDER" "$MB_IMG" "${MBM[@]}"

words run -d --name "$OC_NAME" --restart unless-stopped --init --network "container:$HOLDER" \
  --sysctl net.ipv4.ip_unprivileged_port_start=0 --read-only --cap-drop ALL --security-opt no-new-privileges \
  --pids-limit 32 --memory 128m --tmpfs /var/tmp:size=8m -v "$LOG_VOL:/var/log/opencanary" \
  --mount "type=volume,source=$WORK_VOL,target=/etc/opencanaryd/opencanary.conf,volume-subpath=opencanary-$OC_NAME.conf,readonly" \
  "$OC_IMG"
accept "stack.sh opencanary" "$T/want" opencanary "$OC" "$OC_NAME" "$HOLDER" "$OC_IMG" "${OCM[@]}"

PMBM=("-v $PSTATE:/var/lib/mockingbird" "-v $PLOG:/var/log/opencanary:ro")
words run -d --name "$PCANARY" --restart unless-stopped --cap-add NET_RAW \
  -e "MOCKINGBIRD_POISONER_FLOOR=$POISONER_FLOOR" -e "MOCKINGBIRD_POISONER_CEILING=$POISONER_CEILING" \
  -e "MOCKINGBIRD_POISONER_HOURS=$POISONER_HOURS" --security-opt no-new-privileges \
  -v "$PSTATE:/var/lib/mockingbird" -v "$PLOG:/var/log/opencanary:ro" --network "container:$PHOLDER" \
  -e MOCKINGBIRD_BIRDCAGE_URL=https://birdcage.example.test:8444 -e 'MOCKINGBIRD_CA_PIN=sha256/AbCdEf0123+/=' \
  -e MOCKINGBIRD_DEPLOY_TOKEN=fake-token_A.b-1 -e MOCKINGBIRD_POISONER_NAMES=e2e-oldfs-01,e2e-oldfs-02 \
  -e MOCKINGBIRD_POISONER_PROFILE=office-lan "$MB_IMG"
accept "poisoner-stack.sh mockingbird with the pacing lines" "$T/want" mockingbird "$(poisoner_mockingbird 1)" "$PCANARY" "$PHOLDER" "$MB_IMG" "${PMBM[@]}"

words run -d --name "$PCANARY" --restart unless-stopped --cap-add NET_RAW --security-opt no-new-privileges \
  -v "$PSTATE:/var/lib/mockingbird" -v "$PLOG:/var/log/opencanary:ro" --network "container:$PHOLDER" \
  -e MOCKINGBIRD_BIRDCAGE_URL=https://birdcage.example.test:8444 -e 'MOCKINGBIRD_CA_PIN=sha256/AbCdEf0123+/=' \
  -e MOCKINGBIRD_DEPLOY_TOKEN=fake-token_A.b-1 -e MOCKINGBIRD_POISONER_NAMES=e2e-oldfs-01,e2e-oldfs-02 \
  -e MOCKINGBIRD_POISONER_PROFILE=office-lan "$MB_IMG"
accept "poisoner-stack.sh mockingbird without the pacing lines" "$T/want" mockingbird "$(poisoner_mockingbird 0)" "$PCANARY" "$PHOLDER" "$MB_IMG" "${PMBM[@]}"

POCM=("-v $PLOG:/var/log/opencanary"
      "--mount type=volume,source=$PREFIX-work,target=/etc/opencanaryd/opencanary.conf,volume-subpath=opencanary-$POC.conf,readonly")
words run -d --name "$POC" --restart unless-stopped --init --network "container:$PHOLDER" \
  --sysctl net.ipv4.ip_unprivileged_port_start=0 --read-only --cap-drop ALL --security-opt no-new-privileges \
  --pids-limit 32 --memory 128m --tmpfs /var/tmp:size=8m -v "$PLOG:/var/log/opencanary" \
  --mount "type=volume,source=$PREFIX-work,target=/etc/opencanaryd/opencanary.conf,volume-subpath=opencanary-$POC.conf,readonly" \
  "$OC_IMG"
accept "poisoner-stack.sh opencanary" "$T/want" opencanary "$(poisoner_opencanary)" "$POC" "$PHOLDER" "$OC_IMG" "${POCM[@]}"

DOCKER_RC=125 pr mockingbird "$MB" "$CANARY" "$HOLDER" "$MB_IMG" "${MBM[@]}"; rc=$?
check "$rc" "125" "printed_run returns docker's own exit status"

# ---------------------------------------------------------------- S39
echo "== S39: refusals start nothing and print no value =="
refuse() { # refuse <label> <flag named in the message, or empty> <printed_run args...>
  local label="$1" flag="$2" why="" rc
  shift 2
  pr "$@"; rc=$?
  [ "$rc" -ne 0 ] || why="exit 0"
  [ "$rc" -ne 127 ] || why="printed_run is not defined"
  [ ! -e "$T/called" ] || why="$why; docker was called"
  [ "$(grep -c '' "$T/pr.err")" = 1 ] || why="$why; $(grep -c '' "$T/pr.err") message lines (want 1): $(head -c 120 "$T/pr.err" | tr '\n' '|')"
  ! grep -qF -- "$MARK" "$T/pr.err" "$T/pr.out" || why="$why; the message holds the value"
  [ -z "$flag" ] || grep -qF -- "$flag" "$T/pr.err" || why="$why; the message does not name $flag"
  check "${why:-refused}" "refused" "$label"
}
mb() { refuse "$1" "$2" mockingbird "$3" "$CANARY" "$HOLDER" "$MB_IMG" "${MBM[@]}"; }
oc() { refuse "$1" "$2" opencanary "$3" "$OC_NAME" "$HOLDER" "$OC_IMG" "${OCM[@]}"; }
TOKEN=fake-token_A.b-1

# a character outside the set, in a value
for c in ';' '|' '&' '>' '<' "'" '"' '`' '$' '*' '?' '(' ')' '{' '}' '[' ']' '~' '!' '#' '%' '^' '\' 'é' $'\t' $'\r' $'\n'; do
  mb "character $(printf '%q' "$c") after a value" "" "${MB/$TOKEN/$MARK$c}"
done
mb "command substitution in a value" "" "${MB/$TOKEN/$MARK\$(id)}"
mb "a second command after the image" "" "$MB ; id $MARK"
mb "a second command on a new line" "" "$MB"$'\n'"docker run --privileged $MARK"
mb "a second command, joined with &&" "" "$MB && id $MARK"

# a flag not in the table
for extra in "--privileged" "--pid host" "--pid=host" "--ipc host" "--userns host" "--uts host" "--entrypoint $MARK" \
  "--user $MARK" "--volumes-from $MARK" "--device /dev/$MARK" "--add-host $MARK:192.0.2.1" "--env-file $MARK" \
  "-p $MARK" "--publish 80:80" "--workdir $MARK" "--label $MARK" "--cap-add=SYS_ADMIN" "--security-opt=$MARK" \
  "--mount=$MARK" "-v=$MARK" "-it" "--rm"; do
  set -- $extra
  mb "flag not in the table: $1" "${1%%=*}" "${MB/--cap-add NET_RAW/--cap-add NET_RAW $extra}"
done

# a table flag with another value
mb "--restart with another value"       "--restart"      "${MB/unless-stopped/$MARK}"
mb "--restart always"                   "--restart"      "${MB/unless-stopped/always}"
mb "--name with another value"          "--name"         "${MB/--name $CANARY/--name $MARK}"
mb "--network with another holder"      "--network"      "${MB/container:$HOLDER/container:$MARK}"
mb "--network host"                     "--network"      "${MB/container:$HOLDER/host}"
mb "--cap-add with another capability"  "--cap-add"      "${MB/NET_RAW/$MARK}"
mb "--cap-add SYS_ADMIN"                "--cap-add"      "${MB/NET_RAW/SYS_ADMIN}"
mb "--security-opt with another value" "--security-opt"  "${MB/no-new-privileges/$MARK}"
mb "--security-opt seccomp=unconfined" "--security-opt"  "${MB/no-new-privileges/seccomp=unconfined}"
mb "-e with a name not on the list"     "-e"             "${MB/MOCKINGBIRD_CA_PIN=/LD_PRELOAD=$MARK}"
mb "-e with a name and no ="            "-e"             "${MB/MOCKINGBIRD_CA_PIN=sha256\/AbCdEf0123+\/=/MOCKINGBIRD_CA_PIN}"
mb "-e with a listed name and no = (copies the job's own variable)" "-e" "${MB/MOCKINGBIRD_DEPLOY_TOKEN=$TOKEN/MOCKINGBIRD_DEPLOY_TOKEN}"
mb "-e with an empty name"              "-e"             "${MB/MOCKINGBIRD_CA_PIN=/=$MARK}"
oc "--pids-limit not digits"            "--pids-limit"   "${OC/--pids-limit 32/--pids-limit $MARK}"
oc "--pids-limit with five digits"      "--pids-limit"   "${OC/--pids-limit 32/--pids-limit 12345}"
oc "--memory in gigabytes"              "--memory"       "${OC/--memory 128m/--memory 128g}"
oc "--memory with no unit"              "--memory"       "${OC/--memory 128m/--memory 128}"
oc "--cap-drop with another value"      "--cap-drop"     "${OC/--cap-drop ALL/--cap-drop $MARK}"
oc "--cap-drop NET_RAW"                 "--cap-drop"     "${OC/--cap-drop ALL/--cap-drop NET_RAW}"
oc "--sysctl with another value"        "--sysctl"       "${OC/ip_unprivileged_port_start=0/ip_unprivileged_port_start=$MARK}"
oc "--sysctl for another key"           "--sysctl"       "${OC/net.ipv4.ip_unprivileged_port_start=0/kernel.core_pattern=$MARK}"
oc "--tmpfs with another size"          "--tmpfs"        "${OC/size=8m/size=$MARK}"
oc "--tmpfs with a trailing suffix"     "--tmpfs"        "${OC/size=8m/size=8mb}"
oc "--tmpfs with a trailing option"     "--tmpfs"        "${OC/size=8m/size=8m,$MARK}"
mb "-e with another MOCKINGBIRD_ name"  "-e"             "${MB/MOCKINGBIRD_CA_PIN=/MOCKINGBIRD_OTHER=}"
mb "-e with a name prefixed"            "-e"             "${MB/MOCKINGBIRD_CA_PIN=/XMOCKINGBIRD_CA_PIN=}"
mb "-e with a name suffixed"            "-e"             "${MB/MOCKINGBIRD_CA_PIN=/MOCKINGBIRD_CA_PINX=}"
oc "--tmpfs on another path"           "--tmpfs"        "${OC/\/var\/tmp:size=8m//:size=8m}"
oc "--security-opt with another value"  "--security-opt" "${OC/no-new-privileges/$MARK}"

# a table flag given twice, the second time with another value
mb "--restart twice, the second different" "--restart"   "${MB/--restart unless-stopped/--restart unless-stopped --restart $MARK}"
mb "--name twice, the second different"    "--name"      "${MB/--name $CANARY/--name $CANARY --name $MARK}"
mb "--network twice, the second host"      "--network"   "${MB/--network container:$HOLDER/--network container:$HOLDER --network host}"
oc "--memory twice, the second different"  "--memory"    "${OC/--memory 128m/--memory 128m --memory $MARK}"

# a flag given as another flag's value
mb "a flag as the value of --restart"     "--restart"      "${MB/unless-stopped/--privileged}"
mb "a table flag as the value of --restart" "--restart"    "${MB/unless-stopped/--cap-add}"
mb "a flag as the value of --name"        "--name"         "${MB/--name $CANARY/--name -d}"
mb "a flag as the value of -e"            "-e"             "${MB/MOCKINGBIRD_CA_PIN=sha256\/AbCdEf0123+\/=/--privileged}"
mb "a flag as the value of --security-opt" "--security-opt" "${MB/no-new-privileges/--$MARK}"
oc "a flag as the value of --cap-drop"    "--cap-drop"     "${OC/--cap-drop ALL/--cap-drop -d}"
oc "a flag as the value of --memory"      "--memory"       "${OC/--memory 128m/--memory --read-only}"
mb "a flag as the value of -v"            "-v"             "${MB/-v $STATE_VOL:\/var\/lib\/mockingbird/-v --privileged}"
mb "a flag whose value is the image"      "--memory"       "${MB% $MB_IMG} --memory $MB_IMG"

# a flag of the other kind
mb "--init in a mockingbird block"        "--init"         "${MB/--cap-add NET_RAW/--init --cap-add NET_RAW}"
mb "--sysctl in a mockingbird block"      "--sysctl"       "${MB/--cap-add NET_RAW/--sysctl net.ipv4.ip_unprivileged_port_start=0 --cap-add NET_RAW}"
mb "--tmpfs in a mockingbird block"       "--tmpfs"        "${MB/--cap-add NET_RAW/--tmpfs \/var\/tmp:size=8m --cap-add NET_RAW}"
oc "--cap-add in an opencanary block"     "--cap-add"      "${OC/--read-only/--read-only --cap-add NET_RAW}"
oc "-e in an opencanary block"            "-e"             "${OC/--read-only/--read-only -e MOCKINGBIRD_CA_PIN=x}"

# a mount the caller did not hand in
mb "-v of another volume"                 "-v"             "${MB/-v $STATE_VOL:/-v $MARK:}"
mb "-v of the host root"                  "-v"             "${MB/--cap-add NET_RAW/--cap-add NET_RAW -v \/:\/host}"
mb "-v of the docker socket"              "-v"             "${MB/-v $STATE_VOL:\/var\/lib\/mockingbird/-v \/var\/run\/docker.sock:\/var\/run\/docker.sock}"
mb "--mount of a host path"               "--mount"        "${MB/--cap-add NET_RAW/--cap-add NET_RAW --mount type=bind,source=\/,target=\/h}"
mb "a handed-in path under --mount"       "--mount"        "${MB/-v $STATE_VOL:\/var\/lib\/mockingbird/--mount $STATE_VOL:\/var\/lib\/mockingbird}"
mb "a handed-in mount with a changed mode" "-v"            "${MB/\/var\/log\/opencanary:ro/\/var\/log\/opencanary}"
mb "a handed-in mount with a suffix"      "-v"             "${MB/\/var\/lib\/mockingbird/\/var\/lib\/mockingbird:$MARK}"
oc "--mount of the conf with the read-only flag gone" "--mount" "${OC/,readonly/}"
refuse "an empty mount list"              "-v"  mockingbird "$MB" "$CANARY" "$HOLDER" "$MB_IMG"
refuse "an empty mount list, opencanary"  "-v"  opencanary "$OC" "$OC_NAME" "$HOLDER" "$OC_IMG"

# the last word, and what starts the command
mb "the last word is another image"       "" "${MB%$MB_IMG}$MARK:1"
mb "the image is missing"                 "" "${MB%$MB_IMG}"
mb "the image is followed by a word"      "" "$MB $MARK"
mb "the image is given twice"             "" "$MB $MB_IMG"
mb "another image, then the right one"    "" "${MB%$MB_IMG}$MARK:1 $MB_IMG"
mb "docker exec, not docker run"          "" "${MB/docker run/docker exec}"
mb "docker ps, not docker run"            "" "${MB/docker run/docker ps}"
mb "a program before docker"              "" "sudo $MB"
mb "a docker option before run"           "" "${MB/docker run/docker -H $MARK run}"
mb "nothing"                              "" ""

# ---------------------------------------------------------------- S40 and S41: the stacks, with a stub docker
# One stub for both stacks: image, network and volume calls succeed; a helper
# run whose command touches /work is run for real against $T/work; exec of the
# enrol command prints the printers' own output with the image names the
# caller passed; exec of --status prints a provisioned line with $STUB_ID.
cat > "$T/smart/docker" <<'STUB'
#!/bin/bash
printf 'docker %s\n' "$*" >> "$STUB_LOG"
case "$1" in
  logs) printf 'with setup code ABC-1\nlistening on udp\nListening for events...\npoisoner detection active\n'; exit 0 ;;
  inspect)
    case "$*" in *IPAddress*) echo 192.0.2.7 ;; *) echo fixture-image:1 ;; esac
    exit 0 ;;
  network) [ "$2" = inspect ] && echo true; exit 0 ;;
  exec)
    case "$*" in
      *--status*) printf 'name=e2e-canary state=provisioned canary=%s\nname=e2e-poisoner state=provisioned canary=%s\n' "$STUB_ID" "$STUB_ID"; exit 0 ;;
      *"canary enrol --address"*)
        mbi=""; oci=""
        for a in "$@"; do
          case "$a" in MOCKINGBIRD_IMAGE=*) mbi="${a#*=}" ;; OPENCANARY_IMAGE=*) oci="${a#*=}" ;; esac
        done
        mbf=mockingbird.txt
        case "$*" in *--bait-names*) mbf=mockingbird-poisoner.txt ;; esac
        cat "$STUB_FX/holder.txt" "$STUB_FX/$mbf" "$STUB_FX/opencanary.txt" \
          | sed -e "s|fixture-mockingbird:1|$mbi|" -e "s|fixture-opencanary:1|$oci|" ${STUB_SED:+-e "$STUB_SED"}
        exit 0 ;;
    esac
    exit 0 ;;
  run)
    script=""; prev=""
    for a in "$@"; do
      if [ "$prev" = -c ]; then script="$a"; fi
      prev="$a"
    done
    case "$script" in
      *'api/auth/session'*) echo '"setupRequired"'; exit 0 ;;
      *enrol-output*|*'cat > /work/'*|*opencanary-*) sh -c "${script//\/work\//$STUB_W/}"; exit $? ;;
    esac
    case " $* " in *" --interactive "*|*" sh -s "*) cat > /dev/null ;; esac
    exit 0 ;;
esac
exit 0
STUB
chmod +x "$T/smart/docker"

# What the poisoner stack calls as E2E_STACK: helper and write-work against $T/work.
cat > "$T/smart/fakestack" <<'STUB'
#!/bin/bash
case "$1" in
  helper) shift; sh -c "${*//\/work\//$STUB_W/}" ;;
  write-work) cat > "$STUB_W/$2" ;;
  *) exit 0 ;;
esac
STUB
chmod +x "$T/smart/fakestack"

STUB_ENV=(PATH="$T/smart:/usr/bin:/bin" HOME="$T" STUB_LOG="$T/stub.log" STUB_FX="$FX" STUB_W="$T/work")
stack_up() { # stack_up <id>: stack.sh up; stdout in $T/s.out, stderr in $T/s.err
  : > "$T/stub.log"
  env -i "${STUB_ENV[@]}" STUB_ID="$1" E2E_PREFIX=birdcage-e2e-s40 bash "$HERE/stack.sh" up >"$T/s.out" 2>"$T/s.err"
}
poisoner_up() { # poisoner_up <id>
  : > "$T/stub.log"
  env -i "${STUB_ENV[@]}" STUB_ID="$1" E2E_PREFIX=birdcage-e2e-s40 E2E_POISONER_MODE=synthetic \
    E2E_STACK="$T/smart/fakestack" E2E_NET=n E2E_BIRDCAGE=bc E2E_CANARY=cn E2E_HOLDER=hd E2E_OPENCANARY_IMAGE_REF=oc-img \
    bash "$HERE/poisoner-stack.sh" up >"$T/p.out" 2>"$T/p.err"
}

echo "== S40: the canary id is checked =="
id64="$(printf 'a%.0s' $(seq 1 64))"
stack_up "ok-ID_09"; rc=$?
check "$rc" "0" "stack.sh up with a good id succeeds ($(tail -c 160 "$T/s.err" | tr '\n' ' '))"
check "$(grep -c '^export E2E_CANARY_ID=ok-ID_09$' "$T/s.out")" "1" "stack.sh up prints the good id"
stack_up "$id64"; check "$?" "0" "stack.sh up accepts a 64-character id"
poisoner_up "ok-ID_09"; rc=$?
check "$rc" "0" "poisoner-stack.sh up with a good id succeeds ($(tail -c 160 "$T/p.err" | tr '\n' ' '))"
check "$(grep -c '^export POISONER_CANARY_ID=ok-ID_09$' "$T/p.out")" "1" "poisoner-stack.sh up prints the good id"
poisoner_up "$id64"; check "$?" "0" "poisoner-stack.sh up accepts a 64-character id"

for bad in "a;b" 'a$HOME' 'a`b`' "a/b" "a.b" "a:b" "a=b" "a,b" "a+b" "a@b" "a'b" 'a"b' "a|b" "a>b" "a&b" "a*b" "a%b" "é" "${id64}a" ".."; do
  stack_up "$bad"; rc=$?
  check "$([ "$rc" -ne 0 ] && [ ! -s "$T/s.out" ] && echo refused || echo "rc=$rc stdout=$(head -c 80 "$T/s.out" | tr '\n' '|')")" "refused" "stack.sh up refuses the id [$bad] with nothing on stdout"
  poisoner_up "$bad"; rc=$?
  check "$([ "$rc" -ne 0 ] && [ ! -s "$T/p.out" ] && echo refused || echo "rc=$rc stdout=$(head -c 80 "$T/p.out" | tr '\n' '|')")" "refused" "poisoner-stack.sh up refuses the id [$bad] with nothing on stdout"
done

echo "== S41: run refuses an up output that is not five exports =="
# A copy of the repository's scripts/e2e with only up replaced by a function
# that prints $FAKE_UP_OUT, and the two journeys replaced by markers.
TREE="$T/tree"; mkdir -p "$TREE/scripts/e2e"
cp "$HERE/delivered-conf.sh" "$TREE/scripts/e2e/"
sed -e 's/^up() {$/up() { cat "$FAKE_UP_OUT"; }\nreal_up() {/' "$HERE/poisoner-stack.sh" > "$TREE/scripts/e2e/poisoner-stack.sh"
for j in poisoner agent-settings; do
  printf '#!/bin/sh\necho "%s ${POISONER_CANARY:-} ${POISONER_CANARY_ID:-} ${POISONER_HOLDER:-} ${POISONER_OPENCANARY:-} ${POISONER_FIXTURE:-}" >> "$JOURNEY_LOG"\n' "$j" > "$TREE/scripts/e2e/$j.sh"; chmod +x "$TREE/scripts/e2e/$j.sh"
done
INJ="$T/injected"
good_up() {
  printf '%s\n' 'export POISONER_CANARY=p-canary' 'export POISONER_CANARY_ID=ok-ID_09' 'export POISONER_HOLDER=p-holder' \
    'export POISONER_OPENCANARY=p-oc' 'export POISONER_FIXTURE=p-fixture'
}
run_up() { # run_up <file with the up output>: poisoner-stack.sh run on the copy
  rm -f "$INJ" "$T/journeys"
  env -i "${STUB_ENV[@]}" E2E_PREFIX=birdcage-e2e-s41 E2E_POISONER_MODE=synthetic FAKE_UP_OUT="$1" JOURNEY_LOG="$T/journeys" \
    bash "$TREE/scripts/e2e/poisoner-stack.sh" run >"$T/r.out" 2>"$T/r.err"
}
good_up > "$T/up.good"
run_up "$T/up.good"; rc=$?
check "$rc" "0" "run with five good exports succeeds ($(tail -c 120 "$T/r.err" | tr '\n' ' '))"
check "$(tr '\n' '|' < "$T/journeys" 2>/dev/null)" "poisoner p-canary ok-ID_09 p-holder p-oc p-fixture|agent-settings p-canary ok-ID_09 p-holder p-oc p-fixture|" "run with five good exports runs both journeys with those values in their environment"

refuse_up() { # refuse_up <label> <replacement for line N or an extra line> ...: builds the output from stdin
  local label="$1" why="" rc
  cat > "$T/up.bad"
  run_up "$T/up.bad"; rc=$?
  [ "$rc" -ne 0 ] || why="exit 0"
  [ ! -e "$T/journeys" ] || why="$why; a journey ran"
  [ ! -e "$INJ" ] || why="$why; the line was run"
  check "${why:-refused}" "refused" "run refuses: $label"
}
# refuse_up reads stdin; fed by process substitution, not a pipe, so its
# check runs in this shell and a failure reaches the exit code.
bad_line() { # bad_line <line>: the good output with the line added at the end
  refuse_up "an extra line [$1]" < <(good_up; printf '%s\n' "$1")
}
bad_first() { # bad_first <line>: the good output with line 1 replaced
  refuse_up "line 1 as [$1]" < <(printf '%s\n' "$1"; good_up | tail -n +2)
}
bad_line "touch $INJ"
bad_line 'export POISONER_X=1'
bad_line 'export LD_PRELOAD=/x'
bad_line 'export PATH=/x'
bad_line '# a comment'
bad_line "echo hi > $INJ"
bad_line 'POISONER_CANARY=a'
bad_first "export POISONER_CANARY=a;touch $INJ"
bad_first "export POISONER_CANARY=\$(touch $INJ)"
bad_first "export POISONER_CANARY=\`touch $INJ\`"
bad_first "export POISONER_CANARY=a>$INJ"
bad_first "export POISONER_CANARY=a b"
bad_first 'export POISONER_CANARY="a"'
bad_first "export POISONER_CANARY='a'"
bad_first 'export POISONER_CANARY='
bad_first 'export POISONER_CANARY=a/b'
bad_first 'export POISONER_CANARY=a,b'
bad_first 'export POISONER_CANARY=a=b'
bad_first 'export POISONER_CANARY=a\'
bad_first "export  POISONER_CANARY=a"
bad_first "export POISONER_CANARY=a;export PATH=/x"


echo "== S39 and S40 through run and through stack.sh up =="
# A copy of the tree with the real up, to run `run` end to end on the stub.
TREE2="$T/tree2"; mkdir -p "$TREE2/scripts/e2e/live-check"
cp "$HERE/delivered-conf.sh" "$HERE/poisoner-stack.sh" "$TREE2/scripts/e2e/"
cp "$HERE/live-check/attack.py" "$TREE2/scripts/e2e/live-check/"
for j in poisoner agent-settings; do cp "$TREE/scripts/e2e/$j.sh" "$TREE2/scripts/e2e/$j.sh"; done
poisoner_run() { # poisoner_run <id> [stub sed]: poisoner-stack.sh run, the real up
  : > "$T/stub.log"; rm -f "$T/journeys"
  env -i "${STUB_ENV[@]}" STUB_ID="$1" STUB_SED="${2:-}" E2E_PREFIX=birdcage-e2e-s40 E2E_POISONER_MODE=synthetic JOURNEY_LOG="$T/journeys" \
    E2E_STACK="$T/smart/fakestack" E2E_NET=n E2E_BIRDCAGE=bc E2E_CANARY=cn E2E_HOLDER=hd E2E_OPENCANARY_IMAGE_REF=oc-img \
    bash "$TREE2/scripts/e2e/poisoner-stack.sh" run >"$T/r.out" 2>"$T/r.err"
}
real_id=0123456789abcdef0123456789abcdef
poisoner_run "$real_id"; rc=$?
check "$rc" "0" "run with a 32-hex id and good commands reaches both journeys ($(tail -c 120 "$T/r.err" | tr '\n' ' '))"
check "$(wc -l < "$T/journeys" 2>/dev/null | tr -d ' ')" "2" "...and both journeys ran"
poisoner_run 'a.b'; rc=$?
check "$([ "$rc" -ne 0 ] && [ ! -e "$T/journeys" ] && echo refused || echo "rc=$rc journeys=$(cat "$T/journeys" 2>/dev/null | tr '\n' '|')")" "refused" "run with a refused id fails and never reaches poisoner.sh"

# A printed command with one more flag: nothing is started with it.
EVIL='/--name mockingbird /s|--restart unless-stopped|--restart unless-stopped --privileged|'
EVIL_OC='s|--memory 128m|--memory 128m --privileged|'
# The stacks hand printed_run their own image names, not the printed ones.
for sedx in 's|^  fixture-image:1$|  other-image:9|' 's|^  oc-img$|  other-image:9|'; do
  poisoner_run "$real_id" "$sedx"; rc=$?
  check "$([ "$rc" -ne 0 ] && [ ! -e "$T/journeys" ] && ! grep -q 'other-image:9' "$T/stub.log" && echo refused || echo "rc=$rc")" "refused" "run refuses a printed image that is not its own [$sedx]"
done
for sedx in 's|^  birdcage-e2e-s40-mockingbird-image$|  other-image:9|' 's|^  birdcage-e2e-s40-opencanary-image$|  other-image:9|'; do
  : > "$T/stub.log"
  env -i "${STUB_ENV[@]}" STUB_ID="$real_id" STUB_SED="$sedx" E2E_PREFIX=birdcage-e2e-s40 bash "$HERE/stack.sh" up >"$T/s.out" 2>"$T/s.err"; rc=$?
  check "$([ "$rc" -ne 0 ] && [ ! -s "$T/s.out" ] && ! grep -q 'other-image:9' "$T/stub.log" && echo refused || echo "rc=$rc")" "refused" "stack.sh up refuses a printed image that is not its own [$sedx]"
done
for sedx in "$EVIL" "$EVIL_OC"; do
  poisoner_run "$real_id" "$sedx"; rc=$?
  check "$([ "$rc" -ne 0 ] && [ ! -e "$T/journeys" ] && ! grep -q -- '--privileged' "$T/stub.log" && echo refused || echo "rc=$rc journeys=$([ -e "$T/journeys" ] && echo yes || echo no) started=$(grep -c -- '--privileged' "$T/stub.log")")" "refused" "run refuses a printed command edited by [$sedx]: fails, starts nothing with it, no journey"
  : > "$T/stub.log"
  env -i "${STUB_ENV[@]}" STUB_ID="$real_id" STUB_SED="$sedx" E2E_PREFIX=birdcage-e2e-s40 bash "$HERE/stack.sh" up >"$T/s.out" 2>"$T/s.err"; rc=$?
  check "$([ "$rc" -ne 0 ] && [ ! -s "$T/s.out" ] && ! grep -q -- '--privileged' "$T/stub.log" && echo refused || echo "rc=$rc stdout=$(head -c 60 "$T/s.out" | tr '\n' '|') started=$(grep -c -- '--privileged' "$T/stub.log")")" "refused" "stack.sh up refuses a printed command edited by [$sedx]: fails, starts nothing with it, nothing on stdout"
done

exit "$fail"
