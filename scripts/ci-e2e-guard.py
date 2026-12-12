#!/usr/bin/env python3
"""Refuse a .gitlab-ci.yml that lets the live checks be skipped.

docs/testing.md ("Live testing is not optional") says every piece of the
security infrastructure is live tested on every change that affects it. A rule in a document is a note
to whoever reads it; this is the same rule as a red job.

What it refuses, and why each one matters:

  - the `e2e` stage missing from `stages:`, or present with no jobs at
    all -- the live checks silently stop running and every pipeline
    still goes green;
  - an `e2e` job with `allow_failure: true` -- it runs, it fails, the
    pipeline passes anyway, and nobody looks;
  - an `e2e` job with `when: manual` or `when: never` -- a check
    somebody has to remember to press is not a check;
  - an `e2e` job whose rules never match a merge request -- the same
    thing by a longer route;
  - an `e2e` job whose rules are not exactly the `.gate` or the
    `.higher_bar` anchor -- docs/ci-hops.md says which checks run at
    which hop, and a hand-written `if:` that looks close enough is how
    that arrangement decays without anyone editing this file;
  - no `e2e` job at the `.higher_bar` hop -- `preview` would then carry
    the same bar as `dev`, and "the higher bar" would be a sentence in
    a document rather than a pipeline shape;
  - no `e2e` job at the `.gate` hop -- the merge-request gate would
    have no live checks of its own left in it.

Weakening the live checks is then a visible change to this file rather
than a quiet line in a job definition.

One exception, named here so it stays visible (#187, owner decision
103a): `e2e:poisoner`, real Responder on the dedicated isolated runner, is
an on-demand job -- manual, allowed to fail, offered only in protected
pipelines. It is exempt from the rules above only while its synthetic
stand-in, `e2e:poisoner-synthetic`, is in the `e2e` stage on the `.gate`
rules, so the same journey still runs on every merge request.

A second, unrelated rule lives in this same file because it is the
mirror image of the first one (#139): an `audit:`-prefixed job (the
scheduled-only staleness check, and anything shaped like it later) must
never run anywhere the live checks do, and must never quietly start
running on a merge request or on `dev` either. So it refuses:

  - an `audit:` job in the `e2e` stage -- a check that only reads the
    outside world proves nothing about the code under test, and has no
    business sharing the stage that does;
  - an `audit:` job whose `rules:` has any branch, other than a
    `when: never` one, that does not require
    `$CI_PIPELINE_SOURCE == "schedule"` -- the whole point of running it
    on a schedule is that nothing about it is worth a merge request
    waiting on a round trip to half a dozen registries, and a rule that
    can also match a push or a merge request quietly turns it back into
    one.

The stage name and the job prefix are read from the CI config itself,
not copied here, so the guard cannot drift from what it guards. The
same is true of the two anchors' rule lists: this file reads
`doc['.gate']['rules']` and `doc['.higher_bar']['rules']` rather than
copying their `if:` conditions, so a hop's rules can only be changed by
editing them once, in the config itself.

Usage: scripts/ci-e2e-guard.py [path-to-.gitlab-ci.yml]
Exit codes: 0 fine; 1 a rule above is broken; 2 the file could not be
read (fail red, never quietly green).
"""
import re
import sys

STAGE = "e2e"

# On-demand e2e job -> the stand-in that must run at the `.gate` hop in its
# place (#187, decision 103a). See the module docstring.
ON_DEMAND = {"e2e:poisoner": "e2e:poisoner-synthetic"}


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
        print("ci-e2e-guard: PyYAML is not installed, so the CI config "
              "cannot be parsed. Install it rather than skipping this "
              "check.", file=sys.stderr)
        raise SystemExit(2)
    try:
        with open(path) as f:
            doc = yaml.load(f, Loader=_loader(yaml))
    except (OSError, yaml.YAMLError) as err:
        print(f"ci-e2e-guard: cannot read {path}: {err}", file=sys.stderr)
        raise SystemExit(2)
    if not isinstance(doc, dict):
        print(f"ci-e2e-guard: {path} is not a mapping", file=sys.stderr)
        raise SystemExit(2)
    return doc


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


def rules_reach_merge_requests(body):
    """True unless the job's own rules can never match a merge request.

    A job with no `rules:` runs by default, which is fine. Anchors are
    already expanded by the YAML loader, so a job taking its rules from
    a shared anchor is read here exactly as GitLab reads it.
    """
    rules = body.get("rules")
    if rules is None:
        return True
    if not isinstance(rules, list):
        return True
    for rule in rules:
        if not isinstance(rule, dict):
            continue
        cond = str(rule.get("if", ""))
        if "merge_request_event" not in cond:
            continue
        # A matching rule that then refuses to run is worse than none.
        return rule.get("when") not in ("never",)
    return False


SCHEDULE_ONLY = re.compile(r'\$CI_PIPELINE_SOURCE\s*==\s*["\']schedule["\']')


def audit_jobs(doc):
    """Every top-level job whose name starts with `audit:`."""
    return {
        name: body
        for name, body in doc.items()
        if isinstance(name, str) and name.startswith("audit:") and isinstance(body, dict)
    }


def audit_rules_are_schedule_only(rules):
    """True iff `rules:` is a non-empty list, every branch that is not a
    bare `when: never` requires `$CI_PIPELINE_SOURCE == "schedule"`, and
    at least one such schedule-gated branch exists (otherwise the job
    can never run at all, which is not what "schedule-only" means)."""
    if not isinstance(rules, list) or not rules:
        return False
    saw_schedule_branch = False
    for rule in rules:
        if not isinstance(rule, dict):
            return False
        if rule.get("when") == "never":
            continue
        cond = str(rule.get("if", ""))
        # The literal equality, not merely the two words: a `!=` or an
        # `||` containing them would read as schedule-gated while
        # matching everything else.
        if not SCHEDULE_ONLY.search(cond) or "||" in cond:
            return False
        saw_schedule_branch = True
    return saw_schedule_branch


def anchor_rules(doc, name):
    """The `rules:` list of a top-level anchor, or None if it is unusable.

    Anchors are expanded by the YAML loader, so `.gate` and `.higher_bar`
    appear here as ordinary mappings -- read directly, the same as any
    other job, rather than copied into this file.
    """
    body = doc.get(name)
    if not isinstance(body, dict):
        return None
    rules = body.get("rules")
    return rules if isinstance(rules, list) else None


def check(path):
    doc = load(path)
    problems = []

    stages = doc.get("stages")
    if not isinstance(stages, list) or STAGE not in stages:
        problems.append(
            f"`{STAGE}` is missing from `stages:`. The live checks in "
            f"docs/testing.md ('Live testing is not optional') have nowhere "
            f"to run, and every pipeline would still pass.")
        jobs = {}
    else:
        jobs = jobs_in_stage(doc, STAGE)
        if not jobs:
            problems.append(
                f"the `{STAGE}` stage exists but no job is in it. A "
                f"stage with nothing in it passes silently, which is "
                f"the failure this guard exists to catch.")

    on_demand = {n: b for n, b in jobs.items() if n in ON_DEMAND}
    jobs = {n: b for n, b in jobs.items() if n not in ON_DEMAND}

    for name, body in sorted(jobs.items()):
        if body.get("allow_failure") is True:
            problems.append(
                f"{name}: allow_failure is true. It would run, fail, "
                f"and the pipeline would go green anyway.")
        when = body.get("when")
        if when in ("manual", "never"):
            problems.append(
                f"{name}: when is {when!r}. A live check somebody has "
                f"to remember to press is not a live check.")
        if not rules_reach_merge_requests(body):
            problems.append(
                f"{name}: its rules never match a merge request, so a "
                f"change can reach dev without it having run.")

    gate_rules = anchor_rules(doc, ".gate")
    higher_bar_rules = anchor_rules(doc, ".higher_bar")
    gate_class, higher_bar_class = [], []

    if gate_rules is None or higher_bar_rules is None:
        problems.append(
            "the `.gate` and/or `.higher_bar` anchors are missing, or "
            "have no `rules:` list, so the hop arrangement in "
            "docs/ci-hops.md has no anchors left to enforce.")
    elif jobs:
        for name, body in sorted(jobs.items()):
            rules = body.get("rules")
            if rules == gate_rules:
                gate_class.append(name)
            elif rules == higher_bar_rules:
                higher_bar_class.append(name)
            else:
                problems.append(
                    f"{name}: its rules are an unrecognised shape -- "
                    f"neither the `.gate` nor the `.higher_bar` anchor. "
                    f"The guard refuses rather than guesses; see "
                    f"docs/ci-hops.md.")
        if not gate_class:
            problems.append(
                f"no `{STAGE}` job is at the `.gate` hop.")
        if not higher_bar_class:
            problems.append(
                f"no `{STAGE}` job is at the `.higher_bar` hop, so "
                f"`preview` would carry the same bar as `dev`.")

    for name in sorted(on_demand):
        stand_in = ON_DEMAND[name]
        if stand_in not in jobs or gate_rules is None or jobs[stand_in].get("rules") != gate_rules:
            problems.append(
                f"{name}: it is on demand only because {stand_in} runs "
                f"in its place at the `.gate` hop, and {stand_in} is not "
                f"in the `{STAGE}` stage on the `.gate` rules.")

    for name, body in sorted(audit_jobs(doc).items()):
        if body.get("stage") == STAGE:
            problems.append(
                f"{name}: an `audit:` job is in the `{STAGE}` stage. It "
                f"proves nothing about the code under test and has no "
                f"business sharing the stage that does.")
        if not audit_rules_are_schedule_only(body.get("rules")):
            problems.append(
                f"{name}: its rules let it run somewhere other than a "
                f"schedule -- every branch that is not `when: never` "
                f"must require $CI_PIPELINE_SOURCE == \"schedule\".")

    if problems:
        print("ci-e2e-guard: the live checks can be skipped:\n",
              file=sys.stderr)
        for p in problems:
            print(f"  - {p}", file=sys.stderr)
        print("\nSee docs/testing.md, 'Live testing is not optional', and "
              "issue #78. If a check genuinely has to change, change "
              "this guard deliberately and say why.", file=sys.stderr)
        return 1

    print(f"ci-e2e-guard: {len(jobs)} job(s) in the `{STAGE}` stage, none "
          f"skippable ({len(gate_class)} at .gate, {len(higher_bar_class)} "
          f"at .higher_bar).")
    return 0


if __name__ == "__main__":
    raise SystemExit(check(sys.argv[1] if len(sys.argv) > 1 else ".gitlab-ci.yml"))
