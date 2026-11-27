#!/usr/bin/env bash
# fixture-pull.sh <local-tag> <repo@digest> -- pull the private poisoner
# fixture image with the isolated runner's own read-only deploy token (#187,
# owner 99b). The runner's config.toml supplies FIXTURE_REG_USER and
# FIXTURE_REG_TOKEN; no CI variable does, so no other runner sees them. It
# fails closed when either is empty, before any docker call, and has no other
# credential to fall back to.
set -euo pipefail

[ $# -eq 2 ] || { echo "usage: fixture-pull.sh <local-tag> <repo@digest>" >&2; exit 2; }
tag="$1" ref="$2"
[ -n "${FIXTURE_REG_USER:-}" ] && [ -n "${FIXTURE_REG_TOKEN:-}" ] \
  || { echo "fixture-pull: the runner's fixture credentials are not set; refusing (this job runs only on the isolated runner)" >&2; exit 1; }
case "$ref" in */*@sha256:*) ;; *) echo "fixture-pull: $ref is not a repo@sha256 digest reference" >&2; exit 2 ;; esac
host="${ref%%/*}"

printf '%s' "$FIXTURE_REG_TOKEN" | docker login --username "$FIXTURE_REG_USER" --password-stdin "$host" >/dev/null \
  || { echo "fixture-pull: login to $host failed" >&2; exit 1; }
docker pull -q "$ref" >/dev/null || { echo "fixture-pull: pulling $ref failed" >&2; exit 1; }
docker tag "$ref" "$tag" || { echo "fixture-pull: tagging $ref as $tag failed" >&2; exit 1; }
echo "fixture-pull: $ref is present as $tag"
