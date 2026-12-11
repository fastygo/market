"""Tiny HTTP client for the market storefront and cabinets (standard library only).

One Site is one browser: its own cookie jar, no automatic redirects (the Location header is part
of what the rehearsal checks), form scraping for the CSRF token and the pre-filled item form.
"""
import http.cookiejar
import json
import re
import urllib.error
import urllib.parse
import urllib.request
from html.parser import HTMLParser


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *a, **k):
        return None


class Resp:
    def __init__(self, status, headers, body):
        self.status, self.headers, self.body = status, headers, body

    @property
    def text(self):
        return self.body.decode("utf-8", "replace")

    @property
    def location(self):
        return self.headers.get("Location", "")

    def json(self):
        return json.loads(self.body)


class Site:
    _n = 0

    def __init__(self, base):
        Site._n += 1
        # every browser is its own client for the per-IP auth limiter (the server trusts loopback proxies)
        self.ip = "10.%d.%d.%d" % ((Site._n >> 16) & 255, (Site._n >> 8) & 255, Site._n & 255)
        self.base = base.rstrip("/")
        self.jar = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar), _NoRedirect)
        self.csrf_token = ""

    def req(self, method, path, data=None, headers=None, raw=None):
        url = path if path.startswith("http") else self.base + path
        body = raw
        h = dict(headers or {})
        h.setdefault("X-Forwarded-For", self.ip)
        if data is not None:
            body = urllib.parse.urlencode(data).encode()
            h.setdefault("Content-Type", "application/x-www-form-urlencoded")
        r = urllib.request.Request(url, data=body, method=method, headers=h)
        try:
            with self.op.open(r, timeout=60) as f:
                return Resp(f.status, f.headers, f.read())
        except urllib.error.HTTPError as e:
            return Resp(e.code, e.headers, e.read())

    def get(self, path, **k):
        return self.req("GET", path, **k)

    def csrf(self):
        """The form token of this browser (any cabinet page carries it)."""
        if not self.csrf_token:
            m = re.search(r'name="csrf" value="([^"]+)"', self.get("/account").text)
            if not m:
                raise RuntimeError("no csrf token on /account")
            self.csrf_token = m.group(1)
        return self.csrf_token

    def post(self, path, data=None, **k):
        d = dict(data or {})
        d.setdefault("csrf", self.csrf())
        return self.req("POST", path, data=d, **k)

    def login(self, email, password):
        r = self.post("/account/login", {"email": email, "password": password})
        return r.status == 303 and "market_session" in "".join(c.name for c in self.jar)

    def session_cookie(self):
        for c in self.jar:
            if c.name.endswith("session"):
                return c.value
        return ""


class _Form(HTMLParser):
    def __init__(self, want):
        super().__init__()
        self.want, self.inform, self.vals, self.found = want, False, {}, False
        self._ta = None
        self._sel = None

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == "form":
            self.inform = self.want in (a.get("action") or "")
            self.found = self.found or self.inform
        elif self.inform and tag == "input" and a.get("name"):
            if a.get("type") in ("checkbox", "radio") and "checked" not in a:
                return
            if a.get("type") == "file":
                return
            self.vals[a["name"]] = a.get("value", "")
        elif self.inform and tag == "textarea" and a.get("name"):
            self._ta = a["name"]
            self.vals[self._ta] = ""
        elif self.inform and tag == "select" and a.get("name"):
            self._sel = a["name"]
            self.vals.setdefault(self._sel, "")
        elif self.inform and tag == "option" and self._sel and "selected" in a:
            self.vals[self._sel] = a.get("value", "")

    def handle_data(self, data):
        if self._ta:
            self.vals[self._ta] += data

    def handle_endtag(self, tag):
        if tag == "form":
            self.inform = False
        elif tag == "textarea":
            self._ta = None
        elif tag == "select":
            self._sel = None


def form_values(html, action):
    """Fields of the first form whose action contains `action`, as a dict ready to post."""
    p = _Form(action)
    p.feed(html)
    if not p.found:
        raise RuntimeError("no form with action %r" % action)
    return p.vals


def multipart(fields, files):
    """(body, content-type) of a multipart form; files = {name: (filename, bytes, mime)}."""
    b = "----rehearse%d" % abs(hash(tuple(fields.items())))
    out = []
    for k, v in fields.items():
        out.append(("--%s\r\nContent-Disposition: form-data; name=\"%s\"\r\n\r\n%s\r\n" % (b, k, v)).encode())
    for k, (fn, data, mime) in files.items():
        out.append(("--%s\r\nContent-Disposition: form-data; name=\"%s\"; filename=\"%s\"\r\nContent-Type: %s\r\n\r\n" % (b, k, fn, mime)).encode() + data + b"\r\n")
    out.append(("--%s--\r\n" % b).encode())
    return b"".join(out), "multipart/form-data; boundary=" + b


def png(w=4, h=4, rgb=(40, 90, 200)):
    import struct
    import zlib

    def chunk(t, d):
        c = struct.pack(">I", len(d)) + t + d
        return c + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)

    raw = b"".join(b"\x00" + bytes(rgb) * w for _ in range(h))
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b"")
