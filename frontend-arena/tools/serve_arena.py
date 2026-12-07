#!/usr/bin/env python3
"""Local static frontend with a narrowly scoped same-origin Discord proxy.
No secrets/config changes, no proxy to the core auction server.
Production: route these same paths through your HTTPS reverse proxy instead.
"""
import argparse
import http.client
import re
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlsplit

UUID = r'[0-9a-fA-F-]{36}'
GET = re.compile(rf'/discord/(?:health|oauth/callback|rooms/{UUID})\Z')
POST = re.compile(rf'/discord/(?:oauth/start|rooms/{UUID}/enable)\Z')

class Handler(SimpleHTTPRequestHandler):
    def log_request(self, code='-', size='-'):
        # Do not log OAuth code/state or cookies.
        self.log_message('"%s %s" %s %s', self.command, urlsplit(self.path).path, code, size)

    def do_GET(self):
        if urlsplit(self.path).path.startswith('/discord/'):
            return self.proxy()
        return super().do_GET()

    def do_POST(self):
        return self.proxy()

    def proxy(self):
        path = urlsplit(self.path).path
        if not (GET if self.command == 'GET' else POST).fullmatch(path):
            return self.send_error(404)
        if len(self.path) > 8192:
            return self.send_error(414)
        if self.headers.get('Transfer-Encoding'):
            return self.send_error(400)
        try:
            size = int(self.headers.get('Content-Length', '0'))
        except ValueError:
            return self.send_error(400)
        if not 0 <= size <= 8192:
            return self.send_error(413)
        data = self.rfile.read(size) if size else None
        headers = {k: self.headers[k] for k in ('Cookie','Origin','Content-Type','Accept') if self.headers.get(k)}
        conn = http.client.HTTPConnection('127.0.0.1', self.server.discord_port, timeout=45 if path == '/discord/oauth/callback' else 10)
        try:
            conn.request(self.command, self.path, body=data, headers=headers)
            res = conn.getresponse()
            payload = res.read(1024 * 1024 + 1)
            if len(payload) > 1024 * 1024:
                raise ValueError('oversize response')
            status = res.status
            ctype = res.getheader('Content-Type', 'application/json')
            csp = res.getheader('Content-Security-Policy')
            vary = res.getheader('Vary')
        except (OSError, http.client.HTTPException, ValueError):
            csp = vary = None
            status, ctype, payload = 503, 'application/json', b'{"error":"Discord companion unavailable; auction continues"}'
        finally:
            conn.close()
        self.send_response(status)
        self.send_header('Content-Type', ctype)
        self.send_header('Cache-Control', 'no-store')
        self.send_header('Referrer-Policy', 'no-referrer')
        self.send_header('X-Content-Type-Options', 'nosniff')
        if csp:
            self.send_header('Content-Security-Policy', csp)
        if vary:
            self.send_header('Vary', vary)
        self.send_header('Content-Length', str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

def main():
    p = argparse.ArgumentParser()
    p.add_argument('--port', type=int, default=3000)
    p.add_argument('--discord-port', type=int, default=8895)
    a = p.parse_args()
    server = ThreadingHTTPServer(('127.0.0.1', a.port), partial(Handler, directory=str(Path(__file__).resolve().parents[1])))
    server.discord_port = a.discord_port
    print(f'ARENA http://localhost:{a.port} | optional Discord proxy -> 127.0.0.1:{a.discord_port}', flush=True)
    server.serve_forever()

if __name__ == '__main__':
    main()
