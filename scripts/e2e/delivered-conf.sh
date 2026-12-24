# delivered-conf.sh -- sourced by the e2e stack scripts (#141, ADR-0019).
#
# `birdcage agent enrol` prints OpenCanary's conf as a heredoc
# (`cat > opencanary.conf <<'EOF' ... EOF`) and then a `docker run` that
# mounts it: -v "$PWD/opencanary.conf":/etc/opencanaryd/opencanary.conf:ro.
# An operator pastes both. The stacks do the same, except that the file is
# written into a named volume (the Docker daemon here need not share a
# filesystem with this job, see stack.sh's helper_in) and the mount is
# rewritten to name that volume, so the mount itself is still run.
#
# The calling script is bash, and defines `helper`, `log` and `die` (as
# stack.sh and its siblings do).

# delivered_conf_extract <work-file> <out-name>: copy the heredoc body of
# /work/<work-file> (the stored enrol output) to /work/<out-name>.
delivered_conf_extract() {
  helper "sed -e '1,/<<.EOF.\$/d' -e '/^EOF\$/,\$d' /work/$1 > /work/$2; grep -q '\"ftp.banner\"' /work/$2" \
    || die "the enrol output $1 carries no opencanary.conf heredoc (or one without an ftp banner)"
}

# delivered_conf_mount <volume> <file-in-volume>: the flag and value that mount
# that file of that volume as OpenCanary's conf.
delivered_conf_mount() {
  printf '%s' "--mount type=volume,source=$1,target=/etc/opencanaryd/opencanary.conf,volume-subpath=$2,readonly"
}

# delivered_conf_mount_sed <volume> <file-in-volume>: a sed expression that
# points the printed conf mount at that file of that volume.
delivered_conf_mount_sed() {
  printf '%s' "s|-v \"\\\$PWD/opencanary.conf\":/etc/opencanaryd/opencanary.conf:ro|$(delivered_conf_mount "$1" "$2")|"
}

# delivered_conf_check <command>: fail unless the (edited) command still
# mounts the conf from a volume, and no host $PWD path survives.
delivered_conf_check() {
  case "$1" in
    *'$PWD'*) die "the printed OpenCanary command still mounts \$PWD/opencanary.conf after editing" ;;
    *"target=/etc/opencanaryd/opencanary.conf"*) ;;
    *) die "the printed OpenCanary command does not mount the delivered conf" ;;
  esac
}

# printed_run <kind> <text> <name> <holder> <image> <allowed mount>...: run a
# printed `docker run` command, after the caller's edits, as an argument list.
#
# <kind> is mockingbird or opencanary. Every word must be in the table below,
# with the value the table gives; <allowed mount> is a whole flag and value,
# e.g. "-v some-volume:/some/path". Anything else is refused: one line on
# stderr that names the flag, never the value, and nothing is started.
#
# The table is what internal/runcmd prints today plus the pacing lines
# poisoner-stack.sh inserts. A flag added to the product's printed command
# needs its line here in the same change.
#
# Call it as `printed_run ... || die`: it returns 1 on a refusal, or docker's
# own status, and does not rely on `set -e`.
printed_run() {
  local LC_ALL=C IFS=' '   # C: A-Z and a-z are ASCII letters only
  local kind="$1" text="$2" name="$3" holder="$4" image="$5"
  shift 5
  local charset='^[A-Za-z0-9 _.,:/=@+-]+$'
  local env_ok='^MOCKINGBIRD_(BIRDCAGE_URL|CA_PIN|DEPLOY_TOKEN|POISONER_(NAMES|PROFILE|FLOOR|CEILING|HOURS))=[A-Za-z0-9_.,:/=+-]*$'
  local flag_name='^--?[a-z][a-z-]*$'
  local -a words argv=(run) shown=()
  local i last flag value ok mount rc=0

  case "$kind" in
    mockingbird|opencanary) ;;
    *) echo "printed_run: unknown kind of command" >&2; return 1 ;;
  esac
  text="${text//$'\\\n'/}"
  [[ "$text" =~ $charset ]] \
    || { echo "printed_run: refused: the command is empty or has a character outside the allowed set" >&2; return 1; }
  read -ra words <<< "$text"
  [ "${words[0]:-} ${words[1]:-}" = "docker run" ] \
    || { echo "printed_run: refused: the command does not start with docker run" >&2; return 1; }
  last=$((${#words[@]} - 1))
  [ "${words[last]}" = "$image" ] \
    || { echo "printed_run: refused: the last word is not the expected image" >&2; return 1; }

  i=2
  while [ "$i" -lt "$last" ]; do
    flag="${words[i]}"
    # Flags with no value.
    case "$kind $flag" in
      *" -d"|*" --read-only"|"opencanary --init") argv+=("$flag"); i=$((i + 1)); continue ;;
    esac
    # Flags with one value, which must not be the image at the end.
    ok=0
    if [ "$((i + 1))" -lt "$last" ]; then
      value="${words[i + 1]}"
      case "$kind $flag" in
        *" --name")               [ "$value" != "$name" ] || ok=1 ;;
        *" --restart")            [ "$value" != unless-stopped ] || ok=1 ;;
        *" --network")            [ "$value" != "container:$holder" ] || ok=1 ;;
        *" --security-opt")       [ "$value" != no-new-privileges ] || ok=1 ;;
        *" --cap-drop")           [ "$value" != ALL ] || ok=1 ;;
        "mockingbird --cap-add")  [ "$value" != NET_RAW ] || ok=1 ;;
        *" --pids-limit")         [[ ! "$value" =~ ^[0-9]{1,4}$ ]] || ok=1 ;;
        *" --memory")             [[ ! "$value" =~ ^[0-9]{1,4}m$ ]] || ok=1 ;;
        "opencanary --sysctl")    [ "$value" != net.ipv4.ip_unprivileged_port_start=0 ] || ok=1 ;;
        "opencanary --tmpfs")     [[ ! "$value" =~ ^/var/tmp:size=[0-9]+m$ ]] || ok=1 ;;
        *" -v"|*" --mount")       for mount in "$@"; do [ "$flag $value" != "$mount" ] || ok=1; done ;;
        # The = is required: docker reads `-e NAME` as "copy NAME from here".
        "mockingbird -e")         [[ ! "$value" =~ $env_ok ]] || ok=1 ;;
      esac
    fi
    if [ "$ok" != 1 ]; then
      flag="${flag%%=*}"
      [[ "$flag" =~ $flag_name ]] || flag="a word that is not a flag"
      echo "printed_run: refused: $flag is not in the $kind table, or not with that value" >&2
      return 1
    fi
    argv+=("$flag" "$value")
    i=$((i + 2))
  done
  argv+=("$image")

  docker "${argv[@]}" || rc=$?
  for value in "${argv[@]}"; do
    case "$value" in
      MOCKINGBIRD_DEPLOY_TOKEN=*) value="MOCKINGBIRD_DEPLOY_TOKEN=<redacted>" ;;
      MOCKINGBIRD_POISONER_NAMES=*) value="MOCKINGBIRD_POISONER_NAMES=<names>" ;;
    esac
    shown+=("$value")
  done
  log "ran the printed command (exit $rc): docker ${shown[*]}"
  return "$rc"
}

# canary_id_ok <id>: true when the id has the form birdcage gives one.
canary_id_ok() {
  local LC_ALL=C
  [[ "$1" =~ ^[A-Za-z0-9_-]{1,64}$ ]]
}
