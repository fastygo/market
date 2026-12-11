#!/usr/bin/env python3
"""Checks around the import (standard library only).

  check.py snapshot <base> <expect.json> <outdir>   sign in as every account, save the cabinet pages
  check.py compare  <dirA> <dirB>                    the same pages on PocketBase and Laravel Go must match
  check.py lgo      <base> <expect.json> <pb_data> <fake webhook secret>
                                                     old passwords, old sessions, old /dl links, webhook
                                                     replay, a new purchase on the imported data
"""
import difflib
import hashlib
import hmac
import json
import os
import re
import sqlite3
import sys
import time

from mkt import Site

EXTRA = ("buyer2@example.com", "buyer3@example.com", "ops2@example.com")


def pages_for(email, expect):
    own = [o for o in expect["orders"] if o["buyer"] == email]
    p = {
        "buyer": ["/account", "/account/orders", "/account/purchases", "/account/profile", "/account/saved"]
        + ["/account/orders/" + o["number"] for o in own],
        "seller": ["/seller", "/seller/items", "/seller/finance", "/seller/reviews", "/seller/team", "/seller/store", "/seller/media"],
        "partner": ["/partner", "/partner/payouts"],
        "editor": ["/editor", "/editor/products", "/editor/articles", "/editor/reviews", "/editor/applications", "/editor/payouts",
                   "/editor/releases", "/editor/freezes", "/editor/pages", "/editor/collections"],
        "author": ["/studio/articles"],
    }
    by = {
        "buyer@example.com": ["buyer"], "buyer2@example.com": ["buyer"], "buyer3@example.com": ["buyer"],
        "vendor@example.com": ["buyer", "seller"], "ops2@example.com": ["seller"], "partner@example.com": ["buyer", "partner"],
        "editor@example.com": ["buyer", "editor"], "author@example.com": ["buyer", "author"],
    }
    out = []
    for kind in by.get(email, []):
        out += p[kind]
    return out


# robots.txt left the comparison on purpose: since the Laravel Go market it closes /admin, /api/,
# /mcp and more, and drops the PocketBase /_/ line (scripts/smoke.sh checks it).
PUBLIC = ["/", "/catalog", "/blog", "/collections", "/products/demo-landing-kit", "/products/aurora-theme", "/products/nordic-theme",
          "/products/seo-toolkit"]


def norm(html):
    html = re.sub(r'(name="csrf" value=")[^"]*', r"\1X", html)
    html = re.sub(r'(<meta name="csrf" content=")[^"]*', r"\1X", html)
    html = re.sub(r'\s+nonce="[^"]*"', "", html)
    html = re.sub(r"\?v=[0-9a-f]+", "?v=H", html)
    # PocketBase served files at /api/files/<collection>/<record>/<file>; Laravel Go at /media/<record>-<file>
    html = re.sub(r'/api/files/[^/"\s]+/([^/"\s]+)/([^"\s]+)', lambda m: "/media/" + re.sub(r"[^A-Za-z0-9.\-]", "-", m.group(1) + "-" + m.group(2)), html)
    html = re.sub(r"\s+", " ", html)
    return re.sub(r">\s+<", ">\n<", html).strip()


def text(html):
    html = re.sub(r"<(script|style)[^>]*>.*?</\1>", " ", html, flags=re.S)
    return re.sub(r"\s+", " ", re.sub(r"<[^>]+>", " ", html)).strip()


def users_of(expect):
    return dict(expect["users"])


def snapshot(base, expect_path, outdir):
    expect = json.load(open(expect_path))
    os.makedirs(outdir, exist_ok=True)
    cookies = {}
    n = 0
    sites = [("public", Site(base), PUBLIC)]
    for email, pw in users_of(expect).items():
        s = Site(base)
        if not s.login(email, pw):
            raise SystemExit("snapshot: sign-in failed for " + email)
        cookies[email] = s.session_cookie()
        sites.append((email, s, pages_for(email, expect)))
    for who, s, pages in sites:
        d = os.path.join(outdir, who)
        os.makedirs(d, exist_ok=True)
        for pth in pages:
            r = s.get(pth)
            name = pth.strip("/").replace("/", "_") or "index"
            open(os.path.join(d, name + ".html"), "w").write("status %d\n%s\n" % (r.status, norm(r.text)))
            open(os.path.join(d, name + ".txt"), "w").write("status %d\n%s\n" % (r.status, text(r.text)))
            n += 1
    json.dump(cookies, open(os.path.join(outdir, "cookies.json"), "w"))
    print("snapshot: %d pages of %d accounts + public" % (n, len(sites) - 1))


def compare(a, b):
    bad = 0
    total = 0
    for root, _, files in os.walk(a):
        for f in sorted(files):
            if not f.endswith(".html"):
                continue
            pa = os.path.join(root, f)
            pb = os.path.join(b, os.path.relpath(pa, a))
            total += 1
            if not os.path.exists(pb):
                print("MISSING", pb)
                bad += 1
                continue
            x, y = open(pa).read(), open(pb).read()
            if x != y:
                bad += 1
                print("DIFF", os.path.relpath(pa, a))
                for line in list(difflib.unified_diff(x.splitlines(), y.splitlines(), "pocketbase", "laravel-go", lineterm="", n=0))[:12]:
                    print("   ", line[:240])
    # the status line of every page must be 200 (or the same non-200 on both sides)
    print("compare: %d pages, %d differ" % (total, bad))
    return bad == 0


def figures(d, who, page):
    t = open(os.path.join(d, who, page + ".txt")).read()
    return t.split("\n", 1)[1].strip()


def finance(d):
    """The balance, split and payout lines of the finance cabinets of a snapshot, one line per account."""
    out = []
    for who, page, end in (("vendor@example.com", "seller_finance", "Sales Order Item"),
                           ("ops2@example.com", "seller_finance", "Sales Order Item"),
                           ("partner@example.com", "partner_payouts", "Referred orders Order Date")):
        t = figures(d, who, page)
        a = t.find("Sales, balance and payout requests")
        b = t.find(end)
        body = t[a + len("Sales, balance and payout requests"):b if b > a else None]
        body = re.sub(r"Request a payout.*?Send request", "", body)
        out.append("%-22s %s" % (who.split("@")[0] + ":", " ".join(body.split())))
    return "\n".join(out)


def lgo(base, expect_path, pbdir, secret):
    expect = json.load(open(expect_path))
    fails = []

    def check(ok, what):
        print(("ok   " if ok else "FAIL ") + what)
        if not ok:
            fails.append(what)

    # 1. every account signs in with its old password; a wrong one does not
    for email, pw in users_of(expect).items():
        s = Site(base)
        check(s.login(email, pw), "sign-in with the old password: " + email)
    s = Site(base)
    check(not s.login("buyer@example.com", "not-the-password-1"), "wrong password is refused")
    # 2. sessions made by PocketBase keep working when the session secret is carried over
    # (a PocketBase session is a PocketBase JWT: it ends at the cut-over and the buyer signs in again)
    cj = json.load(open(os.path.join(os.path.dirname(expect_path), "snap-pb", "cookies.json")))
    r = Site(base).req("GET", "/account/orders", headers={"Cookie": "market_session=" + cj["buyer@example.com"]})
    check(r.status == 303 and "/account" in r.location, "a PocketBase session cookie sends the buyer to sign in again (documented): %d %s" % (r.status, r.location))
    # the old /api/files/... image URLs (pages, mail, search indexes) redirect to /media/
    old = expect["pb_image_urls"]
    for u in dict.fromkeys(old):
        r = Site(base).get(u)
        img = Site(base).get(r.location) if r.status == 301 else r
        check(r.status == 301 and r.location.startswith("/media/") and img.status == 200 and img.body[:4] == b"\x89PNG",
              "old image URL %s -> %s (%d)" % (u.rsplit("/", 1)[1], r.location, img.status))
    check(bool(old), "the product page of PocketBase had image URLs to redirect")
    # 2b. the PocketBase superuser signs in to the panel with the old password (bcrypt hash carried over)
    adm = Site(base)
    page = adm.get("/admin/login").text
    tok = re.search(r'name="_token" value="([^"]*)"', page)
    r = adm.req("POST", "/admin/login", data={"_token": tok.group(1) if tok else "", "email": "ops@example.com", "password": "operator-pass-12"})
    check(r.status in (302, 303) and adm.get("/admin").status == 200, "the PocketBase superuser signs in to /admin with the old password: %d" % r.status)
    # 3. old /dl links (signed before the import, still inside their 10 minutes) and fresh ones
    for d in expect["dl"]:
        site = Site(base)
        r = site.get("/dl/" + d["token"])
        ok = r.status == d["status"] == 302
        body = site.get(r.location).body if r.status == 302 else b""
        check(ok and hashlib.sha256(body).hexdigest() == d["sha256"], "old /dl link of %s (%s) serves the same file (%d bytes)" % (d["order"], d["slug"], len(body)))
    for o in expect["orders"]:
        if not o["buyer"] or o["buyer"] not in EXTRA + ("buyer@example.com",):
            continue
        pw = expect["users"][o["buyer"]]
        site = Site(base)
        site.login(o["buyer"], pw)
        r = site.get("/products/%s/download" % o["slug"])
        want = 403 if o["tag"] in ("refund-full", "chargeback") else (302 if o["tag"] != "awaiting" else 403)
        ok = r.status == want
        if r.status == 302 and "/dl/" in r.location:
            r2 = site.get(r.location)
            ok = ok and r2.status == 302 and site.get(r2.location).status == 200
        check(ok, "fresh download of %s order %s (%s): %d, want %d" % (o["slug"], o["number"], o["tag"], r.status, want))
    # 4. a webhook replay of every imported event is accepted as a duplicate
    src = sqlite3.connect("file:%s/data.db?mode=ro" % pbdir, uri=True)
    n = 0
    for provider, payload in src.execute("SELECT provider, payload FROM payment_events WHERE provider = 'fake'"):
        body = payload.encode() if isinstance(payload, str) else payload
        sig = hmac.new(secret.encode(), body, hashlib.sha256).hexdigest()
        r = Site(base).req("POST", "/hooks/pay/fake", raw=body, headers={"X-Fake-Signature": sig, "Content-Type": "application/json"})
        n += 1
        if not (r.status == 200 and r.json().get("duplicate") is True):
            check(False, "webhook replay not a duplicate: %d %s" % (r.status, r.text[:100]))
    check(n > 0, "%d imported webhook events replayed as duplicates" % n)
    # 5. the imported database takes a new purchase; the order number continues the sequence
    last = max(o["number"] for o in expect["orders"])
    site = Site(base)
    site.login("buyer@example.com", expect["users"]["buyer@example.com"])
    r = site.post("/checkout/form", {"product": "aurora-theme", "license": "regular", "terms": "1"})
    m = re.search(r"/fakepay/([^/?#]+)", r.location)
    check(r.status == 303 and bool(m), "checkout on the imported data: %d %s" % (r.status, r.location))
    if m:
        r = site.req("POST", "/fakepay/%s/succeed" % m.group(1))
        check(r.status == 200, "provider confirms the new payment: %d" % r.status)
        end = time.time() + 40
        num = ""
        while time.time() < end and not num:
            h = site.get("/account/orders").text
            nums = sorted(set(re.findall(r"M-\d{4}-\d{6}", h)))
            if nums and nums[-1] > last:
                num = nums[-1]
            else:
                time.sleep(0.4)
        check(bool(num), "the new order number %s follows the imported %s" % (num or "(none)", last))
        if num:
            end, st = time.time() + 40, 0
            while time.time() < end:  # the entitlement is granted by the worker after the payment is applied
                st = site.get("/products/aurora-theme/download").status
                if st == 302:
                    break
                time.sleep(0.4)
            check(st == 302, "the new purchase downloads: %d" % st)
    print("lgo checks: %d failed" % len(fails))
    return not fails


if __name__ == "__main__":
    cmd = sys.argv[1]
    if cmd == "snapshot":
        snapshot(*sys.argv[2:5])
    elif cmd == "compare":
        sys.exit(0 if compare(*sys.argv[2:4]) else 1)
    elif cmd == "lgo":
        sys.exit(0 if lgo(*sys.argv[2:6]) else 1)
    elif cmd == "finance":
        print(finance(sys.argv[2]))
    elif cmd == "figures":
        print(figures(*sys.argv[2:5]))
    else:
        raise SystemExit(__doc__)
