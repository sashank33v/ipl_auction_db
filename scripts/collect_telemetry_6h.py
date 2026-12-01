#!/usr/bin/env python3
"""Collect bounded scrape evidence until STOP exists. No request payloads or DB credentials."""
import json,pathlib,re,sys,time,urllib.request
out=pathlib.Path(sys.argv[1]);stop=pathlib.Path(sys.argv[2]);out.mkdir(parents=True,exist_ok=True);opener=urllib.request.build_opener(urllib.request.ProxyHandler({}));seen={k:False for k in ('http','ws','actor','timer','db','outbox','feed_pull','feed_fresh','feed_fanout','socket_auth','timer_admission','feed_active')};scrapes=0;max_ws=0
while not stop.exists():
    try:
        with opener.open('http://127.0.0.1:9464/metrics',timeout=3) as r:body=r.read(2_000_000).decode()
        scrapes+=1
        for key,pattern in {'http':r'^arena_http_request_duration_seconds_count\{.*?\} [1-9]\d*$', 'actor':r'^arena_actor_command_duration_seconds_count\{.*?\} [1-9]\d*$', 'timer':r'^arena_timer_advance_duration_seconds_count\{.*?\} [1-9]\d*$', 'db':r'^arena_db_collection_success 1$', 'outbox':r'^arena_outbox_pending [0-9]+$', 'feed_pull':r'^arena_feed_pull_duration_seconds_count\{.*?\} [1-9]\d*$', 'feed_fresh':r'^arena_feed_fresh_duration_seconds_count\{.*?\} [1-9]\d*$', 'feed_fanout':r'^arena_feed_notifications_total\{outcome="queued"\} [1-9]\d*$', 'socket_auth':r'^arena_socket_authorization_duration_seconds_count\{outcome="allowed"\} [1-9]\d*$', 'timer_admission':r'^arena_timer_admission_total\{outcome="accepted"\} [1-9]\d*$', 'feed_active':r'^arena_feed_active [1-9]\d*$'}.items():seen[key]|=bool(re.search(pattern,body,re.M))
        m=re.search(r'^arena_ws_active (\d+)$',body,re.M)
        if m:max_ws=max(max_ws,int(m.group(1)));seen['ws']|=max_ws>0
        # Keep one most recent successful scrape and one fully populated scrape.
        (out/'metrics-last.prom').write_text(body)
        if all(seen.values()) and m and int(m.group(1))>0:(out/'metrics-active.prom').write_text(body)
    except (OSError,ValueError):pass
    for _ in range(20):
        if stop.exists():break
        time.sleep(.25)
(out/'telemetry.json').write_text(json.dumps({'scrapes':scrapes,'seen':seen,'max_active_ws':max_ws},indent=2)+'\n')
