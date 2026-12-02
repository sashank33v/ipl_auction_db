#!/usr/bin/env bash
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
[[ $(git branch --show-current) == feature/6i-discord ]]
export DISCORD_ENV_FILE="$HOME/.arena-discord-live.env"
export DISCORD_DATABASE_URL="$(cat "$HOME/.arena-discord-p1.dsn")"
/tmp/arena-discord6i-p4 --p1-check
curl -fsS --max-time 5 http://127.0.0.1:8888/health; echo
curl -fsS --max-time 5 http://127.0.0.1:8895/discord/health; echo
# Counters are cumulative: a recovered HTTP 429 must not poison all future checks.
# Require two healthy observations in different cycles, with no new failures,
# fresh per-slot reconciliation, and no pending events. Keep failure history visible.
sudo -v
python3 - <<'PY_METRICS'
import time, subprocess, urllib.request
from urllib.error import URLError
url = 'http://127.0.0.1:8895/metrics'
sql = """SELECT count(*), count(*) FILTER (WHERE state IN ('READY','ARCHIVED') AND last_error IS NULL AND updated_at >= now() - interval '90 seconds') FROM discord6i_slots"""
required = ['cycles_total','failures_total','event_failures_total','events_pending','last_success_unixtime','media_uploads_total']
previous = None
last_notice = None
deadline = time.monotonic() + 240
while time.monotonic() < deadline:
    try:
        with urllib.request.urlopen(url, timeout=5) as r:
            raw = r.read().decode()
        m = {k.removeprefix('arena_discord_'): int(v) for k,v in (l.split() for l in raw.splitlines() if l.startswith('arena_discord_'))}
    except (OSError, ValueError, URLError) as e:
        previous = None
        print('Waiting for readable companion metrics:', type(e).__name__, flush=True)
        time.sleep(3)
        continue
    if any(k not in m for k in required):
        raise SystemExit('STOP: expected P4 metrics missing; verify companion binary')
    result = subprocess.run(['sudo','-n','-u','postgres','psql','-X','-A','-t','-v','ON_ERROR_STOP=1','-d','ipl_auction_discord_live_test','-c',sql], capture_output=True, text=True)
    if result.returncode:
        raise SystemExit('STOP: cannot read slot health: '+result.stderr.strip())
    total, healthy = map(int, result.stdout.strip().split('|'))
    cycles = m['cycles_total']
    failures = (m['failures_total'], m['event_failures_total'])
    fresh = 0 <= time.time() - m['last_success_unixtime'] <= 90
    good = total > 0 and healthy == total and fresh and m['events_pending'] == 0
    notice = (healthy,total,failures,m['events_pending'],fresh)
    if notice != last_notice:
        print(f'Reconciliation: {healthy}/{total} healthy slots; cumulative failures={failures[0]}, event failures={failures[1]}; pending={m["events_pending"]}; recent success={fresh}', flush=True)
        last_notice = notice
    if good:
        if previous and failures == previous[1] and cycles > previous[0] and m['last_success_unixtime'] > previous[2]:
            print('PASS: reconciliation recovered/stable; no new failures between healthy observations')
            print(raw, end='')
            break
        if previous is None or failures != previous[1] or cycles < previous[0]:
            previous = (cycles, failures, m['last_success_unixtime'])
    else:
        previous = None
    time.sleep(3)
else:
    raise SystemExit('STOP: reconciliation did not stabilise; inspect companion logs and slot health')
PY_METRICS
/tmp/arena-discord6i-p4 --p2-check
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d ipl_auction_discord_live_test <<'SQL'
BEGIN READ ONLY;
SELECT version,dirty FROM schema_migrations;
DO $$ BEGIN
IF (SELECT count(*) FROM schema_migrations WHERE version=12 AND NOT dirty)<>1 THEN RAISE EXCEPTION 'Unexpected migration state'; END IF;
IF NOT EXISTS(SELECT 1 FROM discord6i_slots) OR EXISTS(SELECT 1 FROM discord6i_slots WHERE state NOT IN ('READY','ARCHIVED') OR last_error IS NOT NULL OR updated_at < now() - interval '90 seconds') THEN RAISE EXCEPTION 'Discord slot reconciliation not currently healthy'; END IF;
IF EXISTS(SELECT 1 FROM discord6i_slots s JOIN auction_events e ON e.room_id=s.room_id LEFT JOIN discord6i_event_queue q ON q.generation=s.generation AND q.auction_id=e.auction_id AND q.sequence=e.sequence_number AND q.event_id=e.id WHERE s.state<>'CLEANING' AND (q.event_id IS NULL OR q.delivered_at IS NULL)) THEN RAISE EXCEPTION 'Missing or undelivered mapped event'; END IF;
IF EXISTS(SELECT 1 FROM discord6i_event_queue q LEFT JOIN discord6i_event_batches b ON b.generation=q.generation AND b.auction_id=q.auction_id AND q.sequence BETWEEN b.first_sequence AND b.last_sequence AND b.message_id IS NOT NULL WHERE q.delivered_at IS NOT NULL AND b.message_id IS NULL) THEN RAISE EXCEPTION 'Missing delivery acknowledgement'; END IF;
END $$;
SELECT s.slot,s.state,count(q.sequence) captured,count(q.delivered_at) delivered FROM discord6i_slots s LEFT JOIN discord6i_event_queue q ON q.generation=s.generation GROUP BY s.slot,s.state ORDER BY s.slot;
SELECT status,count(*) FROM auctions GROUP BY status;
COMMIT;
SQL
echo 'PASS: P1/P2 regression, logo/stadium media, no jersey attachments; no auction action.'
/tmp/arena-discord6i-p4 --p3-check
python3 - <<'PY_P4'
import time, urllib.request
url='http://127.0.0.1:8895/metrics'
actions=('live','queue','skip','battle','categories','records','category','spending','presence')
def metrics():
    with urllib.request.urlopen(url,timeout=5) as r:
        return {k:int(v) for k,v in (line.split() for line in r.read().decode().splitlines() if line.startswith('arena_discord_'))}
for _ in range(20):
    m=metrics()
    if m.get('arena_discord_gateway_ready')==1: break
    time.sleep(2)
else:
    raise SystemExit('STOP: Gateway not READY. Confirm Discord Developer Portal Interactions Endpoint URL is empty; inspect companion logs.')
keys={a:f'arena_discord_interaction_{a}_completed_total' for a in actions}
if not all(k in m for k in keys.values()):raise SystemExit('STOP: missing P4 action metrics')
base=m
print('\nPASS: Gateway ready. Now open the existing Discord room with your linked Arena account.\n',flush=True)
print('In #live-auction: click Auction snapshot, Upcoming pool, Smart Skip, Bid battle, Category progress, Top 10 sales, Spending, Presence; select one category in Top 5 sales by category.\nConfirm every reply is visible only to you (ephemeral). Do NOT resume auction.\nThe smoke script checks all nine live view action counters.',flush=True)
last=None
deadline=time.monotonic()+360
while time.monotonic()<deadline:
    m=metrics()
    done=[a for a,k in keys.items() if m[k]>base[k]]
    if done!=last:
        print('P4 completed views:',', '.join(done) or 'none',f'({len(done)}/9)',flush=True);last=done
    if m['arena_discord_interactions_failures_total']!=base['arena_discord_interactions_failures_total']:
        raise SystemExit('STOP: interaction delivery failure during live click test. Inspect companion logs/Discord response.')
    if m['arena_discord_interactions_busy_total']!=base['arena_discord_interactions_busy_total']:
        raise SystemExit('STOP: interaction overload during click test.')
    if len(done)==len(actions) and m.get('arena_discord_gateway_ready')==1:
        print('PASS: nine distinct native live view interactions completed; Gateway READY. Confirm Discord displayed private replies.',flush=True);break
    time.sleep(2)
else:
    raise SystemExit('STOP: not all nine live interactions observed. Rerun smoke test and click each control using the linked participant account.')
PY_P4
printf '%s\n' 'PASS: P4 premium live auction technical smoke; no auction action.'
