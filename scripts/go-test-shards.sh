#!/bin/sh
# Run the Go tests under -race in three go test runs and write one merged text
# coverage profile. Why (#296): one go test run of internal/store under -race
# no longer fits go test's 20-minute limit on the shared runner, and -timeout
# applies per run, so internal/store is split into two runs, each with its own
# 20 minutes.
#   (a) every package except internal/store
#   (b) internal/store without the shard
#   (c) internal/store, only the shard
# Usage: go-test-shards.sh <profile path>
# Env: QUARANTINE_FILE (default scripts/quarantine.txt) lists tests to skip;
#      COVERDIR, if set, is where binary coverage data goes (default: a
#      mktemp -d directory, removed on exit).
# Stops at the first failing run and exits with that run's status.
set -eu

[ $# -eq 1 ] || { echo "usage: $0 <profile path>" >&2; exit 2; }
profile=$1

# The slow internal/store tests. New slow store tests should be named or
# placed with this split in mind, so the two store runs stay about equal.
shard='^(TestB[0-9]|TestTS[0-9])'

quarantine=$(sh scripts/ci/quarantine-pattern.sh "${QUARANTINE_FILE:-scripts/quarantine.txt}")

if [ -n "${COVERDIR:-}" ]; then
  covdir=$COVERDIR
  mkdir -p "$covdir"
else
  covdir=$(mktemp -d)
  trap 'rm -rf "$covdir"' EXIT
fi
mkdir -p "$(dirname "$profile")"

# Every package but internal/store, as module paths. -buildvcs=false: the
# checkout belongs to root and test:go runs this as tester, so git refuses it.
others=$(go list -buildvcs=false ./... | grep -v '/internal/store$')

# Packages come first: go test ends its package list at the first flag it does
# not know, and -test.gocoverdir is one. $others is deliberately unquoted: one
# word per package.
if [ -n "$quarantine" ]; then
  # shellcheck disable=SC2086 # $others is split on purpose: one word per package
  go test $others -race -timeout=20m -skip "$quarantine" \
    -cover -test.gocoverdir="$covdir"
  go test ./internal/store -race -timeout=20m -skip "$quarantine|$shard" \
    -cover -test.gocoverdir="$covdir"
  go test ./internal/store -race -timeout=20m -run "$shard" -skip "$quarantine" \
    -cover -test.gocoverdir="$covdir"
else
  # shellcheck disable=SC2086 # $others is split on purpose: one word per package
  go test $others -race -timeout=20m \
    -cover -test.gocoverdir="$covdir"
  go test ./internal/store -race -timeout=20m -skip "$shard" \
    -cover -test.gocoverdir="$covdir"
  go test ./internal/store -race -timeout=20m -run "$shard" \
    -cover -test.gocoverdir="$covdir"
fi

go tool covdata textfmt -i="$covdir" -o "$profile"
