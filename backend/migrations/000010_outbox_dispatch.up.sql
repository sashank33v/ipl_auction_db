ALTER TABLE public.outbox_events DROP CONSTRAINT outbox_events_status_check;
ALTER TABLE public.outbox_events ADD COLUMN attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
 ADD COLUMN next_attempt_at timestamptz NOT NULL DEFAULT now(), ADD COLUMN last_error text;
-- No old publisher may be running during migration. Recover abandoned claims.
UPDATE public.outbox_events SET status='PENDING',published_at=NULL WHERE status='PROCESSING';
ALTER TABLE public.outbox_events ADD CONSTRAINT outbox_events_status_check CHECK (status IN ('PENDING','PROCESSING','PUBLISHED','FAILED'));
CREATE INDEX idx_outbox_due ON public.outbox_events(next_attempt_at,created_at,id) WHERE status='PENDING';
