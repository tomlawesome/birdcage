#!/usr/bin/env bash
# Checks on .gitlab-ci.yml and supply-chain/policy-files.txt that no job can
# make for itself (#207 audit, GP3-F1 and GP3-F2).
#
# 1. Every job that runs on the docker CLI image runs on the same tag and
#    digest as the release jobs' .dind image. test:release-scripts exists to
#    catch tool differences on the release image (#158); on a floating tag it
#    can pass while the release image differs.
# 2. The policy file list names the quarantine and flake gates and the
#    release-candidate script, so editing any of them moves the policy digest.
#
# 3. (#283) release:gitlab runs on an image pinned by tag and digest and
#    installs nothing.
# 4. (#284) sync:mirror-to-github runs on a digest-pinned image and installs
#    nothing at job time (a binary fetched at a fixed version and checked
#    against a committed sha256 is fine).
# 5. (#285) release:attest runs on $GOLANG_IMAGE (digest-pinned), installs
#    nothing, signs with a hash-pinned cosign and takes the password on stdin;
#    test:signing-scripts runs the signing suites on the same image.
# 6. (#286) scan:trivy-images can fail the pipeline.
#
# Runs in lint:scripts (every scripts/*.test.sh); needs python3 with PyYAML.
set -euo pipefail

# Every scratch file or folder this suite makes is added to `scratch`, and
# this one EXIT trap removes them all. A second `trap ... EXIT` would replace
# it and leak the rest (#300).
scratch=()
trap 'rm -rf "${scratch[@]}"' EXIT

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
ci="$repo_root/.gitlab-ci.yml"
policy="$repo_root/supply-chain/policy-files.txt"
pass=0; fail=0

tf() { if "$@"; then echo 0; else echo 1; fi; }  # tf <test...>: prints 0 or 1 for check
check() { # name, ok(0/1), detail
  if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"
  else fail=$((fail + 1)); echo "FAIL $1: $3"; fi
}

# Prints "<job>\t<tag>\t<digest or ->" for .dind and for each job on the
# docker CLI image, after expanding the file's own global variables.
report="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
gvars = {k: str(v) for k, v in (doc.get("variables") or {}).items()}

def expand(s):
    for _ in range(5):
        s = re.sub(r"\$\{?(\w+)\}?", lambda m: gvars.get(m.group(1), m.group(0)), s)
    return s

def image_of(job):
    img = job.get("image")
    if isinstance(img, dict):
        img = img.get("name")
    return img

def split(ref):
    m = re.search(r"docker:([^@\s]+?)(?:@(sha256:[0-9a-f]{64}))?$", ref)
    return (m.group(1), m.group(2) or "-") if m else (ref, "-")

dind = expand(image_of(doc[".dind"]))
print("\t".join([".dind", *split(dind)]))
for name, job in doc.items():
    if not isinstance(job, dict) or name == ".dind":
        continue
    raw = image_of(job)
    if not isinstance(raw, str):
        continue
    if "DOCKER_CLI_IMAGE" in raw or re.search(r"docker:[^/\s]*-cli", expand(raw)):
        print("\t".join([name, *split(expand(raw))]))
PY
)" || { echo "FAIL could not read $ci"; exit 1; }

dind_tag=""; dind_digest=""; jobs=0
while IFS=$'\t' read -r name tag digest; do
  if [ "$name" = ".dind" ]; then dind_tag="$tag"; dind_digest="$digest"; continue; fi
  jobs=$((jobs + 1))
  if [ "$tag" = "$dind_tag" ] && [ "$digest" = "$dind_digest" ] && [ "$digest" != "-" ]; then
    check "$name runs on the .dind image" 0 ""
  else
    check "$name runs on the .dind image" 1 "has tag=$tag digest=$digest, .dind has tag=$dind_tag digest=$dind_digest"
  fi
done <<< "$report"

# release:attest left this list for $GOLANG_IMAGE (#285); one job remains.
want=test:release-scripts
if grep -q "^$want"$'\t' <<< "$report"; then check "$want is checked" 0 ""
else check "$want is checked" 1 "not found among docker CLI image jobs"; fi

for f in scripts/quarantine.txt scripts/ci/quarantine-pattern.sh \
         scripts/ci/flake-check.sh scripts/release-candidate.sh; do
  if grep -qxF "$f" "$policy"; then check "policy-files.txt lists $f" 0 ""
  else check "policy-files.txt lists $f" 1 "not listed"; fi
  [ -e "$repo_root/$f" ] || check "$f exists" 1 "listed file missing from tree"
done

# 3. The static scanners block (#199): lint:static-scan is not allow_failure,
#    and lint:go runs the gosec scan without --report-only.
scan="$(python3 -I - "$ci" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
print("allow_failure=%s" % doc["lint:static-scan"].get("allow_failure", False))
for line in doc["lint:go"].get("script") or []:
    if isinstance(line, str):
        for l in line.splitlines():
            if "static-scan.sh" in l:
                print("go-scan-line=" + l.strip())
            if "golangci-lint run" in l:
                print("go-lint-line=" + l.strip())
PY
)" || { echo "FAIL could not read lint jobs from $ci"; exit 1; }

if grep -qx 'allow_failure=\(False\|false\)' <<< "$scan"; then
  check "lint:static-scan is not allow_failure" 0 ""
else
  check "lint:static-scan is not allow_failure" 1 "$(grep '^allow_failure=' <<< "$scan")"
fi
if grep -q '^go-scan-line=.*gosec.*--report-only' <<< "$scan"; then
  check "lint:go does not pass --report-only to the gosec scan" 1 "$(grep -- '--report-only' <<< "$scan")"
else
  check "lint:go does not pass --report-only to the gosec scan" 0 ""
fi
if grep -qx 'go-scan-line=scripts/static-scan.sh gosec' <<< "$scan"; then
  check "lint:go runs scripts/static-scan.sh gosec" 0 ""
else
  check "lint:go runs scripts/static-scan.sh gosec" 1 "no such script line"
fi

# 4. dupl (#200) blocks: lint:go runs the dupl scan without --report-only
#    (pipeline 4781 measured 0 at a ceiling of 0), and its main
#    golangci-lint line disables dupl (as gosec).
if grep -qx 'go-scan-line=scripts/static-scan.sh dupl' <<< "$scan"; then
  check "lint:go runs scripts/static-scan.sh dupl, blocking" 0 ""
else
  check "lint:go runs scripts/static-scan.sh dupl, blocking" 1 "$(grep 'static-scan.sh dupl' <<< "$scan" || echo 'no such script line')"
fi
if grep '^go-lint-line=' <<< "$scan" | grep -v -- '--enable-only' | grep -- '--disable[ =][a-z,]*dupl' >/dev/null; then
  check "lint:go main golangci-lint line disables dupl" 0 ""
else
  check "lint:go main golangci-lint line disables dupl" 1 "$(grep '^go-lint-line=' <<< "$scan")"
fi

# 5. knip runs sandboxed (#200, owner 57a): own package, locked install, no
#    secrets, no cache push, nothing downstream depends on it.
knip="$(python3 -I - "$ci" "$repo_root" <<'PY'
import json, os, re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
root = sys.argv[2]
job = doc.get("lint:knip")
print("exists=%s" % (isinstance(job, dict)))
job = job if isinstance(job, dict) else {}
lines = []
for line in job.get("script") or []:
    if isinstance(line, str):
        lines += [l.strip() for l in line.splitlines()]
for l in lines:
    if re.search(r"\bnpm\s+ci\b", l):
        print("npm-ci=" + l)
    if re.search(r"\bnpm\s+audit\s+signatures\b", l):
        print("audit-sig=" + l)
cache = job.get("cache")
for c in (cache if isinstance(cache, list) else [cache] if cache else []):
    if isinstance(c, dict) and c.get("policy", "pull-push") != "pull":
        print("cache-push=%s" % c.get("policy", "pull-push"))
for name, other in doc.items():
    if name == "lint:knip" or not isinstance(other, dict):
        continue
    needs = other.get("needs") or []
    for n in needs if isinstance(needs, list) else [needs]:
        n = n.get("job") if isinstance(n, dict) else n
        if n == "lint:knip":
            print("needed-by=" + name)
for k, v in (job.get("variables") or {}).items():
    print("var=%s" % k)
    if re.search(r"TOKEN|SECRET|PASSWORD|PASSWD|KEY|CREDENTIAL|CERT", k, re.I) \
            or isinstance(v, dict):
        print("secret-var=%s" % k)

def load(path):
    try:
        return json.load(open(os.path.join(root, path)))
    except (OSError, ValueError):
        return None
kp = load("ci/knip/package.json")
if kp is None:
    print("knip-pkg=missing")
else:
    v = {**(kp.get("dependencies") or {}), **(kp.get("devDependencies") or {})}.get("knip")
    print("knip-version=%s" % v)
fp = load("frontend/package.json") or {}
for sec in ("dependencies", "devDependencies", "optionalDependencies", "peerDependencies"):
    if "knip" in (fp.get(sec) or {}):
        print("knip-in-frontend=" + sec)
PY
)" || { echo "FAIL could not read lint:knip from $ci"; exit 1; }

if grep -qx 'exists=True' <<< "$knip"; then
  check "lint:knip exists" 0 ""
else
  check "lint:knip exists" 1 "no such job"
fi
if grep -q '^npm-ci=' <<< "$knip" && ! grep '^npm-ci=' <<< "$knip" | grep -v -- '--ignore-scripts' >/dev/null; then
  check "every npm ci in lint:knip has --ignore-scripts" 0 ""
else
  check "every npm ci in lint:knip has --ignore-scripts" 1 "$(grep '^npm-ci=' <<< "$knip" | grep -v -- '--ignore-scripts' || echo 'no npm ci line')"
fi
if grep -q '^audit-sig=' <<< "$knip"; then
  check "lint:knip runs npm audit signatures" 0 ""
else
  check "lint:knip runs npm audit signatures" 1 "no such script line"
fi
if grep -q '^cache-push=' <<< "$knip"; then
  check "lint:knip has no cache with a push policy" 1 "$(grep '^cache-push=' <<< "$knip")"
else
  check "lint:knip has no cache with a push policy" 0 ""
fi
if grep -q '^needed-by=' <<< "$knip"; then
  check "no job needs lint:knip" 1 "$(grep '^needed-by=' <<< "$knip" | tr '\n' ' ')"
else
  check "no job needs lint:knip" 0 ""
fi
if grep -qx 'exists=True' <<< "$knip" && ! grep -q '^secret-var=' <<< "$knip"; then
  check "lint:knip defines no secret variables" 0 ""
else
  check "lint:knip defines no secret variables" 1 "$(grep '^secret-var=' <<< "$knip" | tr '\n' ' ')job missing or has secret-like variables"
fi
if grep -qE '^knip-version=[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$' <<< "$knip"; then
  check "ci/knip/package.json pins knip exactly" 0 ""
else
  check "ci/knip/package.json pins knip exactly" 1 "$(grep '^knip-' <<< "$knip" | head -1)"
fi
if grep -q '^knip-in-frontend=' <<< "$knip"; then
  check "knip is not in frontend/package.json" 1 "$(grep '^knip-in-frontend=' <<< "$knip")"
else
  check "knip is not in frontend/package.json" 0 ""
fi

# 5c. knip and Semgrep block (#199, #200): neither job is allow_failure, both
#     still keep their JSON report directory, and the Semgrep run that decides
#     the result filters at ERROR severity. The report run does not filter, so
#     findings below ERROR stay in the JSON.
blk="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
for name, key, rdir in (("lint:knip", "knip", "knip-report/"), ("lint:semgrep", "semgrep", "semgrep-report/")):
    job = doc.get(name)
    job = job if isinstance(job, dict) else {}
    print("%s-allow-failure=%s" % (key, job.get("allow_failure", False)))
    art = job.get("artifacts") or {}
    print("%s-artifact=%s" % (key, rdir in [str(x) for x in (art.get("paths") or [])]))
job = doc.get("lint:semgrep")
job = job if isinstance(job, dict) else {}
lines = []
for line in job.get("script") or []:
    if isinstance(line, str):
        lines += [l.strip() for l in line.splitlines()]
sev = re.compile(r"--severity[ =]ERROR\b")
for l in lines:
    if "semgrep" not in l or "scan" not in l:
        continue
    if "--error" in l:
        print("semgrep-gate-%s=%s" % ("ok" if sev.search(l) else "bad", l))
    if "--output" in l and "semgrep-report" in l and "--severity" in l:
        print("semgrep-report-filtered=" + l)
PY
)" || { echo "FAIL could not read knip/semgrep jobs from $ci"; exit 1; }
for kj in knip semgrep; do
  if grep -qx "$kj-allow-failure=\(False\|false\)" <<< "$blk"; then
    check "lint:$kj is not allow_failure" 0 ""
  else
    check "lint:$kj is not allow_failure" 1 "$(grep "^$kj-allow-failure=" <<< "$blk")"
  fi
  if grep -qx "$kj-artifact=True" <<< "$blk"; then
    check "lint:$kj keeps $kj-report/ as an artifact" 0 ""
  else
    check "lint:$kj keeps $kj-report/ as an artifact" 1 "$kj-report/ not under artifacts.paths"
  fi
done
if grep -q '^semgrep-gate-ok=' <<< "$blk" && ! grep -q '^semgrep-gate-bad=' <<< "$blk"; then
  check "lint:semgrep gating run filters at --severity ERROR" 0 ""
else
  check "lint:semgrep gating run filters at --severity ERROR" 1 "$(grep '^semgrep-gate-bad=' <<< "$blk" | head -1 || true) (every semgrep scan with --error needs --severity ERROR, and one must exist)"
fi
if grep -q '^semgrep-report-filtered=' <<< "$blk"; then
  check "lint:semgrep JSON report is not severity-filtered" 1 "$(grep '^semgrep-report-filtered=' <<< "$blk")"
else
  check "lint:semgrep JSON report is not severity-filtered" 0 ""
fi

# 5b. squawk (#199 item 5, owner decision 69a): same sandbox as knip, own
#     package, report-only, over the Postgres migrations. Written from the
#     specification before the job exists.
sq="$(python3 -I - "$ci" "$repo_root" <<'PY'
import json, os, re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
root = sys.argv[2]
J = "lint:squawk"
job = doc.get(J)
print("exists=%s" % (isinstance(job, dict)))
job = job if isinstance(job, dict) else {}
print("allow-failure=%s" % job.get("allow_failure"))
lines = []
for line in job.get("script") or []:
    if isinstance(line, str):
        lines += [l.strip() for l in line.splitlines()]
for l in lines:
    if re.search(r"\bnpm\s+ci\b", l):
        print("npm-ci=" + l)
    if re.search(r"\bnpm\s+audit\s+signatures\b", l):
        print("audit-sig=" + l)
    if "squawk" in l and "internal/db/migrations/postgres/" in l and "sqlite" not in l:
        print("scans-postgres=" + l)
    if "licence-check-npm.sh" in l:
        print("licence-check=" + l)
art = job.get("artifacts") or {}
if any("squawk-report" in str(p) for p in (art.get("paths") or [])) \
        and art.get("when") == "always" and art.get("expire_in") == "30 days":
    print("artifact-ok=1")
cache = job.get("cache")
for c in (cache if isinstance(cache, list) else [cache] if cache else []):
    if isinstance(c, dict) and c.get("policy", "pull-push") != "pull":
        print("cache-push=%s" % c.get("policy", "pull-push"))
for name, other in doc.items():
    if name == J or not isinstance(other, dict):
        continue
    needs = other.get("needs") or []
    for n in needs if isinstance(needs, list) else [needs]:
        n = n.get("job") if isinstance(n, dict) else n
        if n == J:
            print("needed-by=" + name)
for k, v in (job.get("variables") or {}).items():
    if re.search(r"TOKEN|SECRET|PASSWORD|PASSWD|KEY|CREDENTIAL|CERT", k, re.I) \
            or isinstance(v, dict):
        print("secret-var=%s" % k)

def load(path):
    try:
        return json.load(open(os.path.join(root, path)))
    except (OSError, ValueError):
        return None
kp = load("ci/squawk/package.json")
if kp is None:
    print("squawk-pkg=missing")
else:
    v = {**(kp.get("dependencies") or {}), **(kp.get("devDependencies") or {})}.get("squawk-cli")
    print("squawk-version=%s" % v)
print("lock=%s" % os.path.exists(os.path.join(root, "ci/squawk/package-lock.json")))
fp = load("frontend/package.json") or {}
for sec in ("dependencies", "devDependencies", "optionalDependencies", "peerDependencies"):
    if "squawk-cli" in (fp.get(sec) or {}):
        print("squawk-in-frontend=" + sec)
def txt(p):
    try:
        return open(os.path.join(root, p)).read()
    except OSError:
        return ""
inv = txt("supply-chain/dependency-inventory.md")
print("inventory-row=%s" % bool(re.search(r"^\|[^|]*\|\s*`squawk", inv, re.M)))
print("policy-listed=%s" % ("ci/squawk/package.json" in txt("supply-chain/policy-files.txt").split()))
print("hops-row=%s" % ("`lint:squawk`" in txt("docs/ci-hops.md")))
PY
)" || { echo "FAIL could not read lint:squawk from $ci"; exit 1; }

chk() { # name, grep-pattern (must match), detail
  if grep -qE "$2" <<< "$sq"; then check "$1" 0 ""; else check "$1" 1 "$3"; fi
}
chk "lint:squawk exists" '^exists=True$' "no such job"
chk "lint:squawk is not allow_failure (#199 blocks)" '^allow-failure=(False|None)$' "$(grep '^allow-failure=' <<< "$sq")"
if grep -q '^npm-ci=' <<< "$sq" && ! grep '^npm-ci=' <<< "$sq" | grep -v -- '--ignore-scripts' >/dev/null; then
  check "every npm ci in lint:squawk has --ignore-scripts" 0 ""
else
  check "every npm ci in lint:squawk has --ignore-scripts" 1 "$(grep '^npm-ci=' <<< "$sq" | grep -v -- '--ignore-scripts' || echo 'no npm ci line')"
fi
chk "lint:squawk runs npm audit signatures" '^audit-sig=' "no such script line"
chk "lint:squawk runs the npm licence check" '^licence-check=' "no such script line"
chk "lint:squawk scans internal/db/migrations/postgres/" '^scans-postgres=' "no squawk line over the postgres dir"
chk "lint:squawk keeps squawk-report/ for 30 days, when always" '^artifact-ok=1$' "artifact missing or wrong"
if grep -q '^cache-push=' <<< "$sq"; then
  check "lint:squawk has no cache with a push policy" 1 "$(grep '^cache-push=' <<< "$sq")"
else
  check "lint:squawk has no cache with a push policy" 0 ""
fi
if grep -q '^needed-by=' <<< "$sq"; then
  check "no job needs lint:squawk" 1 "$(grep '^needed-by=' <<< "$sq" | tr '\n' ' ')"
else
  check "no job needs lint:squawk" 0 ""
fi
if grep -qx 'exists=True' <<< "$sq" && ! grep -q '^secret-var=' <<< "$sq"; then
  check "lint:squawk defines no secret variables" 0 ""
else
  check "lint:squawk defines no secret variables" 1 "job missing or has secret-like variables"
fi
chk "ci/squawk/package.json pins squawk-cli exactly 2.73.0" '^squawk-version=2\.73\.0$' "$(grep '^squawk-' <<< "$sq" | head -1)"
chk "ci/squawk/package-lock.json exists" '^lock=True$' "missing"
if grep -q '^squawk-in-frontend=' <<< "$sq"; then
  check "squawk-cli is not in frontend/package.json" 1 "$(grep '^squawk-in-frontend=' <<< "$sq")"
else
  check "squawk-cli is not in frontend/package.json" 0 ""
fi
chk "dependency-inventory.md has a squawk row" '^inventory-row=True$' "no row"
chk "policy-files.txt lists ci/squawk/package.json" '^policy-listed=True$' "not listed"
chk "docs/ci-hops.md has a lint:squawk row" '^hops-row=True$' "no row"

# 6. Trivy (#199 items 1-3, owner decision 66a): report-first jobs, installed
#    only through scripts/ensure-trivy.sh. Written from the specification
#    before the jobs exist.
trivy="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
raw = open(sys.argv[1]).read()

def text(v):
    if v is None: return ""
    if isinstance(v, str): return v
    if isinstance(v, list): return "\n".join(text(x) for x in v)
    if isinstance(v, dict): return "\n".join(text(x) for x in v.values())
    return str(v)

def line(k, v): print(f"{k}\t{v}")

line("aquasec_image", "1" if re.search(r"aquasec(security)?/trivy", raw) else "0")
line("trivy_action", "1" if "trivy-action" in raw else "0")
names = []
for name, job in doc.items():
    if not isinstance(job, dict) or name.startswith("."):
        continue
    scripts = text(job.get("before_script")) + "\n" + text(job.get("script"))
    if not re.search(r"\btrivy\b", scripts):
        continue
    names.append(name)
    j = "j:" + name
    line(j + ":scripts", scripts.replace("\n", ";"))
    line(j + ":allow_failure", str(job.get("allow_failure", "")))
    line(j + ":cache", "1" if job.get("cache") else "0")
    needs = job.get("needs") or []
    nn = [n.get("job") if isinstance(n, dict) else n for n in needs]
    line(j + ":needs", ",".join(str(n) for n in nn))
    art = job.get("artifacts") or {}
    line(j + ":artifact_paths", text(art.get("paths")).replace("\n", ","))
line("jobs", ",".join(names))
PY
)" || { echo "FAIL could not read trivy jobs from $ci"; exit 1; }
tget() { printf '%s\n' "$trivy" | awk -F'\t' -v k="$1" '$1==k{sub(/^[^\t]*\t/,""); print; exit}'; }

# Jobs by what they run. Several jobs may do the same kind of scan.
cfg_jobs=""; fs_jobs=""; img_jobs=""
for j in $(tr ',' ' ' <<< "$(tget jobs)"); do
  s="$(tget "j:$j:scripts")"
  grep -qE 'trivy +config\b' <<< "$s" && cfg_jobs="$cfg_jobs $j"
  grep -qE 'trivy +fs\b' <<< "$s" && fs_jobs="$fs_jobs $j"
  grep -qE 'trivy +image\b' <<< "$s" && img_jobs="$img_jobs $j"
done
all_jobs="$(tr ',' ' ' <<< "$(tget jobs)")"

[ -n "$cfg_jobs" ] && r=0 || r=1
check "a job runs trivy config (Dockerfile misconfiguration)" "$r" "no job runs 'trivy config'"
r=1
for j in $cfg_jobs; do grep -qE 'trivy +config\b.*(Dockerfile|build|\. *(;|$))' <<< "$(tget "j:$j:scripts")" && r=0; done
check "trivy config is pointed at the repo's Dockerfiles (build/ or the repo)" "$r" "trivy config names no Dockerfile path"

[ -n "$fs_jobs" ] && r=0 || r=1
check "a job runs trivy fs (npm lockfile and Go modules)" "$r" "no job runs 'trivy fs'"
r=1
for j in $fs_jobs; do grep -qE -- '--scanners[ =]vuln,license' <<< "$(tget "j:$j:scripts")" && r=0; done
check "trivy fs runs with --scanners vuln,license" "$r" "no trivy fs line names --scanners vuln,license"

[ -n "$img_jobs" ] && r=0 || r=1
check "a job runs trivy image (the images build:images builds)" "$r" "no job runs 'trivy image'"
r=1
for j in $img_jobs; do
  grep -qw 'build:images' <<< "$(tr ',' ' ' <<< "$(tget "j:$j:needs")")" && r=0
done
check "the trivy image job needs build:images" "$r" "needs: $(for j in $img_jobs; do tget "j:$j:needs"; done)"
r=1
for j in $img_jobs; do
  s="$(tget "j:$j:scripts")"; all=0
  for img in birdcage mockingbird nightjar smb-lure holder opencanary; do
    grep -qE "(^|[^A-Za-z0-9_-])$img([^A-Za-z0-9_-]|$)" <<< "$s" || all=1
  done
  [ "$all" = 0 ] && r=0
done
check "the trivy image job covers birdcage mockingbird nightjar smb-lure holder opencanary" "$r" "not all six image names appear in a trivy image job"

check "no job pulls an aquasec/trivy image" "$(tf [ "$(tget aquasec_image)" = 0 ])" "aquasec/trivy named in $ci"
check "no job uses trivy-action" "$(tf [ "$(tget trivy_action)" = 0 ])" "trivy-action named in $ci"

# Every Trivy job: installs only via ensure-trivy.sh, report-first, severity
# named, JSON report kept, database cached.
[ -n "$all_jobs" ] && r=0 || r=1
check "at least one Trivy job exists" "$r" "no job runs trivy"
for j in $all_jobs; do
  s="$(tget "j:$j:scripts")"
  check "$j installs trivy via scripts/ensure-trivy.sh" \
    "$(grep -q 'scripts/ensure-trivy.sh' <<< "$s"; echo $?)" "scripts/ensure-trivy.sh not in the job"
  check "$j is not allow_failure (#199 blocks)" \
    "$(tf [ "$(tget "j:$j:allow_failure")" != True ])" "allow_failure is '$(tget "j:$j:allow_failure")'"
  check "$j keeps a JSON report as an artifact" \
    "$([ -n "$(tget "j:$j:artifact_paths")" ] && grep -qE -- '(--format|-f)[ =]json' <<< "$s"; echo $?)" \
    "artifact paths '$(tget "j:$j:artifact_paths")' / no --format json"
  check "$j names --severity HIGH,CRITICAL" \
    "$(grep -qE -- '--severity[ =]"?HIGH,CRITICAL' <<< "$s"; echo $?)" "no --severity HIGH,CRITICAL"
  check "$j caches the vulnerability database through cache:" \
    "$(tf [ "$(tget "j:$j:cache")" = 1 ])" "no cache: entry"
done

# The Trivy database cache is kept apart for protected and unprotected refs
# (#199): a pipeline on any pushed branch can write a cache, and the blocking
# scans on protected refs must never read one an unprotected ref wrote. Every
# cache (in the shared anchor or in a job's own override) whose paths include
# .trivy-cache/ needs a key containing $CI_COMMIT_REF_PROTECTED.
trivy_cache_keys() { # <ci file>: prints "found N" then one "bad <where> <key>" per offender
  python3 -I - "$1" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
found, bad = 0, []
def walk(node, where):
    global found
    if isinstance(node, dict):
        for k, v in node.items():
            if k == "cache":
                for c in (v if isinstance(v, list) else [v]):
                    if not isinstance(c, dict):
                        continue
                    paths = c.get("paths") or []
                    if any(".trivy-cache" in str(p) for p in paths):
                        found += 1
                        key = c.get("key")
                        if isinstance(key, dict):
                            key = key.get("files") and "" or key.get("prefix", "")
                        if "$CI_COMMIT_REF_PROTECTED" not in str(key or ""):
                            bad.append(f"{where} key={key!r}")
            else:
                walk(v, where + "." + str(k) if where else str(k))
    elif isinstance(node, list):
        for x in node:
            walk(x, where)
walk(doc, "")
print(f"found {found}")
for b in bad:
    print("bad " + b)
PY
}
tck="$(trivy_cache_keys "$ci")"
check "every cache holding .trivy-cache/ has a key containing \$CI_COMMIT_REF_PROTECTED" \
  "$(tf [ "$(grep -c '^bad ' <<< "$tck")" = 0 ] )" "$(grep '^bad ' <<< "$tck" | tr '\n' ' ')"
check "at least one cache holds .trivy-cache/ (the key check above reads something)" \
  "$(tf [ "$(sed -n 's/^found //p' <<< "$tck")" -ge 1 ])" "no cache with .trivy-cache/ found"
# Planted defects: the check must catch a constant key in the anchor, and a
# job that overrides the shared cache with a key that drops the variable.
planted_anchor="$(trivy_cache_keys <(sed 's/\$CI_COMMIT_REF_PROTECTED//g' "$ci"))"
check "planted defect: a constant key on the shared Trivy cache is caught" \
  "$(tf [ "$(grep -c '^bad ' <<< "$planted_anchor")" -ge 1 ])" "constant key not flagged"
planted_job="$(trivy_cache_keys <(cat "$ci"; printf '%s\n' 'planted:trivy-override:' '  script: [true]' '  cache:' '    key: trivy-db' '    paths: [.trivy-cache/]'))"
check "planted defect: a job overriding the cache without the variable is caught" \
  "$(tf [ "$(grep -c '^bad planted' <<< "$planted_job")" -ge 1 ])" "override not flagged"

# The database is cached, never committed.
tracked="$(git -C "$repo_root" ls-files | grep -E '(^|/)(trivy-db|db\.tar\.gz)|\.db$' || true)"
check "no Trivy database path is tracked in git (trivy-db, db.tar.gz, *.db)" \
  "$(tf [ -z "$tracked" ])" "tracked: $tracked"

# Trivy's ignore list is .trivyignore.yaml only (#199 triage): the YAML form
# can scope an entry to paths, which the plain .trivyignore cannot, so a
# misconfiguration accepted for one Dockerfile does not hide it in another.
# Every entry has a statement (the reason) and an expired_at date; every
# misconfiguration entry names the files it covers; every trivy command
# passes it with --ignorefile.
check "there is no plain .trivyignore (the YAML file is the only ignore list)" \
  "$(tf [ ! -e "$repo_root/.trivyignore" ])" "found $repo_root/.trivyignore"
ignres="$(python3 -I - "$repo_root" "$ci" <<'PY'
import datetime, os, re, sys, yaml
root, ci = sys.argv[1], sys.argv[2]
path = os.path.join(root, ".trivyignore.yaml")
if not os.path.isfile(path):
    print("missing")
doc = (yaml.safe_load(open(path)) or {}) if os.path.isfile(path) else {}
for sec in ("vulnerabilities", "misconfigurations", "secrets", "licenses"):
    for i, e in enumerate(doc.get(sec) or []):
        tag = "%s[%d] %s" % (sec, i, e.get("id"))
        if not str(e.get("statement") or "").strip():
            print("bad=%s: no statement" % tag)
        exp = e.get("expired_at")
        if not isinstance(exp, (datetime.date, datetime.datetime)) and not re.match(r"^\d{4}-\d{2}-\d{2}$", str(exp or "")):
            print("bad=%s: no expired_at date" % tag)
        if sec == "misconfigurations":
            paths = e.get("paths") or []
            if not paths:
                print("bad=%s: no paths" % tag)
            for q in paths:
                if not os.path.isfile(os.path.join(root, "build", q)) and not os.path.isfile(os.path.join(root, q)):
                    print("bad=%s: path %s does not exist" % (tag, q))
                print("mis=%s %s" % (e.get("id"), os.path.normpath(q)))
        if sec == "vulnerabilities":
            print("vuln=%s" % e.get("id"))
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
cfg = yaml.load(open(ci), Loader=L)
for name, job in cfg.items():
    if not isinstance(job, dict):
        continue
    for l in job.get("script") or []:
        if not isinstance(l, str):
            continue
        for line in l.splitlines():
            if re.search(r"\btrivy\s+(config|fs|image)\b", line) and "--ignorefile .trivyignore.yaml" not in line:
                print("noignore=%s" % name)
PY
)" || { echo "FAIL could not read .trivyignore.yaml"; exit 1; }
check ".trivyignore.yaml exists" "$(grep -qx missing <<< "$ignres" && echo 1 || echo 0)" "missing"
check ".trivyignore.yaml entries carry a statement, an expiry, and (misconfigurations) existing paths" \
  "$(tf [ -z "$(grep '^bad=' <<< "$ignres" || true)" ])" "$({ grep '^bad=' <<< "$ignres" || true; } | tr '\n' ' ')"
check "every trivy command passes --ignorefile .trivyignore.yaml" \
  "$(tf [ -z "$(grep '^noignore=' <<< "$ignres" || true)" ])" "$({ grep '^noignore=' <<< "$ignres" || true; } | sort -u | tr '\n' ' ')"
for id in CVE-2026-115775 CVE-2026-115776 CVE-2026-115778 GHSA-vpp8-g58w-m8mp; do
  check "twisted $id is fixed in 26.10.0, not ignored (#236)" "$(grep -qx "vuln=$id" <<< "$ignres" && echo 1 || echo 0)" "still in vulnerabilities"
done
# DS-0002 (image user is root) is accepted for exactly these six files: the
# five test-only e2e images and smb-lure, whose Dockerfile documents why smbd
# must start as root and how root is contained. Never the birdcage image.
want="$(printf 'mis=DS-0002 %s/Dockerfile\n' e2e-dns e2e-mail e2e-samba e2e-smbclient e2e-snmp smb-lure | sort)"
got="$({ grep '^mis=DS-0002 ' <<< "$ignres" || true; } | sed 's#^mis=DS-0002 build/#mis=DS-0002 #' | sort)"
check "DS-0002 is ignored for exactly the five e2e images and smb-lure" "$(tf [ "$want" = "$got" ])" "got: $(tr '\n' ' ' <<< "$got")"

# 7. Inventory and staleness (#199 item 3): Trivy has a row like gitleaks, and
#    scripts/staleness-check.py reads the pin the way it reads the other ensure
#    scripts' (read_version_var on scripts/ensure-<tool>.sh, variable
#    <TOOL>_VERSION, a tool:<name> row from check_tools).
inv="$repo_root/supply-chain/dependency-inventory.md"
check "dependency-inventory.md has a Trivy row naming scripts/ensure-trivy.sh" \
  "$(grep -E "^\\| *[0-9]+ *\\| *\`trivy\`" "$inv" | grep 'scripts/ensure-trivy.sh' >/dev/null; echo $?)" "no table row for \`trivy\` naming scripts/ensure-trivy.sh"
pin="$(python3 -I - "$here/staleness-check.py" "$repo_root" <<'PY' 2>&1 || true
import importlib.util, json, os, sys
spec = importlib.util.spec_from_file_location("sc", sys.argv[1])
sc = importlib.util.module_from_spec(spec); spec.loader.exec_module(sc)
root = sys.argv[2]
class F:
    def get(self, url, headers=None):
        return True, json.dumps({"tag_name": "v9.9.9"}).encode(), None
    def head_digest(self, url, headers=None):
        return False, None, "HTTP 404"
v = sc.read_version_var(os.path.join(root, "scripts", "ensure-trivy.sh"), "TRIVY_VERSION")
rows = [r for r in sc.check_tools(root, F()) if r.id == "tool:trivy"]
print("pin=%s rows=%d status=%s" % (v, len(rows), rows[0].status if rows else "-"))
PY
)"
check "staleness-check.py reads TRIVY_VERSION from scripts/ensure-trivy.sh (0.77.0) into a tool:trivy row" \
  "$(grep -qE '^pin=v?0\.77\.0 rows=1 status=behind$' <<< "$pin"; echo $?)" "$pin"

# 8. Registry credentials reach $CI_REGISTRY only (#199). Trivy v0.77.0 adds
#    TRIVY_USERNAME/TRIVY_PASSWORD (--username/--password) as basic auth on
#    every registry it contacts, including the vulnerability-DB registries
#    (pkg/remote/remote.go authOptions, used by pkg/db Download), so those
#    would carry the job token off this host. scan:trivy-images instead gets
#    a DOCKER_CONFIG whose auths name $CI_REGISTRY only, and no Trivy job
#    sets credentials in variables, before_script or flags.
creds="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
doc = yaml.load(open(sys.argv[1]), Loader=L)
def lines(job, key):
    out = []
    for l in job.get(key) or []:
        if isinstance(l, str):
            out += l.splitlines()
    return out
for name, job in doc.items():
    if not isinstance(job, dict):
        continue
    text = "\n".join(lines(job, "script") + lines(job, "before_script"))
    if "trivy" not in text and name != "scan:trivy-images":
        continue
    for k in (job.get("variables") or {}):
        if re.match(r"TRIVY_(USERNAME|PASSWORD|REGISTRY_TOKEN)$", k):
            print("cred-var=%s:%s" % (name, k))
    for l in lines(job, "before_script"):
        if re.search(r"CI_REGISTRY_PASSWORD|CI_JOB_TOKEN|TRIVY_PASSWORD", l):
            print("cred-before=%s" % name)
    for l in lines(job, "script"):
        if re.search(r"\btrivy\b.*(--username|--password|--registry-token)", l):
            print("cred-flag=%s" % name)
        if re.search(r"\bTRIVY_(USERNAME|PASSWORD|REGISTRY_TOKEN)=", l):
            print("cred-inline=%s" % name)
    if name == "scan:trivy-images":
        s = "\n".join(lines(job, "script"))
        print("docker-config=%s" % bool(re.search(r"DOCKER_CONFIG=", s)))
        print("auths-ci-registry=%s" % bool(re.search(r"auths.*\$\{?CI_REGISTRY\}?", s, re.S)))
PY
)" || { echo "FAIL could not read Trivy jobs from $ci"; exit 1; }
if grep -q '^cred-' <<< "$creds"; then
  check "no Trivy job passes registry credentials by variable, before_script or flag" 1 "$(grep '^cred-' <<< "$creds" | tr '\n' ' ')"
else
  check "no Trivy job passes registry credentials by variable, before_script or flag" 0 ""
fi
check "scan:trivy-images sets DOCKER_CONFIG in its script" "$(grep -qx 'docker-config=True' <<< "$creds"; echo $?)" "$creds"
check "scan:trivy-images's docker config auths name \$CI_REGISTRY" "$(grep -qx 'auths-ci-registry=True' <<< "$creds"; echo $?)" "$creds"

# 9. Semgrep CE (#199, owner decision 70a): job on the official
#    image pinned by digest, logged out, metrics off, rule sets fetched at run
#    time. Written from the specification before the job exists.
sg="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
gvars = {k: str(v) for k, v in (doc.get("variables") or {}).items()}
def expand(s):
    for _ in range(5):
        s = re.sub(r"\$\{?(\w+)\}?", lambda m: gvars.get(m.group(1), m.group(0)), s)
    return s
print("var-image=%s" % gvars.get("SEMGREP_IMAGE", ""))
job = doc.get("lint:semgrep")
print("exists=%s" % isinstance(job, dict))
job = job if isinstance(job, dict) else {}
img = job.get("image")
if isinstance(img, dict):
    img = img.get("name")
print("image=%s" % expand(img) if isinstance(img, str) else "image=")
print("allow-failure=%s" % job.get("allow_failure"))
print("stage=%s" % job.get("stage"))
lines = []
for line in job.get("script") or []:
    if isinstance(line, str):
        lines += [l.strip() for l in line.splitlines()]
for l in lines:
    print("line=" + l)
    if re.search(r"\bsemgrep\s+(scan|ci)\b", l):
        print("scan=" + l)
for l in lines:
    if re.search(r"semgrep\s+login|SEMGREP_APP_TOKEN", l):
        print("login=" + l)
    if re.search(r";\s*rc=\$\?", l):
        print("semi-rc=" + l)
    if re.search(r"\|\|\s*rc=\$\?", l):
        print("or-rc=" + l)
    if re.search(r"exit\s+\$\{rc:-0\}", l):
        print("exit-rc=" + l)
for k, v in (job.get("variables") or {}).items():
    if re.search(r"TOKEN|SECRET|PASSWORD|PASSWD|KEY|CREDENTIAL|CERT", k, re.I) or isinstance(v, dict):
        print("secret-var=%s" % k)
if "cache" in job:
    print("cache=1")
for name, other in doc.items():
    if name == "lint:semgrep" or not isinstance(other, dict):
        continue
    needs = other.get("needs") or []
    for n in needs if isinstance(needs, list) else [needs]:
        n = n.get("job") if isinstance(n, dict) else n
        if n == "lint:semgrep":
            print("needed-by=" + name)
art = job.get("artifacts") or {}
print("art-paths=%s" % " ".join(art.get("paths") or []))
print("art-expire=%s" % art.get("expire_in"))
print("art-when=%s" % art.get("when"))
PY
)" || { echo "FAIL could not read lint:semgrep from $ci"; exit 1; }
sgl() { grep "^$1=" <<< "$sg" || true; }
check "lint:semgrep exists" "$(grep -qx 'exists=True' <<< "$sg"; echo $?)" "no such job"
check "lint:semgrep is in the lint stage" "$(grep -qx 'stage=lint' <<< "$sg"; echo $?)" "$(sgl stage)"
check "SEMGREP_IMAGE pins semgrep/semgrep:1.185.0 by @sha256 digest" \
  "$(grep -qE '^var-image=semgrep/semgrep:1\.185\.0@sha256:[0-9a-f]{64}$' <<< "$sg"; echo $?)" "$(sgl var-image)"
check "lint:semgrep runs on that pinned image" \
  "$(grep -qE '^image=semgrep/semgrep:1\.185\.0@sha256:[0-9a-f]{64}$' <<< "$sg"; echo $?)" "$(sgl image)"
check "no :latest semgrep image anywhere in $ci" "$(tf bash -c '! grep -qE "semgrep/semgrep:latest" "$1"' _ "$ci")" "semgrep/semgrep:latest named"
scans="$(sgl scan)"
check "lint:semgrep has at least one semgrep scan command" "$(tf [ -n "$scans" ])" "no semgrep scan line"
r=0; [ -n "$scans" ] || r=1
while IFS= read -r l; do [ -z "$l" ] || grep -q -- '--metrics=off' <<< "$l" || r=1; done <<< "$scans"
check "every semgrep command passes --metrics=off" "$r" "$scans"
check "lint:semgrep uses p/golang" "$(grep -q 'config[ =]p/golang' <<< "$scans"; echo $?)" "$scans"
check "lint:semgrep uses p/typescript" "$(grep -q 'config[ =]p/typescript' <<< "$scans"; echo $?)" "$scans"
check "lint:semgrep never logs in or uses SEMGREP_APP_TOKEN" "$(tf [ -z "$(sgl login)" ])" "$(sgl login)"
check "lint:semgrep defines no secret-like variables" "$(tf [ -z "$(sgl secret-var)" ])" "$(sgl secret-var)"
check "lint:semgrep has no cache" "$(tf [ -z "$(sgl cache)" ])" "cache set"
check "no job needs lint:semgrep" "$(tf [ -z "$(sgl needed-by)" ])" "$(sgl needed-by | tr '\n' ' ')"
check "lint:semgrep keeps semgrep-report/ for 30 days, when always" \
  "$(grep -qE '^art-paths=.*semgrep-report/?( |$)' <<< "$sg" && grep -qx 'art-expire=30 days' <<< "$sg" && grep -qx 'art-when=always' <<< "$sg"; echo $?)" "$(sgl art-paths) $(sgl art-expire) $(sgl art-when)"
check "lint:semgrep writes the JSON report to semgrep-report/semgrep.json" \
  "$(grep -q 'semgrep-report/semgrep.json' <<< "$scans"; echo $?)" "$scans"
check "lint:semgrep keeps the exit code with '|| rc=\$?' and 'exit \${rc:-0}'" \
  "$(grep -q '^or-rc=' <<< "$sg" && grep -q '^exit-rc=' <<< "$sg"; echo $?)" "no '|| rc=\$?' / exit \${rc:-0}"
check "lint:semgrep does not capture the exit code with '; rc=\$?'" "$(tf [ -z "$(sgl semi-rc)" ])" "$(sgl semi-rc)"
check "dependency-inventory.md has a semgrep row 253 naming 1.185.0 and the Semgrep Rules License" \
  "$(grep -E '^\| *253 *\| *`semgrep`' "$inv" | grep '1\.185\.0' >/dev/null && grep -E '^\| *253 *\| *`semgrep`' "$inv" | grep 'Semgrep Rules License' >/dev/null; echo $?)" "no row 253 for \`semgrep\`"
check "docs/ci-hops.md has a lint:semgrep row" \
  "$(grep -qE '^\| *`lint:semgrep` *\|' "$repo_root/docs/ci-hops.md"; echo $?)" "no lint:semgrep row"

# 7. Supply-chain pins (#234, #181). pin_failures <ci file> prints one line
#    per breach: PYTHON_ALPINE_IMAGE without a sha256 digest (as
#    DOCKER_CLI_IMAGE has), or a `pip install` without --require-hashes.
pin_failures() {
  python3 -I - "$1" <<'PY'
import re, sys
text = open(sys.argv[1]).read()
m = re.search(r"^\s*PYTHON_ALPINE_IMAGE:\s*(\S+)", text, re.M)
if not m or not re.fullmatch(r"python:[^@\s]+@sha256:[0-9a-f]{64}", m.group(1).strip("'\"")):
    print("PYTHON_ALPINE_IMAGE is not python:<tag>@sha256:<digest>: %s" % (m.group(1) if m else "missing"))
for n, line in enumerate(text.splitlines(), 1):
    code = line.split("#", 1)[0]
    if re.search(r"\bpip3?\s+install\b", code) and "--require-hashes" not in code:
        print("line %d: pip install without --require-hashes: %s" % (n, line.strip()))
PY
}
pf="$(pin_failures "$ci")"
check "PYTHON_ALPINE_IMAGE is pinned by sha256 digest" "$(tf bash -c '! grep -q "^PYTHON_ALPINE_IMAGE" <<< "$1"' _ "$pf")" "$(grep '^PYTHON_ALPINE_IMAGE' <<< "$pf")"
check "every pip install in .gitlab-ci.yml uses --require-hashes" "$(tf bash -c '! grep -q "pip install" <<< "$1"' _ "$pf")" "$(grep 'pip install' <<< "$pf" | head -3 | tr '\n' ';')"

# Self-test: the checks above must fail on a digest-less image and on a bare
# pip install, so they cannot pass by finding nothing.
st="$(mktemp -d)"; scratch+=("$st")
sed -E 's#^(\s*PYTHON_ALPINE_IMAGE:\s*python:[^@[:space:]]+)@sha256:[0-9a-f]{64}#\1#' "$ci" > "$st/nodigest.yml"
check "self-test: a PYTHON_ALPINE_IMAGE without digest is caught" \
  "$(tf bash -c 'grep -q "^PYTHON_ALPINE_IMAGE" <<< "$1"' _ "$(pin_failures "$st/nodigest.yml")")" "not caught"
{ cat "$ci"; printf '\n_selftest:\n  script:\n    - pip install pyyaml\n'; } > "$st/barepip.yml"
check "self-test: a bare pip install pyyaml is caught" \
  "$(tf bash -c 'grep -q "pip install pyyaml" <<< "$1"' _ "$(pin_failures "$st/barepip.yml")")" "not caught"
printf 'variables:\n  PYTHON_ALPINE_IMAGE: python:3.15-alpine@sha256:%064d\nj:\n  script:\n    - pip install --require-hashes -r r.txt\n' 0 > "$st/good.yml"
check "self-test: a pinned image and hashed pip install pass" "$(tf [ -z "$(pin_failures "$st/good.yml")" ])" "$(pin_failures "$st/good.yml")"

# 8. Every script line parses as a string (#234). GitLab refuses a job whose
#    script, before_script or after_script holds a non-string item; an
#    unquoted "pip install --only-binary :all:" parses as a mapping.
script_nonstrings() {
  python3 -I - "$1" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
def bad(v):
    if isinstance(v, str) or v is None:
        return False
    if isinstance(v, list):
        return any(bad(x) for x in v)
    return True
for name, job in doc.items():
    if not isinstance(job, dict):
        continue
    for key in ("script", "before_script", "after_script"):
        if key in job and bad(job[key]):
            print("%s:%s holds a non-string item" % (name, key))
PY
}
check "every script line in .gitlab-ci.yml parses as a string" "$(tf [ -z "$(script_nonstrings "$ci")" ])" "$(script_nonstrings "$ci" | head -3 | tr '\n' ';')"
st2="$(mktemp -d)"; scratch+=("$st2")
printf 'j:\n  before_script:\n    - pip install --only-binary :all: -r x\n  script:\n    - echo ok\n' > "$st2/bad.yml"
printf 'j:\n  before_script:\n    - "pip install --only-binary :all: -r x"\n  script:\n    - [echo, ok]\n' > "$st2/good.yml"
check "self-test: an unquoted 'pip install --only-binary :all:' line is caught" \
  "$(tf bash -c 'grep -q "j:before_script" <<< "$1"' _ "$(script_nonstrings "$st2/bad.yml")")" "not caught"
check "self-test: a quoted line and a nested list of strings pass" "$(tf [ -z "$(script_nonstrings "$st2/good.yml")" ])" "$(script_nonstrings "$st2/good.yml")"

# 6. (#258 D-F3) A job on the fast gate (extends .dev-landing-check: 5-minute
#    timeout, "under 40 s" rule) must not run a suite whose script under test
#    waits 40 s or more on purpose (`timeout 90 git fetch` in fetch-omv-source.sh).
slow="$(python3 -I - "$ci" "$repo_root" <<'PY'
import os, re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
doc = yaml.load(open(sys.argv[1]), Loader=L)
root = sys.argv[2]
for name, job in doc.items():
    if not isinstance(job, dict):
        continue
    ext = job.get("extends") or []
    if isinstance(ext, str):
        ext = [ext]
    if ".dev-landing-check" not in ext:
        continue
    text = "\n".join(l for k in ("before_script", "script") for l in (job.get(k) or []) if isinstance(l, str))
    for suite in re.findall(r"scripts/[\w./-]+\.test\.sh", text):
        tested = os.path.join(root, suite[:-len(".test.sh")] + ".sh")
        if not os.path.exists(tested):
            continue
        for m in re.finditer(r"\btimeout\s+(\d+)\b", open(tested).read()):
            if int(m.group(1)) >= 40:
                print("%s runs %s, whose script waits %ss" % (name, suite, m.group(1)))
PY
)"
check "no fast-gate job runs a suite whose script waits 40 s or more" "$(tf [ -z "$slow" ])" "$(tr '\n' ';' <<< "$slow")"

# 7. (#258 PF4-F2) e2e:persona's browser step mounts frontend/node_modules/
#    playwright (scripts/e2e/persona.sh refuses without it), and the job needs
#    only build:images, so the job must install it itself (npm ci) or be handed
#    it through E2E_PLAYWRIGHT.
pers="$(python3 -I - "$ci" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
doc = yaml.load(open(sys.argv[1]), Loader=L)
j = doc["e2e:persona"]
text = "\n".join(l for k in ("before_script", "script") for l in (j.get(k) or []) if isinstance(l, str))
print("npm-ci" if "npm ci" in text else "no-npm-ci")
print("var" if "E2E_PLAYWRIGHT" in (j.get("variables") or {}) else "no-var")
PY
)"
check "e2e:persona installs playwright (npm ci) or sets E2E_PLAYWRIGHT for persona.sh" \
  "$(tf bash -c 'grep -qx "npm-ci" <<< "$1" || grep -qx "var" <<< "$1"' _ "$pers")" "neither npm ci in the job nor E2E_PLAYWRIGHT; persona.sh needs frontend/node_modules/playwright"

# 8. (#258 SEC-7) lint:fixture-scope never runs the checkout's own
#    scripts/responder-scope-check.py (a change could neuter it in the same
#    commit): it always runs the copy on a protected ref, fetched with
#    `git fetch --depth=1 origin refs/heads/<ref>` and read with
#    `git show FETCH_HEAD:scripts/responder-scope-check.py`. The ref is the MR
#    target branch, else CI_COMMIT_BRANCH, and must be batch-a, batch-b, dev,
#    preview or main; anything else, no branch at all, or a blank MR target
#    (CI_MERGE_REQUEST_IID set) is refused. A failed fetch, a missing, empty or
#    over-1-MiB file is refused. No URL, host or token is involved.
#    How it is tested: the job's own lines run in a scratch git repo whose
#    `origin` is a local bare repo (one per scenario). PATH holds only a stub
#    python3 and pip plus symlinks to the few real tools the lines use, so no
#    real python3 is needed there; the stub records, in $MARK_DIR/ran, the
#    "# MARK:" line of the file it was handed and exits with its "# EXIT:" line.
fx="$(mktemp -d)"; scratch+=("$fx")
python3 -I - "$ci" "$fx/job.sh" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
job = yaml.load(open(sys.argv[1]), Loader=L)["lint:fixture-scope"]
lines = [l for k in ("before_script", "script") for l in (job.get(k) or []) if isinstance(l, str)]
open(sys.argv[2], "w").write("\n".join(lines) + "\n")
PY
mkdir -p "$fx/bin" "$fx/tree/scripts"
for tool_ in git sh mktemp wc cat grep sed head tail rm mkdir cp tr cut awk date dirname basename env ls touch test true false expr sort uniq; do
  p_="$(command -v "$tool_" 2>/dev/null)"; case "$p_" in /*) ln -sf "$p_" "$fx/bin/$tool_" ;; esac
done
printf '#!/bin/sh\nexit 0\n' > "$fx/bin/pip"
cat > "$fx/bin/python3" <<'STUB'
#!/bin/sh
for a in "$@"; do
  if [ "$a" = -c ]; then echo inline > "$MARK_DIR/inline"; exit 0; fi
done
f=""
for a in "$@"; do case "$a" in -*) ;; *) f="$a"; break ;; esac; done
[ -f "$f" ] || exit 2
m="$(sed -n 's/^# MARK: //p' "$f" | head -1)"; e="$(sed -n 's/^# EXIT: //p' "$f" | head -1)"
printf '%s\n' "$m" > "$MARK_DIR/ran"
exit "${e:-0}"
STUB
chmod +x "$fx/bin/pip" "$fx/bin/python3"
printf '# MARK: local\n# EXIT: 0\n' > "$fx/tree/scripts/responder-scope-check.py"
mkorigin() { # mkorigin <name> <ok|fail|missing|empty|big>: a bare repo with the five protected branches (and feature/x)
  local name="$1" kind="$2" w="$fx/w-$1" b
  git init -q "$w"; git -C "$w" config user.email t@example.invalid; git -C "$w" config user.name t
  for b in batch-a batch-b dev preview main feature/x; do
    git -C "$w" checkout -q --orphan "$b"
    git -C "$w" rm -rfq --cached . >/dev/null 2>&1 || true
    find "$w" -mindepth 1 -maxdepth 1 ! -name .git -exec rm -rf {} +
    mkdir -p "$w/scripts"
    case "$kind" in
      ok)      printf '# MARK: fetched:%s\n# EXIT: 0\n' "$b" > "$w/scripts/responder-scope-check.py" ;;
      fail)    printf '# MARK: fetched:%s\n# EXIT: 1\n' "$b" > "$w/scripts/responder-scope-check.py" ;;
      missing) printf 'nothing here\n' > "$w/scripts/other.txt" ;;
      empty)   : > "$w/scripts/responder-scope-check.py" ;;
      big)     { printf '# MARK: fetched:%s\n# EXIT: 0\n#' "$b"; head -c $((1024 * 1024 + 10)) /dev/zero | tr '\0' x; printf '\n'; } > "$w/scripts/responder-scope-check.py" ;;
    esac
    git -C "$w" add -A; git -C "$w" commit -q --allow-empty -m "$b" >/dev/null 2>&1
  done
  git clone -q --bare "$w" "$fx/origin-$name.git" 2>/dev/null
}
for k in ok fail missing empty big; do mkorigin "$k" "$k"; done
runjob() { # runjob <origin-kind> [VAR=val...] -> exit code of the job's lines in a scratch git repo
  local kind="$1"; shift
  rm -rf "${fx:?}/run"; mkdir -p "$fx/run/mark"; cp -a "$fx/tree/." "$fx/run/"; cp "$repo_root/.gitlab-ci.yml" "$fx/run/"
  git -C "$fx/run" init -q; git -C "$fx/run" remote add origin "$fx/origin-$kind.git"
  ( cd "$fx/run" && timeout 60 env -i PATH="$fx/bin" HOME="$fx" MARK_DIR="$fx/run/mark" RESPONDER_SCOPE_TOKEN="$fx/none" "$@" /bin/sh -e "$fx/job.sh" ) >"$fx/job.out" 2>&1
}
ran() { cat "$fx/run/mark/ran" 2>/dev/null | head -1; }
nopy() { PATH="$fx/bin" command -v python3 | grep -x "$fx/bin/python3" >/dev/null; }
check "check 8 runs with only the stub python3 on the job's PATH" "$(tf nopy)" "a real python3 is reachable"

# refusals: nothing may run, and the checkout's copy never does
refused() { # refused <label> <kind> [VAR=val...]
  local label="$1" kind="$2"; shift 2
  runjob "$kind" "$@" && rc=0 || rc=$?
  check "$label: exit 1, and no copy of the check runs" "$(tf bash -c '[ "$1" -eq 1 ] && [ ! -e "$2/ran" ]' _ $rc "$fx/run/mark")" "job exit $rc, ran: $(ran): $(tail -c 200 "$fx/job.out")"
}
refused "a branch pipeline on a feature branch" ok CI_COMMIT_BRANCH=feature/x
refused "no branch variable at all" ok
refused "a blank MR target with CI_MERGE_REQUEST_IID set (CI_COMMIT_BRANCH=main)" ok CI_MERGE_REQUEST_IID=5 CI_MERGE_REQUEST_TARGET_BRANCH_NAME= CI_COMMIT_BRANCH=main
refused "an MR target of my-branch" ok CI_MERGE_REQUEST_IID=5 CI_MERGE_REQUEST_TARGET_BRANCH_NAME=my-branch
refused "an MR target of feature/x, which exists on origin" ok CI_MERGE_REQUEST_IID=5 CI_MERGE_REQUEST_TARGET_BRANCH_NAME=feature/x

# each protected ref is accepted, fetched, and its copy (not the checkout's) is what runs
for br in batch-a batch-b dev preview main; do
  runjob ok CI_MERGE_REQUEST_IID=5 CI_MERGE_REQUEST_TARGET_BRANCH_NAME="$br" && rc=0 || rc=$?
  check "MR target $br: the copy fetched from refs/heads/$br runs, not the checkout's" "$(tf bash -c '[ "$1" -eq 0 ] && [ "$2" = "fetched:$3" ]' _ $rc "$(ran)" "$br")" "job exit $rc, ran: '$(ran)': $(tail -c 200 "$fx/job.out")"
done
for br in dev main; do
  runjob ok CI_COMMIT_BRANCH="$br" && rc=0 || rc=$?
  check "a branch pipeline on $br fetches refs/heads/$br and runs that copy" "$(tf bash -c '[ "$1" -eq 0 ] && [ "$2" = "fetched:$3" ]' _ $rc "$(ran)" "$br")" "job exit $rc, ran: '$(ran)': $(tail -c 200 "$fx/job.out")"
done
runjob ok CI_MERGE_REQUEST_IID=5 CI_MERGE_REQUEST_TARGET_BRANCH_NAME=batch-b CI_COMMIT_BRANCH=feature/x && rc=0 || rc=$?
check "the MR target wins over CI_COMMIT_BRANCH" "$(tf bash -c '[ "$1" -eq 0 ] && [ "$2" = "fetched:batch-b" ]' _ $rc "$(ran)")" "job exit $rc, ran: '$(ran)'"

# a failing fetched check fails the job even though the checkout's copy exits 0
runjob fail CI_COMMIT_BRANCH=main && rc=0 || rc=$?
check "a fetched check that fails makes the job exit 1 (the checkout's copy exits 0)" "$(tf bash -c '[ "$1" -eq 1 ] && [ "$2" = "fetched:main" ]' _ $rc "$(ran)")" "job exit $rc, ran: '$(ran)'"
refused "a ref with no scripts/responder-scope-check.py" missing CI_COMMIT_BRANCH=main
refused "an empty scripts/responder-scope-check.py" empty CI_COMMIT_BRANCH=main
refused "a scripts/responder-scope-check.py over 1 MiB" big CI_COMMIT_BRANCH=main
refused "an origin that cannot be fetched from" nonexistent CI_COMMIT_BRANCH=main

# 8b. (#262) When the target has no copy of the check, the job tries the other
#     protected refs in a fixed order (dev, preview, main, batch-b, batch-a,
#     skipping the target) and runs the first copy found; none refuses. A failed
#     fetch of the target, or a target copy that is empty or too large, is
#     still a hard refusal with no fallback.
mkorigin2() { # mkorigin2 <name> <branch:kind>...: a bare repo holding only the listed branches; kind ok|fail|missing|empty|big
  local name="$1" spec br kind w="$fx/w-$1"; shift
  git init -q "$w"; git -C "$w" config user.email t@example.invalid; git -C "$w" config user.name t
  for spec in "$@"; do
    br="${spec%%:*}"; kind="${spec#*:}"
    git -C "$w" checkout -q --orphan "$br"
    git -C "$w" rm -rfq --cached . >/dev/null 2>&1 || true
    find "$w" -mindepth 1 -maxdepth 1 ! -name .git -exec rm -rf {} +
    mkdir -p "$w/scripts"
    case "$kind" in
      ok)      printf '# MARK: fetched:%s\n# EXIT: 0\n' "$br" > "$w/scripts/responder-scope-check.py" ;;
      fail)    printf '# MARK: fetched:%s\n# EXIT: 1\n' "$br" > "$w/scripts/responder-scope-check.py" ;;
      missing) printf 'nothing here\n' > "$w/scripts/other.txt" ;;
      empty)   : > "$w/scripts/responder-scope-check.py" ;;
      big)     { printf '# MARK: fetched:%s\n# EXIT: 0\n#' "$br"; head -c $((1024 * 1024 + 10)) /dev/zero | tr '\0' x; printf '\n'; } > "$w/scripts/responder-scope-check.py" ;;
    esac
    git -C "$w" add -A; git -C "$w" commit -q --allow-empty -m "$br" >/dev/null 2>&1
  done
  git clone -q --bare "$w" "$fx/origin-$name.git" 2>/dev/null
}
outhas() { grep -qF -- "$1" "$fx/job.out"; }
# fb <label> <origin> <target> <want-exit> <want-mark|-> <fallback-tried yes|no> [msg...]
fb() {
  local label="$1" o="$2" t="$3" wx="$4" wm="$5" tried="$6"; shift 6
  runjob "$o" CI_MERGE_REQUEST_IID=5 CI_MERGE_REQUEST_TARGET_BRANCH_NAME="$t" && rc=0 || rc=$?
  local got; got="$(ran || true)"; [ -n "$got" ] || got=-
  check "$label: exit $wx, ran '$wm'" "$(tf bash -c '[ "$1" -eq "$2" ] && [ "$3" = "$4" ]' _ $rc "$wx" "$got" "$wm")" "job exit $rc, ran: '$got': $(tail -c 300 "$fx/job.out")"
  if [ "$tried" = yes ]; then
    check "$label: says it is trying the other protected refs" "$(tf outhas 'trying the other protected refs')" "no fallback line: $(tail -c 300 "$fx/job.out")"
  else
    check "$label: no fallback is tried" "$(tf bash -c '! grep -qF "trying the other protected refs" "$1"' _ "$fx/job.out")" "fallback attempted: $(tail -c 300 "$fx/job.out")"
  fi
  local m; for m in "$@"; do
    check "$label: output has '$m'" "$(tf outhas "$m")" "missing; output: $(tail -c 300 "$fx/job.out")"
  done
}
none="no protected ref carries scripts/responder-scope-check.py; refusing"
mkorigin2 fb-have     main:ok dev:ok batch-b:ok
mkorigin2 fb-dev      main:missing dev:ok preview:ok batch-b:ok batch-a:ok
mkorigin2 fb-prev     main:missing dev:missing preview:ok batch-b:ok batch-a:ok
mkorigin2 fb-bb       main:missing dev:missing preview:missing batch-b:ok batch-a:ok
mkorigin2 fb-ba       batch-a:missing dev:ok batch-b:ok
mkorigin2 fb-none     main:missing dev:missing preview:missing batch-b:missing batch-a:missing
mkorigin2 fb-nofetch  dev:ok batch-b:ok
mkorigin2 fb-skip     main:missing batch-b:ok
mkorigin2 fb-empty    main:missing dev:empty batch-b:ok
mkorigin2 fb-big      main:missing dev:big batch-b:ok
mkorigin2 fb-fail     main:missing dev:fail batch-b:ok
mkorigin2 fb-tempty   main:empty dev:ok batch-b:ok
mkorigin2 fb-feat     feature/x:missing dev:ok batch-b:ok
fb "target has a copy (dev and batch-b also do)" fb-have main 0 fetched:main no "running the check from main"
fb "target lacks, dev and batch-b both have: dev wins" fb-dev main 0 fetched:dev yes "running the check from dev"
fb "target lacks, dev lacks, preview has: preview wins over batch-b" fb-prev main 0 fetched:preview yes "running the check from preview"
fb "target lacks, only batch-b has" fb-bb main 0 fetched:batch-b yes "running the check from batch-b"
fb "batch-a as target lacks, dev has: dev wins over batch-b" fb-ba batch-a 0 fetched:dev yes "running the check from dev"
fb "no protected ref has a copy (the checkout's copy never runs)" fb-none main 1 - yes "$none"
fb "target branch cannot be fetched (absent on origin), no fallback" fb-nofetch main 1 - no "could not fetch refs/heads/main"
fb "missing fallback branches are skipped (dev, preview absent)" fb-skip main 0 fetched:batch-b yes "running the check from batch-b"
fb "chosen fallback copy (dev) is empty: refused, batch-b is not tried" fb-empty main 1 - yes
fb "chosen fallback copy (dev) is over 1 MiB: refused" fb-big main 1 - yes
fb "a fallback copy (dev) that exits 1 fails the job" fb-fail main 1 fetched:dev yes "running the check from dev"
fb "target's own copy is empty: refused, no fallback" fb-tempty main 1 - no
fb "a feature-branch target is refused even though dev has a copy" fb-feat feature/x 1 - no "is not batch-a, batch-b, dev, preview or main"

# 9. (#187, owner decision 103a) Real Responder is an on-demand job on the
#    protected runner; a synthetic stand-in runs in every pipeline.
#    e2e:poisoner: manual, allow_failure, only in pipelines that reach the
#    protected runner (batch to dev MRs; dev, preview, main pushes), still on
#    the responder-isolated tag and .dind_isolated.
#    e2e:poisoner-synthetic: no responder-isolated tag, not .dind_isolated,
#    runs the poisoner journey (scripts/e2e/poisoner.sh, through
#    poisoner-stack.sh run) in synthetic mode (E2E_POISONER_MODE=synthetic),
#    with no fixture pull or fixture image, on the same rules as the other
#    e2e journeys (e2e:persona).
pz="$(python3 -I - "$ci" <<'PY'
import json, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
doc = yaml.load(open(sys.argv[1]), Loader=L)
def ext(j):
    e = j.get("extends") or []
    return [e] if isinstance(e, str) else list(e)
def text(j):
    return "\n".join(l for k in ("before_script", "script") for l in (j.get(k) or []) if isinstance(l, str)) + json.dumps(j.get("variables") or {})
j = doc.get("e2e:poisoner") or {}
rules = [r for r in (j.get("rules") or []) if isinstance(r, dict)]
live = [r for r in rules if r.get("when") != "never"]
print("live-rules=%s" % ("yes" if live else "no"))
print("live-all-manual=%s" % ("yes" if live and all(r.get("when") == "manual" for r in live) else "no"))
print("live-allow-failure=%s" % ("yes" if j.get("allow_failure") is True else "no"))
rt = json.dumps(rules)
print("live-protected-only=%s" % ("yes" if all(b in rt for b in ("dev", "preview", "main")) and "CI_MERGE_REQUEST_TARGET_BRANCH_NAME" in rt else "no"))
print("live-tag=%s" % ("yes" if j.get("tags") == ["responder-isolated"] else "no"))
print("live-isolated=%s" % ("yes" if ".dind_isolated" in ext(j) else "no"))
z = doc.get("e2e:poisoner-synthetic")
print("syn-exists=%s" % ("yes" if isinstance(z, dict) else "no"))
z = z if isinstance(z, dict) else {}
print("syn-no-tag=%s" % ("yes" if z and "responder-isolated" not in (z.get("tags") or []) else "no"))
print("syn-not-isolated=%s" % ("yes" if z and ".dind_isolated" not in ext(z) else "no"))
zt = text(z)
print("syn-journey=%s" % ("yes" if "poisoner.sh" in zt or "poisoner-stack.sh run" in zt else "no"))
print("syn-mode=%s" % ("yes" if "E2E_POISONER_MODE" in zt and "synthetic" in zt else "no"))
print("syn-no-fixture=%s" % ("yes" if z and "fixture-pull" not in zt and "E2E_POISONER_FIXTURE_IMAGE" not in zt else "no"))
pr = (doc.get("e2e:persona") or {}).get("rules")
print("syn-rules-as-e2e=%s" % ("yes" if z and pr is not None and z.get("rules") == pr else "no"))
PY
)" || pz=""
for k in live-rules live-all-manual live-allow-failure live-protected-only live-tag live-isolated syn-exists syn-no-tag syn-not-isolated syn-journey syn-mode syn-no-fixture syn-rules-as-e2e; do
  check "poisoner jobs (103a): $k" "$(tf grep -qx "$k=yes" <<< "$pz")" "$(grep "^$k=" <<< "$pz" || echo "no report")"
done

# 10. (#187, owner 2026-11-26) The Responder runner reaches GitLab and its
#     registry only, so e2e:poisoner gets every image from the project
#     registry by digest: .dind_isolated names no docker.io, CI_IMAGE_CACHE_*,
#     --registry-mirror or --insecure-registry and takes its images from
#     $CI_REGISTRY_IMAGE; build:isolated-images (ordinary lane, build:images'
#     rules, a dotenv artifact) builds only the e2e helper (the job image and
#     dind are literal pins from build:isolated-base, note 71929); e2e:poisoner needs it, has no `apk add`, takes
#     E2E_HELPER_IMAGE_SOURCE and EGRESS_SELFTEST_IMAGE from the dotenv, and
#     refuses E2E_BACKEND=postgres.
ei="$(python3 -I - "$ci" <<'PY'
import json, re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
doc = yaml.load(open(sys.argv[1]), Loader=L)
def ext(j):
    e = j.get("extends") or []
    return [e] if isinstance(e, str) else list(e)
def text(j):
    return "\n".join(l for k in ("before_script", "script", "after_script") for l in (j.get(k) or []) if isinstance(l, str))
def yn(name, ok): print("%s=%s" % (name, "yes" if ok else "no"))
d = json.dumps(doc.get(".dind_isolated") or {})
yn("tpl-no-docker-io", d != "{}" and "docker.io" not in d)
yn("tpl-no-image-cache", "CI_IMAGE_CACHE" not in d)
yn("tpl-no-registry-mirror", "registry-mirror" not in d)
yn("tpl-no-insecure-registry", "insecure-registry" not in d)
yn("tpl-from-project-registry", "CI_REGISTRY_IMAGE" in d)
b = doc.get("build:isolated-images")
yn("build-exists", isinstance(b, dict))
b = b if isinstance(b, dict) else {}
yn("build-ordinary-lane", bool(b) and ".dind_isolated" not in ext(b) and "responder-isolated" not in (b.get("tags") or []))
yn("build-rules-as-build-images", bool(b) and b.get("rules") is not None and b.get("rules") == (doc.get("build:images") or {}).get("rules"))
yn("build-dotenv", bool(b) and "dotenv" in ((b.get("artifacts") or {}).get("reports") or {}))
bt = text(b) + json.dumps(b.get("variables") or {})
yn("build-helper-only", bool(b) and "helper" in bt.lower() and "ISOLATED_CLI_DIGEST" not in bt and "ISOLATED_DIND_DIGEST" not in bt and "isolated/dind" not in bt and "isolated/cli" not in bt)
e = doc.get("e2e:poisoner") or {}
needs = [(n.get("job") if isinstance(n, dict) else n) for n in (e.get("needs") or [])]
yn("poisoner-needs-build", "build:isolated-images" in needs)
yn("poisoner-no-apk-add", "apk add" not in text(e))
# docker refuses a tag target that is a digest reference, so no pull/tag pair
# in an isolated job may tag to one: not "$X=$X" (same on both sides), not a
# target variable named *DIGEST or *SOURCE, not a literal docker tag ... @sha256.
bad = []
for jn in ("e2e:poisoner", "build:isolated-images", "build:isolated-base"):
    jt = text(doc.get(jn) or {})
    for m in re.finditer(r'"\$\{?([A-Z0-9_]+)\}?=\$\{?([A-Z0-9_]+)\}?"', jt):
        if m.group(1) == m.group(2) or re.search(r"(DIGEST|SOURCE)$", m.group(1)):
            bad.append("%s: pair %s=%s" % (jn, m.group(1), m.group(2)))
    for m in re.finditer(r"docker tag \S+ \S*@(sha256:|\$\{?[A-Z_]*DIGEST)", jt):
        bad.append("%s: %s" % (jn, m.group(0)))
yn("no-digest-tag-target", not bad)
_bt = text(doc.get("build:isolated-base") or {})
# both local images come from `docker build` (a retagged multi-platform index
# is pushed as a single-platform manifest, so publish-image.sh's round trip
# by local Id fails, job 67995); no `docker tag` may create an isolated-*:local.
yn("base-both-built", all(re.search(r"docker build\b[^\n]*--tag isolated-%s:local\b" % n, _bt) for n in ("cli", "dind")))
yn("base-no-tag-local", not re.search(r"docker tag\b[^\n]*isolated-[a-z]+:local", _bt))
_m = re.search(r'tag="[^"\s]*/isolated/\$\{?1\}?:([^"\s]+)"', _bt)
print("BASE_TAG=%s" % (_m.group(1) if _m else ""))
if bad: print("digest-tag-detail=" + "; ".join(bad))
v = e.get("variables") or {}
yn("poisoner-helper-source-from-dotenv", "$" in str(v.get("E2E_HELPER_IMAGE_SOURCE", "")))
yn("poisoner-selftest-image-from-dotenv", "$" in str(v.get("EGRESS_SELFTEST_IMAGE", "")))
yn("poisoner-refuses-postgres", "E2E_BACKEND" in text(e) and "postgres" in text(e))
PY
)" || ei=""
for k in tpl-no-docker-io tpl-no-image-cache tpl-no-registry-mirror tpl-no-insecure-registry tpl-from-project-registry build-exists build-ordinary-lane build-rules-as-build-images build-dotenv build-helper-only poisoner-needs-build poisoner-no-apk-add no-digest-tag-target base-both-built base-no-tag-local poisoner-helper-source-from-dotenv poisoner-selftest-image-from-dotenv poisoner-refuses-postgres; do
  check "registry-only runner (#187): $k" "$(tf grep -qx "$k=yes" <<< "$ei")" "$(grep "^$k=" <<< "$ei" || echo "no report")"
done

# build:isolated-base's tag must be sha-<commit sha> and pass the tag policy
# (job 67939: base-<pipeline> was refused by scripts/image-tag-policy.sh).
bt="$(sed -n 's/^BASE_TAG=//p' <<< "$ei")"
bt_sub="${bt//\$\{CI_COMMIT_SHA\}/0123456789abcdef0123456789abcdef01234567}"; bt_sub="${bt_sub//\$CI_COMMIT_SHA/0123456789abcdef0123456789abcdef01234567}"
check "registry-only runner (#187): build:isolated-base pushes tag sha-<commit sha>" "$(tf bash -c '[[ "$1" =~ ^sha-[0-9a-f]{40}$ ]] && [[ "$2" == *CI_COMMIT_SHA* ]]' _ "$bt_sub" "$bt")" "tag is [$bt]"
check "registry-only runner (#187): that tag passes image_tag_check" "$(tf bash -c '. "$1/scripts/image-tag-policy.sh" && image_tag_check "reg.example.test/g/p/isolated/cli" "$2"' _ "$PWD" "$bt_sub")" "refused: [$bt_sub]"

# 9. (#271) lint:fixture-scope warns, not blocks, on an unapproved scope into the
#    batch branches (note 75572, owner 115a): the check's exit 3 ("no Owner
#    approval and nothing else wrong") is allowed to fail the job
#    (`allow_failure: exit_codes: [3]`, no blanket allow_failure), and the job's
#    script lets exit 3 through only for an MR into / a push to batch-a or
#    batch-b; for MRs into and pushes to dev, preview and main it becomes exit 1.
#    Every other exit code (1, tag rule, parse refusal...) stays a hard failure.
#    Run through check 8's harness: the stub python3 exits with a fetched copy's
#    "# EXIT:" line, here 3, and prints the approval line like the real check.
af="$(python3 -I - "$ci" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
a = yaml.load(open(sys.argv[1]), Loader=L)["lint:fixture-scope"].get("allow_failure", "unset")
print("exit_codes=" + ",".join(str(c) for c in (a.get("exit_codes") if isinstance(a, dict) and isinstance(a.get("exit_codes"), list) else [a.get("exit_codes")]))
      if isinstance(a, dict) and "exit_codes" in a else "other=" + repr(a))
PY
)"
check "lint:fixture-scope has allow_failure: exit_codes: [3] (and no blanket allow_failure)" "$(tf test "$af" = "exit_codes=3")" "allow_failure reads [$af]"
mkorigin3() { # an origin whose check copy exits 3 and prints the approval line, on all protected branches
  local w="$fx/w-x3" b
  git init -q "$w"; git -C "$w" config user.email t@example.invalid; git -C "$w" config user.name t
  for b in batch-a batch-b dev preview main; do
    git -C "$w" checkout -q --orphan "$b"; git -C "$w" rm -rfq --cached . >/dev/null 2>&1 || true
    find "$w" -mindepth 1 -maxdepth 1 ! -name .git -exec rm -rf {} +
    mkdir -p "$w/scripts"
    printf '# MARK: fetched:%s\n# EXIT: 3\n# OUT: Approve responder scope %064d\n' "$b" 5 > "$w/scripts/responder-scope-check.py"
    git -C "$w" add -A; git -C "$w" commit -q --allow-empty -m "$b" >/dev/null 2>&1
  done
  git clone -q --bare "$w" "$fx/origin-x3.git" 2>/dev/null
}
mkorigin3
# the stub of check 8 does not print an "# OUT:" line; a printing copy goes first on PATH
cat > "$fx/bin/python3" <<'STUB'
#!/bin/sh
for a in "$@"; do
  if [ "$a" = -c ]; then echo inline > "$MARK_DIR/inline"; exit 0; fi
done
f=""
for a in "$@"; do case "$a" in -*) ;; *) f="$a"; break ;; esac; done
[ -f "$f" ] || exit 2
m="$(sed -n 's/^# MARK: //p' "$f" | head -1)"; e="$(sed -n 's/^# EXIT: //p' "$f" | head -1)"; o="$(sed -n 's/^# OUT: //p' "$f" | head -1)"
printf '%s\n' "$m" > "$MARK_DIR/ran"
[ -z "$o" ] || printf '%s\n' "$o" >&2
exit "${e:-0}"
STUB
chmod +x "$fx/bin/python3"
for br in batch-a batch-b; do
  runjob x3 CI_MERGE_REQUEST_IID=5 CI_MERGE_REQUEST_TARGET_BRANCH_NAME="$br" && rc=0 || rc=$?
  check "#271: an MR into $br: the check's exit 3 passes through as 3" "$(tf test "$rc" -eq 3)" "job exit $rc: $(tail -c 300 "$fx/job.out")"
  check "#271: an MR into $br: the approval line to post is printed" "$(tf grep -qF "Approve responder scope $(printf '%064d' 5)" "$fx/job.out")" "output: $(tail -c 300 "$fx/job.out")"
  runjob x3 CI_COMMIT_BRANCH="$br" && rc=0 || rc=$?
  check "#271: a push to $br: the check's exit 3 passes through as 3" "$(tf test "$rc" -eq 3)" "job exit $rc: $(tail -c 300 "$fx/job.out")"
done
for br in dev preview main; do
  runjob x3 CI_MERGE_REQUEST_IID=5 CI_MERGE_REQUEST_TARGET_BRANCH_NAME="$br" && rc=0 || rc=$?
  check "#271: an MR into $br: exit 3 becomes 1, so it blocks" "$(tf test "$rc" -eq 1)" "job exit $rc: $(tail -c 300 "$fx/job.out")"
  check "#271: an MR into $br: the approval line to post is still printed" "$(tf grep -qF "Approve responder scope $(printf '%064d' 5)" "$fx/job.out")" "output: $(tail -c 300 "$fx/job.out")"
  runjob x3 CI_COMMIT_BRANCH="$br" && rc=0 || rc=$?
  check "#271: a push to $br: exit 3 becomes 1, so it blocks" "$(tf test "$rc" -eq 1)" "job exit $rc: $(tail -c 300 "$fx/job.out")"
done
runjob x3 CI_MERGE_REQUEST_IID=5 CI_MERGE_REQUEST_TARGET_BRANCH_NAME=dev CI_COMMIT_BRANCH=batch-b && rc=0 || rc=$?
check "#271: an MR into dev from batch-b still blocks (the target decides, not the source)" "$(tf test "$rc" -eq 1)" "job exit $rc"
runjob fail CI_MERGE_REQUEST_IID=5 CI_MERGE_REQUEST_TARGET_BRANCH_NAME=batch-b && rc=0 || rc=$?
check "#271: a check exit of 1 into batch-b stays 1" "$(tf test "$rc" -eq 1)" "job exit $rc"

# 9. (#272) Unit tests run on the merge into a batch. A merge request into
#    batch-a or batch-b runs test:go and test:frontend, blocking (no
#    allow_failure, no manual); the e2e, smoke and image jobs stay off it and
#    run only on the batch -> dev merge request; nothing else newly starts
#    running there. Same limit as ci-needs-stops.test.sh: the .batch-intake and
#    .catchup-check stops live in templates from ai/agent-infra, so this reads
#    `!reference [<stop>, job_rule]` as "stops the job when that pipeline kind
#    is set" (.batch-intake: MR into batch-a or batch-b; .catchup-check: a
#    catch-up MR; .dev-landing: a push to dev) and evaluates the job's own
#    `if:` rules in order for each pipeline shape. Written before the change.
b272="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml

class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda l, s, n: {"ref": l.construct_sequence(n)} if s == "reference" else None)
doc = yaml.load(open(sys.argv[1]), Loader=L)

def rules_of(name, seen=()):
    j = doc[name]
    if "rules" in j:
        return j["rules"]
    e = j.get("extends") or []
    for x in ([e] if isinstance(e, str) else e):
        if x in doc and x not in seen and isinstance(doc[x], dict):
            r = rules_of(x, seen + (x,))
            if r is not None:
                return r
    return None

def expr(s, v):
    s = re.sub(r"(\$[A-Z_]+)\s*(=~|!~)\s*/(.*?)/(?=\s|\)|$)",
               lambda m: "%sre.search(%r, %s)" % ("not " if m.group(2) == "!~" else "", m.group(3), m.group(1)), s)
    s = re.sub(r"\$([A-Z_]+)", lambda m: "V.get(%r, '')" % m.group(1), s)
    s = s.replace("&&", " and ").replace("||", " or ")
    return bool(eval(s, {"V": v, "re": re}))

def outcome(name, v, intake, catchup):
    # "run", "manual" or "off"
    for r in rules_of(name) or []:
        if "ref" in r:
            stop = r["ref"][0]
            if (stop == ".batch-intake" and intake) or (stop == ".catchup-check" and catchup) \
               or (stop == ".dev-landing" and v.get("CI_COMMIT_BRANCH") == "dev" and v.get("CI_PIPELINE_SOURCE") == "push"):
                return "off"
            continue
        if "if" in r and not expr(r["if"], v):
            continue
        if r.get("when") == "never":
            return "off"
        return "manual" if r.get("when") == "manual" else "run"
    return "off"

def mr(target, src="feature/x"):
    return {"CI_PIPELINE_SOURCE": "merge_request_event", "CI_MERGE_REQUEST_TARGET_BRANCH_NAME": target,
            "CI_MERGE_REQUEST_SOURCE_BRANCH_NAME": src, "CI_MERGE_REQUEST_IID": "5"}
def push(b):
    return {"CI_PIPELINE_SOURCE": "push", "CI_COMMIT_BRANCH": b}

def blocking(name):
    af = doc[name].get("allow_failure")
    return not af

jobs = [n for n, j in doc.items() if not n.startswith(".") and isinstance(j, dict) and rules_of(n) is not None]
unit = ("test:go", "test:frontend")
for t in ("batch-a", "batch-b"):
    for n in unit:
        print("unit-%s-%s=%s" % (n, t, outcome(n, mr(t), True, False)))
        print("catchup-%s-%s=%s" % (n, t, outcome(n, mr(t, "chore/catchup-1"), True, True)))
for n in unit:
    print("blocking-%s=%s" % (n, blocking(n)))
    for lbl, v in (("mr-dev", mr("dev", "batch-b")), ("mr-preview", mr("preview")), ("mr-main", mr("main")),
                   ("push-preview", push("preview")), ("push-main", push("main"))):
        print("keep-%s-%s=%s" % (n, lbl, outcome(n, v, False, False)))
    print("keep-%s-push-dev=%s" % (n, outcome(n, push("dev"), False, False)))
# Pinned: every job but the unit tests that the batch-intake stop keeps off an MR
# into a batch (36 today without them), and no heavy job newly runs there.
heavy = re.compile(r"^(e2e:|test:|build:|scan:)")
free = set(unit) | {"test:release-scripts", "test:release-scripts:slow"}
for t in ("batch-a", "batch-b"):
    ran = sorted(n for n in jobs if outcome(n, mr(t), True, False) != "off")
    leaked = [n for n in ran if heavy.match(n) and n not in free and n not in unit]
    print("leaked-%s=%s" % (t, ",".join(leaked) or "-"))
    for pat in ("e2e:", "test:smoke", "build:images", "scan:trivy-images", "test:image:", "test:go:quarantine", "e2e:poisoner"):
        hit = [n for n in ran if n.startswith(pat)]
        print("ran-%s-%s=%s" % (pat, t, ",".join(hit) or "-"))
    # the batch -> dev merge request still has the heavy jobs
    print("dev-mr-heavy=%d" % sum(1 for n in jobs if (n.startswith("e2e:") or n.startswith("test:smoke") or n.startswith("build:images")) and outcome(n, mr("dev", t), False, False) != "off"))
PY
)"
b272v() { grep "^$1=" <<< "$b272" | head -1 | cut -d= -f2-; }
for t in batch-a batch-b; do
  for n in test:go test:frontend; do
    check "#272: an MR into $t runs $n" "$(tf [ "$(b272v "unit-$n-$t")" = run ])" "outcome: '$(b272v "unit-$n-$t")' (run expected)"
    check "#272: a catch-up MR into $t still skips $n" "$(tf [ "$(b272v "catchup-$n-$t")" = off ])" "outcome: '$(b272v "catchup-$n-$t")'"
  done
  check "#272: an MR into $t runs no e2e, smoke, image or scan job" \
    "$(tf [ "$(b272v "leaked-$t")" = - ])" "heavy jobs that run there: $(b272v "leaked-$t")"
  for pat in e2e: test:smoke build:images scan:trivy-images test:image: test:go:quarantine; do
    check "#272: an MR into $t runs no $pat job (Responder scope/e2e:poisoner and the rest keep their stop)" \
      "$(tf [ "$(b272v "ran-$pat-$t")" = - ])" "ran: $(b272v "ran-$pat-$t")"
  done
done
for n in test:go test:frontend; do
  check "#272: $n is blocking (no allow_failure)" "$(tf [ "$(b272v "blocking-$n")" = True ])" "allow_failure is set"
  for lbl in mr-dev mr-preview mr-main push-preview; do
    check "#272: $n still runs on $lbl" "$(tf [ "$(b272v "keep-$n-$lbl")" = run ])" "outcome: '$(b272v "keep-$n-$lbl")'"
  done
  # #327: nothing is built on a push to main, so the unit tests do not run there.
  check "#272: $n does not run on a push to main (#327)" "$(tf [ "$(b272v "keep-$n-push-main")" = off ])" "outcome: '$(b272v "keep-$n-push-main")'"
  check "#272: $n still does not run on a push to dev (dev-landing)" "$(tf [ "$(b272v "keep-$n-push-dev")" = off ])" "outcome: '$(b272v "keep-$n-push-dev")'"
done
check "#272: the batch -> dev merge request still runs the e2e, smoke and image jobs" \
  "$(tf [ "$(b272v dev-mr-heavy)" -ge 18 ])" "jobs that run: $(b272v dev-mr-heavy)"
check "#272: docs/ci-hops.md says the unit tests run on the merge into a batch" \
  "$(tf bash -c 'grep -iE "batch" "$1" | grep -qiE "unit test|test:go"' _ "$repo_root/docs/ci-hops.md")" "no line names a batch and the unit tests"


# 10. (#199) The image scan blocks. scan:trivy-images drops allow_failure (its
#     last report-only step), runs exactly where it runs today -- the batch ->
#     dev merge request, merge requests into preview and main, pushes to
#     preview and main -- and still does not run on a merge request into
#     batch-a or batch-b, nor on a push to dev. No comment in .gitlab-ci.yml
#     may still call it report-only. Same rule evaluation as section 9.
b199="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml

class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda l, s, n: {"ref": l.construct_sequence(n)} if s == "reference" else None)
doc = yaml.load(open(sys.argv[1]), Loader=L)

def rules_of(name, seen=()):
    j = doc[name]
    if "rules" in j:
        return j["rules"]
    e = j.get("extends") or []
    for x in ([e] if isinstance(e, str) else e):
        if x in doc and x not in seen and isinstance(doc[x], dict):
            r = rules_of(x, seen + (x,))
            if r is not None:
                return r
    return None

def expr(s, v):
    s = re.sub(r"(\$[A-Z_]+)\s*(=~|!~)\s*/(.*?)/(?=\s|\)|$)",
               lambda m: "%sre.search(%r, %s)" % ("not " if m.group(2) == "!~" else "", m.group(3), m.group(1)), s)
    s = re.sub(r"\$([A-Z_]+)", lambda m: "V.get(%r, '')" % m.group(1), s)
    s = s.replace("&&", " and ").replace("||", " or ")
    return bool(eval(s, {"V": v, "re": re}))

def outcome(name, v, intake, catchup):
    # "run", "manual" or "off"
    for r in rules_of(name) or []:
        if "ref" in r:
            stop = r["ref"][0]
            if (stop == ".batch-intake" and intake) or (stop == ".catchup-check" and catchup) \
               or (stop == ".dev-landing" and v.get("CI_COMMIT_BRANCH") == "dev" and v.get("CI_PIPELINE_SOURCE") == "push"):
                return "off"
            continue
        if "if" in r and not expr(r["if"], v):
            continue
        if r.get("when") == "never":
            return "off"
        return "manual" if r.get("when") == "manual" else "run"
    return "off"

def mr(target, src="feature/x"):
    return {"CI_PIPELINE_SOURCE": "merge_request_event", "CI_MERGE_REQUEST_TARGET_BRANCH_NAME": target,
            "CI_MERGE_REQUEST_SOURCE_BRANCH_NAME": src, "CI_MERGE_REQUEST_IID": "5"}
def push(b):
    return {"CI_PIPELINE_SOURCE": "push", "CI_COMMIT_BRANCH": b}


n = "scan:trivy-images"
af = doc[n].get("allow_failure")
print("allow-failure=%r" % (af,))
for lbl, v, ik in (("mr-dev-from-batch-b", mr("dev", "batch-b"), False), ("mr-dev-from-batch-a", mr("dev", "batch-a"), False),
                   ("mr-preview", mr("preview"), False), ("mr-main", mr("main"), False),
                   ("push-preview", push("preview"), False), ("push-main", push("main"), False),
                   ("push-dev", push("dev"), False), ("mr-batch-a", mr("batch-a"), True), ("mr-batch-b", mr("batch-b"), True)):
    print("out-%s=%s" % (lbl, outcome(n, v, ik, False)))
PY
)"
b199v() { grep "^$1=" <<< "$b199" | head -1 | cut -d= -f2-; }
check "#199: scan:trivy-images must be blocking (no allow_failure: true, no allow_failure with exit codes)" \
  "$(tf [ "$(b199v allow-failure)" = None ] || [ "$(b199v allow-failure)" = False ])" "allow_failure is $(b199v allow-failure)"
for lbl in mr-dev-from-batch-b mr-dev-from-batch-a mr-preview mr-main push-preview; do
  check "#199: scan:trivy-images still runs on $lbl" "$(tf [ "$(b199v "out-$lbl")" = run ])" "outcome: '$(b199v "out-$lbl")'"
done
for lbl in mr-batch-a mr-batch-b push-dev push-main; do
  check "#199: scan:trivy-images still does not run on $lbl (push-main: #327, nothing is built there)" "$(tf [ "$(b199v "out-$lbl")" = off ])" "outcome: '$(b199v "out-$lbl")'"
done
stale199="$(grep -nE '^[[:space:]]*#.*scan:trivy-images.*(report-only|report only)' "$ci" || true)"
check "#199: no comment in .gitlab-ci.yml still says scan:trivy-images is report-only" "$(tf [ -z "$stale199" ])" "$(head -2 <<< "$stale199" | tr '\n' ';')"

# The specification (note 63490) says the image scan covers operating-system
# packages only, ignores unfixed vulnerabilities, and fails the job on a
# finding like lint:trivy-config and lint:trivy-fs. Flag names are those of the
# pinned Trivy v0.77.0 (pkg/flag at that tag: `pkg-types`; `vuln-type` is only
# its deprecated alias, so it is not accepted here).
img199="$(tget "j:scan:trivy-images:scripts" | grep -E 'trivy +image\b' || true)"
check "#199: scan:trivy-images has a trivy image command to inspect" "$(tf [ -n "$img199" ])" "no trivy image line in the job's script"
check "#199: the trivy image command passes --exit-code 1 (a finding fails the job)" \
  "$(grep -qE -- '--exit-code[ =]1( |$)' <<< "$img199"; echo $?)" "$img199"
check "#199: the trivy image command passes --ignore-unfixed" \
  "$(grep -qE -- '--ignore-unfixed( |$)' <<< "$img199"; echo $?)" "$img199"
check "#199: the trivy image command limits the scan to OS packages (--pkg-types os)" \
  "$(grep -qE -- '--pkg-types[ =]os( |$)' <<< "$img199"; echo $?)" "$img199"
check "#199: the trivy image command keeps --severity HIGH,CRITICAL" \
  "$(grep -qE -- '--severity[ =]HIGH,CRITICAL( |$)' <<< "$img199"; echo $?)" "$img199"

# 10b. (#327) A push to main runs no gate job. Only the fast checks
#      (.fast_gate), release:promote, release:mirror-release, release:gitlab
#      and sync:mirror-to-github run there; the rest are stopped by a rule
#      `$CI_PIPELINE_SOURCE == "push" && $CI_COMMIT_BRANCH == "main"` /
#      `when: never`. Same rule evaluation as section 9.
b327="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml

class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda l, s, n: {"ref": l.construct_sequence(n)} if s == "reference" else None)
doc = yaml.load(open(sys.argv[1]), Loader=L)

def rules_of(name, seen=()):
    j = doc[name]
    if "rules" in j:
        return j["rules"]
    e = j.get("extends") or []
    for x in ([e] if isinstance(e, str) else e):
        if x in doc and x not in seen and isinstance(doc[x], dict):
            r = rules_of(x, seen + (x,))
            if r is not None:
                return r
    return None

def expr(s, v):
    s = re.sub(r"(\$[A-Z_]+)\s*(=~|!~)\s*/(.*?)/(?=\s|\)|$)",
               lambda m: "%sre.search(%r, %s)" % ("not " if m.group(2) == "!~" else "", m.group(3), m.group(1)), s)
    s = re.sub(r"\$([A-Z_]+)", lambda m: "V.get(%r, '')" % m.group(1), s)
    s = s.replace("&&", " and ").replace("||", " or ")
    return bool(eval(s, {"V": v, "re": re}))

def outcome(name, v):
    # "run", "manual" or "off"; the template stops fire only for a push to dev
    for r in rules_of(name) or []:
        if "ref" in r:
            if r["ref"][0] == ".dev-landing" and v.get("CI_COMMIT_BRANCH") == "dev" and v.get("CI_PIPELINE_SOURCE") == "push":
                return "off"
            continue
        if "if" in r and not expr(r["if"], v):
            continue
        if r.get("when") == "never":
            return "off"
        return "manual" if r.get("when") == "manual" else "run"
    return "off"

v = {"CI_PIPELINE_SOURCE": "push", "CI_COMMIT_BRANCH": "main", "MIRROR_TO_GITHUB": "true"}
for n in ("test:go", "test:frontend", "scan:trivy-images", "build:images", "e2e:poisoner", "e2e:persona",
          "lint:agent-deps", "lint:ci", "lint:flake-check", "lint:gitleaks", "test:release-scripts",
          "release:promote", "release:mirror-release", "release:gitlab", "sync:mirror-to-github"):
    print("push-main-%s=%s" % (n, outcome(n, v) if n in doc else "missing"))
PY
)"
b327v() { grep -F "push-main-$1=" <<< "$b327" | head -1 | cut -d= -f2-; }
for n in test:go test:frontend scan:trivy-images build:images e2e:poisoner e2e:persona; do
  check "#327: $n does not run on a push to main" "$(tf [ "$(b327v "$n")" = off ])" "outcome: '$(b327v "$n")'"
done
for n in lint:agent-deps lint:ci lint:flake-check lint:gitleaks test:release-scripts release:promote release:mirror-release release:gitlab sync:mirror-to-github; do
  check "#327: $n still runs on a push to main" "$(tf bash -c '[ "$1" = run ] || [ "$1" = manual ]' _ "$(b327v "$n")")" "outcome: '$(b327v "$n")'"
done

# 11. (#295) lint:static-scan keeps its four scanner binaries in a cached
#     .ci-tools directory instead of downloading them into /usr/local/bin on
#     every run (the ruff download from GitHub timed out three times on !273).
#     Each scripts/ensure-{actionlint,zizmor,ruff,shellcheck}.sh call installs
#     into $CI_PROJECT_DIR/.ci-tools (or .ci-tools); the job caches .ci-tools/
#     with the key `static-scan-tools-$CI_COMMIT_REF_PROTECTED` (spec change:
#     a fixed name plus the protected flag, never a files: key, because GitLab
#     caps cache:key:files at two; the ensure scripts re-verify the SHA-256
#     pin, so a stale cached binary is replaced, never trusted); no line of the
#     job and no variables: PATH puts .ci-tools on PATH (spec change, audit
#     D-S1: a cache directory is data, only the four checked binaries are
#     copied out, see section 12); and .gitignore ignores .ci-tools/.
b295="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml

class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda l, s, n: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
job = doc["lint:static-scan"]

def lines_of(key):
    out = []
    for x in job.get(key) or []:
        if isinstance(x, str):
            out.extend(x.splitlines())
    return out

seq = lines_of("before_script") + lines_of("script")
alllines = seq + lines_of("after_script")
ok_target = re.compile(r"""^["']?(\$\{?CI_PROJECT_DIR\}?/)?\.ci-tools/?["']?$""")
tools = ("actionlint", "zizmor", "ruff", "shellcheck")
for t in tools:
    calls = [l.split() for l in seq if re.search(r"scripts/ensure-%s\.sh\b" % t, l)]
    good = bool(calls) and all(
        len(c) >= 2 and ok_target.match(c[c.index(next(w for w in c if "ensure-%s.sh" % t in w)) + 1] if c.index(next(w for w in c if "ensure-%s.sh" % t in w)) + 1 < len(c) else "")
        for c in calls)
    print("install-%s=%s" % (t, "ok" if good else "bad: %s" % ["".join(" ".join(c)) for c in calls]))

cache = job.get("cache")
caches = cache if isinstance(cache, list) else ([cache] if isinstance(cache, dict) else [])
paths = [p for c in caches for p in (c.get("paths") or [])]
print("cache-path=%s" % ("ok" if ".ci-tools/" in paths else "bad: %r" % (paths,)))
keys = [c.get("key") for c in caches]
print("cache-key=%s" % ("ok" if keys == ["static-scan-tools-$CI_COMMIT_REF_PROTECTED"] else "bad: %r" % (keys,)))

pathre = re.compile(r"PATH=[^\n]*\.ci-tools")
onpath = any(pathre.search(l) for l in alllines)
vp = (job.get("variables") or {}).get("PATH")
if isinstance(vp, str) and ".ci-tools" in vp:
    onpath = True
print("path=%s" % ("bad: .ci-tools is put on PATH" if onpath else "ok"))
PY
)"
b295v() { grep "^$1=" <<< "$b295" | head -1 | cut -d= -f2-; }
for t in actionlint zizmor ruff shellcheck; do
  check "#295: lint:static-scan installs $t into .ci-tools, not /usr/local/bin" \
    "$(tf [ "$(b295v "install-$t")" = ok ])" "$(b295v "install-$t")"
done
check "#295: lint:static-scan caches .ci-tools/" "$(tf [ "$(b295v cache-path)" = ok ])" "$(b295v cache-path)"
check "#295/D-S1: the cache key is exactly static-scan-tools-\$CI_COMMIT_REF_PROTECTED (fixed name, GitLab allows at most two cache:key:files)" \
  "$(tf [ "$(b295v cache-key)" = ok ])" "$(b295v cache-key)"
check "#295/D-S1: no line of lint:static-scan and no variables: PATH puts .ci-tools on PATH" "$(tf [ "$(b295v path)" = ok ])" "$(b295v path)"
check "#295: .gitignore ignores .ci-tools/" \
  "$(tf bash -c 'grep -qE "^/?\.ci-tools/?$" "$1"' _ "$repo_root/.gitignore")" "no .ci-tools/ line in .gitignore"

# 12. (audit D-S1, batch-b4 design-cache.md) A cache is data, never code. Every
#     cache in the file is split by $CI_COMMIT_REF_PROTECTED (A), no cached
#     directory is put on PATH (B), lint:static-scan copies only its four
#     hash-checked binaries out of .ci-tools to /usr/local/bin (C), a planted
#     file in the cache cannot run (D), and the cache still works (E).
all_cache_keys() { # <ci file>: prints "found N" then one "bad <where> <key>" per cache whose key lacks the variable
  python3 -I - "$1" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
found, bad = 0, []
def walk(node, where):
    global found
    if isinstance(node, dict):
        for k, v in node.items():
            if k == "cache":
                for c in (v if isinstance(v, list) else [v]):
                    if not isinstance(c, dict):
                        continue
                    found += 1
                    key = c.get("key")
                    if isinstance(key, dict):
                        key = key.get("prefix", "")
                    if "$CI_COMMIT_REF_PROTECTED" not in str(key or ""):
                        bad.append(f"{where} key={c.get('key')!r}")
            else:
                walk(v, where + "." + str(k) if where else str(k))
    elif isinstance(node, list):
        for x in node:
            walk(x, where)
walk(doc, "")
print(f"found {found}")
for b in bad:
    print("bad " + b)
PY
}
cache_on_path() { # <ci file>: prints "found N" then one "bad <job> <line>" per cached directory put on PATH
  python3 -I - "$1" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
found, bad = 0, []
def norm(p):
    p = str(p).strip()
    p = re.sub(r"^\$\{?CI_PROJECT_DIR\}?/", "", p)
    p = re.sub(r"^\./", "", p)
    return p.rstrip("/")
for name, job in doc.items():
    if not isinstance(job, dict) or "cache" not in job:
        continue
    caches = job["cache"] if isinstance(job["cache"], list) else [job["cache"]]
    paths = [norm(p) for c in caches if isinstance(c, dict) for p in (c.get("paths") or [])]
    paths = [p for p in paths if p]
    if not paths:
        continue
    found += 1
    lines = []
    for sect in ("before_script", "script", "after_script"):
        for e in job.get(sect) or []:
            if isinstance(e, str):
                lines += e.splitlines()
    vp = (job.get("variables") or {}).get("PATH")
    if isinstance(vp, str):
        lines.append("PATH=" + vp)
    for l in lines:
        if l.strip().startswith("#"):
            continue
        for p in paths:
            if re.search(r"\bPATH=", l) and p in l:
                bad.append(f"{name} {l.strip()}")
print(f"found {found}")
for b in bad:
    print("bad " + b)
PY
}
static_scan_lines() { # <ci file>: the job's before_script, script and after_script lines, comments and blanks dropped
  python3 -I - "$1" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
job = yaml.load(open(sys.argv[1]), Loader=L)["lint:static-scan"]
for sect in ("before_script", "script", "after_script"):
    for e in job.get(sect) or []:
        if isinstance(e, str):
            for l in e.splitlines():
                l = l.strip()
                if l and not l.startswith("#"):
                    print(l)
PY
}

# A. Every cache in the file is split by the protected flag.
ack="$(all_cache_keys "$ci")"
check "D-S1/A: every cache in the file has a key (or key prefix) containing \$CI_COMMIT_REF_PROTECTED" \
  "$(tf [ "$(grep -c '^bad ' <<< "$ack")" = 0 ])" "$(grep '^bad ' <<< "$ack" | tr '\n' ' ')"
check "D-S1/A: at least three caches were found (the check above reads something)" \
  "$(tf [ "$(sed -n 's/^found //p' <<< "$ack")" -ge 3 ])" "found $(sed -n 's/^found //p' <<< "$ack")"
a_strip="$(all_cache_keys <(sed 's/\$CI_COMMIT_REF_PROTECTED//g' "$ci"))"
check "D-S1/A planted defect: the variable stripped from the file gives at least three offenders" \
  "$(tf [ "$(grep -c '^bad ' <<< "$a_strip")" -ge 3 ])" "offenders: $(grep -c '^bad ' <<< "$a_strip")"
a_plant() { all_cache_keys <(cat "$ci"; printf '%s\n' "$@"); }
a_p1="$(a_plant 'planted-a1:' '  script: [true]' '  cache:' '    key: some-tools' '    paths: [.other-tools/]')"
check "D-S1/A planted defect: a job with key some-tools is caught" \
  "$(tf [ "$(grep -c '^bad planted-a1' <<< "$a_p1")" -ge 1 ])" "not flagged"
a_p2="$(a_plant 'planted-a2:' '  script: [true]' '  cache:' '    paths: [.other-tools/]')"
check "D-S1/A planted defect: a cache with paths and no key is caught" \
  "$(tf [ "$(grep -c '^bad planted-a2' <<< "$a_p2")" -ge 1 ])" "not flagged"
a_p3="$(a_plant 'planted-a3:' '  script: [true]' '  cache:' '    key:' '      files: [go.sum]' '    paths: [.other-tools/]')"
check "D-S1/A planted defect: a key with files and no prefix is caught" \
  "$(tf [ "$(grep -c '^bad planted-a3' <<< "$a_p3")" -ge 1 ])" "not flagged"

# B. No cached directory is on PATH.
bck="$(cache_on_path "$ci")"
check "D-S1/B: no job puts one of its own cached directories on PATH" \
  "$(tf [ "$(grep -c '^bad ' <<< "$bck")" = 0 ])" "$(grep '^bad ' <<< "$bck" | tr '\n' ' ')"
check "D-S1/B: at least one job with a cache was read (the check above reads something)" \
  "$(tf [ "$(sed -n 's/^found //p' <<< "$bck")" -ge 1 ])" "no job with a cache found"
b_p1="$(cache_on_path <(cat "$ci"; printf '%s\n' 'planted-b1:' '  cache:' '    key: k-$CI_COMMIT_REF_PROTECTED' '    paths: [.ci-tools/]' '  script:' '    - export PATH="$CI_PROJECT_DIR/.ci-tools:$PATH"' '    - true'))"
check "D-S1/B planted defect: an exported PATH with the cache directory is caught" \
  "$(tf [ "$(grep -c '^bad planted-b1' <<< "$b_p1")" -ge 1 ])" "not flagged"
b_p2="$(cache_on_path <(cat "$ci"; printf '%s\n' 'planted-b2:' '  cache:' '    key: k-$CI_COMMIT_REF_PROTECTED' '    paths: [.ci-tools/]' '  variables:' '    PATH: "$CI_PROJECT_DIR/.ci-tools:/usr/bin"' '  script: [true]'))"
check "D-S1/B planted defect: variables: PATH with the cache directory is caught" \
  "$(tf [ "$(grep -c '^bad planted-b2' <<< "$b_p2")" -ge 1 ])" "not flagged"

# C. Only the four checked binaries are copied out of .ci-tools.
cfacts="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
job = yaml.load(open(sys.argv[1]), Loader=L)["lint:static-scan"]
lines = []
for sect in ("before_script", "script", "after_script"):
    for e in job.get(sect) or []:
        if isinstance(e, str):
            lines += [l.strip() for l in e.splitlines() if l.strip() and not l.strip().startswith("#")]
scan = [i for i, l in enumerate(lines) if re.search(r"scripts/static-scan\.sh\b", l)]
scan = scan[0] if scan else None
covered = set()
for t in ("actionlint", "zizmor", "ruff", "shellcheck"):
    pat = re.compile(r"""^install -m 0755 ["']?(\$CI_PROJECT_DIR|\$\{CI_PROJECT_DIR\})/\.ci-tools/%s["']? /usr/local/bin/%s$""" % (t, t))
    inst = [i for i, l in enumerate(lines) if pat.match(l)]
    ens = [i for i, l in enumerate(lines) if re.search(r"scripts/ensure-%s\.sh\b" % t, l)]
    covered.update(inst)
    covered.update(ens)
    if len(inst) != 1:
        print("copy-%s=bad: %d copy-out lines" % (t, len(inst)))
    elif not ens or not (min(ens) < inst[0]):
        print("copy-%s=bad: copy-out is not after the ensure-%s.sh line" % (t, t))
    elif scan is None or not inst[0] < scan:
        print("copy-%s=bad: copy-out is not before scripts/static-scan.sh" % t)
    else:
        print("copy-%s=ok" % t)
other = [l for i, l in enumerate(lines) if i not in covered and ".ci-tools" in l]
print("copy-other=%s" % ("ok" if not other else "bad: " + "; ".join(other)))
# E, config half
cache = job.get("cache")
caches = cache if isinstance(cache, list) else ([cache] if isinstance(cache, dict) else [])
ci = [c for c in caches if ".ci-tools/" in (c.get("paths") or [])]
print("cache-when=%s" % ("ok" if ci and all(c.get("when") == "always" for c in ci) else "bad: %r" % ([c.get("when") for c in ci],)))
keys = [c.get("key") for c in ci]
vars_ = sorted({m for k in keys for m in re.findall(r"\$\{?(\w+)\}?", str(k))})
print("cache-key-vars=%s" % ("ok" if ci and all(isinstance(k, str) for k in keys) and vars_ == ["CI_COMMIT_REF_PROTECTED"] else "bad: keys %r variables %r" % (keys, vars_)))
PY
)"
cv() { grep "^$1=" <<< "$cfacts" | head -1 | cut -d= -f2-; }
for t in actionlint zizmor ruff shellcheck; do
  check "D-S1/C: lint:static-scan has exactly one install -m 0755 copy-out of .ci-tools/$t to /usr/local/bin, after its ensure line and before scripts/static-scan.sh" \
    "$(tf [ "$(cv "copy-$t")" = ok ])" "$(cv "copy-$t")"
done
check "D-S1/C: no other line of lint:static-scan reads from .ci-tools (no cp, mv, ln, find, source, glob or loop)" \
  "$(tf [ "$(cv copy-other)" = ok ])" "$(cv copy-other)"

# D and E, behavioural. The copy-out lines are read from the YAML (from the
# first one up to the static-scan.sh line), the ensure calls dropped (no
# network), /usr/local/bin rewritten to a temporary directory B, then run with
# CI_PROJECT_DIR set to a fake project P whose cache holds planted executables.
ssl="$(static_scan_lines "$ci")"
copyout_lines() { # <lines>: first copy-out line up to, not including, the static-scan.sh line; no ensure calls
  awk '/^install .*\.ci-tools/ {on=1} /scripts\/static-scan\.sh/ {on=0} on && !/scripts\/ensure-/' <<< "$1"
}
dwork="$(mktemp -d)"; scratch+=("$dwork")
planted_probe() { # <lines>: runs them as described; prints "ok" or the reasons it is not
  local lines="$1" P B M c w out="" n=0
  [ -n "$lines" ] || { echo "no copy-out line in the job"; return; }
  n=$((n + 1)); P="$dwork/p$n"; B="$dwork/b$n"; M="$dwork/m$n"
  mkdir -p "$P/.ci-tools" "$B" "$M"
  for c in actionlint zizmor ruff shellcheck; do printf '#!/bin/sh\nexit 0\n' > "$P/.ci-tools/$c"; done
  for c in git python3 grep sed; do printf '#!/bin/sh\n: > "%s/%s"\nexit 0\n' "$M" "$c" > "$P/.ci-tools/$c"; done
  chmod +x "$P/.ci-tools/"*
  {
    echo 'set -eu'
    echo "export CI_PROJECT_DIR='$P'"
    sed "s#/usr/local/bin#$B#g" <<< "$lines"
    echo "export PATH=\"$B:\$PATH\""
    echo 'for c in git python3 grep sed; do echo "where $c $(command -v $c || true)"; done'
    echo 'git --version >/dev/null 2>&1 || true'
  } > "$dwork/run$n.sh"
  out="$(bash "$dwork/run$n.sh" 2>&1)" || { echo "the copy-out lines failed: $(tail -2 <<< "$out" | tr '\n' ' ')"; return; }
  [ "$(ls -A "$B" | sort | tr '\n' ' ')" = "actionlint ruff shellcheck zizmor " ] || out="$out
B holds: $(ls -A "$B" | tr '\n' ' ')"
  for c in git python3 grep sed; do
    w="$(sed -n "s/^where $c //p" <<< "$out")"
    case "$w" in "$P"/*|"$B"/*|"") echo "$c resolves to '$w'"; return ;; esac
  done
  case "$out" in *"B holds:"*) echo "$(sed -n '/^B holds:/p' <<< "$out")"; return ;; esac
  [ -z "$(ls -A "$M")" ] || { echo "a planted file ran: $(ls "$M" | tr '\n' ' ')"; return; }
  echo ok
}
dres="$(planted_probe "$(copyout_lines "$ssl")")"
check "D-S1/D: a tool planted in the cache (git, python3, grep, sed) is never put on PATH or run; B holds only the four checked tools" \
  "$(tf [ "$dres" = ok ])" "$dres"
d_planted="$(planted_probe "$(copyout_lines "$(printf '%s\n' \
  'install -m 0755 "$CI_PROJECT_DIR/.ci-tools/actionlint" /usr/local/bin/actionlint' \
  'install -m 0755 "$CI_PROJECT_DIR/.ci-tools/zizmor" /usr/local/bin/zizmor' \
  'install -m 0755 "$CI_PROJECT_DIR/.ci-tools/ruff" /usr/local/bin/ruff' \
  'install -m 0755 "$CI_PROJECT_DIR/.ci-tools/shellcheck" /usr/local/bin/shellcheck' \
  'export PATH="$CI_PROJECT_DIR/.ci-tools:$PATH"' 'scripts/static-scan.sh')")")"
check "D-S1/D planted defect: the probe catches .ci-tools put on PATH after the copy-out" \
  "$(tf [ "$d_planted" != ok ])" "probe passed on a PATH containing .ci-tools"
d_planted2="$(planted_probe "$(copyout_lines "$(printf '%s\n' \
  'cp -r "$CI_PROJECT_DIR/.ci-tools/." /usr/local/bin/' 'scripts/static-scan.sh')")")"
check "D-S1/D planted defect: the probe catches the whole cache directory copied out" \
  "$(tf [ "$d_planted2" != ok ])" "probe passed on a full copy"

# E. The cache still works.
check "D-S1/E: the .ci-tools cache is saved when: always" "$(tf [ "$(cv cache-when)" = ok ])" "$(cv cache-when)"
check "D-S1/E: the cache key holds no variable but \$CI_COMMIT_REF_PROTECTED (one cache per side, shared by every run)" \
  "$(tf [ "$(cv cache-key-vars)" = ok ])" "$(cv cache-key-vars)"
ewarm() { # <lines>: warm cache, no network: ensure-actionlint skips the download, then the copy-out line puts the same bytes on B
  local P="$dwork/ep" B="$dwork/eb" want got out line
  mkdir -p "$P/.ci-tools" "$B"
  printf '#!/bin/sh\necho fixture-actionlint\n' > "$P/.ci-tools/actionlint"; chmod +x "$P/.ci-tools/actionlint"
  want="$(sha256sum "$P/.ci-tools/actionlint" | awk '{print $1}')"
  out="$(bash "$repo_root/scripts/ensure-actionlint.sh" --binary-sha256 "$want" --url file:///nonexistent "$P/.ci-tools" 2>&1)" \
    || { echo "ensure-actionlint exited non-zero on a warm cache: $out"; return; }
  grep -q "skipping download" <<< "$out" || { echo "ensure-actionlint did not say skipping download: $out"; return; }
  line="$(grep -E '^install .*\.ci-tools/actionlint' <<< "$ssl" | head -1 || true)"
  [ -n "$line" ] || { echo "no actionlint copy-out line in the job"; return; }
  CI_PROJECT_DIR="$P" bash -c "set -e; $(sed "s#/usr/local/bin#$B#g" <<< "$line")" 2>&1 \
    || { echo "the actionlint copy-out line failed"; return; }
  got="$(sha256sum "$B/actionlint" 2>/dev/null | awk '{print $1}')"
  [ "$got" = "$want" ] && echo ok || echo "B/actionlint hash '$got', want '$want'"
}
eres="$(ewarm)"
check "D-S1/E: a warm cache binary passes ensure-actionlint with no download and the copy-out line puts it on the tool directory unchanged" \
  "$(tf [ "$eres" = ok ])" "$eres"

# Release-job pinning (#283, #284, #285, #286). PyYAML resolves `<<:` anchors,
# so before_script pulled in through .registry_login is part of the job.
pin="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
gvars = {k: str(v) for k, v in (doc.get("variables") or {}).items()}

def expand(s):
    for _ in range(5):
        s = re.sub(r"\$\{?(\w+)\}?", lambda m: gvars.get(m.group(1), m.group(0)), s)
    return s

# Job-time installs; comment lines are skipped before matching.
install = re.compile(r"\b(apk\s+(\S+\s+)*add|apt(-get)?\s+(\S+\s+)*install|pip3?\s+(\S+\s+)*install|npm\s+(install|i|ci)|yarn\s+add)\b")
for name, key in (("release:gitlab", "gitlab"), ("sync:mirror-to-github", "mirror"), ("release:attest", "attest")):
    job = doc.get(name)
    job = job if isinstance(job, dict) else {}
    img = job.get("image")
    if isinstance(img, dict):
        img = img.get("name")
    img = expand(img) if isinstance(img, str) else ""
    print("%s-image=%s" % (key, img))
    for sect in ("before_script", "script", "after_script"):
        for entry in job.get(sect) or []:
            if not isinstance(entry, str):
                continue
            for l in entry.splitlines():
                l = l.strip()
                if l and not l.startswith("#") and install.search(l):
                    print("%s-install=%s: %s" % (key, sect, l))
print("trivy-allow-failure=%r" % ((doc.get("scan:trivy-images") or {}).get("allow_failure"),))
PY
)"
pinv() { grep "^$1=" <<< "$pin" | head -1 | cut -d= -f2-; }
tagdigest='^[^@[:space:]]+:[^@:[:space:]/]+@sha256:[0-9a-f]{64}$'
digestonly='@sha256:[0-9a-f]{64}$'
noinstall() { ! grep -q "^$1-install=" <<< "$pin"; }
instdetail() { grep "^$1-install=" <<< "$pin" | head -2 | tr '\n' ';'; }

check "#283: release:gitlab image is pinned by tag and digest (name:tag@sha256:<64 hex>)" \
  "$(grep -qE "$tagdigest" <<< "$(pinv gitlab-image)"; echo $?)" "image is '$(pinv gitlab-image)'"
check "#283: release:gitlab installs nothing at job time" "$(tf noinstall gitlab)" "$(instdetail gitlab)"

check "#284: sync:mirror-to-github image is pinned by digest" \
  "$(grep -qE "$digestonly" <<< "$(pinv mirror-image)"; echo $?)" "image is '$(pinv mirror-image)'"
check "#284: sync:mirror-to-github has no job-time package install" "$(tf noinstall mirror)" "$(instdetail mirror)"

check "#285: release:attest runs no package install (including via .registry_login)" "$(tf noinstall attest)" "$(instdetail attest)"

# #285 decision of 2026-12-08 (option 15a): release:attest runs on the digest-
# pinned $GOLANG_IMAGE, installs nothing, gets cosign from ensure-cosign.sh and
# passes the registry password to cosign on stdin; test:signing-scripts runs
# the signing suites on the same image so a missing tool fails a merge request.
signing_facts() { python3 -I - "$1" <<'PY'
import json, re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
gv = {k: str(v) for k, v in (doc.get("variables") or {}).items()}
print("gimage-var=%s" % gv.get("GOLANG_IMAGE", ""))
banned = ["apk ", "apt", "pip ", "npm ", "go install", "docker ", "RELEASE_APK_PACKAGES"]
suites = ["attest-tested-image.test.sh", "policy-version.test.sh", "ensure-cosign.test.sh"]
def lines(job, sects):
    out = []
    for s in sects:
        for e in job.get(s) or []:
            if isinstance(e, str):
                out += [l.strip() for l in e.splitlines() if l.strip() and not l.strip().startswith("#")]
    return out
def img(job):
    i = job.get("image")
    return i.get("name") if isinstance(i, dict) else i
def get(n):
    j = doc.get(n)
    return j if isinstance(j, dict) else None
a = get("release:attest") or {}
print("attest-image=%s" % img(a))
print("attest-tags=%s" % json.dumps(a.get("tags")))
anchor = lines(doc.get(".registry_login") or {}, ["before_script"])
bs = lines(a, ["before_script"])
print("attest-anchor=%s" % ("yes" if anchor and any(l in bs for l in anchor) else "no"))
print("attest-banned=%s" % "; ".join("%s in: %s" % (b, l) for l in lines(a, ["before_script", "script"]) for b in banned if b in l))
print("attest-ensure=%s" % ("yes" if any("scripts/ensure-cosign.sh" in l for l in bs) else "no"))
print("attest-login=%s" % ("yes" if any("cosign" in l and "login" in l and "--password-stdin" in l and "CI_REGISTRY_PASSWORD" in l.split("|")[0] for l in bs) else "no"))
print("attest-pwarg=%s" % ("; ".join(l for l in bs for seg in l.split("|")[-1:] if "CI_REGISTRY_PASSWORD" in seg and "printf" not in seg and "echo" not in seg and "test -n" not in seg) or "no"))
s = get("test:signing-scripts")
print("sign-exists=%s" % ("yes" if s else "no"))
s = s or {}
print("sign-image=%s" % img(s))
print("sign-banned=%s" % "; ".join("%s in: %s" % (b, l) for l in lines(s, ["before_script", "script"]) for b in banned if b in l))
st = "\n".join(lines(s, ["script"]))
print("sign-suites=%s" % ("yes" if all(x in st for x in suites) else "no"))
r = "\n".join(lines(get("test:release-scripts") or {}, ["script"]))
print("rel-suites=%s" % ("yes" if all(x in r for x in suites) else "no"))
PY
}
sv() { grep "^$2=" <<< "$1" | head -1 | cut -d= -f2-; }
signing_checks() { # prefix, facts, fail-expected-mode (real|planted)
  local p="$1" f="$2" v
  v="$(sv "$f" attest-image)"
  check "$p: release:attest image is exactly \$GOLANG_IMAGE" "$(tf [ "$v" = '$GOLANG_IMAGE' ])" "image is '$v'"
  v="$(sv "$f" gimage-var)"
  check "$p: GOLANG_IMAGE is name:tag@sha256:<64 hex>" "$(grep -qE "$tagdigest" <<< "$v"; echo $?)" "value is '$v'"
  v="$(sv "$f" attest-tags)"
  check "$p: release:attest tags are exactly [birdcage-signing]" "$(tf [ "$v" = '["birdcage-signing"]' ])" "tags are $v"
  v="$(sv "$f" attest-anchor)"
  check "$p: release:attest does not use the .registry_login before_script" "$(tf [ "$v" = no ])" "before_script holds the anchor's lines"
  v="$(sv "$f" attest-banned)"
  check "$p: release:attest before_script and script install or use nothing banned" "$(tf [ -z "$v" ])" "$v"
  v="$(sv "$f" attest-ensure)"
  check "$p: release:attest before_script gets cosign from scripts/ensure-cosign.sh" "$(tf [ "$v" = yes ])" "no such line"
  v="$(sv "$f" attest-login)"
  check "$p: release:attest logs in with cosign using --password-stdin" "$(tf [ "$v" = yes ])" "no cosign login line piping the password"
  v="$(sv "$f" attest-pwarg)"
  check "$p: release:attest never passes the password as an argument" "$(tf [ "$v" = no ])" "$v"
  v="$(sv "$f" sign-exists)"
  check "$p: test:signing-scripts exists" "$(tf [ "$v" = yes ])" "no such job"
  v="$(sv "$f" sign-image)"
  check "$p: test:signing-scripts image is exactly \$GOLANG_IMAGE" "$(tf [ "$v" = '$GOLANG_IMAGE' ])" "image is '$v'"
  v="$(sv "$f" sign-banned)"
  check "$p: test:signing-scripts has no install lines" \
    "$(tf bash -c '[ "$1" = yes ] && [ -z "$2" ]' _ "$(sv "$f" sign-exists)" "$v")" "${v:-job missing}"
  v="$(sv "$f" sign-suites)"
  check "$p: test:signing-scripts runs the attest, policy-version and ensure-cosign suites" "$(tf [ "$v" = yes ])" "a suite is not run"
  v="$(sv "$f" rel-suites)"
  check "$p: test:release-scripts still runs the same three suites" "$(tf [ "$v" = yes ])" "a suite is missing"
}
signing_checks "#285" "$(signing_facts "$ci")"

# Planted defects: a copy of the file whose later definitions (PyYAML keeps the
# last duplicate key) put release:attest back on the docker CLI image with an
# install, a stray tag and the password on the command line, and give
# test:signing-scripts an install and a missing suite. Each must be caught.
plant="$(mktemp)"; scratch+=("$plant")
{ cat "$ci"; cat <<'YML'

release:attest:
  image: $DOCKER_CLI_IMAGE
  tags: [birdcage-signing, extra]
  before_script:
    - apk add --no-cache $RELEASE_APK_PACKAGES
    - docker login -u u -p "$CI_REGISTRY_PASSWORD" "$CI_REGISTRY"
  script: [true]
test:signing-scripts:
  image: $DOCKER_CLI_IMAGE
  script:
    - apk add bash
    - bash scripts/policy-version.test.sh
YML
} > "$plant"
pf="$(signing_facts "$plant")"
for want in "attest-image=\$DOCKER_CLI_IMAGE" 'attest-tags=["birdcage-signing", "extra"]'; do
  check "planted defect: signing_facts reads '$want'" "$(tf grep -qxF "$want" <<< "$pf")" "facts: $(head -3 <<< "$pf" | tr '\n' ';')"
done
for key in attest-banned attest-pwarg sign-banned; do
  check "planted defect: $key is flagged" "$(tf bash -c '[ -n "$1" ] && [ "$1" != no ]' _ "$(sv "$pf" $key)")" "not flagged"
done
for key in attest-ensure attest-login sign-suites; do
  check "planted defect: $key is caught as missing" "$(tf [ "$(sv "$pf" $key)" = no ])" "reads '$(sv "$pf" $key)'"
done

# #286: simple form -- the job does not set allow_failure true. The builder may
# instead keep allow_failure and make its result feed a blocking check
# (e.g. verify-validation-evidence.sh); if so, they adjust this one test and say so.
check "#286: scan:trivy-images does not set allow_failure: true" \
  "$(tf [ "$(pinv trivy-allow-failure)" != True ])" "allow_failure is $(pinv trivy-allow-failure)"

# #304 / #235 (P-R1, P-R2): a release must leave <mirror repo>:latest on the
# release tag's digest for every image, moved only after every image is staged
# and checked. That logic lives in scripts/mirror-release.sh (stage, check,
# switch); release:mirror-release has to call it exactly once with all six
# <release repo>|<mirror repo> pairs and must not copy `latest` itself.
# mirror_analyse <ci yaml file>: prints facts about release:mirror-release.
mirror_analyse() {
python3 -I - "$1" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]), Loader=L)
job = doc.get("release:mirror-release")
job = job if isinstance(job, dict) else {}
lines = []
for entry in job.get("script") or []:
    if isinstance(entry, str):
        lines += [l.strip() for l in entry.splitlines() if l.strip() and not l.strip().startswith("#")]
text = "\n".join(lines)
pair = re.compile(r'"\$\{(\w+)_RELEASE_REPO\}\|\$\{(\w+)_MIRROR_REPO\}"')
pairs = [m for m in pair.findall(text)]
print("release-calls=%d" % len(re.findall(r"scripts/mirror-release\.sh\b", text)))
print("pairs=%d" % len(pairs))
print("pairs-matched=%s" % ("yes" if pairs and all(a == b for a, b in pairs) and len(set(a for a, _ in pairs)) == 6 else "no"))
print("image-calls=%d" % len(re.findall(r"scripts/mirror-image\.sh\b", text)))
print("latest-mentions=%d" % len([l for l in lines if re.search(r"\blatest\b", l)]))
print("inline-loop=%s" % ("yes" if re.search(r"^for\s+pair\s+in\b", text, re.M) else "no"))
PY
}
mirror_latest="$(mirror_analyse "$ci")"
mlv() { grep "^$1=" <<< "$mirror_latest" | head -1 | cut -d= -f2-; }
check "#304/#235: release:mirror-release runs scripts/mirror-release.sh exactly once" \
  "$(tf [ "$(mlv release-calls)" = 1 ])" "calls to scripts/mirror-release.sh: $(mlv release-calls)"
check "#304/#235: release:mirror-release passes all six <release repo>|<mirror repo> pairs, one per image" \
  "$(tf bash -c '[ "$1" = 6 ] && [ "$2" = yes ]' _ "$(mlv pairs)" "$(mlv pairs-matched)")" \
  "pairs: $(mlv pairs), each pair from one image and six distinct images: $(mlv pairs-matched)"
check "#304/#235: release:mirror-release no longer calls scripts/mirror-image.sh itself" \
  "$(tf [ "$(mlv image-calls)" = 0 ])" "direct calls to scripts/mirror-image.sh: $(mlv image-calls)"
check "#304/#235: release:mirror-release no longer copies latest inline or keeps the per-image loop" \
  "$(tf bash -c '[ "$1" = 0 ] && [ "$2" = no ]' _ "$(mlv latest-mentions)" "$(mlv inline-loop)")" \
  "lines naming latest: $(mlv latest-mentions), inline for-loop: $(mlv inline-loop)"


# #314: the merge-request pipeline carries a job named exactly `private-details`
# (the shared scan from ai/agent-infra), included at a pinned commit and
# overridden to run wherever lint:gitleaks runs. The local parse does not
# resolve the include, so this reads the include entry and the override as
# written in this file.
pd="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
text = open(sys.argv[1]).read()
doc = yaml.load(text, Loader=L)
COMMIT = "0f873ed021bef05bb7cdbce3e11ce90a39da27e7"
def say(k, v):
    print("%s=%s" % (k, "yes" if v else "no"))
FILE = "scripts/private-details/ci-template.yml"
inc = [e for e in (doc.get("include") or []) if isinstance(e, dict) and e.get("file") == FILE]
say("inc-one", len(inc) == 1)
e = inc[0] if inc else {}
say("inc-project", e.get("project") == "ai/agent-infra")
ref = str(e.get("ref", ""))
say("inc-ref-hex", re.fullmatch(r"[0-9a-f]{40}", ref) is not None)
say("inc-ref-commit", ref == COMMIT)
inputs = e.get("inputs") if isinstance(e.get("inputs"), dict) else {}
say("inc-sha-same", ref != "" and str(inputs.get("sha", "")) == ref)
say("inc-since-ok", len(inc) == 1 and ("since" not in inputs or re.fullmatch(r"[0-9a-f]{40}", str(inputs.get("since"))) is not None))
# the entry's own text: the ref line carries the version comment
block = re.search(r"^include:\n((?:[ \t#].*\n|\n)*)", text, re.M)
entries = re.split(r"(?m)^  - (?=project:)", block.group(1)) if block else []
mine = [b for b in entries if FILE in b]
say("inc-comment", len(mine) == 1 and re.search(r"(?m)^\s+ref:\s*[0-9a-f]{40}[ \t]+# private-details/v6[ \t]*$", mine[0]) is not None)
# the override, compared with lint:gitleaks
j = doc.get("private-details")
g = doc["lint:gitleaks"]
say("job-exists", isinstance(j, dict))
j = j if isinstance(j, dict) else {}
def ext(x):
    v = x.get("extends") or []
    return [v] if isinstance(v, str) else list(v)
say("job-stage", j.get("stage") == "lint")
say("job-extends", bool(ext(j)) and ext(j) == ext(g))
say("job-rules", j.get("rules") is not None and j.get("rules") == g.get("rules"))
def raw(name):
    m = re.search(r"(?m)^%s:\n((?:[ \t].*\n|\n)*)" % re.escape(name), text)
    return m.group(1) if m else ""
def anchors(name):
    m = re.search(r"(?m)^\s+<<:\s*(.*)$", raw(name))
    return m.group(1).strip() if m else None
pda = anchors("private-details")
pdt = re.findall(r"\*[A-Za-z_][A-Za-z0-9_]*", pda) if pda is not None else []
say("job-anchors", pda is not None and "*fast_gate" in pdt and "*git_safe" not in pdt)
say("job-tags", j.get("tags") == ["light"])
say("job-needs", j.get("needs") == [])
say("job-timeout", str(j.get("timeout")) == "5m")
say("job-no-allow-failure", bool(j) and not j.get("allow_failure", False))
say("job-no-script", bool(j) and "script" not in j and "before_script" not in j and "image" not in j)
banned = {"GITLEAKS", "PRIVATE_DETAILS_ALLOWLIST", "PRIVATE_DETAILS_ALLOWLIST_ONLY", "PRIVATE_DETAILS_RULES",
          "PRIVATE_DETAILS_SHA", "PRIVATE_DETAILS_REF", "PRIVATE_DETAILS_SINCE"}
say("job-no-banned-vars", bool(j) and not (banned & set((j.get("variables") or {}).keys())) and not any(b in raw("private-details") for b in banned))
# docs/ci-hops.md: wherever lint:gitleaks is named, private-details is too
doc_text = open(sys.argv[1].replace(".gitlab-ci.yml", "docs/ci-hops.md")).read()
rows = [l for l in doc_text.splitlines() if l.startswith("|") and "`lint:gitleaks`" in l]
say("docs-row", len(rows) >= 1 and any(l.startswith("| `private-details` |") for l in doc_text.splitlines()))
paras = [p for p in re.split(r"\n\s*\n", doc_text) if "`lint:gitleaks`" in p and not p.lstrip().startswith("|")]
say("docs-prose", len(paras) >= 1 and all("`private-details`" in p for p in paras))
PY
)" || { echo "FAIL could not read $ci for #314"; exit 1; }
pdchk() { # key, description
  check "#314: $2" "$(tf grep -qx "$1=yes" <<< "$pd")" "not met ($1)"
}
pdchk inc-one "the include list has exactly one scripts/private-details/ci-template.yml entry"
pdchk inc-project "the private-details include comes from project ai/agent-infra"
pdchk inc-ref-hex "the include ref is a full 40-character lowercase hex commit"
pdchk inc-ref-commit "the include ref is the commit 0f873ed0"
pdchk inc-sha-same "inputs.sha equals the include ref"
pdchk inc-since-ok "inputs.since, if present, is 40 lowercase hex characters"
pdchk inc-comment "the ref line carries the comment # private-details/v6"
pdchk job-exists "a top-level job named private-details exists"
pdchk job-stage "private-details is in the lint stage"
pdchk job-extends "private-details extends what lint:gitleaks extends"
pdchk job-rules "private-details has the same rules as lint:gitleaks"
pdchk job-anchors "private-details merges *fast_gate and not *git_safe (which would add a before_script)"
pdchk job-tags "private-details has tags: [light]"
pdchk job-needs "private-details has needs: []"
pdchk job-timeout "private-details has timeout: 5m"
pdchk job-no-allow-failure "private-details is not allowed to fail"
pdchk job-no-script "private-details sets no script, before_script or image"
pdchk job-no-banned-vars "private-details sets none of the template-owned variables"
pdchk docs-row "docs/ci-hops.md has a private-details row beside lint:gitleaks"
pdchk docs-prose "every paragraph of docs/ci-hops.md naming lint:gitleaks also names private-details"

# #353: the release-record check comes from ai/agent-infra, included at a
# pinned commit; this file only sets `needs: []` on its two jobs. The local
# parse does not resolve the include, so this reads the entry as written.
rr="$(python3 -I - "$ci" <<'PY'
import re, sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]).read(), Loader=L)
P = "f1562302d231378e6d11187ae096b95a150cfda4"
def say(k, v):
    print("%s=%s" % (k, "yes" if v else "no"))
FILE = "scripts/release-record/ci-template.yml"
inc = [e for e in (doc.get("include") or []) if isinstance(e, dict) and e.get("file") == FILE]
say("inc-one", len(inc) == 1)
e = inc[0] if inc else {}
say("inc-project", e.get("project") == "ai/agent-infra")
say("inc-ref", str(e.get("ref", "")) == P)
say("inc-inputs", e.get("inputs") == {"sha": P, "steps": "Cutting a release"})
say("inc-same", str(e.get("ref", "")) != "" and str(e.get("ref")) == str((e.get("inputs") or {}).get("sha")))
for name in ("release-record", "release-record-policy"):
    j = doc.get(name)
    say(name + "-only-needs", isinstance(j, dict) and j == {"needs": []})
    say(name + "-no-hooks", isinstance(j, dict) and "before_script" not in j and "after_script" not in j)
say("old-job-gone", "policy:release-record" not in doc)
PY
)" || { echo "FAIL could not read $ci for #353"; exit 1; }
rrchk() { # key, description
  check "#353: $2" "$(tf grep -qx "$1=yes" <<< "$rr")" "not met ($1)"
}
rrchk inc-one "exactly one scripts/release-record/ci-template.yml include"
rrchk inc-project "the release-record include comes from project ai/agent-infra"
rrchk inc-ref "the include ref is f1562302d231378e6d11187ae096b95a150cfda4"
rrchk inc-inputs "the inputs are exactly sha: <that commit> and steps: Cutting a release"
rrchk inc-same "inputs.sha equals the include ref"
rrchk release-record-only-needs "release-record is set to needs: [] and nothing else"
rrchk release-record-policy-only-needs "release-record-policy is set to needs: [] and nothing else"
rrchk release-record-no-hooks "release-record has no before_script or after_script"
rrchk release-record-policy-no-hooks "release-record-policy has no before_script or after_script"
rrchk old-job-gone "the job policy:release-record is gone"

# #353: the old job, its script and its test are gone, and no tracked file
# still names them (records, the changelog and .agents/ keep history). The
# names are built here so this file does not name them whole; this file is
# also excluded from the search.
old_job="policy:release-"; old_job="${old_job}record"
old_scr="scripts/release-record-"; old_scr="${old_scr}policy"
for f in "$old_scr.py" "$old_scr.test.sh"; do
  check "#353: $f is gone" "$(tf test ! -e "$repo_root/$f")" "still exists"
done
if git -C "$repo_root" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  left="$(git -C "$repo_root" grep -nIF -e "$old_job" -e "$old_scr" -- . \
    ':!docs/releases' ':!CHANGELOG.md' ':!.agents' ':!scripts/ci-config.test.sh' || true)"
  check "#353: nothing tracked still names the old job, script or test" \
    "$(tf test -z "$left")" "still named: $(head -3 <<<"$left" | tr '\n' ' ')"
else
  echo "skip #353: nothing tracked still names the old job (not a git work tree)"
fi

# #299: test:frontend caches npm's download cache (.npm/), not node_modules/,
# which `npm ci` deletes before it installs. The install line points npm at
# that cache and prefers it over the network.
npm299="$(python3 -I - "$ci" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)  # !reference
doc = yaml.load(open(sys.argv[1]).read(), Loader=L)
def say(k, v):
    print("%s=%s" % (k, "yes" if v else "no"))
def caches(job):
    c = job.get("cache") if isinstance(job, dict) else None
    if isinstance(c, dict):
        return [c]
    if isinstance(c, list):
        return [x for x in c if isinstance(x, dict)]
    return []
j = doc.get("test:frontend")
j = j if isinstance(j, dict) else {}
cs = caches(j)
say("paths", len(cs) == 1 and cs[0].get("paths") == [".npm/"])
bad = False
for name, job in doc.items():
    for c in caches(job):
        for p in (c.get("paths") or []):
            if str(p) in ("frontend/node_modules", "frontend/node_modules/"):
                bad = True
say("no-node-modules", not bad)
script = [str(s) for s in (j.get("script") or []) if isinstance(s, str)]
ci_lines = [s for s in script if s.split()[:2] == ["npm", "ci"]]
good = [s for s in ci_lines
        if ('--cache "$CI_PROJECT_DIR/.npm"' in s or "--cache $CI_PROJECT_DIR/.npm" in s)
        and "--prefer-offline" in s]
bare = [s for s in ci_lines if "--cache" not in s]
say("install", len(good) >= 1 and not bare)
key = cs[0].get("key") if len(cs) == 1 else None
key = key if isinstance(key, dict) else {}
pre = str(key.get("prefix", ""))
say("prefix", pre.startswith("npm-") and "$CI_COMMIT_REF_PROTECTED" in pre)
say("files", key.get("files") == ["frontend/package-lock.json"])
PY
)" || { echo "FAIL could not read $ci for #299"; exit 1; }
npmchk() { # key, description
  check "#299: $2" "$(tf grep -qx "$1=yes" <<< "$npm299")" "not met ($1)"
}
npmchk paths "test:frontend caches exactly .npm/"
npmchk no-node-modules "no job caches frontend/node_modules"
npmchk install "test:frontend installs with npm ci --cache \$CI_PROJECT_DIR/.npm --prefer-offline and has no bare npm ci"
npmchk prefix "the test:frontend cache key prefix starts with npm- and carries \$CI_COMMIT_REF_PROTECTED"
npmchk files "the test:frontend cache key follows exactly frontend/package-lock.json"

# 10. (#351, statement S42) build:isolated-base also builds the
#     helper and pushes it as isolated/helper:sha-<commit>, printing
#     ISOLATED_HELPER_DIGEST=sha256:<64 hex>. The job's own script is run with a
#     stub docker and a stub publish-image.sh: what it pushes, and what it prints
#     and writes to isolated-base.env, are read back.
s42="$(mktemp -d)"; scratch+=("$s42")
mkdir -p "$s42/bin" "$s42/scripts"
python3 -I - "$ci" "$s42/job.sh" <<'PY'
import sys, yaml
class L(yaml.SafeLoader):
    pass
L.add_multi_constructor("!", lambda loader, suffix, node: None)
job = yaml.load(open(sys.argv[1]), Loader=L)["build:isolated-base"]
open(sys.argv[2], "w").write("\n".join(str(l) for l in job["script"]) + "\n")
PY
cat > "$s42/bin/docker" <<'STUB'
#!/bin/sh
# Records the call; `image inspect` prints an image id, `build` reads its stdin.
echo "docker $*" >> "$S42_LOG"
case "$1" in
  build) cat > "$S42_DIR/build.$$" ;;
  image) echo "sha256:$(printf '%064d' 7)" ;;
esac
exit 0
STUB
cat > "$s42/scripts/publish-image.sh" <<'STUB'
#!/bin/sh
echo "publish $1" >> "$S42_LOG"
printf 'sha256:%s\n' "$(printf '%s' "$1" | od -An -tx1 | tr -d ' \n' | cut -c1-64 | sed 's/$/0000000000000000000000000000000000000000000000000000000000000000/' | cut -c1-64)"
STUB
chmod +x "$s42/bin/docker" "$s42/scripts/publish-image.sh"
sha42=0123456789abcdef0123456789abcdef01234567
: > "$s42/log"
s42_rc=0
( cd "$s42" && env -i PATH="$s42/bin:/usr/bin:/bin" HOME="$s42" S42_LOG="$s42/log" S42_DIR="$s42" \
    CI_REGISTRY=reg.example.test CI_REGISTRY_USER=u CI_REGISTRY_PASSWORD=fake-pass \
    CI_REGISTRY_IMAGE=reg.example.test/g/p CI_COMMIT_SHA="$sha42" CI_PIPELINE_ID=1 \
    CI_IMAGE_CACHE_DOCKERHUB=cache.example.test ALPINE_IMAGE=alpine:3.25 \
    sh job.sh > out.txt 2> err.txt ) || s42_rc=$?
check "#351 S42: build:isolated-base's script runs to the end with stubs" "$(tf test "$s42_rc" -eq 0)" "exit $s42_rc: $(head -c 200 "$s42/err.txt" | tr '\n' ' ')"
# The helper has the packages stack.sh's own helper has: the RUN line is read
# from stack.sh, so the two cannot differ.
want_run="$(sed -n 's/.*\(RUN apk add[^\\]*\)\\n.*/\1/p' "$repo_root/scripts/e2e/stack.sh" | head -1)"
check "#351 S42: the helper is built from ALPINE_IMAGE with stack.sh's RUN line [$want_run]" \
  "$(tf bash -c '[ -n "$2" ] && grep -lxF "$2" "$1"/build.* | xargs grep -l "^FROM alpine:3.25$" | grep -q .' _ "$s42" "$want_run")" "Dockerfiles built: $(cat "$s42"/build.* 2>/dev/null | tr '\n' '|')"
check "#351 S42: it publishes isolated/helper:sha-<commit>" \
  "$(tf grep -qxF "publish reg.example.test/g/p/isolated/helper:sha-$sha42" "$s42/log")" "publish calls: $(grep '^publish' "$s42/log" | tr '\n' ' ')"
check "#351 S42: it prints ISOLATED_HELPER_DIGEST=sha256:<64 hex>" \
  "$(tf grep -qE '^ISOLATED_HELPER_DIGEST=sha256:[0-9a-f]{64}$' "$s42/out.txt")" "output: $(tr '\n' ' ' < "$s42/out.txt" | head -c 300)"
check "#351 S42: isolated-base.env carries it, with the other two digests" \
  "$(tf bash -c 'grep -qE "^ISOLATED_HELPER_DIGEST=sha256:[0-9a-f]{64}$" "$1" && grep -q "^ISOLATED_CLI_DIGEST=" "$1" && grep -q "^ISOLATED_DIND_DIGEST=" "$1"' _ "$s42/isolated-base.env")" "isolated-base.env: $(tr '\n' ' ' < "$s42/isolated-base.env" 2>/dev/null)"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
