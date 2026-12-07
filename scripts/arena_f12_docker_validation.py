#!/usr/bin/env python3
"""Bounded Docker gateway integration gate. Fixed localhost:13000 only.
Creates five disposable users and one room in verified arena-f12-local Docker DB.
Never calls a cloud provider, restarts a service, deletes rows or edits credentials.
Requires scripts/arena_f117_integration.py and websocket-client; optional Playwright.
"""
import argparse
import hashlib
import json
import os
import secrets
from pathlib import Path
import subprocess
import threading
import time
import urllib.request
import uuid

import arena_f117_integration as h

ROOT = Path(__file__).resolve().parents[1]
BASE = 'http://localhost:13000'
PROJECT = 'arena-f12-local'
SERVICES = ('gateway', 'core', 'ai', 'postgres')
NAMES = [f'{PROJECT}-{s}-1' for s in SERVICES]
WRAPPER = ROOT / 'deploy/docker/arena.sh'
LIMITATIONS = [
    'Four test owners, one outsider, three to ten lots; not production capacity or complete 543-lot/mini-auction testing.',
    'External Discord guild, Google OAuth callback, SMTP delivery, cloud AI and admin analytics are separate acceptance gates. No external provider calls.',
    'Browser gate optional; API and WebSocket checks do not establish complete UI usability.',
    'Docker resources are snapshots, not peak or cloud-quota guarantees. No restart/crash or endurance testing.',
    'Disposable accounts and paused rooms are retained for inspection. No deletion and no changes to original host application.'
]

def cmd(args, timeout=30):
    p = subprocess.run(args, cwd=ROOT, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, timeout=timeout)
    if p.returncode:
        # Do not echo stderr or expanded environment: it may contain private configuration.
        raise RuntimeError(f'{args[0]} command failed (exit {p.returncode}); inspect locally')
    return p.stdout.strip()

def inspect(name, fmt):
    return cmd(['docker','inspect','--format',fmt,name])

def sql(query):
    return cmd(['bash',str(WRAPPER),'exec','-T','postgres','psql','-XAt','-v','ON_ERROR_STOP=1','-U','postgres','-d','arena_docker','-c',query])

def preflight():
    h.require(WRAPPER.is_file(), 'Docker foundation wrapper missing')
    for service,name in zip(SERVICES,NAMES):
        h.require(inspect(name,'{{index .Config.Labels "com.docker.compose.project"}}')==PROJECT,'Wrong Compose project')
        h.require(inspect(name,'{{index .Config.Labels "com.docker.compose.service"}}')==service,'Wrong Compose service')
        h.require(inspect(name,'{{.State.Running}}')=='true','Container not running: '+service)
        if service != 'gateway':
            h.require(inspect(name,'{{.State.Health.Status}}')=='healthy','Unhealthy container: '+service)
    ports=json.loads(inspect(NAMES[0],'{{json .NetworkSettings.Ports}}'))
    h.require(ports.get('8080/tcp')==[{'HostIp':'127.0.0.1','HostPort':'13000'}], 'Gateway is not the expected isolated loopback port')
    gateway_id=inspect(NAMES[0],'{{.Id}}')
    for name in NAMES[1:3]:
        h.require(inspect(name,'{{.HostConfig.NetworkMode}}')=='container:'+gateway_id,'Unexpected service network namespace')
    h.require(sql('SELECT current_database()')=='arena_docker','Wrong DB')
    h.require(sql("SELECT version::text||':'||dirty::text FROM schema_migrations")=='12:false','Unexpected migration state')
    h.require(sql('SELECT count(*) FROM players WHERE is_active AND is_auction_eligible')=='543','Wrong player catalogue')
    h.require(sql("SELECT EXISTS (SELECT 1 FROM pg_trigger t JOIN pg_proc p ON p.oid=t.tgfoid WHERE t.tgrelid='public.players'::regclass AND p.proname='protect_master_players' AND NOT t.tgisinternal AND t.tgenabled IN ('O','A'))")=='t','Master catalogue trigger missing')
    h.passed('Verified isolated Compose project, loopback gateway, healthy containers, database migration and 543 protected eligible players')

def get_bytes(path):
    op=urllib.request.build_opener(urllib.request.ProxyHandler({}),h.NoRedirect())
    with op.open(BASE+path,timeout=15) as resp:
        return resp.read(8*1024*1024+1), resp.headers

def static_gate():
    guest=h.Client('guest')
    guest.get('/health')
    guest.call('/auth/me',expected=(401,))
    for path in ('/.env','/metrics','/internal/discord6i/presence/00000000-0000-0000-0000-000000000000','/ai/not-allowed','/discord/not-allowed'):
        guest.call(path,expected=(404,))
    served,_=get_bytes('/src/config.js')
    h.require(b'API_ORIGIN = window.location.origin' in served,'Gateway is not using same origin')
    for path in ('index.html','src/app.js','styles.css'):
        data,_=get_bytes('/'+path)
        original=(ROOT/'frontend-arena'/path).read_bytes()
        h.require(hashlib.sha256(data).digest()==hashlib.sha256(original).digest(),'Stale Docker frontend: '+path)
    for path in ('/assets/players/virat-kohli.webp','/assets/portraits/stage-full-v2/virat-kohli.webp'):
        data,headers=get_bytes(path)
        h.require(headers.get_content_type()=='image/webp' and data[:4]==b'RIFF' and data[8:12]==b'WEBP','Invalid or missing player photo: '+path)
    opts=guest.get('/auth/options')
    h.require(isinstance(opts,dict) and all(isinstance(opts.get(k),bool) for k in ('google','reset','change')),'Invalid auth capability response')
    ai=guest.get('/ai/health')
    h.require(ai.get('status')=='healthy','AI not healthy')
    discord_status,_=guest.call('/discord/health',expected=(200,503))
    h.REPORT['capabilities']={'auth':opts,'ai_cloud_configured':ai.get('cloud_configured'),'discord_health_http':discord_status}
    h.passed('Gateway route restrictions, same-origin config, exact frontend file parity, player media and service capabilities')

def browser_gate():
    from playwright.sync_api import sync_playwright
    with sync_playwright() as p:
        browser=p.chromium.launch(headless=True)
        try:
            page=browser.new_page(viewport={'width':1440,'height':900})
            with page.expect_response(lambda r: r.url==BASE+'/auth/options' and r.status==200):
                page.goto(BASE+'/',wait_until='domcontentloaded')
            page.locator('[data-action="login"]').first.click(timeout=15000)
            login=page.locator('[data-form="login"]')
            login.wait_for(state='visible')
            h.require(login.locator('input[name="email"]').is_visible() and login.locator('input[name="password"]').is_visible(),'Login fields missing')
            opts=h.REPORT['capabilities']['auth']
            dialog=page.get_by_role('dialog').filter(has=login)
            h.require(dialog.locator('[data-action="auth-google"]').count()==int(opts['google']),'Google option visibility mismatch')
            h.require(dialog.locator('[data-action="auth-forgot"]').count()==int(opts['reset']),'Password reset option visibility mismatch')
            dialog.locator('[data-action="register"]').click()
            register=page.locator('[data-form="register"]')
            register.wait_for(state='visible')
            for field in ('username','email','password'):
                h.require(register.locator(f'input[name="{field}"]').is_visible(),'Missing registration field: '+field)
            page.locator('[data-action="login"]',has_text='Back to login').click()
            login.wait_for(state='visible')
        finally:
            browser.close()
    h.passed('Real Chromium login, capability visibility, create-account fields and return to login')

def chat(client,q,room='',expected=(200,),origin=BASE):
    return client.call('/ai/chat','POST',{'question':q,'room_id':room,'history':[],'cloud_consent':False},expected,origin=origin)

def ai_gate(room, outsider):
    guest=h.Client('guest-ai')
    _,out=chat(guest,'List all ARENA franchise names')
    h.require(out.get('source')=='local' and 'Gujarat Titans' in out.get('answer',''),'Guest AI facts failed')
    _,out=chat(room.host,'What is my username?')
    h.require(out.get('source')=='local' and room.host.name in out.get('answer',''),'AI account lookup failed')
    chat(guest,'Show my purse',room.rid,(403,))
    chat(outsider,'Show my purse',room.rid,(403,))
    chat(guest,'Auction timer',expected=(403,),origin='https://invalid.example')
    _,out=chat(room.host,'Analyse my current squad',room.rid)
    h.require(out.get('source')=='local' and room.teams[room.host.user['id']]['franchise_code'] in out.get('answer',''),'AI room context failed')
    h.passed('Local AI franchise list, authenticated username, room context and guest/outsider/wrong-origin denial')

def stats():
    lines=cmd(['docker','stats','--no-stream','--format','{{json .}}',*NAMES],timeout=20).splitlines()
    return [{k:row.get(k) for k in ('Name','CPUPerc','MemUsage','PIDs')} for row in map(json.loads,lines)]

def sample_loop(stop, samples, errors):
    while not stop.is_set():
        try: samples.append({'at':time.time(),'containers':stats()})
        except Exception as e: errors.append(type(e).__name__); return
        stop.wait(3)

def main():
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--run',action='store_true',help='Create disposable local test records')
    ap.add_argument('--lots',type=int,choices=range(3,11),default=3)
    ap.add_argument('--auth-only',action='store_true',help='Only diagnose fresh registration/login/logout against verified Docker DB')
    ap.add_argument('--browser',action='store_true',help='Also check login/signup in headless Chromium (requires playwright)')
    ap.add_argument('--report',type=Path,default=Path('/tmp/arena-f12-docker-report.json'))
    args=ap.parse_args()
    if not args.run: ap.error('Use --run after reading the scope; test records will be created')
    if not args.auth_only:
        try: import websocket
        except ImportError: ap.error('Install websocket-client into your existing test venv')
    if args.browser:
        try: import playwright.sync_api
        except ImportError: ap.error('Install playwright and its Chromium browser first, or omit --browser')
    os.environ['NO_PROXY']=os.environ['no_proxy']='localhost,127.0.0.1'
    h.BASE=h.ORIGIN=BASE
    original_call=h.Client.call
    # Original helper default Origin was bound to port 3000 at import time.
    def call(self,path,method='GET',body=None,expected=(200,),origin=None,auth_retry=False):
        return original_call(self,path,method,body,expected,BASE if origin is None else origin,auth_retry)
    h.Client.call=call
    tag='f12docker_'+uuid.uuid4().hex[:8]
    h.REPORT.update({'mode':'auth-only' if args.auth_only else 'multiplayer','run_id':tag,'target':BASE,'limitations':LIMITATIONS,'test_users':[],'browser':'NOT_RUN','resource_samples':[],'resource_sample_errors':[]})
    users=[];room=None;stop=threading.Event();sampler=None;verified=False
    try:
        preflight(); verified=True
        if args.auth_only:
            opts=h.Client('health').get('/auth/options')
            h.REPORT['capabilities']={'auth':opts}
        else:
            static_gate()
        if args.browser:
            browser_gate();h.REPORT['browser']='PASS'
        else: h.log('SKIP browser: use --browser to test the actual login/signup UI')
        h.REPORT['idle_resources']=stats()
        for i in range(1 if args.auth_only else 5):
            client=h.Client(f'{tag}_{i+1}');users.append(client)
            email=client.name+'@example.invalid'
            password='Arena-'+secrets.token_urlsafe(24)
            client.call('/auth/register','POST',{'username':client.name,'email':email,'password':password},(201,),auth_retry=True)
            h.passed(f'{client.name}: registration HTTP 201')
            if i==0:
                client.call('/auth/login','POST',{'email':email,'password':password+'wrong'},(401,),auth_retry=True)
                client.call('/auth/me',expected=(401,))
                h.passed('Wrong password correctly denied; no session created')
            client.call('/auth/login','POST',{'email':email,'password':password},(200,),auth_retry=True)
            client.user=client.get('/auth/me')
            h.require(client.user['username']==client.name and not client.user['is_admin'],'Wrong authenticated identity')
            client.cookie()
            h.passed(f'{client.name}: correct password HTTP 200; session identity verified')
            uid=str(uuid.UUID(client.user['id']))
            h.require(sql(f"SELECT count(*) FROM users WHERE id='{uid}'")=='1','New account not persisted in isolated Docker DB')
            h.REPORT['test_users'].append({'user_id':uid,'username':client.name})
            h.log(f'Authenticated disposable account {i+1}/{1 if args.auth_only else 5}')
        if args.auth_only:
            h.passed('Fresh Docker registration and login verified')
        else:
            h.passed('Five distinct registered non-admin accounts and sessions through Nginx')
            room=h.Room(tag,users[:4],users[4],args.lots)
            room.setup()
            aid=str(uuid.UUID(room.aid))
            h.require(sql(f"SELECT count(*) FROM auctions WHERE id='{aid}'")=='1','Auction not in isolated Docker DB')
            ai_gate(room,users[4])
            sampler=threading.Thread(target=sample_loop,args=(stop,h.REPORT['resource_samples'],h.REPORT['resource_sample_errors']),daemon=True);sampler.start()
            room.exercise()
            h.passed('Bounded Docker auction complete: simultaneous bids, next-minimum raise, SOLD/UNSOLD, exact accounting and reconnect')
    except KeyboardInterrupt: h.failure('Interrupted by operator')
    except Exception as e: h.failure(f'{type(e).__name__}: {e}')
    finally:
        stop.set()
        if sampler: sampler.join(timeout=25)
        if room and verified: room.cleanup()
        if verified:
            for client in users:
                if client.user:
                    try:
                        client.post('/auth/logout',{})
                        client.call('/auth/me',expected=(401,))
                        h.passed('Disposable session logout verified')
                    except Exception: h.failure('Disposable logout verification failed: '+client.name)
        report=h.summarize()
        if report.get('bid_latency_ms') and report['bid_latency_ms']['p95']>250:
            h.failure('Bid p95 exceeded local 250 ms test budget');report=h.summarize()
        if report['result']=='PASS' and not args.auth_only: report['result']='PASS_WITH_LIMITATIONS'
        args.report.parent.mkdir(parents=True,exist_ok=True)
        # Exclusive creation avoids overwriting existing reports or files.
        try:
            fd=os.open(args.report,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
            with os.fdopen(fd,'w') as f: json.dump(report,f,indent=2);f.write('\n')
        except FileExistsError:
            args.report=args.report.with_name(args.report.stem+'-'+tag+args.report.suffix)
            fd=os.open(args.report,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
            with os.fdopen(fd,'w') as f: json.dump(report,f,indent=2);f.write('\n')
        print(json.dumps({k:report.get(k) for k in ('result','browser','capabilities','rooms','bid_latency_ms','cleanup','failures','resource_sample_errors')},indent=2))
        print('Report:',args.report)
    return int(report['result']=='FAIL')

if __name__=='__main__':
    raise SystemExit(main())
