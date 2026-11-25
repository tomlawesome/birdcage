#!/usr/bin/env python3
"""Hold the pinned fixture scope to a project Owner's approval (#187, 97a).

  responder-scope-check.py fingerprint --root DIR
  responder-scope-check.py check --root DIR --notes-file N.json --members-file M.json
  responder-scope-check.py check --root DIR --api-url URL --members-url URL

The fingerprint is a sha256 over whole files (poisoner-stack.sh, poisoner.sh,
the pin, this script and responder-constraints.test.sh) and the .gitlab-ci.yml
blocks e2e:poisoner, lint:fixture-scope, .dind and .gate, comments included.
A block ends at the next top-level key. A missing file or block is an error.

`check` passes only when a note on the issue carries a line reading exactly
`Approve responder scope <fingerprint>`, written by a user whose id is in the
members list with access level 50 (Owner). No user id is kept in the
repository. Live mode reads the token from the file named by
$RESPONDER_SCOPE_TOKEN and refuses any reply over 1 MiB. Everything else,
including every error, fails closed. Standard library only; python3 -I.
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
)
CI = ".gitlab-ci.yml"
BLOCKS = ("e2e:poisoner", "lint:fixture-scope", ".dind", ".gate", ".dind_ready")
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


TOP_KEY = re.compile(r"""^(?:"([^"]*)"|'([^']*)'|([^\s#'"].*?))\s*:(?:\s|$)""")


def top_key(line):
    """The key of a column-0 YAML line, quotes removed, or None."""
    if not line or line[0] in " \t#-":
        return None
    m = TOP_KEY.match(line)
    if not m:
        return None
    return next(g for g in m.groups() if g is not None)


def block(lines, key):
    out, inside = [], False
    for ln in lines:
        if ln and ln[0] not in " \t#":
            inside = top_key(ln) == key
        if inside:
            out.append(ln)
    if not out:
        raise Refuse("no %s block in %s" % (key, CI))
    while out and (not out[-1].strip() or out[-1][0] == "#"):
        out.pop()  # trailing comments belong to the next key
    return "\n".join(out).encode() + b"\n"


def fingerprint(root):
    digest = hashlib.sha256()
    for rel in FILES:
        data = read_bytes(root, rel)
        digest.update(("[file %s %d]\n" % (rel, len(data))).encode())
        digest.update(data)
    lines = read_bytes(root, CI).decode("utf-8", "replace").replace("\r\n", "\n").split("\n")
    keys = [top_key(ln) for ln in lines]
    for key in BLOCKS:
        if keys.count(key) > 1:
            raise Refuse("the key %s appears %d times in %s; a duplicate can hide a change" % (key, keys.count(key), CI))
        data = block(lines, key)
        digest.update(("[block %s %d]\n" % (key, len(data))).encode())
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
        req = urllib.request.Request(full, headers={"PRIVATE-TOKEN": tok})
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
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
