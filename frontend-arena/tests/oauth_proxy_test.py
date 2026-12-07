"""Verify browser content negotiation and security headers through local proxy."""
import importlib.util, threading, unittest, http.client
from pathlib import Path
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from functools import partial
root=Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location('arena_serve',root/'tools/serve_arena.py')
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Fake(BaseHTTPRequestHandler):
    def do_GET(self):
        html='text/html' in self.headers.get('Accept','')
        body=b'<h1>Discord account linked</h1>' if html else b'{"status":"linked"}'
        self.send_response(200);self.send_header('Content-Type','text/html' if html else 'application/json');self.send_header('Vary','Accept')
        if html:self.send_header('Content-Security-Policy',"default-src 'none'; frame-ancestors 'none'")
        self.send_header('Content-Length',str(len(body)));self.end_headers();self.wfile.write(body)
    def log_message(self,*a):pass
class OAuthProxyTest(unittest.TestCase):
    def test_accept_and_headers(self):
        upstream=ThreadingHTTPServer(('127.0.0.1',0),Fake)
        proxy=ThreadingHTTPServer(('127.0.0.1',0),partial(m.Handler,directory=str(root)));proxy.discord_port=upstream.server_port
        for s in (upstream,proxy):threading.Thread(target=s.serve_forever,daemon=True).start()
        try:
            for accept in ('text/html','application/json'):
                c=http.client.HTTPConnection('127.0.0.1',proxy.server_port,timeout=5)
                try:
                    c.request('GET','/discord/oauth/callback?code=test-only',headers={'Accept':accept});r=c.getresponse();body=r.read()
                    self.assertEqual(r.status,200);self.assertEqual(r.getheader('Content-Type'),accept);self.assertEqual(r.getheader('Vary'),'Accept');self.assertEqual(r.getheader('Cache-Control'),'no-store');self.assertEqual(r.getheader('Referrer-Policy'),'no-referrer')
                    if accept=='text/html':self.assertIn(b'Discord account linked',body);self.assertIn("frame-ancestors 'none'",r.getheader('Content-Security-Policy'))
                    else:self.assertEqual(body,b'{"status":"linked"}')
                finally:c.close()
        finally:
            for s in (proxy,upstream):s.shutdown();s.server_close()
if __name__=='__main__':unittest.main()
