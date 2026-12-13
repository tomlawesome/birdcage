#!/bin/sh
# Which commit release:promote releases (issue #154). Prints its full sha
# on stdout; refuses, naming what it tried, when there is none or more
# than one.
#
# A validated build exists only for a commit that went through preview,
# published as <repository>:sha-<commit>. `main`'s head is either that
# commit itself (a fast-forward) or a merge of it into `main`. For a
# merge, the first parent is `main`'s previous tip and is never the
# release: an earlier fast-forward release leaves it with a build of its
# own, and picking it would promote the last release again. So the
# candidates are HEAD, then every parent after the first -- more than one
# only for an octopus merge, where two with a build is ambiguous and
# refused rather than guessed.
#
# The commit picked must also have HEAD's tree (#327): `main` never
# builds what ships, so the only thing worth proving on it is that its
# source is the source the promoted build came from. A merge whose tree
# differs (changed in the merge itself, or by the first parent) is
# refused, not re-tested; the fix is to promote through preview again.
#
# Usage: scripts/release-candidate.sh <repository>
#   run inside the checkout, with every parent of HEAD reachable.
set -eu

repo="${1:-}"
if [ -z "$repo" ]; then
  echo "usage: $0 <repository>" >&2
  exit 2
fi

has_build() {
  docker buildx imagetools inspect "${repo}:sha-$1" >/dev/null 2>&1
}

# Prints $1 if its tree is HEAD's tree; otherwise refuses, naming both.
release() {
  cand_tree="$(git rev-parse "$1^{tree}")"
  head_tree="$(git rev-parse "HEAD^{tree}")"
  if [ "$cand_tree" != "$head_tree" ]; then
    echo "the commit with a validated build, $1, has tree $cand_tree, but HEAD has tree $head_tree; refusing to release a build made from different source." >&2
    echo "Promote through preview again so main lands preview's tree exactly." >&2
    exit 1
  fi
  echo "$1"
  exit 0
}

# shellcheck disable=SC2046 # word-splitting the sha list is the point
set -- $(git rev-list --parents -n1 HEAD)
head="$1"
shift
if has_build "$head"; then
  release "$head"
fi

tried="$head"
found=""
count=0
if [ $# -gt 0 ]; then
  shift # the first parent: main's previous tip, never the release
fi
for parent in "$@"; do
  tried="$tried $parent"
  if has_build "$parent"; then
    found="$parent"
    count=$((count + 1))
  fi
done

if [ "$count" -eq 1 ]; then
  release "$found"
fi
if [ "$count" -gt 1 ]; then
  echo "more than one merged-in parent has a validated build; refusing to guess which to release: $tried" >&2
  exit 1
fi
echo "no validated build was published for any of: $tried" >&2
echo "A release can only promote a digest that went through preview." >&2
exit 1
