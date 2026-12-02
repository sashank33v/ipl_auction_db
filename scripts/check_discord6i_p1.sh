#!/usr/bin/env bash
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
[[ $(git branch --show-current) == feature/6i-discord ]]
# Read-only live checks. No bid, skip, OAuth or room mutations.
export DISCORD_ENV_FILE="$HOME/.arena-discord-live.env"
export DISCORD_DATABASE_URL="$(cat "$HOME/.arena-discord-p1.dsn")"
/tmp/arena-discord6i-p1 --p1-check
curl -fsS --max-time 5 http://127.0.0.1:8888/health; echo
curl -fsS --max-time 5 http://127.0.0.1:8895/discord/health; echo
# Allow the bounded journal backfill to drain; no changes to the auction.
for i in $(seq 1 60); do
 m=$(curl -fsS --max-time 5 http://127.0.0.1:8895/metrics)
 if METRICS="$m" python3 - <<'PY'
import os,time
m=dict(l.split() for l in os.environ['METRICS'].splitlines() if l.startswith('arena_discord_'))
assert int(m.get('arena_discord_events_pending',-1))==0
assert int(m.get('arena_discord_events_delivered_total',-1))>=0
assert int(m.get('arena_discord_event_failures_total',-1))==0
assert int(m['arena_discord_failures_total'])==0
assert 0<=time.time()-int(m['arena_discord_last_success_unixtime'])<=90
PY
 then break; fi
 [[ $i != 60 ]] || { echo 'STOP: live reconciliation/backlog not healthy; inspect companion logs'; exit 1; }
 sleep 3
done
printf '%s\n' "$m"
# Compare every event in current mapped auctions against the durable journal.
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d ipl_auction_discord_live_test <<'SQL'
BEGIN READ ONLY;
SELECT version,dirty FROM schema_migrations;
SELECT s.slot,s.state,count(q.sequence) captured,count(q.delivered_at) delivered FROM discord6i_slots s LEFT JOIN discord6i_event_queue q ON q.generation=s.generation GROUP BY s.slot,s.state ORDER BY s.slot;
DO $$ BEGIN
IF EXISTS(SELECT 1 FROM discord6i_slots s JOIN auction_events e ON e.room_id=s.room_id LEFT JOIN discord6i_event_queue q ON q.generation=s.generation AND q.auction_id=e.auction_id AND q.sequence=e.sequence_number AND q.event_id=e.id WHERE s.state<>'CLEANING' AND (q.event_id IS NULL OR q.delivered_at IS NULL)) THEN RAISE EXCEPTION 'Missing or undelivered mapped event'; END IF;
IF EXISTS(SELECT 1 FROM discord6i_event_queue q LEFT JOIN discord6i_event_batches b ON b.generation=q.generation AND b.auction_id=q.auction_id AND q.sequence BETWEEN b.first_sequence AND b.last_sequence AND b.message_id IS NOT NULL WHERE q.delivered_at IS NOT NULL AND b.message_id IS NULL) THEN RAISE EXCEPTION 'Missing delivery acknowledgement'; END IF;
END $$;
SELECT status,count(*) FROM auctions GROUP BY status;
COMMIT;
SQL
echo 'PASS: P1 live read-only role, projection, event accounting and health. No auction action.'
