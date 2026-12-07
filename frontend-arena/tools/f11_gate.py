#!/usr/bin/env python3
"""Non-mutating F11 checks. No login, Discord mutations, auction writes, or restarts."""
import argparse, concurrent.futures, http.client, json, math, os, subprocess, sys, time, uuid
from pathlib import Path
ROOT=Path(__file__).resolve().parents[1]; REPO=ROOT.parent
p=argparse.ArgumentParser();p.add_argument('--live',action='store_true');p.add_argument('--load',action='store_true');p.add_argument('--room-id');p.add_argument('--backend',action='store_true');p.add_argument('--race',action='store_true');a=p.parse_args()
if a.room_id:
    try:uuid.UUID(a.room_id)
    except ValueError:p.error('room-id must be a UUID')
    if not a.live:p.error('--room-id requires --live')
failures=[]
def run(label,cmd,cwd):
    print('\nCHECK',label,flush=True)
    try:subprocess.run(cmd,cwd=cwd,check=True);print('PASS',label,flush=True)
    except (OSError,subprocess.CalledProcessError):failures.append(label);print('FAIL',label,flush=True)
def get(port,path,headers=None):
    t=time.monotonic();c=http.client.HTTPConnection('127.0.0.1',port,timeout=5)
    try:
        c.request('GET',path,headers=headers or {});r=c.getresponse();return r.status,r.read(1024*1024),1000*(time.monotonic()-t)
    finally:c.close()
def check(label,port,path,expected=200,headers=None,healthy=False):
    try:
        status,body,ms=get(port,path,headers);ok=status==expected and (not healthy or json.loads(body).get('status')=='healthy')
        print(f'{"PASS" if ok else "FAIL"} {label}: HTTP {status}, {ms:.1f} ms')
        if not ok:failures.append(label)
        return body if ok else None
    except (OSError,http.client.HTTPException,ValueError):failures.append(label);print('FAIL',label,': unavailable');return None
run('frontend syntax',['npm','run','check'],ROOT)
run('frontend regression',['npm','test'],ROOT)
for test in ('discord_proxy_test.py','oauth_proxy_test.py'):run(test,[sys.executable,str(ROOT/'tests'/test)],ROOT)
if a.backend or a.race:
    run('backend unit tests',['go','test','./backend/...'],REPO)
    run('backend vet',['go','vet','./backend/...'],REPO)
if a.race:run('Go race detector',['go','test','-race','./backend/...'],REPO)
if a.live or a.load:
    check('core health',8888,'/health',healthy=True);check('frontend',3000,'/index.html');check('companion health',8895,'/discord/health',healthy=True);check('proxy health',3000,'/discord/health',healthy=True)
    check('proxy blocks admin path',3000,'/discord/admin',404)
    if a.room_id:
        check('unauthenticated room denied',8895,'/discord/rooms/'+a.room_id,401)
        secret=os.environ.get('DISCORD_PRESENCE_SECRET','')
        if len(secret)>=32:
            check('authenticated loopback presence',8888,'/internal/discord6i/presence/'+a.room_id,headers={'Authorization':'Bearer '+secret})
        else:print('PENDING presence: matching secret must be exported privately; no secret printed')
    body=check('private companion metrics',8895,'/metrics')
    if body:
        values={}
        for line in body.decode(errors='replace').splitlines():
            if line.startswith('arena_discord_'):
                fields=line.split();
                if len(fields)==2:values[fields[0]]=fields[1]
        for key in ('gateway_ready','cycles_total','failures_total','event_failures_total','event_rate_limits_total','events_pending','last_success_unixtime'):
            print('METRIC',key,values.get('arena_discord_'+key,'not exposed'))
if a.load:
    print('\nBounded public GET smoke; 10 workers, 100 requests per endpoint. NOT auction/bid capacity.')
    for port,path in [(8888,'/health'),(3000,'/index.html'),(3000,'/discord/health')]:
        def sample(_):
            try:s,_,ms=get(port,path);return s,ms
            except (OSError,http.client.HTTPException):return 0,None
        start=time.monotonic()
        with concurrent.futures.ThreadPoolExecutor(max_workers=10) as ex:results=list(ex.map(sample,range(100)))
        elapsed=time.monotonic()-start;lat=sorted(ms for s,ms in results if s==200);bad=100-len(lat)
        pct=lambda n:round(lat[max(0,math.ceil(n*len(lat))-1)],2) if lat else None
        print(json.dumps(dict(port=port,path=path,requests=100,errors=bad,p50_ms=pct(.5),p95_ms=pct(.95),p99_ms=pct(.99),requests_per_second=round(100/elapsed,1))))
        if bad:failures.append(f'GET load {port}{path}')
print('\nMANUAL GATES STILL REQUIRED: real 4/10-user bids, ACLs, presence transitions, outage/recovery, isolated endurance, visual/keyboard review.')
print('FAIL:',', '.join(failures)) if failures else print('PASS: selected automated checks; NOT production sign-off')
sys.exit(bool(failures))
