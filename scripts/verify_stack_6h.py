#!/usr/bin/env python3
"""Check provisioned dashboard, both data sources, alert rules and actual test telemetry."""
import base64,json,pathlib,sys,time,urllib.parse,urllib.request
root=pathlib.Path(__file__).resolve().parents[1];batch=pathlib.Path(sys.argv[1]);start=float((batch/'start_epoch.txt').read_text());password=(root/'monitoring/monitor/runtime/grafana-password').read_text().strip();auth='Basic '+base64.b64encode(('admin:'+password).encode()).decode();opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def get(base,path,params=None,grafana=False):
    url=base+path+('?' + urllib.parse.urlencode(params) if params else '')
    with opener.open(urllib.request.Request(url,headers={'Authorization':auth} if grafana else {}),timeout=10) as r:return r.read()
def j(*args,**kwargs):return json.loads(get(*args,**kwargs))
def check():
    prom='http://127.0.0.1:19090';graf='http://127.0.0.1:13000';loki='http://127.0.0.1:13100'
    get(prom,'/-/ready');get(loki,'/ready');get('http://127.0.0.1:19445','/-/ready');get(graf,'/api/health')
    dash=j(graf,'/api/dashboards/uid/arena-6h',grafana=True)['dashboard'];assert len(dash['panels'])==29,'dashboard panels missing'
    for uid in ('arena-prom','arena-loki'):assert j(graf,'/api/datasources/uid/'+uid,grafana=True)['uid']==uid
    rules=j(prom,'/api/v1/rules')['data']['groups'];assert any(g['name']=='arena-local' and len(g['rules'])>=8 for g in rules),'alert rules missing'
    for expr in ('up{job="arena"}','arena_ws_active','arena_db_collection_success','arena_feed_active','arena_feed_pull_duration_seconds_count','arena_socket_authorization_duration_seconds_count','arena_timer_admission_total','arena_feed_fresh_duration_seconds_count','arena_feed_notifications_total{outcome="queued"}'):
        response=j(prom,'/api/v1/query_range',{'query':expr,'start':start,'end':time.time(),'step':'5s'})
        assert any(float(v[1])>0 for series in response['data']['result'] for v in series['values']),f'no positive sample: {expr}'
    log=j(loki,'/loki/api/v1/query_range',{'query':'{job="arena-requests"}','start':str(int(start*1e9)),'end':str(time.time_ns()),'limit':5})
    assert any(s['values'] for s in log['data']['result']),'no Loki request logs in batch window'
    return {'status':'PASS','dashboard_panels':len(dash['panels']),'datasources':['arena-prom','arena-loki'],'prometheus_sample_check':True,'alert_rules':True,'loki_request_logs':True}
last=''
for _ in range(6):
    try:r=check();break
    except Exception as ex:last=type(ex).__name__+': '+str(ex);time.sleep(5)
else:r={'status':'FAIL','error':last}
# Error strings contain no auth header or DSN; do not print HTTP bodies.
(batch/'stack-verification.json').write_text(json.dumps(r,indent=2)+'\n');print(json.dumps(r,indent=2));sys.exit(0 if r['status']=='PASS' else 1)
