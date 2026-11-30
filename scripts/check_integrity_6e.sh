#!/usr/bin/env bash
# Read-only consistency check for ONE room. Connection uses normal libpq environment.
set -euo pipefail
: "${ROOM_ID:?set ROOM_ID to the exact test room UUID}" "${PGDATABASE:?set PGDATABASE explicitly}"
[[ "$ROOM_ID" =~ ^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$ ]] || { echo 'Invalid ROOM_ID' >&2; exit 2; }
result=$(psql -X -qAt -v ON_ERROR_STOP=1 -v room_id="$ROOM_ID" <<'SQL'
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
WITH target AS (SELECT * FROM rooms WHERE id=:'room_id'::uuid),
 a AS (SELECT x.* FROM auctions x JOIN target r ON x.room_id=r.id),
 rp AS (SELECT x.* FROM room_players x JOIN target r ON x.room_id=r.id),
 b AS (SELECT x.* FROM bids x JOIN target r ON x.room_id=r.id),
 e AS (SELECT x.* FROM auction_events x JOIN target r ON x.room_id=r.id),
 o AS (SELECT x.* FROM outbox_events x JOIN target r ON x.room_id=r.id),
 checks(name,ok) AS (
 SELECT 'one room and auction', (SELECT count(*) FROM target)=1 AND (SELECT count(*) FROM a)=1
 UNION ALL SELECT '543 unique queued players', count(*)=543 AND count(DISTINCT player_id)=543 AND count(DISTINCT auction_sequence)=543 AND min(auction_sequence)=1 AND max(auction_sequence)=543 FROM rp
 UNION ALL SELECT 'purse / squad / overseas limits', NOT EXISTS (SELECT 1 FROM teams t JOIN target r ON r.id=t.room_id LEFT JOIN LATERAL (SELECT coalesce(sum(s.purchase_price),0) spent,count(*) n,count(*) FILTER(WHERE p.is_overseas) overseas FROM squads s JOIN room_players q ON q.id=s.room_player_id JOIN players p ON p.id=q.player_id WHERE s.team_id=t.id) s ON true WHERE t.remaining_purse<>r.starting_purse-s.spent OR t.remaining_purse<0 OR s.n>r.max_squad_size OR s.overseas>r.max_overseas_players OR (r.status='COMPLETED' AND s.n<r.min_squad_size))
 UNION ALL SELECT 'sold/squad correspondence', NOT EXISTS (SELECT 1 FROM rp LEFT JOIN squads s ON s.room_player_id=rp.id WHERE (rp.status='SOLD')<>(s.id IS NOT NULL)) AND NOT EXISTS (SELECT room_player_id FROM squads WHERE room_id=:'room_id'::uuid GROUP BY room_player_id HAVING count(*)>1)
 UNION ALL SELECT 'event sequences', count(*)=coalesce(max(sequence_number),0) AND count(*)=count(DISTINCT sequence_number) FROM e
 UNION ALL SELECT 'bid sequences / request uniqueness', count(*)=coalesce(max(bid_sequence),0) AND count(*)=count(DISTINCT bid_sequence) AND count(*)=count(DISTINCT request_id) FROM b
 UNION ALL SELECT 'accepted bid event parity', (SELECT count(*) FROM b)=(SELECT count(*) FROM e WHERE event_type='BID_ACCEPTED')
 UNION ALL SELECT 'event/outbox identity and payload', NOT EXISTS(SELECT 1 FROM e FULL JOIN o ON e.id=o.event_id WHERE e.id IS NULL OR o.id IS NULL OR e.auction_id<>o.auction_id OR e.room_id<>o.room_id OR e.event_type<>o.event_type OR e.payload<>o.payload)
 UNION ALL SELECT 'current player consistency', NOT EXISTS(SELECT 1 FROM a WHERE (current_bid IS NULL)<>(current_bidder_team_id IS NULL) OR (current_player_id IS NULL AND current_bid IS NOT NULL) OR (current_player_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM rp WHERE rp.id=a.current_player_id AND rp.status='IN_AUCTION'))) AND (SELECT count(*) FROM rp WHERE status='IN_AUCTION')=(SELECT count(*) FROM a WHERE current_player_id IS NOT NULL)
 UNION ALL SELECT 'no failed outbox rows', NOT EXISTS(SELECT 1 FROM o WHERE status='FAILED')
 ) SELECT CASE WHEN ok THEN 'PASS' ELSE 'FAIL' END||' | '||name FROM checks;
COMMIT;
SQL
)
printf '%s\n' "$result"
if grep -q '^FAIL' <<< "$result"; then exit 1; fi
[[ $(grep -c '^PASS' <<< "$result") == 10 ]] || { echo 'Incomplete check output' >&2; exit 1; }
