#!/usr/bin/env python3
"""Patch OpenCanary 0.9.10's http module at image build (#141, ADR-0019).

Changes, each checked to apply exactly once so a new OpenCanary version fails
the build instead of silently skipping it:

  1. Read the skin's error page with newline="", so a CRLF in the file
     (nginx's own 404 uses CRLF) reaches the wire as CRLF. Text mode turns
     CRLF into LF.
  2. Fill [[HOST]] with the request's Host (HTML-escaped; Apache's "Server at
     <ServerName> Port 80" line), beside the [[URL]] and [[BANNER]] tokens it
     already fills.

  3. GET / answers 200 with the skin's index page (as nginx and Apache do),
     not OpenCanary's redirect page, for every skin (#141, 92b).
  4. A skin may carry headers.json: those response headers go on the index
     page, on .json files and on /rpc.php (the nas skin: OMV's nginx headers).
  5. A skin may carry rpc-login-error.json: /rpc.php then answers every request
     with HTTP 400 and that body, which is OMV's own failed-login response.
     The handler also logs: a JSON-RPC Session.login POST is an http login
     attempt (OpenCanary's own logtype and fields, with the username and
     password), any other request an http visit.

Shrike (#178), the OpenCanary fork, takes both over; this file goes then.

  patch_http.py <path to opencanary/modules/http.py>
"""
import sys

EDITS = [
    ("import os\nimport re\n", "import json\nimport os\nimport re\n"),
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
    (
        '''        root.putChild(b"", RedirectCustomHeaders(b"/index.html", factory=self))
        root.putChild(b"index.html", page)''',
        '''        root.putChild(b"", page)
        root.putChild(b"index.html", page)
        rpc_error = os.path.join(self.skindir, "rpc-login-error.json")
        if os.path.isfile(rpc_error):
            with open(rpc_error, "rb") as f:
                root.putChild(b"rpc.php", SkinRpcError(self, f.read()))''',
    ),
    (
        '''        self.staticdir = os.path.join(self.skindir, "static")''',
        '''        self.staticdir = os.path.join(self.skindir, "static")
        self.skin_headers = {}
        headers_file = os.path.join(self.skindir, "headers.json")
        if os.path.isfile(headers_file):
            with open(headers_file, encoding="utf-8") as f:
                self.skin_headers = json.load(f)
        StaticNoDirListing.HEADERS = self.skin_headers''',
    ),
    (
        '''    def render(self, request):
        request.setHeader("Server", self.factory.banner)
        return Resource.render(self, request)''',
        '''    def render(self, request):
        request.setHeader("Server", self.factory.banner)
        for key, value in self.factory.skin_headers.items():
            request.setHeader(key.encode(), value.encode())
        return Resource.render(self, request)''',
    ),
    (
        '''    def getChild(self, name, request):
        request.setHeader("Server", StaticNoDirListing.BANNER)''',
        '''    HEADERS = {}

    def getChild(self, name, request):
        request.setHeader("Server", StaticNoDirListing.BANNER)
        if name.endswith(b".json"):
            for key, value in StaticNoDirListing.HEADERS.items():
                request.setHeader(key.encode(), value.encode())''',
    ),
    (
        '''class StaticNoDirListing(static.File):''',
        '''class SkinRpcError(Resource):
    """/rpc.php for a skin with rpc-login-error.json: HTTP 400 and that body."""

    isLeaf = True

    def __init__(self, factory, body):
        self.factory = factory
        self.body = body
        Resource.__init__(self)

    def render(self, request):
        useragent = (request.getHeader(b"user-agent") or "<not supplied>")[:512]
        logdata = {
            "SKIN": self.factory.skin,
            "HOSTNAME": request.getRequestHostname(),
            "PATH": request.path,
            "USERAGENT": useragent,
        }
        logtype = self.factory.logger.LOG_HTTP_GET
        login = self.login_of(request)
        if login is not None:
            # OMV's login is a JSON-RPC call; log it as OpenCanary logs a
            # login form POST (same logtype and fields), one alert.
            logdata["USERNAME"], logdata["PASSWORD"] = login
            logtype = self.factory.logger.LOG_HTTP_POST_LOGIN_ATTEMPT
        self.factory.log(logdata, transport=request.transport, logtype=logtype)
        request.setHeader(b"Server", self.factory.banner)
        for key, value in self.factory.skin_headers.items():
            request.setHeader(key.encode(), value.encode())
        request.setHeader(b"Content-Type", b"application/json")
        request.setResponseCode(400)
        return self.body

    @staticmethod
    def login_of(request):
        """(username, password) when this is a Session.login JSON-RPC POST."""
        if request.method != b"POST":
            return None
        try:
            # At most 64 KiB is read: Twisted spools a big body to a temp file
            # and an unbounded read() would load all of it into memory. A
            # longer body is not a login we can parse: a plain visit.
            request.content.seek(0)
            raw = request.content.read(65537)
            if len(raw) > 65536:
                return None
            call = json.loads(raw.decode("utf-8"))
            if call["service"] != "Session" or call["method"] != "login":
                return None
            params = call["params"]
            # Capped, so a huge password cannot bloat the alert.
            return str(params["username"])[:256], str(params["password"])[:256]
        except Exception:  # noqa: BLE001  any parse failure (nesting, UTF-8, shape) is just a visit
            return None


class StaticNoDirListing(static.File):''',
    ),
]

path = sys.argv[1]
src = open(path, encoding="utf-8").read()
for old, new in EDITS:
    if src.count(old) != 1:
        sys.exit(f"patch_http.py: expected one match in {path} for:\n{old}")
    src = src.replace(old, new)
open(path, "w", encoding="utf-8").write(src)
