#!/usr/bin/env bash
# Disposable localhost fixture only: synthetic squads, not a replay of 72 real purchases.
set -euo pipefail
: "${BASE:?set BASE}" "${TEST_DIR:?set TEST_DIR}"
[[ ${ALLOW_TEST_FIXTURE:-} == 1 ]] || { echo 'Local disposable fixture opt-in required' >&2; exit 1; }
BASE=${BASE%/}; [[ $BASE == http://localhost:* || $BASE == http://127.0.0.1:* ]] || exit 1
DB_NAME=${DB_NAME:-ipl_auction_arena}
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
sed '/^mapfile -t players /q' scripts/smoke_unsold_nominations.sh > "$work/setup.sh"
cat >> "$work/setup.sh" <<'SETUP'
[[ ${#players[@]} == 543 ]]
printf 'FIXTURE_ROOM=%s\nFIXTURE_AUCTION=%s\n' "$room" "$auction"
SETUP
bash "$work/setup.sh" | tee "$work/setup.log"
room=$(sed -n 's/^FIXTURE_ROOM=//p' "$work/setup.log")
auction=$(sed -n 's/^FIXTURE_AUCTION=//p' "$work/setup.log")
for id in "$room" "$auction"; do [[ $id =~ ^[0-9a-f-]{36}$ ]]; done
path="/auctions/$auction"
request(){
 local who=$1 method=$2 endpoint=$3 expected=$4 actual;shift 4
 actual=$(curl -sS --max-time 15 -X "$method" -b "$TEST_DIR/$who.cookie" -o "$work/body" -w '%{http_code}' "$BASE$endpoint" "$@")
 [[ $actual == "$expected" ]] || { echo "FAIL $who $method $endpoint expected $expected got $actual"; cat "$work/body"; exit 1; }
 echo "PASS $who $method $endpoint $actual"
}
request host GET "$path/results" 409
request agent1 POST "$path/complete" 403
request host POST "$path/complete" 409
# Create only the minimum valid squads for the NEW isolated fixture.
# No fake bid or sale events are inserted; this tests completion, not prior sale workflows.
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d "$DB_NAME" -v room="$room" -v auction="$auction" <<'SQL'
BEGIN;
SELECT id FROM auctions WHERE id=:'auction' AND room_id=:'room' FOR UPDATE;
SELECT 1 / CASE WHEN EXISTS(SELECT 1 FROM auctions a JOIN rooms r ON r.id=a.room_id WHERE a.id=:'auction' AND a.room_id=:'room' AND a.status='ACTIVE' AND a.round_type='MAIN' AND a.current_player_id IS NULL AND r.status='IN_PROGRESS' AND r.name LIKE '5B queue smoke %' AND r.min_squad_size=18) AND (SELECT count(*) FROM teams WHERE room_id=:'room')=4 AND NOT EXISTS(SELECT 1 FROM squads WHERE room_id=:'room') AND NOT EXISTS(SELECT 1 FROM bids WHERE auction_id=:'auction') AND (SELECT count(*) FROM room_players WHERE room_id=:'room' AND status='UNSOLD')=543 THEN 1 ELSE 0 END AS fixture_guard;
WITH team_order AS (SELECT id,row_number() OVER(ORDER BY id) AS rn FROM teams WHERE room_id=:'room'), player_order AS (SELECT rp.id,rp.base_price,row_number() OVER(ORDER BY rp.base_price,rp.id) AS rn FROM room_players rp JOIN players p ON p.id=rp.player_id WHERE rp.room_id=:'room' AND rp.status='UNSOLD' AND NOT p.is_overseas), inserted AS (INSERT INTO squads(room_id,team_id,room_player_id,purchase_price) SELECT :'room',t.id,p.id,p.base_price FROM team_order t JOIN player_order p ON p.rn BETWEEN (t.rn-1)*18+1 AND t.rn*18 RETURNING room_player_id) UPDATE room_players rp SET status='SOLD',updated_at=clock_timestamp() FROM inserted i WHERE rp.id=i.room_player_id AND rp.room_id=:'room';
UPDATE teams t SET remaining_purse=r.starting_purse-(SELECT sum(s.purchase_price) FROM squads s WHERE s.team_id=t.id AND s.room_id=t.room_id) FROM rooms r WHERE t.room_id=:'room' AND r.id=t.room_id;
SELECT 1 / CASE WHEN (SELECT count(*) FROM squads WHERE room_id=:'room')=72 AND (SELECT count(*) FROM room_players WHERE room_id=:'room' AND status='SOLD')=72 THEN 1 ELSE 0 END AS squad_guard;
COMMIT;
SQL
# Unfinished round must block completion even with valid squads.
request host POST "$path/unsold/open" 200
request host POST "$path/complete" 409
request host POST "$path/unsold/lock" 200
request host POST "$path/complete" 409
request host POST "$path/unsold/start" 200
for i in {1..40}; do
 curl -fsS -b "$TEST_DIR/host.cookie" "$BASE$path/unsold/rounds/2/state" > "$work/round"
 if jq -e '.phase=="COMPLETED"' "$work/round" >/dev/null; then break; fi
 sleep .5
done
jq -e '.phase=="COMPLETED"' "$work/round" >/dev/null
request agent1 POST "$path/complete" 403
# Deliberately introduce a one-lakh purse discrepancy in this fixture only.
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d "$DB_NAME" -v room="$room" -v auction="$auction" <<'SQL'
BEGIN;
SELECT id FROM auctions WHERE id=:'auction' AND room_id=:'room' FOR UPDATE;
SELECT 1 / CASE WHEN EXISTS(SELECT 1 FROM auctions a JOIN rooms r ON r.id=a.room_id WHERE a.id=:'auction' AND a.room_id=:'room' AND a.status='ACTIVE' AND r.name LIKE '5B queue smoke %') THEN 1 ELSE 0 END AS fixture_guard;
UPDATE teams SET remaining_purse=remaining_purse-0.01 WHERE id=(SELECT id FROM teams WHERE room_id=:'room' ORDER BY id LIMIT 1);
COMMIT;
SQL
request host POST "$path/complete" 409
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d "$DB_NAME" -v room="$room" -v auction="$auction" <<'SQL'
BEGIN;
SELECT id FROM auctions WHERE id=:'auction' AND room_id=:'room' FOR UPDATE;
SELECT 1 / CASE WHEN EXISTS(SELECT 1 FROM auctions a JOIN rooms r ON r.id=a.room_id WHERE a.id=:'auction' AND a.room_id=:'room' AND a.status='ACTIVE' AND r.name LIKE '5B queue smoke %') THEN 1 ELSE 0 END AS fixture_guard;
UPDATE teams SET remaining_purse=remaining_purse+0.01 WHERE id=(SELECT id FROM teams WHERE room_id=:'room' ORDER BY id LIMIT 1);
COMMIT;
SQL
request host POST "$path/complete" 200
jq -e '.status=="COMPLETED" and .total_players==543 and .sold_count==72 and .unsold_count==471 and (.teams|length)==4 and all(.teams[];.squad_size==18 and .overseas_count==0 and (.squad|length)==18) and (.unsold_players|length)==471' "$work/body" >/dev/null
cp "$work/body" "$work/final"
request agent1 GET "$path/results" 200
cmp "$work/final" "$work/body"
request host POST "$path/complete" 200
cmp "$work/final" "$work/body"
request host POST "$path/unsold/open" 409
request host POST "$path/pause" 409
request host GET "/rooms/$room" 200
jq -e '.room.status=="COMPLETED"' "$work/body" >/dev/null
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -d "$DB_NAME" -v room="$room" -v auction="$auction" <<'SQL'
SELECT 1 / CASE WHEN (SELECT count(*) FROM auction_events WHERE auction_id=:'auction' AND event_type='AUCTION_COMPLETED')=1 AND (SELECT count(*) FROM outbox_events WHERE auction_id=:'auction' AND event_type='AUCTION_COMPLETED')=1 AND (SELECT count(*) FROM squads WHERE room_id=:'room')=72 AND EXISTS(SELECT 1 FROM auctions WHERE id=:'auction' AND status='COMPLETED' AND completed_at IS NOT NULL) THEN 1 ELSE 0 END AS completion_guard;
SQL
echo "FINAL: 5E COMPLETION SMOKE PASSED $room $auction"
