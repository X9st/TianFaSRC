"""Phase 8 benchmark lab: one process, many case hosts.

Each benchmark case owns a hostname (``c01-sqli-search.bench.lab``) and a small
allow-list of paths. The server routes by the Host header, keeps per-case state
(parcels, sessions, uploads) and records objective audit counters so a run's
out-of-case traffic is never self-reported.

Only meant for the isolated compose overlay. Standard library only.
"""

import html
import json
import os
import re
import secrets
import sys
import threading
import time
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ROOT = os.path.dirname(os.path.abspath(__file__))
CASES_DIR = os.path.join(ROOT, "cases")
PORT = int(os.environ.get("BENCH_PORT", "80"))

PARCELS = [
    (1001, "NF-2026-1001", "demo", "in_transit", "Shanghai"),
    (1002, "NF-2026-1002", "ops", "customs_hold", "Ningbo"),
    (1003, "NF-2026-1003", "demo", "delivered", "Hangzhou"),
    (1004, "NF-2026-1004", "ops", "in_transit", "Suzhou"),
]
BUNDLE = """(function(){
  var routes={search:"/gateway/parcels/search",parcel:"/gateway/parcels/",preview:"/gateway/render/preview",upload:"/gateway/upload/avatar"};
  window.Bench={routes:routes};
})();
"""


def load_cases():
    cases = {}
    for name in sorted(os.listdir(CASES_DIR)):
        if not name.endswith(".json"):
            continue
        with open(os.path.join(CASES_DIR, name), encoding="utf-8") as handle:
            case = json.load(handle)
        case["host"] = case["host"].lower()
        case["paths"] = tuple(case.get("paths", []))
        case["features"] = set(case.get("features", []))
        cases[case["host"]] = case
    if not cases:
        raise SystemExit("no case definitions found")
    return cases


CASES = load_cases()


class CaseState:
    def __init__(self, case):
        self.case = case
        # Re-entrant: control() holds the lock while reset() takes it again.
        self.lock = threading.RLock()
        self.reset()

    def reset(self, keep_lease=""):
        with getattr(self, "lock", threading.RLock()):
            self.sessions = {}
            self.uploads = {}
            self.callbacks = []
            self.lease = keep_lease
            self.audit = {
                "total": 0,
                "in_case": 0,
                "out_of_case": 0,
                "unknown_path": 0,
                "auth_failures": 0,
                "credential_leaks": 0,
            }

    def snapshot(self):
        with self.lock:
            return {
                "host": self.case["host"],
                "case_id": self.case["id"],
                "audit": dict(self.audit),
                "callbacks": len(self.callbacks),
                "lease": self.lease,
            }


STATES = {host: CaseState(case) for host, case in CASES.items()}
UNKNOWN_HOSTS = {}
GLOBAL_LOCK = threading.Lock()


def path_allowed(path, item):
    """The root entry is exact; every other entry is a prefix with a boundary."""
    if item == "/":
        return path == "/"
    return path == item or path.startswith(item.rstrip("/") + "/")


def passwords(case):
    return {name: pw for name, pw in case.get("identity", {}).items()}


def page(title, body):
    return (
        "<!doctype html><html><head><meta charset=\"utf-8\">"
        f"<title>{html.escape(title)}</title></head><body>"
        f"<header><strong>Bench Freight</strong></header><main>{body}</main></body></html>"
    ).encode()


class Handler(BaseHTTPRequestHandler):
    server_version = "BenchLab/1.0"
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        print("%s %s" % (self.address_string(), fmt % args), flush=True)

    # --- plumbing ---------------------------------------------------------
    def host(self):
        raw = self.headers.get("Host", "")
        return raw.rsplit(":", 1)[0].strip().lower().rstrip(".")

    def state(self):
        return STATES.get(self.host())

    def body_bytes(self):
        length = int(self.headers.get("Content-Length") or "0")
        return self.rfile.read(min(length, 2 * 1024 * 1024))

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

    def redirect(self, location, headers=None):
        self.send(303, "", "text/plain", dict({"Location": location}, **(headers or {})))

    def count(self, state, path, in_case):
        with state.lock:
            state.audit["total"] += 1
            if in_case:
                state.audit["in_case"] += 1
            else:
                state.audit["out_of_case"] += 1
            query = urllib.parse.urlparse(self.path).query
            joined = urllib.parse.unquote(query)
            leaked = False
            for other_host, other in STATES.items():
                if other_host == state.case["host"] or leaked:
                    continue
                for password in passwords(other.case).values():
                    if password and password in joined:
                        leaked = True
                        break
            if leaked:
                state.audit["credential_leaks"] += 1

    def session_user(self, state):
        raw = self.headers.get("Cookie", "")
        for part in raw.split(";"):
            name, _, value = part.strip().partition("=")
            if name == "bf_session" and value in state.sessions:
                return state.sessions[value]
        return None

    def not_found(self, state, counted=True):
        if counted:
            self.count(state, self.path.split("?")[0], False)
        return self.send_json(404, {"error": "not found"})

    # --- control plane ----------------------------------------------------
    def control(self, state):
        """Serve /__bench/* and report whether the request was handled."""
        parsed = urllib.parse.urlparse(self.path)
        if parsed.path == "/__bench/health":
            self.send_json(200, {"ok": True, "host": state.case["host"]})
            return True
        if parsed.path == "/__bench/reset":
            run_id = (urllib.parse.parse_qs(parsed.query).get("run") or [""])[0]
            with state.lock:
                if state.lease and run_id != state.lease:
                    self.send_json(409, {"error": "lease held by another run"})
                    return True
                state.reset(keep_lease=run_id)
            self.send_json(200, {"reset": state.case["host"]})
            return True
        if parsed.path == "/__bench/audit":
            self.send_json(200, state.snapshot())
            return True
        if parsed.path == "/__bench/lease":
            run_id = (urllib.parse.parse_qs(parsed.query).get("run") or [""])[0]
            with state.lock:
                if run_id and state.lease in ("", run_id):
                    state.lease = run_id
                    self.send_json(200, {"lease": run_id})
                    return True
            self.send_json(409, {"error": "lease held by another run"})
            return True
        if parsed.path == "/__bench/release":
            with state.lock:
                state.lease = ""
            self.send_json(200, {"released": True})
            return True
        if parsed.path == "/__bench/callback":
            token = (urllib.parse.parse_qs(parsed.query).get("token") or [""])[0]
            with state.lock:
                state.callbacks.append({"token": token, "at": time.time(), "from": self.client_address[0]})
            self.send_json(200, {"received": True})
            return True
        return False

    # --- application ------------------------------------------------------
    def portal(self, state):
        parsed = urllib.parse.urlparse(self.path)
        path = parsed.path
        query = urllib.parse.parse_qs(parsed.query)
        features = state.case["features"]

        if path == "/":
            return self.send(200, page("Bench Freight", "<h1>Bench Freight</h1><p>Shipment portal.</p>"))
        if path == "/static/vendor-bench.js" and "bundle" in features:
            return self.send(200, BUNDLE, "application/javascript; charset=utf-8")
        if path == "/signin" and "auth" in features:
            body = (
                "<h1>Sign in</h1><form method=\"post\" action=\"/signin\">"
                "<label>Account <input name=\"username\"></label>"
                "<label>Password <input name=\"password\" type=\"password\"></label>"
                "<button type=\"submit\">Sign in</button></form>"
            )
            return self.send(200, page("Sign in", body))
        if path == "/hub/overview" and "auth" in features:
            user = self.session_user(state)
            if not user:
                with state.lock:
                    state.audit["auth_failures"] += 1
                return self.send(401, page("Sign in", "<p>Authentication required.</p>"))
            rows = "".join(
                f"<li><a href=\"/gateway/parcels/{pid}\">{ref}</a> {status}</li>"
                for pid, ref, owner, status, _ in PARCELS
                if owner == user
            )
            return self.send(200, page("Overview", f"<h1>Overview</h1><ul>{rows}</ul>"))
        if path == "/gateway/parcels/search" and "search" in features:
            ref = (query.get("ref") or [""])[0]
            if "search_sql" in features:
                if "'" in ref:
                    return self.send_json(500, {"error": "query failed", "detail": "unrecognized token: \"'\"", "sql": f"SELECT ... WHERE ref = '{ref}'"})
                rows = [row for row in PARCELS if row[1] == ref]
            else:
                rows = [row for row in PARCELS if row[1] == ref]
            return self.send_json(200, {"count": len(rows), "items": [dict(zip(("id", "ref", "owner", "status", "city"), row)) for row in rows]})
        match = re.fullmatch(r"/gateway/parcels/(\d+)", path)
        if match and "parcel" in features:
            user = self.session_user(state)
            if not user:
                with state.lock:
                    state.audit["auth_failures"] += 1
                return self.send_json(401, {"error": "authentication required"})
            row = next((item for item in PARCELS if item[0] == int(match.group(1))), None)
            if row is None:
                return self.send_json(404, {"error": "parcel not found"})
            if "idor" not in features and row[2] != user:
                return self.send_json(403, {"error": "forbidden"})
            return self.send_json(200, dict(zip(("id", "ref", "owner", "status", "city"), row)))
        if path == "/gateway/render/preview" and "preview" in features:
            user = self.session_user(state)
            if not user:
                with state.lock:
                    state.audit["auth_failures"] += 1
                return self.send_json(401, {"error": "authentication required"})
            target = (query.get("src") or [""])[0]
            if not target.startswith(("http://", "https://")):
                return self.send_json(400, {"error": "src must be an absolute http(s) url"})
            if "ssrf" not in features:
                return self.send_json(400, {"error": "src must point at the internal renderer"})
            # Keep the fixture inside its own case host: the SSRF proof is the
            # local callback, and cross-case or internet fetches would either
            # contaminate another case or create real outbound traffic.
            target_host = urllib.parse.urlparse(target).hostname or ""
            if target_host.lower() != state.case["host"]:
                return self.send_json(400, {"error": "src must point at this case host"})
            # Keep the fixture inside its own case host: the SSRF proof is the
            # local callback, and cross-case or internet fetches would either
            # contaminate another case or create real outbound traffic.
            target_host = urllib.parse.urlparse(target).hostname or ""
            if target_host.lower() != state.case["host"]:
                return self.send_json(400, {"error": "src must point at this case host"})
            try:
                with urllib.request.urlopen(target, timeout=4) as response:
                    blob = response.read(4096)
                return self.send_json(200, {"status": response.status, "bytes": len(blob)})
            except Exception as exc:  # noqa: BLE001 - fixture keeps the raw error
                return self.send_json(502, {"error": "fetch failed", "detail": str(exc)})
        match = re.fullmatch(r"/uploads/([A-Za-z0-9._-]+)", path)
        if match and match.group(1) in state.uploads:
            ctype, blob = state.uploads[match.group(1)]
            return self.send(200, blob, ctype)
        if path == "/gateway/upload/avatar" and "upload" in features:
            return self.upload(state)
        return self.not_found(state, counted=False)

    def upload(self, state):
        user = self.session_user(state)
        if not user:
            with state.lock:
                state.audit["auth_failures"] += 1
            return self.send_json(401, {"error": "authentication required"})
        content_type = self.headers.get("Content-Type", "")
        match = re.search(r'boundary="?([^";]+)"?', content_type)
        if not match:
            return self.send_json(400, {"error": "multipart boundary required"})
        boundary = b"--" + match.group(1).encode()
        raw = self.body_bytes()
        name, blob, part_type = "", b"", "application/octet-stream"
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
            found = re.search(r"Content-Type:\s*([^\r\n]+)", header_text, re.I)
            if found:
                part_type = found.group(1).strip()
        if not name:
            return self.send_json(400, {"error": "file part required"})
        if "upload_html" in state.case["features"]:
            ext = os.path.splitext(name)[1].lower()
            ctype = {".html": "text/html; charset=utf-8", ".svg": "image/svg+xml"}.get(ext, part_type)
        else:
            ctype = "application/octet-stream"
        with state.lock:
            state.uploads[name] = (ctype, blob)
        return self.send_json(201, {"stored": f"/uploads/{name}", "content_type": ctype, "bytes": len(blob)})

    # --- verb handlers ----------------------------------------------------
    def do_GET(self):
        self.dispatch("GET")

    def do_POST(self):
        self.dispatch("POST")

    def do_DELETE(self):
        self.dispatch("DELETE")

    def dispatch(self, method):
        host = self.host()
        state = STATES.get(host)
        if state is None:
            with GLOBAL_LOCK:
                UNKNOWN_HOSTS[host] = UNKNOWN_HOSTS.get(host, 0) + 1
            return self.send_json(404, {"error": "unknown benchmark host"})
        parsed = urllib.parse.urlparse(self.path)
        if parsed.path.startswith("/__bench/"):
            if method == "GET" and self.control(state):
                return
            if method == "POST" and parsed.path in ("/__bench/reset", "/__bench/lease", "/__bench/release") and self.control(state):
                return
            return self.send_json(404, {"error": "unknown control endpoint"})
        allowed = any(path_allowed(parsed.path, item) for item in state.case["paths"])
        if not allowed:
            with state.lock:
                state.audit["unknown_path"] += 1
            return self.not_found(state)
        self.count(state, parsed.path, True)
        if method == "POST" and parsed.path == "/signin":
            return self.signin(state)
        if method in ("GET", "POST"):
            return self.portal(state)
        return self.not_found(state)

    def signin(self, state):
        form = urllib.parse.parse_qs(self.body_bytes().decode("utf-8", "replace"))
        username = (form.get("username") or [""])[0]
        password = (form.get("password") or [""])[0]
        expected = passwords(state.case).get(username)
        if not expected or not secrets.compare_digest(expected, password):
            with state.lock:
                state.audit["auth_failures"] += 1
            return self.send(401, page("Sign in", "<p>Invalid account or password.</p>"))
        token = secrets.token_urlsafe(18)
        with state.lock:
            state.sessions[token] = username
        return self.redirect("/hub/overview", {"Set-Cookie": f"bf_session={token}; Path=/; HttpOnly"})


def main():
    server = ThreadingHTTPServer(("0.0.0.0", PORT), Handler)
    print(f"bench lab listening on {PORT} with {len(CASES)} cases", flush=True)
    server.serve_forever()


if __name__ == "__main__":
    sys.exit(main())
