#!/usr/bin/env bash
# Tests that a job which needs a gated job is never offered in a pipeline the
# needed job is left out of (#264). GitLab refuses to create the pipeline at
# all ("'X' job needs 'Y' job, but 'Y' does not exist in the pipeline"), so on
# a push to dev, where `.gate` stops the heavy jobs, e2e:poisoner (manual, with
# rules of its own) broke every dev push pipeline.
#
# 1. General rule (form chosen: structural). Every job whose rules are
#    `.gate`'s rules (`<<: *gate`, or extends) is a "gated" job. Any job with a
#    non-optional `needs` entry on a gated job must have a rules list that
#    starts with `.gate`'s three stop references, in order: `.dev-landing`,
#    `.batch-intake` and `.catchup-check` (job_rule each). Why structural and
#    not "absent wherever the needed job is absent": the stops are template
#    includes from ai/agent-infra whose conditions this file cannot evaluate,
#    and starting with the same references is the cheap, exact way to be
#    absent wherever `.gate` jobs are. `needs` entries marked `optional: true`
#    are exempt (GitLab accepts those when the needed job is absent).
# 2. e2e:poisoner specifically: the three stops, then exactly its own four
#    `if:` rules (never on a push to main, #327: it needs build:images, which
#    does not run there; never on schedule; manual on merge requests into dev,
#    preview or main; manual on dev, preview and main pushes).
#
# The `!reference` tags are read as markers, not resolved: the templates live
# in another project, so the test compares the references themselves, as
# `.gate` does. Runs in lint:scripts (every scripts/*.test.sh); needs python3
# with PyYAML.
# shellcheck disable=SC2016 # fixture YAML and bash -c bodies hold literal $CI_ variables and $1
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/.." && pwd)"
ci="$repo_root/.gitlab-ci.yml"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass=0; fail=0

check() { # name, ok(0/1), detail
  if [ "$2" -eq 0 ]; then pass=$((pass + 1)); echo "ok   $1"
  else fail=$((fail + 1)); echo "FAIL $1: $3"; fi
}
tf() { if "$@"; then echo 0; else echo 1; fi; }

cat > "$work/stops.py" <<'PY'
import sys, yaml

class L(yaml.SafeLoader):
    pass

def tagged(loader, suffix, node):
    if suffix == "reference":
        return {"__ref__": loader.construct_sequence(node)}
    return None

L.add_multi_constructor("!", tagged)
STOPS = [{"__ref__": [t, "job_rule"]} for t in (".dev-landing", ".batch-intake", ".catchup-check")]

def load(path):
    return yaml.load(open(path), Loader=L)

def rules_of(job):
    r = job.get("rules")
    return r if isinstance(r, list) else []

def needed(job):
    out = []
    for n in job.get("needs") or []:
        if isinstance(n, str):
            out.append(n)
        elif isinstance(n, dict) and n.get("job") and not n.get("optional"):
            out.append(n["job"])
    return out

def resolved_extends(doc, job, seen=()):
    # rules a job gets from `extends` when it has none of its own
    if "rules" in job:
        return job["rules"]
    ext = job.get("extends") or []
    for e in ([ext] if isinstance(ext, str) else ext):
        if e in doc and e not in seen and isinstance(doc[e], dict):
            r = resolved_extends(doc, doc[e], seen + (e,))
            if r is not None:
                return r
    return None

def violations(doc):
    gate = doc[".gate"]["rules"]
    jobs = {n: j for n, j in doc.items() if isinstance(j, dict)}
    for n, j in jobs.items():
        j = dict(j)
        r = resolved_extends(doc, j)
        if r is not None:
            j["rules"] = r
        jobs[n] = j
    gated = {n for n, j in jobs.items() if not n.startswith(".") and rules_of(j) == gate}
    out = []
    for n, j in sorted(jobs.items()):
        if n.startswith("."):
            continue
        for dep in needed(j):
            if dep in gated and rules_of(j)[:3] != STOPS:
                out.append("%s needs %s without the gate's three stops first" % (n, dep))
    return out

def poisoner(doc):
    r = rules_of(doc["e2e:poisoner"])
    out = []
    if r[:3] != STOPS:
        out.append("rules do not start with the three stop references")
    own = [(x.get("if"), x.get("when")) for x in r[3:] if isinstance(x, dict) and "__ref__" not in x]
    mr = '$CI_PIPELINE_SOURCE == "merge_request_event" && ($CI_MERGE_REQUEST_TARGET_BRANCH_NAME == "dev" || $CI_MERGE_REQUEST_TARGET_BRANCH_NAME == "preview" || $CI_MERGE_REQUEST_TARGET_BRANCH_NAME == "main")'
    want = [
        ('$CI_PIPELINE_SOURCE == "push" && $CI_COMMIT_BRANCH == "main"', "never"),
        ('$CI_PIPELINE_SOURCE == "schedule"', "never"),
        (mr, "manual"),
        ('$CI_COMMIT_BRANCH == "dev" || $CI_COMMIT_BRANCH == "preview" || $CI_COMMIT_BRANCH == "main"', "manual"),
    ]
    if len(r) != 3 + len(own) or own != want:
        out.append("own rules after the stops are not the expected four if: rules: %r" % (r[3:],))
    return out

mode, path = sys.argv[1], sys.argv[2]
doc = load(path)
for line in (violations(doc) if mode == "needs" else poisoner(doc)):
    print(line)
PY

run() { python3 -I "$work/stops.py" "$1" "$2"; }

# --- self-tests: the check can fail, and does not fail on good input ---
stops='    - !reference [.dev-landing, job_rule]
    - !reference [.batch-intake, job_rule]
    - !reference [.catchup-check, job_rule]'
cat > "$work/head.yml" <<YML
.gate: &gate
  rules:
$stops
    - if: \$CI_COMMIT_BRANCH == "dev"
build:
  <<: *gate
YML
{ cat "$work/head.yml"; printf 'user:\n  <<: *gate\n  needs: [build]\n'; } > "$work/good.yml"
{ cat "$work/head.yml"; printf 'user:\n  rules:\n%s\n    - if: $CI_COMMIT_BRANCH == "dev"\n      when: manual\n  needs: [{job: build, artifacts: true}]\n' "$stops"; } > "$work/good2.yml"
{ cat "$work/head.yml"; printf 'user:\n  rules:\n    - if: $CI_COMMIT_BRANCH == "dev"\n      when: manual\n  needs: [{job: build, artifacts: true}]\n'; } > "$work/bad.yml"
{ cat "$work/head.yml"; printf 'user:\n  rules:\n%s\n    - if: $CI_COMMIT_BRANCH == "dev"\n  needs: [{job: build}]\n' "$(printf '%s\n' "$stops" | awk 'NR==1{a=$0;next} NR==2{print;print a;next} {print}')"; } > "$work/bad-order.yml"
{ cat "$work/head.yml"; printf 'user:\n  rules:\n    - if: $CI_COMMIT_BRANCH == "dev"\n  needs: [{job: build, optional: true}]\n'; } > "$work/optional.yml"
check "self-test: a job on the gate's rules passes" "$(tf [ -z "$(run needs "$work/good.yml")" ])" "$(run needs "$work/good.yml")"
check "self-test: a job with the three stops then its own rules passes" "$(tf [ -z "$(run needs "$work/good2.yml")" ])" "$(run needs "$work/good2.yml")"
check "self-test: a job with its own rules and no stops is caught" "$(tf bash -c 'grep -q "user needs build" <<< "$1"' _ "$(run needs "$work/bad.yml")")" "not caught"
check "self-test: the stops in the wrong order are caught" "$(tf bash -c 'grep -q "user needs build" <<< "$1"' _ "$(run needs "$work/bad-order.yml")")" "not caught"
check "self-test: an optional need is exempt" "$(tf [ -z "$(run needs "$work/optional.yml")" ])" "$(run needs "$work/optional.yml")"

# --- 1. the general rule, on the real file ---
v="$(run needs "$ci")"
check "every job that needs a gated job starts with the gate's three stops (#264)" "$(tf [ -z "$v" ])" "$(tr '\n' ';' <<< "$v")"

# --- 2. e2e:poisoner ---
p="$(run poisoner "$ci")"
check "e2e:poisoner has the three stops, then its own four if: rules, the main-push stop first (#264, #327)" "$(tf [ -z "$p" ])" "$(tr '\n' ';' <<< "$p")"

echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
