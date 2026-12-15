#!/usr/bin/env bash
# Tests for release-candidate.sh. No registry here: a fake `docker` on
# PATH answers "a build exists" for the shas listed in $work/built, and a
# scratch repository supplies the merge shapes `main` can have.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
script="$here/release-candidate.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass=0; fail=0

ok() { echo "ok   $1"; pass=$((pass + 1)); }
bad() { echo "FAIL $1"; shift; [ $# -gt 0 ] && printf '%s\n' "$*" | sed 's/^/       /'; fail=$((fail + 1)); }

mkdir -p "$work/bin"
cat > "$work/bin/docker" <<'EOF'
#!/bin/sh
# docker buildx imagetools inspect <repo>:sha-<commit>
sha="${4##*:sha-}"
grep -qx "$sha" "$BUILT"
EOF
chmod +x "$work/bin/docker"
export BUILT="$work/built"
export PATH="$work/bin:$PATH"

repo="$work/repo"
git init -q "$repo"
g() { git -C "$repo" -c user.email=t@example.invalid -c user.name=t "$@"; }
g commit -q --allow-empty -m p1
p1="$(g rev-parse HEAD)"
g checkout -q -b preview
g commit -q --allow-empty -m p2
p2="$(g rev-parse HEAD)"
g checkout -q -b side "$p1"
g commit -q --allow-empty -m p3
p3="$(g rev-parse HEAD)"

# run <built shas...> -- prints the script's stdout; status in $status.
run() {
  : > "$BUILT"
  for s in "$@"; do echo "$s" >> "$BUILT"; done
  set +e
  out="$(cd "$repo" && sh "$script" registry.example/birdcage 2>"$work/err")"
  status=$?
  set -e
}

g checkout -q -B main "$p2"
run "$p1" "$p2"
if [ "$status" -eq 0 ] && [ "$out" = "$p2" ]; then ok "fast-forward: HEAD itself"; else bad "fast-forward: HEAD itself" "status $status out $out"; fi

g checkout -q -B main "$p1"
g merge -q --no-ff -m merge preview
m="$(g rev-parse HEAD)"
run "$p1" "$p2"
if [ "$status" -eq 0 ] && [ "$out" = "$p2" ]; then ok "merge: the merged-in parent, not main's previous tip"; else bad "merge: the merged-in parent, not main's previous tip" "status $status out $out (p1 $p1, p2 $p2)"; fi

run "$p1"
if [ "$status" -ne 0 ] && grep -q "no validated build" "$work/err" && grep -q "$m $p2" "$work/err"; then ok "merge: main's previous tip alone is refused"; else bad "merge: main's previous tip alone is refused" "status $status out $out err $(cat "$work/err")"; fi

g checkout -q -B main "$p1"
g merge -q --no-ff -m octopus preview side 2>/dev/null
run "$p2"
if [ "$status" -eq 0 ] && [ "$out" = "$p2" ]; then ok "octopus: the one parent with a build"; else bad "octopus: the one parent with a build" "status $status out $out"; fi

run "$p2" "$p3"
if [ "$status" -ne 0 ] && grep -q "more than one" "$work/err"; then ok "octopus: two with a build is refused"; else bad "octopus: two with a build is refused" "status $status out $out"; fi

# Tree check (#327): the commit picked must have HEAD's tree id, so what is
# promoted is built from the source main holds. A merge that changes the tree
# is refused, naming both ids.
tree() { g rev-parse "$1^{tree}"; }

# 1. fast-forward onto a commit that has an anchor: accepted (same commit).
g checkout -q -B main "$p2"
run "$p2"
if [ "$status" -eq 0 ] && [ "$out" = "$p2" ]; then ok "tree: fast-forward, HEAD anchored, accepted"; else bad "tree: fast-forward, HEAD anchored, accepted" "status $status out $out"; fi

# 2. merge whose tree equals the anchored parent's tree: accepted.
g checkout -q -B main "$p1"
g merge -q --no-ff -m same-tree preview
if [ "$(tree HEAD)" = "$(tree "$p2")" ]; then
  run "$p1" "$p2"
  if [ "$status" -eq 0 ] && [ "$out" = "$p2" ]; then ok "tree: same-tree merge, prints the anchored parent"; else bad "tree: same-tree merge, prints the anchored parent" "status $status out $out"; fi
else
  bad "tree: same-tree merge, prints the anchored parent" "fixture: trees differ"
fi

# 3. merge whose tree differs from the anchored parent: refused, both ids named.
g checkout -q -B tp1 "$p1"
echo one > "$repo/f"; g add f; g commit -q -m f1
q1="$(g rev-parse HEAD)"
g checkout -q -B tpreview "$q1"
echo two > "$repo/f"; g add f; g commit -q -m f2
q2="$(g rev-parse HEAD)"
check_differs() { # $1 name; merge is on HEAD, q2 anchored
  head_tree="$(tree HEAD)"; anch_tree="$(tree "$q2")"
  run "$q1" "$q2"
  if [ "$head_tree" != "$anch_tree" ] && [ "$status" -ne 0 ] && grep -q "$head_tree" "$work/err" && grep -q "$anch_tree" "$work/err"; then
    ok "$1"
  else
    bad "$1" "status $status out $out head_tree $head_tree anchored_tree $anch_tree err $(cat "$work/err")"
  fi
}
# 3a. a file changed in the merge commit itself.
g checkout -q -B main "$q1"
g merge -q --no-ff --no-commit tpreview
echo three > "$repo/f"; g add f; g commit -q -m evil-merge
check_differs "tree: merge that changes a file itself is refused, both tree ids named"
# 3b. the first parent brought a change the anchored parent lacks.
g checkout -q -B main "$q1"
echo extra > "$repo/g"; g add g; g commit -q -m main-only
g merge -q --no-ff -m other-change tpreview
check_differs "tree: first parent's own change is refused, both tree ids named"

# 4. no parent has an anchor: still refused as before.
run
if [ "$status" -ne 0 ] && grep -q "no validated build" "$work/err"; then ok "tree: no anchor anywhere is still refused"; else bad "tree: no anchor anywhere is still refused" "status $status err $(cat "$work/err")"; fi

set +e
sh "$script" >/dev/null 2>&1
status=$?
set -e
if [ "$status" -eq 2 ]; then ok "no repository: usage"; else bad "no repository: usage" "status $status"; fi

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
