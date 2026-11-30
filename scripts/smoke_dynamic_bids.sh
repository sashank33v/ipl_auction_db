#!/usr/bin/env bash
# Local disposable auction fixtures only. No existing auction is reused.
set -euo pipefail
: "${BASE:?set BASE}" "${TEST_DIR:?set TEST_DIR}"
[[ ${ALLOW_TEST_FIXTURE:-} == 1 ]] || { echo 'Local test fixture opt-in required' >&2; exit 1; }
BASE=${BASE%/}
[[ $BASE == http://localhost:* || $BASE == http://127.0.0.1:* ]] || exit 1
export BASE TEST_DIR ALLOW_TEST_FIXTURE DB_NAME=${DB_NAME:-ipl_auction_arena}
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
mode=${1:-unsold}
case $mode in
 main)
  bash scripts/smoke_queue_controls.sh | tee "$work/setup.log"
  room=$(awk '/^5B test room: /{print $4}' "$work/setup.log")
  auction=$(awk '/^5B test auction: /{print $4}' "$work/setup.log")
  ;;
 unsold)
  sed '/^mapfile -t players /q' scripts/smoke_unsold_nominations.sh > "$work/setup.sh"
  cat >> "$work/setup.sh" <<'SETUP'
[[ ${#players[@]} == 543 ]]
printf 'FIXTURE_ROOM=%s\nFIXTURE_AUCTION=%s\n' "$room" "$auction"
SETUP
  bash "$work/setup.sh" | tee "$work/setup.log"
  room=$(sed -n 's/^FIXTURE_ROOM=//p' "$work/setup.log")
  auction=$(sed -n 's/^FIXTURE_AUCTION=//p' "$work/setup.log")
  ;;
 *) echo 'usage: smoke_dynamic_bids.sh main|unsold' >&2; exit 1;;
esac
[[ $room =~ ^[0-9a-f-]{36}$ && $auction =~ ^[0-9a-f-]{36}$ ]]
# requests and websocket-client are already installed in the local smoke venv.
python3 - "$mode" "$room" "$auction" <<'PY'
import os, sys, time, uuid, json
from decimal import Decimal as D
from http.cookiejar import MozillaCookieJar
import requests
import websocket
mode, room, auction = sys.argv[1:]
base = os.environ['BASE']; folder = os.environ['TEST_DIR']
path = '/auctions/' + auction
sessions = {}; tokens = {}
for user in ('host','agent1','agent2','agent3'):
    jar=MozillaCookieJar(os.path.join(folder,user+'.cookie')); jar.load(ignore_discard=True)
    token=next(c.value for c in jar if c.name=='ipl_session'); tokens[user]=token
    s=requests.Session(); s.headers['Cookie']='ipl_session='+token; sessions[user]=s

def req(user, method, endpoint, status=200, body=None):
    r=sessions[user].request(method,base+endpoint,json=body,timeout=4)
    assert r.status_code==status, (user, endpoint, status, r.status_code, r.text)
    if status==200: return r.json()

def money(x): return format(x,'.2f')
def step(x): return D('.05') if x<1 else D('.10') if x<5 else D('.25')
players=req('host','GET','/rooms/'+room+'/players')
if mode=='unsold':
    player=next(p for p in players if p['status']=='UNSOLD' and D(p['base_price'])==D('.30'))
    req('host','POST',path+'/unsold/open')
    req('agent1','POST',path+'/unsold/nominate',body={'room_player_id':player['id']})
    req('host','POST',path+'/unsold/lock')
else:
    state=req('host','GET',path)
    assert state['status']=='PAUSED' and state['current_bid'] is None
    player=next(p for p in players if p['id']==state['current_player_id'])
pid=player['id']; opening=D(player['base_price'])
ws=websocket.create_connection(base.replace('http://','ws://',1)+'/ws/auctions/'+auction,cookie='ipl_session='+tokens['host'],suppress_origin=True,timeout=5)
try:
    req('host','POST',path+('/unsold/start' if mode=='unsold' else '/resume'))
    deadline=time.monotonic()+12
    while time.monotonic()<deadline:
        state=req('host','GET',path)
        if state['status']=='ACTIVE' and state['current_player_id']==pid: break
        time.sleep(.2)
    else: raise RuntimeError('reveal timeout')
    def bid(user, amount, status=200):
        req(user,'POST',path+'/bids',status,{'room_player_id':pid,'bid_amount':money(amount),'request_id':str(uuid.uuid4())})
        print('PASS',user,money(amount),status,flush=True)
    def snapshot(amount, minimum, increment):
        until=time.monotonic()+5
        while time.monotonic()<until:
            msg=json.loads(ws.recv())
            if msg['type']!='AUCTION_STATE': continue
            p=msg['payload']; a=p['auction']
            if a['current_player_id']==pid and a['status']=='ACTIVE' and (a['current_bid'] is None if amount is None else a['current_bid'] is not None and D(a['current_bid'])==amount):
                assert D(p['minimum_next_bid'])==minimum and D(p['bid_increment'])==increment, p
                print('PASS snapshot',amount,money(minimum),money(increment),flush=True); return
        raise RuntimeError('snapshot timeout')
    snapshot(None,opening,step(opening))
    bid('agent3',opening+D('.01'),409)
    bid('agent3',opening)
    snapshot(opening,opening+step(opening),step(opening))
    current=opening
    # Alternate bidders; reject one lakh below each live minimum.
    users=['agent2','agent3']; i=0
    def advance(target):
        global current,i
        user=users[i%2]; i+=1
        bid(user,current+step(current)-D('.01'),409)
        bid(user,target)
        current=target
        snapshot(current,current+step(current),step(current))
    if current<D('0.95'):
        advance(current+step(current))
        if current<D('0.95') and D('0.95')>=current+step(current): advance(D('0.95'))
    if current==D('0.95'): advance(D('1.00'))
    if current==D('1.00'): advance(D('1.10'))
    if current<D('2.00') and D('2.00')>=current+step(current): advance(D('2.00'))
    if D('4.90')>=current+step(current): advance(D('4.90'))
    if current==D('4.90'): advance(D('5.00'))
    advance(current+step(current))
    advance(D('6.03'))
    advance(D('6.28'))
    if mode=='main':
        req('host','POST',path+'/pause')
        print('MAIN fixture left PAUSED with bid 6.28')
    else:
        until=time.monotonic()+20
        while time.monotonic()<until:
            s=req('host','GET',path+'/unsold/rounds/2/state')
            if s['phase']=='COMPLETED':
                assert len(s['queue'])==1 and s['queue'][0]['outcome']=='SOLD'; break
            time.sleep(.5)
        else: raise RuntimeError('settlement timeout')
        print('UNSOLD fixture completed with SOLD')
    print('FINAL: DYNAMIC BID SMOKE PASSED',mode,room,auction)
finally:
    ws.close()
PY
