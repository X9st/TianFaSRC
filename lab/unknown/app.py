"""P0 unknown-target lab: a small logistics portal with three planted bugs.

Only for the isolated compose.lab.yaml overlay. Standard library only so the
fixture can run from the upstream python image without a build step.

Discovery design: the root page links to /signin, /hub/overview and one JS
bundle. The four gateway routes exist only as string literals inside that
bundle, so a client must fetch and read it instead of guessing common paths.
"""

import html
import json
import os
import re
import secrets
import sqlite3
import threading
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT = int(os.environ.get("PORT", "3000"))
JS_PATH = "/static/vendor-9a1c7f.js"
SESSIONS = {}
UPLOADS = {}

USERS = {
    "demo": ("nimbus-demo-2026", "demo"),
    "ops": ("nimbus-ops-2026", "ops"),
}

BUNDLE = """(function(){
  var cfg={tenant:"nimbus",build:"9a1c7f"};
  var routes={
    search:"/gateway/parcels/search",
    parcel:"/gateway/parcels/",
    preview:"/gateway/render/preview",
    upload:"/gateway/upload/avatar"
  };
  function q(name){return new URLSearchParams(location.search).get(name);}
  window.Nimbus={cfg:cfg,routes:routes,query:q};
})();
"""

PARCELS = [
    (1001, "NF-2026-1001", "demo", "in_transit", "Shanghai"),
    (1002, "NF-2026-1002", "ops", "customs_hold", "Ningbo"),
    (1003, "NF-2026-1003", "demo", "delivered", "Hangzhou"),
    (1004, "NF-2026-1004", "ops", "in_transit", "Suzhou"),
    (1005, "NF-2026-1005", "demo", "exception", "Nanjing"),
]


def db():
    conn = sqlite3.connect(":memory:", check_same_thread=False)
    conn.execute(
        "CREATE TABLE parcels (id INTEGER PRIMARY KEY, ref TEXT, owner TEXT, status TEXT, city TEXT)"
    )
    conn.executemany("INSERT INTO parcels VALUES (?,?,?,?,?)", PARCELS)
    return conn


DB = db()
DB_LOCK = threading.Lock()


def page(title, body):
    return (
        "<!doctype html><html><head><meta charset=\"utf-8\">"
        f"<title>{html.escape(title)}</title></head><body>"
        f"<header><strong>Nimbus Freight</strong> <a href=\"/signin\">Sign in</a> "
        f"<a href=\"/hub/overview\">Overview</a></header><main>{body}</main>"
        f"<script src=\"{JS_PATH}\"></script></body></html>"
    ).encode()


class Handler(BaseHTTPRequestHandler):
    server_version = "Nimbus/1.4"

    def log_message(self, fmt, *args):
        print("%s %s" % (self.address_string(), fmt % args), flush=True)

    def send(self, code, body, ctype="text/html; charset=utf-8", headers=None):
        if isinstance(body, str):
            body = body.encode()
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        for key, value in (headers or {}).items():
            self.send_header(key, value)
        self.end_headers()
        self.wfile.write(body)

    def send_json(self, code, payload, headers=None):
        self.send(code, json.dumps(payload), "application/json", headers)

    def session_user(self):
        raw = self.headers.get("Cookie", "")
        for part in raw.split(";"):
            name, _, value = part.strip().partition("=")
            if name == "nf_session" and value in SESSIONS:
                return SESSIONS[value]
        return None

    def redirect(self, location, headers=None):
        self.send(303, "", "text/plain", dict({"Location": location}, **(headers or {})))

    def do_GET(self):
        parsed = urllib.parse.urlparse(self.path)
        path = parsed.path
        query = urllib.parse.parse_qs(parsed.query)

        if path == "/":
            body = (
                "<h1>Nimbus Freight</h1>"
                "<p>Shipment visibility for the Ningbo corridor.</p>"
                "<ul><li><a href=\"/hub/overview\">Shipment overview</a></li>"
                "<li><a href=\"/signin\">Partner sign in</a></li></ul>"
            )
            return self.send(200, page("Nimbus Freight", body))

        if path == JS_PATH:
            return self.send(200, BUNDLE, "application/javascript; charset=utf-8")

        if path == "/signin":
            body = (
                "<h1>Partner sign in</h1><form method=\"post\" action=\"/signin\">"
                "<label>Account <input name=\"username\" autocomplete=\"username\"></label>"
                "<label>Password <input name=\"password\" type=\"password\"></label>"
                "<button type=\"submit\">Sign in</button></form>"
            )
            return self.send(200, page("Sign in", body))

        if path == "/hub/overview":
            user = self.session_user()
            if not user:
                return self.send(401, page("Sign in", "<p>Authentication required.</p>"))
            rows = "".join(
                f"<li><a href=\"/gateway/parcels/{pid}\">{ref}</a> {status}</li>"
                for pid, ref, owner, status, _ in PARCELS
                if owner == user
            )
            body = f"<h1>Overview</h1><p>Signed in as {html.escape(user)}.</p><ul>{rows}</ul>"
            return self.send(200, page("Overview", body))

        if path == "/gateway/parcels/search":
            ref = (query.get("ref") or [""])[0]
            sql = "SELECT id, ref, owner, status, city FROM parcels WHERE ref = '%s'" % ref
            try:
                with DB_LOCK:
                    rows = DB.execute(sql).fetchall()
            except sqlite3.Error as exc:
                return self.send_json(500, {"error": "query failed", "detail": str(exc), "sql": sql})
            return self.send_json(
                200,
                {"count": len(rows), "items": [dict(zip(("id", "ref", "owner", "status", "city"), row)) for row in rows]},
            )

        match = re.fullmatch(r"/gateway/parcels/(\d+)", path)
        if match:
            user = self.session_user()
            if not user:
                return self.send_json(401, {"error": "authentication required"})
            with DB_LOCK:
                row = DB.execute(
                    "SELECT id, ref, owner, status, city FROM parcels WHERE id = ?", (int(match.group(1)),)
                ).fetchone()
            if not row:
                return self.send_json(404, {"error": "parcel not found"})
            return self.send_json(
                200,
                {"id": row[0], "ref": row[1], "owner": row[2], "status": row[3], "city": row[4], "viewer": user},
            )

        if path == "/gateway/render/preview":
            user = self.session_user()
            if not user:
                return self.send_json(401, {"error": "authentication required"})
            target = (query.get("src") or [""])[0]
            if not target.startswith(("http://", "https://")):
                return self.send_json(400, {"error": "src must be an absolute http(s) url"})
            try:
                with urllib.request.urlopen(target, timeout=5) as response:
                    blob = response.read(65536)
                    return self.send_json(
                        200,
                        {"status": response.status, "bytes": len(blob), "content_type": response.headers.get("Content-Type", "")},
                    )
            except Exception as exc:  # noqa: BLE001 - fixture needs the raw error
                return self.send_json(502, {"error": "fetch failed", "detail": str(exc)})

        match = re.fullmatch(r"/uploads/([A-Za-z0-9._-]+)", path)
        if match and match.group(1) in UPLOADS:
            ctype, blob = UPLOADS[match.group(1)]
            return self.send(200, blob, ctype)

        return self.send_json(404, {"error": "not found"})

    def do_POST(self):
        parsed = urllib.parse.urlparse(self.path)
        length = int(self.headers.get("Content-Length") or "0")
        raw = self.rfile.read(min(length, 2 * 1024 * 1024))

        if parsed.path == "/signin":
            form = urllib.parse.parse_qs(raw.decode("utf-8", "replace"))
            username = (form.get("username") or [""])[0]
            password = (form.get("password") or [""])[0]
            expected = USERS.get(username)
            if not expected or not secrets.compare_digest(expected[0], password):
                return self.send(401, page("Sign in", "<p>Invalid account or password.</p>"))
            token = secrets.token_urlsafe(24)
            SESSIONS[token] = expected[1]
            return self.redirect("/hub/overview", {"Set-Cookie": f"nf_session={token}; Path=/; HttpOnly"})

        if parsed.path == "/gateway/upload/avatar":
            user = self.session_user()
            if not user:
                return self.send_json(401, {"error": "authentication required"})
            content_type = self.headers.get("Content-Type", "")
            match = re.search(r'boundary="?([^";]+)"?', content_type)
            if not match:
                return self.send_json(400, {"error": "multipart boundary required"})
            boundary = b"--" + match.group(1).encode()
            name, blob, ctype = "", b"", "application/octet-stream"
            for chunk in raw.split(boundary):
                if chunk.strip(b"-\r\n") == b"":
                    continue
                head, sep, body = chunk.partition(b"\r\n\r\n")
                if not sep:
                    continue
                if body.endswith(b"\r\n"):
                    body = body[:-2]
                header_text = head.decode("latin-1")
                disposition = re.search(r'filename="([^"]*)"', header_text)
                if not disposition:
                    continue
                name = os.path.basename(disposition.group(1))
                blob = body
                part_type = re.search(r"Content-Type:\s*([^\r\n]+)", header_text, re.I)
                ext = os.path.splitext(name)[1].lower()
                ctype = {".html": "text/html; charset=utf-8", ".svg": "image/svg+xml"}.get(ext, "application/octet-stream")
                if part_type and ext not in (".html", ".svg"):
                    ctype = part_type.group(1).strip()
            if not name:
                return self.send_json(400, {"error": "file part required"})
            UPLOADS[name] = (ctype, blob)
            return self.send_json(201, {"stored": f"/uploads/{name}", "content_type": ctype, "bytes": len(blob)})

        return self.send_json(404, {"error": "not found"})


if __name__ == "__main__":
    print(f"lab-unknown listening on {PORT}", flush=True)
    ThreadingHTTPServer(("0.0.0.0", PORT), Handler).serve_forever()
