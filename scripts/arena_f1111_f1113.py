#!/usr/bin/env python3
"""ARENA F11.11–13 isolated release gates (Linux, local PostgreSQL).
No production credentials, real Discord API calls, or mutations to source DB.
Uses the existing F11.7 harness. Keep private logs; temporary cluster is stopped.
"""
import argparse
import contextlib
import datetime
import http.server
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request
import uuid
import secrets
import arena_f117_integration as h

TESTS = [
    ('auth_db', './backend/internal/handlers', 'TestF116Database', 'ARENA_AUTH_TEST_DSN', 'arena_auth_test'),
    ('lobby_db', './backend/internal/services', 'TestLobbyLifecycleIntegration', 'IPL_TEST_DATABASE_URL', 'arena_lobby_test'),
    ('outbox_db', './backend/internal/repository', 'TestOutboxDispatchIntegration', 'IPL_OUTBOX_TEST_DATABASE_URL', 'arena_outbox_test'),
    ('discord_store_db', './backend/internal/discord6i', 'Test6IStoreIntegration', 'IPL_6I_TEST_DATABASE_URL', 'arena_discord_test'),
]
LIMITATIONS = [
    'Discord outage is a simulated upstream at the real frontend proxy, plus real PostgreSQL Discord-store integration; no live Discord bot/guild outage, delivery or ACL verification.',
    'Single isolated core restart with an accepted MAIN round bid; not multi-instance failover or every mini-auction phase.',
    'Source DB schema and public player catalogue only copied; no users, sessions, rooms or Discord records copied.',
    'Google and SMTP deliberately disabled in isolated core. Real OAuth/email and production HTTPS, reverse proxy, history-wide secret audit, capacity and legal/asset review not covered.',
    'Temporary core uses application default bind behavior; use on trusted local development host only.'
]

def free_port():
    with socket.socket() as s:
        s.bind(('127.0.0.1', 0))
        return s.getsockname()[1]

def http_get(url):
    op = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        with op.open(url, timeout=3) as r:
            return r.status, r.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()

def stop_process(p, crash=False):
    if p is None or p.poll() is not None:
        return
    (p.kill if crash else p.terminate)()
    try:
        p.wait(timeout=15)
    except subprocess.TimeoutExpired:
        p.kill(); p.wait(timeout=5)

class Stub:
    """Health-only loopback substitute; never impersonates a real Discord API."""
    def __init__(self, port):
        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                if self.path != '/discord/health':
                    self.send_error(404); return
                raw = b'{"status":"healthy","simulated":true}'
                self.send_response(200); self.send_header('Content-Type','application/json')
                self.send_header('Content-Length',str(len(raw))); self.end_headers(); self.wfile.write(raw)
            def log_message(self, *args): pass
        self.s = http.server.ThreadingHTTPServer(('127.0.0.1',port), Handler)
        self.t = threading.Thread(target=self.s.serve_forever, daemon=True)
        self.t.start()
    def close(self):
        self.s.shutdown(); self.s.server_close(); self.t.join(timeout=3)

class Runner:
    def __init__(self, repo, root):
        self.repo, self.root = repo, root
        self.logs = root/'logs'; self.logs.mkdir(mode=0o700)
        self.work = root/'runtime'; self.work.mkdir(mode=0o700)
        self.data = self.work/'pgdata'; self.sock = self.work/'socket'; self.sock.mkdir(mode=0o700)
        self.password = secrets.token_urlsafe(30)
        self.pgport, self.coreport, self.frontport, self.stubport, self.metricsport = self.ports()
        self.pg_started = False; self.core = self.front = self.stub = None
        self.report = {'result':'FAIL','gates':[], 'failures':[], 'limitations':LIMITATIONS, 'logs':str(self.logs)}
        # Deliberately strip inherited provider and DB secrets from all child processes.
        keep = ['PATH','HOME','USER','LOGNAME','LANG','LC_ALL','GOPATH','GOROOT','GOTOOLCHAIN','GOPROXY','GOSUMDB','GOMODCACHE','GOCACHE','SSL_CERT_FILE','SSL_CERT_DIR']
        self.env = {k:os.environ[k] for k in keep if k in os.environ}
        self.env.update({'NO_PROXY':'localhost,127.0.0.1','no_proxy':'localhost,127.0.0.1','GOTOOLCHAIN':'auto'})
        self.pgbin = Path(subprocess.check_output(['pg_config','--bindir'],text=True).strip())
        for name in ('initdb','pg_ctl','pg_dump','psql','createdb'):
            h.require((self.pgbin/name).is_file(),f'PostgreSQL server executable missing: {name}')
    @staticmethod
    def ports():
        p=set()
        while len(p)<5: p.add(free_port())
        return sorted(p)
    def gate(self, name, fn):
        h.log('CHECK '+name)
        try: fn()
        except Exception as e:
            self.report['gates'].append({'name':name,'status':'FAIL'}); raise
        self.report['gates'].append({'name':name,'status':'PASS'}); h.passed(name)
    def cmd(self, name, argv, cwd=None, env=None, timeout=900, inputfile=None):
        log=self.logs/(name+'.log')
        with log.open('wb') as out, (inputfile.open('rb') if inputfile else contextlib.nullcontext(subprocess.DEVNULL)) as inp:
            p=subprocess.run([str(x) for x in argv],cwd=cwd or self.repo,env=env or self.env,stdin=inp,stdout=out,stderr=subprocess.STDOUT,timeout=timeout)
        h.require(p.returncode==0,f'{name} exited {p.returncode}; see {log}')
        return log
    def dsn(self, db):
        return f'postgresql://arena_test:{self.password}@127.0.0.1:{self.pgport}/{db}?sslmode=disable'
    def pgenv(self): return {**self.env,'PGHOST':'127.0.0.1','PGPORT':str(self.pgport),'PGUSER':'arena_test','PGPASSWORD':self.password,'PGSSLMODE':'disable'}
    def sql(self, db, sql):
        return subprocess.check_output([str(self.pgbin/'psql'),'-X','-At','-v','ON_ERROR_STOP=1','-d',db,'-c',sql],env=self.pgenv(),text=True,timeout=15).strip()
    def snapshot_source(self):
        # Explicit source endpoint. pg_dump is read-only; no shell interpolation.
        base=['sudo','-n','-u','postgres',str(self.pgbin/'pg_dump'),'-h','/var/run/postgresql','-p','5432','-d','ipl_auction_arena','--no-owner','--no-privileges']
        # Restore PostgreSQL's native pre-data / data / post-data order.
        # The post-data section contains the master-player protection trigger.
        for name, flags in [('schema_pre',['--schema-only','--section=pre-data']),('catalogue',['--data-only','--table=public.players','--table=public.schema_migrations']),('schema_post',['--schema-only','--section=post-data'])]:
            with (self.work/(name+'.sql')).open('wb') as out, (self.logs/(name+'_dump.log')).open('wb') as err:
                p=subprocess.run(base+flags,env=self.env,stdout=out,stderr=err,timeout=120)
            h.require(p.returncode==0,f'Read-only {name} dump failed; inspect private log; sudo -v required')
    def init_cluster(self):
        h.require(os.geteuid()!=0,'Run as ordinary user, not root')
        pw=self.work/'pw'; pw.write_text(self.password+'\n')
        try:
            self.cmd('initdb',[self.pgbin/'initdb','-D',self.data,'-U','arena_test','--auth-local=trust','--auth-host=scram-sha-256','--pwfile',pw,'--no-locale','--encoding=UTF8'])
        finally: pw.unlink(missing_ok=True)
        self.cmd('pg_start',[self.pgbin/'pg_ctl','-D',self.data,'-l',self.logs/'postgres.log','-o',f'-h 127.0.0.1 -p {self.pgport} -k {self.sock}','-w','start'])
        self.pg_started=True
        h.require(self.sql('postgres','SHOW data_directory;')==str(self.data),'Wrong PostgreSQL cluster')
        for db in ['arena_auth_test','arena_lobby_test','arena_outbox_test','arena_discord_test','arena_recovery_test']:
            self.cmd('create_'+db,[self.pgbin/'createdb',db],env=self.pgenv())
            if db=='arena_auth_test': continue # auth test creates its own schema
            for kind in ('schema_pre','catalogue','schema_post'):
                self.cmd('restore_'+db+'_'+kind,[self.pgbin/'psql','-X','-v','ON_ERROR_STOP=1','-d',db],env=self.pgenv(),inputfile=self.work/(kind+'.sql'))
            # The fixture is not ready unless the original protection is active again.
            h.require(self.sql(db,"SELECT EXISTS (SELECT 1 FROM pg_trigger t JOIN pg_proc p ON p.oid=t.tgfoid WHERE t.tgrelid='public.players'::regclass AND p.proname='protect_master_players' AND NOT t.tgisinternal AND t.tgenabled IN ('O','A'));")=='t','Master player protection trigger missing or disabled')
            h.require(self.sql(db,'SELECT count(*) FROM users;')=='0','Fixture database contains users')
            h.require(self.sql(db,'SELECT count(*) FROM rooms;')=='0','Fixture database contains rooms')
            h.require(self.sql(db,'SELECT count(*) FROM players WHERE is_active AND is_auction_eligible;')=='543','Expected approved 543-player pool')
            h.require(self.sql(db,'SELECT version::text||\':\'||dirty::text FROM schema_migrations;')=='12:false','Expected clean migration 12')
    def dbtest(self, spec):
        name,pkg,test,key,db=spec
        env={**self.env,key:self.dsn(db)}
        if name=='discord_store_db': env['IPL_6I_ALLOW_FIXTURES']='1'
        log=self.cmd(name,['go','test','-count=1','-v','-timeout=180s','-run','^'+test+'$',pkg],env=env)
        h.require(re.search(r'^--- PASS: '+re.escape(test)+r'\s',log.read_text(errors='replace'),re.M) is not None,'Integration test missing/skipped: '+test)
    def static(self):
        for name,cmd,cwd in [('git_diff',['git','diff','--check'],self.repo),('go_test',['go','test','./...'],self.repo),('go_vet',['go','vet','./...'],self.repo),('go_race',['go','test','-race','./...'],self.repo),('frontend_check',['npm','run','check'],self.repo/'frontend-arena'),('frontend_test',['npm','test'],self.repo/'frontend-arena')]:
            self.gate(name,lambda n=name,c=cmd,d=cwd:self.cmd(n,c,cwd=d))
        gopath=subprocess.check_output(['go','env','GOPATH'],cwd=self.repo,env=self.env,text=True).strip()
        scanner=shutil.which('govulncheck') or str(Path(gopath)/'bin'/'govulncheck')
        h.require(Path(scanner).is_file(),'govulncheck required')
        self.gate('govulncheck',lambda:self.cmd('govulncheck',[scanner,'./...']))
    def launch_core(self, suffix):
        # A private, minimal .env in a separate cwd prevents godotenv loading real config.
        env={**self.env,'SERVER_PORT':str(self.coreport),'DATABASE_URL':self.dsn('arena_recovery_test'),'APP_ENV':'development','FRONTEND_URL':h.ORIGIN,'ARENA_METRICS_PORT':str(self.metricsport),'ARENA_ADMIN_ANALYTICS_ENABLED':'false'}
        with (self.logs/('core_'+suffix+'.log')).open('wb') as out:
            self.core=subprocess.Popen([str(self.work/'core')],cwd=self.work,env=env,stdout=out,stderr=subprocess.STDOUT)
        def healthy():
            h.require(self.core.poll() is None,'Isolated core exited; inspect log')
            try: return http_get(h.BASE+'/health')[0]==200
            except OSError: return False
        h.wait_for(healthy,'isolated core health',30,.25)
    def launch_front(self):
        with (self.logs/'frontend_proxy.log').open('wb') as out:
            self.front=subprocess.Popen(['python3',str(self.repo/'frontend-arena/tools/serve_arena.py'),'--port',str(self.frontport),'--discord-port',str(self.stubport)],cwd=self.work,env=self.env,stdout=out,stderr=subprocess.STDOUT)
        def healthy():
            h.require(self.front.poll() is None,'Isolated frontend exited')
            try: return http_get(h.ORIGIN+'/')[0]==200
            except OSError: return False
        h.wait_for(healthy,'isolated frontend health',15,.25)
    def live(self):
        h.BASE=f'http://localhost:{self.coreport}'; h.ORIGIN=f'http://localhost:{self.frontport}'
        # Client.call default origin was bound at definition time; explicitly override.
        oldcall=h.Client.call
        def call(client,path,method='GET',body=None,expected=(200,),origin=None,auth_retry=False):
            return oldcall(client,path,method,body,expected,h.ORIGIN if origin is None else origin,auth_retry)
        h.Client.call=call
        self.cmd('build_core',['go','build','-o',self.work/'core','./backend/cmd/server'])
        (self.work/'.env').write_text('# isolated environment; configuration supplied by runner\n')
        self.launch_core('before'); self.launch_front(); self.stub=Stub(self.stubport)
        h.require(http_get(h.ORIGIN+'/discord/health')[0]==200,'Proxy baseline failed')
        h.require(h.Client('health').get('/auth/options')=={'change':True,'google':False,'reset':False},'Isolated external auth configuration unexpected')
        tag='f1113_'+uuid.uuid4().hex[:8]
        clients=[h.Client(tag+'_'+str(i)) for i in range(5)]
        for c in clients: c.register()
        room=h.Room(tag,clients[:4],clients[4],2)
        try:
            room.setup(); room.start()
            aid=str(uuid.UUID(room.aid))
            h.require(self.sql('arena_recovery_test',f"SELECT count(*) FROM auctions WHERE id='{aid}';")=='1','Core not using isolated DB')
            def outage():
                self.stub.close(); self.stub=None
                status,body=http_get(h.ORIGIN+'/discord/health')
                h.require(status==503 and b'auction continues' in body,'Frontend proxy did not fail gracefully')
                p=room.fresh_lot(); bid=room.race(p); room.settle(p,bid,1)
                h.require(room.host.get('/auctions/'+aid)['status']=='ACTIVE','Discord outage paused core')
                self.stub=Stub(self.stubport)
                h.require(http_get(h.ORIGIN+'/discord/health')[0]==200,'Proxy did not recover after upstream return')
            self.gate('F11.11 simulated Discord proxy outage; confirmed bid, settlement and recovery',outage)
            def recovery():
                p=room.fresh_lot(); bid=room.race(p); lid=str(uuid.UUID(p['current_room_player']['id']))
                h.require(min(s.remaining() for s in room.sockets)>2,'Too near deadline to safely test restart')
                old=p['sequence']; request=bid['request_id']
                stop_process(self.core,crash=True); self.core=None
                for s in room.sockets: s.close()
                room.sockets=[]
                self.launch_core('after_crash')
                a=room.host.get('/auctions/'+aid)
                h.require(a['status']=='RECOVERING','Auction not recovering after restart')
                def preserved(a):
                    return a['current_player_id']==lid and a['current_bidder_team_id']==bid['team_id'] and h.money(a['current_bid'])==h.money(bid['bid_amount'])
                h.require(preserved(a),'Accepted bid/lot changed after restart')
                time.sleep(9) # exceeds full post-bid window; recovering must not settle
                a=room.host.get('/auctions/'+aid)
                h.require(a['status']=='RECOVERING' and preserved(a),'Recovered auction advanced without host')
                h.require(room.host.get('/room-players/'+lid)['status']=='IN_AUCTION','Lot settled during recovery')
                h.require(room.host.get(f'/auctions/{aid}/bids/request/{request}')['id']==bid['id'],'Persisted bid lost')
                for c in room.clients: room.sockets.append(h.Socket(c,aid,room.rid))
                h.wait_for(lambda:all(s.state() for s in room.sockets),'recovery snapshots',15)
                h.require(all(s.state()['auction']['status']=='RECOVERING' and s.state()['sequence']>=old for s in room.sockets),'Stale recovery snapshot')
                room.clients[1].call(f'/auctions/{aid}/recover/resume','POST',{},(403,))
                room.host.post(f'/auctions/{aid}/recover/resume',{})
                h.wait_for(lambda:all(s.state()['auction']['status']=='ACTIVE' for s in room.sockets),'host resume convergence',4,.04)
                h.require(all(preserved(s.state()['auction']) for s in room.sockets),'Resume lost accepted bid')
                h.require(min(s.remaining() for s in room.sockets)>2,'Fresh bidding window not observed')
                room.settle(p,bid,1)
                q=f"SELECT count(*) FROM auction_events e JOIN outbox_events o ON o.event_id=e.id WHERE e.auction_id='{aid}' AND e.event_type='AUCTION_RESUMED' AND e.payload->>'reason'='restart_recovery' AND o.status='PUBLISHED';"
                h.wait_for(lambda:self.sql('arena_recovery_test',q)=='1','durable published recovery event',15,.25)
            self.gate('F11.12 actual isolated process crash, recovery freeze, host-only resume and exact accounting',recovery)
        finally:
            room.cleanup()
            h.require(not h.REPORT['failures'],'Live harness cleanup or validation failure')
            for c in clients:
                try: c.post('/auth/logout',{})
                except Exception: pass
    def close(self):
        if self.stub:
            try: self.stub.close()
            except Exception: self.report['failures'].append('Stub cleanup failed')
        for p in (self.front,self.core):
            try: stop_process(p)
            except Exception: self.report['failures'].append('Owned process cleanup failed')
        # Only the cluster under our randomly created runtime directory can be stopped.
        if self.pg_started or (self.data/'postmaster.pid').exists():
            try: self.cmd('pg_stop',[self.pgbin/'pg_ctl','-D',self.data,'-m','fast','-w','stop'],timeout=60)
            except Exception: self.report['failures'].append('Isolated PostgreSQL stop failed; retain runtime directory'); return
        shutil.rmtree(self.work)

def main():
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--run',action='store_true'); ap.add_argument('--repo',type=Path,default=Path.cwd()); ap.add_argument('--report',type=Path,default=Path('/tmp/arena-f1111-f1113-report.json'))
    args=ap.parse_args()
    if not args.run: ap.error('Explicit --run required; creates and removes a temporary isolated cluster')
    os.umask(0o077)
    repo=args.repo.resolve(); h.require((repo/'go.mod').is_file() and (repo/'frontend-arena/tools/serve_arena.py').is_file(),'Run from Arena repository')
    h.require(os.geteuid()!=0,'Do not use sudo for the runner; only sudo -v beforehand')
    root=Path(tempfile.mkdtemp(prefix='arena-f1113-')); r=None
    try:
        r=Runner(repo,root)
        r.gate('read-only source schema and player catalogue export',r.snapshot_source)
        r.gate('isolated PostgreSQL cluster and fixture databases',r.init_cluster)
        for spec in TESTS: r.gate(spec[0],lambda s=spec:r.dbtest(s))
        r.static(); r.live()
    except KeyboardInterrupt:
        if r: r.report['failures'].append('Interrupted')
    except Exception as e:
        if r: r.report['failures'].append(type(e).__name__+': '+str(e))
        else: print('FAIL:',str(e)); return 1
    finally:
        if r:
            r.close()
            r.report['harness']=h.REPORT
            if h.REPORT['failures']: r.report['failures'].extend(h.REPORT['failures'])
            r.report['result']='FAIL' if r.report['failures'] else 'PASS_WITH_LIMITATIONS'
            # Private report; refuse symlink / overwrite existing file owned by someone else.
            fd=os.open(args.report,os.O_WRONLY|os.O_CREAT|os.O_TRUNC|os.O_NOFOLLOW,0o600)
            with os.fdopen(fd,'w') as out: json.dump(r.report,out,indent=2); out.write('\n')
            print(json.dumps({k:v for k,v in r.report.items() if k!='harness'},indent=2)); print('Report:',args.report)
    return 1 if not r or r.report['failures'] else 0

if __name__=='__main__': raise SystemExit(main())
