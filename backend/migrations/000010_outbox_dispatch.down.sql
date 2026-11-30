-- Stop dispatchers first. Downgrade discards retry diagnostics; FAILED rows
-- return to PENDING, with canonical auction_events untouched.
DROP INDEX public.idx_outbox_due;
ALTER TABLE public.outbox_events DROP CONSTRAINT outbox_events_status_check;
UPDATE public.outbox_events SET status='PENDING' WHERE status='FAILED';
ALTER TABLE public.outbox_events DROP COLUMN attempts, DROP COLUMN next_attempt_at, DROP COLUMN last_error;
ALTER TABLE public.outbox_events ADD CONSTRAINT outbox_events_status_check CHECK (status IN ('PENDING','PROCESSING','PUBLISHED'));
