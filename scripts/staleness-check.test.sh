#!/usr/bin/env bash
# Tests for staleness-check.py (#139). Fully offline: every case below
# passes --upstream, which replaces every network fetch, so no test here
# ever depends on this host's route to the internet.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
check="$here/staleness-check.py"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
# The inline python snippets make tempfile.mkdtemp() dirs and never remove
# them: keep those inside $work too (#302).
export TMPDIR="$work"
pass=0; fail=0

# A small, fixed manifest tree -- one pin per ecosystem this suite
# exercises, not every ecosystem staleness-check.py knows about. The
# scenarios below drive their pass/fail entirely through --upstream and
# supply-chain/staleness.yml, never by editing these files.
root="$work/repo"
mkdir -p "$root/frontend" "$root/build/opencanary" "$root/build/sample" "$root/supply-chain"

cat > "$root/go.mod" <<'EOF'
module test

go 1.21.0

require (
	github.com/tomlawesome/gauntlet v0.4.1
)
EOF

cat > "$root/frontend/package.json" <<'EOF'
{
  "devDependencies": {
    "widget": "^1.0.0"
  }
}
EOF

cat > "$root/frontend/package-lock.json" <<'EOF'
{
  "packages": {
    "node_modules/widget": { "version": "1.0.0" }
  }
}
EOF

cat > "$root/build/opencanary/requirements.txt" <<'EOF'
gadget==2.0.0
EOF

cat > "$root/build/sample/Dockerfile" <<'EOF'
FROM alpine:3.20
EOF

cat > "$root/.gitlab-ci.yml" <<'EOF'
variables:
  GOLANG_IMAGE: golang:1.21
  E2E_POISONER_FIXTURE_DIGEST: registry.example.test/group/poisoner@sha256:1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef
EOF

# The fixture:poisoner pin above, in one place so every scenario's
# default upstream_json() response (current, matching the pin at its
# only tag) and the dedicated fixture-tag scenarios further down agree
# on the URLs.
fixture_repo_url="https://registry.example.test/v2/group/poisoner"
fixture_pin_digest="sha256:1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef"

# The owner module in go.mod above is looked up on the Git host's tags
# API, never the Go proxy (ADR-0016 decision 1). Default response: its
# only tag is the pin, i.e. current.
owner_tags_url="https://api.github.com/repos/tomlawesome/gauntlet/tags?per_page=100"

# expect <want-exit> <name> <upstream-json> <staleness-yml> [--today VALUE]
expect() {
  local want="$1" name="$2" upstream_json="$3" staleness_yml="$4"
  shift 4
  local got=0 out
  printf '%s\n' "$upstream_json" > "$work/upstream.json"
  printf '%s\n' "$staleness_yml" > "$root/supply-chain/staleness.yml"
  out="$(python3 "$check" --root "$root" --upstream "$work/upstream.json" "$@" 2>&1)" || got=$?
  # must_contain, when set by the caller, is a row the table has to show
  # verbatim -- the exit code alone cannot tell "behind at 3.22" from
  # "behind at 3.21".
  if [ "$got" = "$want" ] && { [ -z "${must_contain:-}" ] || printf '%s' "$out" | grep -F -- "$must_contain" >/dev/null; }; then
    echo "ok   $name"; pass=$((pass + 1))
  else
    echo "FAIL $name: exit $got, want $want"; echo "$out" | sed 's/^/       /'
    fail=$((fail + 1))
  fi
}

# staleness-check.py finds the newest alpine:3.2x by probing Docker Hub's
# single-tag endpoint (.../tags/<tag>, 200 or 404) one release at a time
# from the pin, never by listing -- Docker Hub's own tag-listing endpoint
# refuses to page past its 1000th result, which a broad cross-major
# search hits in exactly the two repositories (node, python) with that
# many tags; see docker_hub_walk's docstring. So each scenario below is
# every probe that walk makes: the pin itself (3.20, confirmed to
# exist), then one number at a time upward until three consecutive
# misses (the walk's gap tolerance -- a family's numbers are not always
# contiguous, see the docstring), and 4.0 (the one-level-looser probe for
# the informational "newer line" note, always made, always a miss here).
alpine_current='{
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.20": "{}",
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.21": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.22": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.23": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.24": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/4.0": {"status": 404}
}'
alpine_behind='{
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.20": "{}",
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.21": "{}",
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.22": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.23": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.24": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.25": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/4.0": {"status": 404}
}'

# 3.21 never existed but 3.22 does: the shape that made the first live run
# call node:22-trixie current (no node:23-trixie, but 24, 25 and 26).
alpine_gap='{
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.20": "{}",
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.22": "{}",
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.21": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.23": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.24": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.25": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/3.26": {"status": 404},
  "https://hub.docker.com/v2/repositories/library/alpine/tags/4.0": {"status": 404}
}'

# upstream_json <alpine-probes-json> [drop-pypi (1 to omit it)] [fixture-override-json]
#
# The fixture-tag scenarios (fixture:poisoner, below) pass their own
# tags/list and/or manifest response as the third argument, which wins
# over the default (a single version tag matching the pin, i.e.
# "current") -- so every other scenario in this suite, which never
# touches that third argument, keeps seeing a current fixture row and
# is unaffected by it.
upstream_json() {
  local alpine_probes="$1" drop_pypi="${2:-0}" fixture_override="${3:-}"
  [ -n "$fixture_override" ] || fixture_override='{}'
  python3 - "$alpine_probes" "$drop_pypi" "$fixture_override" \
    "$fixture_repo_url" "$fixture_pin_digest" <<'PYEOF'
import json, sys
alpine_probes, drop_pypi, fixture_override, repo_url, pin_digest = sys.argv[1:6]
merged = {
    "https://go.dev/dl/?mode=json": json.dumps([{"version": "go1.21.0", "stable": True}]),
    "https://registry.npmjs.org/widget/latest": json.dumps({"version": "1.0.0"}),
    f"{repo_url}/tags/list": {"tags": ["v1.0.0"]},
    f"{repo_url}/manifests/v1.0.0": pin_digest,
    "https://api.github.com/repos/tomlawesome/gauntlet/tags?per_page=100": [{"name": "v0.4.1"}],
}
if drop_pypi != "1":
    merged["https://pypi.org/pypi/gadget/json"] = json.dumps({"info": {"version": "2.0.0"}})
merged.update(json.loads(alpine_probes))
merged.update(json.loads(fixture_override))
print(json.dumps(merged))
PYEOF
}

no_config="accepted: []
unchecked: []
alpine-branch: {}"

expect 0 "all current" "$(upstream_json "$alpine_current")" "$no_config"

expect 1 "one deliberately stale pin (image:alpine:3.20 behind)" \
  "$(upstream_json "$alpine_behind")" "$no_config"

must_contain='| image:alpine:3.20 | 3.20 | 3.22 | behind |' \
  expect 1 "a gap in the tag family does not hide the newer tag beyond it" \
  "$(upstream_json "$alpine_gap")" "$no_config"

accepted_far="accepted:
  - pin: \"image:alpine:3.20\"
    held-at: \"3.20\"
    reason: \"test fixture -- deliberately stale, accepted for the test\"
    review-by: \"2099-01-01\"
unchecked: []
alpine-branch: {}"

expect 0 "an accepted entry covers the stale pin" \
  "$(upstream_json "$alpine_behind")" "$accepted_far" --today 2026-01-01

expect 1 "the same accepted entry, but review-by is in the past" \
  "$(upstream_json "$alpine_behind")" "$accepted_far" --today 2099-06-01

# A URL missing from the fixture: drop the pypi entry entirely rather than
# reusing upstream_json, so the missing key is the only thing in play.
missing_url_upstream="$(upstream_json "$alpine_current" 1)"

expect 1 "a URL missing from --upstream is unverifiable" \
  "$missing_url_upstream" "$no_config"

unchecked_config="accepted: []
unchecked:
  - pin: \"pypi:gadget\"
    reason: \"test fixture -- deliberately unreachable, covered for the test\"
    review-by: \"2099-01-01\"
alpine-branch: {}"

expect 0 "an unchecked entry covers the unreachable pin" \
  "$missing_url_upstream" "$unchecked_config" --today 2026-01-01

# #215 D11: an unchecked: entry needs a review-by date, like a hold.
must_contain='unchecked entry expired on 2099-01-01' \
  expect 1 "an unchecked entry past its review-by excuses nothing" \
  "$missing_url_upstream" "$unchecked_config" --today 2099-06-01

unchecked_undated="accepted: []
unchecked:
  - pin: \"pypi:gadget\"
    reason: \"test fixture -- no review-by\"
alpine-branch: {}"
must_contain='unchecked entry has no review-by' \
  expect 1 "an unchecked entry without review-by excuses nothing" \
  "$missing_url_upstream" "$unchecked_undated"

# fixture:poisoner (#147): the private fixtures project publishes the
# poisoner fixture only under a version tag, never `latest`, so this
# check lists tags/list, picks the newest v-tag and HEADs its manifest.

# Several tags, only some of them version-shaped (v1.0.0, v1.2.0):
# "latest" and "dev" are ignored, v1.2.0 wins as newest, and its
# manifest digest matches the pin.
fixture_current="{
  \"$fixture_repo_url/tags/list\": {\"tags\": [\"v1.0.0\", \"v1.2.0\", \"latest\", \"dev\"]},
  \"$fixture_repo_url/manifests/v1.2.0\": \"$fixture_pin_digest\"
}"

must_contain='| fixture:poisoner | '"$fixture_pin_digest"' | v1.2.0 | current |' \
  expect 0 "fixture pin matches the newest version tag's digest -- current" \
  "$(upstream_json "$alpine_current" 0 "$fixture_current")" "$no_config"

# Same single v1.0.0 tag as the suite's default, but its manifest
# digest has moved on from the pin.
fixture_behind="{
  \"$fixture_repo_url/manifests/v1.0.0\": \"sha256:fedcba0987654321fedcba0987654321fedcba0987654321fedcba0987654321\"
}"

must_contain='| fixture:poisoner | '"$fixture_pin_digest"' | v1.0.0 | behind |' \
  expect 1 "fixture pin no longer matches the newest tag's digest -- behind" \
  "$(upstream_json "$alpine_current" 0 "$fixture_behind")" "$no_config"

# The real pin names its registry as $CI_REGISTRY (#192): expanded from
# the environment, as GitLab does in the job; unverifiable when unset.
cp "$root/.gitlab-ci.yml" "$work/ci.yml.orig"
sed -i 's|registry\.example\.test/group/poisoner@|$CI_REGISTRY/group/poisoner@|' "$root/.gitlab-ci.yml"
must_contain='| fixture:poisoner | '"$fixture_pin_digest"' | v1.2.0 | current |' \
CI_REGISTRY=registry.example.test \
  expect 0 "fixture pin written as \$CI_REGISTRY expands from the environment -- current" \
  "$(upstream_json "$alpine_current" 0 "$fixture_current")" "$no_config"
must_contain='CI_REGISTRY not set' \
CI_REGISTRY= \
  expect 1 "fixture pin written as \$CI_REGISTRY with CI_REGISTRY unset -- unverifiable" \
  "$(upstream_json "$alpine_current" 0 "$fixture_current")" "$no_config"
cp "$work/ci.yml.orig" "$root/.gitlab-ci.yml"

# No tag in the repository parses as a version at all.
fixture_no_version_tags="{
  \"$fixture_repo_url/tags/list\": {\"tags\": [\"latest\", \"dev\"]}
}"

expect 1 "no version tag among the fixture repository's tags -- unverifiable" \
  "$(upstream_json "$alpine_current" 0 "$fixture_no_version_tags")" "$no_config"

# tags/list itself 404s.
fixture_tags_404="{
  \"$fixture_repo_url/tags/list\": {\"status\": 404}
}"

expect 1 "fixture tags/list 404s -- unverifiable" \
  "$(upstream_json "$alpine_current" 0 "$fixture_tags_404")" "$no_config"

# Owner modules (github.com/tomlawesome/*) -- ADR-0016 decision 1: a lookup
# through proxy.golang.org publishes the version for good, so the script
# reads GitHub's tags API instead. The default fixture above is the
# "current" case (tag v0.4.1 == pin).
must_contain='| gomod:github.com/tomlawesome/gauntlet | v0.4.1 | v0.4.1 | current |' \
  expect 0 "owner module at the newest GitHub tag -- current" \
  "$(upstream_json "$alpine_current")" "$no_config"

owner_behind="{
  \"$owner_tags_url\": [{\"name\": \"v0.4.1\"}, {\"name\": \"v0.5.0\"}, {\"name\": \"v0.4.9\"}]
}"

must_contain='| gomod:github.com/tomlawesome/gauntlet | v0.4.1 | v0.5.0 | behind |' \
  expect 1 "owner module behind the newest GitHub tag -- behind" \
  "$(upstream_json "$alpine_current" 0 "$owner_behind")" "$no_config"

# Non-semver tags (and a partial vX.Y) are ignored, even where they would
# sort above the real newest tag.
owner_junk_tags="{
  \"$owner_tags_url\": [{\"name\": \"v0.4.1\"}, {\"name\": \"v9.9\"}, {\"name\": \"latest\"}, {\"name\": \"v0.9.0-rc1\"}, {\"name\": \"release-99.0.0\"}]
}"

must_contain='| gomod:github.com/tomlawesome/gauntlet | v0.4.1 | v0.4.1 | current |' \
  expect 0 "owner module: non-semver tags are ignored" \
  "$(upstream_json "$alpine_current" 0 "$owner_junk_tags")" "$no_config"

# The fake fetcher records every URL requested. Drives check_go_modules
# directly (go.mod: an owner module, plus a subpackage `go install` of
# one owner module and a /v2 module in .gitlab-ci.yml) and asserts the
# proxy is never asked about any owner module, and that the proxy helpers
# themselves refuse one.
mkdir -p "$work/owner" && cp "$root/go.mod" "$work/owner/go.mod"
cat > "$work/owner/.gitlab-ci.yml" <<'CIEOF'
script:
  - go install github.com/tomlawesome/gauntlet/cmd/gauntlet@v0.4.1
  - go install github.com/tomlawesome/other/v2@v2.0.0
CIEOF
if python3 - "$check" "$work/owner" <<'PYEOF'
import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
sc = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sc)

class Recording:
    def __init__(self):
        self.urls = []
    def get(self, url, headers=None):
        self.urls.append(url)
        if url == "https://api.github.com/repos/tomlawesome/gauntlet/tags?per_page=100":
            return True, json.dumps([{"name": "v0.4.1"}, {"name": "v0.5.0"}, {"name": "v2.0.0"}]).encode(), None
        if url == "https://api.github.com/repos/tomlawesome/other/tags?per_page=100":
            return True, json.dumps([{"name": "v1.9.0"}, {"name": "v2.0.0"}, {"name": "v2.1.0"}, {"name": "v3.0.0"}]).encode(), None
        return False, None, "unexpected URL: " + url

f = Recording()
rows = {r.id: r for r in sc.check_go_modules(sys.argv[2], f)}
bad = [u for u in f.urls if "proxy.golang.org" in u or "sum.golang.org" in u]
assert not bad, f"owner module reached the Go proxy: {bad}"
assert f.urls, "no URL requested at all"
g = rows["gomod:github.com/tomlawesome/gauntlet"]
assert (g.latest, g.status) == ("v0.5.0", "behind"), (g.latest, g.status)
o = rows["gomod:github.com/tomlawesome/other/v2"]
assert (o.latest, o.status) == ("v2.1.0", "behind"), (o.latest, o.status)

for name in ("go_proxy_latest", "go_proxy_version_list"):
    f2 = Recording()
    for mod in ("github.com/tomlawesome/gauntlet", "github.com/TomLawesome/gauntlet/cmd/x"):
        try:
            getattr(sc, name)(f2, mod)
        except RuntimeError:
            pass
        else:
            raise AssertionError(f"{name} accepted owner module {mod}")
    assert not f2.urls, f"{name} requested {f2.urls}"
# A look-alike is not an owner module.
assert not sc.is_owner_module("github.com/tomlawesomeness/x")
assert not sc.is_owner_module("github.com/tomlawesome")
PYEOF
then echo "ok   owner modules never reach the Go proxy (recorded URLs, helpers refuse)"; pass=$((pass + 1))
else echo "FAIL owner modules never reach the Go proxy"; fail=$((fail + 1)); fi

# image_ci_vars reads plain Docker Hub names (what .gitlab-ci.yml uses now),
# the Docker Hub cache prefix, and skips ghcr.io / mcr.microsoft.com names
# given through $CI_IMAGE_CACHE_GHCR / _MCR (not Docker Hub images, ai/agent-infra#65).
got="$(python3 - "$check" <<'PY'
import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
mod = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mod)
print(json.dumps(mod.image_ci_vars({"variables": {
    "NODE_IMAGE": "node:26-trixie",
    "ALPINE_IMAGE": "library/alpine:3.24",
    "CACHED_IMAGE": "${CI_IMAGE_CACHE_DOCKERHUB}/library/postgres:18-alpine",
    "CACHED2_IMAGE": "$CI_IMAGE_CACHE_DOCKERHUB/debian:trixie-slim",
    "GHCR_IMAGE": "$CI_IMAGE_CACHE_GHCR/owner/tool:1.0",
    "MCR_IMAGE": "$CI_IMAGE_CACHE_MCR/playwright:v1",
    "GOLANG_IMAGE": "golang:1.27.3",
}}), sort_keys=True))
PY
)"
want='{"ALPINE_IMAGE": "alpine:3.24", "CACHED2_IMAGE": "debian:trixie-slim", "CACHED_IMAGE": "postgres:18-alpine", "NODE_IMAGE": "node:26-trixie"}'
if [ "$got" = "$want" ]; then
  pass=$((pass + 1)); echo "ok   image_ci_vars: plain names and cache prefixes"
else
  fail=$((fail + 1)); echo "FAIL image_ci_vars: got $got"
fi

# Digest-pinned image refs (#226). Own root holding only a .gitlab-ci.yml,
# own --upstream (Docker Hub single-tag probes only), so nothing here can
# reach the network, the Go proxy included.
d_root="$work/digest-repo"
mkdir -p "$d_root/supply-chain"
d1="sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
d2="sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
d3="sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
cat > "$d_root/.gitlab-ci.yml" <<YML
variables:
  DOCKER_CLI_IMAGE: docker:29.6.2-cli@$d1
  DIGEST_ONLY_IMAGE: busybox@$d3
  NODE_IMAGE: node:26-trixie

.dind_service:
  services:
    - name: \${CI_IMAGE_CACHE_DOCKERHUB}/library/docker:29.6.2-dind@$d2
      alias: docker
YML
printf 'accepted: []\nunchecked: []\nalpine-branch: {}\n' > "$d_root/supply-chain/staleness.yml"
python3 - > "$work/digest-upstream.json" <<'PYEOF'
import json
hub = "https://hub.docker.com/v2/repositories/library"
m = {}
for suffix in ("-cli", "-dind"):
    m[f"{hub}/docker/tags/29.6.2{suffix}"] = "{}"
    for tag in ("29.6.3", "29.6.4", "29.6.5", "29.6.6", "29.7.0"):
        m[f"{hub}/docker/tags/{tag}{suffix}"] = {"status": 404}
m[f"{hub}/node/tags/26-trixie"] = "{}"
for n in (27, 28, 29, 30):
    m[f"{hub}/node/tags/{n}-trixie"] = {"status": 404}
print(json.dumps(m))
PYEOF
digest_out="$(python3 "$check" --root "$d_root" --upstream "$work/digest-upstream.json" 2>&1 || true)"

# row_has <name> <row-prefix> [must-also-contain...]: the first output line
# containing the prefix has to contain every further string.
row_has() {
  local name="$1" prefix="$2" row ok=1 want
  shift 2
  row="$(printf '%s\n' "$digest_out" | grep -F -- "$prefix" | head -1 || true)"
  [ -n "$row" ] || ok=0
  for want in "$@"; do printf '%s' "$row" | grep -F -- "$want" >/dev/null || ok=0; done
  if [ "$ok" = 1 ]; then echo "ok   $name"; pass=$((pass + 1))
  else echo "FAIL $name"; echo "       row: ${row:-<none>}"; fail=$((fail + 1)); fi
}

row_has "digest pin: CI variable name:tag@digest gives a docker / 29.6.2-cli row, digest kept" \
  "| image:docker:29.6.2-cli |" "$d1"
row_has "digest pin: services: entry name:tag@digest gives a docker / 29.6.2-dind row, digest kept" \
  "| image:docker:29.6.2-dind |" "$d2"
row_has "digest pin: name@digest with no tag is a floating row noted as pinned by digest only" \
  "| image:busybox |" "floating" "pinned by digest only" "$d3"
row_has "plain name:tag still parses (node:26-trixie)" \
  "| image:node:26-trixie |" "| 26-trixie |"

# ---------------------------------------------------------------------------
# #215: --json rows, --deadline, --timeout, fuzzy apk pins, lapsed holds,
# release dates and the credential flag the release-readiness check reads.
# ---------------------------------------------------------------------------
json_ok() { # name python-assertions (j = parsed --json output, rows = by id)
  local name="$1" body="$2"
  if python3 - "$work/rows.json" "$body" <<'PYEOF'
import json, sys
j = json.load(open(sys.argv[1]))
rows = {r["id"]: r for r in j["rows"]}
exec(sys.argv[2])
PYEOF
  then echo "ok   $name"; pass=$((pass + 1))
  else echo "FAIL $name"; sed 's/^/       /' "$work/rows.json" 2>/dev/null || true; fail=$((fail + 1)); fi
}

# A behind pin whose newer tag carries its push date, and a hold on it that
# expired: the row says when the newer version came out and why the hold
# no longer applies.
alpine_behind_dated="$(python3 - "$(upstream_json "$alpine_behind")" <<'PYEOF'
import json, sys
m = json.loads(sys.argv[1])
m["https://hub.docker.com/v2/repositories/library/alpine/tags/3.21"] = json.dumps(
    {"name": "3.21", "tag_last_pushed": "2026-11-10T08:00:00Z"})
print(json.dumps(m))
PYEOF
)"
printf '%s\n' "$alpine_behind_dated" > "$work/upstream.json"
printf '%s\n' "$accepted_far" > "$root/supply-chain/staleness.yml"
python3 "$check" --root "$root" --upstream "$work/upstream.json" --today 2099-06-01 \
  --json "$work/rows.json" > /dev/null 2>&1 || true
# #215 review (63831, decided): Docker Hub's tag date moves on every rebuild of
# an official image, so it is never trusted for the cooldown: a behind image
# row carries no `released`, and a newer image version always counts as newer.
json_ok "--json: a Docker Hub behind row carries NO release date (not trusted for the cooldown)" '
r = rows["image:alpine:3.20"]
assert (r["status"], r["latest"]) == ("behind", "3.21"), r
assert "released" not in r, "Docker Hub tag date must not be reported as a release date: " + repr(r)'
json_ok "--json: an expired hold is named, with its review-by date" '
r = rows["image:alpine:3.20"]
assert r["hold"]["lapsed"] == "expired" and r["hold"]["review_by"] == "2099-01-01", r
assert "hold expired on 2099-01-01" in r["note"], r'
json_ok "--json: current rows carry id, pinned, latest, status, note" '
r = rows["npm:widget"]
assert set(r) >= {"id", "pinned", "latest", "status", "note"} and r["status"] == "current", r
assert "released" not in r and "hold" not in r, r'

held_at_other="accepted:
  - pin: \"image:alpine:3.20\"
    held-at: \"3.19\"
    reason: \"test fixture -- held at another tag\"
    review-by: \"2099-01-01\"
unchecked: []
alpine-branch: {}"
printf '%s\n' "$held_at_other" > "$root/supply-chain/staleness.yml"
python3 "$check" --root "$root" --upstream "$work/upstream.json" --today 2026-01-01 \
  --json "$work/rows.json" > /dev/null 2>&1 || true
json_ok "--json: a hold for another held-at is named as not applying" '
r = rows["image:alpine:3.20"]
assert r["status"] == "behind" and r["hold"]["lapsed"] == "held-at-differs", r'

# The fixture digest row without registry credentials (a real run, so no
# --upstream for that row): unverifiable only for a missing credential.
cred_root="$work/cred-repo"; mkdir -p "$cred_root/supply-chain"
printf 'variables:\n  E2E_POISONER_FIXTURE_DIGEST: registry.example.test/group/poisoner@%s\n' \
  "$fixture_pin_digest" > "$cred_root/.gitlab-ci.yml"
printf 'accepted: []\nunchecked: []\nalpine-branch: {}\n' > "$cred_root/supply-chain/staleness.yml"
(unset CI_REGISTRY_USER CI_REGISTRY_PASSWORD
 python3 "$check" --root "$cred_root" --json "$work/rows.json" > /dev/null 2>&1) || true
json_ok "--json: a row unverifiable for a missing CI credential says so" '
r = rows["fixture:poisoner"]
assert r["status"] == "unverifiable" and r.get("credential_missing") is True, r'

# --deadline cuts a slow run short: each npm/pypi answer takes 1.5 s, the
# run may take 2 s, so the second slow lookup is "deadline reached" and
# its row unverifiable -- and the run ends well inside the time a full
# wait would take.
slow_upstream="$(python3 - "$(upstream_json "$alpine_current")" <<'PYEOF'
import json, sys
m = json.loads(sys.argv[1])
for url in ("https://registry.npmjs.org/widget/latest", "https://pypi.org/pypi/gadget/json"):
    m[url] = {"delay": 1.5, "body": m[url]}
print(json.dumps(m))
PYEOF
)"
printf '%s\n' "$slow_upstream" > "$work/upstream.json"
printf '%s\n' "$no_config" > "$root/supply-chain/staleness.yml"
# A fake clock (#342): time.monotonic() and time.sleep() are replaced, a sleep
# only moves the fake time forward, so the case never depends on how fast
# this machine is. npm's 1.5 s answer fits; pypi's would pass the 2 s
# deadline, so the run sleeps the 0.5 s left and gives up: 2.0 s of fake
# time, never more.
code=0; python3 -I - "$check" "$root" "$work/upstream.json" "$work/rows.json" \
  "$work/clock.txt" > /dev/null 2>&1 <<'PYEOF' || code=$?
import importlib.util, sys, time
now = [1000.0]
time.monotonic = lambda: now[0]
time.sleep = lambda s: now.__setitem__(0, now[0] + s)
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
code = sc.main(["staleness-check", "--root", sys.argv[2], "--upstream", sys.argv[3],
                "--deadline", "2", "--json", sys.argv[4]])
open(sys.argv[5], "w").write("%.3f" % (now[0] - 1000.0))
sys.exit(code)
PYEOF
took="$(cat "$work/clock.txt" 2>/dev/null || echo missing)"
json_ok "--deadline: the lookup after the deadline is unverifiable, deadline reached" '
assert rows["npm:widget"]["status"] == "current", rows["npm:widget"]
r = rows["pypi:gadget"]
assert r["status"] == "unverifiable" and "deadline reached" in r["note"], r'
if [ "$code" = 1 ] && python3 -c 'import sys; sys.exit(0 if 0 < float(sys.argv[1]) <= 2.0 + 1e-6 else 1)' "$took" 2>/dev/null
then echo "ok   --deadline: exit 1, ${took}s of fake time (never past the 2 s deadline)"; pass=$((pass + 1))
else echo "FAIL --deadline: exit $code after ${took}s of fake time (want 1, within 2s)"; fail=$((fail + 1)); fi

code=0; python3 "$check" --root "$root" --upstream "$work/upstream.json" --deadline 0 > /dev/null 2>&1 || code=$?
if [ "$code" = 2 ]; then echo "ok   --deadline 0 is a usage error"; pass=$((pass + 1))
else echo "FAIL --deadline 0: exit $code (want 2)"; fail=$((fail + 1)); fi

# Unit level: fuzzy `~=` apk pins (git~=2.54 produced no row before #215),
# the Dockerfile on each apk row, --timeout reaching urlopen, the Git-host
# tag for a Go module's release date (never the proxy), and the
# per-ecosystem date readers.
apk_root="$work/apk-repo"; mkdir -p "$apk_root/build/x" "$apk_root/build/y"
cat > "$apk_root/build/x/Dockerfile" <<'EOF'
FROM alpine:3.24
RUN apk add --no-cache git~=2.54 \
    curl=8.17.0-r0 jq~=1.7
EOF
cat > "$apk_root/build/y/Dockerfile" <<'EOF'
FROM golang:1.27.4-alpine AS backend
RUN apk add --no-cache git~=2.5
EOF
if python3 - "$check" "$apk_root" <<'PYEOF'
import importlib.util, io, json, sys, tarfile
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
sc = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sc)

def apkindex(entries):
    text = "".join(f"P:{n}\nV:{v}\n\n" for n, v in entries).encode()
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as tf:
        info = tarfile.TarInfo("APKINDEX"); info.size = len(text)
        tf.addfile(info, io.BytesIO(text))
    return buf.getvalue()

index = apkindex([("git", "2.54.1-r0"), ("curl", "8.17.0-r1"), ("jq", "1.70-r0")])

class F:
    fixture = None
    def get(self, url, headers=None):
        if url.endswith("/main/x86_64/APKINDEX.tar.gz"):
            return True, index, None
        return False, None, "HTTP 404"

rows = {(r.file, r.id): r for r in sc.check_apk(sys.argv[2], F(), {"build/y/Dockerfile": "v3.24"})}
g = rows[("build/x/Dockerfile", "apk:git")]
assert (g.pinned, g.latest, g.status) == ("~=2.54", "2.54.1-r0", "current"), vars(g)
c = rows[("build/x/Dockerfile", "apk:curl")]
assert (c.pinned, c.status) == ("8.17.0-r0", "behind"), vars(c)
j = rows[("build/x/Dockerfile", "apk:jq")]
assert j.status == "behind", "1.7 must not fuzzy-match 1.70: " + repr(vars(j))
y = rows[("build/y/Dockerfile", "apk:git")]
assert y.status == "behind", "2.5 must not fuzzy-match 2.54.1: " + repr(vars(y))
assert g.as_json()["file"] == "build/x/Dockerfile"

# --timeout reaches every real call.
sc._LIMITS["timeout"] = 7.0
assert sc._call_timeout() == 7.0
import time
sc._LIMITS["deadline_at"] = time.monotonic() + 3
assert sc._call_timeout() <= 3.0
sc._LIMITS["deadline_at"] = time.monotonic() - 1
try:
    sc._call_timeout()
except sc.DeadlineReached:
    pass
else:
    raise AssertionError("no DeadlineReached after the deadline")
assert sc._fetch_with_retry("https://example.invalid/x", {}) == (False, None, "deadline reached")
sc._LIMITS["deadline_at"] = None

# Release dates come from the Git host for Go modules, never the proxy.
assert sc.go_module_git_tag("github.com/a/b", "v1.2.3") == ("github_commit", "a/b", "v1.2.3")
assert sc.go_module_git_tag("github.com/a/b/v2", "v2.0.1") == ("github_commit", "a/b", "v2.0.1")
assert sc.go_module_git_tag("github.com/a/b/sub", "v0.3.0") == ("github_commit", "a/b", "sub/v0.3.0")
assert sc.go_module_git_tag("golang.org/x/net", "v0.40.0") == ("github_commit", "golang/net", "v0.40.0")
assert sc.go_module_git_tag("go.example.invalid/m", "v1.0.0") is None

class D:
    fixture = None
    def __init__(self): self.urls = []
    def get(self, url, headers=None):
        self.urls.append(url)
        bodies = {
            "https://api.github.com/repos/a/b/commits/sub%2Fv0.3.0":
                {"commit": {"committer": {"date": "2026-11-01T00:00:00Z"}}},
            "https://registry.npmjs.org/w": {"time": {"2.0.0": "2026-10-02T03:04:05.000Z"}},
            "https://api.github.com/repos/s/c/releases/latest": {"published_at": "2026-09-09T00:00:00Z"},
        }
        if url in bodies:
            return True, json.dumps(bodies[url]).encode(), None
        return False, None, "HTTP 404"
d = D()
assert sc.release_date(d, ("github_commit", "a/b", "sub/v0.3.0")).startswith("2026-11-01")
assert sc.release_date(d, ("npm", "w", "2.0.0")).startswith("2026-10-02")
assert sc.release_date(d, ("github_release", "s/c")).startswith("2026-09-09")
assert sc.release_date(d, ("github_commit", "a/b", "v9.9.9")) is None
assert sc.release_date(d, ("value", "2026-01-01T00:00:00Z")) == "2026-01-01T00:00:00Z"
assert not [u for u in d.urls if "proxy.golang.org" in u]
PYEOF
then echo "ok   fuzzy apk pins, apk row files, time limits, Git-host release dates"; pass=$((pass + 1))
else echo "FAIL fuzzy apk pins, apk row files, time limits, Git-host release dates"; fail=$((fail + 1)); fi

# ---------------------------------------------------------------------------
# #215 review (63831): independent checks of the staleness features against
# spec 2.3 and owner answers 42c / 49b, and the Low hardening items.
# ---------------------------------------------------------------------------

# Release dates, 49b: the pin is behind if ANY newer version is 14+ days old,
# so a row's `released` is the date of the OLDEST version newer than the pin
# (the date from which the pin has counted as behind). A newer version with
# no date makes the row undated, and undated counts as old.
cd_root="$work/cooldown-repo"; mkdir -p "$cd_root/frontend" "$cd_root/build/opencanary" "$cd_root/supply-chain"
cp "$root/frontend/package.json" "$root/frontend/package-lock.json" "$cd_root/frontend/"
cp "$root/build/opencanary/requirements.txt" "$cd_root/build/opencanary/"
printf 'accepted: []\nunchecked: []\nalpine-branch: {}\n' > "$cd_root/supply-chain/staleness.yml"
dated_upstream() { # npm-time-json pypi-releases-json -> upstream file
  python3 - "$1" "$2" > "$work/dated.json" <<'PYEOF'
import json, sys
npm_time, pypi_releases = json.loads(sys.argv[1]), json.loads(sys.argv[2])
newest_npm = max(npm_time, key=lambda v: tuple(int(x) for x in v.split(".")))
newest_pypi = max(pypi_releases, key=lambda v: tuple(int(x) for x in v.split(".")))
print(json.dumps({
  "https://registry.npmjs.org/widget/latest": json.dumps({"version": newest_npm}),
  "https://registry.npmjs.org/widget": json.dumps({"time": npm_time}),
  "https://pypi.org/pypi/gadget/json": json.dumps({
      "info": {"version": newest_pypi},
      "urls": [{"upload_time_iso_8601": pypi_releases[newest_pypi][0]["upload_time_iso_8601"]}],
      "releases": pypi_releases}),
}))
PYEOF
}
run_dated() { python3 "$check" --root "$cd_root" --upstream "$work/dated.json" --json "$work/rows.json" >/dev/null 2>&1 || true; }
up() { printf '[{"upload_time_iso_8601":"%s"}]' "$1"; }

dated_upstream '{"1.0.0":"2025-01-01T00:00:00Z","1.1.0":"2026-10-01T00:00:00Z","1.2.0":"2026-11-15T00:00:00Z"}' \
  "{\"2.0.0\":$(up 2025-01-01T00:00:00Z),\"2.1.0\":$(up 2026-10-02T00:00:00Z),\"2.2.0\":$(up 2026-11-16T00:00:00Z)}"
run_dated
json_ok "released (npm): the OLDEST newer version's date, not the latest's (49b: any newer version 14+ days old)" '
r = rows["npm:widget"]
assert (r["status"], r["latest"]) == ("behind", "1.2.0"), r
assert r.get("released", "").startswith("2026-10-01"), r'
json_ok "released (pypi): the OLDEST newer version's date, not the latest's" '
r = rows["pypi:gadget"]
assert (r["status"], r["latest"]) == ("behind", "2.2.0"), r
assert r.get("released", "").startswith("2026-10-02"), r'

dated_upstream '{"1.0.0":"2025-01-01T00:00:00Z","1.1.0":"2026-11-10T00:00:00Z","1.2.0":"2026-11-15T00:00:00Z"}' \
  "{\"2.0.0\":$(up 2025-01-01T00:00:00Z),\"2.2.0\":$(up 2026-11-16T00:00:00Z)}"
run_dated
json_ok "released: when every newer version is young the row's date is the oldest of them" '
assert rows["npm:widget"]["released"].startswith("2026-11-10"), rows["npm:widget"]
assert rows["pypi:gadget"]["released"].startswith("2026-11-16"), rows["pypi:gadget"]'

dated_upstream '{"1.0.0":"2025-01-01T00:00:00Z","1.2.0":"2026-11-15T00:00:00Z"}' \
  "{\"2.0.0\":$(up 2025-01-01T00:00:00Z),\"2.2.0\":$(up 2026-11-16T00:00:00Z)}"
python3 - "$work/dated.json" <<'PYEOF'
import json, sys
p = sys.argv[1]; m = json.load(open(p))
d = json.loads(m["https://registry.npmjs.org/widget"]); d["time"]["1.1.0"] = None
d["versions"] = {"1.0.0": {}, "1.1.0": {}, "1.2.0": {}}   # 1.1.0 exists but has no date
m["https://registry.npmjs.org/widget"] = json.dumps(d)
json.dump(m, open(p, "w"))
PYEOF
run_dated
json_ok "released: a newer version with no date makes the row undated (undated counts as old)" '
r = rows["npm:widget"]
assert r["status"] == "behind" and not r.get("released"), r'

# ---------------------------------------------------------------------------
# #204: a 3-day waiting period. A pin whose OLDEST newer release is fewer than
# 3 days old on the day of the run is `waiting` (not behind, never fails the
# run); 3 days or more, or no known date, stays `behind`. The day of the run
# is fixed with --today, as for review-by.
# ---------------------------------------------------------------------------
WT=2026-11-30
wait_run() { # npm-time-json pypi-releases-json; sets wcode, wout
  dated_upstream "$1" "$2"
  wait_exec
}
wait_exec() {
  # #308: a young newer release only waits when OSV knows no advisory fixed
  # in it, so every young row here gets an empty answer (one {} per query:
  # pinned, newest). Entries for rows that are not young are never asked.
  python3 -I - "$work/dated.json" <<'PYEOF'
import json, sys
p = sys.argv[1]; m = json.load(open(p))
def post(eco, name, pin, newest):
    body = json.dumps({"queries": [
        {"package": {"ecosystem": eco, "name": name}, "version": v} for v in (pin, newest)]},
        sort_keys=True, separators=(",", ":"))
    m["POST https://api.osv.dev/v1/querybatch " + body] = json.dumps({"results": [{}, {}]})
post("npm", "widget", "1.0.0", json.loads(m["https://registry.npmjs.org/widget/latest"])["version"])
post("PyPI", "gadget", "2.0.0", json.loads(m["https://pypi.org/pypi/gadget/json"])["info"]["version"])
json.dump(m, open(p, "w"))
PYEOF
  wcode=0
  wout="$(python3 "$check" --root "$cd_root" --upstream "$work/dated.json" --today "$WT" \
    --json "$work/rows.json" 2>&1)" || wcode=$?
}
wait_ok() { # name want-exit python-assertions (rows, out available)
  local name="$1" want="$2" body="$3"
  if [ "$wcode" = "$want" ] && python3 - "$work/rows.json" "$wout" "$body" <<'PYEOF'
import json, sys
j = json.load(open(sys.argv[1]))
rows = {r["id"]: r for r in j["rows"]}
out = sys.argv[2]
exec(sys.argv[3])
PYEOF
  then echo "ok   $name"; pass=$((pass + 1))
  else echo "FAIL $name: exit $wcode, want $want"; echo "$wout" | sed 's/^/       /'; fail=$((fail + 1)); fi
}
npm_cur='"1.0.0":"2025-01-01T00:00:00Z"'
py_cur="\"2.0.0\":$(up 2025-01-01T00:00:00Z)"

wait_run "{$npm_cur,\"1.1.0\":\"2026-11-28T00:00:00Z\"}" "{$py_cur}"
wait_ok "#204 waiting: newer release 2 days before the run is waiting, exit 0 when alone" 0 '
r = rows["npm:widget"]
assert r["status"] == "waiting", r
assert r.get("released", "").startswith("2026-11-28"), r
assert "npm:widget" in out and "waiting" in out, out'
wait_ok "#204 waiting: the summary line counts it (1 waiting)" 0 '
line = [l for l in out.splitlines() if l.startswith("staleness-check:")][0]
assert "1 waiting" in line, line'

wait_run "{$npm_cur,\"1.1.0\":\"2026-11-27T00:00:00Z\"}" "{$py_cur}"
wait_ok "#204 waiting: exactly 3 days before the run is behind, exit 1" 1 '
assert rows["npm:widget"]["status"] == "behind", rows["npm:widget"]'

wait_run "{$npm_cur,\"1.1.0\":\"2026-11-25T00:00:00Z\",\"1.2.0\":\"2026-11-29T00:00:00Z\"}" "{$py_cur}"
wait_ok "#204 waiting: oldest newer release (5 days) decides over the newest (1 day): behind" 1 '
r = rows["npm:widget"]
assert r["status"] == "behind" and r["latest"] == "1.2.0", r'

wait_run "{$npm_cur,\"1.1.0\":\"2026-11-29T00:00:00Z\",\"1.2.0\":\"2026-11-29T12:00:00Z\"}" "{$py_cur}"
wait_ok "#204 waiting: two young newer releases: waiting, released is the oldest of them" 0 '
r = rows["npm:widget"]
assert r["status"] == "waiting" and r["released"].startswith("2026-11-29T00"), r'

# no known date: never buys time
wait_run "{$npm_cur,\"1.1.0\":\"2026-11-29T00:00:00Z\"}" "{$py_cur}"
python3 - "$work/dated.json" <<'PYEOF'
import json, sys
p = sys.argv[1]; m = json.load(open(p))
d = json.loads(m["https://registry.npmjs.org/widget"]); d["time"]["1.1.0"] = None
d["versions"] = {"1.0.0": {}, "1.1.0": {}}
m["https://registry.npmjs.org/widget"] = json.dumps(d)
json.dump(m, open(p, "w"))
PYEOF
wait_exec
wait_ok "#204 waiting: a newer release with no known date stays behind, exit 1" 1 '
r = rows["npm:widget"]
assert r["status"] == "behind" and not r.get("released"), r'

# image rows never carry a trusted date (Docker Hub tag dates move on rebuild)
printf '%s\n' "$alpine_behind_dated" > "$work/upstream.json"
printf '%s\n' "$no_config" > "$root/supply-chain/staleness.yml"
python3 "$check" --root "$root" --upstream "$work/upstream.json" --today 2026-11-11 \
  --json "$work/rows.json" >/dev/null 2>&1 || true
json_ok "#204 waiting: an image tag row (no trusted date) stays behind even with a fresh tag date" '
assert rows["image:alpine:3.20"]["status"] == "behind", rows["image:alpine:3.20"]'

# one waiting + one behind: exit 1, both counted
wait_run "{$npm_cur,\"1.1.0\":\"2026-11-29T00:00:00Z\"}" \
  "{$py_cur,\"2.1.0\":$(up 2026-11-01T00:00:00Z)}"
wait_ok "#204 waiting: one waiting and one behind: exit 1, summary counts both" 1 '
assert rows["npm:widget"]["status"] == "waiting", rows["npm:widget"]
assert rows["pypi:gadget"]["status"] == "behind", rows["pypi:gadget"]
line = [l for l in out.splitlines() if l.startswith("staleness-check:")][0]
assert "1 waiting" in line and "1 behind" in line, line'

# a waiting row needs no entry; an accepted entry keeps working
wait_run "{$npm_cur,\"1.1.0\":\"2026-11-29T00:00:00Z\"}" "{$py_cur}"
wait_ok "#204 waiting: needs no entry in staleness.yml (the config is empty)" 0 '
assert rows["npm:widget"]["status"] == "waiting", rows["npm:widget"]'
printf 'accepted:\n  - pin: "npm:widget"\n    held-at: "1.0.0"\n    reason: "test fixture -- held"\n    review-by: "2099-01-01"\nunchecked: []\nalpine-branch: {}\n' \
  > "$cd_root/supply-chain/staleness.yml"
wait_run "{$npm_cur,\"1.1.0\":\"2026-11-20T00:00:00Z\"}" "{$py_cur}"
wait_ok "#204 waiting: an old behind row under an accepted entry is still accepted" 0 '
assert rows["npm:widget"]["status"] == "accepted", rows["npm:widget"]'
printf 'accepted: []\nunchecked: []\nalpine-branch: {}\n' > "$cd_root/supply-chain/staleness.yml"

# the 3 days is one named constant (spec 6)
if python3 -I - "$check" <<'PYEOF'
import importlib.util, sys
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
c = [n for n in dir(sc) if n.isupper() and ("WAIT" in n) and getattr(sc, n) == 3]
assert len(c) == 1, f"want exactly one upper-case WAIT* constant equal to 3, got {c}"
PYEOF
then echo "ok   #204 waiting: the 3 days is one named WAIT* constant"; pass=$((pass + 1))
else echo "FAIL #204 waiting: the 3 days is one named WAIT* constant"; fail=$((fail + 1)); fi

# review fixes: a release dated AFTER the run day is not "young", it is a bad
# date: the row stays behind. A same-day release is 0 days old: waiting.
wait_run "{$npm_cur,\"1.1.0\":\"2026-12-25T00:00:00Z\"}" "{$py_cur}"
wait_ok "#204 waiting: a release dated after the run day stays behind, exit 1" 1 '
assert rows["npm:widget"]["status"] == "behind", rows["npm:widget"]'
wait_run "{$npm_cur,\"1.1.0\":\"2026-11-30T00:00:00Z\"}" "{$py_cur}"
wait_ok "#204 waiting: a release dated on the run day (0 days old) is waiting, exit 0" 0 '
assert rows["npm:widget"]["status"] == "waiting", rows["npm:widget"]'

# the Markdown report lists a waiting row with its released date
wait_run "{$npm_cur,\"1.1.0\":\"2026-11-28T00:00:00Z\"}" "{$py_cur}"
python3 "$check" --root "$cd_root" --upstream "$work/dated.json" --today "$WT" \
  --report "$work/report.md" >/dev/null 2>&1 || true
if [ -f "$work/report.md" ] && grep 'npm:widget' "$work/report.md" | grep '2026-11-28' >/dev/null
then echo "ok   #204 waiting: the report line for a waiting row shows its released date"; pass=$((pass + 1))
else echo "FAIL #204 waiting: the report line for a waiting row shows its released date"; grep 'npm:widget' "$work/report.md" 2>&1 | sed 's/^/       /'; fail=$((fail + 1)); fi

# --timeout: a per-call limit that is a usage error at 0, and it really
# bounds a hung server (local HTTP server; nothing leaves this host).
code=0; python3 "$check" --root "$root" --upstream "$work/upstream.json" --timeout 0 >/dev/null 2>&1 || code=$?
if [ "$code" = 2 ]; then echo "ok   --timeout 0 is a usage error"; pass=$((pass + 1))
else echo "FAIL --timeout 0: exit $code (want 2)"; fail=$((fail + 1)); fi

cat > "$work/srv.py" <<'PYEOF'
# Test server. argv: mode logfile [redirect-port]. Prints its port on line 1.
#   hang     never answers (sleeps 20 s)
#   429      answers HTTP 429 to everything (counts requests)
#   big      200 with Content-Length 256 MiB, streamed; logs "SENT n"
#   redirect 302 to http://localhost:<port>/<same path>
#   record   200 {"state":"closed", ...}; logs request headers
import http.server, sys, threading, time, json
mode, log = sys.argv[1], sys.argv[2]
rport = sys.argv[3] if len(sys.argv) > 3 else ""
lock = threading.Lock()
def note(line):
    with lock, open(log, "a") as f:
        f.write(line + "\n")
class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def log_message(self, *a): pass
    def do_GET(self):
        for k, v in self.headers.items():
            note(f"HDR {k.lower()}: {v}")
        note("REQ " + self.path)
        if mode == "hang":
            time.sleep(20); return
        if mode == "429":
            self.send_response(429); self.send_header("Content-Length", "0"); self.end_headers(); return
        if mode == "redirect":
            self.send_response(302)
            self.send_header("Location", f"http://localhost:{rport}{self.path}")
            self.send_header("Content-Length", "0"); self.end_headers(); return
        if mode == "record":
            body = json.dumps({"state": "closed", "version": "9.9.9", "time": {}}).encode()
            self.send_response(200); self.send_header("Content-Length", str(len(body)))
            self.end_headers(); self.wfile.write(body); return
        if mode == "big":
            total, sent, chunk = 256 * 1024 * 1024, 0, b"0" * 65536
            self.send_response(200); self.send_header("Content-Length", str(total)); self.end_headers()
            try:
                while sent < total:
                    self.wfile.write(chunk); sent += len(chunk)
            except OSError:
                pass
            note(f"SENT {sent}")
    do_HEAD = do_GET
srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
print(srv.server_address[1], flush=True)
srv.serve_forever()
PYEOF
srv_pids=()
start_srv() { # mode log [redirect-port] -> port in $srv_port
  local portfile="$work/port.$RANDOM"
  python3 -I "$work/srv.py" "$@" > "$portfile" &
  srv_pids+=($!)
  for _ in $(seq 50); do [ -s "$portfile" ] && break; sleep 0.1; done
  srv_port="$(head -n1 "$portfile")"
}
trap 'kill "${srv_pids[@]}" 2>/dev/null || true; rm -rf "$work"' EXIT
export no_proxy=127.0.0.1,localhost NO_PROXY=127.0.0.1,localhost
unset http_proxy https_proxy HTTP_PROXY HTTPS_PROXY 2>/dev/null || true

start_srv hang "$work/hang.log"; hang_port="$srv_port"
start_srv 429 "$work/429.log"; r429_port="$srv_port"
start_srv big "$work/big.log"; big_port="$srv_port"
start_srv record "$work/record.log"; rec_port="$srv_port"
start_srv redirect "$work/redir.log" "$rec_port"; redir_port="$srv_port"

net_ok() { # name python-body (sc = module; ports and log dir in P)
  local name="$1" body="$2"
  if python3 -I - "$check" "$hang_port" "$r429_port" "$big_port" "$redir_port" "$work" "$body" <<'PYEOF'
import importlib.util, os, sys, time
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
P = dict(zip(("hang", "r429", "big", "redir", "work"), sys.argv[2:7]))
exec(sys.argv[7])
PYEOF
  then echo "ok   $name"; pass=$((pass + 1))
  else echo "FAIL $name"; fail=$((fail + 1)); fi
}

net_ok "--timeout bounds a call to a server that never answers" '
sc._LIMITS["timeout"] = 1.0; sc._LIMITS["deadline_at"] = None
t = time.monotonic()
ok, body, err = sc._fetch_with_retry("http://127.0.0.1:%s/x" % P["hang"], {})
took = time.monotonic() - t
assert ok is False and took < 15, (ok, err, took)  # server holds 20 s; --timeout 1'

net_ok "retries never sleep past --deadline (HTTP 429 is retried with 2, 4, 6 s pauses)" '
# Fake clock (#342): a sleep only advances fake time; the 429s are real but instant.
now = [1000.0]; slept = []
time.monotonic = lambda: now[0]
def fake_sleep(s):
    slept.append(s); now[0] += s
time.sleep = fake_sleep
sc._LIMITS["timeout"] = 5.0; sc._LIMITS["deadline_at"] = now[0] + 3
ok, body, err = sc._fetch_with_retry("http://127.0.0.1:%s/x" % P["r429"], {})
took = now[0] - 1000.0
assert ok is False and took <= 3 and slept == [2.0], ("slept past the deadline", took, slept, err)
assert "deadline" in err, err'

net_ok "size limit: a server offering 256 MiB is a failure, not a 256 MiB body" '
f = sc.Fetcher()
ok, body, err = f.get("http://127.0.0.1:%s/doc" % P["big"])
assert ok is False, "an oversize response must be a failure, got %d bytes" % len(body or b"")'

net_ok "size limit: the oversize body is not read to the end" '
f = sc.Fetcher()
f.get("http://127.0.0.1:%s/doc2" % P["big"])
time.sleep(1)
log = open(os.path.join(P["work"], "big.log")).read()
sent = [int(l.split()[1]) for l in log.splitlines() if l.startswith("SENT ")]
assert sent and max(sent) < 128 * 1024 * 1024, ("the whole body was read: %r" % sent)'

net_ok "no token is forwarded to another host on a redirect (Authorization, PRIVATE-TOKEN)" '
f = sc.Fetcher()
f.get("http://127.0.0.1:%s/repos/x/tags" % P["redir"],
      {"Authorization": "Bearer not-a-real-token-5c1a9e", "PRIVATE-TOKEN": "not-a-real-token-5c1a9e"})
first = open(os.path.join(P["work"], "redir.log")).read()
assert "authorization: bearer not-a-real-token-5c1a9e" in first.lower(), "test sanity: first host gets the header"
second = open(os.path.join(P["work"], "record.log")).read()
assert "not-a-real-token-5c1a9e" not in second, "token forwarded to another host:\n" + second'

# Spec 2.3: build/birdcage/Dockerfile has no FROM alpine:X.Y (its base is
# golang:...-alpine), so supply-chain/staleness.yml must carry its
# alpine-branch: entry, and the `git~=` pin must then read as a row.
repo_top="$(cd "$here/.." && pwd)"
if python3 -I - "$check" "$repo_top" <<'PYEOF'
import importlib.util, io, sys, tarfile, yaml, re
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
top = sys.argv[2]
cfg = yaml.safe_load(open(top + "/supply-chain/staleness.yml"))
branch = (cfg.get("alpine-branch") or {}).get("build/birdcage/Dockerfile")
assert branch and re.fullmatch(r"v3\.\d+", str(branch)), "alpine-branch entry for build/birdcage/Dockerfile: %r" % branch
text = open(top + "/build/birdcage/Dockerfile").read()
assert "git~=" in text
want = re.search(r"git~=(\S+)", text).group(1)
m = re.search(r"^FROM golang:[\d.]+-alpine(\d+\.\d+)?", text, re.M)
tags = []
class F:
    fixture = None
    def get(self, url, headers=None):
        tags.append(url)
        data = ("P:git\nV:%s.1-r0\n\n" % want).encode()
        buf = io.BytesIO()
        with tarfile.open(fileobj=buf, mode="w:gz") as tf:
            i = tarfile.TarInfo("APKINDEX"); i.size = len(data); tf.addfile(i, io.BytesIO(data))
        return True, buf.getvalue(), None
rows = [r for r in sc.check_apk(top, F(), cfg["alpine-branch"]) if r.file == "build/birdcage/Dockerfile"]
git = [r for r in rows if r.id == "apk:git"]
assert git and git[0].status == "current" and git[0].pinned == "~=" + want, [vars(r) for r in rows]
assert any(f"/alpine/{branch}/" in u for u in tags), (branch, tags)
PYEOF
then echo "ok   build/birdcage/Dockerfile has an alpine-branch entry and its git~= pin is a row"; pass=$((pass + 1))
else echo "FAIL build/birdcage/Dockerfile alpine-branch entry / git~= row"; fail=$((fail + 1)); fi

# `~=` pins with no matching version in the index are behind, and the row
# says which Dockerfile it came from.
if python3 -I - "$check" <<'PYEOF'
import importlib.util, io, os, sys, tarfile, tempfile
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
d = tempfile.mkdtemp(); os.makedirs(d + "/build/z")
open(d + "/build/z/Dockerfile", "w").write("FROM alpine:3.24\nRUN apk add --no-cache git~=2.60 tzdata~=2025\n")
class F:
    fixture = None
    def get(self, url, headers=None):
        data = b"P:git\nV:2.54.1-r0\n\nP:tzdata\nV:2025c-r0\n\n"
        buf = io.BytesIO()
        with tarfile.open(fileobj=buf, mode="w:gz") as tf:
            i = tarfile.TarInfo("APKINDEX"); i.size = len(data); tf.addfile(i, io.BytesIO(data))
        return True, buf.getvalue(), None
rows = {r.id: r for r in sc.check_apk(d, F(), {})}
assert rows["apk:git"].status == "behind" and rows["apk:git"].pinned == "~=2.60", vars(rows["apk:git"])
assert rows["apk:tzdata"].status == "current", vars(rows["apk:tzdata"])
PYEOF
then echo "ok   ~= apk pin with no matching version is behind; letters after the prefix still match"; pass=$((pass + 1))
else echo "FAIL ~= apk pin semantics"; fail=$((fail + 1)); fi

# A live hold still reads as accepted in --json, with no lapsed marker.
printf '%s\n' "$alpine_behind_dated" > "$work/upstream.json"
printf '%s\n' "$accepted_far" > "$root/supply-chain/staleness.yml"
python3 "$check" --root "$root" --upstream "$work/upstream.json" --today 2026-01-01 \
  --json "$work/rows.json" > /dev/null 2>&1 || true
json_ok "--json: a live hold is accepted and carries no lapsed marker" '
r = rows["image:alpine:3.20"]
assert r["status"] == "accepted" and not (r.get("hold") or {}).get("lapsed"), r
assert "today" in j'

# ---------------------------------------------------------------------------
# #215 note 63992: Go module, action and tool rows are dated from the Git
# host's tag list: the release date of a row is the date of the OLDEST tag
# newer than the pin (a minor bump included, not only the next patch), read
# from https://api.github.com/repos/<o>/<r>/tags?per_page=100 and one
# commit (or release) lookup for that tag -- never the Go proxy.
# ---------------------------------------------------------------------------
cat > "$work/dating.py" <<'PYEOF'
import importlib.util, json, os, sys, tempfile
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
kind, scen = sys.argv[2], sys.argv[3]

# kind: (repo, pin, pin as the manifest writes it)
K = {"gomod": ("golang/net", "v0.62.0"), "owner": ("tomlawesome/gauntlet", "v0.4.1"),
     "action": ("actions/checkout", "v4.1.0"), "tool": ("sigstore/cosign", "v2.4.0")}
repo, pin = K[kind]
M, m, pt = (int(x) for x in pin.lstrip("v").split("."))
patch, minor = f"v{M}.{m}.{pt + 1}", f"v{M}.{m + 1}.0"
newer = {"minor": [minor], "patch": [patch], "multi": [patch, minor], "undated": [patch, minor]}[scen]
dates = {patch: "2026-10-01T00:00:00Z", minor: "2026-11-16T00:00:00Z"}
if scen == "undated":
    del dates[patch]
want = {"minor": dates.get(minor), "patch": dates.get(patch), "multi": dates.get(patch), "undated": None}[scen]
tags = [{"name": t} for t in [pin, "nightly", "v0.0", *newer]]
newest = max(newer, key=lambda v: tuple(int(x) for x in v.lstrip("v").split(".")))

served = {f"https://api.github.com/repos/{repo}/tags?per_page=100": tags}
for t, d in dates.items():
    served[f"https://api.github.com/repos/{repo}/commits/{t}"] = {"commit": {"committer": {"date": d}}}
    served[f"https://api.github.com/repos/{repo}/releases/tags/{t}"] = {"published_at": d}
served[f"https://api.github.com/repos/{repo}/releases/latest"] = {"tag_name": newest, "published_at": dates.get(newest, "2026-11-16T00:00:00Z")}
served["https://proxy.golang.org/golang.org/x/net/@latest"] = {"Version": newest}

urls = []
class F:
    fixture = None
    def get(self, url, headers=None):
        urls.append(url)
        if url in served:
            return True, json.dumps(served[url]).encode(), None
        return False, None, "HTTP 404"
    def head_digest(self, url, headers=None):
        return False, None, "HTTP 404"

d = tempfile.mkdtemp()
if kind in ("gomod", "owner"):
    mod = "golang.org/x/net" if kind == "gomod" else "github.com/tomlawesome/gauntlet"
    open(d + "/go.mod", "w").write(f"module t\n\ngo 1.21.0\n\nrequire (\n\t{mod} {pin}\n)\n")
    rows = sc.check_go_modules(d, F())
elif kind == "action":
    os.makedirs(d + "/.github/workflows")
    open(d + "/.github/workflows/ci.yml", "w").write(
        "jobs:\n  a:\n    steps:\n      - uses: actions/checkout@" + "a" * 40 + f" # {pin}\n")
    rows = sc.check_actions(d, F())
else:
    os.makedirs(d + "/scripts")
    open(d + "/scripts/ensure-cosign.sh", "w").write(f'COSIGN_VERSION="{pin}"\n')
    rows = [r for r in sc.check_tools(d, F()) if r.id == "tool:cosign"]
assert len(rows) == 1 and rows[0].status == "behind", [vars(r) for r in rows]
sc.add_release_dates(rows, F())
got = rows[0].released
if want is None:
    assert not got, f"a newer tag with no date must leave the row undated, got {got!r}"
else:
    assert got and got.startswith(want[:10]), f"released={got!r}, want the oldest newer tag's date {want}"
assert not any("proxy.golang.org" in u and "@latest" not in u for u in urls), \
    "dates must not come from the Go proxy: " + repr([u for u in urls if "proxy.golang.org" in u])
PYEOF
for kind in gomod owner action tool; do
  for scen in minor patch multi undated; do
    if python3 -I "$work/dating.py" "$check" "$kind" "$scen" 2>"$work/dating.err"; then
      echo "ok   dating ($kind, $scen): oldest newer tag from the Git host's tag list"; pass=$((pass + 1))
    else
      echo "FAIL dating ($kind, $scen): oldest newer tag from the Git host's tag list"
      tail -n 3 "$work/dating.err" | cut -c1-220 | sed 's/^/       /'; fail=$((fail + 1))
    fi
  done
done

# The code scanners' pins (#199) are read by name from their ensure scripts:
# a current one is "current", an older one "behind", and a script without the
# variable is skipped. A pin nobody reads would never go stale loudly.
for t in actionlint:ACTIONLINT_VERSION:rhysd/actionlint zizmor:ZIZMOR_VERSION:zizmorcore/zizmor \
         ruff:RUFF_VERSION:astral-sh/ruff shellcheck:SHELLCHECK_VERSION:koalaman/shellcheck; do
  IFS=: read -r tname tvar trepo <<<"$t"
  if python3 -I - "$check" "$tname" "$tvar" "$trepo" <<'PYEOF'
import importlib.util, json, os, sys, tempfile
spec = importlib.util.spec_from_file_location("sc", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
name, var, repo = sys.argv[2:5]
class F:
    def get(self, url, headers=None):
        if url == f"https://api.github.com/repos/{repo}/releases/latest":
            return True, json.dumps({"tag_name": "9.9.9"}).encode(), None
        return False, None, "HTTP 404"
    def head_digest(self, url, headers=None):
        return False, None, "HTTP 404"
def rows_for(text):
    d = tempfile.mkdtemp(); os.makedirs(d + "/scripts")
    if text is not None:
        open(d + f"/scripts/ensure-{name}.sh", "w").write(text)
    return [r for r in sc.check_tools(d, F()) if r.id == f"tool:{name}"]
old = rows_for(f'{var}="1.0.0"\n')
assert len(old) == 1 and old[0].status == "behind" and old[0].pinned == "1.0.0", [vars(r) for r in old]
cur = rows_for(f'{var}="9.9.9"\n')
assert len(cur) == 1 and cur[0].status == "current", [vars(r) for r in cur]
assert rows_for(None) == [], "no ensure script, no row"
PYEOF
  then echo "ok   staleness reads $tvar from scripts/ensure-$tname.sh"; pass=$((pass + 1))
  else echo "FAIL staleness reads $tvar from scripts/ensure-$tname.sh"; fail=$((fail + 1)); fi
done

# Tag lookup for the release date (#315): the Git host lists tags in name
# order, not newest first, so the oldest newer tag can sit past the first
# page of 100 (astral-sh/ruff: 0.17.x behind hundreds of old v0.x.y).
# Offline: a fake fetcher serves the tag list (100 a page, `&page=N`) and
# git/matching-refs/tags/<prefix>, and counts the requests one lookup makes.
tagcase() {  # tagcase <name> <scenario>
  if python3 -I - "$check" "$2" <<'PYEOF'
import importlib.util, json, re, sys, urllib.parse
spec = importlib.util.spec_from_file_location("sc", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
scen = sys.argv[2]
class F:
    def __init__(self, names, fail_page=None, fail_refs=False):
        self.names, self.fail_page, self.fail_refs, self.calls = names, fail_page, fail_refs, []
    def get(self, url, headers=None):
        self.calls.append(url)
        base = "https://api.github.com/repos/o/r/"
        if not url.startswith(base):
            return False, None, "HTTP 404"
        rest = url[len(base):]
        if rest.startswith("git/matching-refs/tags/"):
            if self.fail_refs:
                return False, None, "HTTP 500"
            pre = urllib.parse.unquote(rest[len("git/matching-refs/tags/"):].split("?")[0])
            return True, json.dumps([{"ref": "refs/tags/" + n} for n in self.names if n.startswith(pre)]).encode(), None
        if rest.startswith("tags?"):
            q = urllib.parse.parse_qs(rest[5:])
            page = int(q.get("page", ["1"])[0])
            if self.fail_page == page:
                return False, None, "HTTP 500"
            chunk = self.names[(page - 1) * 100: page * 100]
            return True, json.dumps([{"name": n} for n in chunk]).encode(), None
        return False, None, "HTTP 404"
old = [f"v0.{i // 100}.{i % 100}" for i in range(250)]
# Too many to page inside the request ceiling: only the prefix route can
# answer past these.
many = [f"v0.{100 + i // 100}.{i % 100}" for i in range(2000)]
def look(names, pre, pinned, latest, fail_page=None, fail_refs=False):
    f = F(names, fail_page, fail_refs)
    return sc.oldest_newer_tag(f, "o/r", pre, pinned, latest), len(f.calls)
if scen == "one-page":
    assert look(["0.17.5", "0.17.6", "0.17.7"], "", "0.17.5", "0.17.7") == ("0.17.6", 1)
elif scen == "later-page-latest":
    tag, n = look(many + ["0.17.5", "0.17.6", "0.17.7"], "", "0.17.6", "0.17.7")
    assert tag == "0.17.7", tag
    assert n <= 12, n
elif scen == "later-page-oldest":
    tag, n = look(many + ["0.17.5", "0.17.6", "0.17.7"], "", "0.17.5", "0.17.7")
    assert tag == "0.17.6", tag
    assert n <= 12, n
elif scen == "thousands-no-match":
    names = [f"v0.{i // 100}.{i % 100}" for i in range(3000)]
    tag, n = look(names, "", "0.17.6", "0.17.7")
    assert tag is None, tag
    assert n <= 12, n
elif scen == "later-page-fails":
    # No shared dotted part (0.9.3 -> 1.2.0), so the lookup has to page
    # the tag list; a failed page must not be answered from page one.
    names = old + ["v0.9.3", "v1.1.0", "v1.2.0"]
    tag, n = look(names, "", "0.9.3", "1.2.0")
    assert tag == "v1.1.0" and n <= 12, (tag, n)
    tag, n = look(names, "", "0.9.3", "1.2.0", fail_page=2)
    assert tag is None, tag
    tag, n = look(names, "", "0.9.3", "1.2.0", fail_page=3)
    assert tag is None, tag
elif scen == "paging-cap":
    # No shared dotted part, and the match sits past the page cap: None,
    # inside the ceiling, never an answer from the pages that were read.
    names = many + ["v0.9.3", "v1.1.0", "v1.2.0"]
    tag, n = look(names, "", "0.9.3", "1.2.0")
    assert tag is None and n <= 12, (tag, n)
    # A newer tag early in the list must not stand in for an older newer
    # one the cap hid.
    tag, n = look(["v1.2.0"] + many + ["v1.1.0"], "", "0.9.3", "1.2.0")
    assert tag is None and n <= 12, (tag, n)
elif scen == "prefix-over-100":
    # pinned 0.17.6 -> latest 0.18.0 share only "0.". Prefix `0.` answers 311
    # refs, `v0.` answers 0; page one is 100 other tags. The answer is whole.
    fill = [f"z{i}" for i in range(100)]
    zero = [f"0.{a}.{b}" for a in range(17) for b in range(18)]
    zero += ["0.17.5", "0.17.6", "0.17.7", "0.17.8", "0.18.0"]
    assert len(zero) == 311, len(zero)
    tag, n = look(fill + zero, "", "0.17.6", "0.18.0")
    assert tag == "0.17.7", tag
    assert n <= 12, n
elif scen == "prefix-exactly-100-pages":
    # `0.` answers exactly 100 refs (maybe cut off), `v0.` 0: not trusted, the
    # list (300 tags, 3 pages) is paged instead.
    fill = [f"z{i}" for i in range(100)]
    zero = [f"0.1.{b}" for b in range(94)] + ["0.17.5", "0.17.6", "0.17.7", "0.17.8", "0.18.0", "0.18.1"]
    assert len(zero) == 100, len(zero)
    f = F(fill + zero + [f"y{i}" for i in range(100)])
    tag = sc.oldest_newer_tag(f, "o/r", "", "0.17.6", "0.18.0")
    assert tag == "0.17.7", tag
    assert any("page=2" in u for u in f.calls), f.calls
    assert len(f.calls) <= 12, len(f.calls)
elif scen == "prefix-exactly-100-too-long":
    # `0.` answers exactly 100 refs, but the list (2300 tags) is too long to
    # page inside the ceiling and the match sits at its end: None.
    fill = [f"z{i}" for i in range(2200)]
    zero = [f"0.1.{b}" for b in range(94)] + ["0.17.5", "0.17.6", "0.17.7", "0.17.8", "0.18.0", "0.18.1"]
    assert len(zero) == 100, len(zero)
    tag, n = look(fill + zero, "", "0.17.6", "0.18.0")
    assert tag is None, tag
    assert n <= 12, n
elif scen == "prefix-lookup-fails":
    tag, n = look(old + ["0.17.6", "0.17.7"], "", "0.17.6", "0.17.7", fail_refs=True)
    assert tag is None, tag
elif scen == "all-fail":
    f = type("G", (), {"get": lambda s, u, headers=None: (False, None, "HTTP 500")})()
    assert sc.oldest_newer_tag(f, "o/r", "", "0.17.6", "0.17.7") is None
elif scen == "go-prefix":
    names = ["cmd/x/v1.2.2", "cmd/x/v1.2.3", "cmd/y/v1.2.4", "v1.2.5"]
    assert look(names, "cmd/x/", "1.2.2", "1.2.3")[0] == "cmd/x/v1.2.3"
elif scen == "go-prefix-fallback":
    names = ["cmd/y/v1.2.4", "v1.2.2", "v1.2.3", "v1.2.4"]
    assert look(names, "cmd/x/", "1.2.2", "1.2.4")[0] == "v1.2.3"
    assert look(["v1.2.2", "v1.2.3"], "a/b/c/", "1.2.2", "1.2.3")[0] == "v1.2.3"
elif scen == "go-prefix-later-page":
    names = old + ["cmd/x/v1.2.2", "cmd/x/v1.2.3"]
    tag, n = look(names, "cmd/x/", "1.2.2", "1.2.3")
    assert tag == "cmd/x/v1.2.3", tag
    assert n <= 12, n
elif scen == "prerelease":
    names = ["0.17.6", "0.17.8-rc1", "v1.0.0-beta", "0.17.9"]
    assert look(names, "", "0.17.6", "0.17.9")[0] == "0.17.9"
    assert look(["0.17.6", "0.17.8-rc1"], "", "0.17.6", "0.17.8")[0] is None
    assert look(["v0.9.0", "v1.0.0-beta"], "", "0.9.0", "1.0.0")[0] is None
elif scen == "prerelease-later-page":
    tag, n = look(old + ["0.17.6", "0.17.7-rc1", "0.17.8"], "", "0.17.6", "0.17.8")
    assert tag == "0.17.8", tag
else:
    raise SystemExit("unknown scenario " + scen)
PYEOF
  then echo "ok   tag lookup: $1"; pass=$((pass + 1))
  else echo "FAIL tag lookup: $1"; fail=$((fail + 1)); fi
}
tagcase "a one-page list still works" one-page
tagcase "latest tag found on a later page (#315)" later-page-latest
tagcase "the oldest newer tag found on a later page (#315)" later-page-oldest
tagcase "thousands of tags, no match: None within the request ceiling" thousands-no-match
tagcase "no shared version part: pages the list; a failed page yields None" later-page-fails
tagcase "no shared version part, match past the page cap: None" paging-cap
tagcase "prefix answer of 311 refs is whole (#315)" prefix-over-100
tagcase "prefix answer of exactly 100 refs: pages the list (#315)" prefix-exactly-100-pages
tagcase "prefix answer of exactly 100 refs, list too long: None within the ceiling" prefix-exactly-100-too-long
tagcase "a failed prefix lookup yields None" prefix-lookup-fails
tagcase "every request failing yields None" all-fail
tagcase "Go module prefix cmd/x/" go-prefix
tagcase "Go module prefix falls back to shorter prefixes, then the root" go-prefix-fallback
tagcase "Go module prefix tag on a later page (#315)" go-prefix-later-page
tagcase "pre-release tags are never chosen" prerelease
tagcase "pre-release tags skipped on a later page (#315)" prerelease-later-page

# Same host, https -> http: the scheme is compared too, so no credential
# survives a downgrade (a port or scheme change is a different origin). The
# redirect handler is driven directly: the origin cannot be faked with two
# local servers, since their ports differ.
if python3 -I - "$check" <<'PYEOF'
import importlib.util, io, sys, urllib.request
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
H = sc._SameHostCredentials()
def follow(old, new):
    req = urllib.request.Request(old, headers={"Authorization": "Bearer not-a-real-token-5c1a9e",
                                              "PRIVATE-TOKEN": "not-a-real-token-5c1a9e"})
    out = H.redirect_request(req, io.BytesIO(b""), 302, "Found", {}, new)
    names = {k.lower() for k in list(out.headers) + list(out.unredirected_hdrs)}
    return names
down = follow("https://example.invalid/a", "http://example.invalid/a")
assert not ({"authorization", "private-token"} & down), f"credential kept on https -> http: {down}"
same = follow("https://example.invalid/a", "https://example.invalid/b")
assert {"authorization", "private-token"} <= same, f"same origin should keep it (sanity): {same}"
PYEOF
then echo "ok   staleness-check: no credential on a same-host https -> http redirect"; pass=$((pass + 1))
else echo "FAIL staleness-check: no credential on a same-host https -> http redirect"; fail=$((fail + 1)); fi

# ---------------------------------------------------------------------------
# #308: a pinned version with a known security advisory fixed in the newer
# release does not wait out the 3 days. Only a row about to become `waiting`
# is looked up, with one POST https://api.osv.dev/v1/querybatch per row; the
# fixture key is `POST <url> <body>` (body: JSON, sorted keys, no spaces).
# The queries are, in order: the pinned version, then the newest version
# (the Go toolchain: stdlib pinned, stdlib newest, toolchain pinned,
# toolchain newest). Fully offline, like every case above.
# ---------------------------------------------------------------------------
adv_root="$work/adv-repo"
mkdir -p "$adv_root/frontend" "$adv_root/build/opencanary" "$adv_root/supply-chain"
cat > "$adv_root/go.mod" <<'EOF'
module test

go 1.27.4

require (
	golang.org/x/net v0.63.0
)
EOF
cp "$root/frontend/package.json" "$root/frontend/package-lock.json" "$adv_root/frontend/"
cp "$root/build/opencanary/requirements.txt" "$adv_root/build/opencanary/"
printf 'accepted: []\nunchecked: []\nalpine-branch: {}\n' > "$adv_root/supply-chain/staleness.yml"

cat > "$work/advfix.py" <<'PYEOF'
# usage: advfix.py SPEC_JSON   -> prints an --upstream fixture
# spec: young: kinds behind with a release 1 day old; old: kinds behind with
# a release 40 days old; every other kind is current. answers: kind -> list
# of id lists, one per query in order. raw: kind -> replacement for the POST
# answer ("missing", {"status": N}, a string, or a dict). token: kinds whose
# pinned answer carries next_page_token.
import json, sys
spec = json.loads(sys.argv[1])
young, old = set(spec.get("young", [])), set(spec.get("old", []))
answers, raw, token = spec.get("answers", {}), spec.get("raw", {}), set(spec.get("token", []))
behind = young | old
date = lambda k: "2026-12-11T00:00:00Z" if k in young else "2026-11-02T00:00:00Z"
pin = {"go": "1.27.4", "gomod": "v0.63.0", "npm": "1.0.0", "pypi": "2.0.0"}
new = {"go": "1.27.5", "gomod": "v0.65.0", "npm": "1.1.0", "pypi": "2.1.0"}
newest = lambda k: new[k] if k in behind else pin[k]
up = {}
godev = [{"version": "go" + newest("go"), "stable": True}]
if "go" in behind:
    godev.append({"version": "go" + pin["go"], "stable": True})
up["https://go.dev/dl/?mode=json"] = json.dumps(godev)
up["https://api.github.com/repos/golang/go/commits/go1.27.5"] = {"commit": {"committer": {"date": date("go")}}}
up["https://proxy.golang.org/golang.org/x/net/@latest"] = json.dumps({"Version": newest("gomod")})
up["https://api.github.com/repos/golang/net/tags?per_page=100"] = [{"name": "v0.63.0"}, {"name": "v0.65.0"}]
up["https://api.github.com/repos/golang/net/commits/v0.65.0"] = {"commit": {"committer": {"date": date("gomod")}}}
up["https://registry.npmjs.org/widget/latest"] = json.dumps({"version": newest("npm")})
up["https://registry.npmjs.org/widget"] = json.dumps({"time": {"1.0.0": "2025-01-01T00:00:00Z", "1.1.0": date("npm")}})
up["https://pypi.org/pypi/gadget/json"] = json.dumps({"info": {"version": newest("pypi")}, "releases": {
    "2.0.0": [{"upload_time_iso_8601": "2025-01-01T00:00:00Z"}],
    "2.1.0": [{"upload_time_iso_8601": date("pypi")}]}})
queries = {
    "go": [("Go", "stdlib", "1.27.4"), ("Go", "stdlib", "1.27.5"), ("Go", "toolchain", "1.27.4"), ("Go", "toolchain", "1.27.5")],
    "gomod": [("Go", "golang.org/x/net", "0.63.0"), ("Go", "golang.org/x/net", "0.65.0")],
    "npm": [("npm", "widget", "1.0.0"), ("npm", "widget", "1.1.0")],
    "pypi": [("PyPI", "gadget", "2.0.0"), ("PyPI", "gadget", "2.1.0")],
}
for kind in young:
    body = json.dumps({"queries": [{"package": {"ecosystem": e, "name": n}, "version": v}
                                   for e, n, v in queries[kind]]},
                      sort_keys=True, separators=(",", ":"))
    key = "POST https://api.osv.dev/v1/querybatch " + body
    if kind in raw:
        if raw[kind] != "missing":
            up[key] = raw[kind]
        continue
    ids = answers.get(kind, [[] for _ in queries[kind]])
    results = [{"vulns": [{"id": i} for i in lst]} if lst else {} for lst in ids]
    if kind in token:
        results[0]["next_page_token"] = "more"
    up[key] = json.dumps({"results": results})
print(json.dumps(up))
PYEOF

adv_case() { # name want-exit spec-json python-assertions (rows, out, up in scope)
  local name="$1" want="$2" spec="$3" body="$4" got=0 out
  python3 -I "$work/advfix.py" "$spec" > "$work/adv.json"
  rm -f "$work/adv-rows.json"
  out="$(python3 "$check" --root "$adv_root" --upstream "$work/adv.json" --today 2026-12-12 \
    --json "$work/adv-rows.json" 2>&1)" || got=$?
  if [ "$got" = "$want" ] && python3 - "$work/adv-rows.json" "$out" "$body" "$work/adv.json" <<'PYEOF' 2>&1
import json, sys
rows = {r["id"]: r for r in json.load(open(sys.argv[1]))["rows"]}
out, up = sys.argv[2], json.load(open(sys.argv[4]))
exec(sys.argv[3])
PYEOF
  then echo "ok   $name"; pass=$((pass + 1))
  else echo "FAIL $name: exit $got, want $want"; echo "$out" | sed 's/^/       /'; fail=$((fail + 1)); fi
}

# 1: an advisory on the pinned version that the newest lacks, release one day
# old: behind, the note names the id and says no wait, exit 1.
adv_case "#308 advisory fixed in a 1-day-old release: behind, note names the id" 1 \
  '{"young":["npm"],"answers":{"npm":[["GHSA-test-0001"],[]]}}' '
r = rows["npm:widget"]
assert r["status"] == "behind", r
assert "GHSA-test-0001" in r["note"] and "per OSV" in r["note"] and "no wait" in r["note"], r
assert r["advisories"] == ["GHSA-test-0001"], r'

# 2: no advisory on the pinned version: waiting, as today (a guard).
adv_case "#308 no advisory on the pinned version: waiting as before" 0 \
  '{"young":["npm"]}' '
r = rows["npm:widget"]
assert r["status"] == "waiting", r
assert "advisories" not in r, r'

# 3: the same advisory on both versions buys nothing: waiting (a guard today).
adv_case "#308 the same advisory on both versions: still waiting" 0 \
  '{"young":["npm"],"answers":{"npm":[["GHSA-test-0001"],["GHSA-test-0001"]]}}' '
r = rows["npm:widget"]
assert r["status"] == "waiting", r
assert "advisories" not in r, r'

# 4: five fixed (one more carried by both, so not counted): three named,
# "(+2 more)", and --json lists all five.
adv_case "#308 five advisories fixed: note names three and (+2 more), --json lists five" 1 \
  '{"young":["npm"],"answers":{"npm":[["GHSA-test-0001","GHSA-test-0002","GHSA-test-0003","GHSA-test-0004","GHSA-test-0005","GHSA-test-0009"],["GHSA-test-0009"]]}}' '
r = rows["npm:widget"]
assert r["status"] == "behind", r
assert "fixes GHSA-test-0001, GHSA-test-0002, GHSA-test-0003 (+2 more), per OSV; no wait" in r["note"], r
assert sorted(r["advisories"]) == ["GHSA-test-000%d" % i for i in range(1, 6)], r'

# 5: a failed lookup leaves the row behind and says so: not in the fixture,
# HTTP 500, not JSON, the wrong number of results.
adv_fail='
r = rows["npm:widget"]
assert r["status"] == "behind", r
assert "advisory lookup failed" in r["note"].lower(), r
assert "advisories" not in r, r'
adv_case "#308 lookup missing from the fixture: behind, lookup failed" 1 \
  '{"young":["npm"],"raw":{"npm":"missing"}}' "$adv_fail"
adv_case "#308 lookup answers HTTP 500: behind, lookup failed" 1 \
  '{"young":["npm"],"raw":{"npm":{"status":500}}}' "$adv_fail"
adv_case "#308 lookup answers text that is not JSON: behind, lookup failed" 1 \
  '{"young":["npm"],"raw":{"npm":"this is not json"}}' "$adv_fail"
adv_case "#308 lookup answers one result for two queries: behind, lookup failed" 1 \
  '{"young":["npm"],"raw":{"npm":{"results":[{}]}}}' "$adv_fail"

# 6: next_page_token on the pinned version's answer: the list is incomplete.
adv_case "#308 next_page_token on the pinned answer: behind, lookup failed" 1 \
  '{"young":["npm"],"answers":{"npm":[["GHSA-test-0001"],[]]},"token":["npm"]}' "$adv_fail"

# 7: behind for more than 3 days: no POST is made. The fixture holds none, and
# the run neither reports a missing entry nor mentions advisories.
adv_case "#308 a row behind for more than 3 days makes no lookup" 1 \
  '{"old":["npm"]}' '
r = rows["npm:widget"]
assert r["status"] == "behind", r
assert not any(k.startswith("POST ") for k in up), up.keys()
low = out.lower()
assert "not in --upstream" not in low and "advisory" not in low and "osv" not in low, out'

# 8: names and versions. A Go module is asked about without the leading v; the
# Go toolchain as both stdlib and toolchain, without "go"; an advisory under
# either name counts.
adv_case "#308 Go module asked about without the leading v; advisory counts" 1 \
  '{"young":["gomod"],"answers":{"gomod":[["GO-2026-7038"],[]]}}' '
r = rows["gomod:golang.org/x/net"]
assert r["status"] == "behind" and "GO-2026-7038" in r["note"], r'
adv_case "#308 Go toolchain: an advisory under stdlib counts" 1 \
  '{"young":["go"],"answers":{"go":[["GO-2026-7037"],[],[],[]]}}' '
r = rows["go:go.mod"]
assert r["status"] == "behind" and "GO-2026-7037" in r["note"], r'
adv_case "#308 Go toolchain: an advisory under toolchain counts" 1 \
  '{"young":["go"],"answers":{"go":[[],[],["GO-2026-7049"],[]]}}' '
r = rows["go:go.mod"]
assert r["status"] == "behind" and "GO-2026-7049" in r["note"], r'

# 9: npm and PyPI together, ecosystems spelt npm and PyPI.
adv_case "#308 npm and PyPI rows each skip the wait on their own advisory" 1 \
  '{"young":["npm","pypi"],"answers":{"npm":[["GHSA-test-0101"],[]],"pypi":[["PYSEC-2026-1"],[]]}}' '
assert rows["npm:widget"]["status"] == "behind" and "GHSA-test-0101" in rows["npm:widget"]["note"], rows["npm:widget"]
assert rows["pypi:gadget"]["status"] == "behind" and "PYSEC-2026-1" in rows["pypi:gadget"]["note"], rows["pypi:gadget"]
posts = [k for k in up if k.startswith("POST ")]
assert any("\"ecosystem\":\"npm\"" in k for k in posts) and any("\"ecosystem\":\"PyPI\"" in k for k in posts), posts'

# 10: a tool row and an action row under 3 days old: waiting, and the note
# says no advisory lookup exists for this kind of row.
adv_ta_root="$work/adv-ta-repo"
mkdir -p "$adv_ta_root/scripts" "$adv_ta_root/.github/workflows" "$adv_ta_root/supply-chain"
printf 'COSIGN_VERSION="v2.4.0"\n' > "$adv_ta_root/scripts/ensure-cosign.sh"
printf 'jobs:\n  a:\n    steps:\n      - uses: actions/checkout@%s # v4.1.0\n' \
  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" > "$adv_ta_root/.github/workflows/ci.yml"
printf 'accepted: []\nunchecked: []\nalpine-branch: {}\n' > "$adv_ta_root/supply-chain/staleness.yml"
python3 -I - > "$work/adv-ta.json" <<'PYEOF'
import json
c = {"commit": {"committer": {"date": "2026-12-11T00:00:00Z"}}}
print(json.dumps({
  "https://api.github.com/repos/sigstore/cosign/releases/latest": {"tag_name": "v2.4.1"},
  "https://api.github.com/repos/sigstore/cosign/tags?per_page=100": [{"name": "v2.4.0"}, {"name": "v2.4.1"}],
  "https://api.github.com/repos/sigstore/cosign/commits/v2.4.1": c,
  "https://api.github.com/repos/actions/checkout/tags?per_page=100": [{"name": "v4.1.0"}, {"name": "v4.1.1"}],
  "https://api.github.com/repos/actions/checkout/commits/v4.1.1": c,
}))
PYEOF
ta_code=0
ta_out="$(python3 "$check" --root "$adv_ta_root" --upstream "$work/adv-ta.json" --today 2026-12-12 \
  --json "$work/adv-ta-rows.json" 2>&1)" || ta_code=$?
if [ "$ta_code" = 0 ] && python3 -I - "$work/adv-ta-rows.json" <<'PYEOF' 2>&1
import json, sys
rows = {r["id"]: r for r in json.load(open(sys.argv[1]))["rows"]}
for rid in ("tool:cosign", "action:actions/checkout#ci.yml"):
    r = rows[rid]
    assert r["status"] == "waiting", r
    assert "no advisory lookup exists" in r["note"].lower(), r
PYEOF
then echo "ok   #308 tool and action rows under 3 days old: waiting, no advisory lookup exists"; pass=$((pass + 1))
else echo "FAIL #308 tool and action rows under 3 days old: exit $ta_code, want 0"; echo "$ta_out" | sed 's/^/       /'; fail=$((fail + 1)); fi

# ---------------------------------------------------------------------------
# #320: a rate-limited GitHub answer is told apart from a real unknown date.
# A local server plays api.github.com (the run's urlopen is pointed at it, so
# nothing leaves this host). The tool row tool:cosign is pinned at v1.0.0;
# releases/latest says v1.1.0 (behind), then the tag lookup that finds the
# release date is answered by the mode under test.
#   limited403  403, X-RateLimit-Remaining: 0, X-RateLimit-Reset: <reset>
#   limited429  429, Retry-After: 60 (longer than a wait is worth), Reset header
#   retry429    first tag lookup 429 with Retry-After: 1, then 200 and a date
#   latest403   releases/latest itself is rate-limited (403, Remaining 0, Reset)
#   plain403    403 with none of the rate-limit headers
#   current     releases/latest is the pin itself (no further lookups)
# ---------------------------------------------------------------------------
gh_reset_epoch=1797096840   # 2026-12-12 17:34:00 UTC
cat > "$work/gh.py" <<'PYEOF'
import http.server, sys, threading
mode, log, reset = sys.argv[1], sys.argv[2], sys.argv[3]
lock = threading.Lock()
tagcalls = [0]
class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def log_message(self, *a): pass
    def reply(self, code, body=b"", headers=()):
        self.send_response(code)
        for k, v in headers:
            self.send_header(k, v)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers(); self.wfile.write(body)
    def do_GET(self):
        with lock, open(log, "a") as f:
            f.write("REQ " + self.path + "\n")
        if mode == "latest403" and self.path.endswith("/releases/latest"):
            return self.reply(403, b'{"message":"API rate limit exceeded"}',
                              [("X-RateLimit-Remaining", "0"), ("X-RateLimit-Reset", reset)])
        if self.path.endswith("/releases/latest"):
            tag = "v1.0.0" if mode == "current" else "v1.1.0"
            return self.reply(200, ('{"tag_name":"%s"}' % tag).encode())
        if mode == "retry429":
            if "/commits/" in self.path:
                return self.reply(200, b'{"commit":{"committer":{"date":"2026-11-01T00:00:00Z"}}}')
            tagcalls[0] += 1
            if tagcalls[0] == 1:
                return self.reply(429, b'{"message":"secondary rate limit"}', [("Retry-After", "1")])
            return self.reply(200, b'[{"name":"v1.0.0"},{"name":"v1.1.0"}]')
        if mode == "limited403":
            return self.reply(403, b'{"message":"API rate limit exceeded"}',
                              [("X-RateLimit-Remaining", "0"), ("X-RateLimit-Reset", reset)])
        if mode == "limited429":
            return self.reply(429, b'{"message":"secondary rate limit"}',
                              [("Retry-After", "60"), ("X-RateLimit-Reset", reset)])
        if mode == "plain403":
            return self.reply(403, b'{"message":"Forbidden"}')
        self.reply(404, b"{}")
srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), H)
print(srv.server_address[1], flush=True)
srv.serve_forever()
PYEOF
cat > "$work/gh_run.py" <<'PYEOF'
# argv: check port root json-out. Runs main() with api.github.com redirected
# to the local server; prints main's output; exits with main's code.
import importlib.util, sys, time
# Fake clock (#342): retry pauses and the 6 s deadline run on fake time.
now = [1000.0]
time.monotonic = lambda: now[0]
time.sleep = lambda s: now.__setitem__(0, now[0] + s)
spec = importlib.util.spec_from_file_location("staleness_check", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
port = sys.argv[2]
real = sc.urlopen
def local(req, timeout):
    import urllib.request
    url = req.full_url.replace("https://api.github.com", "http://127.0.0.1:" + port)
    assert "127.0.0.1" in url, "a request left this host: " + req.full_url
    return real(urllib.request.Request(url, headers=dict(req.header_items()), method=req.get_method()), timeout)
sc.urlopen = local
sys.exit(sc.main(["staleness-check", "--root", sys.argv[3], "--json", sys.argv[4],
                  "--today", "2026-12-12", "--deadline", "6"]))
PYEOF
gh_root="$work/gh-repo"
mkdir -p "$gh_root/scripts" "$gh_root/supply-chain"
printf 'COSIGN_VERSION="v1.0.0"\n' > "$gh_root/scripts/ensure-cosign.sh"
printf 'accepted: []\nunchecked: []\nalpine-branch: {}\n' > "$gh_root/supply-chain/staleness.yml"

# gh_run <mode> <token or empty> -> $gh_out, $gh_code, $work/gh-rows.json, $gh_log
gh_run() {
  local mode="$1" token="$2" portfile="$work/ghport.$RANDOM"
  gh_log="$work/gh-$mode.log"; : > "$gh_log"
  python3 -I "$work/gh.py" "$mode" "$gh_log" "$gh_reset_epoch" > "$portfile" &
  srv_pids+=($!)
  for _ in $(seq 50); do [ -s "$portfile" ] && break; sleep 0.1; done
  rm -f "$work/gh-rows.json"
  gh_code=0
  gh_out="$(env -u GITHUB_TOKEN ${token:+GITHUB_TOKEN="$token"} python3 -I "$work/gh_run.py" \
    "$check" "$(head -n1 "$portfile")" "$gh_root" "$work/gh-rows.json" 2>&1)" || gh_code=$?
}
# gh_case <name> <python-assertions>: sees out, code, log (list of paths), row, rowtext
gh_case() {
  local name="$1" body="$2"
  if python3 -I - "$gh_out" "$gh_code" "$gh_log" "$work/gh-rows.json" "$body" <<'PYEOF'
import json, sys
out, code, logpath, rowsp, body = sys.argv[1], int(sys.argv[2]), sys.argv[3], sys.argv[4], sys.argv[5]
log = [l[4:] for l in open(logpath).read().splitlines() if l.startswith("REQ ")]
lookups = [p for p in log if not p.endswith("/releases/latest")]
row = {r["id"]: r for r in json.load(open(rowsp))["rows"]}["tool:cosign"]
rowtext = json.dumps(row).lower()
exec(body)
PYEOF
  then echo "ok   $name"; pass=$((pass + 1))
  else echo "FAIL $name"; echo "$gh_out" | sed 's/^/       /'; fail=$((fail + 1)); fi
}

gh_run limited403 ""
gh_case "#320 403 with X-RateLimit-Remaining 0: one lookup, not a retry loop" '
assert len(lookups) == 1, ("retried a spent limit: %r" % lookups)'
gh_case "#320 rate-limited row carries date_unknown_reason and rate_limit_reset_utc" '
assert row.get("date_unknown_reason") == "github-rate-limit", row
assert row.get("rate_limit_reset_utc") == "17:34", row'
gh_case "#320 rate-limited row still counts as behind and the run fails closed" '
assert row["status"] == "behind" and code == 1, (row, code)'

gh_run limited429 ""
gh_case "#320 429 with Retry-After: one lookup, request limit wording, still behind" '
assert len(lookups) == 1, ("retried a spent limit: %r" % lookups)
assert row.get("date_unknown_reason") == "github-rate-limit", row
assert row.get("rate_limit_reset_utc") == "17:34", row
assert row["status"] == "behind", row'

gh_run retry429 ""
gh_case "#320 Retry-After of 1 s is waited out and retried once: two tag lookups, a dated row" '
tags = [p for p in lookups if "/tags" in p]
assert len(tags) == 2, ("want one retry, got %r" % lookups)
assert row.get("released", "").startswith("2026-11-01"), row
assert "date_unknown_reason" not in row, row'

gh_run latest403 ""
gh_case "#320 rate-limited releases/latest: the note says request limit and the reset, no internal marker" '
n = (row.get("note") or "").lower()
assert row["status"] == "unverifiable", row
assert "request limit" in n and "17:34" in n, row
assert "github-rate-limit reset=" not in n and "1797096840" not in rowtext, row'

gh_run plain403 ""
gh_case "#320 plain 403 without rate-limit headers: old words, retried, still behind" '
assert len(lookups) > 1, ("a plain 403 must still be retried: %r" % lookups)
assert "date_unknown_reason" not in row and "rate_limit_reset_utc" not in row, row
assert "request limit" not in rowtext and "github_token" not in rowtext, row
assert row["status"] == "behind" and code == 1, (row, code)'

gh_run current "fake-token-not-real"
gh_case "#320 run with GITHUB_TOKEN says once it is logged in, never the token" '
lines = [l for l in out.lower().splitlines() if "logged in" in l]
assert len(lines) == 1 and "anonymous" not in out.lower(), out
assert "fake-token-not-real" not in out, "token value printed"
assert "fake-token-not-real" not in open(sys.argv[4]).read(), "token value in --json"'

gh_run current ""
gh_case "#320 run without GITHUB_TOKEN says once it is anonymous" '
lines = [l for l in out.lower().splitlines() if "anonymous" in l]
assert len(lines) == 1 and "logged in" not in out.lower(), out'

# ---------------------------------------------------------------------------
# #309: a tool row (ruff) is dated and waits like any other row, and one whose
# date cannot be read says so in its note. Offline: --upstream, fixed --today.
# ---------------------------------------------------------------------------
cat > "$work/ruff.py" <<'PYEOF'
import json, os, subprocess, sys, tempfile
check, scen = sys.argv[1:3]
date = "2026-11-20T00:00:00Z" if scen == "old" else "2026-11-29T00:00:00Z"
root = tempfile.mkdtemp(dir=sys.argv[3])
os.makedirs(os.path.join(root, "scripts"))
with open(os.path.join(root, "scripts", "ensure-ruff.sh"), "w") as f:
    f.write('RUFF_VERSION="0.17.6"\n')   # ruff tags carry no `v`
api = "https://api.github.com/repos/astral-sh/ruff"
fx = {f"{api}/releases/latest": {"tag_name": "0.17.7"}}
if scen != "undated":   # undated: the tag list and the commit are not served
    fx[f"{api}/tags?per_page=100"] = [{"name": t} for t in ("0.17.5", "0.17.6", "0.17.7")]
    fx[f"{api}/commits/0.17.7"] = {"commit": {"committer": {"date": date}}}
fxp, rows_p = os.path.join(root, "upstream.json"), os.path.join(root, "rows.json")
with open(fxp, "w") as f:
    json.dump(fx, f)
p = subprocess.run([sys.executable, check, "--root", root, "--upstream", fxp,
                    "--today", "2026-11-30", "--json", rows_p], capture_output=True, text=True)
with open(rows_p) as f:
    row = {r["id"]: r for r in json.load(f)["rows"]}["tool:ruff"]
note, ctx = row.get("note") or "", f"exit {p.returncode}; row {row}"
if scen == "young":
    assert row["status"] == "waiting" and p.returncode == 0, ctx
    assert (row.get("released") or "").startswith("2026-11-29"), ctx
else:
    assert row["status"] == "behind" and p.returncode == 1, ctx
if scen == "old":
    assert (row.get("released") or "").startswith("2026-11-20"), ctx
    assert "could not be read" not in note, ctx
if scen == "undated":
    assert not row.get("released") and "date could not be read" in note, ctx
    assert "date could not be read" in p.stdout, "the printed report must say so: " + p.stdout
PYEOF
ruff_case() {  # ruff_case <name> <scenario>
  if python3 -I "$work/ruff.py" "$check" "$2" "$work" >"$work/ruff.out" 2>&1; then
    echo "ok   $1"; pass=$((pass + 1))
  else
    echo "FAIL $1"; tail -n 4 "$work/ruff.out" | cut -c1-400 | sed 's/^/       /'; fail=$((fail + 1))
  fi
}
ruff_case "#309 ruff under 3 days old: waiting" young
ruff_case "#309 ruff over 3 days old: behind, dated" old
ruff_case "#309 ruff whose date cannot be read: behind, and the report says so" undated

echo "$pass passed, $fail failed"
[ "$fail" = 0 ]
