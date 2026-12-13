#!/usr/bin/env bash
# Tests for ci-release-guard.py. A guard that cannot fail guards nothing,
# so every rule it enforces has a case here that proves it fires.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
guard="$here/ci-release-guard.py"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass=0; fail=0

# expect <want-exit> <name> <yaml> [needle]
# `needle`, when given, must appear somewhere in the guard's output -- this
# is how each rule's fixture proves the message names the offending job,
# not just that something failed.
expect() {
  local want="$1" name="$2" yaml="$3" needle="${4:-}" got=0 out ok=1
  printf '%s\n' "$yaml" > "$work/ci.yml"
  out="$(python3 "$guard" "$work/ci.yml" 2>&1)" || got=$?
  [ "$got" = "$want" ] || ok=0
  if [ -n "$needle" ] && ! grep -qF "$needle" <<<"$out"; then
    ok=0
  fi
  if [ "$ok" = 1 ]; then
    echo "ok   $name"; pass=$((pass + 1))
  else
    echo "FAIL $name: exit $got (want $want)$([ -n "$needle" ] && echo ", needle '$needle' missing")"
    echo "$out" | sed 's/^/       /'
    fail=$((fail + 1))
  fi
}

# A fixture that satisfies every rule: a release stage with a signer (tagged
# for the signing runner, not shipping, not verifying), a verifier, and a
# publisher, all interruptible and none allowed to fail.
good="stages: [build, test, release]
sign:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh
verify:
  stage: release
  interruptible: false
  script:
    - scripts/verify-validation-evidence.sh
publish:
  stage: release
  interruptible: false
  script:
    - scripts/publish-channel.sh"

expect 0 "a compliant release stage passes" "$good" "signed exactly once by sign"

# Rule 1: the release stage itself.
expect 1 "rule 1: release missing from stages: is caught" "stages: [build, test]
sign:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh" "release"

expect 1 "rule 1: a release stage with no job in it is caught" "stages: [build, test, release]
sign:
  stage: build
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh" "no job is in it"

# Rule 2: exactly one signer.
expect 1 "rule 2: no job calling attest-tested-image.sh is caught" "stages: [build, test, release]
verify:
  stage: release
  interruptible: false
  script:
    - scripts/verify-validation-evidence.sh" "no job calls scripts/attest-tested-image.sh"

expect 1 "rule 2: two jobs calling attest-tested-image.sh is caught" "stages: [build, test, release]
sign:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh
sign2:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh" "sign, sign2"

# Rule 3: the signer must carry the signing runner's tag.
expect 1 "rule 3: signer missing the birdcage-signing tag is caught" "stages: [build, test, release]
sign:
  stage: release
  interruptible: false
  script:
    - scripts/attest-tested-image.sh" "sign: calls scripts/attest-tested-image.sh but its \`tags:\` do not include"

# Rule 3, the other way round: the tag is what puts a job on the runner
# that mounts the key, so a second job wearing it -- in any stage -- could
# read the key while the signer check above still passes.
expect 1 "rule 3: a non-signer carrying the birdcage-signing tag is caught" "$good
leak:
  stage: test
  tags: [birdcage-signing]
  script:
    - cat /etc/birdcage-signing/cosign.key" "leak: carries the \`birdcage-signing\` tag but does not call"

# Rule 4: the signer must not also ship. Uses a raw docker push rather than
# publish-channel.sh/promote-release.sh, so this fixture does not also trip
# rule 6 below (which is about that pair specifically) -- each fixture
# should isolate the rule it is testing wherever the rules allow it.
expect 1 "rule 4: signer also running docker push is caught" "stages: [build, test, release]
sign:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh
    - docker push registry.example/birdcage:latest" "sign: signs the image with scripts/attest-tested-image.sh but also runs \`docker push\`"

# Rule 5: signing and verifying are different jobs by design.
expect 1 "rule 5: one job calling both attest and verify is caught" "stages: [build, test, release]
sign:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh
    - scripts/verify-validation-evidence.sh" "sign: calls both scripts/attest-tested-image.sh and scripts/verify-validation-evidence.sh"

# Rule 6: the converse of rule 4, phrased so the message names the shipping
# job. A job that calls both publish-channel.sh and attest-tested-image.sh
# is, by construction, also the sole signer calling a ship script -- so this
# fixture necessarily trips rule 4's message as well. That overlap is
# expected: the two rules describe the same wrong shape from each job's own
# point of view, and this test only asserts that rule 6's own wording (naming
# the job as the shipper) is present, not that it fires alone.
expect 1 "rule 6: a job that ships and signs is caught, naming the shipper" "stages: [build, test, release]
ship:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh
    - scripts/publish-channel.sh" "ship: ships the release but also calls scripts/attest-tested-image.sh"

# Rule 7: every release job must be interruptible: false.
expect 1 "rule 7: a release job without interruptible: false is caught" "stages: [build, test, release]
sign:
  stage: release
  tags: [birdcage-signing]
  script:
    - scripts/attest-tested-image.sh" "sign: is not \`interruptible: false\`"

# Rule 8: no release job may be allowed to fail.
expect 1 "rule 8: a release job with allow_failure: true is caught" "stages: [build, test, release]
sign:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  allow_failure: true
  script:
    - scripts/attest-tested-image.sh" "sign: allow_failure is true"

# #99: the single button that cuts a release is a manual job, and GitLab
# makes manual jobs allow_failure by default. Allowed there, and only
# there -- and checked in both places the two keys can sit, because the
# shape this project actually uses puts them inside `rules:`, where a
# job-level-only check would never have looked.
expect 0 "a manual release job may be allow_failure (job level)" "stages: [build, test, release]
sign:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh
promote:
  stage: release
  interruptible: false
  when: manual
  allow_failure: true
  script:
    - scripts/promote-release.sh"

expect 0 "a manual release job may be allow_failure (inside rules)" "stages: [build, test, release]
sign:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh
promote:
  stage: release
  interruptible: false
  rules:
    - if: '\$CI_COMMIT_BRANCH == \"main\"'
      when: manual
      allow_failure: true
  script:
    - scripts/promote-release.sh"

expect 1 "allow_failure inside rules without when: manual is caught" "stages: [build, test, release]
sign:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh
promote:
  stage: release
  interruptible: false
  rules:
    - if: '\$CI_COMMIT_BRANCH == \"main\"'
      allow_failure: true
  script:
    - scripts/promote-release.sh" "promote: allow_failure is true in rules[0]"

# A dot-prefixed template is never run on its own, so its shape cannot
# violate anything -- only real jobs are judged.
expect 0 "a dot-prefixed template is not judged" ".template: &template
  stage: release
  allow_failure: true
stages: [build, test, release]
sign:
  stage: release
  tags: [birdcage-signing]
  interruptible: false
  script:
    - scripts/attest-tested-image.sh"

got=0
out="$(python3 "$guard" "$work/does-not-exist.yml" 2>&1)" || got=$?
if [ "$got" = 2 ]; then
  echo "ok   a missing file fails red, not green"; pass=$((pass + 1))
else
  echo "FAIL a missing file fails red, not green: exit $got"
  echo "$out" | sed 's/^/       /'
  fail=$((fail + 1))
fi

expect 2 "unparseable YAML fails red, not green" 'stages: [release
  this is not: valid yaml: at all'

# Main-push check (#327): `--main-push` fails, naming each job, when any job
# other than the fast checks (rules from .fast_gate), the release jobs
# (release:promote, release:mirror-release, release:gitlab) and
# sync:mirror-to-github can run on a push to `main`. Exit 1 on offenders.
# A job is held back by a rule `if: $CI_PIPELINE_SOURCE == "push" &&
# $CI_COMMIT_BRANCH == "main"` with `when: never` that comes before any rule
# that would select it.
expect_main() { # <want-exit> <name> <yaml> [needle]
  local want="$1" name="$2" yaml="$3" needle="${4:-}" got=0 out ok=1
  printf '%s\n' "$yaml" > "$work/ci.yml"
  out="$(python3 "$guard" --main-push "$work/ci.yml" 2>&1)" || got=$?
  [ "$got" = "$want" ] || ok=0
  if [ -n "$needle" ] && ! grep -qF "$needle" <<<"$out"; then ok=0; fi
  if [ "$ok" = 1 ]; then
    echo "ok   $name"; pass=$((pass + 1))
  else
    echo "FAIL $name: exit $got (want $want)$([ -n "$needle" ] && echo ", needle '$needle' missing")"
    echo "$out" | sed 's/^/       /'
    fail=$((fail + 1))
  fi
}

mp_head="stages: [lint, test, release]
.fast_gate: &fast_gate
  rules:
    - if: \$CI_PIPELINE_SOURCE == \"merge_request_event\"
    - if: \$CI_COMMIT_BRANCH == \"main\"
.gate_open: &gate_open
  rules:
    - if: \$CI_PIPELINE_SOURCE == \"merge_request_event\"
    - if: \$CI_COMMIT_BRANCH == \"main\"
.gate_closed: &gate_closed
  rules:
    - if: '\$CI_PIPELINE_SOURCE == \"push\" && \$CI_COMMIT_BRANCH == \"main\"'
      when: never
    - if: \$CI_PIPELINE_SOURCE == \"merge_request_event\"
    - if: \$CI_COMMIT_BRANCH == \"main\"
secret-scan:
  stage: lint
  <<: *fast_gate
  script: [true]
release:promote:
  stage: release
  rules:
    - if: '\$CI_PIPELINE_SOURCE == \"push\" && \$CI_COMMIT_BRANCH == \"main\"'
      when: manual
  script: [true]
sync:mirror-to-github:
  stage: release
  rules:
    - if: '\$CI_COMMIT_BRANCH == \"main\"'
  script: [true]"

expect_main 0 "main-push: only fast, release and mirror jobs pass" "$mp_head
unit:
  stage: test
  <<: *gate_closed
  script: [true]"

expect_main 1 "main-push: a gate job with a main rule and no stop is named" "$mp_head
unit-open:
  stage: test
  <<: *gate_open
  script: [true]" "unit-open"

expect_main 1 "main-push: an inline dev/preview/main rule is named" "$mp_head
inline-rule:
  stage: test
  rules:
    - if: '\$CI_COMMIT_BRANCH == \"dev\" || \$CI_COMMIT_BRANCH == \"preview\" || \$CI_COMMIT_BRANCH == \"main\"'
  script: [true]" "inline-rule"

expect_main 1 "main-push: every offender is named, not only the first" "$mp_head
off-a:
  stage: test
  <<: *gate_open
  script: [true]
off-b:
  stage: test
  rules:
    - if: '\$CI_COMMIT_BRANCH == \"main\"'
  script: [true]" "off-b"

expect_main 0 "main-push: a job that never selects main passes" "$mp_head
dev-only:
  stage: test
  rules:
    - if: '\$CI_COMMIT_BRANCH == \"dev\"'
  script: [true]"

root="$(cd "$here/.." && pwd)"
got=0
out="$(python3 "$guard" --main-push "$root/.gitlab-ci.yml" 2>&1)" || got=$?
# Today everything runs on main, so this fails until .gitlab-ci.yml is
# changed (#327).
if [ "$got" = 0 ]; then
  echo "ok   main-push: the real .gitlab-ci.yml"; pass=$((pass + 1))
else
  echo "FAIL main-push: the real .gitlab-ci.yml must pass --main-push (exit $got)"
  echo "$out" | sed 's/^/       /' | head -20
  fail=$((fail + 1))
fi

echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
