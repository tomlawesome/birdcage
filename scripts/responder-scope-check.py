#!/usr/bin/env python3
"""Hold the pinned fixture scope to the owner's approval (#187, owner 97a).

  responder-scope-check.py fingerprint --root DIR
  responder-scope-check.py check --root DIR --owner-id ID --notes-file F.json
  responder-scope-check.py check --root DIR --owner-id ID --api-url URL

The fingerprint is a sha256 over the pinned scope: the pin file
scripts/testdata/responder-pin.txt, the e2e:poisoner job block of
.gitlab-ci.yml (which holds the image digest), and the network lines of
scripts/e2e/poisoner-stack.sh. Comments and blank lines are left out, so only
a change of substance moves it.

`check` passes only when a note on the issue written by the user whose
numeric id is --owner-id carries that fingerprint. The author is matched by
id, never by name. Live mode reads the token from the file named by
$RESPONDER_SCOPE_TOKEN. Everything else, including every error, fails closed.
Standard library only; run with python3 -I.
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

PIN = "scripts/testdata/responder-pin.txt"
CI = ".gitlab-ci.yml"
STACK = "scripts/e2e/poisoner-stack.sh"
JOB = "e2e:poisoner:"
NET_LINE = re.compile(r"network|--internal|\bNET=", re.I)


class Refuse(Exception):
    pass


def read_lines(root, rel):
    try:
        with open(os.path.join(root, rel), encoding="utf-8", errors="replace") as fh:
            text = fh.read()
    except OSError as e:
        raise Refuse("cannot read %s: %s" % (rel, e.strerror))
    return [ln.rstrip() for ln in text.replace("\r\n", "\n").split("\n")]


def substantive(lines):
    return [ln for ln in lines if ln.strip() and not ln.lstrip().startswith("#")]


def job_block(lines):
    out, inside = [], False
    for ln in lines:
        if ln == JOB:
            inside = True
        elif inside and ln and not ln[0].isspace():
            break
        if inside:
            out.append(ln)
    if not out:
        raise Refuse("no %s job in %s" % (JOB.rstrip(":"), CI))
    return out


def fingerprint(root):
    digest = hashlib.sha256()
    sections = [
        ("pin", substantive(read_lines(root, PIN))),
        ("job", substantive(job_block(read_lines(root, CI)))),
        ("network", [ln for ln in substantive(read_lines(root, STACK)) if NET_LINE.search(ln)]),
    ]
    for name, lines in sections:
        if not lines:
            raise Refuse("nothing to fingerprint in the %s section" % name)
        digest.update(("[%s]\n" % name).encode())
        digest.update(("\n".join(lines) + "\n").encode())
    return digest.hexdigest()


def fetch_notes(url):
    token_path = os.environ.get("RESPONDER_SCOPE_TOKEN", "")
    if not token_path:
        raise Refuse("RESPONDER_SCOPE_TOKEN names no token file; failing closed")
    try:
        with open(token_path, encoding="utf-8") as fh:
            token = fh.read().strip()
    except OSError as e:
        raise Refuse("cannot read the token file: %s" % e.strerror)
    if not token:
        raise Refuse("the token file is empty; failing closed")
    parts = urllib.parse.urlsplit(url)
    if parts.scheme not in ("http", "https"):
        raise Refuse("--api-url must be http or https")
    notes, page = [], 1
    while page:
        query = urllib.parse.parse_qsl(parts.query) + [("per_page", "100"), ("page", str(page))]
        full = urllib.parse.urlunsplit(parts._replace(query=urllib.parse.urlencode(query)))
        req = urllib.request.Request(full, headers={"PRIVATE-TOKEN": token})
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
                body = json.loads(resp.read().decode("utf-8"))
                nxt = resp.headers.get("X-Next-Page", "")
        except (urllib.error.URLError, OSError, ValueError) as e:
            raise Refuse("could not read the issue notes: %s" % type(e).__name__)
        if not isinstance(body, list):
            raise Refuse("the notes reply is not a list")
        notes.extend(body)
        page = int(nxt) if nxt.isdigit() and len(notes) < 5000 else 0
    return notes


def load_notes_file(path):
    try:
        with open(path, encoding="utf-8") as fh:
            body = json.load(fh)
    except (OSError, ValueError) as e:
        raise Refuse("cannot read the notes file: %s" % type(e).__name__)
    if not isinstance(body, list):
        raise Refuse("the notes file is not a list")
    return body


def approved(notes, owner_id, fp):
    pat = re.compile(r"(?<![0-9a-fA-F])%s(?![0-9a-fA-F])" % re.escape(fp), re.I)
    for n in notes:
        if not isinstance(n, dict):
            continue
        author = n.get("author")
        uid = author.get("id") if isinstance(author, dict) else None
        body = n.get("body")
        if type(uid) is int and uid == owner_id and isinstance(body, str) and pat.search(body):
            return True
    return False


def main(argv):
    ap = argparse.ArgumentParser(prog="responder-scope-check.py")
    sub = ap.add_subparsers(dest="cmd", required=True)
    f = sub.add_parser("fingerprint")
    f.add_argument("--root", required=True)
    c = sub.add_parser("check")
    c.add_argument("--root", required=True)
    c.add_argument("--owner-id", required=True, type=int)
    src = c.add_mutually_exclusive_group(required=True)
    src.add_argument("--notes-file")
    src.add_argument("--api-url")
    args = ap.parse_args(argv)
    try:
        fp = fingerprint(args.root)
        if args.cmd == "fingerprint":
            print(fp)
            return 0
        notes = load_notes_file(args.notes_file) if args.notes_file else fetch_notes(args.api_url)
        if approved(notes, args.owner_id, fp):
            print("scope fingerprint %s is approved by the owner" % fp)
            return 0
        print("scope fingerprint %s has no note from the owner (user id %d) on the issue.\n"
              "The pinned fixture scope changed: it needs the owner's own note carrying this "
              "fingerprint." % (fp, args.owner_id), file=sys.stderr)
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
