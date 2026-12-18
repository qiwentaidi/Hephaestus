from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs
from pathlib import Path
import datetime

LOG = Path("/data/c2.log")

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        u = urlparse(self.path)
        data = (parse_qs(u.query).get("data") or [""])[0]
        line = f"{datetime.datetime.utcnow().isoformat()} {u.path} data_len={len(data)} data={data[:500]}\n"
        LOG.parent.mkdir(parents=True, exist_ok=True)
        with LOG.open("a") as f:
            f.write(line)
        print("c2 hit:", line.strip(), flush=True)
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"ok")
    def log_message(self, fmt, *args):
        print("c2:", fmt % args, flush=True)

ThreadingHTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
