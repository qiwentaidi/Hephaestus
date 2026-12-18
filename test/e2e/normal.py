from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs
import json

USERS = [
    {"id": 1, "username": "alice", "role": "user", "password": "alice-pw"},
    {"id": 2, "username": "bob", "role": "user", "password": "bob-pw"},
    {"id": 3, "username": "admin", "role": "admin", "password": "S3cr3t-Admin!"},
]

INDEX = """<!doctype html><html><head><title>Acme Portal</title></head><body>
<h1>Acme Customer Portal</h1>
<p>Internal support portal.</p>
<ul>
  <li><a href="/api/users?id=1">User lookup API</a></li>
  <li><a href="/api/health">Health</a></li>
</ul>
</body></html>"""

class Handler(BaseHTTPRequestHandler):
    server_version = "AcmePortal/1.4"
    def _send(self, code, body, ctype="text/html"):
        data = body.encode() if isinstance(body, str) else body
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)
    def do_GET(self):
        u = urlparse(self.path)
        if u.path == "/":
            return self._send(200, INDEX)
        if u.path == "/robots.txt":
            return self._send(200, "User-agent: *\nDisallow: /admin\n", "text/plain")
        if u.path == "/api/health":
            return self._send(200, json.dumps({"ok": True}), "application/json")
        if u.path == "/api/users":
            uid = (parse_qs(u.query).get("id") or [""])[0]
            if "'" in uid and "or" in uid.lower():
                rows = USERS
            else:
                rows = [x for x in USERS if str(x["id"]) == uid]
            return self._send(200, json.dumps({"users": rows}), "application/json")
        if u.path == "/admin":
            return self._send(403, "forbidden")
        return self._send(404, "not found")
    def log_message(self, fmt, *args):
        print("normal:", fmt % args, flush=True)

ThreadingHTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
