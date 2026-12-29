#!/usr/bin/env bash
# Tests for mirror-release.sh (#235, audit findings P-R1 and P-R2): the
# release job copies every image's version tag and attestation tag first
# (stage), then checks that the source's `latest` still names the release's
# digest for every image (check), and only then moves `latest` (switch), so a
# failure before the switch leaves every public `latest` untouched.
#
# No registry and no docker: the script is driven through MIRROR_IMAGE with a
# fake mirror-image.sh that appends each call's arguments to a log, prints a
# digest the test chose, and can fail or print another digest for one named
# call.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
script="$here/mirror-release.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass=0; fail=0

ok() { echo "ok   $1"; pass=$((pass + 1)); }
bad() { echo "FAIL $1"; shift; [ $# -gt 0 ] && printf '%s\n' "$*" | sed 's/^/       /'; fail=$((fail + 1)); }

hexof() { local i; for ((i = 0; i < 64; i++)); do printf '%s' "$1"; done; }
dig_a="sha256:$(hexof a)"; dig_b="sha256:$(hexof b)"; dig_c="sha256:$(hexof c)"
dig_other="sha256:$(hexof e)"

# The fake. Digest per source repository is that image's own letter. Knobs
# (environment variables, "<source-repo> <tag-or-att> <resolve|copy>"):
#   FAKE_FAIL=<key>   that call exits 2 and prints nothing
#   FAKE_ALT=<key>    that call prints $FAKE_ALT_DIGEST instead
# A tag that starts with sha256- is keyed as "att".
cat > "$work/fake-mirror.sh" <<'FAKE'
#!/usr/bin/env bash
set -u
printf '%s\n' "$*" >> "$FAKE_LOG"
mode=copy
if [ "${1:-}" = --resolve-only ]; then mode=resolve; shift; src="$1"; tag="$2"
else src="$1"; tag="$2"; fi
key_tag="$tag"; case "$tag" in sha256-*) key_tag=att ;; esac
key="$src $key_tag $mode"
[ "${FAKE_FAIL:-}" != "$key" ] || { echo "fake: failing $key" >&2; exit 2; }
case "$src" in
  */img-a) d="sha256:$(printf 'a%.0s' $(seq 64))" ;;
  */img-b) d="sha256:$(printf 'b%.0s' $(seq 64))" ;;
  */img-c) d="sha256:$(printf 'c%.0s' $(seq 64))" ;;
  *) exit 2 ;;
esac
[ "${FAKE_ALT:-}" != "$key" ] || d="$FAKE_ALT_DIGEST"
printf '%s\n' "$d"
FAKE
chmod +x "$work/fake-mirror.sh"

src_a="registry.example.test/ai/birdcage/img-a"; dst_a="ghcr.io/example/img-a"
src_b="registry.example.test/ai/birdcage/img-b"; dst_b="ghcr.io/example/img-b"
src_c="registry.example.test/ai/birdcage/img-c"; dst_c="ghcr.io/example/img-c"
pairs=("${src_a}|${dst_a}" "${src_b}|${dst_b}" "${src_c}|${dst_c}")
tag="v1.0.0"

# run_release <args...> -- env knobs are taken from the caller's FAKE_* ;
# sets rc and out; the call log is $work/log.
run_release() {
  : > "$work/log"
  rc=0
  out="$(MIRROR_IMAGE="$work/fake-mirror.sh" FAKE_LOG="$work/log" "$@" 2>&1)" || rc=$?
}
release() { RELEASE_TAG="$tag" bash "$script" "${pairs[@]}"; }
log() { cat "$work/log"; }
unset FAKE_FAIL FAKE_ALT FAKE_ALT_DIGEST || true
export FAKE_ALT_DIGEST="$dig_other"

# 1. Three good images: all stage calls, then all checks, then all switches.
run_release env FAKE_FAIL= FAKE_ALT= bash -c "RELEASE_TAG='$tag' bash '$script' ${pairs[*]@Q}"
want="$(cat <<WANT
${src_a} ${tag} ${dst_a}
${src_a} sha256-${dig_a#sha256:} ${dst_a}
${src_b} ${tag} ${dst_b}
${src_b} sha256-${dig_b#sha256:} ${dst_b}
${src_c} ${tag} ${dst_c}
${src_c} sha256-${dig_c#sha256:} ${dst_c}
--resolve-only ${src_a} latest
--resolve-only ${src_b} latest
--resolve-only ${src_c} latest
${src_a} latest ${dst_a}
${src_b} latest ${dst_b}
${src_c} latest ${dst_c}
WANT
)"
if [ "$rc" = 0 ] && [ "$(log)" = "$want" ]; then
  ok "three good images: exit 0, every stage call, then every check, then every switch"
else
  bad "three good images: exit 0, every stage call, then every check, then every switch" "exit $rc; out: $out" "log:" "$(log)"
fi

# 2. The version copy of the second image fails.
run_release env FAKE_FAIL="${src_b} ${tag} copy" bash -c "RELEASE_TAG='$tag' bash '$script' ${pairs[*]@Q}"
if [ "$rc" != 0 ] && ! grep -q ' latest' "$work/log" && [ -s "$work/log" ]; then
  ok "version copy of the second image fails: non-zero exit and no call names latest"
else
  bad "version copy of the second image fails: non-zero exit and no call names latest" "exit $rc; out: $out" "log:" "$(log)"
fi

# 3. The attestation copy of the last image fails.
run_release env FAKE_FAIL="${src_c} att copy" bash -c "RELEASE_TAG='$tag' bash '$script' ${pairs[*]@Q}"
if [ "$rc" != 0 ] && ! grep -q ' latest' "$work/log" && [ -s "$work/log" ]; then
  ok "attestation copy of the last image fails: non-zero exit and no call names latest"
else
  bad "attestation copy of the last image fails: non-zero exit and no call names latest" "exit $rc; out: $out" "log:" "$(log)"
fi

# 4. P-R1: the source's latest for the second image has moved on.
run_release env FAKE_ALT="${src_b} latest resolve" bash -c "RELEASE_TAG='$tag' bash '$script' ${pairs[*]@Q}"
copies="$(grep -v -e '^--resolve-only' "$work/log" | grep -c ' latest ' || true)"
if [ "$rc" != 0 ] && [ "$copies" = 0 ] && grep -q -e '--resolve-only .* latest' "$work/log" \
   && grep -q 'img-b' <<< "$out"; then
  ok "latest moved on for the second image (P-R1): non-zero exit, no latest copied for any image, message names the image"
else
  bad "latest moved on for the second image (P-R1): non-zero exit, no latest copied for any image, message names the image" "exit $rc; latest copies: $copies; out: $out" "log:" "$(log)"
fi

# 5. The copy of latest for the second image prints another digest.
run_release env FAKE_ALT="${src_b} latest copy" bash -c "RELEASE_TAG='$tag' bash '$script' ${pairs[*]@Q}"
if [ "$rc" = 2 ] && grep -qx "${src_b} latest ${dst_b}" "$work/log" \
   && [ "$(grep -n -x "${src_a} latest ${dst_a}" "$work/log" | cut -d: -f1)" -lt "$(grep -n -x "${src_b} latest ${dst_b}" "$work/log" | cut -d: -f1)" ] \
   && ! grep -q "^${src_c} latest " "$work/log"; then
  ok "copy of latest printing a different digest: exit 2, a moved before b, c never attempted"
else
  bad "copy of latest printing a different digest: exit 2, a moved before b, c never attempted" "exit $rc; out: $out" "log:" "$(log)"
fi

# 6. No RELEASE_TAG, and no arguments: exit 1, nothing called.
run_release env -u RELEASE_TAG bash "$script" "${pairs[@]}"
if [ "$rc" = 1 ] && [ ! -s "$work/log" ]; then
  ok "no RELEASE_TAG: exit 1 and nothing called"
else
  bad "no RELEASE_TAG: exit 1 and nothing called" "exit $rc; out: $out" "log:" "$(log)"
fi
run_release env RELEASE_TAG="$tag" bash "$script"
if [ "$rc" = 1 ] && [ ! -s "$work/log" ]; then
  ok "no image arguments: exit 1 and nothing called"
else
  bad "no image arguments: exit 1 and nothing called" "exit $rc; out: $out" "log:" "$(log)"
fi

# 7. The attestation tag is sha256- plus the hex of the digest the version copy
# printed for that same image (here a different digest per image, and one
# image whose version copy prints something unlike the others).
run_release env FAKE_ALT="${src_b} ${tag} copy" FAKE_ALT_DIGEST="$dig_other" \
  bash -c "RELEASE_TAG='$tag' bash '$script' ${pairs[*]@Q}"
if grep -qx "${src_b} sha256-${dig_other#sha256:} ${dst_b}" "$work/log" \
   && grep -qx "${src_a} sha256-${dig_a#sha256:} ${dst_a}" "$work/log" \
   && ! grep -q "sha256-${dig_b#sha256:}" "$work/log"; then
  ok "the attestation tag is sha256- plus the hex of the digest the version copy printed for that image"
else
  bad "the attestation tag is sha256- plus the hex of the digest the version copy printed for that image" "exit $rc; out: $out" "log:" "$(log)"
fi

echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
