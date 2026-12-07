#!/usr/bin/env python3
"""ARENA F11.7 bounded live integration harness. Local development only.
Creates disposable users/rooms; no SQL, no production endpoints, no deletes.
Requires websocket-client. Reports only IDs, checks, and timings, never secrets.
"""
import argparse, concurrent.futures as cf, datetime as dt, http.cookiejar, json, math
import os, secrets, statistics, threading, time, urllib.error, urllib.request, uuid
from decimal import Decimal
from pathlib import Path

BASE = 'http://localhost:8888'
ORIGIN = 'http://localhost:3000'
FRANCHISES = 'MI CSK RCB KKR SRH RR DC PBKS LSG GT'.split()
CATEGORIES = 'MARQUEE CAPPED_BATTER CAPPED_BOWLER CAPPED_ALL_ROUNDER CAPPED_WICKETKEEPER UNCAPPED_BATTER UNCAPPED_BOWLER UNCAPPED_ALL_ROUNDER UNCAPPED_WICKETKEEPER ASSOCIATE_ALL_ROUNDER'.split()
LOCK = threading.Lock()
REPORT = {'checks': [], 'rooms': [], 'bid_receipts': [], 'cleanup': [], 'failures': []}


def log(msg):
    with LOCK:
        print(msg, flush=True)


def require(ok, msg):
    if not ok:
        raise AssertionError(msg)


def passed(msg):
    with LOCK:
        REPORT['checks'].append(msg)
        print('PASS:', msg, flush=True)


def failure(msg):
    with LOCK:
        REPORT['failures'].append(msg)
        print('FAIL:', msg, flush=True)


def money(x):
    return Decimal(str(x))


def wait_for(fn, description, timeout=25, interval=.10):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = fn()
        if value:
            return value
        time.sleep(interval)
    raise AssertionError('Timed out: ' + description)


def parallel(fn, items):
    items = list(items)
    with cf.ThreadPoolExecutor(max_workers=max(1, len(items))) as pool:
        return list(pool.map(fn, items))


class APIError(RuntimeError):
    def __init__(self, method, path, status):
        self.status = status
        super().__init__(f'{method} {path}: HTTP {status}')


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


class Client:
    def __init__(self, name):
        self.name = name
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(), urllib.request.HTTPCookieProcessor(self.jar))
        self.user = None

    def call(self, path, method='GET', body=None, expected=(200,), origin=ORIGIN, auth_retry=False):
        data = None if body is None else json.dumps(body).encode()
        headers = {'Origin': origin, 'Accept': 'application/json'}
        if data is not None:
            headers['Content-Type'] = 'application/json'
        attempts = 5 if auth_retry else 1
        for attempt in range(attempts):
            req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
            try:
                with self.opener.open(req, timeout=35) as res:
                    status, raw, response_headers = res.status, res.read(), res.headers
            except urllib.error.HTTPError as e:
                status, raw, response_headers = e.code, e.read(), e.headers
            if status == 429 and auth_retry and attempt + 1 < attempts:
                try:
                    delay = max(1, min(65, int(response_headers.get('Retry-After', '60')) + 1))
                except ValueError:
                    delay = 61
                log(f'Auth throttle: waiting {delay}s (normal server limit).')
                time.sleep(delay)
                continue
            if status not in expected:
                raise APIError(method, path, status)
            try:
                result = json.loads(raw)
            except (ValueError, UnicodeError):
                result = None
            return status, result
        raise AssertionError('Auth retry budget exhausted')

    def get(self, path):
        return self.call(path)[1]

    def post(self, path, body, expected=(200,)):
        return self.call(path, 'POST', body, expected)[1]

    def register(self):
        email = self.name + '@example.invalid'
        password = 'Arena-' + secrets.token_urlsafe(24)
        self.call('/auth/register', 'POST', {'username': self.name, 'email': email, 'password': password}, (201,), auth_retry=True)
        self.call('/auth/login', 'POST', {'email': email, 'password': password}, (200,), auth_retry=True)
        self.user = self.get('/auth/me')
        require(self.user['username'] == self.name and not self.user['is_admin'], 'Unexpected test user identity')

    def cookie(self):
        value = next((c.value for c in self.jar if c.name == 'ipl_session'), '')
        require(bool(value), 'Session cookie missing')
        return 'ipl_session=' + value


class Socket:
    def __init__(self, client, aid, rid):
        import websocket
        self.client, self.aid, self.rid = client, aid, rid
        self.cv = threading.Condition()
        self.stop = threading.Event()
        self.snapshot = None
        self.received = 0
        self.receipts = {}
        self.error = None
        self.events = 0
        self.ws = websocket.create_connection(BASE.replace('http:', 'ws:', 1) + '/ws/auctions/' + aid, origin=ORIGIN, cookie=client.cookie(), timeout=8, enable_multithread=True, http_no_proxy=['localhost', '127.0.0.1'])
        self.ws.settimeout(1)
        self.thread = threading.Thread(target=self.reader, daemon=True)
        self.thread.start()

    def reader(self):
        import websocket
        try:
            while not self.stop.is_set():
                try:
                    raw = self.ws.recv()
                except websocket.WebSocketTimeoutException:
                    continue
                if not raw:
                    raise RuntimeError('WebSocket closed')
                msg = json.loads(raw)
                require(msg.get('auction_id') == self.aid and msg.get('room_id') == self.rid, 'Cross-room WebSocket message')
                payload = msg.get('payload') or {}
                with self.cv:
                    typ = msg.get('type')
                    if typ == 'AUCTION_STATE':
                        require(payload['auction']['id'] == self.aid and payload['auction']['room_id'] == self.rid, 'Cross-room snapshot')
                        if self.snapshot:
                            require(payload['sequence'] >= self.snapshot['sequence'], 'Snapshot sequence regressed')
                        self.snapshot, self.received = payload, time.monotonic()
                    elif typ in ('BID_RESULT', 'BID_REJECTED'):
                        req = payload.get('request_id')
                        if req:
                            self.receipts[req] = (typ, payload, time.monotonic())
                    elif msg.get('event_id'):
                        self.events += 1
                    elif typ == 'ERROR':
                        raise AssertionError('Unexpected socket ERROR')
                    self.cv.notify_all()
        except Exception as e:
            if not self.stop.is_set():
                with self.cv:
                    self.error = str(e)
                    self.cv.notify_all()

    def check(self):
        if self.error:
            raise AssertionError(f'{self.client.name} socket: {self.error}')

    def state(self):
        with self.cv:
            self.check()
            return self.snapshot

    def remaining(self):
        with self.cv:
            self.check()
            if not self.snapshot or not self.snapshot['auction'].get('timer_deadline_at'):
                return 0
            def stamp(x):
                return dt.datetime.fromisoformat(x.replace('Z', '+00:00')).timestamp()
            return stamp(self.snapshot['auction']['timer_deadline_at']) - stamp(self.snapshot['server_time']) - (time.monotonic() - self.received)

    def send(self, data):
        self.check()
        self.ws.send(json.dumps(data))

    def receipt(self, req, timeout=12):
        end = time.monotonic() + timeout
        with self.cv:
            while req not in self.receipts:
                self.check()
                left = end - time.monotonic()
                if left <= 0:
                    raise AssertionError('Missing bid receipt: ' + req)
                self.cv.wait(left)
            return self.receipts.pop(req)

    def close(self):
        self.stop.set()
        try:
            self.ws.close(timeout=.5)
        finally:
            self.thread.join(timeout=2)


def assert_denied_ws(client, aid, origin, expected):
    import websocket
    try:
        conn = websocket.create_connection(BASE.replace('http:', 'ws:', 1) + '/ws/auctions/' + aid, origin=origin, cookie=client.cookie(), timeout=5, http_no_proxy=['localhost', '127.0.0.1'])
    except websocket.WebSocketBadStatusException as e:
        require(e.status_code in expected, f'Unexpected denial HTTP {e.status_code}')
    else:
        conn.close()
        raise AssertionError('Unauthorized WebSocket accepted')


class Room:
    def __init__(self, label, clients, outsider, lots):
        self.label, self.clients, self.host, self.outsider, self.lots = label, clients, clients[0], outsider, lots
        self.rid = self.aid = None
        self.sockets = []
        self.teams = {}
        self.last_lot = None
        self.started = False
        self.active_at = None
        self.finished_at = None
        self.info = {'name': label, 'owners': len(clients)}
        REPORT['rooms'].append(self.info)

    def setup(self):
        r = self.host.post('/rooms/', {'name': self.label, 'max_participants': len(self.clients)}, (201,))['room']
        self.rid = r['id']
        self.info['room_id'] = self.rid
        for i, c in enumerate(self.clients):
            c.post('/rooms/join', {'room_code': r['room_code']})
            if i == 1:
                c.call('/teams/', 'POST', {'room_id': self.rid, 'franchise_code': FRANCHISES[0]}, (400,409))
            team = c.post('/teams/', {'room_id': self.rid, 'franchise_code': FRANCHISES[i]}, (201,))['team']
            self.teams[c.user['id']] = team
        members = self.host.get(f'/rooms/{self.rid}/participants')['participants']
        require({m['user_id']:m.get('username') for m in members} == {c.user['id']:c.name for c in self.clients}, 'Participant identities missing or incorrect (F11.7A)')
        require(all('email' not in m and 'password_hash' not in m for m in members), 'Private identity fields leaked')
        teams = self.host.get(f'/rooms/{self.rid}/teams')['teams']
        require(len(teams) == len(self.clients) and len({t['franchise_code'] for t in teams}) == len(teams), 'Franchise uniqueness failed')
        passed(f'{self.label}: distinct owners, usernames, duplicate franchise denied')
        for path in [f'/rooms/{self.rid}/participants', f'/rooms/{self.rid}/teams', f'/rooms/{self.rid}/players', f'/rooms/{self.rid}/squads']:
            self.outsider.call(path, expected=(403,404))
        self.clients[1].call(f'/rooms/{self.rid}/auction/start','POST',{},(403,))
        self.host.post(f'/rooms/{self.rid}/players/queue', {'category_order': CATEGORIES, 'shuffle_categories': CATEGORIES})
        require(len(self.host.get(f'/rooms/{self.rid}/players')) == 543, 'Queue size not 543')
        self.aid = self.host.post(f'/rooms/{self.rid}/auction', {}, (201,))['id']
        self.info['auction_id'] = self.aid
        passed(f'{self.label}: room ACLs, host-only start, 543 queue')

    def start(self):
        self.host.post(f'/rooms/{self.rid}/auction/start', {})
        self.started = True
        self.active_at = time.monotonic()
        # Establish all independent sockets in parallel; retain partial connections for cleanup.
        def open_one(c):
            return Socket(c, self.aid, self.rid)
        with cf.ThreadPoolExecutor(max_workers=len(self.clients)) as pool:
            futures = [pool.submit(open_one,c) for c in self.clients]
            errors = []
            for f in futures:
                try:
                    self.sockets.append(f.result())
                except Exception as e:
                    errors.append(str(e))
            require(not errors, 'Socket connection failures: ' + '; '.join(errors))
        wait_for(lambda: all(s.state() for s in self.sockets), self.label+' initial snapshots')
        passed(f'{self.label}: {len(self.sockets)} independent live sockets')
        self.outsider.call(f'/auctions/{self.aid}/bids', expected=(403,404))
        assert_denied_ws(self.outsider,self.aid,ORIGIN,(403,))
        assert_denied_ws(self.host,self.aid,'http://invalid.example',(403,))
        self.clients[1].call(f'/auctions/{self.aid}/pause','POST',{},(403,))
        team = self.teams[self.host.user['id']]
        self.host.call(f'/rooms/{self.rid}/franchise','PUT',{'expected_team_id':team['id'],'expected_franchise_code':team['franchise_code'],'franchise_code':''},(409,))
        passed(f'{self.label}: outsider WS/REST, wrong origin, nonhost pause and locked franchise denied')

    def fresh_lot(self):
        def ready():
            states = [s.state() for s in self.sockets]
            if not all(states): return None
            first = states[0]
            lot = first.get('current_room_player') or {}
            lid = lot.get('id')
            if not lid or lid == self.last_lot or first['auction']['status'] != 'ACTIVE' or first['auction'].get('current_bidder_team_id'):
                return None
            if any((x.get('current_room_player') or {}).get('id') != lid or x['auction'].get('current_bidder_team_id') or x.get('minimum_next_bid') != first.get('minimum_next_bid') for x in states):
                return None
            if min(s.remaining() for s in self.sockets) < 4:
                return None
            require(bool(first.get('minimum_next_bid')), 'Missing opening price')
            require(money(first['minimum_next_bid']) == money(lot['base_price']), 'Opening price differs from base')
            return first
        p = wait_for(ready, self.label+' synchronized fresh nomination', 45)
        self.last_lot = p['current_room_player']['id']
        return p

    def race(self, p):
        lid = p['current_room_player']['id']; amount = p['minimum_next_bid']
        barrier = threading.Barrier(len(self.sockets), timeout=8)
        def submit(s):
            req = str(uuid.uuid4())
            payload = {'room_player_id':lid,'bid_amount':amount,'request_id':req}
            barrier.wait(); begin = time.monotonic()
            s.send({'type':'BID_PLACE','payload':payload})
            typ,data,stamp = s.receipt(req)
            ms = (stamp-begin)*1000
            accepted = typ == 'BID_RESULT' and data.get('accepted') is True
            with LOCK:
                REPORT['bid_receipts'].append({'room':self.label,'request_id':req,'accepted':accepted,'status':200 if accepted else data.get('status'),'ms':round(ms,3)})
            require(accepted or (typ=='BID_REJECTED' and data.get('status')==409), f'Unexpected bid outcome: {typ} status={data.get("status")}')
            return s, payload, data, accepted
        results = parallel(submit, self.sockets)
        winners = [r for r in results if r[3]]
        require(len(winners)==1, f'Expected exactly 1 accepted opening bid, got {len(winners)}')
        s,payload,data,_ = winners[0]; bid = data['bid']
        require(bid['request_id']==payload['request_id'] and bid['room_player_id']==lid and bid['team_id']==self.teams[s.client.user['id']]['id'] and money(bid['bid_amount'])==money(amount), 'Wrong bid identity or amount')
        # Verify every connection converges to the same committed leader before settlement.
        def converged():
            states=[x.state() for x in self.sockets]
            return all(x and x['auction'].get('current_bidder_team_id')==bid['team_id'] and x['auction'].get('current_bid') is not None and money(x['auction']['current_bid'])==money(amount) and (x.get('current_room_player') or {}).get('id')==lid for x in states)
        wait_for(converged,self.label+' confirmed leader convergence',5,.04)
        # Reuse winning request ID, never a fresh ID for an uncertain retry.
        s.send({'type':'BID_PLACE','payload':payload})
        typ,again,_=s.receipt(payload['request_id'])
        require(typ=='BID_RESULT' and again.get('accepted') is True and again['bid']['id']==bid['id'],'Idempotent retry changed outcome')
        persisted=s.client.get(f'/auctions/{self.aid}/bids/request/{payload["request_id"]}')
        require(persisted['id']==bid['id'],'Persisted bid does not match receipt')
        passed(f'{self.label}: {len(results)} simultaneous bids, 1 winner, {len(results)-1} rule rejections, synchronized leader, idempotent replay')
        return bid

    def raise_bid(self,p,previous):
        # A different owner submits the server-provided next minimum, never a client guess.
        lid=p['current_room_player']['id']
        rival=next(s for s in self.sockets if self.teams[s.client.user['id']]['id']!=previous['team_id'])
        def fresh():
            state=rival.state()
            return state if state and (state.get('current_room_player') or {}).get('id')==lid and state['auction'].get('current_bidder_team_id')==previous['team_id'] and state.get('minimum_next_bid') and rival.remaining()>1.5 else None
        state=wait_for(fresh,self.label+' fresh next minimum',3,.04)
        amount=state['minimum_next_bid']; require(money(amount)>money(previous['bid_amount']),'Next price not greater than opening bid')
        req=str(uuid.uuid4()); begin=time.monotonic()
        rival.send({'type':'BID_PLACE','payload':{'room_player_id':lid,'bid_amount':amount,'request_id':req}})
        typ,result,stamp=rival.receipt(req)
        accepted=typ=='BID_RESULT' and result.get('accepted') is True
        with LOCK:
            REPORT['bid_receipts'].append({'room':self.label,'request_id':req,'accepted':accepted,'status':200 if accepted else result.get('status'),'ms':round((stamp-begin)*1000,3)})
        require(accepted,'Valid next-minimum bid rejected')
        bid=result['bid']
        require(bid['request_id']==req and bid['team_id']==self.teams[rival.client.user['id']]['id'] and bid['room_player_id']==lid and money(bid['bid_amount'])==money(amount),'Raised bid receipt incorrect')
        def converged():
            states=[s.state() for s in self.sockets]
            return all(x and x['auction'].get('current_bidder_team_id')==bid['team_id'] and x['auction'].get('current_bid') is not None and money(x['auction']['current_bid'])==money(amount) and (x.get('current_room_player') or {}).get('id')==lid for x in states)
        wait_for(converged,self.label+' raised bid convergence',5,.04)
        passed(f'{self.label}: rival next-minimum bid accepted and leader synchronized')
        return bid

    def settle(self,p,bid,expected_bids):
        lid=p['current_room_player']['id']; target='SOLD' if bid else 'UNSOLD'
        def settled():
            states=[s.state() for s in self.sockets]
            if not all(states): return False
            # Wait for a later snapshot where the current lot has moved away.
            return all((x.get('current_room_player') or {}).get('id')!=lid for x in states)
        wait_for(settled,self.label+' next authoritative nomination',35)
        row=self.host.get('/room-players/'+lid)
        require(row['status']==target, f'Expected {target}, got {row["status"]}')
        history=self.host.get(f'/auctions/{self.aid}/bids') or []
        require(sum(x['room_player_id']==lid for x in history)==expected_bids, 'Duplicate or unexpected persisted bid')
        squads=self.host.get(f'/rooms/{self.rid}/squads') or []
        teams=self.host.get(f'/rooms/{self.rid}/teams')['teams']
        purchases=[x for x in squads if x['room_player_id']==lid]
        require(len(purchases)==(1 if bid else 0), 'Wrong number of squad purchases')
        if bid:
            require(purchases[0]['team_id']==bid['team_id'] and money(purchases[0]['purchase_price'])==money(bid['bid_amount']), 'Wrong squad owner or price')
        for team in teams:
            spent=sum((money(x['purchase_price']) for x in squads if x['team_id']==team['id']),Decimal(0))
            require(money(team['remaining_purse'])==Decimal('120')-spent, 'Purse/squad accounting mismatch')
        passed(f'{self.label}: {target} persisted; bid count, squad and all purses exact')

    def reconnect(self):
        victim=self.sockets[-1]; c=victim.client
        victim.close()
        def status(expected):
            members=self.host.get(f'/rooms/{self.rid}/participants')['participants']
            return any(m['user_id']==c.user['id'] and m['connection_status']==expected for m in members)
        wait_for(lambda:status('DISCONNECTED'),self.label+' disconnected presence',8,.25)
        fresh=Socket(c,self.aid,self.rid); self.sockets[-1]=fresh
        wait_for(lambda:fresh.state(),self.label+' reconnect snapshot',12)
        wait_for(lambda:status('CONNECTED'),self.label+' connected presence',8,.25)
        # Snapshot after explicit refresh must converge with the host's current sequence and lot.
        fresh.send({'type':'REQUEST_SNAPSHOT'})
        def same():
            a=self.sockets[0].state(); b=fresh.state()
            return a and b and a['sequence']==b['sequence'] and a['auction'].get('current_player_id')==b['auction'].get('current_player_id')
        wait_for(same,self.label+' reconnect convergence',8)
        passed(f'{self.label}: disconnect, reconnect, fresh snapshot and presence')

    def exercise(self):
        self.start()
        for i in range(self.lots):
            p=self.fresh_lot()
            bid=None if i==1 else self.race(p)
            expected_bids=1 if bid else 0
            if i==2:
                bid=self.raise_bid(p,bid); expected_bids=2
            self.settle(p,bid,expected_bids)
            if i==0:
                self.reconnect()

    def cleanup(self):
        temporary=None
        self.finished_at=time.monotonic()
        try:
            if self.aid:
                state=self.host.get('/auctions/'+self.aid)
                if state['status']=='ACTIVE':
                    host_socket=next((s for s in self.sockets if s.client is self.host and not s.error and not s.stop.is_set()),None)
                    if host_socket is None:
                        temporary=Socket(self.host,self.aid,self.rid)
                        wait_for(lambda:temporary.state(), 'cleanup host presence', 10)
                    # The server can legitimately reject pause at the exact deadline.
                    def pause_test_room():
                        code,_=self.host.call('/auctions/'+self.aid+'/pause','POST',{},(200,409))
                        state=self.host.get('/auctions/'+self.aid)
                        return state if state['status']=='PAUSED' else None
                    state=wait_for(pause_test_room,'pause disposable auction',12,.25)
                status=state['status']
            else:
                status='WAITING/no auction'
            self.info['final_status']=status
            REPORT['cleanup'].append({'room':self.label,'status':status})
            log(f'CLEANUP {self.label}: {status} (records retained)')
        except Exception as e:
            failure(f'{self.label}: cleanup failed, manually inspect/pause ONLY auction {self.aid}: {e}')
        finally:
            for s in ([temporary] if temporary else [])+self.sockets:
                try: s.close()
                except Exception: failure(f'{self.label}: socket cleanup failed')


def summarize():
    vals=sorted(x['ms'] for x in REPORT['bid_receipts'])
    if vals:
        REPORT['bid_latency_ms']={'count':len(vals),'accepted':sum(x['accepted'] for x in REPORT['bid_receipts']),'expected_rejections':sum(not x['accepted'] and x['status']==409 for x in REPORT['bid_receipts']),'p50':statistics.median(vals),'p95':vals[math.ceil(len(vals)*.95)-1],'max':max(vals)}
    REPORT['result']='FAIL' if REPORT['failures'] else 'PASS'
    return REPORT


def main():
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--run',action='store_true',help='Explicitly allow local test account and room creation')
    ap.add_argument('--lots',type=int,default=3,choices=range(2,11),help='Lots per room (one UNSOLD, remaining SOLD)')
    ap.add_argument('--single-room',action='store_true',help='Only test ten-user room')
    ap.add_argument('--report',type=Path,default=Path('arena-f117-report.json'))
    args=ap.parse_args()
    if not args.run: ap.error('Read the instructions; use --run to create disposable records on localhost:8888.')
    try: import websocket
    except ImportError: ap.error('Install websocket-client in a virtual environment first.')
    os.environ['NO_PROXY']='localhost,127.0.0.1'; os.environ['no_proxy']=os.environ['NO_PROXY']
    tag='f117_'+uuid.uuid4().hex[:10]
    REPORT['run_id']=tag
    REPORT['test_users']=[]
    clients=[]; rooms=[]
    log('Local integration only: new test accounts/rooms, never existing room IDs. No automatic deletion.')
    try:
        Client('health').get('/health')
        Client('anonymous').call('/auth/me',expected=(401,))
        passed('Healthy local backend; anonymous authentication denied')
        for i in range(11):
            c=Client(f'{tag}_{i+1:02d}'); clients.append(c); c.register()
            REPORT['test_users'].append({'user_id':c.user['id'],'username':c.name})
            log(f'Created and authenticated disposable user {i+1}/11')
        passed('11 distinct non-admin test accounts authenticated')
        rooms.append(Room(tag+'_10',clients[:10],clients[10],args.lots))
        if not args.single_room:
            # Same four test accounts may independently occupy two different rooms.
            rooms.append(Room(tag+'_04',clients[:4],clients[10],args.lots))
        for room in rooms: room.setup()
        # Start the two tests concurrently and pause each at its own completion.
        def run_room(room):
            try: room.exercise()
            except Exception as e: failure(f'{room.label}: {type(e).__name__}: {e}')
            finally: room.cleanup()
        parallel(run_room,rooms)
        if len(rooms)==2 and not REPORT['failures']:
            overlap=min(r.finished_at for r in rooms)-max(r.active_at for r in rooms)
            require(overlap>0,'No simultaneous active room interval')
            REPORT['concurrent_active_seconds']=round(overlap,3)
            passed('Concurrent two-room workloads completed with room-isolated snapshots and accounting')
    except KeyboardInterrupt:
        failure('Interrupted by operator')
        for r in rooms:
            if r.info.get('final_status') is None: r.cleanup()
    except Exception as e:
        failure(f'{type(e).__name__}: {e}')
        for r in rooms:
            if r.info.get('final_status') is None: r.cleanup()
    finally:
        for c in clients:
            if c.user:
                try: c.post('/auth/logout',{})
                except Exception: failure('Disposable session logout failed: '+c.name)
        report=summarize()
        args.report.parent.mkdir(parents=True,exist_ok=True)
        # Never record cookies, emails, passwords, or private server credentials.
        with args.report.open('w',encoding='utf-8') as out:
            json.dump(report,out,indent=2); out.write('\n')
        log(json.dumps({k:v for k,v in report.items() if k in ('result','rooms','bid_latency_ms','failures','cleanup')},indent=2))
        log('Report: '+str(args.report.resolve()))
        log('Scope: bounded API/WS test only. Not browser UX, Discord outage, restart recovery or endurance sign-off.')
    return int(report['result']!='PASS')


if __name__=='__main__':
    raise SystemExit(main())
