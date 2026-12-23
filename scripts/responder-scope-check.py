#!/usr/bin/env python3
"""Hold the pinned fixture scope to a project Owner's approval (#187, 97a).

  responder-scope-check.py fingerprint --root DIR
  responder-scope-check.py check --root DIR --notes-file N.json --members-file M.json
  responder-scope-check.py check --root DIR --api-url URL --members-url URL

The fingerprint is a sha256 over whole files (scripts/e2e/poisoner-stack.sh,
poisoner.sh, egress-selftest.sh, fixture-pull.sh, agent-settings.sh, journey.sh,
delivered-conf.sh, stack.sh, first-admin.sh and totp.sh, scripts/ci-ensure-image.sh,
scripts/runner/responder-isolated-pre-build.sh, the pin,
this script and responder-constraints.test.sh) and the .gitlab-ci.yml top-level keys
e2e:poisoner, build:isolated-images, lint:fixture-scope, .dind, .dind_isolated,
.gate, .dind_ready and include, plus the pipeline-wide default, variables and workflow (default and
workflow hash as null when absent; variables must exist). The YAML is read with
a strict parser (a duplicate or non-string key anywhere, an unknown tag, a
missing key, a parse error, or in a hashed mapping a << that follows a key or
brings one already set, is refused) and hashed as sorted JSON of what it
means, with the local `!reference` targets they use and the templates that blocks
and targets extend, to any depth. Comments and spelling do not count.

`check` first applies the tag rule: the file holds nothing GitLab and PyYAML
read differently (such as a << that brings a key set earlier in its mapping);
only e2e:poisoner carries the tag responder-isolated (extends resolved,
default tags applied, hidden templates included), and e2e:poisoner does; that
text stands nowhere else in the file; every tag is plain characters; no job
starts another pipeline; no old-style global key (image, services, cache,
before_script, after_script) stands at the top level; every include is a file from ai/agent-infra
pinned to a full commit sha, and GIT_STRATEGY and GIT_CHECKOUT are set nowhere. Then it passes only when a note on the issue carries a line reading exactly
`Approve responder scope <fingerprint>`, written by a user whose id is in the
members list with access level 50 (Owner). No user id is kept in the
repository. Live mode reads the token from the file named by
$RESPONDER_SCOPE_TOKEN and refuses any reply over 1 MiB. Everything else,
including every error, fails closed. Standard library plus PyYAML (CI pins it with hashes); python3 -I.
"""
import argparse
import hashlib
import json
import os
import re
import sys
import urllib.error
import urllib.parse
import urllib.request


FILES = (
    "scripts/e2e/poisoner-stack.sh",
    "scripts/e2e/poisoner.sh",
    "scripts/testdata/responder-pin.txt",
    "scripts/responder-scope-check.py",
    "scripts/responder-constraints.test.sh",
    "scripts/e2e/egress-selftest.sh",
    "scripts/e2e/fixture-pull.sh",
    # #258 SEC-5/SEC-7: these run beside the live fixture (the poisoner
    # stack and journey source or run them) or guard the isolated runner before any repo
    # script runs.
    "scripts/e2e/agent-settings.sh",
    "scripts/e2e/journey.sh",
    "scripts/e2e/delivered-conf.sh",
    "scripts/runner/responder-isolated-pre-build.sh",
    # #348: the job runs stack.sh itself, stack.sh hands the next two to its
    # helper container, and poisoner-stack.sh runs the last.
    "scripts/e2e/stack.sh",
    "scripts/e2e/first-admin.sh",
    "scripts/e2e/totp.sh",
    "scripts/ci-ensure-image.sh",
)
CI = ".gitlab-ci.yml"
BLOCKS = ("e2e:poisoner", "build:isolated-images", "lint:fixture-scope", ".dind", ".dind_isolated", ".gate", ".dind_ready", "include")
# Pipeline-wide keys: each can change what a job runs (BASH_ENV, hooks, rule
# variables). default and workflow may be absent (hashed as null); variables
# must be there.
PIPELINE = ("default", "variables", "workflow")
# The old spelling of `default`: GitLab gives these to every job that does not
# set its own, and the fingerprint does not hold them, so they are refused.
OLD_GLOBALS = ("image", "services", "cache", "before_script", "after_script")
OWNER_LEVEL = 50
MAX_REPLY = 1024 * 1024


class Refuse(Exception):
    pass


def read_bytes(root, rel):
    try:
        with open(os.path.join(root, rel), "rb") as fh:
            return fh.read()
    except OSError as e:
        raise Refuse("cannot read %s: %s" % (rel, e.strerror))


class Ref(list):
    """A GitLab `!reference [job, key...]` marker."""


def strict_loader(yaml):
    """A SafeLoader that refuses what could hide a change: a duplicate or
    non-string key anywhere (checked on the raw node pairs, before merge keys
    are flattened, so a `<<` override stays legal), and any tag but
    !reference."""
    class Strict(yaml.SafeLoader):
        def construct_mapping(self, node, deep=False):
            seen = set()
            for key_node, _ in node.value:
                if key_node.tag == "tag:yaml.org,2002:merge":
                    continue
                if not isinstance(key_node, yaml.ScalarNode) or key_node.tag != "tag:yaml.org,2002:str":
                    raise Refuse("a key that is not a plain string at line %d of %s" % (key_node.start_mark.line + 1, CI))
                if key_node.value in seen:
                    raise Refuse("the key %s appears twice in one mapping (line %d of %s)" % (
                        key_node.value, key_node.start_mark.line + 1, CI))
                seen.add(key_node.value)
            return super().construct_mapping(node, deep)

    Strict.add_constructor("!reference", lambda loader, node: Ref(loader.construct_sequence(node, deep=True)))
    return Strict


MERGE = "tag:yaml.org,2002:merge"


def merge_sources(yaml, value):
    if isinstance(value, yaml.MappingNode):
        return [value]
    if isinstance(value, yaml.SequenceNode) and all(isinstance(v, yaml.MappingNode) for v in value.value):
        return list(value.value)
    raise Refuse("a << that is not a mapping or a list of mappings (line %d of %s)" % (value.start_mark.line + 1, CI))


def all_keys(yaml, node, stack=()):
    """Every key a mapping node ends up with: its own and those it merges."""
    if id(node) in stack:
        raise Refuse("a << that merges a mapping into itself (line %d of %s)" % (node.start_mark.line + 1, CI))
    keys = set()
    for k, v in node.value:
        if k.tag == MERGE:
            for src in merge_sources(yaml, v):
                keys |= all_keys(yaml, src, stack + (id(node),))
        else:
            keys.add(k.value)
    return keys


def check_merges(yaml, node, seen):
    """In a mapping that is hashed, a << must lead and bring only keys the
    mapping does not otherwise set: PyYAML and GitLab disagree on which value
    wins in any other case, so neither reading is trusted."""
    if id(node) in seen:
        return
    seen.add(id(node))
    if isinstance(node, yaml.SequenceNode):
        for v in node.value:
            check_merges(yaml, v, seen)
        return
    if not isinstance(node, yaml.MappingNode):
        return
    explicit, merged = set(), set()
    for k, v in node.value:
        line = k.start_mark.line + 1
        if k.tag == MERGE:
            if explicit:
                raise Refuse("a << after an explicit key (line %d of %s)" % (line, CI))
            for src in merge_sources(yaml, v):
                ks = all_keys(yaml, src)
                if ks & merged:
                    raise Refuse("two merged mappings set the same key (line %d of %s)" % (line, CI))
                merged |= ks
                check_merges(yaml, src, seen)
        else:
            if k.value in merged:
                raise Refuse("the key %s is also brought in by a << (line %d of %s)" % (k.value, line, CI))
            explicit.add(k.value)
            check_merges(yaml, v, seen)


def check_colon(node, what):
    """Refuse a scalar GitLab reads as a Ruby symbol: `extends: :.i` names .i
    there and ":.i" here. Quotes or a block prevent that, but a bare `!` tag
    before them undoes it, so only an anchor may come first."""
    mark = node.start_mark
    if node.value.startswith(":") and not re.compile(r"""(&[\w-]+\s+)?["'|>]""").match(mark.buffer, mark.pointer):
        raise Refuse("tag rule: the %s %s starts with a colon, which GitLab can drop; "
                     "put it in quotes, with no tag before them (line %d of %s)" % (what, node.value[:80], mark.line + 1, CI))


def check_readings(yaml, node, seen, holders=()):
    """Everywhere in the file: refuse what PyYAML and GitLab read differently,
    so the tag rule judges the value GitLab uses.

    The main case is a << that brings a key set earlier in the same mapping:
    PyYAML keeps the earlier value, GitLab takes the merged one. The others
    would hide a key, a name or the << itself from this check. Nodes are
    visited in file order, so an anchor is always seen before its aliases.
    """
    if id(node) in seen:
        return
    seen.add(id(node))
    if isinstance(node, yaml.ScalarNode):
        check_colon(node, "value")
        if node.tag == "tag:yaml.org,2002:binary":  # GitLab decodes it, so its text is hidden here
            raise Refuse("tag rule: a value with the tag %s (line %d of %s)" % (
                node.tag, node.start_mark.line + 1, CI))
    elif node.tag not in ("tag:yaml.org,2002:map", "tag:yaml.org,2002:seq", "!reference"):
        # GitLab ignores a tag such as !!pairs; PyYAML builds something the rules below skip.
        raise Refuse("tag rule: a mapping or list with the tag %s (line %d of %s)" % (
            node.tag, node.start_mark.line + 1, CI))
    if isinstance(node, yaml.SequenceNode):
        for v in node.value:
            check_readings(yaml, v, seen, holders)
    if not isinstance(node, yaml.MappingNode):
        return
    holders += (id(node),)
    keys = set()
    for k, v in node.value:
        where = "(line %d of %s)" % (k.start_mark.line + 1, CI)
        if k.tag != MERGE:
            if not isinstance(k, yaml.ScalarNode) or k.tag != "tag:yaml.org,2002:str":
                raise Refuse("tag rule: a key that is not a plain string %s" % where)
            if k.value == "<<":  # GitLab still merges a quoted or aliased one
                raise Refuse("tag rule: a << written as a quoted or tagged string %s" % where)
            check_colon(k, "key")
            keys.add(k.value)
            check_readings(yaml, v, seen, holders)
            continue
        if k.value != "<<":  # GitLab takes `!!merge x` as a key named x
            raise Refuse("tag rule: a merge key not written << %s" % where)
        if isinstance(v, yaml.SequenceNode) and id(v) in seen:  # GitLab merges nothing here
            raise Refuse("tag rule: a << that takes its whole list from an alias %s" % where)
        sources = merge_sources(yaml, v)
        if any(id(src) in holders for src in sources):  # GitLab merges only the part above the <<
            raise Refuse("tag rule: a << that merges a mapping it is inside %s" % where)
        check_readings(yaml, v, seen, holders)
        brought = set().union(*(all_keys(yaml, src) for src in sources))
        if brought & keys:
            raise Refuse("tag rule: a << sets again a key set earlier in the same mapping: %s %s; "
                         "GitLab and this check would read different values" % (", ".join(sorted(brought & keys)), where))
        keys |= brought


def load_ci(root):
    try:
        import yaml
    except ImportError:
        raise Refuse("PyYAML is not installed; failing closed")
    text = read_bytes(root, CI).decode("utf-8", "strict")
    try:
        loader = strict_loader(yaml)(text)
        try:
            node = loader.get_single_node()
            doc = loader.construct_document(node) if node is not None else None
        finally:
            loader.dispose()
    except Refuse:
        raise
    except Exception as e:  # yaml.YAMLError, constructor errors, anything else
        raise Refuse("%s does not parse as plain GitLab YAML (%s)" % (CI, type(e).__name__))
    if not isinstance(doc, dict) or not doc:
        raise Refuse("%s is not a non-empty mapping" % CI)
    # Construction flattens << in place, so the merge checks read a second,
    # untouched composition of the same text.
    fresh = strict_loader(yaml)(text)
    try:
        top = fresh.get_single_node()
    finally:
        fresh.dispose()
    return doc, top, yaml


def plain(value):
    """JSON-safe copy of a parsed value; refuses anything else."""
    if isinstance(value, Ref):
        return {"!reference": [plain(v) for v in value]}
    if isinstance(value, dict):
        return {k: plain(v) for k, v in value.items()}
    if isinstance(value, list):
        return [plain(v) for v in value]
    if value is None or isinstance(value, (str, bool, int)):
        return value
    if isinstance(value, float) and value == value and value not in (float("inf"), float("-inf")):
        return value
    raise Refuse("a value of type %s in %s cannot be fingerprinted" % (type(value).__name__, CI))


def walk(value, refs, extends):
    if isinstance(value, Ref):
        if value and isinstance(value[0], str):
            refs.add(value[0])
        return
    if isinstance(value, dict):
        for k, v in value.items():
            if k == "extends":
                for name in (v if isinstance(v, list) else [v]):
                    if isinstance(name, str):
                        extends.add(name)
            walk(v, refs, extends)
    elif isinstance(value, list):
        for v in value:
            walk(v, refs, extends)


def has_ref(value):
    if isinstance(value, Ref):
        return True
    if isinstance(value, dict):
        return any(has_ref(v) for v in value.values())
    if isinstance(value, list):
        return any(has_ref(v) for v in value)
    return False


def ci_digest_input(root):
    doc, top, yaml = load_ci(root)
    nodes = {k.value: v for k, v in top.value if k.tag != MERGE}
    seen = set()

    def take(name):
        if name in nodes:
            check_merges(yaml, nodes[name], seen)
        return doc[name]

    blocks = {}
    for key in BLOCKS:
        if key not in doc:
            raise Refuse("no %s key in %s" % (key, CI))
        blocks[key] = take(key)
    for key in PIPELINE:
        if key not in doc and key == "variables":
            raise Refuse("no %s key in %s" % (key, CI))
        blocks[key] = take(key) if key in doc else None
    refs, extends = set(), set()
    for v in blocks.values():
        walk(v, refs, extends)
    templates, targets = {}, {}
    todo = [(templates, n) for n in extends] + [(targets, n) for n in refs]
    while todo:
        found, name = todo.pop()
        # A name that is not in this file is in an included one.
        if name in found or name not in doc or (found is templates and name in blocks):
            continue
        if found is targets and has_ref(doc[name]):
            raise Refuse("the !reference target %s itself holds a !reference" % name)
        found[name] = take(name)
        more_refs, more_extends = set(), set()
        walk(doc[name], more_refs, more_extends)
        todo += [(templates, n) for n in more_extends] + [(targets, n) for n in more_refs]
    payload = {"blocks": blocks, "extends": templates, "references": targets}
    return json.dumps(plain(payload), sort_keys=True, separators=(",", ":"), ensure_ascii=True,
                      allow_nan=False).encode()


# The tag rule (#258 SEC-7, ruling SEC round 2): only e2e:poisoner may reach
# the isolated runner, and it must. Read from the checkout's .gitlab-ci.yml
# with extends resolved and default tags applied. An include could add a job
# this file does not show, so the only include allowed is a project file
# pinned to a full commit sha (the include block is also fingerprinted).
TAG = "responder-isolated"
POISONER = "e2e:poisoner"
GIT_VARS = ("GIT_STRATEGY", "GIT_CHECKOUT")
INCLUDE_PROJECT = "ai/agent-infra"
NOT_JOBS = {"include", "stages", "variables", "workflow", "image", "services",
            "cache", "before_script", "after_script"}


def resolve_ref(doc, ref):
    cur = doc
    for part in ref:
        if not isinstance(cur, dict) or not isinstance(part, str) or part not in cur:
            raise Refuse("tag rule: a !reference %s that this file does not hold" % list(ref))
        cur = cur[part]
    return cur


def resolved_job(doc, name, stack=()):
    if name in stack:
        raise Refuse("tag rule: extends loops through %s" % name)
    job = doc.get(name)
    if not isinstance(job, dict):
        return {}  # a template from a pinned include: not visible here
    out = {}
    ext = job.get("extends", [])
    for parent in (ext if isinstance(ext, list) else [ext]):
        if not isinstance(parent, str):
            raise Refuse("tag rule: %s extends something that is not a job name" % name)
        out.update(resolved_job(doc, parent, stack + (name,)))
    out.update({k: v for k, v in job.items() if k != "extends"})
    return out


def job_tags(doc, name):
    job = resolved_job(doc, name)
    if "trigger" in job:
        raise Refuse("tag rule: %s starts another pipeline (trigger), whose jobs this check cannot see" % name)
    inherit = job.get("inherit", {})
    inherit = inherit.get("default", True) if isinstance(inherit, dict) else True
    if not isinstance(inherit, bool) and (type(inherit) is not list or not all(isinstance(i, str) for i in inherit)):
        raise Refuse("tag rule: the inherit: default of %s is not true, false or a list of names" % name)
    if "tags" in job:
        tags = job["tags"]
    else:
        default = doc.get("default") if isinstance(doc.get("default"), dict) else {}
        use = inherit is True or (isinstance(inherit, list) and "tags" in inherit)
        tags = default.get("tags", []) if use else []
    if isinstance(tags, Ref):
        tags = resolve_ref(doc, tags)
        if isinstance(tags, Ref):  # GitLab follows it further
            raise Refuse("tag rule: the tags of %s are a !reference to another !reference" % name)
    if tags is None:
        tags = []
    if not isinstance(tags, list) or not all(isinstance(t, str) for t in tags):
        raise Refuse("tag rule: the tags of %s are not a plain list of names" % name)
    if not all(re.fullmatch("[A-Za-z0-9_-]+", t) for t in tags):
        # GitLab expands $NAME and %NAME%, splits at commas and drops outer spaces and quotes.
        raise Refuse("tag rule: a tag of %s is not made only of plain characters (letters, digits, _ and -)" % name)
    return tags


def check_reserved(yaml, node, seen):
    """Refuse the reserved tag's text in any key or value, and any !reference
    to e2e:poisoner, so that no job here or in an included file can pick the
    tag up from this file."""
    if id(node) in seen:
        return
    seen.add(id(node))
    if isinstance(node, yaml.ScalarNode):
        if TAG in node.value.lower():
            raise Refuse("tag rule: the text %s at line %d of %s; only %s may hold it, in its tags" % (
                TAG, node.start_mark.line + 1, CI, POISONER))
        return
    if node.tag == "!reference" and node.value and node.value[0].value == POISONER:
        raise Refuse("tag rule: a !reference to %s at line %d of %s; only %s may use its tag" % (
            POISONER, node.start_mark.line + 1, CI, POISONER))
    for child in node.value:
        for n in (child if isinstance(child, tuple) else (child,)):
            check_reserved(yaml, n, seen)


def check_reserved_file(yaml, top):
    # e2e:poisoner's own tags are skipped, not marked seen: an alias to them,
    # or to the whole job, is still refused where it is used.
    seen = set()
    for key, value in top.value:
        if key.value == POISONER and isinstance(value, yaml.MappingNode):
            for k, v in value.value:
                check_reserved(yaml, k, seen)
                if k.value != "tags":
                    check_reserved(yaml, v, seen)
        else:
            check_reserved(yaml, key, seen)
            check_reserved(yaml, value, seen)


def git_overrides(value, where="the top level"):
    """Where GIT_STRATEGY or GIT_CHECKOUT is set as a key, anywhere: in any
    variables block (top level, default, a job, a template, rules, workflow)
    or a parallel matrix. Either can leave an earlier, approved checkout in
    place while new job lines run (#258 SEC-7 F1)."""
    if isinstance(value, dict):
        for k, v in value.items():
            if k in GIT_VARS:
                raise Refuse("tag rule: %s sets %s, which could keep a stale approved checkout "
                             "while new job lines run; refusing" % (where, k))
            git_overrides(v, k if where == "the top level" else where)
    elif isinstance(value, list):
        for v in value:
            git_overrides(v, where)


def commit_inputs(inputs):
    """True when an include's inputs are commit shas and nothing else.

    An input reaches the included template, so free text could hand it the
    reserved tag: as a variable, or in two halves the template joins. A sha
    can do neither.
    """
    return (isinstance(inputs, dict) and bool(inputs)
            and all(isinstance(k, str) and re.fullmatch("[a-z_]+", k)
                    and isinstance(v, str) and re.fullmatch("[0-9a-f]{40}", v)
                    for k, v in inputs.items()))


def tag_rule(root):
    doc, top, yaml = load_ci(root)
    check_readings(yaml, top, set())
    check_reserved_file(yaml, top)
    git_overrides(doc)
    for key in OLD_GLOBALS:
        if key in doc:
            raise Refuse("tag rule: %s at the top level of %s, which every job that does not set its own takes; "
                         "write it under default" % (key, CI))
    inc = doc.get("include", [])
    for entry in (inc if isinstance(inc, list) else [inc]):
        if not (isinstance(entry, dict) and set(entry) - {"inputs"} == {"project", "ref", "file"}
                and ("inputs" not in entry or commit_inputs(entry["inputs"]))
                and entry["project"] == INCLUDE_PROJECT
                and isinstance(entry["ref"], str) and len(entry["ref"]) == 40
                and all(c in "0123456789abcdef" for c in entry["ref"])):
            raise Refuse("tag rule: %s includes something other than a file from %s pinned to a commit sha "
                         "(with commit shas as its only inputs), "
                         "so a job tagged %s could come from outside it" % (CI, INCLUDE_PROJECT, TAG))
    if POISONER not in doc:
        raise Refuse("tag rule: no %s job" % POISONER)
    # default and hidden templates too: a job in an included file could use them.
    # Hidden ones go last, so a job here that uses one is named first.
    for name in sorted(doc, key=lambda n: n.startswith(".")):
        if isinstance(doc[name], Ref):
            raise Refuse("tag rule: %s is itself a !reference, which could bring any tag" % name)
        if name in NOT_JOBS or not isinstance(doc[name], dict):
            continue
        has = TAG in job_tags(doc, name)
        if name == POISONER and not has:
            raise Refuse("tag rule: %s does not carry the tag %s" % (POISONER, TAG))
        if name != POISONER and has:
            raise Refuse("tag rule: %s carries the tag %s; only %s may" % (name, TAG, POISONER))


def fingerprint(root):
    digest = hashlib.sha256()
    for rel in FILES:
        data = read_bytes(root, rel)
        digest.update(("[file %s %d]\n" % (rel, len(data))).encode())
        digest.update(data)
    data = ci_digest_input(root)
    digest.update(("[ci %d]\n" % len(data)).encode())
    digest.update(data)
    return digest.hexdigest()


def token():
    path = os.environ.get("RESPONDER_SCOPE_TOKEN", "")
    if not path:
        raise Refuse("RESPONDER_SCOPE_TOKEN names no token file; failing closed")
    try:
        with open(path, encoding="utf-8") as fh:
            tok = fh.read().strip()
    except OSError as e:
        raise Refuse("cannot read the token file: %s" % e.strerror)
    if not tok:
        raise Refuse("the token file is empty; failing closed")
    return tok


def fetch_list(url, tok):
    parts = urllib.parse.urlsplit(url)
    if parts.scheme not in ("http", "https"):
        raise Refuse("API URLs must be http or https")
    items, page = [], 1
    while page and page <= 50:
        query = urllib.parse.parse_qsl(parts.query) + [("per_page", "100"), ("page", str(page))]
        full = urllib.parse.urlunsplit(parts._replace(query=urllib.parse.urlencode(query)))
        req = urllib.request.Request(full, headers={"PRIVATE-TOKEN": tok})  # noqa: S310 -- scheme is checked http/https above
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:  # noqa: S310 -- http/https only, checked above
                raw = resp.read(MAX_REPLY + 1)
                nxt = resp.headers.get("X-Next-Page", "")
        except (urllib.error.URLError, OSError, ValueError) as e:
            raise Refuse("could not read %s: %s" % (parts.path, type(e).__name__))
        if len(raw) > MAX_REPLY:
            raise Refuse("a reply from %s is over 1 MiB" % parts.path)
        try:
            body = json.loads(raw.decode("utf-8"))
        except ValueError:
            raise Refuse("the reply from %s is not JSON" % parts.path)
        if not isinstance(body, list):
            raise Refuse("the reply from %s is not a list" % parts.path)
        items.extend(body)
        page = int(nxt) if nxt.isdigit() else 0
    return items


def load_list(path):
    try:
        with open(path, "rb") as fh:
            raw = fh.read(MAX_REPLY + 1)
        if len(raw) > MAX_REPLY:
            raise Refuse("%s is over 1 MiB" % os.path.basename(path))
        body = json.loads(raw.decode("utf-8"))
    except (OSError, ValueError) as e:
        raise Refuse("cannot read %s: %s" % (os.path.basename(path), type(e).__name__))
    if not isinstance(body, list):
        raise Refuse("%s is not a list" % os.path.basename(path))
    return body


def owners_of(members):
    return {m["id"] for m in members
            if isinstance(m, dict) and type(m.get("id")) is int and m.get("access_level") == OWNER_LEVEL}


def approved(notes, owners, fp):
    want = "Approve responder scope " + fp
    for n in notes:
        if not isinstance(n, dict):
            continue
        author = n.get("author")
        uid = author.get("id") if isinstance(author, dict) else None
        body = n.get("body")
        if type(uid) is not int or uid not in owners or not isinstance(body, str):
            continue
        if any(ln.strip() == want for ln in body.split("\n")):
            return True
    return False


def main(argv):
    ap = argparse.ArgumentParser(prog="responder-scope-check.py")
    sub = ap.add_subparsers(dest="cmd", required=True)
    f = sub.add_parser("fingerprint")
    f.add_argument("--root", required=True)
    c = sub.add_parser("check")
    c.add_argument("--root", required=True)
    n = c.add_mutually_exclusive_group(required=True)
    n.add_argument("--notes-file")
    n.add_argument("--api-url")
    m = c.add_mutually_exclusive_group(required=True)
    m.add_argument("--members-file")
    m.add_argument("--members-url")
    args = ap.parse_args(argv)
    try:
        fp = fingerprint(args.root)
        if args.cmd == "fingerprint":
            print(fp)
            return 0
        tag_rule(args.root)
        if args.notes_file and args.members_url or args.api_url and args.members_file:
            raise Refuse("give both lists as files or both as URLs")
        if os.environ.get("GITLAB_CI") == "true" and (args.notes_file or args.members_file):
            raise Refuse("under GitLab CI the lists come from the API only, never from files")
        if args.api_url:
            tok = token()
            notes = fetch_list(args.api_url, tok)
            members = fetch_list(args.members_url, tok)
        else:
            notes = load_list(args.notes_file)
            members = load_list(args.members_file)
        owners = owners_of(members)
        if not owners:
            raise Refuse("the members list names no Owner; failing closed")
        if approved(notes, owners, fp):
            print("scope fingerprint %s is approved by a project Owner" % fp)
            return 0
        print("scope fingerprint %s has no approval from a project Owner on the issue.\n"
              "The pinned fixture scope changed: an Owner must post a line reading exactly\n"
              "  Approve responder scope %s" % (fp, fp), file=sys.stderr)
        return 3  # #271: the only problem is the missing approval; every other refusal is 1
    except Refuse as e:
        print("responder-scope-check: %s" % e, file=sys.stderr)
        return 1


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except SystemExit:
        raise
    except BaseException as e:  # fail closed on anything unforeseen
        print("responder-scope-check: unexpected %s; failing closed" % type(e).__name__, file=sys.stderr)
        sys.exit(1)
