#!/usr/bin/env bash
# SEC-1: the docs must never tell an operator to make the sign-in key
# readable by group or others, must create it with the uid the image runs
# as, and must write random key bytes under umask 077. Each checker takes
# file paths and prints one "file:line: reason" per violation (nothing when
# clean); the self-tests feed them fixtures so they cannot pass blindly.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass=0; fail=0

# is_key_word <word>: auth.key, any *.key, or a bare "key" (quotes/dirs ignored).
is_key_word() {
  local w="${1//[\"\']/}"
  w="${w##*/}"
  [[ "$w" == key || "$w" == *.key ]]
}

# bad_mode <mode>: succeeds if the mode grants group/other/all anything readable.
bad_mode() {
  local m="$1" clause who perm
  if [[ "$m" =~ ^[0-7]{3,4}$ ]]; then
    local g="${m: -2:1}" o="${m: -1}"
    [[ "$g" != 0 || "$o" != 0 ]]
    return
  fi
  local IFS=,
  for clause in $m; do
    if [[ "$clause" =~ ^([ugoa]*)([-+=])([rwxXst]*)$ ]]; then
      who="${BASH_REMATCH[1]}"; perm="${BASH_REMATCH[3]}"
      [[ "${BASH_REMATCH[2]}" == - ]] && continue
      if { [[ -z "$who" ]] || [[ "$who" == *[goa]* ]]; } && [[ "$perm" == *r* ]]; then
        return 0
      fi
    fi
  done
  return 1
}

check_chmod() {
  local f n line rest w mode words keyfile
  for f in "$@"; do
    n=0
    while IFS= read -r line || [ -n "$line" ]; do
      n=$((n + 1))
      [[ "$line" =~ (^|[^[:alnum:]_-])chmod[[:space:]](.*)$ ]] || continue
      rest="${BASH_REMATCH[2]}"
      rest="${rest%%[;&|#]*}"
      mode=""; keyfile=0
      read -ra words <<<"$rest"
      for w in "${words[@]}"; do
        [[ "$w" == -* && -z "$mode" ]] && continue
        if [ -z "$mode" ]; then mode="${w//[\"\']/}"; continue; fi
        if is_key_word "$w"; then keyfile=1; fi
      done
      if [ "$keyfile" = 1 ] && bad_mode "$mode"; then
        echo "$f:$n: key file made readable beyond owner: chmod $mode"
      fi
    done <"$f"
  done
}

check_chown_chmod() { # <dockerfile> <doc>...
  local df="$1" uid f
  shift
  uid="$(sed -n 's/^USER[[:space:]]\{1,\}\([0-9]\{1,\}\).*/\1/p' "$df" | tail -n 1)"
  if [ -z "$uid" ]; then echo "$df: no numeric USER line"; return; fi
  for f in "$@"; do
    grep -qF "chown $uid:$uid /key/auth.key" "$f" ||
      echo "$f: missing 'chown $uid:$uid /key/auth.key' (uid must match Dockerfile USER)"
    grep -qF 'chmod 400 /key/auth.key' "$f" ||
      echo "$f: missing 'chmod 400 /key/auth.key'"
  done
}

check_umask() {
  local f n line inblock umask_ok
  for f in "$@"; do
    n=0; inblock=0; umask_ok=0
    while IFS= read -r line || [ -n "$line" ]; do
      n=$((n + 1))
      if [[ "$line" =~ ^[[:space:]]*(\`\`\`|~~~) ]]; then
        inblock=$((1 - inblock)); umask_ok=0; continue
      fi
      if [[ "$line" =~ umask[[:space:]]+([0-7]+) ]]; then
        if [[ "${BASH_REMATCH[1]}" == 077 || "${BASH_REMATCH[1]}" == 0077 ]]; then
          [[ "$line" =~ umask[[:space:]]+0?077.*head[[:space:]]+-c ]] && continue
          umask_ok=1
        else
          umask_ok=0
        fi
      fi
      if [[ "$line" == *"head -c 32 /dev/urandom >"* ]]; then
        if [[ "$line" =~ umask[[:space:]]+0?077.*head ]]; then continue; fi
        if [ "$inblock" = 1 ] && [ "$umask_ok" = 1 ]; then continue; fi
        echo "$f:$n: key bytes written without umask 077"
      fi
    done <"$f"
  done
}

ok() { echo "ok   $1"; pass=$((pass + 1)); }
bad() { echo "FAIL $1"; fail=$((fail + 1)); }

want_clean() { if [ -z "$2" ]; then ok "$1"; else bad "$1"; fi; }
want_dirty() { if [ -n "$2" ]; then ok "$1"; else bad "$1"; fi; }

# fixture <name> <content...>: writes $work/<name>.md
fixture() { local p="$work/$1.md"; shift; printf '%s\n' "$@" >"$p"; echo "$p"; }

selftest() {
  local p out
  p="$(fixture k0444 '```' 'chmod 0444 ~/birdcage/auth.key' '```')"
  want_dirty "self: 0444 auth.key fails" "$(check_chmod "$p")"
  for m in 0440 644 444 g+r o+r a+r +r go+r u=rw,g=r; do
    p="$(fixture "m$m" "chmod $m ./key")"
    want_dirty "self: chmod $m key fails" "$(check_chmod "$p")"
  done
  p="$(fixture k0400 'chmod 0400 ~/birdcage/auth.key' 'chmod 400 /key/auth.key' 'chmod 0600 key' 'chmod u+r,go-r x.key')"
  out="$(check_chmod "$p")"
  want_clean "self: owner-only key modes pass" "$out"
  p="$(fixture ca 'chmod 0644 /var/lib/birdcage/ca/ca.pem')"
  out="$(check_chmod "$p")"
  want_clean "self: 0644 ca.pem passes" "$out"

  printf 'FROM x\nUSER 1000:1000\n' >"$work/Dockerfile"
  printf 'USER 1234:1234\n' >"$work/Dockerfile2"
  p="$(fixture good 'chown 1000:1000 /key/auth.key' 'chmod 400 /key/auth.key')"
  want_clean "self: chown/chmod present passes" "$(check_chown_chmod "$work/Dockerfile" "$p")"
  want_dirty "self: uid mismatch fails" "$(check_chown_chmod "$work/Dockerfile2" "$p")"
  p="$(fixture nochown 'chmod 400 /key/auth.key')"
  want_dirty "self: missing chown fails" "$(check_chown_chmod "$work/Dockerfile" "$p")"

  p="$(fixture u1 '```' 'head -c 32 /dev/urandom > key' '```')"
  want_dirty "self: urandom without umask fails" "$(check_umask "$p")"
  p="$(fixture u2 '```' 'umask 077' 'head -c 32 /dev/urandom > key' '```')"
  want_clean "self: umask earlier in block passes" "$(check_umask "$p")"
  p="$(fixture u3 '```' '(umask 077; head -c 32 /dev/urandom > key)' '```')"
  want_clean "self: wrapped umask passes" "$(check_umask "$p")"
  p="$(fixture u4 '```' 'umask 077' '```' '```' 'head -c 32 /dev/urandom > key' '```')"
  want_dirty "self: umask in other block fails" "$(check_umask "$p")"
}

selftest

cd "$repo_root"
docs=()
for f in README.md SECURITY.md; do [ -f "$f" ] && docs+=("$f"); done
if [ -d docs ]; then
  while IFS= read -r f; do docs+=("$f"); done < <(find docs -type f -name '*.md' | sort)
fi

run_check() { # <name> <output>
  if [ -z "$2" ]; then
    ok "$1"
  else
    bad "$1"
    while IFS= read -r l; do echo "       $l"; done <<<"$2"
  fi
}

run_check "1 no chmod grants group/other on a key file" "$(check_chmod "${docs[@]}")"
run_check "2 README and configuration.md chown/chmod the key in the volume" \
  "$(check_chown_chmod build/birdcage/Dockerfile README.md docs/configuration.md)"
run_check "3 key bytes written under umask 077" "$(check_umask "${docs[@]}")"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
