#!/usr/bin/env bash
# Tests that scripts/ci-config.test.sh leaves nothing behind in the temp
# directory, whether it passes or fails (#300). Later `trap ... EXIT` lines in
# that script replace earlier ones, so scratch directories made with mktemp
# leaked.
#
# Runs ci-config.test.sh with TMPDIR pointing at a fresh empty directory (every
# mktemp call there honours TMPDIR), ignores its exit status, and fails,
# listing what is left, if the directory is not empty. Removes its own
# directory on exit. Runs in lint:scripts (every scripts/*.test.sh).
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

TMPDIR="$scratch" bash "$here/ci-config.test.sh" >/dev/null 2>&1 || true

left="$(find "$scratch" -mindepth 1 -maxdepth 1 | sort)"
if [ -n "$left" ]; then
  echo "FAIL: scripts/ci-config.test.sh left these behind in its temp directory:" >&2
  echo "$left" >&2
  exit 1
fi
echo "ok: scripts/ci-config.test.sh left nothing behind"
