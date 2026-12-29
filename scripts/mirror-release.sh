#!/usr/bin/env bash
# Mirrors one release to the public registry in two phases, stage then
# switch (#235, audit findings P-R1 and P-R2), so a fault part-way leaves
# every public alias tag where it was.
#
# Usage: RELEASE_TAG=vX.Y.Z scripts/mirror-release.sh "<release repo>|<mirror repo>" ...
#
#   pass 1 (stage)  copy the version tag and its attestation tag, per image
#   pass 2 (check)  read the source's alias tag for every image, copying
#                   nothing, and require it to name the release's digest
#   pass 3 (switch) copy the alias tag for every image, requiring the
#                   digest copied to be the release's digest
#
# MIRROR_IMAGE overrides the copy script (tests use a fake).
# Exit 1: usage error, nothing called. Exit 2: a fault; the message names
# the image's repository.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
mirror="${MIRROR_IMAGE:-$here/mirror-image.sh}"
alias_tag=latest

usage() { printf 'mirror-release: %s\n' "$1" >&2; exit 1; }
die() { printf 'mirror-release: %s\n' "$1" >&2; exit 2; }

[ -n "${RELEASE_TAG:-}" ] || usage "RELEASE_TAG is required"
[ $# -ge 1 ] || usage "usage: mirror-release.sh <release repo>|<mirror repo> ..."

srcs=(); dsts=(); digs=()
for pair in "$@"; do
  src="${pair%%|*}"; dst="${pair#*|}"
  [ -n "$src" ] && [ -n "$dst" ] && [ "$src" != "$pair" ] && [[ "$dst" != *'|'* ]] ||
    usage "not a <release repo>|<mirror repo> pair: ${pair}"
  srcs+=("$src"); dsts+=("$dst")
done

# Pass 1: stage.
for i in "${!srcs[@]}"; do
  src="${srcs[$i]}"; dst="${dsts[$i]}"
  d="$("$mirror" "$src" "$RELEASE_TAG" "$dst")" ||
    die "${src}: could not mirror ${RELEASE_TAG}; no public ${alias_tag} was moved"
  "$mirror" "$src" "sha256-${d#sha256:}" "$dst" >/dev/null ||
    die "${src}: could not mirror the attestation tag; no public ${alias_tag} was moved"
  digs+=("$d")
done

# Pass 2: check, copying nothing.
for i in "${!srcs[@]}"; do
  src="${srcs[$i]}"
  r="$("$mirror" --resolve-only "$src" "$alias_tag")" ||
    die "${src}: could not resolve ${alias_tag}; no public ${alias_tag} was moved"
  [ "$r" = "${digs[$i]}" ] ||
    die "${src}: ${alias_tag} is ${r}, want ${RELEASE_TAG}'s ${digs[$i]}; no public ${alias_tag} was moved"
done

# Pass 3: switch. A fault here stops at once; the message names the
# images already moved, and a re-run finishes the rest (every copy is
# idempotent and passes 1 and 2 check again first).
moved="none"
for i in "${!srcs[@]}"; do
  src="${srcs[$i]}"; dst="${dsts[$i]}"
  r="$("$mirror" "$src" "$alias_tag" "$dst")" ||
    die "${src}: could not copy ${alias_tag} to ${dst}; already moved: ${moved}; re-run to finish"
  [ "$r" = "${digs[$i]}" ] ||
    die "${src}: ${dst}:${alias_tag} is ${r}, want ${RELEASE_TAG}'s ${digs[$i]}; already moved: ${moved}; re-run to finish"
  if [ "$moved" = "none" ]; then moved="$dst"; else moved="${moved}, ${dst}"; fi
done
