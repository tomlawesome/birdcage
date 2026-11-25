#!/usr/bin/env python3
"""Patch OpenCanary 0.9.10's http module at image build (#141, ADR-0019).

Two changes to Error (the 403/404 pages), each checked to apply exactly once
so a new OpenCanary version fails the build instead of silently skipping it:

  1. Read the skin's error page with newline="", so a CRLF in the file
     (nginx's own 404 uses CRLF) reaches the wire as CRLF. Text mode turns
     CRLF into LF.
  2. Fill [[HOST]] with the request's Host (HTML-escaped; Apache's "Server at
     <ServerName> Port 80" line), beside the [[URL]] and [[BANNER]] tokens it
     already fills.

Shrike (#178), the OpenCanary fork, takes both over; this file goes then.

  patch_http.py <path to opencanary/modules/http.py>
"""
import sys

EDITS = [
    (
        'with open(os.path.join(self.skindir, error_code + ".html")) as f:',
        'with open(os.path.join(self.skindir, error_code + ".html"), newline="") as f:',
    ),
    (
        '''        return self.error_contents.replace("[[URL]]", path.decode("utf-8")).replace(
            "[[BANNER]]", self.factory.banner.decode("utf-8")
        )''',
        '''        host = request.getRequestHostname().decode("utf-8", "replace")
        host = (host.replace("&", "&amp;").replace("<", "&lt;")
                .replace(">", "&gt;").replace('"', "&quot;"))
        return (
            self.error_contents.replace("[[URL]]", path.decode("utf-8"))
            .replace("[[BANNER]]", self.factory.banner.decode("utf-8"))
            .replace("[[HOST]]", host)
        )''',
    ),
]

path = sys.argv[1]
src = open(path, encoding="utf-8").read()
for old, new in EDITS:
    if src.count(old) != 1:
        sys.exit(f"patch_http.py: expected one match in {path} for:\n{old}")
    src = src.replace(old, new)
open(path, "w", encoding="utf-8").write(src)
