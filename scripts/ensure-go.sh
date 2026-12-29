#!/usr/bin/env bash
# Installs a checksum-pinned Go toolchain into a directory, verifying it
# before any caller trusts it. Same shape as scripts/ensure-gitleaks.sh --
# exactly one place Go gets installed from for the smoke jobs, so they
# cannot drift onto two different toolchains, and nothing here should ever
# be duplicated into a second copy.
#
# #160: the plain `curl | tar` the smoke jobs used to run sometimes dropped
# mid-stream (curl exit 92, HTTP/2 INTERNAL_ERROR) and failed the job, and
# the bytes it did get were never checksum-verified before being unpacked
# into /usr/local. This script retries the download and checks the archive
# hash before extraction, refusing and leaving nothing extracted on a
# mismatch.
set -euo pipefail

# --- The pin. Bump these together for a new Go release; nothing else in
# this file should need to change. Deliberately not overridable by
# environment variable, for the same reason ensure-gitleaks.sh gives: a
# protected CI/CD variable is settable outside the repository entirely.
# --version/--sha256/--url are flags, written at the call site, and every
# call site lives in .gitlab-ci.yml or a test under scripts/.
GO_VERSION="go1.27.5"
# SHA-256 of go1.27.5.linux-amd64.tar.gz, copied from
#   https://go.dev/dl/?mode=json
# (include=all); go1.27.5 entry fetched and compared with this pin
# 2026-12-11: hash from the go.dev JSON listing.
GO_ARCHIVE_SHA256="174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91"

GO_URL=""

sha256_of() {
  sha256sum "$1" | awk '{print $1}'
}

# Thin wrapper around the actual byte transfer, kept as its own function so
# scripts/ensure-go.test.sh can point it at a local fixture (file://)
# without touching the network, the same shape as ensure-gitleaks.sh.
#
# --retry 3 --retry-all-errors --retry-delay 2: #160's mid-stream drops.
# A retried download is still checksum-checked below, so retrying cannot
# let bad bytes through -- it only gives a flaky connection another chance
# before the job fails.
fetch() {
  local url="$1" dest="$2"
  curl -fsSL --connect-timeout 20 --max-time 900 --max-filesize 300000000 --retry 3 --retry-all-errors --retry-delay 2 "$url" -o "$dest"
}

# install_parent_dir='' | resolved from $1, else /usr/local -- extracts to
# <install_parent_dir>/go, matching the layout the archive itself uses and
# the path the smoke jobs already put on PATH.
main() {
  local install_parent_dir target archive_name tmp actual installed_version

  while [ $# -gt 0 ]; do
    case "$1" in
      --version) [ $# -ge 2 ] || { echo "ensure-go: --version needs a value" >&2; exit 2; }
        GO_VERSION="$2"; shift 2 ;;
      --sha256) [ $# -ge 2 ] || { echo "ensure-go: --sha256 needs a value" >&2; exit 2; }
        GO_ARCHIVE_SHA256="$2"; shift 2 ;;
      --url) [ $# -ge 2 ] || { echo "ensure-go: --url needs a value" >&2; exit 2; }
        GO_URL="$2"; shift 2 ;;
      --*) echo "ensure-go: unknown option: $1" >&2; exit 2 ;;
      *) break ;;
    esac
  done

  archive_name="${GO_VERSION}.linux-amd64.tar.gz"
  if [ -z "$GO_URL" ]; then
    GO_URL="https://go.dev/dl/${archive_name}"
  fi

  install_parent_dir="${1:-/usr/local}"
  mkdir -p "$install_parent_dir"
  install_parent_dir="$(cd "$install_parent_dir" && pwd)"
  target="$install_parent_dir/go"

  if [ -e "$target" ]; then
    if [ -x "$target/bin/go" ] && [ -r "$target/VERSION" ] && installed_version="$(head -n1 "$target/VERSION" 2>/dev/null)" \
       && [ "$installed_version" = "$GO_VERSION" ]; then
      echo "ensure-go: $target already has $GO_VERSION, skipping download" >&2
      echo "$target/bin/go"
      return 0
    fi
    # Do NOT trust it just because it is already there -- that is exactly
    # the silent-drift case this script exists to close.
    if [ ! -x "$target/bin/go" ]; then
      echo "ensure-go: $target is an incomplete install (no bin/go) -- remove it and run again" >&2
      return 1
    fi
    echo "ensure-go: $target exists but is not $GO_VERSION -- refusing to overwrite it" >&2
    echo "  expected VERSION: $GO_VERSION" >&2
    echo "  got:              ${installed_version:-<unreadable>}" >&2
    return 1
  fi

  tmpdir=""; stage=""  # globals so the INT/TERM trap can still see them
  tmpdir="$(mktemp -d)"
  trap 'rm -rf "${tmpdir:-}" "${stage:-}"' RETURN
  trap 'rm -rf "${tmpdir:-}" "${stage:-}"; exit 1' INT TERM
  tmp="$tmpdir/$archive_name"

  echo "ensure-go: fetching $GO_VERSION from $GO_URL" >&2
  if ! fetch "$GO_URL" "$tmp"; then
    echo "ensure-go: download failed: $GO_URL" >&2
    return 1
  fi

  actual="$(sha256_of "$tmp")"
  if [ "$actual" != "$GO_ARCHIVE_SHA256" ]; then
    # Never leave an unverified archive extracted anywhere a caller might
    # find it -- a half-installed Go is worse than none, because "go is
    # present" is what every caller here checks for.
    echo "ensure-go: checksum mismatch for $GO_URL -- refusing to install" >&2
    echo "  expected: $GO_ARCHIVE_SHA256" >&2
    echo "  got:      $actual" >&2
    return 1
  fi

  # Stage then switch (PR1-R1): unpack beside the target, rename into place
  # only once the unpack fully succeeded, so an interrupted or failed unpack
  # never leaves a target a later run would trust.
  stage="$(mktemp -d "$install_parent_dir/.ensure-go.XXXXXX")"
  if ! tar -C "$stage" -xzf "$tmp" || [ ! -x "$stage/go/bin/go" ]; then
    echo "ensure-go: unpack failed or incomplete -- nothing installed" >&2
    return 1
  fi
  # -T: if another job installed the target meanwhile, fail rather than
  # move this copy inside it; that job's copy is then checked like any
  # existing one.
  if ! mv -T "$stage/go" "$target" 2>/dev/null; then
    rm -rf "$stage"
    if [ -x "$target/bin/go" ] && [ "$(head -n1 "$target/VERSION" 2>/dev/null)" = "$GO_VERSION" ]; then
      echo "ensure-go: $target was installed by another job meanwhile" >&2
      echo "$target/bin/go"
      return 0
    fi
    echo "ensure-go: could not move the unpacked Go into $target" >&2
    return 1
  fi
  rm -rf "$stage"
  echo "ensure-go: installed $target" >&2
  echo "$target/bin/go"
}

# Guard so scripts/ensure-go.test.sh can `source` this file -- to reuse
# sha256_of/fetch/main directly -- without main running on import.
if [[ "${BASH_SOURCE[0]:-$0}" == "${0}" ]]; then
  main "$@"
fi
