#!/usr/bin/env python3
"""Compare exact workload labels, preserve correctness gates and flag noisy performance regressions."""
import argparse,json,pathlib,math,re,sys
from collections import defaultdict
SPECS={'quick':(30,'quick'),'heavy':(75,'quick'),'extreme':(150,'quick'),'endurance':(75,'full')}
KEYS=('background_read','duplicate_burst','rival_bid','skip','bid','GET room-players','GET auctions')
def normalize(r):
    if 'http_requests' in r:return r
    counts=r.get('http_status_counts',{});s=r.get('server_resources',[]);groups=defaultdict(list)
    for a in s:groups[a['pid']].append(a)
    cpu=wall=0.;peaks=[]
    for g in groups.values():
        g.sort(key=lambda a:a['time'])
        for x,y in zip(g,g[1:]):
            dt=y['time']-x['time'];dc=y['cpu_seconds']-x['cpu_seconds']
            if dt>0 and dc>=0:cpu+=dc;wall+=dt;peaks.append(100*dc/dt)
    return dict(r,http_requests=sum(counts.values()),http_5xx=sum(v for k,v in counts.items() if str(k).startswith('5')),peak_go_rss_mib=r.get('process_peak_rss_mib'),mean_go_cpu_percent_of_one_core=100*cpu/wall if wall else None,peak_sampled_go_cpu_percent_of_one_core=max(peaks,default=None),cpu_sample_count=len(s))
def finite(v):return isinstance(v,(int,float)) and not isinstance(v,bool) and math.isfinite(v) and v>=0
def checks(r,name):
    rate,mode=SPECS[name];e=[]
    for ok,msg in [(r.get('status')=='PASS','runner not PASS'),(r.get('error') is None,'runner error'),(r.get('mode')==mode,'wrong mode'),(r.get('requested_background_reads_per_second')==rate,'wrong target rate'),(r.get('http_5xx')==0,'HTTP 5xx or missing count'),(r.get('background_errors')==[],'background errors or missing field'),(r.get('ws_protocol_violations')==[],'WS violations or missing field'),(finite(r.get('http_requests')) and r['http_requests']>0,'missing HTTP requests')]:
        if not ok:e.append(msg)
    rooms=r.get('rooms',[])
    if sorted(len(x.get('users',[])) for x in rooms)!=[4,5,6]:e.append('wrong room/user topology')
    if len({u for x in rooms for u in x.get('users',[])})!=15:e.append('nonunique users')
    required=['lobby, franchise uniqueness','cross-room REST and WS access denied','live start, first reveal','16 concurrent REST duplicates','host authorization, pause','equal rival bids','real 15-second no-bid expiry','skip lock, one cancellation','highest bidder retained','server restart, host-only recovery','REST event replay:','10 database integrity checks']
    if mode=='full':required+=['all 543 main players settled','unsold nomination limits/dedup, mini-auction, completion and frozen results']
    for x in rooms:
        for needle in required:
            if not any(needle in v for v in x.get('checks',[])):e.append(f'room {x.get("label")}: missing {needle}')
    for k in KEYS:
        q=r.get('latency',{}).get(k,{})
        if not finite(q.get('p95_ms')) or not finite(q.get('count')) or q['count']<=0:e.append(f'missing latency: {k}')
    if not finite(r.get('peak_go_rss_mib')) or not finite(r.get('mean_go_cpu_percent_of_one_core')) or not finite(r.get('cpu_sample_count')) or r['cpu_sample_count']<2:e.append('missing resource samples')
    return e
def load(p):return json.loads(p.read_text())
def main():
    ap=argparse.ArgumentParser();ap.add_argument('--baseline',type=pathlib.Path,required=True);ap.add_argument('--batch',type=pathlib.Path,required=True);ap.add_argument('--require-telemetry',action='store_true');ap.add_argument('--report-name',default='comparison.md',choices=['comparison.md','comparison-vs-6f.md']);a=ap.parse_args();base=load(a.baseline);result={};errors=[];review=[];lines=['# 6H regression comparison',f'Baseline file: `{a.baseline.name}`.','','P95 in milliseconds. Target rates are not achieved-throughput measurements. Small samples are descriptive only.','','| Workload | Operation | Baseline P95 | Current P95 | Delta | Current count |','|---|---|---:|---:|---:|---:|']
    for name in SPECS:
        path=a.batch/name/'report.json'
        try:r=normalize(load(path));b=normalize(base[name])
        except (OSError,ValueError,KeyError,TypeError) as ex:errors.append(f'{name}: missing or invalid report');continue
        result[name]=r
        errors.extend(f'{name}: {s}' for s in checks(r,name));errors.extend(f'baseline {name}: {s}' for s in checks(b,name))
        if a.require_telemetry:
            try:
                m=load(a.batch/name/'telemetry.json');r['telemetry']=m
                for key in ('http','ws','actor','timer','db','outbox','feed_pull','feed_fresh','feed_fanout','socket_auth','timer_admission','feed_active'):
                    if m.get('seen',{}).get(key) is not True:errors.append(f'{name}: telemetry {key} missing')
            except (OSError,ValueError):errors.append(f'{name}: telemetry report missing')
        for k in KEYS:
            old=b.get('latency',{}).get(k,{});new=r.get('latency',{}).get(k,{})
            x,y=old.get('p95_ms'),new.get('p95_ms');n=new.get('count',0)
            if not finite(x) or not finite(y) or x==0:continue
            delta=100*(y/x-1);lines.append(f'| {name} | {k} | {x:.2f} | {y:.2f} | {delta:+.1f}% | {n} |')
            # Proposed local review budget, not a production SLA. Both absolute and relative increase required.
            if min(old.get('count',0),n)>=100 and y>x*1.30 and y-x>5:review.append(f'{name} {k}: P95 +{delta:.1f}% (+{y-x:.2f}ms)')
        x=b.get('peak_go_rss_mib');y=r.get('peak_go_rss_mib')
        if finite(x) and finite(y) and y>x*1.5 and y-x>10:review.append(f'{name}: peak RSS {x:.2f} -> {y:.2f} MiB')
    verdict='FAIL' if errors else 'REVIEW' if review else 'PASS';lines+=['',f'**Verdict: {verdict}**','','Correctness/telemetry failures:']+([f'- {s}' for s in errors] or ['- None'])+['','Performance review flags:']+([f'- {s}' for s in review] or ['- None'])+['','Resource comparison (Go process only):','','| Workload | RSS before/after (MiB) | CPU mean before/after (% one core) |','|---|---|---|']
    for name,r in result.items():
        b=base[name];lines.append(f'| {name} | {b.get("peak_go_rss_mib")} / {r.get("peak_go_rss_mib")} | {b.get("mean_go_cpu_percent_of_one_core")} / {r.get("mean_go_cpu_percent_of_one_core")} |')
    lines+=['','A single run cannot establish statistical significance. Re-run flagged workloads on comparable hardware. Compare 6G-only baseline separately to isolate 6H overhead.']
    (a.batch/('combined-results.json' if a.report_name=='comparison.md' else 'combined-results-vs-6f.json')).write_text(json.dumps(result,indent=2)+'\n');(a.batch/a.report_name).write_text('\n'.join(lines)+'\n');print('\n'.join(lines));return 1 if errors else 3 if review else 0
if __name__=='__main__':sys.exit(main())
