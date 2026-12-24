#!/usr/bin/env bash
# poisoner-stack.sh -- the extra infrastructure scripts/e2e/poisoner.sh
# (issue #86 slice C) needs and no other journey does: one more
# Mockingbird canary with the poisoner road paced to burst every few
# seconds, and a container running the real Responder next to it on the
# same network.
#
# Why a canary of its own rather than the base one `stack.sh up` starts:
# the pacing this journey needs is not the pacing a canary ships with. A
# shipped canary bursts at most twice an hour and waits up to three
# minutes for its first burst, which is correct on a real segment and
# useless in a journey. This canary is enrolled with a floor and ceiling
# of a few seconds, which also bounds the start-up delay
# (internal/agent/poisoner's Schedule.StartupDelay: a canary told to
# burst every N must not wait longer than N for its first), so the bait
# goes out within seconds of the container coming up.
#
# It is also enrolled through `birdcage canary enrol --bait-names`, so
# the journey exercises the operator's own path for setting them rather
# than a hand-placed environment variable.
#
# Why the real Responder rather than a hand-made reply: issue #86's
# "Done when" asks for it, and it has already earned its place -- running
# it against the real encoders found two faults no unit test had (an mDNS
# parser that dropped every real answer, because RFC 6762 forbids a
# question section in a response, and a missing MAC on the first hit).
#
# The fixture image is not built here or anywhere in this repository:
# attack tooling is built, scanned and kept current in the private
# fixtures project and pulled by digest (docs/testing.md,
# "Attack-tool fixtures"). E2E_POISONER_FIXTURE_IMAGE names that image; the
# CI job sets it, and a developer sets it after logging in to the fixtures
# registry.
#
# E2E_POISONER_MODE picks what answers the canary (#187, owner decision 103a):
#   live       (the default) the pinned fixture image above; no job in this
#              repository runs it, only the owner's private project does;
#   synthetic  the helper image's `attack.py answer` (scripts/e2e/live-check/,
#              as live-check.sh runs it): it answers the bait names with its
#              own address and serves nothing. It pulls no fixture and needs
#              no fixture image or deploy token; e2e:poisoner-synthetic runs
#              it in every pipeline. poisoner.sh is the same in both modes.
# Any other value is refused (exit 2) before docker is touched.
#
#   eval "$(scripts/e2e/stack.sh up)"
#   scripts/e2e/poisoner-stack.sh run     # up, poisoner.sh, agent-settings.sh, down
#   scripts/e2e/stack.sh down
#
# `up` and `down` alone are for debugging; `run` removes the container and
# the network when it ends, however it ends.
set -eu

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
. "$REPO_ROOT/scripts/e2e/delivered-conf.sh"

# apply_pin_file <conf-file> <holder-ip> [pin-file] edits the image's own
# Responder.conf, copied out of the created container, with the [config] keys
# of scripts/testdata/responder-pin.txt and nothing else (#187). Needs no
# docker and none of the E2E_* variables. Every pinned key must already exist
# as an active line in the section the pin names; it is replaced in place,
# never appended, and a missing key stops the edit with the file untouched.
# Values are written verbatim by bash (no sed or awk substitution, so & | \
# and / are safe), then every pinned key is read back and must hold its
# pinned value. @HOLDER_IP@ in a value becomes the holder's Docker-assigned
# address on the sealed network. Changing the pin is a scope change that needs
# the owner's approval (docs/testing.md, "Attack-tool fixtures").
apply_pin_file() {
  local conf="${1:-}" ip="${2:-}" pin="${3:-$REPO_ROOT/scripts/testdata/responder-pin.txt}"
  [ -n "$conf" ] && [ -n "$ip" ] || { echo "poisoner-stack: apply-pin needs <conf-file> <holder-ip>" >&2; return 2; }
  [ -s "$conf" ] || { echo "poisoner-stack: $conf is missing or empty" >&2; return 1; }
  [ -r "$pin" ] || { echo "poisoner-stack: cannot read the pin file $pin" >&2; return 1; }
  local -a psec=() pkey=() pval=() seen=()
  local SERVERS_OFF="SQL QUIC RDP Kerberos FTP POP SMTP IMAP HTTPS DNS LDAP DCERPC WINRM SNMP MQTT MYSQL DHCPv6"
  local SERVERS_ON="SMB HTTP"
  local KEEP_SWITCHES="MDNS LLMNR NBTNS AutoIgnoreAfterSuccess CaptureMultipleCredentials CaptureMultipleHashFromSameHost"
  local hit want out line sec="" inpin=0 k v n i t
  while IFS= read -r line || [ -n "$line" ]; do
    line="${line%$'\r'}"
    t="${line#"${line%%[![:space:]]*}"}"; t="${t%"${t##*[![:space:]]}"}"
    if [ "$inpin" = 0 ]; then [ "$t" = "[config]" ] && inpin=1; continue; fi
    case "$t" in ""|"#"*|";"*) continue ;; esac
    if [[ "$t" == \[*\] ]]; then sec="${t#[}"; sec="${sec%]}"; continue; fi
    [[ "$t" == *=* ]] || { echo "poisoner-stack: bad pin line: $t" >&2; return 1; }
    [ -n "$sec" ] || { echo "poisoner-stack: a pinned key outside any section: $t" >&2; return 1; }
    k="${t%%=*}"; v="${t#*=}"
    k="${k%"${k##*[![:space:]]}"}"; v="${v#"${v%%[![:space:]]*}"}"
    # not ${v//x/$ip}: bash 5.2 reads an & in the replacement as the match
    out=""
    while [[ "$v" == *@HOLDER_IP@* ]]; do out="$out${v%%@HOLDER_IP@*}$ip"; v="${v#*@HOLDER_IP@}"; done
    v="$out$v"
    psec+=("$sec"); pkey+=("$k"); pval+=("$v"); seen+=(0)
  done <"$pin"
  [ "${#pkey[@]}" -gt 0 ] || { echo "poisoner-stack: the pin has no [config] keys" >&2; return 1; }

  # one pass: replace each active pinned line in its own section
  local tmp; tmp="$(mktemp "$conf.XXXXXX")" || return 1
  sec=""
  while IFS= read -r line || [ -n "$line" ]; do
    t="${line#"${line%%[![:space:]]*}"}"; t="${t%"${t##*[![:space:]]}"}"
    if [[ "$t" == \[*\] ]]; then sec="${t#[}"; sec="${sec%]}"
    else
      case "$t" in ""|"#"*|";"*) ;; *=*)
        k="${t%%=*}"; k="${k%"${k##*[![:space:]]}"}"
        hit=0
        for ((i = 0; i < ${#pkey[@]}; i++)); do
          if [ "$sec" = "${psec[i]}" ] && [ "$k" = "${pkey[i]}" ]; then
            line="$k = ${pval[i]}"; [ -n "${pval[i]}" ] || line="$k ="
            seen[i]=$((seen[i] + 1)); hit=1
          fi
        done
        # Only SMB and HTTP run (#187): every other server switch in
        # [Responder Core] ends Off, and an on/off key this list does not
        # know (a server a newer Responder added) stops the stack until the
        # list, and so the scope, is approved again.
        if [ "$hit" = 0 ] && [ "$sec" = "Responder Core" ]; then
          v="${t#*=}"; v="${v#"${v%%[![:space:]]*}"}"; v="${v%"${v##*[![:space:]]}"}"
          want=""
          case " $SERVERS_OFF " in *" $k "*) want=Off ;; esac
          case " $SERVERS_ON " in *" $k "*) want=On ;; esac
          if [ -n "$want" ]; then
            line="$k = $want"; psec+=("$sec"); pkey+=("$k"); pval+=("$want"); seen+=(1)
          else
            case " $KEEP_SWITCHES " in *" $k "*) ;; *)
              case "$v" in [Oo][Nn]|[Oo][Ff][Ff])
                echo "poisoner-stack: unknown on/off key '$k' in [Responder Core] of $conf; a new switch needs the scope approved again; nothing was changed" >&2
                rm -f "$tmp"; return 1 ;;
              esac ;;
            esac
          fi
        fi ;;
      esac
    fi
    printf '%s\n' "$line" >>"$tmp"
  done <"$conf"
  for ((i = 0; i < ${#pkey[@]}; i++)); do
    if [ "${seen[i]}" -eq 0 ]; then
      echo "poisoner-stack: pinned key '${pkey[i]}' is not an active line in [${psec[i]}] of $conf; nothing was changed" >&2
      rm -f "$tmp"; return 1
    fi
  done

  # read every pinned key back from the edited copy before it replaces the file
  sec=""
  local -a got=()
  for ((i = 0; i < ${#pkey[@]}; i++)); do got+=(0); done
  while IFS= read -r line || [ -n "$line" ]; do
    t="${line#"${line%%[![:space:]]*}"}"; t="${t%"${t##*[![:space:]]}"}"
    if [[ "$t" == \[*\] ]]; then sec="${t#[}"; sec="${sec%]}"; continue; fi
    case "$t" in ""|"#"*|";"*) continue ;; *=*) ;; *) continue ;; esac
    k="${t%%=*}"; k="${k%"${k##*[![:space:]]}"}"; v="${t#*=}"; v="${v#"${v%%[![:space:]]*}"}"
    for ((i = 0; i < ${#pkey[@]}; i++)); do
      if [ "$sec" = "${psec[i]}" ] && [ "$k" = "${pkey[i]}" ]; then
        if [ "$v" != "${pval[i]}" ]; then
          echo "poisoner-stack: read-back of '$k' in [$sec] differs from the pin; nothing was changed" >&2
          rm -f "$tmp"; return 1
        fi
        got[i]=1
      fi
    done
  done <"$tmp"
  for ((i = 0; i < ${#pkey[@]}; i++)); do
    [ "${got[i]}" = 1 ] || { echo "poisoner-stack: read-back lost '${pkey[i]}'; nothing was changed" >&2; rm -f "$tmp"; return 1; }
  done
  cat "$tmp" >"$conf" && rm -f "$tmp"
}

# The fixture's digest lives only in the pin's [image] section (a hashed
# file), never in a CI variable, so nothing outside the fingerprint can move
# it. pin_digest <pin-file> prints it, or fails unless there is exactly one.
PIN_DEFAULT="$REPO_ROOT/scripts/testdata/responder-pin.txt"
pin_digest() {
  local pin="${1:-$PIN_DEFAULT}" line sec="" found="" n=0
  [ -r "$pin" ] || { echo "poisoner-stack: cannot read the pin $pin, so there is no pinned digest" >&2; return 1; }
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      "["*"]") sec="${line//[[:space:]]/}"; continue ;;
    esac
    if [ "$sec" = "[image]" ]; then
      case "$line" in
        digest*=*) n=$((n + 1)); found="${line#*=}"; found="${found#"${found%%[![:space:]]*}"}"; found="${found%"${found##*[![:space:]]}"}" ;;
      esac
    fi
  done <"$pin"
  [ "$n" = 1 ] || { echo "poisoner-stack: the pin $pin must hold exactly one digest line in [image], found $n" >&2; return 1; }
  [[ "$found" =~ ^sha256:[0-9a-f]{64}$ ]] \
    || { echo "poisoner-stack: the pinned digest '$found' is not sha256:<64 hex>" >&2; return 1; }
  printf '%s\n' "$found"
}

# verify_digest <image-ref> [pin-file]: read-only. Passes only if one of the
# image's RepoDigests ends with @<the pinned digest>.
verify_digest() {
  local ref="$1" pin="${2:-$PIN_DEFAULT}" want have line
  want="$(pin_digest "$pin")" || return 1
  have="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$ref" 2>/dev/null)" \
    || { echo "poisoner-stack: could not inspect $ref; pinned digest is $want" >&2; return 1; }
  while IFS= read -r line; do
    case "$line" in *"@$want") return 0 ;; esac
  done <<<"$have"
  echo "poisoner-stack: digest mismatch for $ref: pinned $want, image has: ${have:-none}" >&2
  return 1
}

# apply-pin, verify-digest and pinned-ref need no stack and no E2E_*
# variables, so they are handled first.
case "${1:-}" in
  apply-pin) shift; apply_pin_file "$@"; exit $? ;;
  verify-digest) shift; [ $# -ge 1 ] || { echo "usage: poisoner-stack.sh verify-digest <image-ref> [pin-file]" >&2; exit 2; }
    verify_digest "$@"; exit $? ;;
  # pinned-ref <registry>: the pull reference, taken from the pin.
  pinned-ref) shift; [ $# -ge 1 ] || { echo "usage: poisoner-stack.sh pinned-ref <registry>" >&2; exit 2; }
    d="$(pin_digest "${2:-}")" || exit 1; printf '%s/ai/birdcage-fixtures/poisoner-fixture@%s\n' "$1" "$d"; exit 0 ;;
esac

MODE="${E2E_POISONER_MODE:-live}"
case "$MODE" in
  live|synthetic) ;;
  *) echo "poisoner-stack: unknown E2E_POISONER_MODE '$MODE' (live or synthetic)" >&2; exit 2 ;;
esac

STATE_VOL="${E2E_PREFIX}-poisoner-state"
LOG_VOL="${E2E_PREFIX}-poisoner-log"
CANARY="${E2E_PREFIX}-poisoner-canary"
CANARY_NAME="${E2E_POISONER_NAME:-e2e-poisoner}"
CANARY_LANE="${E2E_POISONER_LANE:-e2e-poisoner}"
# The address holder and OpenCanary's own container this canary joins
# (#132), same shape as stack.sh's own HOLDER/OPENCANARY.
HOLDER="${E2E_PREFIX}-poisoner-holder"
OPENCANARY="${E2E_PREFIX}-poisoner-opencanary"
# Filled in by `up`, read off the already-running base holder
# (E2E_HOLDER) the same way MOCKINGBIRD_IMAGE below is read off the base
# canary.
HOLDER_IMAGE=""
# Filled in by enrol, read off the base canary (E2E_CANARY).
MOCKINGBIRD_IMAGE=""
FIXTURE="${E2E_PREFIX}-poisoner-fixture"
# The fixture's own sealed network (#187, owner 96a): created --internal, so
# nothing on it has a route out, and verified so before anything attack-shaped
# starts. It is never E2E_NET, which may be routable.
NET="${E2E_PREFIX}-poisoner-net"
# Never built here and never removed by `down`: the pulled image is
# left for the next run, the same as the two images stack.sh pulls. The
# container and its network are removed on exit (#187 item 5).
FIXTURE_IMAGE="${E2E_POISONER_FIXTURE_IMAGE:-}"
# Synthetic mode's answerer image: stack.sh's helper image (named
# $E2E_PREFIX-helper there) plus python3 and attack.py, built locally and
# removed by `down`. The container is still $FIXTURE, so poisoner.sh,
# agent-settings.sh and `down` need no mode of their own.
ANSWER_IMAGE="${E2E_PREFIX}-poisoner-answerer"

# The bait names this journey enrols the canary with. Two names in a
# plausible style plus the wpad the detector always adds itself. They are
# here, in a CI script, rather than shipped anywhere a real deployment
# reads: a real operator's names must never be greppable (issue #86
# decision 31), and these are a fixture, not a default.
BAIT_NAMES="${E2E_POISONER_BAIT_NAMES:-e2e-oldfs-01,e2e-oldfs-02}"

# Pacing tight enough for a journey. FLOOR is the longest gap between
# bursts and so also the bound on the start-up delay; CEILING is the
# shortest. HOURS is every hour of every day, because a journey must not
# depend on what time the runner thinks it is.
POISONER_FLOOR="${E2E_POISONER_FLOOR:-5s}"
POISONER_CEILING="${E2E_POISONER_CEILING:-2s}"
POISONER_HOURS='00:00-24:00/Mon,Tue,Wed,Thu,Fri,Sat,Sun'

log() { echo "poisoner-stack: $*" >&2; }
die() { echo "poisoner-stack: $*" >&2; exit 1; }

helper() { "$E2E_STACK" helper "$@"; }

# enrol mints a session and stores its printed `docker run` command in
# the work volume -- the same shape portscan-stack.sh's own enrol uses,
# including reading MOCKINGBIRD_IMAGE off the already-running base canary
# so this always starts the image stack.sh built, plus #86's
# --bait-names flag. OPENCANARY_IMAGE is E2E_OPENCANARY_IMAGE_REF,
# stack.sh's own `up` export of the exact tag it built or was handed
# (#132).
enrol() { # enrol <name> <lane> <work-file>
  local name="$1" lane="$2" work_file="$3" output
  MOCKINGBIRD_IMAGE="$(docker inspect --format '{{.Config.Image}}' "$E2E_CANARY")" \
    || die "could not read the image $E2E_CANARY is running"

  output="$(docker exec --env "MOCKINGBIRD_IMAGE=$MOCKINGBIRD_IMAGE" --env "OPENCANARY_IMAGE=$E2E_OPENCANARY_IMAGE_REF" "$E2E_BIRDCAGE" \
    /birdcage canary enrol --address 192.0.2.20 --name "$name" --lane "$lane" --bait-names "$BAIT_NAMES")" \
    || die "birdcage canary enrol ($name) failed"

  # The flag has to have reached the printed command, or this journey
  # would silently test the derived-names path instead of the operator's.
  case "$output" in
    *MOCKINGBIRD_POISONER_NAMES=*) ;;
    *) die "birdcage canary enrol --bait-names printed no MOCKINGBIRD_POISONER_NAMES line" ;;
  esac

  printf '%s\n' "$output" | "$E2E_STACK" write-work "$work_file" \
    || die "could not store the enrolment output for $name"
}

# start_holder brings up this canary's own address holder (#126, #132),
# the same shape stack.sh's own start_holder uses. --network-alias names
# the canary itself: since #132 the canary joins this holder's namespace
# rather than owning one, so it gets no Docker embedded-DNS entry of its
# own (stack.sh's own comment on this has the reproduction).
start_holder() {
  docker run --detach --name "$HOLDER" \
    --network "$NET" \
    --network-alias "$CANARY" \
    --read-only \
    --cap-drop ALL \
    --security-opt no-new-privileges \
    --pids-limit 16 \
    --memory 32m \
    "$HOLDER_IMAGE" >/dev/null || die "starting $HOLDER failed"
}

# run takes the printed `docker run` command and edits it: stack.sh's own
# substitutions (name, both volumes, joining this canary's own holder
# rather than the literal name `holder`) plus this journey's pacing,
# inserted after the `--cap-add NET_RAW` flag the printed command always
# carries, so nothing else about it -- the CA pin, the deploy token, the
# bait names the enrol flag put there, the image -- is touched. No
# --sysctl on this container's own line any more (#132): that moved to
# OpenCanary's own command, run_opencanary below runs unedited on that
# front, so the pacing anchors on --cap-add NET_RAW instead, which stays
# on every canary's line regardless. Only the canary's own `docker run`
# block is taken, matched by its `--name mockingbird` line rather than
# any `docker run`: enrolment prints the address holder's block first,
# then the canary's, then OpenCanary's, then optionally the SMB lure's,
# and matching the first `docker run` line unconditionally would capture
# the holder's block instead. And, as stack.sh does, the lure's audit
# mount and its variable are deleted: this stack deploys no lure, and
# left in, the audit mount creates an unprefixed `smb-audit` volume that
# no `down` removes.
run_canary() { # run_canary <work-file> <container> <holder> <state-vol> <log-vol>
  local work_file="$1" container="$2" holder="$3" state_vol="$4" log_vol="$5"
  local command pacing
  command="$(helper "sed -n '/^docker run -d --name mockingbird /,/[^\\\\]\$/{p;/[^\\\\]\$/q;}' /work/$work_file")" \
    || die "could not read the printed docker run command for $container"

  pacing="--cap-add NET_RAW \\\\\\n  -e MOCKINGBIRD_POISONER_FLOOR=$POISONER_FLOOR \\\\\\n  -e MOCKINGBIRD_POISONER_CEILING=$POISONER_CEILING \\\\\\n  -e MOCKINGBIRD_POISONER_HOURS=$POISONER_HOURS \\\\"

  command="$(printf '%s\n' "$command" | sed \
    -e "s|--name mockingbird |--name $container |" \
    -e "s|-v mockingbird-state:|-v $state_vol:|" \
    -e "s|-v mockingbird-log:|-v $log_vol:|" \
    -e "s|--network container:holder|--network container:$holder|" \
    -e '/-v smb-audit:/d' \
    -e '/MOCKINGBIRD_SMB_AUDIT_PATH/d' \
    -e "s|--cap-add NET_RAW \\\\|$pacing|")"

  local want
  for want in "MOCKINGBIRD_POISONER_FLOOR=$POISONER_FLOOR" \
              "MOCKINGBIRD_POISONER_CEILING=$POISONER_CEILING" \
              "MOCKINGBIRD_POISONER_NAMES=" \
              "container:$holder"; do
    case "$command" in
      *"$want"*) ;;
      *) die "the docker run command for $container is missing $want after editing" ;;
    esac
  done

  # Second use of the mockingbird build tag in this job -- stack.sh's
  # own enrol_canary already used it once, earlier, to start the base
  # canary this poisoner canary is modelled on. A concurrent pipeline's
  # prune (#112) can delete the local tag between the two uses even
  # though the job's own before-script recovery already ran once;
  # re-check immediately before this second `docker run`, same as the
  # job's first call. A no-op outside CI, where these variables are unset.
  if [ -n "${MOCKINGBIRD_BUILD_IMAGE:-}" ] && [ -n "${MOCKINGBIRD_BUILD_DIGEST:-}" ]; then
    "$REPO_ROOT/scripts/ci-ensure-image.sh" "$MOCKINGBIRD_BUILD_IMAGE" "$MOCKINGBIRD_BUILD_DIGEST" >&2 \
      || die "could not ensure $MOCKINGBIRD_BUILD_IMAGE is present before starting $container"
  fi

  printed_run mockingbird "$command" "$container" "$holder" "$MOCKINGBIRD_IMAGE" \
    "-v $state_vol:/var/lib/mockingbird" "-v $log_vol:/var/log/opencanary:ro" >/dev/null \
    || die "the docker run command for $container failed to start"
}

# run_opencanary is run's own twin for OpenCanary's printed block (#132):
# this canary gets its own OpenCanary container too, joining this
# canary's own holder rather than the literal name `holder`, and sharing
# this canary's own log volume read-write (the agent mounts the same
# volume read-only on its side, already substituted above by run). Run
# after run_canary(), so the agent's webhook receiver is already listening
# before OpenCanary's first attempt to reach it (stack.sh's own
# run_opencanary_command has the reproduction of what happens the other
# way round).
run_opencanary() { # run_opencanary <work-file> <container> <holder> <log-vol>
  local work_file="$1" container="$2" holder="$3" log_vol="$4"
  local command
  # #141: write the conf enrol delivered, then run the printed command with
  # its mount of it (read from the work volume), as an operator would.
  delivered_conf_extract "$work_file" "opencanary-$container.conf"
  command="$(helper "sed -n '/^docker run -d --name opencanary /,/[^\\\\]\$/{p;/[^\\\\]\$/q;}' /work/$work_file")" \
    || die "could not read OpenCanary's printed docker run command for $container"

  command="$(printf '%s\n' "$command" | sed \
    -e "s|--name opencanary |--name $container |" \
    -e "s|--network container:holder|--network container:$holder|" \
    -e "s|-v mockingbird-log:|-v $log_vol:|" \
    -e "$(delivered_conf_mount_sed "$E2E_PREFIX-work" "opencanary-$container.conf")")"
  delivered_conf_check "$command"

  # Second use of the opencanary build tag in this job, the same #112
  # concurrent-prune risk run_canary()'s own comment names for mockingbird --
  # stack.sh's own `up` already used this tag once, to start the base
  # stack's own OpenCanary container.
  if [ -n "${OPENCANARY_BUILD_IMAGE:-}" ] && [ -n "${OPENCANARY_BUILD_DIGEST:-}" ]; then
    "$REPO_ROOT/scripts/ci-ensure-image.sh" "$OPENCANARY_BUILD_IMAGE" "$OPENCANARY_BUILD_DIGEST" >&2 \
      || die "could not ensure $OPENCANARY_BUILD_IMAGE is present before starting $container"
  fi

  printed_run opencanary "$command" "$container" "$holder" "$E2E_OPENCANARY_IMAGE_REF" \
    "-v $log_vol:/var/log/opencanary" "$(delivered_conf_mount "$E2E_PREFIX-work" "opencanary-$container.conf")" >/dev/null \
    || die "the OpenCanary docker run command for $container failed to start"
}

# wait_for_provision polls --status for one session by name, the same way
# portscan-stack.sh and smb-stack.sh do; tail -1 rather than the first
# match, since a name can repeat across runs that never tore the birdcage
# database down.
wait_for_provision() { # wait_for_provision <name> <container> -> prints canary id
  local name="$1" container="$2" attempt status line id
  for attempt in $(seq 1 60); do
    status="$(docker exec "$E2E_BIRDCAGE" /birdcage canary enrol --status 2>/dev/null || true)"
    # ${name} braced: without them shellcheck reads "$name[" as an array
    # expansion (SC1087). Same grep either way. portscan-stack.sh's own copy
    # of this line has the unbraced form.
    line="$(printf '%s\n' "$status" | grep "name=${name}[[:space:]]" | tail -1 || true)"
    case "$line" in
      *state=provisioned*)
        log "$container enrolled on attempt $attempt"
        id="$(printf '%s\n' "$line" | sed -n 's/.*[[:space:]]canary=\([^[:space:]]*\).*/\1/p')"
        canary_id_ok "$id" || die "$container's session is provisioned but --status printed no usable canary id"
        printf '%s' "$id"
        return 0
        ;;
    esac
    sleep 1
  done
  log "$container never contacted birdcage; its log follows"
  docker logs "$container" >&2 || true
  die "$container enrolment never completed"
}

# wait_for_line polls a container's own stdout for a startup line, so `up`
# only ever hands the journey a canary that has already said what state
# its detector is in -- the same reason portscan-stack.sh waits for its
# own.
wait_for_line() { # wait_for_line <container> <substring>
  local container="$1" substring="$2" attempt
  for attempt in $(seq 1 30); do
    if docker logs "$container" 2>&1 | grep -qF "$substring"; then
      log "$container reported '$substring' on attempt $attempt"
      return 0
    fi
    sleep 1
  done
  log "$container never printed '$substring'; its log follows"
  docker logs "$container" >&2 || true
  die "$container never reported '$substring'"
}

# ensure_fixture makes the fixture image present, by digest only (#187).
# It is never built here: the fixtures project builds, scans and
# publishes it, and this repository -- whose mirror is public -- carries
# only the digest. In CI, scripts/ci-ensure-image.sh has already pulled
# it by digest and tagged it for the harness, so a tag-only reference is
# accepted only when that image is already local; a tag is never pulled,
# because a tag can move.
ensure_fixture() {
  [ -n "$FIXTURE_IMAGE" ] \
    || die "set E2E_POISONER_FIXTURE_IMAGE to the fixtures project's poisoner-fixture image (docs/testing.md, Attack-tool fixtures)"
  case "$FIXTURE_IMAGE" in
    *@sha256:*)
      log "pulling $FIXTURE_IMAGE"
      docker pull -q "$FIXTURE_IMAGE" >/dev/null \
        || die "pulling $FIXTURE_IMAGE failed -- log in to the fixtures registry first"
      ;;
    *)
      docker image inspect "$FIXTURE_IMAGE" >/dev/null 2>&1 \
        || die "refusing: $FIXTURE_IMAGE is not local, and a tag is never pulled -- use the digest reference (docs/testing.md, Attack-tool fixtures)"
      log "$FIXTURE_IMAGE already present"
      ;;
  esac
  # Whatever the reference, the bytes must be the digest the pin names.
  verify_digest "$FIXTURE_IMAGE" || die "refusing: $FIXTURE_IMAGE is not the pinned fixture image"
}

# seal_network creates the fixture's network as --internal and refuses to go
# on unless Docker says it is (live-check.sh's own check, #187 item 3).
seal_network() {
  docker network create --internal "$NET" >/dev/null || die "creating network $NET failed"
  [ "$(docker network inspect --format '{{.Internal}}' "$NET")" = true ] \
    || die "$NET is not an --internal network; refusing to start the fixture on a routable one"
}

# start_fixture: create the container on the sealed network with no mount,
# copy the image's own config out, change only the pinned keys, copy it back
# in, then start it (a bind mount of a host path does not work under dind).
# The exact create is pinned in scripts/testdata/responder-pin.txt.
start_fixture() { # start_fixture <holder-ip>
  CONF="$(mktemp)" || die "could not create a scratch file for the fixture config"
  docker create --name "$FIXTURE" --network "$NET" --init --memory 512m --cpus 1.0 --entrypoint sh "$FIXTURE_IMAGE" -c 'cd /opt/responder && exec python3 -u ./Responder.py -I eth0 -v' >/dev/null \
    || die "creating $FIXTURE failed"
  docker cp "$FIXTURE:/opt/responder/Responder.conf" "$CONF" >/dev/null || die "could not copy the image's Responder.conf out of $FIXTURE"
  apply_pin_file "$CONF" "$1" || die "the pinned Responder.conf edit failed; $FIXTURE is not started"
  docker cp "$CONF" "$FIXTURE:/opt/responder/Responder.conf" >/dev/null || die "could not copy the config into $FIXTURE"
  docker start "$FIXTURE" >/dev/null || die "starting $FIXTURE failed"
}

# start_answerer: synthetic mode's stand-in for the fixture, on the same
# sealed network. It answers the bait names with its own address, logs one
# "Poisoned answer sent to <addr>" line per answer, and serves nothing.
start_answerer() {
  local ctx
  ctx="$(mktemp -d)" || die "could not create a build context for the answerer"
  cp "$REPO_ROOT/scripts/e2e/live-check/attack.py" "$ctx/attack.py" || { rm -rf "$ctx"; die "could not copy attack.py"; }
  printf 'FROM %s\nRUN command -v python3 >/dev/null || apk add --no-cache python3\nCOPY attack.py /opt/attack/attack.py\n' \
    "${E2E_PREFIX}-helper" > "$ctx/Dockerfile"
  docker build --pull=false -q -t "$ANSWER_IMAGE" "$ctx" >/dev/null || { rm -rf "$ctx"; die "building the answerer image failed"; }
  rm -rf "$ctx"
  docker run -d --name "$FIXTURE" --network "$NET" --memory 128m --cpus 0.5 --cap-drop ALL \
    "$ANSWER_IMAGE" python3 -I /opt/attack/attack.py answer self "$BAIT_NAMES" >/dev/null \
    || die "starting the answerer failed"
}

up() {
  command -v docker >/dev/null 2>&1 || die "docker is not on PATH"
  [ -n "${E2E_STACK:-}" ] && [ -n "${E2E_NET:-}" ] && [ -n "${E2E_BIRDCAGE:-}" ] && [ -n "${E2E_CANARY:-}" ] \
    && [ -n "${E2E_HOLDER:-}" ] && [ -n "${E2E_OPENCANARY_IMAGE_REF:-}" ] \
    || die "E2E_STACK/E2E_NET/E2E_BIRDCAGE/E2E_CANARY/E2E_HOLDER/E2E_OPENCANARY_IMAGE_REF unset -- run: eval \"\$(scripts/e2e/stack.sh up)\" first"
  down >/dev/null 2>&1 || true
  # Whatever fails from here on, the fixture and its network go (#187 item 5).
  trap on_exit EXIT

  log "mode $MODE"
  [ "$MODE" = synthetic ] || ensure_fixture
  seal_network

  HOLDER_IMAGE="$(docker inspect --format '{{.Config.Image}}' "$E2E_HOLDER")" \
    || die "could not read the image $E2E_HOLDER is running"

  local vol
  for vol in "$STATE_VOL" "$LOG_VOL"; do
    docker volume create "$vol" >/dev/null || die "creating volume $vol failed"
  done

  # The holder first, on the sealed network: Responder answers only the
  # canary's real address, which Docker assigns here and nowhere earlier. It
  # then joins the base network so the canary can reach birdcage; the canary
  # shares its namespace.
  start_holder
  local holder_ip
  holder_ip="$(docker inspect --format '{{(index .NetworkSettings.Networks "'"$NET"'").IPAddress}}' "$HOLDER")" \
    || die "could not read $HOLDER's address on $NET"
  [ -n "$holder_ip" ] || die "$HOLDER has no address on $NET"
  docker network connect "$E2E_NET" "$HOLDER" >/dev/null || die "joining $HOLDER to $E2E_NET failed"

  # The fixture next, and listening, before the canary can ask anything:
  # a bait query that goes out before the poisoner is up gets the silence
  # a clean segment gives, which is the pass this journey is not testing.
  if [ "$MODE" = synthetic ]; then
    start_answerer
    wait_for_line "$FIXTURE" "listening on udp"
  else
    start_fixture "$holder_ip"
    wait_for_line "$FIXTURE" "Listening for events..."
  fi

  enrol "$CANARY_NAME" "$CANARY_LANE" poisoner-enrol-output.txt
  run_canary poisoner-enrol-output.txt "$CANARY" "$HOLDER" "$STATE_VOL" "$LOG_VOL"
  run_opencanary poisoner-enrol-output.txt "$OPENCANARY" "$HOLDER" "$LOG_VOL"
  # The || exit is needed: run_journey calls up inside $(up) || die, where bash
  # switches set -e off, so a die inside this $( ) would not stop up.
  CANARY_ID="$(wait_for_provision "$CANARY_NAME" "$CANARY")" || exit 1
  wait_for_line "$CANARY" "poisoner detection active"
  UP_OK=1

  cat <<EOF
export POISONER_CANARY=$CANARY
export POISONER_CANARY_ID=$CANARY_ID
export POISONER_HOLDER=$HOLDER
export POISONER_OPENCANARY=$OPENCANARY
export POISONER_FIXTURE=$FIXTURE
EOF
}

# on_exit is the EXIT trap of `up`: a start that did not finish removes the
# container and network at once. A finished one is left for the journey and
# removed by `down` (the job's after_script, which runs on success and on
# failure alike).
on_exit() {
  [ "${UP_OK:-0}" = 1 ] || down >/dev/null 2>&1 || true
  [ -z "${CONF:-}" ] || rm -f "$CONF"
}

down() {
  docker rm --force "$FIXTURE" >/dev/null 2>&1 || true
  docker rm --force "$CANARY" >/dev/null 2>&1 || true
  docker rm --force "$OPENCANARY" >/dev/null 2>&1 || true
  docker rm --force "$HOLDER" >/dev/null 2>&1 || true
  local vol
  for vol in "$STATE_VOL" "$LOG_VOL"; do
    docker volume rm --force "$vol" >/dev/null 2>&1 || true
  done
  docker network rm "$NET" >/dev/null 2>&1 || true
  [ "$MODE" != synthetic ] || docker image rm --force "$ANSWER_IMAGE" >/dev/null 2>&1 || true
}

# load_exports <output of up>: export up's five variables, and stop on any line
# that is not one of them. A here-string, not a pipe: the exports and the die
# must act on this shell.
load_exports() {
  local LC_ALL=C line
  local export_ok='^export POISONER_(CANARY|CANARY_ID|HOLDER|OPENCANARY|FIXTURE)=[A-Za-z0-9._-]+$'
  while IFS= read -r line; do
    [[ "$line" =~ $export_ok ]] || die "up printed a line that is not one of its five exports"
    export "${line#export }"
  done <<< "$1"
}

# run is the whole journey under one EXIT trap (#187): nothing outlives it,
# locally or in CI, whether it passes, fails or is interrupted.
run_journey() {
  trap 'down >/dev/null 2>&1 || true' EXIT
  local exports
  exports="$(up)" || die "bringing up the poisoner stack failed"
  load_exports "$exports"
  "$REPO_ROOT/scripts/e2e/poisoner.sh" || die "poisoner.sh failed"
  "$REPO_ROOT/scripts/e2e/agent-settings.sh" || die "agent-settings.sh failed"
}

case "${1:-}" in
  up) up ;;
  run) run_journey ;;
  down) down ;;
  *)
    echo "usage: $0 up|run|down" >&2
    exit 2
    ;;
esac
