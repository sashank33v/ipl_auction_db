"""Local browser contract fixture; not a real Go backend integration test."""
import json, datetime, subprocess, time, pathlib
from playwright.sync_api import sync_playwright
ROOT=pathlib.Path(__file__).resolve().parents[1]
proc=subprocess.Popen(['python','-m','http.server','3000','--bind','127.0.0.1','--directory',str(ROOT)],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
try:
 time.sleep(.5)
 with sync_playwright() as p:
  browser=p.chromium.launch(executable_path='/usr/bin/chromium',args=['--no-sandbox','--no-proxy-server'])
  page=browser.new_page(viewport={'width':1440,'height':900}); errors=[]; page.on('pageerror',lambda e:errors.append(str(e)))
  user={'id':'u1','username':'Owner','email':'owner@example.test'}; room={'id':'r1','room_code':'ABCDEF123456','name':'Owners Table','status':'ACTIVE','host_user_id':'u1','max_participants':4}
  members=[{'id':f'm{i}','user_id':f'u{i}','connection_status':'CONNECTED'} for i in range(1,5)]
  teams=[{'id':f't{i}','participant_id':f'm{i}','franchise_code':c,'franchise_name':n,'remaining_purse':'120.00'} for i,(c,n) in enumerate([('PBKS','Punjab Kings'),('MI','Mumbai Indians'),('CSK','Chennai Super Kings'),('RCB','Royal Challengers Bengaluru')],1)]
  players=[{'id':'rp1','player_id':'p1','full_name':'Cameron Green','base_price':'2.00','auction_category':'CAPPED_ALL_ROUNDER','auction_sequence':37,'status':'IN_AUCTION','profile_image_url':''},{'id':'rp2','player_id':'p2','full_name':'Sam Curran','base_price':'2.00','auction_category':'CAPPED_ALL_ROUNDER','auction_sequence':38,'status':'AVAILABLE','profile_image_url':''}]
  master=[{'id':'p1','full_name':'Cameron Green','country':'Australia','role':'All Rounder','is_overseas':True},{'id':'p2','full_name':'Sam Curran','country':'England','role':'All Rounder','is_overseas':True}]
  a={'id':'a1','room_id':'r1','status':'ACTIVE','current_player_id':'rp1','current_bid':'8.40','current_bidder_team_id':'t2','round_type':'MAIN','current_round_number':1}
  bids=[{'team_id':'t2','room_player_id':'rp1','bid_amount':'8.40','created_at':'2026-12-04T00:00:00Z'}]; received=[]; sequence=[20]
  def now():return datetime.datetime.now(datetime.timezone.utc)
  def snap(ws):
   t=now();a['timer_deadline_at']=(t+datetime.timedelta(seconds=7)).isoformat();ws.send(json.dumps({'type':'AUCTION_STATE','auction_id':'a1','sequence':sequence[0],'payload':{'sequence':sequence[0],'auction':a,'room_status':'ACTIVE','server_time':t.isoformat(),'minimum_next_bid':'8.90' if a['current_bid']=='8.65' else '8.65','current_room_player':players[0],'current_player':master[0],'teams':teams,'participants':members,'squads':[],'skip_votes':{'room_player_id':'rp1','round_number':1,'vote_count':0,'required_votes':3,'members':[{'participant_id':'m1','voted':False,'cancel_used':False}]}}}))
  def ws_handler(ws):
   def msg(raw):
    m=json.loads(raw);received.append(m)
    if m['type']=='BID_PLACE':
     pay=m['payload'];assert pay['room_player_id']=='rp1' and pay['bid_amount']=='8.65' and pay['request_id'];a.update(current_bid='8.65',current_bidder_team_id='t1');sequence[0]+=1;ws.send(json.dumps({'type':'BID_RESULT','auction_id':'a1','payload':{'request_id':pay['request_id'],'accepted':True,'bid':pay}}));snap(ws)
    elif m['type']=='REQUEST_SNAPSHOT':snap(ws)
   ws.on_message(msg);snap(ws)
  page.route_web_socket('ws://localhost:8888/ws/auctions/a1',ws_handler)
  paths={'/auth/me':user,'/rooms/':{'rooms':[room]},'/rooms/r1':{'room':room},'/rooms/r1/participants':{'participants':members},'/rooms/r1/teams':{'teams':teams},'/rooms/r1/players':players,'/players/':{'players':master},'/rooms/r1/squads':[],'/rooms/r1/auction':a,'/auctions/a1/bids':bids}
  def route(r):
   path=r.request.url.split(':8888',1)[1];headers={'access-control-allow-origin':'https://arena.test','access-control-allow-credentials':'true','access-control-allow-headers':'content-type','access-control-allow-methods':'GET,POST,OPTIONS'}
   r.fulfill(status=200 if path in paths else 404,headers=headers,json=paths.get(path,{'message':'Not found'}))
  page.route('http://localhost:8888/**',route)
  import mimetypes
  def static(r):
   name=r.request.url.removeprefix('https://arena.test/') or 'index.html'; f=ROOT/name
   if f.is_file(): r.fulfill(status=200,content_type=mimetypes.guess_type(f)[0] or 'application/octet-stream',body=f.read_bytes())
   else: r.fulfill(status=404,body='missing')
  page.route('https://arena.test/**',static)
  page.goto('https://arena.test/');page.get_by_role('button',name='Enter room').click();page.get_by_text('SYNCHRONIZING').wait_for(state='hidden');page.get_by_text('Cameron Green',exact=True).wait_for();page.wait_for_timeout(300)
  page.screenshot(path=str(ROOT.parent/'phase1-desktop.png'),full_page=True)
  assert page.get_by_role('button',name='RAISE BID ₹8.65 Cr').is_enabled()
  page.get_by_role('button',name='RAISE BID ₹8.65 Cr').click();page.get_by_role('button',name='YOU ARE LEADING ₹8.90 Cr').wait_for();assert len([m for m in received if m['type']=='BID_PLACE'])==1
  assert page.get_by_role('button',name='YOU ARE LEADING ₹8.90 Cr').is_disabled()
  page.get_by_role('button',name='War Room').click();page.get_by_text('Private franchise headquarters').wait_for();page.get_by_text('No confirmed purchases yet.').wait_for()
  page.get_by_role('button',name='Live Auction',exact=True).click();page.set_viewport_size({'width':390,'height':844});page.wait_for_timeout(300);page.screenshot(path=str(ROOT.parent/'phase1-mobile.png'),full_page=True)
  assert page.evaluate('document.documentElement.scrollWidth <= innerWidth')
  assert not errors,errors
  print('PASS: auth restoration, room read, WS snapshot, exact server minimum bid, one command, accepted result, no optimistic squad purchase, War Room, mobile width; no page errors')
  browser.close()
finally:proc.terminate();proc.wait()
