#!/usr/bin/env python3
"""ARENA F11.8/F11.9 local endurance + security regression. Requires F11.7 runner beside this file.
No production traffic, no existing room writes, no service restarts or deletes. Test records retained.
"""
import argparse, copy, datetime, json, math, os, re, secrets, shutil, statistics, subprocess, sys, threading, time, uuid
from pathlib import Path
from decimal import Decimal
import arena_f117_integration as h

R=h.REPORT
R.update({'security':[], 'endurance':{}, 'resources':[], 'reads':[], 'static_checks':[], 'limitations':[]})
STOP=threading.Event()

def check(name, fn):
    try:
        fn(); R['security'].append({'name':name,'status':'PASS'}); h.passed('SECURITY '+name)
    except Exception as e:
        R['security'].append({'name':name,'status':'FAIL'}); h.failure('SECURITY '+name+': '+str(e)); raise

def pg(sql):
    # Read-only queries, using the local postgres OS account; no credentials printed.
    cmd=['sudo','-n','-u','postgres','psql','-X','-qAt','-v','ON_ERROR_STOP=1','-d','ipl_auction_arena','-c',"SET statement_timeout='4s'; SET default_transaction_read_only=on; "+sql]
    p=subprocess.run(cmd,capture_output=True,text=True,timeout=8)
    if p.returncode: raise RuntimeError('Local PostgreSQL monitoring unavailable (run sudo -v; check postgres service)')
    return p.stdout.strip()

def pid_at_port():
    p=subprocess.run(['ss','-ltnp','sport = :8888'],capture_output=True,text=True,timeout=5,check=True)
    ids=set(re.findall(r'pid=(\d+)',p.stdout))
    h.require(len(ids)==1,'Cannot identify a single core PID on port 8888; start backend as your current user')
    return int(ids.pop())

def proc_sample(pid):
    path=Path('/proc')/str(pid)
    fields=(path/'stat').read_text().rsplit(')',1)[1].split()
    status=dict(x.split(':',1) for x in (path/'status').read_text().splitlines() if ':' in x)
    return {'ticks':int(fields[11])+int(fields[12]),'start_ticks':int(fields[19]),'rss_mib':round(int(status['VmRSS'].split()[0])/1024,2),'threads':int(status['Threads']), 'fds':len(list((path/'fd').iterdir()))}

def monitor(pid, interval=5):
    prev=None
    while not STOP.is_set():
        try:
            now=time.monotonic(); row=proc_sample(pid)
            if prev:
                h.require(row['start_ticks']==prev['start_ticks'],'Core process restarted during endurance')
                row['cpu_pct_one_core']=round(100*(row['ticks']-prev['ticks'])/os.sysconf('SC_CLK_TCK')/(now-prev['mono']),2)
            db=pg("SELECT count(*)||','||count(*) FILTER (WHERE state='active') FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid();")
            row['db_connections'],row['db_active']=map(int,db.split(',')); row['mono']=now; row['timestamp']=datetime.datetime.now(datetime.timezone.utc).isoformat()
            R['resources'].append(row); prev=row
        except Exception as e:
            h.failure('Resource monitor: '+str(e)); STOP.set(); return
        STOP.wait(interval)

def clone(c):
    other=h.Client(c.name+'-read'); other.user=c.user
    for cookie in c.jar: other.jar.set_cookie(copy.copy(cookie))
    return other

def read_load(room, interval):
    c=clone(room.clients[-1]); n=0
    paths=[f'/rooms/{room.rid}/participants',f'/rooms/{room.rid}/teams',f'/rooms/{room.rid}/players',f'/auctions/{room.aid}/bids']
    while not STOP.is_set() and not room.read_stop.is_set():
        path=paths[n%len(paths)]; n+=1; begin=time.monotonic()
        try:
            data=c.get(path)
            if path.endswith('/players'): h.require(len(data)==543,'Background queue size changed')
            if path.endswith('/participants'): h.require(len(data['participants'])==len(room.clients),'Background member count changed')
            with h.LOCK: R['reads'].append({'room':room.label,'endpoint':path.rsplit('/',1)[-1],'ms':round((time.monotonic()-begin)*1000,3)})
        except Exception as e:
            h.failure(room.label+' background read: '+str(e)); STOP.set(); return
        room.read_stop.wait(interval)

def eligible(state, sockets, teams):
    # Conservative workload cap: below 7 purchases per team, >=40 Cr available;
    # thus no overseas cap or squad-cap rejection from intentionally generated valid races.
    counts={}
    for p in state.get('squads') or []: counts[p['team_id']]=counts.get(p['team_id'],0)+1
    balances={t['id']:Decimal(t['remaining_purse']) for t in state['teams']}
    return [s for s in sockets if counts.get(teams[s.client.user['id']]['id'],0)<7 and balances[teams[s.client.user['id']]['id']]>=Decimal('40')]

class EnduranceRoom(h.Room):
    def __init__(self,*args,seconds,interval,barrier,**kw):
        super().__init__(*args,**kw); self.seconds=seconds; self.interval=interval; self.barrier=barrier; self.read_stop=threading.Event(); self.info.update({'lots_checked':0,'sold':0,'unsold':0,'race_attempts':0,'reconnects':0})
    def exercise(self):
        self.start(); self.barrier.wait(timeout=45)
        check(self.label+' invalid bid decimal denied',lambda:self.host.call(f'/auctions/{self.aid}/bids','POST',{'room_player_id':str(uuid.uuid4()),'bid_amount':'-1.00','request_id':str(uuid.uuid4())},(400,)))
        self.info['workload_started_at']=datetime.datetime.now(datetime.timezone.utc).isoformat()
        begin=time.monotonic(); deadline=begin+self.seconds
        readers=[threading.Thread(target=read_load,args=(self,self.interval),daemon=True) for _ in range(2)]
        for t in readers: t.start()
        try:
            i=0
            while time.monotonic()<deadline and not STOP.is_set():
                p=self.fresh_lot(); all_sockets=self.sockets[:]; bid=None; n=0
                candidates=eligible(p,all_sockets,self.teams)
                if i%3!=1 and len(candidates)>=2:
                    # Rotate eligible bidders. First round exercises every socket.
                    if i%6!=0:
                        offset=i%len(candidates); candidates=(candidates[offset:]+candidates[:offset])[:min(4,len(candidates))]
                    self.sockets=candidates
                    try:
                        bid=self.race(p); n=1; self.info['race_attempts']+=len(candidates)
                        if i%3==2: bid=self.raise_bid(p,bid); n=2
                    finally: self.sockets=all_sockets
                    def converged():
                        return all(x and x['auction'].get('current_bidder_team_id')==bid['team_id'] and x['auction'].get('current_bid') is not None and Decimal(x['auction']['current_bid'])==Decimal(bid['bid_amount']) and (x.get('current_room_player') or {}).get('id')==p['current_room_player']['id'] for x in [s.state() for s in self.sockets])
                    h.wait_for(converged,self.label+' all sockets converge',4,.04)
                self.settle(p,bid,n); i+=1
                self.info['lots_checked']=i; self.info['sold' if bid else 'unsold']+=1
                if i%5==0 and not STOP.is_set(): self.reconnect(); self.info['reconnects']+=1
                if i%5==0: h.log(f'ENDURANCE {self.label}: {i} checked lots; {int(time.monotonic()-begin)}s elapsed')
            self.info['workload_seconds']=round(time.monotonic()-begin,3)
            h.require(not STOP.is_set(),'Workload stopped after a failure')
            h.require(self.info['workload_seconds']>=self.seconds and self.info['sold']>=2 and self.info['unsold']>=1 and self.info['reconnects']>=1,'Insufficient sustained workload; increase duration or inspect constraints')
            h.passed(self.label+' sustained workload completed')
        finally:
            self.read_stop.set()
            for t in readers: t.join(timeout=40)

def make_user(name):
    c=h.Client(name); password='Arena-'+secrets.token_urlsafe(24)
    c.call('/auth/register','POST',{'username':name,'email':name+'@example.invalid','password':password},(201,),auth_retry=True)
    c.call('/auth/login','POST',{'email':name+'@example.invalid','password':password},(200,),auth_retry=True)
    c.user=c.get('/auth/me'); h.require(c.user['username']==name and not c.user['is_admin'],'Unexpected account identity')
    return c,password

def password_security(c,password):
    old=clone(c); second=h.Client(c.name+'-second'); new_password='Arena-'+secrets.token_urlsafe(24); email=c.name+'@example.invalid'
    second.call('/auth/login','POST',{'email':email,'password':password},(200,),auth_retry=True)
    h.require(second.cookie()!=old.cookie(),'Independent sessions not created')
    # Wrong origin must fail before changing password.
    c.call('/auth/password/change','POST',{'current_password':password,'password':new_password},(403,),origin='http://invalid.example')
    c.call('/auth/password/change','POST',{'current_password':'not-the-password','password':new_password},(403,))
    c.call('/auth/password/change','POST',{'current_password':password,'password':new_password},(200,))
    old.call('/auth/me',expected=(401,)); second.call('/auth/me',expected=(401,)); c.call('/auth/me',expected=(401,))
    c.call('/auth/login','POST',{'email':email,'password':password},(401,),auth_retry=True)
    c.call('/auth/login','POST',{'email':email,'password':new_password},(200,),auth_retry=True)
    h.require(c.get('/auth/me')['id']==c.user['id'],'Changed account identity')

def auth_checks(outsider,password):
    anon=h.Client('anonymous')
    check('anonymous account and rooms denied',lambda:[anon.call(p,expected=(401,)) for p in ['/auth/me','/rooms/']])
    check('non-admin master admin endpoint denied',lambda:outsider.call('/admin/players/',expected=(403,)))
    check('cross-origin Google start denied',lambda:anon.call('/auth/google/start','POST',{},(403,),origin='http://invalid.example'))
    caps=anon.get('/auth/options')
    h.require(all(caps.get(k) is True for k in ['change','google','reset']),'Authentication feature configuration missing')
    check('unauthenticated Google linking denied',lambda:anon.call('/auth/google/start','POST',{'link':True,'password':'not-the-password'},(401,)))
    check('forged password reset token denied',lambda:anon.call('/auth/password/reset','POST',{'token':secrets.token_hex(32),'password':'Arena-invalid-reset-123'},(400,)))
    check('password change, CSRF, wrong password and old session revocation',lambda:password_security(outsider,password))

def revoked_socket(room):
    # Use non-host of the ten-user room (not shared with the four-user room).
    c=room.clients[-1]; stale=clone(c); s=h.Socket(c,room.aid,room.rid)
    try:
        h.wait_for(lambda:s.state(),'security socket initial snapshot',12)
        c.post('/auth/logout',{})
        h.wait_for(lambda:s.error,'revoked live socket disconnect',8,.1)
        stale.call('/auth/me',expected=(401,))
        h.assert_denied_ws(stale,room.aid,h.ORIGIN,(401,))
    finally: s.close()

def secret_check(repo):
    tracked=subprocess.check_output(['git','ls-files','-z'],cwd=repo).decode().split('\0'); tracked=[p for p in tracked if p]
    bad=[p for p in tracked if Path(p).name=='.env' or re.search(r'(^|/)\.env\.(local|production|development|test)$',p)]
    h.require(not bad,'Tracked private env file(s): '+', '.join(bad))
    h.require(subprocess.run(['git','check-ignore','.env'],cwd=repo,stdout=subprocess.DEVNULL).returncode==0,'.env is not ignored')
    values=[]; envfile=repo/'.env'
    if envfile.is_file():
        for line in envfile.read_text(errors='replace').splitlines():
            m=re.match(r'^\s*(?:export\s+)?([A-Z_][A-Z0-9_]*)\s*=\s*(.*)$',line)
            if not m: continue
            key,val=m.groups(); val=val.strip().strip('"\'')
            if (key.endswith(('_SECRET','_PASSWORD','_TOKEN','_DSN')) or key=='DATABASE_URL') and len(val)>=12 and not val.startswith(('YOUR_','your_','<','${')): values.append(val.encode())
    found=[]
    for name in tracked:
        p=repo/name
        if p.is_symlink() or not p.is_file() or p.stat().st_size>4_000_000: continue
        if p.suffix.lower() in ('.png','.jpg','.jpeg','.webp','.gif','.ico','.woff','.woff2','.mp4','.zip'): continue
        raw=p.read_bytes()
        if any(v in raw for v in values): found.append(name)
    h.require(not found,'Configured secret literal found in tracked working-tree file(s): '+', '.join(found))
    R['secret_scan_scope']='Tracked working tree, private env filenames and exact configured .env secret values; not full Git history or entropy scan'

def static_tests(repo,logdir):
    cmds=[('git_diff',['git','diff','--check'],repo),('go_test',['go','test','./...'],repo),('go_vet',['go','vet','./...'],repo),('go_race',['go','test','-race','./...'],repo),('frontend_check',['npm','run','check'],repo/'frontend-arena'),('frontend_test',['npm','test'],repo/'frontend-arena')]
    vuln=shutil.which('govulncheck')
    if not vuln:
        p=subprocess.run(['go','env','GOPATH'],capture_output=True,text=True,cwd=repo,timeout=15)
        candidate=Path(p.stdout.strip())/'bin'/'govulncheck'
        if candidate.is_file(): vuln=str(candidate)
    if vuln: cmds.append(('govulncheck',[vuln,'./...'],repo))
    else: R['limitations'].append('govulncheck not installed; dependency vulnerability gate NOT RUN')
    for name,cmd,cwd in cmds:
        h.log('CHECK '+name)
        with (logdir/(name+'.log')).open('w') as out:
            try: code=subprocess.run(cmd,cwd=cwd,stdout=out,stderr=subprocess.STDOUT,timeout=900).returncode
            except (subprocess.TimeoutExpired,OSError): code=-1
        R['static_checks'].append({'name':name,'exit_code':code,'log':name+'.log'})
        if code: h.failure(name+' failed; inspect private log'); raise RuntimeError(name+' gate failed')
        h.passed(name)
    if not os.getenv('ARENA_AUTH_TEST_DSN'): R['limitations'].append('Dedicated PostgreSQL auth integration test not enabled; manual live auth already tested separately')
    if not os.getenv('IPL_OUTBOX_TEST_DATABASE_URL'): R['limitations'].append('Dedicated outbox database integration test not enabled')

def stats(values):
    if not values: return {'count':0}
    v=sorted(values); return {'count':len(v),'p50':round(statistics.median(v),2),'p95':round(v[math.ceil(.95*len(v))-1],2),'max':round(v[-1],2)}

def finish_report(args):
    h.summarize(); R['endurance']['background_read_ms']=stats([r['ms'] for r in R['reads']]); R['endurance']['read_by_endpoint']={p:stats([r['ms'] for r in R['reads'] if r['endpoint']==p]) for p in sorted({r['endpoint'] for r in R['reads']})}
    R['endurance']['resources_summary']={}
    reads=R['reads']; bids=R['bid_receipts']
    for key,rows in [('read_latency_trend',reads),('bid_latency_trend',bids)]:
        if len(rows)>=4:
            n=max(1,len(rows)//4); R['endurance'][key]={'first_quarter':stats([r['ms'] for r in rows[:n]]),'last_quarter':stats([r['ms'] for r in rows[-n:]])}
    if R['resources']:
        rows=R['resources']; R['endurance']['resources_summary']={'samples':len(rows),'first_rss_mib':rows[0]['rss_mib'],'last_rss_mib':rows[-1]['rss_mib'],'peak_rss_mib':max(r['rss_mib'] for r in rows),'peak_threads':max(r['threads'] for r in rows),'peak_fds':max(r['fds'] for r in rows),'peak_db_connections':max(r['db_connections'] for r in rows),'peak_db_active':max(r['db_active'] for r in rows),'cpu_pct_one_core':stats([r['cpu_pct_one_core'] for r in rows if 'cpu_pct_one_core' in r])}
    # Proposed local release budgets, not contractual production capacity.
    budgets={'bid_p95_ms':250,'read_p95_ms':500}
    R['endurance']['local_budgets']=budgets
    if not R['failures']:
        if R.get('bid_latency_ms',{}).get('p95',float('inf'))>budgets['bid_p95_ms']: h.failure('Bid p95 exceeded local budget')
        if R['endurance']['background_read_ms'].get('p95',float('inf'))>budgets['read_p95_ms']: h.failure('Read p95 exceeded local budget')
        if len(R['resources'])<max(2,args.minutes*60//10): h.failure('Insufficient resource monitoring samples')
    R['result']='FAIL' if R['failures'] else 'PASS_WITH_LIMITATIONS' if R['limitations'] else 'PASS'
    args.report.parent.mkdir(parents=True,exist_ok=True)
    fd=os.open(args.report,os.O_WRONLY|os.O_CREAT|os.O_TRUNC,0o600)
    with os.fdopen(fd,'w') as out: json.dump(R,out,indent=2); out.write('\n')
    h.log(json.dumps({k:R[k] for k in ['result','rooms','bid_latency_ms','endurance','security','static_checks','cleanup','failures','limitations'] if k in R},indent=2)); h.log('Report: '+str(args.report))


def main():
    ap=argparse.ArgumentParser(description=__doc__); ap.add_argument('--run',action='store_true'); ap.add_argument('--minutes',type=int,default=15,choices=range(5,31)); ap.add_argument('--read-interval',type=float,default=1.5); ap.add_argument('--report',type=Path,default=Path('/tmp/arena-f118-f119-report.json')); ap.add_argument('--repo',type=Path,default=Path.cwd()); args=ap.parse_args()
    if not args.run: ap.error('Use --run to explicitly create disposable test records on localhost')
    if args.read_interval<.5: ap.error('Read interval must be at least 0.5 seconds')
    repo=args.repo.resolve(); h.require((repo/'go.mod').is_file() and (repo/'frontend-arena/package.json').is_file(),'Run from Arena repository')
    os.environ['NO_PROXY']=os.environ['no_proxy']='localhost,127.0.0.1'; os.umask(0o077)
    tag='f118_'+uuid.uuid4().hex[:10]; R['run_id']=tag; R['test_users']=[]; R['endurance']['requested_minutes']=args.minutes
    R['limitations'].extend(['Local disposable rooms in existing development database; not a separate database/host or production capacity proof','No destructive recovery operations: Discord outage and core restart must be tested separately in isolated environment','Production HTTPS/cookies, reverse proxy, real Discord ACLs, full dependency/history audit and browser/accessibility review remain outside this runner','Real Google/SMTP flows and token expiry/reuse not exercised here; no external emails or OAuth requests sent','No formal penetration test; unverified normal registration email ownership remains a production design concern'])
    logdir=args.report.parent/(tag+'-logs'); logdir.mkdir(mode=0o700,parents=True)
    clients=[]; rooms=[]; mon=None
    try:
        h.Client('health').get('/health'); h.require(pg('SELECT current_database();')=='ipl_auction_arena','Unexpected PostgreSQL database')
        h.require(pg("SELECT count(*) FROM auctions WHERE status='ACTIVE';")=='0','Pause all existing ACTIVE auctions before running')
        pid=pid_at_port(); proc_sample(pid); h.passed('Local database, no active auctions, core process identified')
        check('working-tree credential exposure guard',lambda:secret_check(repo)); static_tests(repo,logdir)
        # Static tests may take time; verify again before creating rooms.
        h.require(pid_at_port()==pid and pg("SELECT count(*) FROM auctions WHERE status='ACTIVE';")=='0','Server or auction state changed during preflight')
        password=None
        for i in range(11):
            c,p=make_user(f'{tag}_{i+1:02d}'); clients.append(c); R['test_users'].append({'id':c.user['id'],'username':c.name}); h.log(f'Created disposable account {i+1}/11'); password=p
        auth_checks(clients[-1],password); del password
        barrier=threading.Barrier(2)
        rooms=[EnduranceRoom(tag+'_10',clients[:10],clients[-1],3,seconds=args.minutes*60,interval=args.read_interval,barrier=barrier),EnduranceRoom(tag+'_04',clients[:4],clients[-1],3,seconds=args.minutes*60,interval=args.read_interval,barrier=barrier)]
        for room in rooms: room.setup()
        # Server and PostgreSQL monitor must refer to the same actual local database.
        for room in rooms:
            rid=str(uuid.UUID(room.rid)); aid=str(uuid.UUID(room.aid))
            h.require(pg(f"SELECT count(*) FROM auctions WHERE id='{aid}' AND room_id='{rid}';")=='1','Core is not using the monitored local database')
        mon=threading.Thread(target=monitor,args=(pid,),daemon=True); mon.start()
        def run_room(room):
            try: room.exercise()
            except Exception as e: h.failure(room.label+': '+type(e).__name__+': '+str(e)); STOP.set(); barrier.abort()
            finally: room.cleanup()
        h.parallel(run_room,rooms); STOP.set(); mon.join(timeout=10)
        if not R['failures']:
            h.require(min(r.finished_at for r in rooms)-max(r.active_at for r in rooms)>=args.minutes*60,'Insufficient concurrent active overlap')
            check('ten-room-only member denied four-room resources',lambda:[clients[9].call(p,expected=(403,404)) for p in [f'/rooms/{rooms[1].rid}/participants',f'/auctions/{rooms[1].aid}/bids']])
            check('logout invalidates existing WebSocket and replayed cookie',lambda:revoked_socket(rooms[0]))
    except KeyboardInterrupt: h.failure('Interrupted by operator')
    except Exception as e: h.failure(type(e).__name__+': '+str(e))
    finally:
        STOP.set()
        if mon: mon.join(timeout=10)
        for room in rooms:
            if room.info.get('final_status') is None: room.cleanup()
        for c in clients:
            if c.user:
                try: c.post('/auth/logout',{})
                except Exception: h.failure('Disposable session logout failed: '+c.name)
        finish_report(args)
        h.log('Detailed static test logs: '+str(logdir))
    return 1 if R['failures'] else 0

if __name__=='__main__': raise SystemExit(main())
