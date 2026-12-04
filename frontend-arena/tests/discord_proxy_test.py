"""Local proxy contract, using a fake sidecar (no Discord credentials)."""
import importlib.util, threading, unittest, http.client, json
from pathlib import Path
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from functools import partial
root=Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location('arena_serve', root/'tools/serve_arena.py')
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Fake(BaseHTTPRequestHandler):
    def do_GET(self):
        self.do_POST()
    def do_POST(self):
        body=json.dumps({'path':self.path,'cookie':self.headers.get('Cookie'),'origin':self.headers.get('Origin')}).encode()
        self.send_response(200);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(body)));self.end_headers();self.wfile.write(body)
    def log_message(self,*a): pass
class ProxyTest(unittest.TestCase):
    def test_proxy_and_isolation(self):
        upstream=ThreadingHTTPServer(('127.0.0.1',0),Fake)
        proxy=ThreadingHTTPServer(('127.0.0.1',0),partial(m.Handler,directory=str(root)))
        proxy.discord_port=upstream.server_port
        ts=[threading.Thread(target=x.serve_forever,daemon=True) for x in (upstream,proxy)]
        for t in ts:t.start()
        def call(path,method='GET'):
            c=http.client.HTTPConnection('127.0.0.1',proxy.server_port,timeout=3)
            try:
                c.request(method,path,headers={'Cookie':'ipl_session=test-only','Origin':'http://localhost:3000'});r=c.getresponse();return r.status,r.read(),r.getheader('Cache-Control')
            finally:c.close()
        try:
            path='/discord/rooms/9391143f-566e-4d9f-a554-bb3e0b99d780'
            code,body,cache=call(path);self.assertEqual(code,200);self.assertEqual(json.loads(body)['cookie'],'ipl_session=test-only');self.assertEqual(cache,'no-store')
            code,body,_=call(path+'/enable','POST');self.assertEqual(code,200);self.assertEqual(json.loads(body)['origin'],'http://localhost:3000')
            self.assertEqual(call('/discord/admin')[0],404)
            self.assertEqual(call('/discord/health','POST')[0],404)
            upstream.shutdown();upstream.server_close();self.assertEqual(call(path)[0],503)
            self.assertEqual(call('/index.html')[0],200)
        finally:
            proxy.shutdown();proxy.server_close();upstream.server_close()
if __name__=='__main__':unittest.main()
