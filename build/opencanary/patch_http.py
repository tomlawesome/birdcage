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

  7. A request for a path the skin does not have (the 403/404 pages) is logged
     as one http visit; OpenCanary logs none.
  6. A skin with 413.html and body-limit.txt refuses a request body past that
     many bytes (nas: OMV 8's 25M; server: Apache's 1 GiB) with that page
     (HTTP 413, one http visit alert), while the body arrives (Content-Length
     or chunked), and keeps no more than 64 KiB of any body: nothing large is
     written to the read-only canary's 8 MiB tmpfs.

Shrike (#178), the OpenCanary fork, takes both over; this file goes then.

  patch_http.py <path to opencanary/modules/http.py>
"""
import sys

EDITS = [
    (
        """    def render(self, request):
        request.setHeader(b"Server", self.factory.banner)
        request.setResponseCode(int(self.error_code))
        return Resource.render(self, request)
""",
        """    def render(self, request):
        request.setHeader(b"Server", self.factory.banner)
        request.setResponseCode(int(self.error_code))
        # A request for a path the skin does not have is a visit too: one
        # http alert, whatever the path and method.
        self.factory.log(
            {
                "SKIN": self.skin,
                "HOSTNAME": request.getRequestHostname(),
                "PATH": request.path,
                "USERAGENT": (request.getHeader(b"user-agent") or "<not supplied>")[:512],
            },
            transport=request.transport,
            logtype=self.factory.logger.LOG_HTTP_GET,
        )
        return Resource.render(self, request)
""",
    ),
    (
        """class CanaryRequest(Request):
""",
        """class BoundedBody(io.BytesIO):
    \"\"\"A request body that keeps only its first KEEP bytes.

    Twisted spools any body over 100 kB to a temp file, and the canary runs
    read-only with an 8 MiB tmpfs: a big POST would fail mid-upload with no
    reply and no alert. Nothing reads more than KEEP bytes (a login is parsed
    from at most 64 KiB), so the rest is counted and dropped, never written.
    \"\"\"

    KEEP = 65537

    def write(self, data):
        room = self.KEEP - self.seek(0, 2)
        if room > 0:
            io.BytesIO.write(self, data[:room])
        return len(data)


class CanaryRequest(Request):
    # The modelled server's limit (nginx client_max_body_size, Apache
    # LimitRequestBody), enforced while the body arrives (refuse_big_body).
    # Per skin, from body-limit.txt.

    def _limited(self):
        service = getattr(self.channel.site, "canary_service", None)
        return service is not None and service.body_refusal is not None

    def gotLength(self, length):
        self.content = BoundedBody()
        self._body_seen = 0
        self._body_refused = False
        if self._limited() and length is not None and length > self.channel.site.canary_service.body_limit:
            from twisted.internet import reactor

            reactor.callLater(0, self.refuse_big_body)

    def handleContentChunk(self, data):
        self._body_seen += len(data)
        if self._body_refused:
            return
        if self._limited() and self._body_seen > self.channel.site.canary_service.body_limit:
            self.refuse_big_body()
            return
        self.content.write(data)

    def refuse_big_body(self):
        \"\"\"Answer as the modelled server does (413), log one http alert, stop
        taking the body. What is still coming is read and dropped for a few
        seconds, as nginx's lingering close does, so the client sees the reply
        and not a reset.\"\"\"
        if self._body_refused:
            return
        self._body_refused = True
        channel = self.channel
        if channel.transport is None:
            return
        service = channel.site.canary_service
        path = getattr(channel, "_path", b"/").split(b"?", 1)[0]
        useragent = (self.getHeader(b"user-agent") or "<not supplied>")[:512]
        service.log(
            {
                "SKIN": service.skin,
                "HOSTNAME": self.getRequestHostname(),
                "PATH": path,
                "USERAGENT": useragent,
            },
            transport=channel.transport,
            logtype=service.logger.LOG_HTTP_GET,
        )
        host = self.getRequestHostname().decode("utf-8", "replace")
        host = (host.replace("&", "&amp;").replace("<", "&lt;")
                .replace(">", "&gt;").replace('"', "&quot;"))
        shown = path.replace(b"<", b"&lt;").replace(b">", b"&gt;").decode("utf-8", "replace")
        body = (
            service.body_refusal.replace("[[URL]]", shown)
            .replace("[[BANNER]]", service.banner.decode("utf-8"))
            .replace("[[HOST]]", host)
        ).encode("utf-8")
        from twisted.internet import reactor
        from twisted.web.http import datetimeToString

        head = (
            b"HTTP/1.1 413 Request Entity Too Large\\r\\n"
            b"Server: " + service.banner + b"\\r\\n"
            b"Date: " + datetimeToString() + b"\\r\\n"
            b"Content-Type: " + service.body_refusal_type + b"\\r\\n"
            b"Content-Length: " + str(len(body)).encode("ascii") + b"\\r\\n"
            b"Connection: close\\r\\n\\r\\n"
        )
        channel.transport.write(head + body)
        # Never process this request; read and drop the rest of the body.
        channel.dataReceived = channel.rawDataReceived = lambda data: None
        channel.allContentReceived = lambda: None
        reactor.callLater(10, channel.transport.loseConnection)

""",
    ),
    (
        """        self.listen_addr = config.getVal("device.listen_addr", default="")
""",
        """        self.listen_addr = config.getVal("device.listen_addr", default="")
        # A skin with 413.html and body-limit.txt refuses a body past that
        # many bytes with that page, as the modelled server does.
        self.body_refusal = None
        self.body_limit = 0
        limit_file = os.path.join(self.skindir, "body-limit.txt")
        if os.path.isfile(limit_file):
            with open(limit_file, encoding="utf-8") as f:
                self.body_limit = int(f.read().strip())
        refusal = os.path.join(self.skindir, "413.html")
        if self.body_limit > 0 and os.path.isfile(refusal):
            with open(refusal, encoding="utf-8", newline="") as f:
                self.body_refusal = f.read()
        self.body_refusal_type = (
            b"text/html; charset=iso-8859-1" if b"Apache" in self.banner else b"text/html"
        )
""",
    ),
    (
        """        site = CanaryHttpServiceSite(wrapped)
""",
        """        site = CanaryHttpServiceSite(wrapped)
        site.canary_service = self
""",
    ),
    ("import os\nimport re\n", "import io\nimport json\nimport os\nimport re\n"),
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
