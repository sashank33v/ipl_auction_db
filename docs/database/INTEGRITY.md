# Database integrity and index review

Current schema migration 10. Keep existing data; never rerun old seeds against permanently locked master. Migration 8 adds protection, 9 permanently locks the dataset, 10 adds outbox retry metadata/FAILED/due index. For a fresh database use approved seed before applying 9; no disabled triggers in working DB. To create a disposable test DB from working schema see 6E instructions: dump pre-data, only players/schema_migrations data, then post-data. No user/session/auction history copied. Use separate credentials/DB name ending `_test`; stop backend during service fixture tests.

| Invariant / lookup | Existing constraint/index (source-reviewed) |
|---|---|
| One auction per room | unique auctions(room_id) |
| Room join uniqueness | unique room_participants(room_id,user_id) |
| Unique franchise in room | unique teams(room_id,franchise_code); participant_id unique |
| Unique room player | unique room_players(room_id,player_id) |
| Ordered queue | idx_room_players_auction_queue (migration 3), idx_room_players_room_status |
| Accepted bid idempotency | unique bids(auction_id,request_id); unique (auction_id,bid_sequence) |
| Bid history | idx_bids_auction_player_created |
| Single sale per room player | unique squads(room_player_id); idx_squads_team_id |
| Event ordering | unique auction_events(auction_id,sequence_number) |
| Outbox parity | unique outbox_events(event_id); application compares canonical payload |
| Outbox claims | idx_outbox_due partial PENDING index (migration 10) |
| Session lookup | unique sessions(token_hash); idx_sessions_user_id |
| Nomination uniqueness | unique unsold_nominations(auction_id,round_number,team_id,room_player_id) |
| Mini-auction live player | unsold_queue_one_live partial unique (migration 7) |

Purse arithmetic and squad caps are checked inside transactional workflows, not just by constraints. Do not infer event foreign-key parity solely from unique event_id. Use `scripts/check_integrity_6e.sh` for a particular real fixture room and `scripts/check_outbox_6c.sh` for outbox audit. `PGDATABASE=ipl_auction_6e_test ROOM_ID=<fixture-uuid> bash scripts/check_integrity_6e.sh`. Confirm connection destination first. Audit queries below are read-only; no index migration is included.

```sql
BEGIN READ ONLY;
SELECT current_database();
SELECT * FROM schema_migrations;
SELECT count(*) FROM players WHERE is_active AND is_auction_eligible;
SELECT tablename,indexname,indexdef FROM pg_indexes WHERE schemaname='public' ORDER BY tablename,indexname;
SELECT relname, n_live_tup, seq_scan, idx_scan FROM pg_stat_user_tables ORDER BY relname;
SELECT relname,indexrelname,idx_scan FROM pg_stat_user_indexes ORDER BY relname,indexrelname;
COMMIT;
```

For a representative disposable auction, substitute actual UUIDs, run `EXPLAIN (ANALYZE, BUFFERS)` on SELECT queries (not mutating operations), compare plans on realistic history. Example:

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT id, sequence_number FROM auction_events
WHERE auction_id='<auction-uuid>' AND sequence_number>0
ORDER BY sequence_number LIMIT 100;
EXPLAIN (ANALYZE, BUFFERS)
SELECT id FROM outbox_events WHERE status='PENDING' AND next_attempt_at<=now()
ORDER BY next_attempt_at,created_at,id LIMIT 1;
EXPLAIN (ANALYZE, BUFFERS)
SELECT id FROM room_players WHERE room_id='<room-uuid>' AND status='AVAILABLE' AND auction_sequence IS NOT NULL
ORDER BY auction_sequence,id LIMIT 1;
```

Watch skip reconstruction JSON payload filters over event history, timer due scan, repeated presence/session/snapshot queries, outbox backlog. Candidate future indexes only if measured bottleneck (e.g. partial skip event expression index or timer due partial index); small tables can legitimately use sequential scans. No live EXPLAIN performed in generation environment; do not claim query plans were benchmarked. Avoid speculative indexing and duplicated unique indexes. Failed outbox rows need reviewed operator intervention, not deletion of history. Sustained multi-room production load still pending.
