#!/usr/bin/env bash
# Tests for ensure-shellcheck.sh, the same shape as ensure-gitleaks.test.sh --
# every rule the script enforces has a case here that proves it fires.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
script="$here/ensure-shellcheck.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass=0; fail=0

# A tiny fixture standing in for the real linux release archive.
# The members match the real release layout, because
# the script extracts the binary -- a fixture that skipped extraction
# would leave the checksum logic unexercised.
mkdir -p "$work/fixtures"
build_archive() {
  local dir="$1" content="$2"
  local d="$work/fixtures/$dir"
  mkdir -p "$d/shellcheck-v0.12.0/"
  printf '%s' "$content" > "$d/shellcheck-v0.12.0/shellcheck"
  chmod +x "$d/shellcheck-v0.12.0/shellcheck"
  # Same member layout as the real release archive: shellcheck-v0.12.0/.
  printf 'licence text' > "$d/LICENSE.txt"
  tar -C "$d" -cJf "$work/fixtures/$dir.tar.xz" LICENSE.txt shellcheck-v0.12.0
}
build_archive good-src "fixture shellcheck binary -- good copy"
build_archive bad-src "fixture shellcheck binary -- corrupted copy"
good_archive="$work/fixtures/good-src.tar.xz"
bad_archive="$work/fixtures/bad-src.tar.xz"
good_archive_sha="$(sha256sum "$good_archive" | awk '{print $1}')"
bad_archive_sha="$(sha256sum "$bad_archive" | awk '{print $1}')"
good_binary_sha="$(sha256sum "$work/fixtures/good-src/shellcheck-v0.12.0/shellcheck" | awk '{print $1}')"

# run <install_dir> <url> -- invokes the real script exactly as a caller
# would, pinned against the good fixture's hashes and pointed at a fixture
# with --url instead of the network.
run() {
  local install_dir="$1" url="$2" got=0
  SHELLCHECK_INSTALL_DIR="$install_dir" \
    "$script" --sha256 "$good_archive_sha" --binary-sha256 "$good_binary_sha" --url "$url" \
    >"$work/stdout" 2>"$work/stderr" || got=$?
  return "$got"
}

ok() { echo "ok   $1"; pass=$((pass + 1)); }
fail_() {
  echo "FAIL $1"
  echo "       stdout: $(cat "$work/stdout" 2>/dev/null)"
  echo "       stderr:"; sed 's/^/         /' "$work/stderr" 2>/dev/null
  fail=$((fail + 1))
}

# --- 1: a good archive whose checksum matches is extracted, installed,
# made executable, and the printed path resolves to it.
t1="$work/t1"
got=0; run "$t1" "file://$good_archive" || got=$?
target="$t1/shellcheck"
if [ "$got" = 0 ] && [ -x "$target" ] && [ "$(sha256sum "$target" | awk '{print $1}')" = "$good_binary_sha" ] \
   && [ "$(cat "$work/stdout")" = "$target" ]; then
  ok "a good archive is extracted, installed, executable, and its path is printed"
else
  fail_ "a good archive is extracted, installed, executable, and its path is printed"
fi

# --- 2: an archive whose checksum does NOT match is rejected non-zero,
# with expected and actual reported, and nothing left at the target.
t2="$work/t2"
got=0; run "$t2" "file://$bad_archive" || got=$?
target="$t2/shellcheck"
if [ "$got" != 0 ] && [ ! -e "$target" ] \
   && grep -qF "$good_archive_sha" "$work/stderr" && grep -qF "$bad_archive_sha" "$work/stderr"; then
  ok "a checksum mismatch is rejected non-zero, with both hashes reported, no file left behind"
else
  fail_ "a checksum mismatch is rejected non-zero, with both hashes reported, no file left behind"
fi

# --- 3: an already-installed correct binary is not re-downloaded. Proven
# by pointing the URL at a path that does not exist: any attempt to
# actually fetch would fail, so success here is only possible if the
# script took the skip branch.
t3="$work/t3"
mkdir -p "$t3"
cp "$work/fixtures/good-src/shellcheck-v0.12.0/shellcheck" "$t3/shellcheck"
chmod +x "$t3/shellcheck"
got=0; run "$t3" "file://$work/fixtures/does-not-exist.tar.xz" || got=$?
if [ "$got" = 0 ] && grep -qi "skipping download" "$work/stderr"; then
  ok "an already-installed correct binary is not re-downloaded"
else
  fail_ "an already-installed correct binary is not re-downloaded"
fi

# --- 4: an already-installed binary with the WRONG checksum is not
# silently trusted -- it starts out wrong (the bad fixture, placed directly
# at the target path); the good archive is offered via the URL, and the
# script must replace the wrong binary with the verified good one rather
# than trusting what was already there.
t4="$work/t4"
mkdir -p "$t4"
cp "$work/fixtures/bad-src/shellcheck-v0.12.0/shellcheck" "$t4/shellcheck"
chmod +x "$t4/shellcheck"
got=0; run "$t4" "file://$good_archive" || got=$?
target="$t4/shellcheck"
if [ "$got" = 0 ] && [ "$(sha256sum "$target" | awk '{print $1}')" = "$good_binary_sha" ] \
   && ! grep -qi "skipping download" "$work/stderr"; then
  ok "an already-installed binary with the wrong checksum is not silently trusted"
else
  fail_ "an already-installed binary with the wrong checksum is not silently trusted"
fi

# --- 5: the pin cannot be weakened from the environment, the same
# closed door ensure-cosign.sh has and for the same reason (a protected
# CI/CD variable on this GitLab is settable outside the repository
# entirely). Env vars named exactly like the script's own pin variables
# are set to values that WOULD pass (the good archive's real hashes,
# alongside a fake version) but without the matching --sha256/--binary-
# sha256 flags -- if the environment could override the pin this would
# succeed; instead the script's own literal default pin (for the real
# release, not this fixture) must still apply and reject the fixture.
t5="$work/t5"
mkdir -p "$t5"
got=0
SHELLCHECK_ARCHIVE_SHA256="$good_archive_sha" SHELLCHECK_BINARY_SHA256="$good_binary_sha" \
  SHELLCHECK_VERSION="v0.0.0-fake" SHELLCHECK_INSTALL_DIR="$t5" \
  "$script" --url "file://$good_archive" >"$work/stdout" 2>"$work/stderr" || got=$?
if [ "$got" != 0 ] && [ ! -e "$t5/shellcheck" ] && grep -qi "checksum mismatch" "$work/stderr"; then
  ok "the pinned checksum cannot be overridden from the environment"
else
  fail_ "the pinned checksum cannot be overridden from the environment"
fi

# --- 6: an unknown option is refused with exit 2 and nothing installed.
t6="$work/t6"
got=0
SHELLCHECK_INSTALL_DIR="$t6" "$script" --bogus >"$work/stdout" 2>"$work/stderr" || got=$?
if [ "$got" = 2 ] && [ ! -e "$t6/shellcheck" ]; then
  ok "an unknown option is refused with exit 2"
else
  fail_ "an unknown option is refused with exit 2"
fi

# --- 7: a failed download is non-zero and leaves nothing at the target.
t7="$work/t7"
got=0; run "$t7" "file://$work/fixtures/does-not-exist.tar.xz" || got=$?
if [ -f "$script" ] && [ "$got" != 0 ] && [ ! -e "$t7/shellcheck" ]; then
  ok "a failed download is non-zero and installs nothing"
else
  fail_ "a failed download is non-zero and installs nothing"
fi

# --- 8: the script never reads a URL or a hash override from the
# environment: names such as SHELLCHECK_URL or SHELLCHECK_SHA256 must not
# appear as expansions in the script source.
if [ -f "$script" ] && ! grep -nE '\$\{?SHELLCHECK_(ARCHIVE_SHA256|BINARY_SHA256|VERSION|URL)[:}-]' "$script" \
     | grep -vE '^[0-9]+:[[:space:]]*#' | grep -E ':-|:\?' >/dev/null; then
  ok "the pin variables have no environment-default expansion"
else
  fail_ "the pin variables have no environment-default expansion"
fi

# --- every curl that downloads has a connect timeout, a total time limit and a
# size limit, each a positive whole number (PR2-R1, #235). Text check: this file
# never fakes curl.
dl_lines="$(grep -nE '(^|[^[:alnum:]_.-])curl[[:space:]]' "$script" | grep -vE '^[0-9]+:[[:space:]]*#' || true)"
dl_n=0; dl_bad=0
while IFS= read -r dl_l; do
  [ -n "$dl_l" ] || continue
  dl_n=$((dl_n + 1))
  for dl_o in connect-timeout max-time max-filesize; do
    printf '%s\n' "$dl_l" | grep -qE -- "--${dl_o}[ =][1-9][0-9]*([[:space:]]|\$)" || dl_bad=1
  done
done <<<"$dl_lines"
if [ "$dl_n" -ge 1 ] && [ "$dl_bad" = 0 ]; then
  ok "every curl download has --connect-timeout, --max-time and --max-filesize with positive numbers"
else
  echo "       curl lines found: $dl_n" >"$work/stderr"; : >"$work/stdout"
  fail_ "every curl download has --connect-timeout, --max-time and --max-filesize with positive numbers"
fi

echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
