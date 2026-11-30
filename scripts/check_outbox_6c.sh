#!/usr/bin/env bash
set -euo pipefail
# Read-only diagnostics. Supply connection through normal psql env or OUTBOX_DB_URL.
args=(); if [[ -n "${OUTBOX_DB_URL:-}" ]]; then args+=("$OUTBOX_DB_URL"); fi
psql -X -v ON_ERROR_STOP=1 "${args[@]}" <<'SQL'
BEGIN READ ONLY;
SELECT status,count(*) AS events,max(attempts) AS max_attempts FROM public.outbox_events GROUP BY status ORDER BY status;
SELECT count(*) AS ready_pending FROM public.outbox_events WHERE status='PENDING' AND next_attempt_at<=clock_timestamp();
SELECT id,event_id,auction_id,attempts,next_attempt_at,last_error FROM public.outbox_events WHERE status='FAILED' OR (status='PENDING' AND attempts>0) ORDER BY created_at DESC LIMIT 25;
SELECT count(*) AS invalid_outbox_metadata FROM public.outbox_events o LEFT JOIN public.auction_events e ON e.id=o.event_id AND e.room_id=o.room_id AND e.auction_id=o.auction_id AND e.event_type=o.event_type AND e.payload=o.payload WHERE e.id IS NULL;
SELECT count(*) AS missing_outbox_rows FROM public.auction_events e LEFT JOIN public.outbox_events o ON o.event_id=e.id WHERE o.id IS NULL;
SELECT count(*) AS invalid_publication_timestamp FROM public.outbox_events WHERE (status='PUBLISHED') IS DISTINCT FROM (published_at IS NOT NULL);
COMMIT;
SQL
