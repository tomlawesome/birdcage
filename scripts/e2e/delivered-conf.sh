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
# The calling script defines `helper` (as stack.sh and its siblings do).

# delivered_conf_extract <work-file> <out-name>: copy the heredoc body of
# /work/<work-file> (the stored enrol output) to /work/<out-name>.
delivered_conf_extract() {
  helper "sed -e '1,/<<.EOF.\$/d' -e '/^EOF\$/,\$d' /work/$1 > /work/$2; grep -q '\"ftp.banner\"' /work/$2" \
    || die "the enrol output $1 carries no opencanary.conf heredoc (or one without an ftp banner)"
}

# delivered_conf_mount_sed <volume> <file-in-volume>: a sed expression that
# points the printed conf mount at that file of that volume.
delivered_conf_mount_sed() {
  printf '%s' "s|-v \"\\\$PWD/opencanary.conf\":/etc/opencanaryd/opencanary.conf:ro|--mount type=volume,source=$1,target=/etc/opencanaryd/opencanary.conf,volume-subpath=$2,readonly|"
}

# delivered_conf_check <command>: fail unless the (edited) command still
# mounts the conf from a volume, and no host $PWD path survives.
delivered_conf_check() {
  case "$1" in
    *'$PWD'*) die "the printed OpenCanary command still mounts \$PWD/opencanary.conf after editing: $1" ;;
    *"target=/etc/opencanaryd/opencanary.conf"*) ;;
    *) die "the printed OpenCanary command does not mount the delivered conf: $1" ;;
  esac
}
