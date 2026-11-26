#!/usr/bin/env python3
"""Hold the pinned fixture scope to a project Owner's approval (#187, 97a).

  responder-scope-check.py fingerprint --root DIR
  responder-scope-check.py check --root DIR --notes-file N.json --members-file M.json
  responder-scope-check.py check --root DIR --api-url URL --members-url URL

The fingerprint is a sha256 over whole files (scripts/e2e/poisoner-stack.sh,
poisoner.sh, egress-selftest.sh and fixture-pull.sh, the pin, this script and
responder-constraints.test.sh) and the .gitlab-ci.yml top-level keys
e2e:poisoner, lint:fixture-scope, .dind, .dind_isolated, .gate, .dind_ready and
include, plus the pipeline-wide default, variables and workflow (default and
workflow hash as null when absent; variables must exist). The YAML is read with
a strict parser (a duplicate or non-string key anywhere, an unknown tag, a
missing key, a parse error, or in a hashed mapping a << that follows a key or
brings one already set, is refused) and hashed as sorted JSON of what it
means, with the templates the blocks extend and the local `!reference` targets
they use. Comments and spelling do not count.

`check` passes only when a note on the issue carries a line reading exactly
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
)
CI = ".gitlab-ci.yml"
BLOCKS = ("e2e:poisoner", "lint:fixture-scope", ".dind", ".dind_isolated", ".gate", ".dind_ready", "include")
# Pipeline-wide keys: each can change what a job runs (BASH_ENV, hooks, rule
# variables). default and workflow may be absent (hashed as null); variables
# must be there.
PIPELINE = ("default", "variables", "workflow")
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
    nodes = {k.value: v for k, v in top.value if k.tag != MERGE}
    return doc, nodes, yaml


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
    doc, nodes, yaml = load_ci(root)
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
    templates = {}
    todo = sorted(extends)
    while todo:
        name = todo.pop()
        if name in templates or name in blocks or name not in doc:
            continue
        templates[name] = take(name)
        more, ext2 = set(), set()
        walk(doc[name], more, ext2)
        refs |= more
        todo.extend(sorted(ext2))
    targets = {}
    for name in sorted(refs):
        if name in doc:  # a target in an included file is not in this one
            if has_ref(doc[name]):
                raise Refuse("the !reference target %s itself holds a !reference" % name)
            targets[name] = take(name)
    payload = {"blocks": blocks, "extends": templates, "references": targets}
    return json.dumps(plain(payload), sort_keys=True, separators=(",", ":"), ensure_ascii=True,
                      allow_nan=False).encode()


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
        return 1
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
