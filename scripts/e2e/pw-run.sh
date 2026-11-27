#!/usr/bin/env bash
# pw-run.sh -- run a Playwright .cjs in the pinned Playwright image on the
# compose network (#258 PF4-F2, ruling fr1), without bind-mounting runner
# paths: they do not exist on a remote dind daemon. The script and the
# playwright npm modules are staged in a temporary directory, copied into a
# created container with `docker cp` (as persona.sh does for the conf), and
# the container is started attached; its exit code is the result.
#
#   pw-run.sh <container-name> <script.cjs> [args...]
#
#   E2E_NET        the compose network (required)
#   E2E_PW_IMAGE   the Playwright image (default: the pinned digest below)
#   E2E_PLAYWRIGHT a node_modules holding playwright and playwright-core
#                  (default: frontend/node_modules)
#
# Exit 2 when playwright is not installed there, before any docker call.
set -euo pipefail

[ "$#" -ge 2 ] || { echo "usage: pw-run.sh <container-name> <script.cjs> [args...]" >&2; exit 2; }
name="$1" script="$2"
shift 2
: "${E2E_NET:?E2E_NET is not set}"
PW_IMAGE="${E2E_PW_IMAGE:-mcr.microsoft.com/playwright:v1.65.1-noble@sha256:1507cbfc550a63a6b7396791ca4f00df17beb56342d2447b3f106c306f525579}"
PW_MODULES="${E2E_PLAYWRIGHT:-$(cd "$(dirname "$0")/../.." && pwd)/frontend/node_modules}"
if [ ! -d "$PW_MODULES/playwright" ]; then
  echo "pw-run: playwright is not installed at $PW_MODULES (run npm ci in frontend/, or set E2E_PLAYWRIGHT to a node_modules holding the playwright and playwright-core that frontend/package-lock.json pins, 1.65.1)" >&2
  exit 2
fi

stage="$(mktemp -d)"
cleanup() {
  rm -rf "$stage"
  docker rm --force "$name" >/dev/null 2>&1 || true
}
trap cleanup EXIT

mkdir "$stage/node_modules"
cp -RL "$PW_MODULES/playwright" "$PW_MODULES/playwright-core" "$stage/node_modules/"
cp "$script" "$stage/"

docker create --name "$name" --network "$E2E_NET" --user root \
  -e NODE_PATH=/shot/node_modules "$PW_IMAGE" \
  node "/shot/$(basename "$script")" "$@" >/dev/null
docker cp "$stage" "$name:/shot"
docker start -a "$name"
