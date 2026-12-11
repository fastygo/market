#!/usr/bin/env python3
"""Plays a month of a small market on the PocketBase binary (cmd/market, fake gateway).

Usage: drive.py <base url> <pb_data dir> <expect.json>

The PocketBase side is prepared by scripts/rehearse-import.sh (demo seed, extra accounts, items on
sale). Everything here goes through the HTTP routes of the running binary, like a browser or the
provider would; the DB is only read (read-only) to learn the ids the pages do not show.
Writes <expect.json>: what was done, for the checks that follow the import.
"""
import hashlib
import json
import re
import sqlite3
import sys
import time
import urllib.parse

from mkt import Site, form_values, multipart, png

BASE, PB, OUT = sys.argv[1], sys.argv[2], sys.argv[3]
PW = "demo-password-1"
XPW = "rehearsal-password-2"
EXTRA = ("buyer2@example.com", "buyer3@example.com", "ops2@example.com")
OPPW = "operator-pass-12"


def db():
    c = sqlite3.connect("file:%s/data.db?mode=ro" % PB, uri=True, timeout=10)
    c.row_factory = sqlite3.Row
    return c


def q1(sql, *a):
    with db() as c:
        r = c.execute(sql, a).fetchone()
        return None if r is None else tuple(r)


def login(email, pw=None):
    pw = pw or (XPW if email in EXTRA else PW)
    s = Site(BASE)
    assert s.login(email, pw), "login failed: " + email
    return s


def wait(fn, what, secs=40):
    end = time.time() + secs
    while time.time() < end:
        v = fn()
        if v:
            return v
        time.sleep(0.3)
    raise SystemExit("timeout: " + what)


expect = {"orders": [], "users": {}, "dl": [], "payouts": [], "notes": []}
for u in ("buyer@example.com", "buyer2@example.com", "buyer3@example.com", "vendor@example.com", "partner@example.com",
          "editor@example.com", "author@example.com", "ops2@example.com"):
    expect["users"][u] = XPW if u in EXTRA else PW


def buy(s, slug, license="regular", pay=True, ref=None, tag=""):
    if ref:
        s.get("/?ref=" + ref)
    r = s.post("/checkout/form", {"product": slug, "license": license, "terms": "1", "email": getattr(s, "email", "")})
    assert r.status == 303, (slug, r.status, r.text[:200])
    m = re.search(r"/fakepay/([^/?#]+)", r.location)
    if not m:  # a free item: paid at once, no provider payment
        oid = r.location.rsplit("/", 1)[1]
        o = wait(lambda: q1("SELECT id, number FROM orders WHERE id = ?", oid), "free order row")
        rec = {"id": o[0], "number": o[1], "ppid": "", "slug": slug, "license": license, "buyer": getattr(s, "email", ""), "tag": tag}
        wait(lambda: q1("SELECT 1 FROM orders WHERE id = ? AND status IN ('paid', 'fulfilled')", o[0]), "paid " + o[1])
        expect["orders"].append(rec)
        return rec
    ppid = m.group(1)
    o = wait(lambda: q1("SELECT o.id, o.number FROM orders o JOIN payments p ON p.\"order\" = o.id WHERE p.provider_payment_id = ?", ppid), "order row")
    rec = {"id": o[0], "number": o[1], "ppid": ppid, "slug": slug, "license": license, "buyer": getattr(s, "email", ""), "tag": tag}
    if pay:
        r = s.req("POST", "/fakepay/%s/succeed" % ppid)
        assert r.status == 200, r.text
        wait(lambda: q1("SELECT 1 FROM orders WHERE id = ? AND status IN ('paid', 'fulfilled')", o[0]), "paid " + o[1])
    expect["orders"].append(rec)
    return rec


def as_user(email):
    s = login(email)
    s.email = email
    return s


buyer, buyer2, buyer3 = as_user("buyer@example.com"), as_user("buyer2@example.com"), as_user("buyer3@example.com")
vendor, partner, editor, ops2 = (as_user("vendor@example.com"), as_user("partner@example.com"),
                                 as_user("editor@example.com"), as_user("ops2@example.com"))
code = q1("SELECT code FROM partners LIMIT 1")[0]
expect["partner_code"] = code

# the vendor of the commission store sets a cover and a gallery image on the live item
item = q1("SELECT id FROM products WHERE slug = 'demo-landing-kit'")[0]
for kind in ("cover", "gallery"):
    body, ct = multipart({"csrf": vendor.csrf()}, {"file": ("%s.png" % kind, png(), "image/png")})
    r = vendor.req("POST", "/seller/items/%s/%s" % (item, kind), raw=body, headers={"Content-Type": ct})
    assert r.status == 303, (kind, r.status, r.text[:300])

# editor publishes the second demo item and puts it on sale
dash = q1("SELECT id FROM products WHERE slug = 'demo-admin-dashboard'")[0]
r = editor.post("/editor/products", {"id": dash, "status": "published"})
assert r.status == 303, r.status
r = editor.post("/editor/freezes", {"product": dash, "mode": "on_sale"})
assert r.status == 303, r.status

# paid orders across both sellers (godudy principal model, demo-studio commission 50%)
A = buy(buyer, "demo-landing-kit", tag="plain")
B = buy(buyer2, "demo-landing-kit", "extended", ref=code, tag="partner")
C = buy(buyer2, "aurora-theme", tag="operator-store")
D = buy(buyer3, "seo-toolkit", ref=code, tag="refund-full")
E = buy(buyer, "agency-site", tag="chargeback")
FREE = buy(buyer2, "forms-lite", tag="free")
F = buy(buyer2, "demo-admin-dashboard", "extended", ref=code, tag="second-demo-item")
G = buy(buyer3, "demo-landing-kit", pay=False, tag="awaiting")  # never paid

# guest checkout: a new e-mail, no account yet
guest = Site(BASE)
guest.email = "guest@example.com"
H = buy(guest, "aurora-theme", tag="guest")

# a review after the purchase, approved by the editor
page = buyer.get("/products/demo-landing-kit").text
rf = form_values(page, "/reviews")
rf.update({"rating": "5", "body": "Worked on the first try, clean code."})
r = buyer.post("/products/demo-landing-kit/reviews", rf)
assert r.status in (200, 303), r.status
rid = q1("SELECT id FROM reviews ORDER BY created DESC LIMIT 1")
if rid:
    editor.post("/editor/reviews", {"id": rid[0], "status": "published"})

# a price freeze: asked and confirmed while the item is not on sale, bought later at the frozen price
r = buyer3.post("/freeze", {"product": "nordic-theme", "email": "buyer3@example.com", "website": ""})
assert r.status == 200, r.status
mail_dir = PB + "/mail"
import os
tok = None
for _ in range(60):
    for fn in sorted(os.listdir(mail_dir)) if os.path.isdir(mail_dir) else []:
        t = open(os.path.join(mail_dir, fn), errors="replace").read()
        m = re.search(r"/freeze/confirm\?t=([A-Za-z0-9_\-%.=]+)", t)
        if m and "buyer3@example.com" in t:
            tok = urllib.parse.unquote(m.group(1))
    if tok:
        break
    time.sleep(0.3)
assert tok, "freeze mail not found"
r = buyer3.post("/freeze/confirm", {"t": tok})
assert r.status in (200, 303), r.status
frozen = q1("SELECT id, status FROM price_freezes ORDER BY created DESC LIMIT 1")
assert frozen[1] == "active", frozen
nord = q1("SELECT id FROM products WHERE slug = 'nordic-theme'")[0]
before = q1("SELECT price_minor FROM offers WHERE product = ? AND license_type = 'regular'", nord)[0]
# the store raises the price after the freeze; the editor opens sales (the freeze mail is queued)
f = form_values(ops2.get("/seller/items/%s" % nord).text, "/seller/items/%s" % nord)
f["price"] = "%d.00" % ((before // 100) + 700)
r = ops2.post("/seller/items/%s" % nord, f)
assert r.status == 303, (r.status, r.text[:200])
after = q1("SELECT price_minor FROM offers WHERE product = ? AND license_type = 'regular'", nord)[0]
assert after != before, "price did not change: %s" % (after,)
r = editor.post("/editor/freezes", {"product": nord, "mode": "on_sale"})
assert r.status == 303, r.status
I = buy(buyer3, "nordic-theme", tag="frozen-price")
paid = q1("SELECT total_minor FROM orders WHERE id = ?", I["id"])[0]
assert paid == before, "frozen price not applied: paid %s, frozen %s, now %s" % (paid, before, after)
expect["freeze"] = {"id": frozen[0], "frozen_minor": before, "list_after_minor": after}

# operator refund (full, the only kind the app issues) of D; chargeback lost on E
op = Site(BASE)
r = op.req("POST", "/api/collections/_superusers/auth-with-password", raw=json.dumps({"identity": "ops@example.com", "password": OPPW}).encode(),
           headers={"Content-Type": "application/json"})
tokn = r.json()["token"]
r = op.req("POST", "/admin/orders/%s/refund" % D["id"], raw=json.dumps({"reason": "operator", "note": "rehearsal full refund"}).encode(),
           headers={"Content-Type": "application/json", "Authorization": "Bearer " + tokn})
assert r.status == 200, (r.status, r.text)
for ev in ("dispute", "lose"):
    r = op.req("POST", "/fakepay/%s/%s" % (E["ppid"], ev))
    assert r.status == 200, (ev, r.status, r.text)
wait(lambda: q1("SELECT 1 FROM orders WHERE id = ? AND status = 'refunded'", E["id"]), "chargeback refund")
wait(lambda: q1("SELECT 1 FROM refunds WHERE status = 'succeeded' AND \"order\" = ?", D["id"]), "refund D")

# webhook replays: the same provider event twice (before and after later events)
for rec in (A, B, D):
    r = op.req("POST", "/fakepay/%s/succeed" % rec["ppid"])
    assert r.status == 200, (rec["number"], r.status)
time.sleep(1.5)

# payouts: a store payout paid, another left requested; a partner payout approved then paid, one rejected
vendor.post("/seller/finance", {"amount": "10.00", "note": "first"})
vendor.post("/seller/finance", {"amount": "5.50", "note": "second"})
partner.post("/partner", {"payout_method": "bank transfer, account 40817810000000000001"})
partner.post("/partner/payouts", {"amount": "20.00", "note": "partner first"})
partner.post("/partner/payouts", {"amount": "7.00", "note": "partner second"})
rows = [tuple(r) for r in db().execute("SELECT id, party_type, amount_minor, note FROM payouts ORDER BY created")]
by = {r[3]: r for r in rows}
editor.post("/editor/payouts", {"id": by["first"][0], "status": "paid", "note": "paid by bank"})
editor.post("/editor/payouts", {"id": by["partner first"][0], "status": "approved", "note": "ok"})
editor.post("/editor/payouts", {"id": by["partner first"][0], "status": "paid", "note": "paid by bank"})
editor.post("/editor/payouts", {"id": by["partner second"][0], "status": "rejected", "note": "below minimum"})
expect["payouts"] = [list(r) for r in rows]

# download links: the order page of A and the item download of B (signed /dl tokens, before the import)
for rec, s in ((A, buyer), (B, buyer2), (C, buyer2), (I, buyer3)):
    r = s.get("/account/orders/%s" % rec["number"])
    toks = re.findall(r'/dl/([A-Za-z0-9_\-.~%]+)', r.text)
    r2 = s.get("/products/%s/download" % rec["slug"])
    if r2.status == 302 and "/dl/" in r2.location:
        toks.append(r2.location.split("/dl/")[1])
    for t in dict.fromkeys(toks):
        site = Site(BASE)
        d = site.get("/dl/" + t)
        body = site.get(d.location).body if d.status == 302 else b""
        expect["dl"].append({"order": rec["number"], "slug": rec["slug"], "buyer": rec["buyer"], "token": t, "status": d.status,
                             "sha256": hashlib.sha256(body).hexdigest() if body else "", "size": len(body)})
assert any(d["status"] == 302 for d in expect["dl"]), expect["dl"]
# a refunded order must not download
r = buyer3.get("/products/seo-toolkit/download")
expect["notes"].append("refunded download on PocketBase: %s" % r.status)
expect["refunded_download_status"] = r.status

# image URLs of the PocketBase pages (/api/files/...), for the redirect check after the import
expect["pb_image_urls"] = sorted(set(re.findall(r'/api/files/[^/"\s]+/[^/"\s]+/[^"\s]+', buyer.get("/products/demo-landing-kit").text)))
assert expect["pb_image_urls"], "no /api/files image on the product page"

# let the workers settle (receipts, purchase mail, ledger)
wait(lambda: q1("SELECT 1 WHERE NOT EXISTS (SELECT 1 FROM outbox WHERE status IN ('pending', 'processing'))"), "outbox drained", 90)
wait(lambda: q1("SELECT 1 WHERE NOT EXISTS (SELECT 1 FROM payment_events WHERE processed_at IS NULL OR processed_at = '')") or True, "x", 1)
json.dump(expect, open(OUT, "w"), indent=1)
print("drove %d orders" % len(expect["orders"]))
