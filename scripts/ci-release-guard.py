#!/usr/bin/env python3
"""Refuse a .gitlab-ci.yml that lets one job both judge a release and ship it.

The house rule for releases (issue #90) is that no job both judges an
artefact and ships it, and that exactly one job may hold the signing key.
Those properties currently live only in prose. This guard turns them into a
red pipeline instead, the way `ci-e2e-guard.py` already does for the
live-testing rule.

What it refuses, and why each one matters:

  - the `release` stage missing from `stages:`, or present with no jobs at
    all -- a release with nothing in it passes silently;
  - none, or more than one, job calling `scripts/attest-tested-image.sh` --
    exactly one job may hold the signing key, so either extreme is wrong;
  - that signing job missing the `birdcage-signing` tag -- the key is
    fenced by the runner, not by this file, so a signing job without the
    tag would run on an ordinary runner and either fail confusingly or
    succeed somewhere it should not;
  - any other job carrying the `birdcage-signing` tag -- the tag is what
    puts a job on the runner that mounts the key, so a second job wearing
    it, in any stage, could read the key with every other rule still
    green;
  - that signing job also calling a publish/promote script or a raw
    `docker push` / `docker buildx imagetools create` -- it signs, it does
    not ship;
  - any job calling both the signer and the evidence verifier -- minting
    evidence and judging it are different jobs by design;
  - a publish/promote job that also calls the signer -- the converse of the
    point above, named so the message points at the shipping job;
  - a `release`-stage job that is not `interruptible: false` -- a
    cancelled release can leave a pushed digest with no evidence, or a
    validated digest with no name;
  - a `release`-stage job with `allow_failure: true` that is not also
    `when: manual` -- a release step allowed to fail is not a gate.

    The manual exception is #99's: the single button that cuts a release
    is a manual job, GitLab makes manual jobs allow_failure by default,
    and forcing it false would leave every `main` pipeline reading
    "blocked" forever waiting for a release nobody intends to cut yet.
    The failure this rule exists to prevent -- a release step going
    quietly green after failing -- cannot happen to a job a human is
    watching, because they just pressed it.

    Both places are checked, because `allow_failure` and `when` can sit
    at the top of a job or inside an entry of its `rules:`, and a rule
    that only looked at the first would be silently blind to the shape
    this project actually uses.

The stage name and the job set are read from the CI config itself, not
copied here, so the guard cannot drift from what it guards.

A second mode, `--main-push`, checks the push to `main` (#327). `main`
never builds what ships: release:promote ships the images `preview` built
and validated, and scripts/release-candidate.sh refuses unless `main`'s
tree is the tree they were built from. So a gate job on that push tests
source that is not what is released, and only costs time. This mode fails,
naming each job, if any job other than these can run on a push to `main`:

  - the fast checks, whose `rules:` are `.fast_gate`'s own (the anchor,
    `<<: *fast_gate`, `extends: .fast_gate` or `!reference [.fast_gate,
    rules]`) -- under five minutes, and release:promote waits for them;
  - release:promote, release:mirror-release, release:gitlab and
    sync:mirror-to-github.

See `main_push_offenders` for how a job's rules are read.

Usage: scripts/ci-release-guard.py [path-to-.gitlab-ci.yml]
       scripts/ci-release-guard.py --main-push [path-to-.gitlab-ci.yml]
Exit codes: 0 fine; 1 a rule above is broken (or, with --main-push, a job
other than those can run on a push to `main`); 2 the file could not be
read (fail red, never quietly green).
"""
import re
import sys

STAGE = "release"

SIGN = "scripts/attest-tested-image.sh"
VERIFY = "scripts/verify-validation-evidence.sh"
PUBLISH_CHANNEL = "scripts/publish-channel.sh"
PROMOTE_RELEASE = "scripts/promote-release.sh"
PUBLISH_IMAGE = "scripts/publish-image.sh"
DOCKER_PUSH = "docker push"
DOCKER_IMAGETOOLS = "docker buildx imagetools create"
SIGNING_TAG = "birdcage-signing"


def _loader(yaml):
    """A SafeLoader that accepts GitLab's `!reference [job, key]` tag, kept
    as a one-key mapping so a rules list that uses it still compares equal to
    the anchor it came from."""
    class Loader(yaml.SafeLoader):
        pass
    Loader.add_constructor(
        "!reference", lambda l, n: {"!reference": l.construct_sequence(n)})
    return Loader


def load(path):
    try:
        import yaml
    except ImportError:
        print("ci-release-guard: PyYAML is not installed, so the CI config "
              "cannot be parsed. Install it rather than skipping this "
              "check.", file=sys.stderr)
        raise SystemExit(2)
    try:
        with open(path) as f:
            doc = yaml.load(f, Loader=_loader(yaml))
    except (OSError, yaml.YAMLError) as err:
        print(f"ci-release-guard: cannot read {path}: {err}", file=sys.stderr)
        raise SystemExit(2)
    if not isinstance(doc, dict):
        print(f"ci-release-guard: {path} is not a mapping", file=sys.stderr)
        raise SystemExit(2)
    return doc


def allow_failure_settings(body):
    """Every place this job decides allow_failure, with the `when` beside it.

    GitLab lets both keys sit at the top of a job or inside an entry of
    its `rules:`, and the two are read together -- `allow_failure: true`
    means something different next to `when: manual` than it does alone.
    Yielding (description, allow_failure, when) for each place keeps the
    caller from having to know that, and keeps the message able to say
    which place it found.
    """
    yield "on the job", body.get("allow_failure"), body.get("when")
    rules = body.get("rules")
    if isinstance(rules, list):
        for index, rule in enumerate(rules):
            if isinstance(rule, dict):
                yield (f"in rules[{index}]", rule.get("allow_failure"),
                       rule.get("when"))


def jobs_in_stage(doc, stage):
    """Every top-level job naming this stage.

    A key whose value is not a mapping is not a job (`stages:`,
    `variables:`), and a key starting with a dot is a template, never
    run on its own.
    """
    out = {}
    for name, body in doc.items():
        if name.startswith(".") or not isinstance(body, dict):
            continue
        if body.get("stage") == stage:
            out[name] = body
    return out


def all_jobs(doc):
    """Every top-level job, in any stage, for the checks that are not
    stage-specific (the signing rules apply wherever the signer lives).

    Dot-prefixed keys are templates, never run on their own. Keys such as
    `workflow:`, `default:` or `variables:` are configuration, not jobs, so
    a mapping only counts as a job here if it carries a `script:` or a
    `stage:` -- every real job has at least one of those.
    """
    out = {}
    for name, body in doc.items():
        if name.startswith(".") or not isinstance(body, dict):
            continue
        if "script" in body or "stage" in body:
            out[name] = body
    return out


def script_lines(body):
    """Every line of a job's script/before_script/after_script.

    Each key may be a single multi-line string or a list of lines; either
    way this flattens them so a substring search sees all of them.
    """
    lines = []
    for key in ("script", "before_script", "after_script"):
        val = body.get(key)
        if isinstance(val, str):
            lines.extend(val.splitlines())
        elif isinstance(val, list):
            for item in val:
                if isinstance(item, str):
                    lines.extend(item.splitlines())
    return lines


def calls(body, substring):
    """True if a job's script/before_script/after_script mentions this
    path or command anywhere -- that is what "a job calls a script" means
    throughout this file."""
    return any(substring in line for line in script_lines(body))


def check(path):
    doc = load(path)
    problems = []

    stages = doc.get("stages")
    if not isinstance(stages, list) or STAGE not in stages:
        problems.append(
            f"`{STAGE}` is missing from `stages:`. A release stage that "
            f"does not exist cannot gate anything, and every pipeline "
            f"would still pass.")
        release_jobs = {}
    else:
        release_jobs = jobs_in_stage(doc, STAGE)
        if not release_jobs:
            problems.append(
                f"the `{STAGE}` stage exists but no job is in it. A "
                f"stage with nothing in it passes silently, which is "
                f"the failure this guard exists to catch.")

    jobs = all_jobs(doc)

    signers = [name for name, body in sorted(jobs.items())
               if calls(body, SIGN)]

    if not signers:
        problems.append(
            f"no job calls {SIGN}. Nothing signs the tested image, so a "
            f"release would ship with no evidence attached.")
    elif len(signers) > 1:
        problems.append(
            f"more than one job calls {SIGN}: {', '.join(signers)}. "
            f"Exactly one job may hold the signing key.")
    else:
        signer = signers[0]
        body = jobs[signer]
        tags = body.get("tags")
        if not isinstance(tags, list) or SIGNING_TAG not in tags:
            problems.append(
                f"{signer}: calls {SIGN} but its `tags:` do not include "
                f"`{SIGNING_TAG}`. The key is fenced by the runner, not by "
                f"this file, so without the tag it would run on an "
                f"ordinary runner and fail confusingly -- or worse, "
                f"succeed somewhere it should not.")
        for ship_script in (PUBLISH_CHANNEL, PROMOTE_RELEASE, PUBLISH_IMAGE):
            if calls(body, ship_script):
                problems.append(
                    f"{signer}: signs the image with {SIGN} but also "
                    f"calls {ship_script}. It signs; it does not ship.")
        if calls(body, DOCKER_PUSH):
            problems.append(
                f"{signer}: signs the image with {SIGN} but also runs "
                f"`{DOCKER_PUSH}`. It signs; it does not ship.")
        if calls(body, DOCKER_IMAGETOOLS):
            problems.append(
                f"{signer}: signs the image with {SIGN} but also runs "
                f"`{DOCKER_IMAGETOOLS}`. It signs; it does not ship.")

    for name, body in sorted(jobs.items()):
        if name in signers:
            continue
        tags = body.get("tags")
        if isinstance(tags, list) and SIGNING_TAG in tags:
            problems.append(
                f"{name}: carries the `{SIGNING_TAG}` tag but does not "
                f"call {SIGN}. That tag is what puts a job on the runner "
                f"that mounts the key, so only the signer may carry it.")

    for name, body in sorted(jobs.items()):
        if calls(body, SIGN) and calls(body, VERIFY):
            problems.append(
                f"{name}: calls both {SIGN} and {VERIFY}. Minting "
                f"evidence and judging it are different jobs by design.")

    for name, body in sorted(jobs.items()):
        if calls(body, PUBLISH_CHANNEL) or calls(body, PROMOTE_RELEASE):
            if calls(body, SIGN):
                problems.append(
                    f"{name}: ships the release but also calls {SIGN}. "
                    f"It ships; it must not also hold the signing key.")

    for name, body in sorted(release_jobs.items()):
        if body.get("interruptible") is not False:
            problems.append(
                f"{name}: is not `interruptible: false`. A cancelled "
                f"release can leave a pushed digest with no evidence, or "
                f"a validated digest with no name.")
        for where, allow_failure, when in allow_failure_settings(body):
            if allow_failure is True and when != "manual":
                problems.append(
                    f"{name}: allow_failure is true {where} without "
                    f"`when: manual`. A release step allowed to fail is "
                    f"not a gate; the one exception is the manual button "
                    f"that cuts a release, which a human is watching.")

    if problems:
        print("ci-release-guard: the release stage does not hold the "
              "line:\n", file=sys.stderr)
        for p in problems:
            print(f"  - {p}", file=sys.stderr)
        print("\nSee issue #90. If a release job genuinely has to change "
              "shape, change this guard deliberately and say why.",
              file=sys.stderr)
        return 1

    signer = signers[0]
    print(f"ci-release-guard: {len(release_jobs)} job(s) in the `{STAGE}` "
          f"stage, signed exactly once by {signer} (tagged "
          f"{SIGNING_TAG}), no job both judges and ships.")
    return 0


# --- --main-push (#327) -----------------------------------------------------

MAIN_PUSH_ALLOWED = ("release:promote", "release:mirror-release",
                     "release:gitlab", "sync:mirror-to-github")
FAST_GATE = ".fast_gate"

# The variables a push to `main` sets, as far as a rule can tell: a branch
# push, so no tag, no merge request and no schedule. None is "unset" (null in
# GitLab's expression language). Any variable not listed is unknown here
# ($MIRROR_TO_GITHUB, or one a workflow rule sets), and a comparison with an
# unknown side is unknown, never assumed false.
MAIN_PUSH_VARS = {
    "CI_PIPELINE_SOURCE": "push",
    "CI_COMMIT_BRANCH": "main",
    "CI_COMMIT_REF_NAME": "main",
    "CI_COMMIT_TAG": None,
    "CI_PIPELINE_SCHEDULE_DESCRIPTION": None,
    "CI_MERGE_REQUEST_IID": None,
    "CI_MERGE_REQUEST_SOURCE_BRANCH_NAME": None,
    "CI_MERGE_REQUEST_TARGET_BRANCH_NAME": None,
    "CI_MERGE_REQUEST_EVENT_TYPE": None,
}

UNKNOWN = "unknown"  # third truth value beside True and False

_TOKEN = re.compile(r"""
    \s*(?:
      (?P<op>==|!=|=~|!~|&&|\|\||\(|\))
    | (?P<var>\$\{?[A-Za-z_][A-Za-z0-9_]*\}?)
    | "(?P<dq>[^"]*)"
    | '(?P<sq>[^']*)'
    | /(?P<re>(?:\\.|[^/\\])*)/(?P<flags>[a-z]*)
    | (?P<null>null)\b
    )""", re.X)


class _Unparsed(Exception):
    pass


def _tokens(expr):
    out, pos = [], 0
    expr = expr.strip()
    while pos < len(expr):
        m = _TOKEN.match(expr, pos)
        if not m or m.end() == pos:
            raise _Unparsed(expr)
        pos = m.end()
        if m.group("op"):
            out.append(("op", m.group("op")))
        elif m.group("var"):
            out.append(("var", m.group("var").strip("${}")))
        elif m.group("dq") is not None:
            out.append(("str", m.group("dq")))
        elif m.group("sq") is not None:
            out.append(("str", m.group("sq")))
        elif m.group("re") is not None:
            out.append(("re", (m.group("re"), m.group("flags"))))
        else:
            out.append(("null", None))
    return out


def _and(a, b):
    if a is False or b is False:
        return False
    if a is True and b is True:
        return True
    return UNKNOWN


def _or(a, b):
    if a is True or b is True:
        return True
    if a is False and b is False:
        return False
    return UNKNOWN


def _value(tok, env):
    kind, val = tok
    if kind == "var":
        return env[val] if val in env else UNKNOWN
    if kind == "null":
        return None
    return val


def _compare(left, op, right, env):
    lv = _value(left, env)
    if op in ("=~", "!~"):
        if right[0] != "re" or lv is UNKNOWN:
            return UNKNOWN
        if lv is None:
            hit = False
        else:
            pattern, flags = right[1]
            reflags = re.I if "i" in flags else 0
            try:
                hit = re.search(pattern.replace("\\/", "/"), lv, reflags) is not None
            except re.error:
                return UNKNOWN
        return hit if op == "=~" else not hit
    rv = _value(right, env)
    if lv is UNKNOWN or rv is UNKNOWN:
        return UNKNOWN
    return (lv == rv) if op == "==" else (lv != rv)


def evaluate(expr, env):
    """GitLab's `rules: if:` language, evaluated with three values: True,
    False or UNKNOWN (a variable this file cannot know). Anything it cannot
    parse is UNKNOWN, so it never reads as a stop and may read as a
    selector -- red rather than quietly green."""
    try:
        toks = _tokens(expr)
    except _Unparsed:
        return UNKNOWN
    pos = 0

    def peek():
        return toks[pos] if pos < len(toks) else None

    def take():
        nonlocal pos
        pos += 1
        return toks[pos - 1]

    def primary():
        tok = peek()
        if tok is None:
            raise _Unparsed(expr)
        if tok == ("op", "("):
            take()
            val = disjunction()
            if take() != ("op", ")"):
                raise _Unparsed(expr)
            return val
        if tok[0] not in ("var", "str", "null"):
            raise _Unparsed(expr)
        left = take()
        nxt = peek()
        if nxt and nxt[0] == "op" and nxt[1] in ("==", "!=", "=~", "!~"):
            op = take()[1]
            right = peek()
            if right is None or right[0] == "op":
                raise _Unparsed(expr)
            take()
            return _compare(left, op, right, env)
        # a bare `$VAR`: true when set and not empty
        val = _value(left, env)
        if val is UNKNOWN:
            return UNKNOWN
        return bool(val)

    def conjunction():
        val = primary()
        while peek() == ("op", "&&"):
            take()
            val = _and(val, primary())
        return val

    def disjunction():
        val = conjunction()
        while peek() == ("op", "||"):
            take()
            val = _or(val, conjunction())
        return val

    try:
        val = disjunction()
    except (_Unparsed, IndexError):
        return UNKNOWN
    if pos != len(toks):
        return UNKNOWN
    return val


def _resolve_reference(doc, ref, seen):
    """What `!reference [.name, key, ...]` points at, if it is in this file.

    None when the target is not here: the ai/agent-infra snippets
    (`.dev-landing`, `.batch-intake`, `.catchup-check`,
    `.dev-landing-check`) come from `include:` and this guard cannot read
    them.
    """
    if not isinstance(ref, list) or not ref or tuple(ref) in seen:
        return None
    node = doc
    for key in ref:
        if not isinstance(node, dict) or key not in node:
            return None
        node = node[key]
    return node


OPAQUE = object()  # a rule reached through a reference this file lacks


def flat_rules(doc, rules, seen=()):
    """A job's rules in order, nested lists and in-file `!reference`s
    expanded as GitLab does. A reference into an included file becomes
    the marker OPAQUE."""
    out = []
    items = rules if isinstance(rules, list) else [rules]
    for item in items:
        if isinstance(item, list):
            out.extend(flat_rules(doc, item, seen))
        elif isinstance(item, dict) and set(item) == {"!reference"}:
            ref = item["!reference"]
            target = _resolve_reference(doc, ref, seen)
            if target is None:
                out.append(OPAQUE)
            else:
                out.extend(flat_rules(doc, target, seen + (tuple(ref),)))
        else:
            out.append(item)
    return out



def job_rules(doc, body, seen=()):
    """The `rules:` a job runs with: its own, else the first found along
    its in-file `extends:` chain (the last template named wins, as in
    GitLab). Returns (rules, how); rules None means it has none it could
    read: `how` says whether that is "none" (GitLab runs such a job on
    every push) or "unreadable" (an included template may set them)."""
    if "rules" in body:
        return body["rules"], "own"
    ext = body.get("extends") or []
    names = [ext] if isinstance(ext, str) else list(ext)
    unreadable = False
    for name in reversed(names):
        tpl = doc.get(name)
        if not isinstance(tpl, dict) or name in seen:
            unreadable = True
            continue
        rules, how = job_rules(doc, tpl, seen + (name,))
        if rules is not None:
            return rules, "extends"
        unreadable = unreadable or how == "unreadable"
    return None, "unreadable" if unreadable else "none"


def takes_fast_gate(doc, body):
    """True if the job's rules are `.fast_gate`'s own rules list."""
    fast = doc.get(FAST_GATE)
    if not isinstance(fast, dict) or "rules" not in fast:
        return False
    rules = body.get("rules")
    if "rules" in body:
        # `<<: *fast_gate`: YAML anchors share one object, so a job that
        # merely copies the same conditions does not count.
        if rules is fast["rules"]:
            return True
        ref = {"!reference": [FAST_GATE, "rules"]}
        return rules == ref or rules == [ref]
    ext = body.get("extends") or []
    names = [ext] if isinstance(ext, str) else list(ext)
    for name in reversed(names):
        if name == FAST_GATE:
            return True
        tpl = doc.get(name)
        if isinstance(tpl, dict) and "rules" in tpl:
            return takes_fast_gate(doc, tpl)
    return False


def main_push_verdict(doc, body):
    """Whether this job can run on a push to `main`: (can_run, why).

    Rules are read in order, as GitLab does; the first that matches
    decides. A rule with `when: never` whose `if:` is surely true on that
    push (`$CI_PIPELINE_SOURCE == "push" && $CI_COMMIT_BRANCH == "main"`,
    or a bare `when: never`) stops the job there. A rule that is not
    `when: never` and whose `if:` is not surely false (or that has no
    `if:`) can select the push, so the job can run. A `when: never` rule
    that might or might not match (an unknown variable) stops nothing.

    A `!reference` into an included ai/agent-infra snippet counts as
    neither a stop nor a selector: the snippets cannot be read from here,
    and they key on `dev` and on merge requests into the batches, never on
    a push to `main`.

    `workflow:` is not consulted: it decides whether a pipeline exists, and
    this project's ends in `when: always`, so it never stops a push to
    `main`.
    """
    raw, how = job_rules(doc, body)
    if raw is None:
        if how == "none":
            return True, ("has no `rules:`, so GitLab runs it on every "
                          "push")
        return True, ("takes its `rules:` from a template this file does "
                      "not hold, so they cannot be checked")
    for index, rule in enumerate(flat_rules(doc, raw)):
        if rule is OPAQUE:
            continue
        if not isinstance(rule, dict):
            return True, f"rules[{index}] is not a mapping"
        cond = rule.get("if")
        hit = True if cond is None else (
            evaluate(cond, MAIN_PUSH_VARS) if isinstance(cond, str)
            else UNKNOWN)
        if rule.get("when") == "never":
            if hit is True:
                return False, f"stopped by rules[{index}]"
            continue
        if hit is not False:
            shown = cond if cond is not None else "(no if:)"
            return True, f"rules[{index}] can select it: {shown}"
    return False, "no rule selects it"


def main_push_jobs(doc):
    """{job: (can_run, why, allowed)} for every job in the file."""
    out = {}
    for name, body in sorted(all_jobs(doc).items()):
        can_run, why = main_push_verdict(doc, body)
        allowed = name in MAIN_PUSH_ALLOWED or takes_fast_gate(doc, body)
        out[name] = (can_run, why, allowed)
    return out


def check_main_push(path):
    doc = load(path)
    verdicts = main_push_jobs(doc)
    offenders = [(n, why) for n, (can_run, why, allowed)
                 in verdicts.items() if can_run and not allowed]
    if offenders:
        print("ci-release-guard: jobs that can run on a push to `main`, "
              "where only the fast checks, the release jobs and the mirror "
              "may:\n", file=sys.stderr)
        for name, why in offenders:
            print(f"  - {name}: {why}", file=sys.stderr)
        print("\n`main` ships the build `preview` validated; a gate there "
              "tests nothing that is released (#327). Put the rule "
              "`if: $CI_PIPELINE_SOURCE == \"push\" && $CI_COMMIT_BRANCH == "
              "\"main\"` / `when: never` before the job's first rule that "
              "selects `main` (`.not_on_main_push`).", file=sys.stderr)
        return 1
    running = [n for n, (can_run, _, _) in verdicts.items() if can_run]
    print(f"ci-release-guard: {len(running)} job(s) can run on a push to "
          f"`main`, all fast checks, release jobs or the mirror: "
          f"{', '.join(running) or 'none'}.")
    return 0


if __name__ == "__main__":
    args = sys.argv[1:]
    if args and args[0] == "--main-push":
        raise SystemExit(check_main_push(args[1] if len(args) > 1 else ".gitlab-ci.yml"))
    raise SystemExit(check(args[0] if args else ".gitlab-ci.yml"))
